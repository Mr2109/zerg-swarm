// apply.go —— 写内核的**执行层**：把一枚算好的 Plan 落成盘上事实（或明确地不落）。
//
// 分层位置：plan.go 只算（字节/摘要/权限），本件只管**落盘这一刻的秩序**。判定顺序是硬的，
// 换一步就会出「账上写了、盘上没写」或「盘上写了、账上查不到」：
//
//	① 同件 flock（锁件 ~/.zerg/state/locks/<sha256(Abs)[:16]>.lock）
//	   为什么先锁再读盘：下面那两步（读现值、比 ExpectSHA、写、读回）必须对同一份盘上状态成立，
//	   否则两个进程会在「都读到旧值、都通过乐观锁、后一个盖掉前一个」的窗口里互相吃掉改动。
//	   锁件常驻不删（与 audit.go / loopcore 同一套 primitive：内核 flock，不看「锁件在不在」）。
//	② 带进来的 ExpectSHA 与**此刻现读**的 sha256 不等 ⇒ 一个字节都不动（modify 类，带 want/got）。
//	   比较放在锁内、写在读现值之后：锁外的比对只能证明「刚才那一刻是那样」。
//	③ 审计先落（AppendAudit(Receipt{Outcome:"ok"}, meta)）：返回错误 ⇒ 不写件。
//	   没有审计的写事后判不了「谁改的、改成什么样」—— 账是写的前置条件，不是写完的附注。
//	④ 临时件 `<abs>.zergfs-tmp-<pid>` → os.Rename 原子落；失败删临时件（目标件未动）。
//	   权限沿用现有件（Plan.Mode），缺省 0644：rename 会把临时件的权限一起带过去。
//	⑤ 写后读回，sha256 ≠ AfterSHA ⇒ 回滚，且**回滚也走 temp+rename**（✗ 直接 WriteFile：
//	   那样回滚本身就成了一次非原子写，回滚途中崩掉会留下半个前态）。
//	⑥ Before == After（或盘上现值已等于 After）⇒ 不落件，Outcome="already_applied"。
//	   这一档不写审计：零字节变动就没有「写了什么」可记，硬记一行 ok 反而让账上多出一笔不存在的写。
//
// 本件**不**做的事：解析路径、算字节/摘要、判允许根（分别归 BuildPlan 与根守卫）；
// 也不做「拿不到锁就排队」—— 撞锁一律回 retry 类错误（调用方原样重试，参数无需改动）。
package write

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"encoding/json"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

const (
	// applyTmpSuffix —— 临时件后缀：`<abs>.zergfs-tmp-<pid>`（与 family_fs_tools.go 的
	// `fs write` 逐字同形，运维在一堆残留临时件里一眼认得出来源）。
	applyTmpSuffix = ".zergfs-tmp-"
	// applyLockDirName —— 锁件目录（状态目录下；与 audit.go 的 `.lock` 并列，不混进数据件）。
	applyLockDirName = "locks"
	// applyLockSuffix —— 锁件后缀（常驻 · 不删）。
	applyLockSuffix = ".lock"
	// applyLockHashLen —— 锁名取 sha256(Abs) 的前 16 位十六进制（8 字节 ⇒ 碰撞概率可忽略，
	// 且比全 64 位短到能在 `ls locks/` 里一眼扫完）。
	applyLockHashLen = 16
	// applyRetryAfterSeconds —— 撞锁时回给调用方的建议等待（秒）；本件不自己 sleep 重试。
	applyRetryAfterSeconds = "1"
	// applyOutcomeAlreadyApplied —— ⑥ 档的回执取值（未落件 · 盘上已是目标态）。
	// 不并入 audit.go 的 ok/failed 闭集：那两格说的是「写这一笔成不成」，这一档根本没写。
	applyOutcomeAlreadyApplied = "already_applied"
	// applyLockMode / applyLockDirMode —— 锁件与锁目录权限（与 audit.go 同口径）。
	applyLockMode    = os.FileMode(0o644)
	applyLockDirMode = os.FileMode(0o755)
)

// Apply —— 执行一枚 Plan：锁 → 比现值 → 落审计 → temp+rename → 读回对拍，任一步失败都不留半态。
//
// 返回的 Receipt 是**盘上事实**（Path=绝对落点 · Rel=展示路径 · 两枚 sha256 与写后字节数），
// Source 原样取 meta.Source。出错时返回零值 Receipt + 错误：部分成功不被包装成回执，
// 免得调用方拿一条半截结果去记账。
func apply(p Plan, meta Meta, withAudit bool) (Receipt, error) {
	abs := strings.TrimSpace(p.Abs)
	if abs == "" {
		return Receipt{}, NewModifyErr("plan_path_missing", "Plan 缺绝对落点 ⇒ 一个字节都没动",
			map[string]string{"字段": "Plan.Abs", "收到": "空", "期望": "BuildPlan 算出的绝对路径"},
			[]string{"先 BuildPlan(op, root)，再把 Plan 交给 Apply（✗ 手搓 Plan）"})
	}
	if !filepath.IsAbs(abs) {
		// 兜底：Plan 理应是绝对的（BuildPlan 保证了）；相对落点按当前工作目录补齐，
		// 但落点会随 cwd 漂移 ⇒ 只在调用方硬塞 Plan 时才会走到这里。
		fixed, aerr := filepath.Abs(abs)
		if aerr != nil {
			return Receipt{}, NewModifyErr("plan_path_not_abs", "Plan.Abs 不是绝对路径且解析失败 ⇒ 一个字节都没动",
				map[string]string{"字段": "Plan.Abs", "收到": abs, "期望": "绝对路径"},
				[]string{"先 BuildPlan(op, root)，再把 Plan 交给 Apply"})
		}
		abs = fixed
	}
	abs = filepath.Clean(abs)

	rel := strings.TrimSpace(p.Rel)
	if rel == "" {
		rel = abs // 审计行必须有 fs_path；没有展示路径就退回绝对落点，宁可多露也不留空格。
	}

	// ① 同件锁：整段「读现值 → 审计 → 写 → 读回」都在锁内，跨进程串行在同一枚 inode 上。
	unlock, err := applyLock(abs)
	if err != nil {
		return Receipt{}, err
	}
	defer unlock()

	// ② 盘上现值（锁内读 · 只此一份）：乐观锁、审计的 fs_before、already_applied 判据都用它。
	curSHA, curExists, err := applyDiskSHA(abs)
	if err != nil {
		return Receipt{}, err
	}
	if want := strings.TrimSpace(p.Op.ExpectSHA); want != "" && !strings.EqualFold(want, curSHA) {
		return Receipt{}, NewModifyErr(
			"expect_sha_mismatch",
			"写前 sha256 与盘上现读不等 ⇒ 一个字节都没动（乐观锁拦下：件已被别人改过）",
			map[string]string{
				"path": rel,
				"want": strings.ToLower(want),
				"got":  curSHA,
				"字段":   "expect_sha256",
				"期望":   "先重读该件，按现值重算计划（✗ 强行盖掉别人刚落的改动）",
			},
			[]string{
				"先重读 " + rel + " 确认现值，再按现值重算 Before/After",
				"或把 expect_sha256 换成上面 got 那一枚后重试",
			},
		)
	}

	// ⑥ 无事可做：计划前后同一份字节，或盘上已经是目标态（幂等重放）。
	// 这一档**不落件、不落审计**：零字节变动没有「写了什么」可记。
	if p.BeforeSHA == p.AfterSHA || curSHA == p.AfterSHA {
		return Receipt{
			Path:      abs,
			Rel:       rel,
			Bytes:     len(p.After),
			BeforeSHA: curSHA,
			AfterSHA:  p.AfterSHA,
			Outcome:   applyOutcomeAlreadyApplied,
			Source:    meta.Source,
		}, nil
	}

	// ③ 审计先落：账进不去 ⇒ 一个字节都不写。审计行里的 fs_path 用展示路径（与现网先例同口径），
	// fs_before_sha256 取**锁内现读**的现值而非 Plan 里那份（Plan 可能早几毫秒算的）。
	auditRC := Receipt{
		Path:      abs,
		Rel:       rel,
		Bytes:     len(p.After),
		BeforeSHA: curSHA,
		AfterSHA:  p.AfterSHA,
		Outcome:   OutcomeOK,
		Source:    meta.Source,
	}
	if withAudit {
		if err := AppendAudit(auditRC, meta); err != nil {
			return Receipt{}, err
		}
	}

	// ④ 权限：沿用现有件（Plan.Mode 由 BuildPlan 从 os.Stat 抄来），新建缺省 0644。
	mode := os.FileMode(p.Mode & 0o777)
	if mode == 0 {
		mode = os.FileMode(planDefaultMode)
	}
	if err := applyAtomicWrite(abs, p.After, mode); err != nil {
		return Receipt{}, err
	}

	// ⑤ 写后读回对拍：盘上字节必须逐字等于计划里的 After（防「rename 成功但写的是别的/短写」）。
	back, rerr := os.ReadFile(abs)
	if rerr == nil && planSHA256(back) == p.AfterSHA {
		return Receipt{
			Path:      abs,
			Rel:       rel,
			Bytes:     len(p.After),
			BeforeSHA: curSHA,
			AfterSHA:  p.AfterSHA,
			Outcome:   OutcomeOK,
			Source:    meta.Source,
		}, nil
	}
	got := ""
	if rerr == nil {
		got = planSHA256(back)
	} else {
		got = "读回失败：" + rerr.Error()
	}

	// 回滚到前态：有前态 ⇒ temp+rename 写回 Before；新建件 ⇒ 删件（POSIX 下 unlink 本身是原子的，
	// 这里也绝不走 WriteFile —— 回滚不能比正写更弱）。
	if rbErr := applyRollback(abs, p, curExists); rbErr != nil {
		return Receipt{}, NewSwitchToolErr(
			"rollback_failed",
			"写后读回对拍不等，且回滚也失败 ⇒ 该件处在前态与新态之间的未知状态",
			map[string]string{
				"path":         rel,
				"want":         p.AfterSHA,
				"got":          got,
				"rollback_err": rbErr.Error(),
			},
			[]string{
				"立刻人工核对 " + rel + "（按审计行 fs_before_sha256 恢复，不存在则删件）",
				"`zerg doctor` 看盘/权限（这一档多半是盘或权限出了问题）",
				"✗ 核对前不要重试这一笔写（会把未知态当成前态再改一次）",
			},
		)
	}
	return Receipt{}, NewRetryErr(
		"readback_mismatch",
		"写后读回对拍不等 ⇒ 已按前态原子回滚（这一笔未生效）",
		map[string]string{
			"path": rel,
			"want": p.AfterSHA,
			"got":  got,
		},
		[]string{
			"原样重试同一笔写（前态已复原；此档多为瞬时 IO / 写缓存异常）",
			"连续两次不等 ⇒ 换一台/换一块盘再写，并上报盘错",
		},
	)
}

// applyLock —— 取同件的 `LOCK_EX`（非阻塞）⇒ 拿不到立刻回 retry 类错误。
//
// 为什么非阻塞：写面是短临界区（几个 syscall），阻塞排队会把一次撞锁放大成调用方的长尾；
// 而 retry 类错误的契约正是「参数没错、稍后原样重试」，比在锁上干等更可控。
// 锁件名取 sha256(Abs) 前 16 位：同一件无论从哪条门进来都落到同一枚锁件。
func applyLock(abs string) (func(), error) {
	path, err := applyLockPath(abs)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), applyLockDirMode); err != nil {
		return nil, NewSwitchToolErr(
			"lock_dir_unwritable",
			"锁目录建不出来 ⇒ 拿不到同件锁，这一笔不动一个字节",
			map[string]string{"lock_dir": filepath.Dir(path), "err": err.Error()},
			[]string{"`zerg doctor`（看状态目录权限）", "确认状态目录可写后原样重试"},
		)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, applyLockMode)
	if err != nil {
		return nil, NewSwitchToolErr(
			"lock_open_failed",
			"锁件打不开 ⇒ 拿不到同件锁，这一笔不动一个字节",
			map[string]string{"lock": path, "err": err.Error()},
			[]string{"`zerg doctor`（看状态目录权限）", "确认状态目录可写后原样重试"},
		)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, NewRetryErr(
			"lock_busy",
			"同件的另一笔写正在落盘 ⇒ 这一笔不动一个字节",
			map[string]string{
				"path":                abs,
				"lock":                path,
				"retry_after_seconds": applyRetryAfterSeconds,
				"err":                 err.Error(),
			},
			[]string{"等 1 秒后原样重试同一笔写（瞬时占用：✗ 改参数、✗ 换门）"},
		)
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}

// applyLockPath —— 锁落点：`<状态目录>/locks/<sha256(abs)[:16]>.lock`。
// 状态目录口径与 audit.go 的 AuditPath 一致（$ZERG_STATE_DIR → ~/.zerg/state）。
func applyLockPath(abs string) (string, error) {
	dir, err := applyStateDir()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(abs))
	name := hex.EncodeToString(sum[:])[:applyLockHashLen] + applyLockSuffix
	return filepath.Join(dir, applyLockDirName, name), nil
}

// applyStateDir —— 状态目录（与 statepath.Dir 同口径：$ZERG_STATE_DIR → ~/.zerg/state）。
// 本包是叶子包（只依赖标准库），所以这里不 import internal/statepath，逐条抄口径。
// HOME 取不到 ⇒ 报错：✗ 回落到 cwd（那会把锁件落进仓里，下一次 git status 就脏）。
func applyStateDir() (string, error) {
	if d := strings.TrimSpace(os.Getenv("ZERG_STATE_DIR")); d != "" {
		return d, nil
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return "", NewSwitchToolErr(
			"state_dir_unknown",
			"解析不到状态目录（HOME 取不到）⇒ 拿不到同件锁，这一笔不动一个字节",
			map[string]string{"字段": "HOME", "收到": "空", "期望": "可用的家目录或 ZERG_STATE_DIR"},
			[]string{"显式设 HOME 或 ZERG_STATE_DIR 后原样重试"},
		)
	}
	return filepath.Join(home, ".zerg", "state"), nil
}

// applyDiskSHA —— 读出**此刻**盘上该件的 sha256（锁内调用）。
// 件不存在 ⇒ 空字节的 sha256（与 BuildPlan 的新建口径一致），不当作错误。
func applyDiskSHA(abs string) (sha string, existed bool, err error) {
	info, serr := os.Stat(abs)
	switch {
	case serr == nil && info.IsDir():
		return "", false, NewModifyErr(
			"target_is_dir",
			"目标是个目录、不是件 ⇒ 一个字节都没动",
			map[string]string{"path": abs, "字段": "path", "收到": "目录", "期望": "普通文件路径"},
			[]string{"换一个文件路径（✗ 对目录调 Apply）"},
		)
	case serr == nil:
		b, rerr := os.ReadFile(abs)
		if rerr != nil {
			return "", true, NewRetryErr(
				"read_failed",
				"读盘上现值失败 ⇒ 这一笔不动一个字节",
				map[string]string{"path": abs, "err": rerr.Error()},
				[]string{"稍后原样重试（多为瞬时 IO；持续失败则查权限/盘）"},
			)
		}
		return planSHA256(b), true, nil
	case errors.Is(serr, fs.ErrNotExist):
		return planSHA256(nil), false, nil
	default:
		return "", false, NewSwitchToolErr(
			"stat_failed",
			"探测目标失败 ⇒ 这一笔不动一个字节",
			map[string]string{"path": abs, "err": serr.Error()},
			[]string{"`zerg doctor`（看父目录权限/盘）", "修好后原样重试"},
		)
	}
}

// applyAtomicWrite —— 唯一落件路径：临时件写全 → fsync → chmod → close → rename。
//
// 任何一步失败都删临时件并按「目标件未动」回报：rename 之前目标件一个字节都没被碰过，
// 所以这条路径上的失败不需要回滚（回滚是 ⑤ 读回对拍不等时才需要的事）。
func applyAtomicWrite(abs string, data []byte, mode os.FileMode) error {
	tmp := abs + applyTmpSuffix + strconv.Itoa(os.Getpid())
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return NewSwitchToolErr(
			"tmp_open_failed",
			"临时件建不出来 ⇒ 目标件一个字节都没动",
			map[string]string{"tmp": tmp, "err": err.Error()},
			[]string{"确认目标件所在目录可写、盘未满（`df -h`）", "修好后原样重试同一笔写"},
		)
	}
	werr := error(nil)
	if _, err := f.Write(data); err != nil {
		werr = err
	} else if err := f.Chmod(mode); err != nil {
		// 显式 chmod：临时件是新 inode，权限不会自动跟随旧件（rename 带过去的就是这里的值）。
		werr = err
	} else if err := f.Sync(); err != nil {
		// sync 之后再 rename：否则崩在 rename 之后、落盘之前会得到「名字在、内容没落」的件。
		werr = err
	}
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = os.Remove(tmp)
		return NewRetryErr(
			"tmp_write_failed",
			"临时件写不进 ⇒ 目标件一个字节都没动（临时件已删）",
			map[string]string{"tmp": tmp, "err": werr.Error()},
			[]string{"稍后原样重试（瞬时 IO）；持续失败则查盘满/权限（`df -h`）"},
		)
	}
	if err := lintGoSyntax(abs, data); err != nil {
		return err
	}
	if err := os.Rename(tmp, abs); err != nil {
		_ = os.Remove(tmp)
		return NewRetryErr(
			"rename_failed",
			"rename 落件失败 ⇒ 临时件已删、目标件未动",
			map[string]string{"tmp": tmp, "path": abs, "err": err.Error()},
			[]string{"稍后原样重试；持续失败则查父目录权限/挂载状态（`zerg doctor`）"},
		)
	}
	return nil
}

// applyRollback —— 把件恢复到**写前**状态：有前态走 temp+rename 写回，新建件则删件。
//
// ★ 回滚不许直接 WriteFile（与正写同一把尺子）：非原子的回滚在途中崩掉会留下半个前态，
// 而那时审计行已经落了一笔 ok —— 账和盘就再也对不上了。
// existed 用**锁内现读**的结果：Plan.Existed 可能早于这一笔（例如别人刚建/刚删）。
func applyRollback(abs string, p Plan, existed bool) error {
	if !existed {
		if err := os.Remove(abs); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("删新建件失败：%w", err)
		}
		return nil
	}
	mode := os.FileMode(p.Mode & 0o777)
	if mode == 0 {
		mode = os.FileMode(planDefaultMode)
	}
	return applyAtomicWrite(abs, p.Before, mode)
}

// lintGoSyntax —— 写后语法自检（GAP-20261108-06）：.go 件落盘前先解析，坏了就不许 rename。
//
// ★ 2026-11-21 补 .json 分支：原来非 .go 一律 return nil ⇒ **坏 JSON 能直接进树**，
//   只能等下游 build/门禁事后发现（实测 `fs write` 写坏 json rc=0 放行）。
//   JSON 没有「部分合法」的中间态，用 json.Valid 一次判死即可。
func lintGoSyntax(path string, data []byte) error {
	if strings.HasSuffix(path, ".json") {
		if !json.Valid(data) {
			return fmt.Errorf("写后自检失败：%s 不是合法 JSON（%s）", filepath.Base(path), jsonSyntaxErrAt(data))
		}
		return nil
	}
	if !strings.HasSuffix(path, ".go") {
		return nil
	}
	if _, err := parser.ParseFile(token.NewFileSet(), path, data, parser.AllErrors); err != nil {
		return fmt.Errorf("写后自检失败：%v", err)
	}
	return nil
}

// jsonSyntaxErrAt —— 把 json.Valid 的布尔结论翻成「第几字节附近坏了」，给写者一个可定位的读数。
// json 包不导出错误位置（Valid 只回 bool），退一步扫到第一个解析失败的前缀长度。
func jsonSyntaxErrAt(data []byte) string {
	var v any
	if err := json.Unmarshal(data, &v); err == nil {
		return "未知位置"
	} else {
		n := len(data)
		// 前缀二分：找最短的非法前缀（够用即可，不求最小）
		lo, hi := 0, n
		for lo < hi {
			mid := (lo + hi) / 2
			if json.Valid(data[:mid]) {
				lo = mid + 1
			} else {
				hi = mid
			}
		}
		return fmt.Sprintf("首个不合法处约在第 %d 字节", lo)
	}
}
