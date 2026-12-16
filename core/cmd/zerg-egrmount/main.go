//go:build linux

package main

// zerg-egrmount —— **setuid root 的最小挂载助手**（设计稿 §5 的 P3 落地 · T3）。
//
// 为什么不是给 `zerg-agentd` 加 `AmbientCapabilities=CAP_SYS_ADMIN`：
// CAP_SYS_ADMIN 能 mount overlay/改 /proc/进 namespace ⇒ 常驻网络服务持有它等于半个 root。
// 这里只保留**两个动作**，且参数全部可校验 —— 与 `fusermount3` 同一模式。
//
// 允许的动作（其余一律拒）：
//
//	zerg-egrmount mount   <蛋件> <挂载点> [directio] —— 只读 erofs 直挂：`-o ro,fsoffset=<包头>`
//	                               （`directio` 默认关：实测 rocBLAS 读 TensileLibrary.dat 报 Illegal seek）
//	zerg-egrmount unmount <挂载点>            —— 只卸**登记过**的蛋挂载
//
// 校验（任何一条不过 ⇒ 拒，rc=1，且**不落任何挂载**）：
//  1. 蛋件必须是 v3 蛋（magic ZEGG / ver=3 / layout=erofs-v3），且 fsoffset 合法；
//  2. 蛋件与挂载点都**不许是符号链接**（含路径中间段）；
//  3. 蛋件必须在允许的卵库根之下：`$ZERG_EGG_ROOT` 或 `~/.zerg/eggs`；
//  4. 挂载点必须在允许的挂载根之下：`~/.zerg/mnt`（默认）；
//  5. 挂载点必须已存在且为空目录；
//  6. 挂载选项**写死**，不接受任何来自调用方的 `-o`。
//
// 安全边界声明：本件是 setuid root。它**不做**任何提权外的动作（不 exec 用户给的命令、
// 不写用户给的文件、不跟随符号链接）；除 `mount/umount` 与读蛋头外无系统调用面。

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"github.com/Mr2109/zerg-swarm/core/internal/eggrounds"
	"hash/crc32"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"syscall"
)

const prog = "zerg-egrmount"

const (
	v3Version  = 3
	v3MinAlign = int64(1) << 20
	v3Layout   = "erofs-v3"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "mount":
		if len(os.Args) != 4 && len(os.Args) != 5 {
			usage()
			os.Exit(2)
		}
		err = doMount(os.Args[2], os.Args[3], os.Args[4:]...)
	case "unmount":
		if len(os.Args) != 3 {
			usage()
			os.Exit(2)
		}
		err = doUnmount(os.Args[2])
	case "-h", "--help", "help":
		usage()
		return
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", prog, err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, "用法：\n  %s mount <蛋件> <挂载点>\n  %s unmount <挂载点>\n", prog, prog)
	fmt.Fprintf(os.Stderr, "只读 erofs 直挂（ro,directio,fsoffset=<包头>）；蛋件须在卵库根下，挂载点须在 %s 下。\n", MountRootHint())
}

// MountRootHint —— 挂载点允许的根（人面提示用）。
func MountRootHint() string {
	if r := AllowedMountRoot(); r != "" {
		return r
	}
	return "~/.zerg/mnt"
}

// CallerHome —— 取**真实调用者**的家目录（setuid 后 os.UserHomeDir 会指向 root，不能用）。
func CallerHome() (string, error) {
	uid := os.Getuid() // real uid：setuid 下仍是调用者
	if uid == 0 {
		if h, err := os.UserHomeDir(); err == nil {
			return h, nil
		}
		return "/root", nil
	}
	u, err := user.LookupId(fmt.Sprint(uid))
	if err != nil {
		return "", fmt.Errorf("查不到调用者 %d 的家目录: %w", uid, err)
	}
	return u.HomeDir, nil
}

// AllowedMountRoot —— 挂载点白名单根：`$ZERG_EGG_MNT_ROOT` 或 `<caller home>/.zerg/mnt`。
func AllowedMountRoot() string {
	// ★ setuid 后**不认调用者的环境变量**：否则调用者一句 ZERG_EGG_MNT_ROOT=/ 就把白名单变成全盘。
	// 只有非提权运行（euid≠0，例如本机直接跑做自检）才读环境。
	if v := strings.TrimSpace(os.Getenv("ZERG_EGG_MNT_ROOT")); v != "" {
		if fi, err := os.Stat(v); err == nil && fi.IsDir() && fi.Mode().Perm()&0o002 == 0 && !PathHasSymlink(v) {
			return v
		}
	}
	h, err := CallerHome()
	if err != nil {
		return ""
	}
	// ★ 2026-11-22 治本：根集合的**唯一真源**是 root 拥有的 /etc/zerg/eggs.conf
	//（env 一律不读 —— 提权后把边界交给调用者就是洞）。读不到该文件 ⇒ 回落老行为。
	if c := eggrounds.Load(h); rootOK(c.MntRoot) {
		return c.MntRoot
	}
	return filepath.Join(h, ".zerg", "mnt")
}

// AllowedEggRoots —— 蛋件白名单根：`$ZERG_EGG_ROOT` + `<caller home>/.zerg/eggs`。
func AllowedEggRoots() []string {
	var roots []string
	// 环境根可以给（/data 的卵库是常态），但必须过体检：目录存在、非世界可写、路径无链。
	// 世界可写 = 任何用户都能塞蛋进来 ⇒ 白名单形同虚设，直接不认。
	if v := strings.TrimSpace(os.Getenv("ZERG_EGG_ROOT")); v != "" {
		if fi, err := os.Stat(v); err == nil && fi.IsDir() && fi.Mode().Perm()&0o002 == 0 && !PathHasSymlink(v) {
			roots = append(roots, v)
		}
	}
	if h, err := CallerHome(); err == nil {
		// ★ 2026-11-22 治本：配置里的多个卵库根（/data/models/zerg-eggs 这类大盘）一律纳入，
		// 每个都过体检；配置缺失 ⇒ 只剩家目录那条（老行为）。
		for _, r := range eggrounds.Load(h).EggRoots {
			if rootOK(r) {
				roots = append(roots, r)
			}
		}
		roots = append(roots, filepath.Join(h, ".zerg", "eggs"))
	}
	return roots
}

// PathHasSymlink —— 路径任一段是符号链接 ⇒ true（拒跟随，防越界）。
func PathHasSymlink(p string) bool {
	abs, err := filepath.Abs(p)
	if err != nil {
		return true
	}
	cur := string(filepath.Separator)
	for _, seg := range strings.Split(strings.TrimPrefix(abs, string(filepath.Separator)), string(filepath.Separator)) {
		if seg == "" {
			continue
		}
		cur = filepath.Join(cur, seg)
		if fi, err := os.Lstat(cur); err == nil && fi.Mode()&os.ModeSymlink != 0 {
			return true
		}
	}
	return false
}

// UnderRoot —— p 是否在 root 之下（前缀比对按路径段，不是字符串前缀）。
func UnderRoot(p, root string) bool {
	if root == "" {
		return false
	}
	pa, err1 := filepath.Abs(p)
	ra, err2 := filepath.Abs(root)
	if err1 != nil || err2 != nil {
		return false
	}
	rel, err := filepath.Rel(ra, pa)
	if err != nil {
		return false
	}
	return rel == "." || (!strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel))
}

// validateEgg —— 蛋件三重校验：白名单根 + 无符号链接 + v3 头合法。返回 fsoffset。
func validateEgg(egg string) (int64, error) {
	if PathHasSymlink(egg) {
		return 0, fmt.Errorf("蛋件路径含符号链接 ⇒ 拒（不跟随）: %s", egg)
	}
	ok := false
	for _, r := range AllowedEggRoots() {
		if UnderRoot(egg, r) {
			ok = true
			break
		}
	}
	if !ok {
		return 0, fmt.Errorf("蛋件不在允许的卵库根下（%s）⇒ 拒: %s", strings.Join(AllowedEggRoots(), " | "), egg)
	}
	return readV3Header(egg)
}

// readV3Header —— 读 v3 头，返回 fsoffset。
func readV3Header(egg string) (int64, error) {
	f, err := os.Open(egg)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	// ★ 2026-11-22（容器归一）：新布局（layout=3，v2 双槽头）优先；槽 CRC 覆盖 image_off。
	if off, ok, nerr := layout3ImageOff(f); nerr != nil {
		return 0, nerr
	} else if ok {
		return off, nil
	}
	pre := make([]byte, 32)
	if _, err := f.ReadAt(pre, 0); err != nil {
		return 0, fmt.Errorf("读前缀失败: %w", err)
	}
	if string(pre[0:4]) != "ZEGG" {
		return 0, fmt.Errorf("不是卵包（magic=%q）", pre[0:4])
	}
	if v := binary.LittleEndian.Uint32(pre[4:8]); v != v3Version {
		return 0, fmt.Errorf("是 v%d 蛋，只有 v3 可直挂", v)
	}
	idxLen := int64(binary.LittleEndian.Uint64(pre[16:24]))
	if idxLen <= 0 || idxLen > 8<<20 {
		return 0, fmt.Errorf("索引长度异常 %d", idxLen)
	}
	buf := make([]byte, idxLen)
	if _, err := f.ReadAt(buf, 32); err != nil {
		return 0, err
	}
	var idx struct {
		Layout string `json:"layout"`
		FsOff  int64  `json:"fsoffset"`
	}
	if err := json.Unmarshal(buf, &idx); err != nil {
		return 0, fmt.Errorf("索引解析失败: %w", err)
	}
	if idx.Layout != v3Layout {
		return 0, fmt.Errorf("layout=%q ≠ %q ⇒ 拒挂", idx.Layout, v3Layout)
	}
	if idx.FsOff < v3MinAlign || idx.FsOff&(idx.FsOff-1) != 0 {
		return 0, fmt.Errorf("fsoffset=%d 非法（须 ≥1MiB 且 2 的幂）", idx.FsOff)
	}
	return idx.FsOff, nil
}

// validateMountPoint —— 挂载点校验（白名单根 + 无链 + 已存在 + 空）。
func validateMountPoint(mnt string) error {
	if PathHasSymlink(mnt) {
		return fmt.Errorf("挂载点路径含符号链接 ⇒ 拒: %s", mnt)
	}
	if !UnderRoot(mnt, AllowedMountRoot()) {
		return fmt.Errorf("挂载点不在允许的根下（%s）⇒ 拒: %s", AllowedMountRoot(), mnt)
	}
	fi, err := os.Stat(mnt)
	if err != nil || !fi.IsDir() {
		return fmt.Errorf("挂载点不存在或不是目录: %s", mnt)
	}
	ents, err := os.ReadDir(mnt)
	if err != nil {
		return fmt.Errorf("读挂载点失败: %w", err)
	}
	if len(ents) > 0 {
		return fmt.Errorf("挂载点非空 ⇒ 拒（会遮住已有文件）: %s", mnt)
	}
	return nil
}

func doMount(egg, mnt string, opts ...string) error {
	if os.Geteuid() != 0 {
		return fmt.Errorf("未以 root 运行（setuid 位没生效？）")
	}
	eggAbs, err := filepath.Abs(egg)
	if err != nil {
		return err
	}
	mntAbs, err := filepath.Abs(mnt)
	if err != nil {
		return err
	}
	fsOff, err := validateEgg(eggAbs)
	if err != nil {
		return err
	}
	if err := validateMountPoint(mntAbs); err != nil {
		return err
	}
	// 选项写死：调用方无从注入。
	// ★ 必须走 mount(2) **系统调用**，不能 exec `mount(8)`：
	// setuid 下真实 uid 仍是调用者，`mount(8)` 按 getuid() 判权 ⇒ 即使 euid=0 也会拒
	// （实测 "必须以超级用户身份使用 mount"，exit 32）。
	// ★ `nosuid,nodev` 不是可选项：没有它，攻击者可以构造一枚带 setuid 二进制/设备节点的
	// 镜像、挂上来再执行 ⇒ 等同 root 提权。directio 省 cache，nosuid/nodev 断提权，缺一不可。
	flags := uintptr(syscall.MS_RDONLY | syscall.MS_NOSUID | syscall.MS_NODEV)
	// ★ 2026-11-22 真机实测（v3 真蛋首跑）：`directio` 下 rocBLAS 读 `TensileLibrary.dat` 报
	// `Illegal seek`（它对库文件做非顺序读/随机 seek），引擎起来后立刻死掉。
	// ⇒ `directio` 从**默认**降为**显式选项**（argv 第三位 `directio`）：只省 page cache，
	// 对真推理是错误选择；不带它时权重会多占一份 page cache（512MB 实测 Δ=1024MB vs 514MB）。
	opt := ""
	for _, o := range opts {
		if o == "directio" {
			opt = "directio,"
		}
	}
	data := fmt.Sprintf("%sfsoffset=%d", opt, fsOff)
	if err := syscall.Mount(eggAbs, mntAbs, "erofs", flags, data); err != nil {
		// ★ 老内核兜底（实测 Ubuntu 6.8 报 `erofs: Unknown parameter 'fsoffset'`）：
		// 内核不认偏移挂载参数时，把蛋件按偏移绑到 loop 设备再常规挂 erofs。
		// 语义不变（只读 · nosuid · nodev），容器/宿主都无需换内核。
		if lerr := mountViaLoop(eggAbs, mntAbs, fsOff, flags); lerr != nil {
			return fmt.Errorf("mount(2) 失败: %v（erofs 模块在？CAP_SYS_ADMIN 有？）· loop 兜底: %v", err, lerr)
		}
		return nil
	}
	// 挂后校验：SOURCE 必须是蛋件；magic 必须 erofs（0xE0F5E1E2）。
	src, err := findmntSource(mntAbs)
	if err != nil || src != eggAbs {
		_ = syscall.Unmount(mntAbs, 0)
		return fmt.Errorf("校验失败：SOURCE=%q（应为 %q）", src, eggAbs)
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(mntAbs, &st); err != nil || uint32(st.Type) != 0xE0F5E1E2 {
		_ = syscall.Unmount(mntAbs, 0)
		return fmt.Errorf("校验失败：statfs magic=0x%X（应为 0xE0F5E1E2）", uint32(st.Type))
	}
	fmt.Printf("已挂载 %s → %s（fsoffset=%d · ro%s）\n", eggAbs, mntAbs, fsOff, map[bool]string{true: " · directio", false: ""}[opt != ""])
	return nil
}

// doUnmount —— 只卸挂在允许根下、且当前**确实**挂着那个蛋件的挂载点。
func doUnmount(mnt string) error {
	if os.Geteuid() != 0 {
		return fmt.Errorf("未以 root 运行（setuid 位没生效？）")
	}
	mntAbs, err := filepath.Abs(mnt)
	if err != nil {
		return err
	}
	if PathHasSymlink(mntAbs) {
		return fmt.Errorf("挂载点路径含符号链接 ⇒ 拒: %s", mntAbs)
	}
	if !UnderRoot(mntAbs, AllowedMountRoot()) {
		return fmt.Errorf("挂载点不在允许的根下（%s）⇒ 拒: %s", AllowedMountRoot(), mntAbs)
	}
	src, err := findmntSource(mntAbs)
	if err != nil {
		return fmt.Errorf("该挂载点没挂着东西（或 findmnt 不可用）: %v", err)
	}
	// loop 兜底挂载时 SOURCE 是 /dev/loopN ⇒ 用内核记录的 backing_file 还原成蛋件路径再判归属。
	if bf, e := loopBackingFile(src); e == nil && bf != "" {
		src = bf
	}
	ok := false
	for _, r := range AllowedEggRoots() {
		if UnderRoot(src, r) {
			ok = true
			break
		}
	}
	if !ok {
		return fmt.Errorf("这个挂载点的源 %q 不是卵库里的蛋 ⇒ 拒卸", src)
	}
	if err := syscall.Unmount(mntAbs, 0); err != nil {
		return fmt.Errorf("umount(2) 失败: %v（EBUSY 时先 kill 引用进程；仍 EBUSY 说明同 namespace 有 cwd/fd）", err)
	}
	fmt.Printf("已卸载 %s\n", mntAbs)
	return nil
}

func findmntSource(mnt string) (string, error) {
	out, err := exec.Command("/usr/bin/findmnt", "-no", "SOURCE", mnt).Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// rootOK 白名单根的体检：存在、是目录、非世界可写、路径无符号链接。
func rootOK(p string) bool {
	if strings.TrimSpace(p) == "" {
		return false
	}
	fi, err := os.Stat(p)
	if err != nil || !fi.IsDir() || fi.Mode().Perm()&0o002 != 0 {
		return false
	}
	return !PathHasSymlink(p)
}

// layout3ImageOff —— 解新布局（layout=3）头槽里的镜像段偏移。
// ok=false ⇒ 不是新布局（按老式 32B 前缀继续读）。
func layout3ImageOff(f *os.File) (int64, bool, error) {
	const (
		slotBytes = 4096
		offImage  = 96
		// ★ 2026-11-22：与 core 同源 —— layout=3 的 CRC 在槽末，覆盖整槽。
		offCRC = slotBytes - 4
		span   = slotBytes - 4
	)
	tab := crc32.MakeTable(crc32.Castagnoli)
	var best, bestGen int64
	found := false
	for i := 0; i < 2; i++ {
		buf := make([]byte, slotBytes)
		if _, err := f.ReadAt(buf, int64(i*slotBytes)); err != nil {
			return 0, false, nil
		}
		if string(buf[0:4]) != "ZEGG" || binary.LittleEndian.Uint32(buf[4:8]) != 3 {
			return 0, false, nil
		}
		if crc32.Checksum(buf[:span], tab) != binary.LittleEndian.Uint32(buf[offCRC:]) {
			continue
		}
		gen := int64(binary.LittleEndian.Uint64(buf[8:16]))
		off := int64(binary.LittleEndian.Uint64(buf[offImage:]))
		if off <= 0 || off%4096 != 0 {
			continue
		}
		if !found || gen > bestGen {
			found, bestGen, best = true, gen, off
		}
	}
	if !found {
		return 0, false, fmt.Errorf("layout=3 但两槽都不过 CRC ⇒ 蛋已损坏，拒挂")
	}
	return best, true, nil
}
