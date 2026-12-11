//go:build darwin

// backend_seatbelt_it_darwin_test.go — seatbelt 后端的**真跑**六格（本机 darwin 才有意义）。
//
// 六格与判据（每一格都断言 rc 的**数字**，不只看「成功/失败」）：
//
//	① exit 0            ⇒ RC=0
//	② exit 7            ⇒ RC=7（退出码透传，不许归一成 1）
//	③ 写操作被拒         ⇒ 非 0，且文件**真没落盘**；正控：茧内 tmp 可写
//	④ 网络被拒           ⇒ 非 0（实测 6 = curl 解析不了）
//	⑤ 超时               ⇒ TimedOut=true 且 RC=124（不许伪装成 0，也不许报 Signal）
//	⑥ 进程不存在         ⇒ 非 0（实测 71 = sandbox-exec 的 EX_OSERR；实例不存在 ⇒ ErrInstanceNotFound）
//
// ★ 负控（第⑦格，单独一个测试）：把网络档翻成「放开」⇒ ④ 必须**变红**（curl 真通）。
// 变不红说明那道闸没牙，profile 里那行字只是装饰。
package cocoon

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// seatbeltLiveBackend — 造一个落到 t.TempDir() 的后端 + 一座茧。
func seatbeltLiveBackend(t *testing.T) (*SeatbeltBackend, Instance, string) {
	t.Helper()
	if _, err := os.Stat(seatbeltBinaryDefault); err != nil {
		t.Skipf("本机没有 %s（%v）", seatbeltBinaryDefault, err)
	}
	dir := t.TempDir()
	be := NewSeatbeltBackend()
	if err := be.SetCocoonDir(dir); err != nil {
		t.Fatalf("SetCocoonDir: %v", err)
	}
	inst, err := be.Provision(context.Background(), &Spec{
		Cocoon: CocoonSpec{Name: "seatbelt-it", Net: NetNone},
	})
	if err != nil {
		t.Fatalf("Provision: %v", err)
	}
	return be, inst, inst.Root
}

// TestSeatbeltSixCellsLive — 六格逐格真跑并把「命令 / rc」打进日志（README 的六格表就是它）。
func TestSeatbeltSixCellsLive(t *testing.T) {
	be, inst, root := seatbeltLiveBackend(t)
	ctx := context.Background()

	cell := func(name, cmd string, res ExecResult, err error) {
		if err != nil {
			t.Fatalf("%s: Exec 返回错误（这一格要的是 rc，不是 err）：%v", name, err)
		}
		t.Logf("%s | %s | rc=%d signal=%q timed_out=%v ms=%d", name, cmd, res.RC, res.Signal, res.TimedOut, res.MS)
	}

	// ①
	res, err := be.Exec(ctx, inst, []string{"/bin/sh", "-c", "exit 0"}, ExecOpts{Timeout: 10 * time.Second})
	cell("① exit 0", "/bin/sh -c 'exit 0'", res, err)
	if err != nil || !res.Success() {
		t.Fatalf("① 期望 RC=0 成功，得到 %+v（err=%v）", res, err)
	}

	// ②
	res, err = be.Exec(ctx, inst, []string{"/bin/sh", "-c", "exit 7"}, ExecOpts{Timeout: 10 * time.Second})
	cell("② exit 7", "/bin/sh -c 'exit 7'", res, err)
	if err != nil {
		t.Fatalf("② Exec: %v", err)
	}
	if res.RC != 7 || res.Signal != "" || res.TimedOut {
		t.Fatalf("② 期望 RC=7 且无信号/无超时，得到 %+v", res)
	}

	// ③ 写被拒（负） + 茧内 tmp 可写（正控）
	outside := filepath.Join(root, "outside.txt")
	res, err = be.Exec(ctx, inst, []string{"/bin/sh", "-c", "touch " + outside}, ExecOpts{Timeout: 10 * time.Second})
	cell("③ 写操作被拒", "touch <茧根>/outside.txt", res, err)
	if err != nil {
		t.Fatalf("③ Exec: %v", err)
	}
	if res.RC == 0 {
		t.Fatalf("③ 期望写被拒（非 0），却成功了：%+v", res)
	}
	if _, statErr := os.Stat(outside); statErr == nil {
		t.Fatalf("③ 写被拒，但文件真落盘了：%s", outside)
	}
	inside := filepath.Join(root, seatbeltScratchDirName, "ok.txt")
	res, err = be.Exec(ctx, inst, []string{"/bin/sh", "-c", "touch " + inside}, ExecOpts{Timeout: 10 * time.Second})
	cell("③+ 茧内 tmp 可写（正控）", "touch <茧根>/tmp/ok.txt", res, err)
	if err != nil || res.RC != 0 {
		t.Fatalf("③+ 期望可写面能写（RC=0），得到 %+v（err=%v）", res, err)
	}
	if _, statErr := os.Stat(inside); statErr != nil {
		t.Fatalf("③+ 报了成功但文件不在：%v", statErr)
	}

	// ④ 网络被拒
	netDenied := []string{"/usr/bin/curl", "-sS", "-m", "5", "-o", "/dev/null", "https://example.com"}
	res, err = be.Exec(ctx, inst, netDenied, ExecOpts{Timeout: 20 * time.Second})
	cell("④ 网络被拒", "curl -sS -m 5 -o /dev/null https://example.com", res, err)
	if err != nil {
		t.Fatalf("④ Exec: %v", err)
	}
	if res.RC == 0 {
		t.Fatalf("④ 期望网络被拒（非 0），却通了：%+v stderr=%s", res, res.Stderr)
	}

	// ⑤ 超时
	res, err = be.Exec(ctx, inst, []string{"/bin/sh", "-c", "sleep 5"}, ExecOpts{Timeout: 300 * time.Millisecond})
	cell("⑤ 超时", "/bin/sh -c 'sleep 5' (timeout=300ms)", res, err)
	if err != nil {
		t.Fatalf("⑤ Exec: %v", err)
	}
	if !res.TimedOut || res.RC != RCTimeout || res.Signal != "" {
		t.Fatalf("⑤ 期望 TimedOut=true RC=124 Signal=\"\"，得到 %+v", res)
	}
	if res.MS > 4000 {
		t.Fatalf("⑤ 超时没真叫停（墙钟 %dms，sleep 5s 应该被杀）", res.MS)
	}

	// ⑥ 进程不存在（两条：可执行文件不在 / 实例不在）
	res, err = be.Exec(ctx, inst, []string{"/nonexistent-seatbelt-xyz"}, ExecOpts{Timeout: 10 * time.Second})
	cell("⑥ 进程不存在（可执行文件不在）", "/nonexistent-seatbelt-xyz", res, err)
	if err != nil {
		t.Fatalf("⑥ Exec: %v", err)
	}
	if res.RC == 0 {
		t.Fatalf("⑥ 期望非 0（sandbox-exec execvp 失败），得到 %+v", res)
	}
	// ★ 实测 71 = EX_OSERR，是 sandbox-exec **自己**的码；本层原样透传，不改写成 1。
	if res.RC != 71 {
		t.Logf("⑥ 提示：本机实测 rc=%d（先前记录为 71 = EX_OSERR）", res.RC)
	}
	_, err = be.Exec(ctx, Instance{ID: "seatbelt-404", Backend: seatbeltBackendName}, []string{"/bin/sh", "-c", "exit 0"}, ExecOpts{})
	if !errors.Is(err, ErrInstanceNotFound) {
		t.Fatalf("⑥ 实例不存在应 ErrInstanceNotFound，得到 %v", err)
	}
	t.Logf("⑥ 进程不存在（实例不在） | Instance{ID:seatbelt-404} | err=%v", err)
}

// TestSeatbeltNetworkNegativeControl — 第⑦格：**去掉禁网** ⇒ ④ 必须变红（证明闸有牙）。
//
// 做法：同一 argv、同一后端，只把契约翻成 `net = "host"`（HostNet()⇒true ⇒ profile 里
// `(deny network*)` 变 `(allow network*)`）。curl 从「非 0」变成 0 ⇒ 那一行是**载荷**，
// 不是注释。
//
// ★ 前置：本机本来就要能上网（先跑一次沙箱外的 curl）。连不上就 skip —— 那是机房的问题，
// 不是闸的问题（把 skip 写成 fail 会让红/绿取决于网络）。
func TestSeatbeltNetworkNegativeControl(t *testing.T) {
	if _, err := os.Stat(seatbeltBinaryDefault); err != nil {
		t.Skipf("本机没有 %s（%v）", seatbeltBinaryDefault, err)
	}
	if err := exec.Command("/usr/bin/curl", "-sS", "-m", "8", "-o", "/dev/null", "https://example.com").Run(); err != nil {
		t.Skipf("本机出不了网（%v）：负控没有对照基线，跳过而不是判红", err)
	}

	dir := t.TempDir()
	be := NewSeatbeltBackend()
	if err := be.SetCocoonDir(dir); err != nil {
		t.Fatalf("SetCocoonDir: %v", err)
	}
	// 对照茧：net = host（=「去掉禁网」）
	host, err := be.Provision(context.Background(), &Spec{Cocoon: CocoonSpec{Name: "seatbelt-host", Net: NetHost}})
	if err != nil {
		t.Fatalf("Provision(host): %v", err)
	}
	// 基线茧：net = none（缺省档）
	none, err := be.Provision(context.Background(), &Spec{Cocoon: CocoonSpec{Name: "seatbelt-none", Net: NetNone}})
	if err != nil {
		t.Fatalf("Provision(none): %v", err)
	}

	argv := []string{"/usr/bin/curl", "-sS", "-m", "8", "-o", "/dev/null", "https://example.com"}
	denied, err := be.Exec(context.Background(), none, argv, ExecOpts{Timeout: 20 * time.Second})
	if err != nil {
		t.Fatalf("Exec(none): %v", err)
	}
	allowed, err := be.Exec(context.Background(), host, argv, ExecOpts{Timeout: 20 * time.Second})
	if err != nil {
		t.Fatalf("Exec(host): %v", err)
	}
	t.Logf("负控 N3 | net=none rc=%d · net=host rc=%d（去掉禁网那一格必须变红）", denied.RC, allowed.RC)
	if denied.RC == 0 {
		t.Fatalf("基线（net=none）就该拒网，却通了：rc=%d", denied.RC)
	}
	if allowed.RC != 0 {
		t.Fatalf("★ 去掉禁网后网络仍不通（rc=%d）⇒ ④ 那一格不是靠 profile 那行拦的，网闸没牙："+
			"请看 stderr=%s", allowed.RC, allowed.Stderr)
	}
}

// TestSeatbeltCrossProcessExec — 两个**独立**后端实例（= 两个进程：open 一个、exec 一个）
// 共享同一个茧目录：后者必须查到前者签发的号，并拿到**真 rc**。
//
// ★ 这一格是本后端的存在理由：probe §5 的结论是「fake 跨进程查得到实例、但 rc 拿不到」。
// 这里两件事一起成立 —— 查得到 + rc 是子进程的真退出码（7 就是 7）。
// ★ 它也是「盘上实例表」的牙：把 mergePersistLocked 那一步删掉，本格会退化成
// ErrInstanceNotFound（正是 CLI 上见过的那个 `茧实例不存在: "seatbelt-1"`）。
func TestSeatbeltCrossProcessExec(t *testing.T) {
	if _, err := os.Stat(seatbeltBinaryDefault); err != nil {
		t.Skipf("本机没有 %s（%v）", seatbeltBinaryDefault, err)
	}
	dir := t.TempDir() // 同一个茧目录 = 同一台机器上两个 CLI 进程看到的那个目录

	// 进程 A：open
	a := NewSeatbeltBackend()
	if err := a.SetCocoonDir(dir); err != nil {
		t.Fatalf("A.SetCocoonDir: %v", err)
	}
	inst, err := a.Provision(context.Background(), &Spec{Cocoon: CocoonSpec{Name: "xp", Net: NetNone}})
	if err != nil {
		t.Fatalf("A.Provision: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, seatbeltStateName)); err != nil {
		t.Fatalf("签发后盘上该有实例表：%v", err)
	}

	// 进程 B：exec（内存里没有 A 的账）
	b := NewSeatbeltBackend()
	if err := b.SetCocoonDir(dir); err != nil {
		t.Fatalf("B.SetCocoonDir: %v", err)
	}
	res, err := b.Exec(context.Background(), Instance{ID: inst.ID, Backend: seatbeltBackendName, Root: inst.Root},
		[]string{"/bin/sh", "-c", "exit 7"}, ExecOpts{Timeout: 10 * time.Second})
	if err != nil {
		t.Fatalf("B.Exec 应查得到 A 签发的号（盘上实例表），得到 %v", err)
	}
	if res.RC != 7 {
		t.Fatalf("B.Exec 应拿到真 rc=7，得到 %+v", res)
	}

	// 进程 C：close（第三个进程）⇒ 盘上置 gone、茧根删掉
	c := NewSeatbeltBackend()
	if err := c.SetCocoonDir(dir); err != nil {
		t.Fatalf("C.SetCocoonDir: %v", err)
	}
	if err := c.Destroy(context.Background(), Instance{ID: inst.ID, Backend: seatbeltBackendName, Root: inst.Root}); err != nil {
		t.Fatalf("C.Destroy（跨进程）: %v", err)
	}
	if _, err := os.Stat(inst.Root); !os.IsNotExist(err) {
		t.Fatalf("C.Destroy 后茧根该没了：%v", err)
	}
	// 再 exec 一次：盘上已经 gone ⇒ ErrInstanceGone（不是 not-found，也不是 rc=0）
	if _, err := b.Exec(context.Background(), Instance{ID: inst.ID, Backend: seatbeltBackendName}, []string{"/bin/sh", "-c", "exit 0"}, ExecOpts{}); !errors.Is(err, ErrInstanceGone) {
		t.Fatalf("销毁后跨进程 exec 应 ErrInstanceGone，得到 %v", err)
	}
	// 幂等：再 close 一次不该报错
	if err := c.Destroy(context.Background(), Instance{ID: inst.ID, Backend: seatbeltBackendName}); err != nil {
		t.Fatalf("跨进程 close 幂等：%v", err)
	}
}

// TestSeatbeltInstanceLifecycle — 五动作的记账面：Provision 不落进程、Destroy 幂等、
// 销毁后 Exec 报 Gone、跨平台都不许「假装成功」。
func TestSeatbeltInstanceLifecycle(t *testing.T) {
	be, inst, root := seatbeltLiveBackend(t)
	ctx := context.Background()

	if inst.PID != 0 {
		t.Fatalf("Provision 不该起进程（PID 恒 0），得到 %d", inst.PID)
	}
	if fi, err := os.Stat(filepath.Join(root, seatbeltScratchDirName)); err != nil || !fi.IsDir() {
		t.Fatalf("茧根下该有可写面 %s：%v", seatbeltScratchDirName, err)
	}
	if pids := be.InstancePIDs(inst); len(pids) != 0 {
		t.Fatalf("还没 exec 就不该有 pid，得到 %v", pids)
	}
	if err := be.Destroy(ctx, inst); err != nil {
		t.Fatalf("Destroy: %v", err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("Destroy 后茧根该没了：%v", err)
	}
	if err := be.Destroy(ctx, inst); err != nil {
		t.Fatalf("Destroy 幂等：第二次应 nil，得到 %v", err)
	}
	if _, err := be.Exec(ctx, inst, []string{"/bin/sh", "-c", "exit 0"}, ExecOpts{}); !errors.Is(err, ErrInstanceGone) {
		t.Fatalf("销毁后 Exec 应 ErrInstanceGone，得到 %v", err)
	}

	// 能力面自检：不许宣称自己没有的东西。
	caps, err := be.Capabilities()
	if err != nil {
		t.Fatalf("Capabilities: %v", err)
	}
	if caps.Platform != PlatformDarwin || caps.Expose || caps.Overlay || caps.ProcessTreeKill {
		t.Fatalf("能力声明与实情不符：%+v", caps)
	}
	if !strings.Contains(caps.Isolation, "seatbelt") {
		t.Fatalf("Isolation 该点名 seatbelt：%q", caps.Isolation)
	}

	// 挂载 / 端口：本后端不做 ⇒ 必须 ErrBackendUnsupported（✗ 不许 nil / 假装成功）。
	live, err := be.Provision(ctx, &Spec{Cocoon: CocoonSpec{Name: "seatbelt-mount", Net: NetNone}})
	if err != nil {
		t.Fatalf("Provision(mount): %v", err)
	}
	if err := be.Mount(ctx, live, "/tmp", "/mnt/x", true); !errors.Is(err, ErrBackendUnsupported) {
		t.Fatalf("Mount 应 ErrBackendUnsupported，得到 %v", err)
	}
	if _, err := be.Expose(ctx, live, 8000, ""); !errors.Is(err, ErrBackendUnsupported) {
		t.Fatalf("Expose 应 ErrBackendUnsupported，得到 %v", err)
	}
	// 给了 rootfs ⇒ 拒（本后端不换根，不许退回宿主根）。
	if _, err := be.Provision(ctx, &Spec{Cocoon: CocoonSpec{Name: "seatbelt-rootfs", Net: NetNone, Rootfs: "/tmp/nonexistent-rootfs"}}); !errors.Is(err, ErrBackendUnsupported) {
		t.Fatalf("给 rootfs 应 ErrBackendUnsupported，得到 %v", err)
	}
}
