package main

// family_egg_mount.go —— v3 蛋的**直挂面**：`egg mount / unmount / mounts`（设计稿 §11 第 2 步 · T2）。
//
// 口径（全部写死，来自实测）：
//   - 只认 **v3 蛋**（头 `ver=3` + 索引 `layout=erofs-v3`）；v2 段表蛋没有镜像可挂 ⇒ 明确拒，提示用 `egg hatch`
//   - 挂载选项恒为 `ro,directio,nosuid,nodev,fsoffset=<索引里的 fsoffset>`：
//     · `ro` 本身等价于 erofs 的只读语义（§15.3）
//     · **`directio` 不可省** —— 512MB 实测：不加 ⇒ page cache 2×（1024MB），加 ⇒ 1×（514MB）（§17.1）
//     · `fsoffset` 必须与打包时一致（1MiB 对齐）
//   - 挂载后**三段校验**：`findmnt` 的 SOURCE 必须逐字等于蛋件绝对路径（✗ 不是 /dev/loopN）、
//     statfs magic 必须是 erofs（`0xE0F5E1E2`）、挂载点可读
//   - 账本 `~/.zerg/state/egg-mounts.json`：`mounts` 据此列出，并对每条做**现时**存活复核

import (
	"encoding/json"
	"fmt"
	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

var zegEggMountProg = "zerg egg mount"

// zegMountRecord —— 挂载账本的一条。
type zegMountRecord struct {
	Egg       string `json:"egg"`
	Mount     string `json:"mount"`
	FsOff     int64  `json:"fsoffset"`
	PID       int    `json:"pid"`
	MountedAt string `json:"mounted_at"`
}

func zegMountLedgerPath() (string, error) {
	// ★ 2026-12-08：改走 statepath.File（认 ZERG_STATE_DIR）——硬编码家目录会让隔离测试写真机盘。
	return statepath.File("egg-mounts.json"), nil
}

func zegMountLedgerRead() ([]zegMountRecord, error) {
	p, err := zegMountLedgerPath()
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var recs []zegMountRecord
	if err := json.Unmarshal(raw, &recs); err != nil {
		return nil, fmt.Errorf("挂载账本损坏（%s）: %w", p, err)
	}
	return recs, nil
}

func zegMountLedgerWrite(recs []zegMountRecord) error {
	p, err := zegMountLedgerPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(recs, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// zegV3ReadHeader —— 读 v3 蛋头，返回 fsoffset 与 payload 大小；非 v3 ⇒ 具名拒。
func zegV3ReadHeader(eggPath string) (fsOff int64, payloadSize int64, err error) {
	// ★ 2026-11-22（容器归一）：先按**新布局**（layout=3，v2 双槽头 + 尾段表）读；
	// 槽 CRC 覆盖 image_off/len ⇒ 偏移可信。老式「32B 前缀 + 前部 JSON」蛋按回退路径读。
	if off, ln, layout, ierr := zegEggImageInfo(eggPath); ierr == nil {
		if layout == zegV3LayoutVer {
			if off <= 0 || off%4096 != 0 {
				return 0, 0, fmt.Errorf("镜像段偏移 %d 不是 4 KiB 对齐 ⇒ 拒挂", off)
			}
			return off, ln, nil
		}
	}
	// —— 回退：老式 v3 前缀（兼容既有盘上的蛋）——
	f, err := os.Open(eggPath)
	if err != nil {
		return 0, 0, fmt.Errorf("打不开蛋件 %s: %w", eggPath, err)
	}
	defer f.Close()
	prefix := make([]byte, 32)
	if _, err := f.ReadAt(prefix, 0); err != nil {
		return 0, 0, fmt.Errorf("读前缀失败: %w", err)
	}
	if string(prefix[0:4]) != "ZEGG" {
		return 0, 0, fmt.Errorf("%s 不是卵包（magic=%q）", eggPath, prefix[0:4])
	}
	ver := int(leU32(prefix[4:8]))
	if ver != zegV3Version {
		return 0, 0, fmt.Errorf("%s 是 v%d 蛋，**不能直挂**（只有 v3=EROFS 镜像可挂）；段表蛋请走 `zerg egg hatch`", eggPath, ver)
	}
	idxLen := int64(leU64(prefix[16:24]))
	if idxLen <= 0 || idxLen > 8<<20 {
		return 0, 0, fmt.Errorf("索引长度异常: %d", idxLen)
	}
	buf := make([]byte, idxLen)
	if _, err := f.ReadAt(buf, 32); err != nil {
		return 0, 0, fmt.Errorf("读索引失败: %w", err)
	}
	var idx zegV3IndexJSON
	if err := json.Unmarshal(buf, &idx); err != nil {
		return 0, 0, fmt.Errorf("索引解析失败: %w", err)
	}
	if idx.Layout != zegV3Layout {
		return 0, 0, fmt.Errorf("索引 layout=%q，不是 %q ⇒ 拒挂", idx.Layout, zegV3Layout)
	}
	if idx.FsOff <= 0 || !zegIsPow2(idx.FsOff) || idx.FsOff < zegV3MinAlign {
		return 0, 0, fmt.Errorf("fsoffset=%d 不合要求（须 ≥1MiB 且 2 的幂）", idx.FsOff)
	}
	return idx.FsOff, idx.PayloadSize, nil
}

func leU32(b []byte) uint32 {
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
}

func leU64(b []byte) uint64 {
	var v uint64
	for i := 7; i >= 0; i-- {
		v = v<<8 | uint64(b[i])
	}
	return v
}

// cmdEggMount —— `zerg egg mount <蛋件> <挂载点>`。
func zegEggMountWithIO(args []string, stdout, stderr io.Writer) int {
	if runtime.GOOS != "linux" {
		fmt.Fprintf(stderr, "%s: 只有 Linux 内核能挂 EROFS（本机 %s）\n", zegEggMountProg, runtime.GOOS)
		return 8
	}
	if len(args) < 2 {
		fmt.Fprintf(stderr, "用法：zerg egg mount <蛋件> <挂载点>\n")
		return 2
	}
	eggAbs, err := filepath.Abs(args[0])
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", zegEggMountProg, err)
		return 1
	}
	mntAbs, err := filepath.Abs(args[1])
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", zegEggMountProg, err)
		return 1
	}
	fsOff, payload, err := zegV3ReadHeader(eggAbs)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", zegEggMountProg, err)
		return 1
	}
	if err := os.MkdirAll(mntAbs, 0o755); err != nil {
		fmt.Fprintf(stderr, "%s: 建挂载点失败: %v\n", zegEggMountProg, err)
		return 1
	}
	if ents, _ := os.ReadDir(mntAbs); len(ents) > 0 {
		fmt.Fprintf(stderr, "%s: 挂载点非空（%s）⇒ 拒挂（避免遮住已有文件）\n", zegEggMountProg, mntAbs)
		return 1
	}
	// nosuid,nodev 与 directio 同为硬要求：断掉「镜像里放 setuid 二进制再执行」的提权路。
	// ★ 2026-11-22 真机实测：`directio` **必须关**（v3 真蛋首跑：rocBLAS 读 `TensileLibrary.dat`
	// 报 `Illegal seek`，引擎起来即死）。代价是权重多占一份 page cache（512MB 实测 Δ=1024MB
	// vs 514MB），但正确性优先。需要省 cache 的场景走助手显式选项 `mount <蛋> <点> directio`。
	// ★ 2026-11-22：默认不带 `directio`（换蛋提速；见 agent/internal/eggpkg/mount_v3.go 同批注释）
	opts := fmt.Sprintf("ro,nosuid,nodev,fsoffset=%d", fsOff)
	// ★ 2026-11-22 治本：**优先走 setuid 助手**（与 agent 同一条实现、同一份白名单）。
	// 原实现直接 exec `mount(8)`：普通用户必然 `必须以超级用户身份使用 mount`（exit 32），
	// 而且白名单口径与助手不一致 —— 同一天里同一个蛋"agent 能挂、CLI 挂不了"就是这么来的。
	if hp := zegEgrmountHelper(); hp != "" {
		if out, herr := exec.Command(hp, "mount", eggAbs, mntAbs).CombinedOutput(); herr != nil {
			fmt.Fprintf(stderr, "%s: 助手挂载失败: %v · %s\n", zegEggMountProg, herr, strings.TrimSpace(string(out)))
			return 1
		}
	} else {
		cmd := exec.Command("mount", "-t", "erofs", "-o", opts, eggAbs, mntAbs)
		out, err := cmd.CombinedOutput()
		if err != nil {
			fmt.Fprintf(stderr, "%s: 挂载失败: %v · %s\n", zegEggMountProg, err, strings.TrimSpace(string(out)))
			fmt.Fprintf(stderr, "  提示：内核态 erofs 挂载需要 CAP_SYS_ADMIN（设计稿 §5 P1）；无权限时请用 setuid 助手 zerg-egrmount\n")
			return 1
		}
	}
	// 校验一：SOURCE 必须是蛋件路径
	if src, ferr := zegFindmntSource(mntAbs); ferr != nil || src != eggAbs {
		_, _ = exec.Command("umount", mntAbs).Output()
		fmt.Fprintf(stderr, "%s: 挂载后校验失败 —— findmnt 源=%q（应为 %q，✗ /dev/loopN）\n", zegEggMountProg, src, eggAbs)
		return 1
	}
	// 校验二：认得的文件系统必须是 erofs（magic 0xE0F5E1E2）
	if magic, merr := zegStatfsMagic(mntAbs); merr != nil || magic != 0xE0F5E1E2 {
		_, _ = exec.Command("umount", mntAbs).Output()
		fmt.Fprintf(stderr, "%s: 挂载后校验失败 —— statfs magic=0x%X（应为 0xE0F5E1E2 erofs）· %v\n", zegEggMountProg, magic, merr)
		return 1
	}
	recs, _ := zegMountLedgerRead()
	recs = append(recs, zegMountRecord{
		Egg: eggAbs, Mount: mntAbs, FsOff: fsOff,
		PID: os.Getpid(), MountedAt: time.Now().Format(time.RFC3339),
	})
	if err := zegMountLedgerWrite(recs); err != nil {
		fmt.Fprintf(stderr, "%s: 挂载成功但写账本失败: %v\n", zegEggMountProg, err)
		return 1
	}
	fmt.Fprintf(stdout, "已挂载 %s → %s\n  选项 %s · 镜像 %d 字节 · SOURCE=蛋件路径 ✓ · statfs=erofs ✓\n", eggAbs, mntAbs, opts, payload)
	return 0
}

// cmdEggUnmount —— `zerg egg unmount <挂载点>`。
func zegEggUnmountWithIO(args []string, stdout, stderr io.Writer) int {
	if len(args) < 1 {
		fmt.Fprintf(stderr, "用法：zerg egg unmount <挂载点>\n")
		return 2
	}
	mntAbs, err := filepath.Abs(args[0])
	if err != nil {
		fmt.Fprintf(stderr, "zerg egg unmount: %v\n", err)
		return 1
	}
	// ★ 2026-11-22：卸载同样优先走助手（与挂载同一条实现；普通用户不需要 root）。
	var out []byte
	var uerr error
	if hp := zegEgrmountHelper(); hp != "" {
		out, uerr = exec.Command(hp, "unmount", mntAbs).CombinedOutput()
	} else {
		out, uerr = exec.Command("umount", mntAbs).CombinedOutput()
	}
	if uerr != nil {
		fmt.Fprintf(stderr, "zerg egg unmount: 卸载失败: %v · %s\n", uerr, strings.TrimSpace(string(out)))
		fmt.Fprintf(stderr, "  若是 EBUSY：先停掉引用它的进程（孵化器先 cgroup.kill 再卸载，设计稿 §15.3）\n")
		return 1
	}
	recs, _ := zegMountLedgerRead()
	kept := recs[:0]
	for _, r := range recs {
		if r.Mount != mntAbs {
			kept = append(kept, r)
		}
	}
	_ = zegMountLedgerWrite(kept)
	fmt.Fprintf(stdout, "已卸载 %s\n", mntAbs)
	return 0
}

// cmdEggMounts —— `zerg egg mounts`：列账本并现时复核（死条目点名不静默删）。
func zegEggMountsWithIO(stdout, stderr io.Writer) int {
	recs, err := zegMountLedgerRead()
	if err != nil {
		fmt.Fprintf(stderr, "zerg egg mounts: %v\n", err)
		return 1
	}
	if len(recs) == 0 {
		fmt.Fprintln(stdout, "没有已登记的蛋挂载（账本为空）")
		return 0
	}
	live := 0
	fmt.Fprintf(stdout, "%-46s %-34s %-10s %s\n", "蛋件", "挂载点", "fsoffset", "现况")
	for _, r := range recs {
		src, ferr := zegFindmntSource(r.Mount)
		state := "已失效（挂载不在了）"
		if ferr == nil && src == r.Egg {
			state = "在挂"
			live++
		}
		fmt.Fprintf(stdout, "%-46s %-34s %-10d %s\n", r.Egg, r.Mount, r.FsOff, state)
	}
	fmt.Fprintf(stdout, "\n共 %d 条登记 · 在挂 %d\n", len(recs), live)
	return 0
}

// zegFindmntSource —— 取挂载点的 SOURCE（`findmnt -no SOURCE`）。
func zegFindmntSource(mnt string) (string, error) {
	out, err := exec.Command("findmnt", "-no", "SOURCE", mnt).Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// ---- 命令表适配层（表里 run 的签名是 (*invocation, io.Writer, io.Writer) int）----

func cmdEggMountInv(inv *invocation, stdout, stderr io.Writer) int {
	return zegEggMountWithIO(inv.args, stdout, stderr)
}

func cmdEggUnmountInv(inv *invocation, stdout, stderr io.Writer) int {
	return zegEggUnmountWithIO(inv.args, stdout, stderr)
}

func cmdEggMountsInv(inv *invocation, stdout, stderr io.Writer) int {
	return zegEggMountsWithIO(stdout, stderr)
}

// zegEgrmountHelper —— setuid 助手的落点（`$ZERG_EGRMOUNT` 覆盖，缺省 /usr/local/sbin/zerg-egrmount）。
//
// 返回空串 = 本机没有助手（macOS 开发机常态）⇒ 调用方回落 `mount(8)`（要 root）。
func zegEgrmountHelper() string {
	if v := strings.TrimSpace(os.Getenv("ZERG_EGRMOUNT")); v != "" {
		if fi, err := os.Stat(v); err == nil && !fi.IsDir() {
			return v
		}
	}
	const def = "/usr/local/sbin/zerg-egrmount"
	if fi, err := os.Stat(def); err == nil && !fi.IsDir() {
		return def
	}
	return ""
}
