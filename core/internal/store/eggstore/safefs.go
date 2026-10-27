//go:build unix

package eggstore

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// ───────────────────────── 符号链接防护（#93 · CAS 写/删端点）─────────────────────────
//
// 为什么单开一层：CAS 的落件 / 名册 / 引用格 / 审计 / 展开 五面都直接吃**路径**，
// 而 `os.OpenFile`/`os.CreateTemp`/`os.Rename`/`os.Remove` **一律跟随符号链接**。
// ⇒ 攻击者只要能在卵库里预先放一条链（`<sha>.egg.part` → `~/.zshrc`、`<root>` → 别处、
// 展开目录 → 别处），写入就会**穿出卵库**、落到链指向的任意件上。
//
// ★ 口径（#93 修 · **根边界**）：
//   - **库根之上**那一截可以被解析 —— `/var`、`/tmp` 是 macOS 自己放的链（`/var -> private/var`），
//     库落在 `t.TempDir()`（`/var/folders/…`）下时它不是攻击；
//   - **库根之内**任何一层是链 ⇒ **仍必须拒**（含中间层：`root/a/b`、`a` 是链 ⇒ 拒）。
//
// ✗ 两条错路（都实测过，见 README 的对比）：
//   ① 在 `Open()` 里只 `EvalSymlinks(root)` —— 不够：写端点大多**不经过 `Open`**
//      （`LandFile` / `CloneWholeFile` / `WriteDoneMarker` / `NewAuditLog` …都直接吃路径）；
//   ② 在 `mkdirAllNoFollow` 里解析**最近的已存在祖先** —— **会放跑真攻击**：对 `root/eggs/out.egg`
//      来说「最近已存在祖先」正是 `root/eggs` 那条链本身，解析完就把件写到了库外。
//
// ★ 本件的做法：**边界不猜「哪一段是根」（那是个未知量），而是用一条可核验的性质把边界钉在根之上**：
//
//	一段目录，若它① 不是我建的、② 我也写不进去 ⇒ 我在那里**造不出链** ⇒ 那一层的链只可能是
//	系统/管理员放的（`/var`、`/tmp`、挂点）。而**库根必须是能写的地方**（不然卵存不进去）
//	⇒ 这条性质在库根及其以下**不可能成立** ⇒ 边界天然落在库根之上。
//
// 这不是「放宽判据」，是把「库根之上」换成了它的**充分条件**：被放宽的那一截，威胁模型里的
// 攻击者（能在库里预置链的同用户）根本放不了东西。逐分量走法则从边界目录起，一律
// `openat(O_NOFOLLOW)`（fd 相对、末段与中间层都不跟）——库根之内的链一层都过不去。
//
// ★ 判据面：`noFollowAny` 是 **var 不是 const** —— 负控把它改成 0，逐分量走法就退化成「跟随」，
// 写端点必须当场能往外写，`TestCASWriteEndpointsNoSymlinkEscape` 当场变红（判据不是「写了防御代码」，
// 是「防御真的在拦」）。

// ErrSymlinkRefused 路径解析碰到符号链接 ⇒ 拒（不跟随、不写、不删、不读）。
//
// 这是**语义错**不是 errno：调用方拿 `errors.Is` 判，人面拿它当「拦截层」的名号。
var ErrSymlinkRefused = errors.New("eggstore: 路径含符号链接（根边界之下不许有链）⇒ 拒（不跟随）")

// symlinkErr errno → 语义错（errno 原样挂在链上，`errors.Is` 对 ELOOP/ENOTDIR 也可判）。
//
// ★ 两种 errno 都算「被不跟随挡下」，与仓内先例 `cocoon/rm_darwin.go` 的 `rootErr` 同一口径：
//   - `ELOOP`   —— macOS/Linux 上「不跟随」的主报错面；
//   - `ENOTDIR` —— macOS 上 `openat(O_NOFOLLOW|O_DIRECTORY)` 撞到**目录符号链接**时报的是
//     ENOTDIR 而不是 ELOOP（现读实测）。
//
// 两种都**已经拒了**（refuse 方向），这里只是把「为什么拒」标成可判的语义（`errors.Is` 能穿）。
func symlinkErr(path string, err error) error {
	if errors.Is(err, unix.ELOOP) || errors.Is(err, unix.ENOTDIR) {
		// ★ 把 errno 与**首个不跟的分量**一起带出来（原实现吞掉了 err，排查时只剩一个路径）。
		return fmt.Errorf("%w: %s（%w）", ErrSymlinkRefused, path, err)
	}
	return err
}

// ─────────────────────────────── 根边界 ───────────────────────────────

// anchor 一次走法的根边界：`dir` 之上允许解析链（只可能是系统前缀），
// `comp` 是边界之下的分量（逐个 `openat(O_NOFOLLOW)`，出现链 ⇒ 拒）。
type anchor struct {
	dir  string   // 边界目录（绝对路径）
	comp []string // 边界之下的分量（按路径顺序）
}

// anchorOf 算一条绝对路径的根边界（见文件头「可核验的性质」）。
//
// 走法：从 `/` 起逐分量看 ——
//   - 这个分量**不是链**（真目录/真件）⇒ 边界到此为止（往下全不跟随）；
//   - 是链，但**我们造不出它**（父目录非我所有且对我不可写）⇒ 收进边界，继续（`/var`、`/tmp`）；
//   - 是链，且父目录我们能写 ⇒ 边界到此为止 —— 这条链留在 `comp` 里，走法会当场拒它；
//   - 不存在 ⇒ 边界到此为止（下面都是要新建的段）。
func anchorOf(path string) (anchor, error) {
	abs := path
	if !filepath.IsAbs(abs) {
		a, err := filepath.Abs(abs)
		if err != nil {
			return anchor{}, err
		}
		abs = a
	}
	clean := filepath.Clean(abs)
	comps := splitPathComps(clean)
	dir := string(filepath.Separator)
	i := 0
	for ; i < len(comps); i++ {
		part := comps[i]
		if part == ".." {
			// Clean 之后绝对路径里不该有 `..`；有就是有人想借 fd 相对走法往上爬 ⇒ 拒。
			return anchor{}, fmt.Errorf("%w: %s（含 `..` 分量）", ErrSymlinkRefused, abs)
		}
		cur := filepath.Join(dir, part)
		fi, err := os.Lstat(cur)
		if err != nil {
			break // 不存在 ⇒ 从这里往下都要建 ⇒ 一律不跟随
		}
		if fi.Mode()&os.ModeSymlink == 0 {
			break // 真目录 ⇒ 边界到此为止
		}
		if !trustedSystemLink(dir) {
			break // 这一层我们能造链 ⇒ 这条链留着让走法拒
		}
		dir = cur // 系统链（/var、/tmp、挂点）⇒ 收进边界
	}
	return anchor{dir: dir, comp: comps[i:]}, nil
}

// splitPathComps 绝对路径 → 分量（去掉开头的 `/` 与空段）。
func splitPathComps(clean string) []string {
	var out []string
	for _, p := range strings.Split(strings.TrimPrefix(clean, string(filepath.Separator)), string(filepath.Separator)) {
		if p == "" || p == "." {
			continue
		}
		out = append(out, p)
	}
	return out
}

// trustedSystemLink dir 是不是「我们造不出链」的一层（⇒ 这里的链只可能是系统/管理员放的）。
//
// 两条判据缺一不可：
//   - **组/其他不可写**（`mode & 0o022 == 0`）—— 别人塞不进链；
//   - **不是我的**（`uid != euid`）—— 我的目录就算当前只读，我也能 `chmod` 回来再塞。
//
// ★ root（euid 0）下 uid 判据恒真，只剩可写性一条；这不是漏洞：root 本来就无所不能。
func trustedSystemLink(dir string) bool {
	var st unix.Stat_t
	if err := unix.Stat(dir, &st); err != nil {
		return false
	}
	if st.Mode&0o022 != 0 {
		return false
	}
	if unix.Geteuid() == 0 {
		return true
	}
	return uint32(st.Uid) != uint32(unix.Geteuid())
}

// openAnchorDir 打开边界目录（这一截的链按设计**允许解析**：它们在我们造不出链的那一层）。
func openAnchorDir(a anchor) (int, error) {
	return unix.Open(a.dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
}

// nameOK 是不是**单个分量**的名字。
//
// ★ 这条不是形式主义：`openat(fd, "/abs/path", …)` 会**忽略 `fd`**，`openat(fd, "..", …)` 会
// **往上爬一层** —— 两者都能把 fd 相对走法的边界直接绕掉。走法里凡是要把名字递给 `*at` 的地方，
// 都必须先过这一关。
func nameOK(name string) bool {
	return name != "" && name != "." && name != ".." &&
		!strings.Contains(name, string(filepath.Separator))
}

// noFollowStep 单分量「不跟随」位。
//
// ★ 判据面仍挂在 `noFollowAny` 上（负控只改它一处）：它为 0 ⇒ 这里返回 0 ⇒ 逐分量走法退化成
// 「跟随」⇒ 与「没做防护」等价，写端点当场把内容写到链的另一头。
func noFollowStep() int {
	if noFollowAny == 0 {
		return 0
	}
	return unix.O_NOFOLLOW
}

// nofollowOpenAt fd 相对的**单个名字**（不跟随；单分量 ⇒ `O_NOFOLLOW` 已覆盖该段全路径）。
func nofollowOpenAt(dirfd int, name string, flags int, perm uint32) (int, error) {
	return unix.Openat(dirfd, name, flags|unix.O_CLOEXEC|noFollowStep(), perm)
}

// nofollowOpen 根边界感知的「不跟随开」：从边界目录起逐分量 `openat`，末段用调用方 flags。
//
// 与原实现（整条绝对路径一次 `open(O_NOFOLLOW_ANY)`）的差别只有**起点**：
// 起点从 `/` 挪到「边界目录」⇒ `/var` 那一层不再被当攻击，而库根之内的链一层都过不去。
func nofollowOpen(path string, flags int, perm uint32) (int, error) {
	a, err := anchorOf(path)
	if err != nil {
		return -1, err
	}
	fd, err := openAnchorDir(a)
	if err != nil {
		return -1, err
	}
	if len(a.comp) == 0 {
		// 路径就是边界目录本身（`/var` / `/`）：边界目录是可信段，按调用方 flags 重开。
		unix.Close(fd)
		return unix.Open(a.dir, flags|unix.O_CLOEXEC, perm)
	}
	cur := a.dir
	for i, part := range a.comp {
		last := i == len(a.comp)-1
		fl := flags
		if !last {
			fl = unix.O_RDONLY | unix.O_DIRECTORY
		}
		next, e := nofollowOpenAt(fd, part, fl, perm)
		unix.Close(fd)
		if e != nil {
			// 把**走到哪一段**带出来（`symlinkErr` 只补全路径，不知道是哪个分量炸的）；
			// 顺带给出补救口：库根落在**你自己造的链**下时，先 EvalSymlinks（`Open` 已内置）。
			return -1, fmt.Errorf("%s：%w（若这一层在库根之上：`eggstore.Open` 声明根或先 EvalSymlinks 再传）",
				filepath.Join(cur, part), e)
		}
		cur = filepath.Join(cur, part)
		fd = next
	}
	return fd, nil
}

// openDirNoFollow 开目录（根边界之下不跟链接），返回裸 fd（调用方负责 Close）。
func openDirNoFollow(path string) (int, error) {
	fd, err := nofollowOpen(path, unix.O_RDONLY|unix.O_DIRECTORY, 0)
	if err != nil {
		return -1, symlinkErr(path, err)
	}
	return fd, nil
}

// openReadNoFollow 只读开件（根边界之下不跟链接）。
func openReadNoFollow(path string) (*os.File, error) {
	fd, err := nofollowOpen(path, unix.O_RDONLY, 0)
	if err != nil {
		return nil, symlinkErr(path, err)
	}
	return os.NewFile(uintptr(fd), path), nil
}

// openWriteNoFollow 写开件（`os.OpenFile` 的不跟随替身）：
// 根边界之下任何一层是链接 ⇒ ELOOP ⇒ ErrSymlinkRefused；`O_CREAT|O_TRUNC|O_APPEND` 语义照旧。
func openWriteNoFollow(path string, flag int, perm os.FileMode) (*os.File, error) {
	fd, err := nofollowOpen(path, flag, uint32(perm.Perm()))
	if err != nil {
		return nil, symlinkErr(path, err)
	}
	return os.NewFile(uintptr(fd), path), nil
}

// mkdirAllNoFollow 建目录树（根边界之下逐分量 fd 相对 + 不跟随）：`os.MkdirAll` 会顺着链把
// 目录建到**库外**去，这里每一层都现开 fd、再 `mkdirat`，遇到链接当场 ELOOP。
//
// ★ 修：起点从 `/` 改成**边界目录**（否则 `t.TempDir()` 的 `var` 一层就炸）；
// ★ 修：原实现的 `defer unix.Close(fd)` 在循环里被 `unix.Close(fd)` 关过一次 ⇒ **双 close**
// （fd 号被复用时会关掉别人的 fd）—— 改成闭包读最后一枚。
func mkdirAllNoFollow(path string, perm os.FileMode) error {
	a, err := anchorOf(path)
	if err != nil {
		return err
	}
	fd, err := openAnchorDir(a)
	if err != nil {
		return symlinkErr(path, err)
	}
	defer func() { unix.Close(fd) }()
	cur := a.dir
	for _, part := range a.comp {
		next, err := stepIntoDir(fd, part, perm)
		if err != nil {
			return fmt.Errorf("%s：%w", filepath.Join(cur, part), err)
		}
		unix.Close(fd)
		fd = next
		cur = filepath.Join(cur, part)
	}
	return nil
}

// stepIntoDir 在 dirfd 下取（必要时建）一个名为 name 的真目录，返回它的 fd。
func stepIntoDir(dirfd int, name string, perm os.FileMode) (int, error) {
	fd, err := nofollowOpenAt(dirfd, name, unix.O_RDONLY|unix.O_DIRECTORY, 0)
	if err == nil {
		return fd, nil
	}
	if !errors.Is(err, unix.ENOENT) {
		return -1, symlinkErr(name, err)
	}
	if mkErr := unix.Mkdirat(dirfd, name, uint32(perm.Perm())); mkErr != nil && !errors.Is(mkErr, unix.EEXIST) {
		return -1, mkErr
	}
	// EEXIST 也要再开一次：这不是「别人建好了」的容错，而是**必须** fd 相对地拿到真目录 ——
	// 建完到开之间被换成链接的话，下面的 O_NOFOLLOW 会当场 ELOOP。
	fd, err = nofollowOpenAt(dirfd, name, unix.O_RDONLY|unix.O_DIRECTORY, 0)
	if err != nil {
		return -1, symlinkErr(name, err)
	}
	return fd, nil
}

// createTempNoFollow 同目录临时件（`os.CreateTemp` 的不跟随替身）：
// pattern 里的 `*` 换成随机 8 字节 hex；建件用 `openat(O_CREAT|O_EXCL|O_NOFOLLOW)`。
func createTempNoFollow(dir, pattern string) (*os.File, string, error) {
	dirfd, err := openDirNoFollow(dir)
	if err != nil {
		return nil, "", err
	}
	defer unix.Close(dirfd)
	base := strings.ReplaceAll(pattern, "*", "")
	for i := 0; i < 100; i++ {
		var raw [8]byte
		if _, err := rand.Read(raw[:]); err != nil {
			return nil, "", err
		}
		name := base + hex.EncodeToString(raw[:])
		fd, err := nofollowOpenAt(dirfd, name, unix.O_RDWR|unix.O_CREAT|unix.O_EXCL, 0o600)
		if err != nil {
			if errors.Is(err, unix.EEXIST) {
				continue
			}
			return nil, "", symlinkErr(name, err)
		}
		return os.NewFile(uintptr(fd), filepath.Join(dir, name)), filepath.Join(dir, name), nil
	}
	return nil, "", fmt.Errorf("eggstore: 临时件名撞满 100 次：%s/%s", dir, pattern)
}

// renameNoFollow 同目录改名（`os.Rename` 的替身）：两端都是 **fd 相对的单个名字**，
// 永不拼路径 ⇒ 中间层是链接也穿不出去；末段是链接时 `rename` 换掉的是链接本身（不写目标）。
func renameNoFollow(oldPath, newPath string) error {
	dir := filepath.Dir(newPath)
	if filepath.Dir(oldPath) != dir {
		return fmt.Errorf("eggstore: 改名两端不在同一目录（%s → %s）⇒ 拒（临时件与终名必须同目录）", oldPath, newPath)
	}
	dirfd, err := openDirNoFollow(dir)
	if err != nil {
		return err
	}
	defer unix.Close(dirfd)
	oldName, newName := filepath.Base(oldPath), filepath.Base(newPath)
	if !nameOK(oldName) || !nameOK(newName) {
		return fmt.Errorf("%w: %s → %s（末段不是单个名字）", ErrSymlinkRefused, oldPath, newPath)
	}
	if err := unix.Renameat(dirfd, oldName, dirfd, newName); err != nil {
		return symlinkErr(newPath, err)
	}
	return nil
}

// linkNoFollow 硬链（`os.Link` 的替身）：目标端 fd 相对（单分量）+ 前置 guardWriteTarget。
func linkNoFollow(src, dst string) error {
	dirfd, err := openDirNoFollow(filepath.Dir(dst))
	if err != nil {
		return err
	}
	defer unix.Close(dirfd)
	if base := filepath.Base(dst); !nameOK(base) {
		return fmt.Errorf("%w: %s（末段不是单个名字）", ErrSymlinkRefused, dst)
	} else if err := unix.Linkat(unix.AT_FDCWD, src, dirfd, base, 0); err != nil {
		return symlinkErr(dst, err)
	}
	return nil
}

// removeNoFollow 删名字（`os.Remove` 的替身）：`unlinkat` 相对 fd；末段是链接时删**链接本身**。
func removeNoFollow(path string) error {
	dir := filepath.Dir(path)
	dirfd, err := openDirNoFollow(dir)
	if err != nil {
		return err
	}
	defer unix.Close(dirfd)
	base := filepath.Base(path)
	if !nameOK(base) {
		return fmt.Errorf("%w: %s（末段不是单个名字）", ErrSymlinkRefused, path)
	}
	if err := unix.Unlinkat(dirfd, base, 0); err != nil {
		if errors.Is(err, unix.ENOENT) {
			return nil
		}
		return symlinkErr(path, err)
	}
	return nil
}

// guardWriteTarget 写前闸：**父目录（根边界之下）不跟链接** + **末段不是链接**（不存在 ⇒ 放行）。
//
// 这层不是重复劳动：`clonefile(2)` / `FICLONE` / `link(2)` 这些 syscall 各有各的
// 「目标已存在」语义（clonefile 直接 EEXIST、FICLONE 走已开的 fd）⇒ 光靠 `openat` 的
// `O_NOFOLLOW` 管不住它们，必须先在这里把「路径里有没有链接」判掉。
func guardWriteTarget(path string) error {
	dirfd, err := openDirNoFollow(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer unix.Close(dirfd)
	var st unix.Stat_t
	base := filepath.Base(path)
	if !nameOK(base) {
		return fmt.Errorf("%w: %s（末段不是单个名字）", ErrSymlinkRefused, path)
	}
	if err := unix.Fstatat(dirfd, base, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		if errors.Is(err, unix.ENOENT) {
			return nil
		}
		return symlinkErr(path, err)
	}
	if st.Mode&unix.S_IFMT == unix.S_IFLNK {
		return fmt.Errorf("%w: %s（末段是符号链接 ⇒ 不跟着写出去）", ErrSymlinkRefused, path)
	}
	return nil
}

// fsyncDirNoFollow 目录 fsync（不跟随）；失败不算错（调用方只记读数）。
func fsyncDirNoFollow(dir string) bool {
	fd, err := openDirNoFollow(dir)
	if err != nil {
		return false
	}
	defer unix.Close(fd)
	return unix.Fsync(fd) == nil
}
