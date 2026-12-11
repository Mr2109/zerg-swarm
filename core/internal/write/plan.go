// Package write —— 写内核：**先算后写**的那一半。
//
// 分层纪律（本包存在的理由）：
//   - 本文件只管**纯计算**：给定一枚 Op 和一棵根，算出「要写哪个件、写前是什么、写后是什么、
//     两份字节的 sha256、现有件权限位」。不写盘、不建目录、不判定允许根 —— 这些都归执行层；
//   - 于是同一枚 Op 可以在**落盘前**被审计、被拒执、被回执，且「计划」与「落盘结果」用的是
//     同一份字节（Before/After 与 Receipt 的 BeforeSHA/AfterSHA 对得上，可复算）；
//   - 叶子包：只依赖标准库，可被任意 internal 包引用。
//
// 本层**不**做的事（写清楚免得后来人以为漏了）：
//   - `Op.ExpectSHA` 只是**带入**，比对归执行层（乐观并发：落盘前再比一次 BeforeSHA）；
//   - 目标是否落在允许根内、是否命中系统目录闭集 —— 归根守卫；
//   - `..` 逃出 root 时 `Rel` 会带 `../` 段，本层不拦（拦了会把「计算」和「判据」搅在一起）。
package write

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// OpKind —— 写操作的种类（字符串常量，便于回执/审计里直接落字面量）。
type OpKind string

const (
	// OpWrite —— 整体覆盖：After = Content（不读旧内容也成立，但旧内容仍读出来算 BeforeSHA）。
	OpWrite OpKind = "write"
	// OpPatch —— 定点替换：Old 必须在 Before 中**恰命中 1 次**，命中 0 次或多次一律拒（歧义不给猜）。
	OpPatch OpKind = "patch"
	// OpAppend —— 追加：After = Before + Content（件不存在时等价于新建）。
	OpAppend OpKind = "append"
	// OpRead —— 只读占位：After 恒等于 Before（计划层不改一字，便于同一套回执口径覆盖读）。
	OpRead OpKind = "read"
)

// Op —— 一枚**待计算的**写意图。六个字段构成全部输入，无隐藏状态。
type Op struct {
	Kind OpKind
	// Path 是用户给的原始路径：`~/…` 先展开家目录，相对路径按 root 解析（见 BuildPlan）。
	Path string
	// Content 是 OpWrite / OpAppend 的新增字节（OpPatch 忽略它）。
	Content []byte
	// Old / New 仅 OpPatch 用：Old 必须**恰命中 1 次**，那就地换成 New。
	Old string
	New string
	// At 是**原文件行号**（从 1 起，0 = 未给）：仅 OpPatch 用。
	//
	// ★ 2026-11-08（结构化写工具 patch_file）：At > 0 ⇒ **定点行档** —— 只在这一行上找 Old，
	//   该行内 Old 恰命中 1 次才替换（行号越界 / 该行不含 Old / 该行内多处 ⇒ 一律拒，✗ 就近改一行）。
	//   At == 0 ⇒ 原档一位不动：Old 在整件里恰命中 1 次才替换。
	//   为什么需要它：两处**逐字相同**的行，Old 无论加多长都还是两处都中 ⇒「加长上下文」无解。
	At int
	// ExpectSHA 是调用方期望的**写前** sha256（hex）；本层只把它带进 Plan，比对归执行层。
	ExpectSHA string
}

// Plan —— 计算产物：落盘前的一切都在这（字节、摘要、权限、是否已存在）。
type Plan struct {
	Op  Op
	Abs string // 解析后的绝对落点
	Rel string // 相对 Root 的展示路径（斜杠形态；出根时带 `../` 段）
	// Root 是本次解析用的根（已在 BuildPlan 内 Clean）。
	Root string
	// Before / After 是写前 / 写后**全量字节**（After 即落盘目标内容，Read 时等于 Before）。
	Before []byte
	After  []byte
	// BeforeSHA / AfterSHA 是上面两份字节的 sha256（小写 hex，无 `sha256:` 前缀）。
	BeforeSHA string
	AfterSHA  string
	// Mode 是落盘权限位：件已存在时取现有件权限，新建时用默认 0644。
	Mode uint32
	// Existed —— 写前该件是否已在盘上（决定执行层走 create 还是 update）。
	Existed bool
}

// Receipt —— 一次写的结果回执（执行层填，字段与 Plan 对得上即可复算）。
type Receipt struct {
	Path      string
	Rel       string
	Bytes     int
	BeforeSHA string
	AfterSHA  string
	Outcome   string
	Source    string
}

// Meta —— 回执/审计的来源面：谁、以什么身份、在哪个计划/会话里发起的这次写。
type Meta struct {
	Source      string
	Actor       string
	ActorSource string
	PlanID      string
	Session     string
}

// planDefaultMode —— 新建件的默认权限（0o644：可读可改、他人只读）。
const planDefaultMode uint32 = 0o644

// BuildPlan —— 把一枚 Op 算成 Plan：解析路径 → 读旧字节 → 按 Kind 算新字节 → 两枚 sha256。
//
// 判据顺序：
//  1. 路径：`~` / `~/…` 先展开家目录；相对路径按 root 解析；一律 filepath.Clean
//     （`~` 不经 shell，不展开就会把字面目录名接到 root 下 —— family_fs_tools.go 踩过）；
//  2. 旧字节：os.Stat + os.ReadFile；不存在不算错（新建），其它错误照实返回；目录一律拒；
//  3. 新字节：OpWrite ⇒ Content；OpAppend ⇒ Before+Content；OpPatch ⇒ 恰命中 1 次才替换；
//     OpRead ⇒ Before；
//  4. 摘要与权限：两份字节各算 sha256，Mode 取现有件权限（Perm 位），Existed 记录是否存在。
func BuildPlan(op Op, root string) (Plan, error) {
	abs, rel, err := planResolvePath(op.Path, root)
	if err != nil {
		return Plan{}, err
	}
	p := Plan{
		Op:   op,
		Abs:  abs,
		Rel:  rel,
		Root: filepath.Clean(root),
		Mode: planDefaultMode,
	}

	// 旧字节：不存在 ⇒ 新建；其它 stat 错误（权限、IO）⇒ 照实上抛，不猜。
	info, statErr := os.Stat(abs)
	switch {
	case statErr == nil:
		if info.IsDir() {
			return Plan{}, fmt.Errorf("目标是个目录、不是件：%s", rel)
		}
		p.Existed = true
		p.Mode = uint32(info.Mode().Perm())
		before, rerr := os.ReadFile(abs)
		if rerr != nil {
			return Plan{}, fmt.Errorf("读旧内容失败：%s: %w", rel, rerr)
		}
		p.Before = before
		p.BeforeSHA = planSHA256(before)
	case errors.Is(statErr, fs.ErrNotExist):
		// 新建：Before 保持 nil（= 空字节），BeforeSHA 取空串的 sha256。
		p.Before = nil
		p.BeforeSHA = planSHA256(nil)
	default:
		return Plan{}, fmt.Errorf("探测目标失败：%s: %w", rel, statErr)
	}

	after, err := planNextBytes(op, p)
	if err != nil {
		return Plan{}, err
	}
	p.After = after
	p.AfterSHA = planSHA256(after)
	return p, nil
}

// planNextBytes —— 按 Kind 算写后字节。分发集中在一处：新增 Kind 时只动这里。
func planNextBytes(op Op, p Plan) ([]byte, error) {
	switch op.Kind {
	case OpWrite:
		return op.Content, nil
	case OpAppend:
		// 复制一份再拼：绝不让 After 借 Before 的底层数组（否则改 After 会改到 Before）。
		out := make([]byte, 0, len(p.Before)+len(op.Content))
		out = append(out, p.Before...)
		out = append(out, op.Content...)
		return out, nil
	case OpPatch:
		return planApplyPatch(p.Before, op, p.Rel)
	case OpRead:
		return p.Before, nil
	case "":
		return nil, fmt.Errorf("Op.Kind 未给：%s", p.Rel)
	default:
		return nil, fmt.Errorf("未知的 Op.Kind：%q（%s）", string(op.Kind), p.Rel)
	}
}

// planApplyPatch —— 定点替换：Old 必须在 Before 中**恰命中 1 次**。
//
// 为什么 0 次与多次都拒：0 次说明调用方读的和盘上不是同一份（旧内容已变 / 路径错了），
// 硬写就是把「以为的改动」盖到别人手上；多次说明 Old 本身不唯一，替换哪一处是**猜**
// —— 写内核不猜，让调用方把 Old 加长到唯一。两种情形都返回错误、不动字节。
func planApplyPatch(before []byte, op Op, rel string) ([]byte, error) {
	if op.Old == "" {
		// 空 Old 在任何字节串里都「到处命中」，直接拒，不给「全件重写」的误用留口子。
		return nil, PatchOldEmpty(rel)
	}
	// ★ 定点行档（At > 0）：只在这一行上找 Old —— 与 `fs write --replace --at <件:行>` 同一把尺。
	if op.At > 0 {
		return planApplyPatchAt(before, op, rel)
	}
	s := string(before)
	first, hits := planPatchHits(s, op.Old)
	switch hits {
	case 1:
		// 唯一命中：就地替换（保留前后余量，其余字节一字不动）。
		out := make([]byte, 0, len(s)-len(op.Old)+len(op.New))
		out = append(out, s[:first]...)
		out = append(out, op.New...)
		out = append(out, s[first+len(op.Old):]...)
		return out, nil
	case 0:
		return nil, PatchNoMatch(rel, 0)
	default:
		return nil, PatchMultiMatch(rel, hits, op.At)
	}
}

// planApplyPatchAt —— 定点行档：只改第 At 行（1 起 · 行号按**改前**的件算）。
//
// 三道判据全在动字节之前（✗ 猜着改、✗ 就近改一行）：
//
//	① 行号在界内（行数按「逻辑行」算：件尾换行切出来的空元素不算一行）；
//	② 该**行**内容含 Old（0 次 ⇒ 内容不符，不猜）；
//	③ 该**行**内 Old 恰命中 1 次（多次 ⇒ 让调用方把 Old 收到这一行里唯一）。
//
// 与 `cmd/zerg` 的 `replaceAtLine` 同口径；差别只有计数用 planPatchHits（重叠也数，
// 因为「aa 在 aaa 里」确实是两处可换 ⇒ 那是歧义）。
func planApplyPatchAt(before []byte, op Op, rel string) ([]byte, error) {
	lines := strings.Split(string(before), "\n")
	total := len(lines)
	if total > 1 && lines[total-1] == "" {
		total--
	}
	if op.At > total {
		return nil, PatchAtOutOfRange(rel, op.At, total)
	}
	ln := lines[op.At-1]
	first, hits := planPatchHits(ln, op.Old)
	switch hits {
	case 1:
		lines[op.At-1] = ln[:first] + op.New + ln[first+len(op.Old):]
		return []byte(strings.Join(lines, "\n")), nil
	case 0:
		return nil, PatchAtLineMismatch(rel, op.At, ln, op.Old)
	default:
		return nil, PatchMultiMatch(rel, hits, op.At)
	}
}

// planPatchHits —— 数 Old 在 s 中出现的次数并记下**首处**下标。
//
// 逐位推进（i += k+1）而不是 `strings.Count`：后者数的是**不重叠**命中，`aa` 在 `aaa` 里
// 会报 1 次 —— 而实际有两处可换，那正是「歧义」该被拦下的情形。重叠也数 ⇒ 要么唯一、要么拒。
func planPatchHits(s, sub string) (first, n int) {
	first = -1
	for i := 0; i+len(sub) <= len(s); {
		k := strings.Index(s[i:], sub)
		if k < 0 {
			break
		}
		if n == 0 {
			first = i + k
		}
		n++
		i += k + 1
	}
	return first, n
}

// planResolvePath —— 路径解析（与 family_fs_tools.go 的 fsToolResolveAllowedPath **同口径的前半段**，
// 但**不搬**那一整套允许根/系统目录判据：那些归根守卫，本层只要绝对落点）。
//
// 判据逐字：
//   - 先 TrimSpace，空串拒；
//   - `~` / `~/…` 展开家目录（本命令族不经 shell，`~` 不会被自动展开）；
//   - `filepath.FromSlash` + `filepath.Clean`（把 `a//b`、`a/./b`、`a/../b` 归一）；
//   - 相对路径 Join 到 root 下再 Clean；绝对路径原样采信；
//   - Rel 用 filepath.Rel(root, abs) 并以斜杠形态给出（回执/审计里跨平台一致）。
func planResolvePath(raw, root string) (abs, rel string, err error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", fmt.Errorf("件路径为空")
	}
	if s == "~" || strings.HasPrefix(s, "~/") {
		home, herr := os.UserHomeDir()
		if herr != nil || home == "" {
			return "", "", fmt.Errorf("展开 `~` 失败（取不到家目录）：%w", herr)
		}
		s = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(s, "~"), "/"))
	}
	s = filepath.Clean(filepath.FromSlash(s))
	if !filepath.IsAbs(s) {
		s = filepath.Clean(filepath.Join(filepath.Clean(root), s))
	}
	abs = s
	rel, rerr := filepath.Rel(filepath.Clean(root), abs)
	if rerr != nil {
		// 跨卷（Windows 盘符）等取不到相对路径：退回绝对路径，宁可多给人看也不丢落点。
		return abs, filepath.ToSlash(abs), nil
	}
	return abs, filepath.ToSlash(rel), nil
}

// planSHA256 —— 字节的 sha256，小写 hex（不带 `sha256:` 前缀；前缀由回执层按需加）。
func planSHA256(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
