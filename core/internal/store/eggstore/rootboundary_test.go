package eggstore

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ─────────── #93 修 · 根边界四格（★ 这四格是「修法对不对」的全部判据面）───────────
//
// 四格的读法：① 与 ④ 是**放宽**那一侧（真实环境的链不许误拒），② 与 ③ 是**收紧**那一侧
// （库内的链一层都不许过）。★ 四格必须**同时**成立 —— 只绿放宽那一侧 = 把防护拆了，
// 只绿收紧那一侧 = 把真实环境当攻击（就是本修之前的 11 条红）。
//
// 口径（见 safefs.go 文件头）：边界不靠「哪一段是根」（未知量），靠一条可核验的性质 ——
// 一段目录「不是我的 + 我写不进去」⇒ 我在那里造不出链 ⇒ 那里的链只可能是系统放的（`/var`）。

// rbSandbox 库根 / 库外两块地。
type rbSandbox struct {
	t       *testing.T
	root    string // 卵库根（已解析，攻击面在其内）
	outside string // 库外（受害者）
}

func newRBSandbox(t *testing.T) *rbSandbox {
	t.Helper()
	// 库根本身按「已解析」造：本格要验的是**库内**的链，不是根这一截的链（那是格④）。
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("解开临时目录的链失败：%v", err)
	}
	sb := &rbSandbox{t: t, root: filepath.Join(base, "rbroot"), outside: filepath.Join(base, "rboutside")}
	for _, d := range []string{sb.root, sb.outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("建格目录失败：%v", err)
		}
	}
	return sb
}

// outsideListing 库外全树的「件名 → 内容长度」指纹（判「库外有没有被动过」）。
func (sb *rbSandbox) outsideListing() string {
	sb.t.Helper()
	var lines []string
	err := filepath.Walk(sb.outside, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(sb.outside, p)
		if rel == "." {
			return nil
		}
		if fi.IsDir() {
			lines = append(lines, rel+"/")
			return nil
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			lines = append(lines, rel+"->link")
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		lines = append(lines, rel+":"+strings.Repeat("x", len(b)))
		return nil
	})
	if err != nil {
		sb.t.Fatalf("取库外指纹失败：%v", err)
	}
	return strings.Join(lines, ",")
}

// ─────────────────────────── 格①：`t.TempDir()` 下写端点全通 ───────────────────────────

func TestRootBoundaryCell1TempDirWritesPass(t *testing.T) {
	// ★ 故意用**未解析**的 t.TempDir()：真实环境里它就是 `/var/folders/…`（`/var` 是链）。
	// 之前的实现从这里就开始拒（`路径含符号链接…: var`），11 条红全出在这一格。
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatalf("格① Open 失败：%v", err)
	}
	// 落件（openWriteNoFollow + renameNoFollow + mkdirAllNoFollow + fsyncDirNoFollow）
	dst := filepath.Join(st.Root, "eggs", "cell1.egg")
	res, err := LandFile(dst, strings.NewReader("CELL1-PAYLOAD"), LandOptions{ChunkSize: 4})
	if err != nil {
		t.Fatalf("格① 落地被拒（写端点没全通）：%v", err)
	}
	// 名册 + 审计（writeFileAtomic 面）
	if err := st.Register(Egg{Name: "cell1", SHA256: res.SHA256, Path: dst, Bytes: res.Bytes,
		State: StateVerified, Complete: true, Blocks: res.Blocks}); err != nil {
		t.Fatalf("格① 登记被拒：%v", err)
	}
	// 完工标记（createTempNoFollow + renameNoFollow 面）
	if err := WriteDoneMarker(filepath.Join(st.Root, "exp"), DoneMarker{SHA256: "aa", Blocks: 1}); err != nil {
		t.Fatalf("格① 写完工标记被拒：%v", err)
	}
	// CoW 展开（guardWriteTarget + clonefile/io.Copy 面）
	cw, err := CloneWholeFile(filepath.Join(st.Root, "exp2", "clone.bin"), dst, CowOptions{})
	if err != nil {
		t.Fatalf("格① 整文件展开被拒：%v", err)
	}
	// 硬链（linkNoFollow 面）
	if err := HardlinkShare(filepath.Join(st.Root, "exp3", "link.bin"), dst); err != nil {
		t.Fatalf("格① 硬链被拒：%v", err)
	}
	// 删（removeNoFollow 面）
	if err := removeNoFollow(filepath.Join(st.Root, "exp3", "link.bin")); err != nil {
		t.Fatalf("格① 删件被拒：%v", err)
	}
	if _, err := os.Stat(dst); err != nil {
		t.Fatalf("格① 终名不在盘：%v", err)
	}
	t.Logf("格① rc=0（写端点全通）· 根=%s · 块=%d · sha16=%s · CoW 档=%s tier=%s",
		st.Root, res.Blocks, res.SHA256[:16], cw.Tier, cw.Tier)
}

// ────────────────── 格②：`root/eggs → 库外`（库内一层链）必须拒 ──────────────────

func TestRootBoundaryCell2RootLinkRefused(t *testing.T) {
	sb := newRBSandbox(t)
	outDir := filepath.Join(sb.outside, "eggsdir")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("%v", err)
	}
	if err := os.Symlink(outDir, filepath.Join(sb.root, "eggs")); err != nil {
		t.Fatalf("造库内链失败：%v", err)
	}
	before := sb.outsideListing()

	_, err := LandFile(filepath.Join(sb.root, "eggs", "out.egg"), strings.NewReader("PWNED"), LandOptions{})
	if err == nil || !errors.Is(err, ErrSymlinkRefused) {
		t.Fatalf("格② rc≠0：库内链**没被拒**（err=%v）⇒ 防护失效", err)
	}
	if after := sb.outsideListing(); after != before {
		t.Fatalf("格② 库外被动过：%s → %s", before, after)
	}
	t.Logf("格② rc=0（库内链被拒）· err=%v", err)
}

// ────────────── 格③：库内中间层链（`root/a/b`，`a` 是链）必须拒 ──────────────

func TestRootBoundaryCell3MidLayerLinkRefused(t *testing.T) {
	sb := newRBSandbox(t)
	outDir := filepath.Join(sb.outside, "mid")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("%v", err)
	}
	// root/a 是链；落点是 root/a/b/out.egg ⇒ b 会「在库外」被建出来（若放跑）
	if err := os.Symlink(outDir, filepath.Join(sb.root, "a")); err != nil {
		t.Fatalf("造中间层链失败：%v", err)
	}
	before := sb.outsideListing()

	_, err := LandFile(filepath.Join(sb.root, "a", "b", "out.egg"), strings.NewReader("PWNED"), LandOptions{})
	if err == nil || !errors.Is(err, ErrSymlinkRefused) {
		t.Fatalf("格③ rc≠0：中间层链**没被拒**（err=%v）⇒ 逐分量走法漏了一层", err)
	}
	// 建目录面也要拒（mkdirAllNoFollow 独自一格）
	if merr := mkdirAllNoFollow(filepath.Join(sb.root, "a", "c"), 0o755); merr == nil || !errors.Is(merr, ErrSymlinkRefused) {
		t.Fatalf("格③ mkdirAllNoFollow 没拒中间层链（err=%v）", merr)
	}
	if after := sb.outsideListing(); after != before {
		t.Fatalf("格③ 库外被动过：%s → %s", before, after)
	}
	t.Logf("格③ rc=0（中间层链被拒）· err=%v", err)
}

// ───────────── 格④：根本身在链接下（macOS 的 `/var`）不拒 + 声明根的链可解析 ─────────────

func TestRootBoundaryCell4RootUnderLinkPasses(t *testing.T) {
	// ④-a 系统前缀：真实环境的 t.TempDir() = `/var/folders/…`，`/var` 是链 ⇒ 必须不拒。
	dir := t.TempDir()
	a, err := anchorOf(filepath.Join(dir, "x"))
	if err != nil {
		t.Fatalf("格④ 算边界失败：%v", err)
	}
	if a.dir == "/" && filepath.IsAbs(dir) && strings.HasPrefix(dir, "/var/") {
		t.Fatalf("格④ 边界落在了 `/`：`/var` 这一层没被认成系统前缀（a.dir=%s）", a.dir)
	}
	dst := filepath.Join(dir, "c4", "out.egg")
	if _, err := LandFile(dst, strings.NewReader("CELL4"), LandOptions{}); err != nil {
		t.Fatalf("格④ 根本身在 `/var` 下时写端点被拒（这就是 11 条红的形态）：%v", err)
	}
	if _, err := os.Stat(dst); err != nil {
		t.Fatalf("格④ 终名不在盘：%v", err)
	}

	// ④-b 声明根：库根落在**用户自己的链**下 ⇒ `Open` 把根解析成真路径，写照样通。
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("%v", err)
	}
	realRoot := filepath.Join(base, "realstore")
	if err := os.MkdirAll(realRoot, 0o755); err != nil {
		t.Fatalf("%v", err)
	}
	linkRoot := filepath.Join(base, "linkstore")
	if err := os.Symlink(realRoot, linkRoot); err != nil {
		t.Fatalf("%v", err)
	}
	st, err := Open(linkRoot)
	if err != nil {
		t.Fatalf("格④ 打开「根是链」的库失败：%v", err)
	}
	if st.Root != realRoot {
		t.Fatalf("格④ 库根没被解析成真路径：%s（期望 %s）", st.Root, realRoot)
	}
	if _, err := LandFile(filepath.Join(st.Root, "x.egg"), strings.NewReader("CELL4B"), LandOptions{}); err != nil {
		t.Fatalf("格④ 声明根下的落地被拒：%v", err)
	}

	// ④-负控 **不许**顺手把「库内的链」也当成可解析：同一个库，根之内再放一条链 ⇒ 仍拒。
	if err := os.Symlink(filepath.Join(base, "rbvictim"), filepath.Join(realRoot, "inner")); err != nil {
		t.Fatalf("%v", err)
	}
	if _, err := LandFile(filepath.Join(st.Root, "inner", "y.egg"), strings.NewReader("PWNED"), LandOptions{}); err == nil ||
		!errors.Is(err, ErrSymlinkRefused) {
		t.Fatalf("格④-负控：声明根之后，库内的链被放跑了（err=%v）", err)
	}
	t.Logf("格④ rc=0（/var 不拒 · 声明根解析到 %s · 库内链仍拒）· 边界=%s", st.Root, a.dir)
}
