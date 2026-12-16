package blob

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// ─────────────────────── 3c · 硬链接农场 ───────────────────────
//
// 病：一个茧要看见 N 件数据，如果按「每件一个 bind mount」做，挂载点 = N；
// 本机实测 mount 天花板 ≈1k，而先撞墙的是 `diskimages-helper` 进程/内存（12.6 MB/个）
// ⇒ N 个挂载点不可行。
//
// 解：**每 ns 一个视图目录，视图里的每件都是 CAS 对象的一条硬链** ⇒ 挂载点 N→1。
// macOS 没有 bind/nullfs/unionfs，跨卷硬链 EXDEV ⇒ 硬链农场是唯一实现（不是优化）。
//
// ★ 件级原子、集级不原子（今夜实测）：N 条硬链之间没有事务。所以视图**先建在
// `gen-*` 临时目录里，建完再 rename 换根**（实测 5.2 ms）—— 读方要么看到旧整套，
// 要么看到新整套，看不到半套。换根窗口里同一对象的 nlink 会到 3
// （CAS + 旧视图 + 新视图），GC 必须容忍（见 gc.go：nlink>1 只当提示）。
//
// ★ 崩溃面：换根是**两次 rename**（旧 view→retired，gen→view），中间崩溃会留下
// 「没有 view，但有 retired 和完整 gen」。`Recover` 负责把最新完整的一套扶正 ——
// 这是「集级不原子」的必修成本，不是可选项。

// ViewManifest —— 视图自描述（落在视图目录里，`.zerg-view.json`）。它让「这套视图完不完整」
// 可以被**现读**判定，而不是靠调用方记得。
type ViewManifest struct {
	NS      string   `json:"ns"`
	Count   int      `json:"count"`
	BuiltAt int64    `json:"built_at"`
	Shas    []string `json:"shas"`
}

const viewManifestName = ".zerg-view.json"

// Farm —— 一个数据根下的视图农场。
type Farm struct {
	DataRoot string
	Store    *Store
	Now      func() time.Time
	Warnf    func(format string, args ...any)

	// testHook —— 只在包内测试里用：在「链完 / 换根前」插一脚，用来制造换根窗口。
	testHook func(stage string)
}

// NewFarm —— 绑定数据根（与 CAS 同卷时零拷贝；不同卷退化 copy 并打警告）。
func NewFarm(dataRoot string, s *Store) (*Farm, error) {
	if strings.TrimSpace(dataRoot) == "" || s == nil {
		return nil, fmt.Errorf("blob: farm 要数据根与 CAS")
	}
	abs, err := filepath.Abs(dataRoot)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return nil, err
	}
	return &Farm{DataRoot: abs, Store: s, Now: time.Now, Warnf: s.Warnf}, nil
}

func (f *Farm) now() time.Time {
	if f.Now != nil {
		return f.Now()
	}
	return time.Now()
}

func (f *Farm) warnf(format string, args ...any) {
	if f.Warnf != nil {
		f.Warnf(format, args...)
	}
}

// ViewPath —— 茧内可见目录对应的宿主路径（挂载源）。★ 它**不在** CAS 根下。
func (f *Farm) ViewPath(ns string) string { return filepath.Join(f.DataRoot, ns, "view") }

func (f *Farm) nsRoot(ns string) (string, error) {
	if !nameRe.MatchString(ns) {
		return "", fmt.Errorf("blob: 命名空间非法 %q", ns)
	}
	return filepath.Join(f.DataRoot, ns), nil
}

// BuildResult —— 一次建视图的读数。SwapMS 是换根窗口的长度（两次 rename + fsync）。
type BuildResult struct {
	NS       string   `json:"ns"`
	Links    int      `json:"links"`
	Copied   int      `json:"copied"`
	Total    int      `json:"total"`
	SwapMS   float64  `json:"swap_ms"`
	View     string   `json:"view"`
	Warnings []string `json:"warnings,omitempty"`
}

// BuildView —— 把 shas 建成 ns 的新视图并换根。
//
// 失败语义：**旧视图一分不动**（新 gen 目录清掉），调用方拿到的错误不会留下半套。
func (f *Farm) BuildView(ns string, shas []string) (BuildResult, error) {
	root, err := f.nsRoot(ns)
	if err != nil {
		return BuildResult{}, err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return BuildResult{}, err
	}
	uniq, err := dedupeShas(shas)
	if err != nil {
		return BuildResult{}, err
	}
	// 先全量核在盘：少一件就整次拒建（✗ 建一套缺件的视图 —— 那比不建更坏）。
	for _, sha := range uniq {
		st, err := f.Store.Stat(sha)
		if err != nil {
			return BuildResult{}, err
		}
		if !st.Present {
			return BuildResult{}, fmt.Errorf("blob: 建视图缺件 %s（CAS 里没有）⇒ 整次拒建", sha)
		}
	}

	gen := filepath.Join(root, fmt.Sprintf("gen-%d-%d", f.now().UnixNano(), os.Getpid()))
	if err := os.Mkdir(gen, 0o755); err != nil {
		return BuildResult{}, err
	}
	ok := false
	defer func() {
		if !ok {
			os.RemoveAll(gen)
		}
	}()

	casDev, err := devOf(f.Store.Root)
	if err != nil {
		return BuildResult{}, err
	}
	viewDev, err := devOf(root)
	if err != nil {
		return BuildResult{}, err
	}
	sameVol := casDev == viewDev
	res := BuildResult{NS: ns, Total: len(uniq), View: f.ViewPath(ns)}
	if !sameVol {
		msg := fmt.Sprintf("数据根与 CAS 不同卷（%s）⇒ 硬链不可用，退化 copy（多占 %d 件字节）",
			root, len(uniq))
		res.Warnings = append(res.Warnings, msg)
		f.warnf("%s", msg)
	}

	for _, sha := range uniq {
		if f.testHook != nil {
			f.testHook("linking") // 注入点：kill 落在 N 条链中间
		}
		src, err := f.Store.ObjectPath(sha)
		if err != nil {
			return BuildResult{}, err
		}
		dst := filepath.Join(gen, sha)
		if sameVol {
			if err := os.Link(src, dst); err != nil {
				if errors.Is(err, syscall.EXDEV) {
					// 判定与落链之间卷被换掉：按 copy 兜底，但必须吭声。
					msg := fmt.Sprintf("硬链 %s 返回 EXDEV ⇒ 退化 copy（同一次建视图内卷发生变化）", sha)
					res.Warnings = append(res.Warnings, msg)
					f.warnf("%s", msg)
					if cerr := copyFile(src, dst); cerr != nil {
						return BuildResult{}, cerr
					}
					res.Copied++
					continue
				}
				return BuildResult{}, fmt.Errorf("blob: 硬链 %s：%w", sha, err)
			}
			res.Links++
			continue
		}
		if err := copyFile(src, dst); err != nil {
			return BuildResult{}, err
		}
		res.Copied++
	}

	man := ViewManifest{NS: ns, Count: len(uniq), BuiltAt: f.now().UnixNano(), Shas: uniq}
	b, _ := json.Marshal(man)
	if err := os.WriteFile(filepath.Join(gen, viewManifestName), b, 0o444); err != nil {
		return BuildResult{}, err
	}
	if err := fsyncDir(gen); err != nil {
		return BuildResult{}, err
	}
	if f.testHook != nil {
		f.testHook("linked")
	}

	// ── 换根：两次 rename；窗口内 nlink 可到 3，读者看到的是旧或新，不会半套 ──
	live := f.ViewPath(ns)
	retired := filepath.Join(root, fmt.Sprintf("retired-%d", f.now().UnixNano()))
	t0 := time.Now()
	if _, err := os.Lstat(live); err == nil {
		if err := os.Rename(live, retired); err != nil {
			return BuildResult{}, fmt.Errorf("blob: 退旧视图失败：%w", err)
		}
		if f.testHook != nil {
			f.testHook("old-retired") // 注入点：live 已退、gen 还没扶正（集级不原子的正中间）
		}
	}
	if err := os.Rename(gen, live); err != nil {
		// 扶回旧视图：宁可回到旧整套，也不留「没有视图」。
		if _, serr := os.Lstat(retired); serr == nil {
			_ = os.Rename(retired, live)
		}
		return BuildResult{}, fmt.Errorf("blob: 换根失败：%w", err)
	}
	if err := fsyncDir(root); err != nil {
		return BuildResult{}, err
	}
	res.SwapMS = float64(time.Since(t0).Microseconds()) / 1000.0
	ok = true

	if retired != "" {
		if _, err := os.Lstat(retired); err == nil {
			if err := os.RemoveAll(retired); err != nil {
				f.warnf("旧视图 %s 删不掉（不影响新视图）：%v", retired, err)
			}
		}
	}
	return res, nil
}

// Recover —— 把「最新一套完整视图」扶正；返回做了什么（`live` / `restored:<dir>` / `none`）。
//
// 何时需要：换根两步 rename 之间被杀（kill -9 / 掉电）。此时 live 可能不在，
// retired 与 gen 都在。选**最新且完整**的一套扶正；残缺的 gen 直接清掉。
func (f *Farm) Recover(ns string) (string, error) {
	root, err := f.nsRoot(ns)
	if err != nil {
		return "", err
	}
	live := f.ViewPath(ns)
	if viewComplete(live) {
		// 已有完整视图：清掉崩溃留下的 gen-*/retired-*（它们是半成品或旧套）。
		f.cleanStale(root, live)
		return "live", nil
	}
	type cand struct {
		path string
		mod  time.Time
	}
	var cands []cand
	ents, err := os.ReadDir(root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "none", nil
		}
		return "", err
	}
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		n := e.Name()
		if !strings.HasPrefix(n, "gen-") && !strings.HasPrefix(n, "retired-") {
			continue
		}
		p := filepath.Join(root, n)
		if !viewComplete(p) {
			_ = os.RemoveAll(p) // 半套一律清掉：留着只会被下一次崩溃误选
			continue
		}
		info, ierr := e.Info()
		if ierr != nil {
			continue
		}
		cands = append(cands, cand{p, info.ModTime()})
	}
	if len(cands) == 0 {
		return "none", nil
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].mod.After(cands[j].mod) })
	best := cands[0].path
	if _, err := os.Lstat(live); err == nil {
		// live 在但不完整（半套）：先挪开再扶正，避免 rename 到非空目录。
		if err := os.Rename(live, filepath.Join(root, fmt.Sprintf("broken-%d", f.now().UnixNano()))); err != nil {
			return "", err
		}
	}
	if err := os.Rename(best, live); err != nil {
		return "", fmt.Errorf("blob: 扶正视图失败：%w", err)
	}
	if err := fsyncDir(root); err != nil {
		return "", err
	}
	f.cleanStale(root, live)
	return "restored:" + filepath.Base(best), nil
}

func (f *Farm) cleanStale(root, live string) {
	ents, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		n := e.Name()
		if !strings.HasPrefix(n, "gen-") && !strings.HasPrefix(n, "retired-") && !strings.HasPrefix(n, "broken-") {
			continue
		}
		_ = os.RemoveAll(filepath.Join(root, n))
	}
}

// viewComplete —— 现读判「这一套是不是完整」：清单在、count 对、每件都是普通文件且名字是 sha。
func viewComplete(dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, viewManifestName))
	if err != nil {
		return false
	}
	var m ViewManifest
	if err := json.Unmarshal(b, &m); err != nil {
		return false
	}
	if m.Count != len(m.Shas) || m.Count == 0 {
		return false
	}
	n := 0
	ents, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range ents {
		if e.Name() == viewManifestName {
			continue
		}
		if !shaRe.MatchString(e.Name()) {
			return false
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			return false
		}
		n++
	}
	return n == m.Count
}

// ReadViewManifest —— 读现读视图清单（`cocoon status`/排障用）。
func (f *Farm) ReadViewManifest(ns string) (ViewManifest, error) {
	b, err := os.ReadFile(filepath.Join(f.ViewPath(ns), viewManifestName))
	if err != nil {
		return ViewManifest{}, err
	}
	var m ViewManifest
	err = json.Unmarshal(b, &m)
	return m, err
}

func dedupeShas(in []string) ([]string, error) {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if !shaRe.MatchString(s) {
			return nil, fmt.Errorf("%w: %q", ErrBadSHA, s)
		}
		if seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out, nil
}

// copyFile —— 跨卷退化路径（同卷**不许**走它：硬链才是本单的实现）。
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o444)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(dst)
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		os.Remove(dst)
		return err
	}
	return out.Close()
}

// linkCountInView —— 只给测试用：数视图里某 sha 的硬链数（=nlink）。
func linkCountInView(view, sha string) string {
	n, err := nlinkOf(filepath.Join(view, sha))
	if err != nil {
		return "ERR:" + err.Error()
	}
	return strconv.FormatUint(n, 10)
}
