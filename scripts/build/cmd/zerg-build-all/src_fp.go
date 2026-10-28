// src_fp.go —— 制品输入面的**内容指纹** `src_fp`（P4 · 2026-10-28）。
//
// 为什么在构建侧写它：门74（`core/cmd/zerg/check_artifact_source_parity.go`）面B 原来拿
// 「制品建构时刻 ⟷ 输入面磁盘 mtime」判落后 —— mtime 只是「输入面变没变」的近似信号，**跨树不成立**：
// 提交闸（34 号）把索引物化到 `<仓外同级>/.zerg-gate-idx-*`，物化树里每件 mtime 都是物化时刻
// ⇒ 旧面B 在物化树下**永远**判「落后」（实测假红：`shared/resources/*` / `core/monitor.go`）。
// ⇒ 构建侧把**建构那一刻输入面**的内容摘要写进 `bin/build-info.json`（键 `src_fp`），
//
//	门74 面B 改成逐字比内容：**相等即「制品已包含现读输入面」，不看 mtime**；记录缺该键（旧制品）
//	才回退 mtime 并在输出明写「回退：制品无 src_fp」。
//
// 指纹口径（与门74 侧 `check_artifact_source_parity_srcfp.go` **逐字节同构**）：
//
//	输入面 = `core` / `shared` 下非 `*_test.go` 的 `*.go` + `go.mod`/`go.sum` + 源码嵌入口径点到的资产
//	         （遍历剪枝与资产点法**逐条照抄门74 的现读清单**，见下）；
//	逐件取 `git hash-object` 的 blob sha（一次 `--stdin-paths` 批量）；
//	条目 = `<相对仓根的 posix 路径>` + NUL + `<blob sha>`，按条目字节序排序、`\n` 连接（无尾换行）；
//	`src_fp` = `sha256:` + 该串的 sha256 十六进制小写；`src_fp_files` = 件数。
//
// ★ 为什么两份实现：本 module（`zerg-build`）**✗ 不 import** 被它构建的 core / shared（决-06 · 鸡生蛋深度 1）
//
//	⇒ 拿不到门74 的遍历器。两份的**逐字一致**由门74 的「正控」自证：`make build` 之后同树现算 fp
//	与这里写下的 `src_fp` 逐字相等；不一致 ⇒ 面B 判红（正是负控一那一格）。改这里的遍历口径 = 改判据，
//	✗ 别只改一边。
//
// ★ 算不出（不是 git 仓 / git 不可用 / 件读不了）⇒ **不写该键**并打一行告警（✗ 静默省略：
//
//	门74 会据此回退 mtime，而回退会明写「回退：制品无 src_fp」——两边都不许让人以为内容面已判过）。
//
// ── 清单面（P4b · 2026-10-29）：`src_fp` 只记「摘要 + 件数」，**记不下「该是哪 915 件」** ──
// 病（实测）：`repo commit --only` 把索引物化到 `<仓外同级>/.zerg-gate-idx-*`（`materializeIndex`
// 跑 `git checkout-index -a` ⇒ **只带索引里的件**）。物化树少带 1 件（在盘未入库的那件）时，
// 门74 拿「判树自己的名单」现算 ⇒ 件数 914 ≠ 记录 915 ⇒ 判「分离（内容面不符）」= **假红**
// （同一棵树在工作树上 rc=0）。根因：门侧无法知道「该是哪 915 件」⇒ 少一件就无从分辨
// 「物化器没带」还是「输入面真删了」。
//
// ⇒ 构建侧除 `src_fp`/`src_fp_files` 外**再落清单**：`bin/build-info.src-fp-names.txt`
// （每行 `<blob sha>	<posix 相对路径>`，按路径升序，LF 结尾）+ `build-info.json` 里两枚指针
// `src_fp_names_sha256`（该文件的 sha256）与 `src_fp_names_files`（件数）。
//
//	· 为什么落**件**而不是塞进 `build-info.json`：那个 json 被 shell / 升级器整读（`tr -d '\n'` 一类），
//	  900+ 件名的数组会把 269B 的记录撑到 100KB ⇒ 单独一件、按摘要钉住，谁都能回放（`git hash-object --stdin-paths`）。
//	· 为什么每行带 blob sha：门侧要能**逐件点名**「哪一件内容变了」（只给名单只能看出「不符」、点不出名）。
//	· 落点 = 记录所在目录（`bin/`，`--dist` 档为 `dist/<version>/`）⇒ 记录与清单永远同进同出。
//	· ✗ 算不出就不写（与 `src_fp` 同一条规矩）：门74 会明写「回退：记录无清单」。
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	srcFPKey      = "src_fp"
	srcFPFilesKey = "src_fp_files"
	srcFPPrefix   = "sha256:"
	srcFPToolWait = 60 // 秒（批量 hash-object 的墙钟上限）

	// 清单面的两枚指针键 + 清单件文件名（与门74 侧 `check_artifact_source_parity_srcfp.go` 逐字同）。
	srcFPNamesSHAKey   = "src_fp_names_sha256"
	srcFPNamesFilesKey = "src_fp_names_files"
	srcFPNamesFileName = "build-info.src-fp-names.txt"
)

// srcFPDetail 一趟算清三样：内容指纹 + 件数 + **清单本体**（排序后的相对路径与逐位对应的 blob sha）。
// ★ 三者必须同出一趟：分两趟算（先算 fp 再算名单）在「边算边改」的树上会自相矛盾，
// 而门侧拿清单重算 fp 时必须逐字等于记录里的 `src_fp`（不一致 ⇒ 门侧判「清单不可回放」并回退）。
type srcFPDetail struct {
	FP    string
	Files int
	Names []string
	Blobs []string
}

var srcFPInputRoots = []string{"core", "shared"}

var srcFPSkipDirNames = map[string]bool{
	".git": true, "__pycache__": true, "node_modules": true, "target": true, "testdata": true,
}

// srcFPEmbedRE —— 源码嵌入口径（与门74 侧同名正则在**语义**上逐字同）。
var srcFPEmbedRE = regexp.MustCompile(`^\s*//go:embed\s+(.+?)\s*$`)

// computeSrcFPDetail 同一次取数产出「指纹 + 件数 + 清单」—— 门侧要用清单重算这枚指纹，
// 所以三者必须来自**同一趟**（见 srcFPDetail 的注释）。
func computeSrcFPDetail(root string) (srcFPDetail, error) {
	rels, _, err := srcFPFaceRel(root)
	if err != nil {
		return srcFPDetail{}, err
	}
	if len(rels) == 0 {
		return srcFPDetail{}, fmt.Errorf("输入面空转（core/shared 下 0 件）")
	}
	blobs, err := srcFPBlobSHAs(root, rels)
	if err != nil {
		return srcFPDetail{}, err
	}
	return srcFPDetail{FP: srcFPFingerprint(rels, blobs), Files: len(rels), Names: rels, Blobs: blobs}, nil
}

// srcFPFingerprint 把「路径 + blob sha」序列折成摘要串（口径见文件头：路径 0 字节 sha，
// 按条目字节序排序、`\n` 连接、无尾换行；`sha256:` 前缀）。
// ★ 门74 侧 `aspSrcFingerprint` 是同一算法的另一份实现（两侧逐字同构，由正控自证）。
func srcFPFingerprint(rels, blobs []string) string {
	items := make([]string, len(rels))
	for i := range rels {
		items[i] = rels[i] + "\x00" + blobs[i]
	}
	sort.Strings(items)
	sum := sha256.Sum256([]byte(strings.Join(items, "\n")))
	return srcFPPrefix + hex.EncodeToString(sum[:])
}

// srcFPNamesBody 清单件正文：每行 `<blob sha>	<posix 相对路径>`，**按路径升序**，LF 结尾（末行也带）。
// ★ 用 TAB 分隔（路径里可以有空格，不能按空白切）；拒绝含 TAB/换行的路径（会错位 ⇒ 宁可不写）。
func srcFPNamesBody(d srcFPDetail) ([]byte, error) {
	var b bytes.Buffer
	for i, n := range d.Names {
		if strings.ContainsAny(n, "	\r\n") {
			return nil, fmt.Errorf("输入面路径含 TAB/换行（%q）⇒ 清单件会错位，✗ 不写可疑清单", n)
		}
		b.WriteString(d.Blobs[i])
		b.WriteByte('	')
		b.WriteString(n)
		b.WriteByte('\n')
	}
	return b.Bytes(), nil
}

// writeSrcFPNames 把清单落成 `<dir>/build-info.src-fp-names.txt` ⇒ (该文件的 sha256, 件数, 错误)。
// 落点 = 记录所在目录（`bin/`，`--dist` 档 `dist/<version>/`）⇒ 记录与清单同进同出；
// 先写清单再写记录 ⇒ 记录里出现指针时清单**一定已在盘**（反序会出现「指针在、件不在」的悬空记录）。
func writeSrcFPNames(dir string, d srcFPDetail) (string, int, error) {
	body, err := srcFPNamesBody(d)
	if err != nil {
		return "", 0, err
	}
	sum := sha256.Sum256(body)
	p := filepath.Join(dir, srcFPNamesFileName)
	if err := os.WriteFile(p, body, 0o644); err != nil {
		return "", 0, fmt.Errorf("写 %s 失败：%v", srcFPNamesFileName, err)
	}
	return srcFPPrefix + hex.EncodeToString(sum[:]), len(d.Names), nil
}

// srcFPFaceRel 现读输入面 ⇒ 排好序的 posix 相对路径（+ 其中的资产件数，仅用于日志）。
func srcFPFaceRel(root string) ([]string, int, error) {
	uniq := map[string]bool{}
	embeds := map[string]bool{}
	for _, rel := range srcFPInputRoots {
		base := filepath.Join(root, rel)
		fi, err := os.Stat(base)
		if err != nil || !fi.IsDir() {
			continue
		}
		if err := srcFPWalk(base, func(dir string, names []string) error {
			for _, fn := range names {
				if strings.HasPrefix(fn, ".") || strings.HasPrefix(fn, "_") {
					continue
				}
				if strings.HasSuffix(fn, "_test.go") {
					continue
				}
				p := filepath.Join(dir, fn)
				switch {
				case strings.HasSuffix(fn, ".go"):
					uniq[p] = true
					data, rerr := os.ReadFile(p)
					if rerr != nil {
						return fmt.Errorf("读不了输入面件 %s：%v（✗ 不静默少算一个件）", srcFPRel(root, p), rerr)
					}
					for _, line := range strings.Split(string(data), "\n") {
						m := srcFPEmbedRE.FindStringSubmatch(strings.TrimSuffix(line, "\r"))
						if m == nil {
							continue
						}
						for _, tok := range strings.Fields(m[1]) {
							for _, hit := range srcFPGlob(filepath.Join(dir, tok)) {
								if st, serr := os.Stat(hit); serr == nil && !st.IsDir() {
									embeds[hit] = true
									uniq[hit] = true
								}
							}
						}
					}
				case fn == "go.mod" || fn == "go.sum":
					uniq[p] = true
				}
			}
			return nil
		}); err != nil {
			return nil, 0, err
		}
	}
	rels := make([]string, 0, len(uniq))
	for p := range uniq {
		rels = append(rels, srcFPRel(root, p))
	}
	sort.Strings(rels)
	return rels, len(embeds), nil
}

// srcFPRel —— 相对仓根的 posix 路径（指纹里的「路径」这一格）。
func srcFPRel(root, p string) string {
	r, err := filepath.Rel(root, p)
	if err != nil {
		return filepath.ToSlash(p)
	}
	return filepath.ToSlash(r)
}

// srcFPWalk 复刻门74 侧的遍历面：readdir 原序 · 只下发**当前层文件**，再按原序逐子目录下钻；
// 目录名 ∈ 剪枝集或以 `.` / `_` 开头 ⇒ 不下钻；指向目录的符号链接**不下钻**（followlinks=False 同义）。
func srcFPWalk(top string, visit func(dir string, names []string) error) error {
	f, err := os.Open(top)
	if err != nil {
		return fmt.Errorf("读不了目录 %s：%v", top, err)
	}
	ents, err := f.ReadDir(-1)
	_ = f.Close()
	if err != nil {
		return fmt.Errorf("列不了目录 %s：%v", top, err)
	}
	names := make([]string, 0, len(ents))
	var descend []string
	for _, e := range ents {
		p := filepath.Join(top, e.Name())
		fi, serr := os.Stat(p) // 跟随符号链接（与门74 侧一致）
		if serr == nil && fi.IsDir() {
			if li, lerr := os.Lstat(p); lerr != nil || li.Mode()&os.ModeSymlink == 0 {
				descend = append(descend, e.Name())
			}
			continue
		}
		names = append(names, e.Name())
	}
	if err := visit(top, names); err != nil {
		return err
	}
	for _, d := range descend {
		if srcFPSkipDirNames[d] || strings.HasPrefix(d, ".") || strings.HasPrefix(d, "_") {
			continue
		}
		if err := srcFPWalk(filepath.Join(top, d), visit); err != nil {
			return err
		}
	}
	return nil
}

// srcFPBlobSHAs 逐件取 `git hash-object` 的 blob sha（一次批量 · 顺序与 rels 逐位对应）。
func srcFPBlobSHAs(root string, rels []string) ([]string, error) {
	if len(rels) == 0 {
		return nil, nil
	}
	for _, r := range rels {
		if strings.ContainsAny(r, "\r\n") {
			return nil, fmt.Errorf("输入面路径含换行（%q）⇒ 批量形态会错位、逐件形态又不划算，✗ 不写可疑指纹", r)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), srcFPToolWait*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", root, "hash-object", "--stdin-paths")
	cmd.Stdin = strings.NewReader(strings.Join(rels, "\n") + "\n")
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git hash-object 失败：%v（%s）", err, strings.TrimSpace(se.String()))
	}
	out := strings.TrimSuffix(so.String(), "\n")
	if out == "" {
		return nil, fmt.Errorf("git hash-object 无输出（输入 %d 件）", len(rels))
	}
	lines := strings.Split(out, "\n")
	if len(lines) != len(rels) {
		return nil, fmt.Errorf("git hash-object 回 %d 行 ≠ 输入 %d 件 ⇒ 不拿错位的 sha 当指纹", len(lines), len(rels))
	}
	return lines, nil
}

// ── 资产点法的 glob（门74 侧同名实现的同构副本：py glob 逐段展开 · 非递归 · 隐藏项规则）──

func srcFPHasMagic(s string) bool { return strings.ContainsAny(s, "*?[") }

func srcFPGlob(pattern string) []string {
	if !srcFPHasMagic(pattern) {
		if _, err := os.Lstat(pattern); err == nil {
			return []string{pattern}
		}
		return nil
	}
	abs := strings.HasPrefix(pattern, "/")
	segs := strings.Split(pattern, "/")
	if abs {
		segs = segs[1:]
	}
	dirs := []string{""}
	if abs {
		dirs = []string{"/"}
	}
	for _, seg := range segs {
		var next []string
		for _, d := range dirs {
			if !srcFPHasMagic(seg) {
				p := srcFPJoin(d, seg)
				if _, err := os.Lstat(p); err == nil {
					next = append(next, p)
				}
				continue
			}
			hidden := strings.HasPrefix(seg, ".")
			for _, nm := range srcFPReaddirNames(d) {
				if !hidden && strings.HasPrefix(nm, ".") {
					continue
				}
				if srcFPFnmatch([]rune(nm), []rune(seg)) {
					next = append(next, srcFPJoin(d, nm))
				}
			}
		}
		dirs = next
	}
	return dirs
}

// srcFPJoin 与门74 侧的 posix join 同义（空段保分隔符 · 后段绝对则丢弃前段）。
func srcFPJoin(parts ...string) string {
	out := ""
	for _, p := range parts {
		switch {
		case p == "":
			if out == "" || strings.HasSuffix(out, "/") {
				continue
			}
			out += "/"
		case strings.HasPrefix(p, "/"):
			out = p
		case out == "" || strings.HasSuffix(out, "/"):
			out += p
		default:
			out += "/" + p
		}
	}
	return out
}

func srcFPReaddirNames(dir string) []string {
	target := dir
	if target == "" {
		target = "."
	}
	f, err := os.Open(target)
	if err != nil {
		return nil
	}
	ents, err := f.ReadDir(-1)
	_ = f.Close()
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(ents))
	for _, e := range ents {
		names = append(names, e.Name())
	}
	return names
}

func srcFPFnmatch(n, p []rune) bool {
	for len(p) > 0 {
		switch p[0] {
		case '*':
			for len(p) > 0 && p[0] == '*' {
				p = p[1:]
			}
			if len(p) == 0 {
				return true
			}
			for i := 0; i <= len(n); i++ {
				if srcFPFnmatch(n[i:], p) {
					return true
				}
			}
			return false
		case '?':
			if len(n) == 0 {
				return false
			}
			n, p = n[1:], p[1:]
		case '[':
			if len(n) == 0 {
				return false
			}
			matched, rest, ok := srcFPMatchClass(n[0], p)
			if !ok {
				if n[0] != '[' {
					return false
				}
				n, p = n[1:], p[1:]
				continue
			}
			if !matched {
				return false
			}
			n, p = n[1:], rest
		default:
			if len(n) == 0 || n[0] != p[0] {
				return false
			}
			n, p = n[1:], p[1:]
		}
	}
	return len(n) == 0
}

func srcFPMatchClass(c rune, p []rune) (bool, []rune, bool) {
	i := 1
	neg := false
	if i < len(p) && (p[i] == '!' || p[i] == '^') {
		neg = true
		i++
	}
	matched := false
	if i < len(p) && p[i] == ']' {
		if c == ']' {
			matched = true
		}
		i++
	}
	for i < len(p) && p[i] != ']' {
		lo := p[i]
		if i+2 < len(p) && p[i+1] == '-' && p[i+2] != ']' {
			hi := p[i+2]
			if c >= lo && c <= hi {
				matched = true
			}
			i += 3
			continue
		}
		if c == lo {
			matched = true
		}
		i++
	}
	if i >= len(p) {
		return false, nil, false
	}
	return matched != neg, p[i+1:], true
}
