//go:build darwin

// backend_seatbelt.go — macOS 真后端：**拼 SBPL profile + 管进程/目录**（v3 §F 的 darwin 行）。
//
// 定位（不要越界）：
//   - 隔离本体由内核 seatbelt 提供（`sandbox-exec -p <profile>`，profile 走 stdin 之外的 argv）；
//   - 判定全在控制面（身份认证、端口策略、契约校验）；本层只报事实；
//   - 不读茧内的 cocoon.toml，不在茧根内跑解释器/git/make，不跟符号链接删东西。
//
// ★ 为什么本机要有这条后端（实测结论，见 cocoon-probe-5-20261027.md）：fake 后端跨进程
// 回放不了（`exec` 拿不到真 rc），而 netns 在 macOS 根本不存在（`unshare -n` rc=127、
// libSystem 无 unshare/setns 符号）。**seatbelt 是这台机器上唯一能给真 rc 的隔离面**：
// `ls` rc=0 · `curl` rc=6 · `touch` rc=1 · `sh -c 'exit 7'` **rc=7**（透传）。
//
// ★ 撞硬约束（照实登记，不假装已做；README 的 [X] 表逐条对应）：
//
//	Ⅰ. **无换根**：seatbelt 不 chroot、macOS 无 overlayfs ⇒ 契约给了 `[茧].rootfs`（且不是 "/"）
//	   时 Provision 直接拒（ErrBackendUnsupported）。✗ 不静默退回「宿主根」—— 那正是本层要
//	   消灭的「茧里跑宿主二进制」。
//	Ⅱ. **无 bind mount**：`mount -t nullfs` 实测 errno 72（No such file or directory），
//	   跨卷硬链 EXDEV ⇒ Mount 一律 ErrBackendUnsupported（要挂面只能走「硬链农场」，probe §2）。
//	Ⅲ. **无端口转发**：没有 DNAT；茧与调用方同网络栈 ⇒ Expose 一律 ErrBackendUnsupported，
//	   要连就直连 127.0.0.1:<inner>（Linux/nsjail 是同一口径）。
//	Ⅳ. **无内核级整树回收**：没有 cgroup、也没有 pidns ⇒ 只有 setpgid + kill(-pgid)。
//	   setsid 跑出进程组的孙进程会漏（能力表里 ProcessTreeKill=false 说的就是这条）。
//	Ⅴ. **不分配伪终端**：ExecOpts.TTY=true 一律 ErrBackendUnsupported。
//	Ⅵ. **不换 env 之外的东西**：沙箱只约束「能做什么」，不约束「看得到什么进程」——
//	   `(deny default)` 顺手把 `ps` 也挡了，但那是副作用，不是承诺。
//
// ★ 超时（v2 §D）：到期 → 组内 SIGTERM → 宽限 KillGrace → SIGKILL。因为 sandbox-exec
// **原地 exec**（实测：沙箱里 `$$` 就是 sandbox-exec 那个 pid），所以 kill(-pid) 直接打在
// 目标进程上，不是打在一个包装进程上。
package cocoon

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Provision — 按契约登记一个茧（**不起进程**；服务由控制面按 Spec.Order 逐个 Exec）。
//
// 落盘面：BaseDir 非空 ⇒ 建 <BaseDir>/<id>（0700）与 <id>/tmp（茧内唯一可写面）；
// 空 ⇒ 不落盘（Instance.Root 为空 ⇒ 沙箱里没有可写面，只读根 + 禁网照样成立）。
func (b *SeatbeltBackend) Provision(ctx context.Context, spec *Spec) (Instance, error) {
	if spec == nil {
		return Instance{}, ErrNilSpec
	}
	if err := ctx.Err(); err != nil {
		return Instance{}, err
	}
	// 换根面在 Provision 就定死：给了 rootfs 却不支持，现在报比跑到一半报有用。
	if err := seatbeltCheckRootfs(spec); err != nil {
		return Instance{}, err
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	if b.insts == nil {
		b.insts = make(map[string]*seatbeltInstance)
	}
	// ★ 跨进程：新进程的 nextID 从 0 起 —— 不看盘就会把 seatbelt-1 再签发一遍，把上一个
	//   进程那号覆盖掉（同一座茧里两代实例同 id ⇒ exec 打到错的那本账）。
	if p := b.statePathLocked(); p != "" {
		prev, lerr := loadSeatbeltState(p)
		if lerr != nil {
			return Instance{}, lerr
		}
		if prev != nil && prev.NextID > b.nextID {
			b.nextID = prev.NextID
		}
	}
	b.nextID++
	id := fmt.Sprintf("%s-%d", seatbeltBackendName, b.nextID)
	st := &seatbeltInstance{
		id:       id,
		spec:     spec,
		cmdPaths: seatbeltContractCommandPaths(spec),
		mounts:   make(map[string]seatbeltMount),
		pids:     make(map[int]struct{}),
	}

	if b.BaseDir != "" {
		st.root = filepath.Join(b.BaseDir, id)
		if err := os.MkdirAll(st.root, seatbeltRootMode); err != nil {
			return Instance{}, fmt.Errorf("cocoon: seatbelt 建茧根 %s 失败: %w", st.root, err)
		}
		// 建了目录之后的任何报错都要收掉：留一个空茧根，`ls` 会看见一个不存在的实例。
		if err := os.MkdirAll(filepath.Join(st.root, seatbeltScratchDirName), seatbeltRootMode); err != nil {
			_ = os.RemoveAll(st.root)
			return Instance{}, fmt.Errorf("cocoon: seatbelt 建可写面 %s 失败: %w",
				filepath.Join(st.root, seatbeltScratchDirName), err)
		}
	}

	b.insts[id] = st
	// ★ 签发即落盘：exec / close 是**另两个进程**，不落盘就等于「签了个只有我自己知道的号」
	//   （实测：不落的形态下 `cocoon exec` 直接报「茧实例不存在」）。
	//   写不进盘 ⇒ 撤回内存条目并报错（宁红不假绿：留着它会让本进程 exec 通、下一个进程
	//   查不到 —— 那种「像成了」最难查）。
	if perr := b.mergePersistLocked(seatbeltRecOf(st)); perr != nil {
		delete(b.insts, id)
		if st.root != "" {
			_ = os.RemoveAll(st.root)
		}
		return Instance{}, perr
	}
	// ★ PID 恒 0：Provision 不起进程。调用方不许把 PID>0 当「活着」的判据。
	return Instance{ID: id, Backend: seatbeltBackendName, Root: st.root}, nil
}

// Exec — 在茧内跑 `sandbox-exec -p <profile> -- <argv>`（argv 不经宿主 shell）。
//
// 返回值的规矩与 Backend 契约一致：超时/信号杀**不算后端故障**（err == nil，事实写在
// ExecResult 里）；只有「结果拿不到」（实例不在、ctx 取消、拉不起 sandbox-exec）才返回 err。
//
// ★ 退出码真相（实测，别按直觉改）：
//
//	`sh -c 'exit 7'`                ⇒ RC=7      （sandbox-exec 原地 exec，真码透传）
//	`/nonexistent-xyz`              ⇒ RC=71     （sandbox-exec 自己 execvp 失败 = EX_OSERR）
//	profile 拼错 / 缺 (version 1)    ⇒ RC=65     （EX_DATAERR，sandbox-exec 自己退的）
//	exec 白名单外的程序              ⇒ RC=126    （shell 报 Operation not permitted）
//
// ★ 这三条**都不改写成 1**：把「起不来」归一成 1，上层就分不出「程序自己退 1」与
// 「沙箱根本没让它起来」—— 那正是 T3b 那类假绿的同族。
func (b *SeatbeltBackend) Exec(ctx context.Context, inst Instance, argv []string, opts ExecOpts) (ExecResult, error) {
	if err := opts.Validate(); err != nil {
		return ExecResult{}, err
	}
	if len(argv) == 0 || argv[0] == "" {
		return ExecResult{}, fmt.Errorf("%w: argv 为空或 argv[0] 为空", ErrBadArgv)
	}
	if opts.TTY {
		// 本后端不分配伪终端。TTY=true 却按普通管道跑，会静默改掉「行缓冲 / ^C 语义」
		// 这两件事（调用方以为拿到了 tty）⇒ 直接拒，比假装做到了强。
		return ExecResult{}, fmt.Errorf("%w: seatbelt 后端未分配伪终端（ExecOpts.TTY=true 未接）", ErrBackendUnsupported)
	}
	if err := ctx.Err(); err != nil {
		return ExecResult{}, err
	}

	spec, instRoot, cmdPaths, err := b.execView(inst)
	if err != nil {
		return ExecResult{}, err
	}

	// profile 在起进程**之前**拼好并自检：拼不出来（路径带引号等）就是参数错，
	// 不该等到 sandbox-exec 退 65 才发现（那时报错看不懂，且进程已经起过了）。
	//
	// ★ 三处来源，缺一不可（每一处都有真跑过的那一格对着它）：
	//   argv[0]        —— 这条命令自己要起得来（否则连 sh 都 126）；
	//   契约 [[命令]]   —— 服务要跑契约**登记过**的程序（未登记的仍拒，见 seatbeltContractCommandPaths）；
	//   AI socket      —— net=none 档唯一该通的那一个 unix socket（opts.Env 里取，见 seatbeltAISocketFromEnv）。
	execPaths := seatbeltAbsArgv0(argv[0])
	// ★ 已知边界（本缝**不改**）：这份白名单按 argv[0] 静态放行，不看 `sh -c` 里真正的目标程序。
	//   `sh -c "<脚本>"` 的第二层目标仍受 `(allow process-exec)` 约束 —— 要让服务跑契约登记的命令，
	//   得让它以直接目标出现（上面的 exec），或由契约 `[[命令]]` 登记它的 argv[0]。
	//   改写 `sh -c` 的 argv[0] 语义属于安全重构，是另一件事，不在本缝范围（见任务卡）。
	execPaths = append(execPaths, cmdPaths...)
	prof, err := seatbeltProfile(seatbeltProfileOptions{
		AllowNetwork: spec != nil && spec.HostNet(),
		ExecDirs:     b.execDirs(),
		ExecPaths:    execPaths,
		AISockets:    seatbeltAIAllowedSockets(opts.Env),
		WritableDirs: b.writableDirs(instRoot),
	})
	if err != nil {
		return ExecResult{}, err
	}

	bin := b.execPath()
	if _, err := exec.LookPath(bin); err != nil {
		return ExecResult{}, fmt.Errorf("cocoon: seatbelt 后端不可用：找不到可执行文件 %q（%w）", bin, err)
	}
	// `--` 隔开 profile 与 argv：否则 `argv[0]` 以 '-' 开头时会被当成 sandbox-exec 的旗标。
	args := append([]string{"-p", prof, "--"}, argv...)

	cmd := exec.Command(bin, args...)
	// 进程组：两条档的共同目标是「组号 == 子进程 pid」，这样 kill(-pid) 就是杀整棵树。
	//
	//	阻塞档 Setpgid：子进程自成一组，但仍在**本进程的会话**里（前台语义，超时可整组叫停）。
	//	后台档 Setsid：子进程自成**会话**（顺带自成进程组），与起它的 CLI 彻底脱钩。
	if opts.Detach {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	} else {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	}
	cmd.Env = seatbeltEnv(spec, opts.Env)
	// 本后端不换根 ⇒ 茧内路径就是宿主路径，opts.Dir 可以原样当 cwd 用。
	if opts.Dir != "" {
		cmd.Dir = opts.Dir
	}
	if opts.Stdin != nil {
		cmd.Stdin = bytes.NewReader(opts.Stdin)
	}

	var stdout, stderr bytes.Buffer
	if opts.LogPath != "" {
		// ★ 长驻服务落文件（见 ExecOpts.LogPath）：open 进程退场后管道读端就没了，
		//   服务下一次写 stdout/stderr 会撞 EPIPE —— 服务不该因为「起它的 CLI 走了」而死。
		//   ★ 落点由**宿主**打开：沙箱只约束子进程，这一句不受 `(deny default)` 管。
		if err := os.MkdirAll(filepath.Dir(opts.LogPath), 0o750); err != nil {
			return ExecResult{}, fmt.Errorf("cocoon: 建日志目录 %s 失败: %w", filepath.Dir(opts.LogPath), err)
		}
		lf, lerr := os.OpenFile(opts.LogPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if lerr != nil {
			return ExecResult{}, fmt.Errorf("cocoon: 打开日志 %s 失败: %w", opts.LogPath, lerr)
		}
		defer lf.Close() // 子进程有自己的 dup，这里关只影响本进程
		cmd.Stdout, cmd.Stderr = lf, lf
	} else {
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
	}

	start := time.Now()
	if err := cmd.Start(); err != nil {
		return ExecResult{}, fmt.Errorf("cocoon: 拉起 sandbox-exec 失败（%s）: %w", bin, err)
	}
	pid := cmd.Process.Pid
	b.addPID(inst.ID, pid)
	// ★ [X]-7：pid 与**起时刻**必须同源落账（刚拉起来、号还没被复用 ⇒ 此刻读到的才是这个进程的）。
	//   读不到就记空 ⇒ meta 那一格也空 ⇒ close 会**拒收这个 pid 并明告**（✗ 不默认杀）。
	b.recordPIDStart(inst.ID, pid)

	// ── 后台档：签出即返回，不等退出 ──────────────────────────────────
	//
	// ★ 这里**不 Wait**（Wait 会一直阻塞到服务结束），但也不能完全不 Wait：
	// 子进程退出后没人回收就留一个僵尸，判活会把它当「在跑」。所以起一个 goroutine 收尸、
	// 把退出观测记进 detached 表（DetachedStatus 靠它给真 rc）。
	if opts.Detach {
		d := &seatbeltDetach{done: make(chan struct{})}
		b.trackDetached(pid, d)
		go func() {
			waitErr := cmd.Wait()
			code, sig, werr := seatbeltExitOf(waitErr)
			if werr != nil {
				// 解码不了（罕见）：按「非零退出」记，绝不记成「正常完成 0」。
				code, sig = 1, 0
			}
			d.res, _ = seatbeltResult(code, sig, false, nil, nil, time.Since(start).Milliseconds())
			close(d.done)
		}()
		// RC=0 + PID：语义是「进程已签出」，不是「服务已就绪」（见 ExecOpts.Detach 硬约束③）。
		return ExecResult{RC: 0, PID: pid, MS: time.Since(start).Milliseconds()}, nil
	}

	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()

	var waitErr error
	timedOut := false
	if opts.Timeout > 0 {
		timer := time.NewTimer(opts.Timeout)
		defer timer.Stop()
		select {
		case waitErr = <-waitCh:
		case <-timer.C:
			timedOut = true
			b.killGroup(pid, syscall.SIGTERM)
			if b.KillGrace <= 0 {
				b.killGroup(pid, syscall.SIGKILL)
				waitErr = <-waitCh
				break
			}
			grace := time.NewTimer(b.KillGrace)
			defer grace.Stop()
			select {
			case waitErr = <-waitCh:
			case <-grace.C:
				b.killGroup(pid, syscall.SIGKILL)
				waitErr = <-waitCh
			}
		case <-ctx.Done():
			b.killGroup(pid, syscall.SIGKILL)
			<-waitCh
			b.dropPID(inst.ID, pid)
			return ExecResult{}, ctx.Err()
		}
	} else {
		select {
		case waitErr = <-waitCh:
		case <-ctx.Done():
			b.killGroup(pid, syscall.SIGKILL)
			<-waitCh
			b.dropPID(inst.ID, pid)
			return ExecResult{}, ctx.Err()
		}
	}

	// 收尾：一次性 exec 不该留下后台孙进程（主进程退了但组里还有残留时，这一刀收掉）。
	b.killGroup(pid, syscall.SIGKILL)
	b.dropPID(inst.ID, pid)

	exitCode, signum, werr := seatbeltExitOf(waitErr)
	if werr != nil {
		return ExecResult{}, werr
	}
	return seatbeltResult(exitCode, signum, timedOut, stdout.Bytes(), stderr.Bytes(),
		time.Since(start).Milliseconds())
}

// seatbeltExitOf — cmd.Wait 的错 → (退出码, 信号号, 解码错误)。
//
// ★ 两条档共用一份口径（阻塞档与后台档的收尸），免得「后台档的退出码」长成另一套。
// 被信号杀时报信号号、退出码报 0；正常退出报退出码、信号号报 0。
func seatbeltExitOf(waitErr error) (exitCode, signum int, err error) {
	if waitErr == nil {
		return 0, 0, nil
	}
	var ee *exec.ExitError
	if !errors.As(waitErr, &ee) {
		return 0, 0, fmt.Errorf("cocoon: 等 sandbox-exec 退出失败: %w", waitErr)
	}
	if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 0, int(ws.Signal()), nil
	}
	return ee.ExitCode(), 0, nil
}

// Mount — **不支持**：macOS 没有 bind mount（nullfs 实测 errno 72），也没有 overlayfs。
//
// 登记一张表**不算实现**：挂了不等于茧内看得见那个路径。所以这里一律拒，
// 而不是「记下来、跑起来、发现文件不在」—— 后者是最难查的一类假绿。
func (b *SeatbeltBackend) Mount(ctx context.Context, inst Instance, hostPath, innerPath string, ro bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	b.mu.Lock()
	_, err := b.lookupOrDiskLocked(inst)
	b.mu.Unlock()
	if err != nil {
		return err
	}
	if hostPath == "" || innerPath == "" {
		return fmt.Errorf("%w: 宿主/茧内路径都不得为空（host=%q inner=%q）", ErrBadMount, hostPath, innerPath)
	}
	return fmt.Errorf("%w: seatbelt 后端不提供挂载面（macOS 无 bind/nullfs：`mount -t nullfs` 实测 errno 72；"+
		"无 overlayfs）—— 要访问宿主文件请用硬链农场，或由调用方把路径放进可写面 WritableDirs", ErrBackendUnsupported)
}

// Expose — **不支持**：没有 DNAT，茧与调用方共享宿主网络栈（与 Linux/nsjail 同口径）。
//
// 返回 ErrBackendUnsupported 而不是「假装映射成功、把 inner 原样返回」：后者会让上层
// 以为有转发链路，出问题时查错方向。
func (b *SeatbeltBackend) Expose(ctx context.Context, inst Instance, innerPort int, bind string) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	b.mu.Lock()
	_, err := b.lookupOrDiskLocked(inst)
	b.mu.Unlock()
	if err != nil {
		return 0, err
	}
	if innerPort < 1 || innerPort > 65535 {
		return 0, fmt.Errorf("%w: 茧内端口 %d 越界（1..65535）", ErrBadPort, innerPort)
	}
	if bind == "" {
		bind = DefaultBind
	}
	if !isLoopbackBind(bind) {
		return 0, fmt.Errorf("%w: %q（默认/唯一允许 %s）", ErrBindNotLoopback, bind, DefaultBind)
	}
	return 0, fmt.Errorf("%w: seatbelt 后端不做端口转发（无 DNAT；茧与调用方同一宿主网络栈），"+
		"请由调用方直连 %s:%d", ErrBackendUnsupported, bind, innerPort)
}

// Destroy — 收进程组、删茧根。**幂等**：已销毁的再调返回 nil（id 从没 provision 过仍是
// ErrInstanceNotFound ——「幂等」不等于「什么都收」）。
func (b *SeatbeltBackend) Destroy(ctx context.Context, inst Instance) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	st, err := b.lookupLockedAnyState(inst)
	if err != nil {
		// ★ 跨进程：`close` 在另一个进程里，内存表必然 miss ⇒ 盘上那一号置 gone 并落盘。
		//   盘上也没有 ⇒ 原样报 ErrInstanceNotFound（「幂等」不等于「什么都收」）。
		if errors.Is(err, ErrInstanceNotFound) {
			return b.destroyOnDiskLocked(inst)
		}
		return err
	}
	if st.gone {
		return nil
	}

	// ① 先把还活着的组收掉（Destroy 可能被用在「Exec 还在跑」的情形，且**多服务**茧
	//    同时挂着好几个 exec 主进程 —— 只收 st.pid 那一个会漏掉其余服务）。
	live := make([]int, 0, len(st.pids)+1)
	for pid := range st.pids {
		if pid > 0 {
			live = append(live, pid)
		}
	}
	if st.pid > 0 && len(live) == 0 {
		live = append(live, st.pid)
	}
	sort.Ints(live)
	for _, pid := range live {
		b.killGroup(pid, syscall.SIGTERM)
	}
	b.waitGroupsGone(live, b.KillGrace)
	for _, pid := range live {
		b.killGroup(pid, syscall.SIGKILL)
	}
	st.pid = 0
	st.pids = make(map[int]struct{})

	// ② 茧根：整棵删（只删后端自己造的目录；RemoveAll 遇符号链接只删链、不跟进去）。
	var errs []error
	if st.root != "" {
		if rerr := b.reapRoot(st.root); rerr != nil {
			errs = append(errs, rerr)
		}
	}
	st.gone = true
	// ★ 「已收过」也要落盘：否则这条只活在本进程里，下一个进程的 exec 还会把这一号当活的
	//   ——「已销毁」那条判据就永远测不到。
	if perr := b.mergePersistLocked(seatbeltRecOf(st)); perr != nil {
		errs = append(errs, perr)
	}
	return errors.Join(errs...)
}

// Capabilities — 本后端在 darwin 上**能给什么**（照实写，不借平台表）。
//
// ★ 为什么不借 DarwinCapabilities()：那张表说的是「VZ VM 那条路」（Isolation="VZ VM"），
// 与 seatbelt 不是一件事。宣称 VZ 会给编排层一个不存在的隔离面。
func (b *SeatbeltBackend) Capabilities() (Capabilities, error) {
	c := Capabilities{
		Platform:      PlatformDarwin,
		Isolation:     "seatbelt（SBPL 应用沙箱：只读根 + 默认拒网 + exec 白名单；无 namespace/cgroup/镜像根）",
		PeerIdentity:  PeerIdentityWeak,
		PeerMechanism: "无（seatbelt 是进程级沙箱，不签对端身份；身份只能靠令牌）",
		// 没有 cgroup、没有 pidns ⇒ 只有 killpg。已 setsid/被 reparent 的孙进程会漏。
		ProcessTreeKill:     false,
		KillMechanism:       "setpgid + kill(-pgid)（无内核级整树回收；setsid 跑出进程组的孙进程会漏）",
		SymlinkNoFollow:     false,
		SymlinkMechanism:    "未接（本层不做 O_NOFOLLOW；路径解析由调用方负责）",
		CrossMountGuard:     false,
		CrossMountMechanism: "未接（无 RESOLVE_NO_XDEV 等价物；本后端也不提供挂载面）",
		Expose:              false,
		ExposeMechanism:     "无端口转发（无 DNAT；茧与调用方同宿主网络栈 ⇒ 直连 127.0.0.1:<inner>）",
		Overlay:             false,
		OverlayMechanism:    "无 overlayfs（macOS 无 overlay；可写面只有 <茧根>/tmp 与 WritableDirs）",
		// ── 契约面：seatbelt 是**进程级沙箱**，没有挂载面 ⇒ 靠挂载才落地的三张脸都是 false。
		// ★ 这不是「没实现」而是「这条路在 macOS 上不存在」：mount -t nullfs 实测 errno 72
		//   （Mount 本身也以 ErrBackendUnsupported 拒）。先前 open 走到 Mount 才炸，报错还被
		//   包成「挂载失败（实例已销毁）」⇒ 现在由前置门在零写入处一次说清。
		Stub:       false,
		StubHow:    "无挂载面（macOS 无 bind/nullfs：mount -t nullfs 实测 errno 72）⇒ 替身挂不进茧",
		ROMount:    false,
		ROMountHow: "无挂载面（同上：nullfs errno 72、无 overlayfs）⇒ 一条只读绑定都做不了",
		// UDS 不走挂载：socket 在宿主路径上，由 SBPL 放行出站 unix socket 即可（见 shared profile）。
		UDS:     true,
		UDSHow:  "SBPL 放行到 ai.sock 的出站 unix socket（不换根 ⇒ socket 走宿主路径，不需要挂载；读面是 allow file-read*）",
		Farm:    false,
		FarmHow: "无挂载面：农场是「建树 + 对农场根挂一次」，最后那一次 RO 挂载在 seatbelt 上同样做不了 ⇒ /data 落不了地",
	}
	if err := c.Validate(); err != nil {
		return Capabilities{}, err
	}
	return c, nil
}

// InstancePIDs — 该实例当前还在跑的 exec 主进程（升序）。空/nil = 没有活进程。
func (b *SeatbeltBackend) InstancePIDs(inst Instance) []int {
	b.mu.Lock()
	defer b.mu.Unlock()
	st, ok := b.insts[inst.ID]
	if !ok || st == nil || st.gone {
		return nil
	}
	out := make([]int, 0, len(st.pids))
	for pid := range st.pids {
		if pid > 0 {
			out = append(out, pid)
		}
	}
	sort.Ints(out)
	return out
}

// DetachedStatus — 实现 DetachedProbe：后台档进程现在还在不在。
//
// 两条路（顺序要紧）：
//
//	① 本进程起的（detached 表里有）⇒ 看收尸 goroutine 的退出观测。★ 比 kill(0) 准：
//	   进程刚退、还没被 wait 掉时它还在进程表里，kill(0) 只能判「在」而给不出退出码。
//	② 不是本进程起的（`close` 是另一个进程 / CLI 早退场）⇒ 只能按 kill(pid,0) 判，
//	   退出码拿不到 ⇒ 如实报 RC=1（✗ 不许猜 0，那会被读成「正常完成」）。
func (b *SeatbeltBackend) DetachedStatus(pid int) (alive bool, exited bool, res ExecResult) {
	if pid <= 0 {
		return false, true, ExecResult{RC: 1}
	}
	b.mu.Lock()
	d := b.detached[pid]
	b.mu.Unlock()
	if d != nil {
		select {
		case <-d.done:
			return false, true, d.res
		default:
			return true, false, ExecResult{}
		}
	}
	if seatbeltPidRunning(pid) {
		return true, false, ExecResult{}
	}
	return false, true, ExecResult{RC: 1}
}

// ── 内部 ──────────────────────────────────────────────────────────────

// execPath — sandbox-exec 路径（空 = 缺省）。
func (b *SeatbeltBackend) execPath() string {
	if p := strings.TrimSpace(b.ExecPath); p != "" {
		return p
	}
	return seatbeltBinaryDefault
}

// execDirs — process-exec 白名单目录（空 = 缺省系统面）。
func (b *SeatbeltBackend) execDirs() []string {
	if len(b.ExecDirs) > 0 {
		return b.ExecDirs
	}
	return seatbeltDefaultExecDirs
}

// writableDirs — 本次 exec 的可写面：`<茧根>/tmp`（存在才算）+ 调用方给的 WritableDirs。
//
// ★ 只给「存在」的目录：把不存在的路径写进 profile 不会报错，只会让「为什么写不进去」
// 变成一条无从查起的谜（sandbox 的拒绝文案永远不会说「这个目录不在」）。
func (b *SeatbeltBackend) writableDirs(instRoot string) []string {
	out := make([]string, 0, 1+len(b.WritableDirs))
	if instRoot != "" {
		tmp := filepath.Join(instRoot, seatbeltScratchDirName)
		if fi, err := os.Stat(tmp); err == nil && fi.IsDir() {
			out = append(out, tmp)
		}
	}
	for _, d := range b.WritableDirs {
		if fi, err := os.Stat(d); err == nil && fi.IsDir() {
			out = append(out, d)
		}
	}
	return out
}

// execView — 取一次 exec 要用的快照（spec + 茧根）。
//
// 拷完就放锁：Exec 可能跑很久，不能攥着锁等进程退出（Destroy/Mount 会被饿死）。
func (b *SeatbeltBackend) execView(inst Instance) (*Spec, string, []string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	st, err := b.lookupOrDiskLocked(inst)
	if err != nil {
		return nil, "", nil, err
	}
	return st.spec, st.root, st.cmdPaths, nil
}

// lookupLocked — 按 ID + 后端名校验归属（不信任调用方拼出来的 Instance），并拒已销毁实例。
func (b *SeatbeltBackend) lookupLocked(inst Instance) (*seatbeltInstance, error) {
	st, err := b.lookupLockedAnyState(inst)
	if err != nil {
		return nil, err
	}
	if st.gone {
		return nil, fmt.Errorf("%w: %q", ErrInstanceGone, inst.ID)
	}
	return st, nil
}

// lookupLockedAnyState — 同上但不判 gone（Destroy 要能对已销毁实例返回 nil）。
func (b *SeatbeltBackend) lookupLockedAnyState(inst Instance) (*seatbeltInstance, error) {
	if inst.Backend != seatbeltBackendName {
		return nil, fmt.Errorf("%w: 句柄后端是 %q，不是 %q", ErrInstanceNotFound, inst.Backend, seatbeltBackendName)
	}
	st, ok := b.insts[inst.ID]
	if !ok || st == nil {
		return nil, fmt.Errorf("%w: %q", ErrInstanceNotFound, inst.ID)
	}
	return st, nil
}

// lookupOrDiskLocked — 先查内存，miss 再查盘上实例表（跨进程唯一入口）。
//
// ★ 两条**不**往盘上落：① 已在内存里查到的不必再读盘（盘可能比内存旧）；
// ② 内存里明确是「已销毁」（ErrInstanceGone）的，直接报 Gone —— 不许被盘上那份旧态翻案。
// 只有「内存里压根没这一号」才去盘上找：那正是 open / exec / close 三个进程的场景。
func (b *SeatbeltBackend) lookupOrDiskLocked(inst Instance) (*seatbeltInstance, error) {
	st, err := b.lookupLocked(inst)
	if err == nil {
		return st, nil
	}
	if !errors.Is(err, ErrInstanceNotFound) {
		return nil, err
	}
	return b.loadInstanceFromDiskLocked(inst)
}

// loadInstanceFromDiskLocked — 内存 miss 时按 id 读盘上表，造一个**不登记**的实例视图。
//
// ★ 返回 ErrInstanceNotFound = 盘上也没有这一号（调用方原样报）；
// gone 的那一号报 ErrInstanceGone（与内存路径同码，✗ 别在这里改成 not-found）。
// ★ spec 只带 `[茧].net` 这一位（跨进程拿不到整份契约，而 profile 只用到它）：
//
//	其余字段（镜像/服务/资源）对「跑一条命令」没有作用，硬编一份假的才是谎报。
func (b *SeatbeltBackend) loadInstanceFromDiskLocked(inst Instance) (*seatbeltInstance, error) {
	p := b.statePathLocked()
	if p == "" {
		return nil, fmt.Errorf("%w: %q（本后端没接线茧目录，跨进程无从查起）", ErrInstanceNotFound, inst.ID)
	}
	st, err := loadSeatbeltState(p)
	if err != nil {
		return nil, err
	}
	if st == nil {
		return nil, fmt.Errorf("%w: %q", ErrInstanceNotFound, inst.ID)
	}
	for _, rec := range st.Instances {
		if rec.ID != inst.ID {
			continue
		}
		if rec.Gone {
			return nil, fmt.Errorf("%w: %q", ErrInstanceGone, inst.ID)
		}
		net := NetNone
		if rec.HostNet {
			net = NetHost
		}
		return &seatbeltInstance{
			id:       rec.ID,
			root:     rec.Root,
			spec:     &Spec{Cocoon: CocoonSpec{Name: rec.ID, Net: net}},
			cmdPaths: rec.CommandPaths,
			mounts:   make(map[string]seatbeltMount),
			pids:     make(map[int]struct{}),
		}, nil
	}
	return nil, fmt.Errorf("%w: %q", ErrInstanceNotFound, inst.ID)
}

// destroyOnDiskLocked — Destroy 的内存 miss 支：盘上表里有这一号就置 gone + 落盘 + 删茧根。
//
// ★ 两个 ErrInstanceNotFound 出口与内存路径同码同义（没有这张表 / 没这一号），
// ✗ 别在这里改成「成功」——「收了个不存在的号」必须与「真收掉了」在退码上分得开。
// ★ 跨进程**不收进程**：见 README 的 [X]（本后端原地 exec ⇒ 拿不到可验归属的 cmdline，
// 不验归属就下刀等于让一句 close 杀无关进程）。
func (b *SeatbeltBackend) destroyOnDiskLocked(inst Instance) error {
	p := b.statePathLocked()
	if p == "" {
		return fmt.Errorf("%w: %q", ErrInstanceNotFound, inst.ID)
	}
	st, err := loadSeatbeltState(p)
	if err != nil {
		return err
	}
	if st == nil {
		return fmt.Errorf("%w: %q", ErrInstanceNotFound, inst.ID)
	}
	for i := range st.Instances {
		if st.Instances[i].ID != inst.ID {
			continue
		}
		if st.Instances[i].Gone {
			return nil // 幂等：已经收过
		}
		root := st.Instances[i].Root
		st.Instances[i].Gone = true
		if serr := saveSeatbeltState(p, st); serr != nil {
			return serr
		}
		if root != "" {
			if rerr := b.reapRoot(root); rerr != nil {
				return rerr
			}
		}
		return nil
	}
	return fmt.Errorf("%w: %q", ErrInstanceNotFound, inst.ID)
}

// addPID — 记下一次 exec 的主进程 pid（诊断 + 同进程收尾用）。
func (b *SeatbeltBackend) addPID(id string, pid int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if st, ok := b.insts[id]; ok && st != nil {
		st.pid = pid
		if st.pids == nil {
			st.pids = make(map[int]struct{})
		}
		st.pids[pid] = struct{}{}
	}
}

// recordPIDStart — 把 pid 的起时刻记进本进程的实例账（[X]-7 的写入端，见 PIDStartReporter）。
//
// ★ 只写「刚由本进程拉起」的 pid：跨进程的 pid 读不到「它被拉起那一刻」的时刻，
//
//	读到的只是「现在这一刻」，两者不是一回事（这正是 [X]-7 原来拒做的理由）。
//
// ★ 读不到（进程已经退出 / ps 不给）⇒ 不写这一格。空着比填一个猜的值安全：
//
//	空 ⇒ close 拒收并明告；猜的值 ⇒ close 会「核过了」然后杀掉另一个进程。
func (b *SeatbeltBackend) recordPIDStart(id string, pid int) {
	if pid <= 0 {
		return
	}
	start, err := seatbeltProcStart(pid)
	if err != nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if st, ok := b.insts[id]; ok && st != nil {
		if st.starts == nil {
			st.starts = make(map[int]string)
		}
		st.starts[pid] = start
	}
}

// dropPID — 该 exec 已退（结果已拿到），从活 pid 表里摘掉（起时刻一并摘）。
func (b *SeatbeltBackend) dropPID(id string, pid int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if st, ok := b.insts[id]; ok && st != nil {
		if st.pid == pid {
			st.pid = 0
		}
		delete(st.pids, pid)
		delete(st.starts, pid)
	}
}

// trackDetached — 记下一个后台档进程的观测点（pid 复用极不可能，直接覆盖）。
func (b *SeatbeltBackend) trackDetached(pid int, d *seatbeltDetach) {
	if pid <= 0 || d == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.detached == nil {
		b.detached = make(map[int]*seatbeltDetach)
	}
	b.detached[pid] = d
}

// killGroup — 杀**进程组**（负数 pid）。
//
// ★ 只按组杀、**不**再按正数 pid 补刀：组已空（ESRCH）说明成员都没了，此时补一刀只会
// 打到「pid 号被复用后的另一个进程」上 —— 误杀无关进程比少杀一条残留糟得多。
func (b *SeatbeltBackend) killGroup(pid int, sig syscall.Signal) {
	if pid <= 0 {
		return
	}
	if err := syscall.Kill(-pid, sig); err != nil && !errors.Is(err, syscall.ESRCH) {
		// 组不在了（EINVAL/ESRCH）之外的错：只报不吞，但**不**改成正数 kill。
		_ = syscall.Kill(pid, sig)
	}
}

// waitGroupsGone — 等到这些进程组都空（或超时）。判据是 kill(-pid, 0)。
//
// ★ 修一处**既有缺陷**（做 [X]-7 时撞上的，原判据写反了）：
//
//	if !alive || !time.Now().After(deadline) { return }
//
// 这一句在「还活着 + 还没到点」时**立刻返回** ⇒ 本函数实际上从不等待：
// SIGTERM 之后马上 SIGKILL，`KillGrace` 那一档等于没有（SIGTERM 给的退出机会被吞掉）。
// 现改为 `!alive || time.Now().After(deadline)`（活着且没到点就继续等）。
// ★ 收尾成败直接挂在这一句上：[X]-7 的「组没了才算收干净」判据靠它等出真结果。
func (b *SeatbeltBackend) waitGroupsGone(pids []int, d time.Duration) {
	if d <= 0 || len(pids) == 0 {
		return
	}
	deadline := time.Now().Add(d)
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		alive := false
		for _, pid := range pids {
			if pid > 0 && syscall.Kill(-pid, 0) == nil {
				alive = true
				break
			}
		}
		if !alive || time.Now().After(deadline) {
			return
		}
		<-tick.C
	}
}

// reapRoot — 删茧根：只删「BaseDir 下一层」的那个目录（证明不了是我造的就不删）。
func (b *SeatbeltBackend) reapRoot(root string) error {
	root = filepath.Clean(root)
	if b.BaseDir == "" {
		return fmt.Errorf("cocoon: 拒删茧根 %s：本后端没配 BaseDir（无法证明该目录由我创建）", root)
	}
	if filepath.Dir(root) != filepath.Clean(b.BaseDir) {
		return fmt.Errorf("cocoon: 拒删茧根 %s：不在 BaseDir %s 下一层", root, b.BaseDir)
	}
	if err := os.RemoveAll(root); err != nil {
		return fmt.Errorf("cocoon: 删茧根 %s 失败: %w", root, err)
	}
	return nil
}

// seatbeltPidRunning — pid 还在不在（kill(pid, 0) 的语义；EPERM 也算在）。
//
// ★ 与 /proc 那条路（nsjailPidRunning）的差别如实说：macOS 上判不出僵尸 ——
// 没有 /proc，`kinfo_proc` 的 state 要 sysctl 才能读，本层不引这一坨。
// 所以「僵尸算活」是这条路的已知弱处（后台档由收尸 goroutine 兜住，见 DetachedStatus）。
func seatbeltPidRunning(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// seatbeltCheckRootfs — 契约要求换根 ⇒ 拒（本后端没有 chroot/overlay 面）。
//
// ★ 只有 `rootfs = "/"` 放行：那与「不写这个键」等价（解析期已按此告警），
// 不涉及任何换根。其余任何值一律 ErrBackendUnsupported —— ✗ 不许退回宿主根。
func seatbeltCheckRootfs(spec *Spec) error {
	if spec == nil {
		return nil
	}
	rootfs := strings.TrimSpace(spec.Cocoon.Rootfs)
	if rootfs == "" || filepath.Clean(rootfs) == "/" {
		return nil
	}
	return fmt.Errorf("%w: seatbelt 后端不换根（[茧].rootfs=%s 未接：macOS 没有 chroot/overlayfs，"+
		"只读根就是宿主根）—— 要镜像根请用 Linux/nsjail 或 VZ", ErrBackendUnsupported, rootfs)
}

// ── [X]-7：跨进程按「pid + 起时刻」收尾（HandleReaperVerified）────────────
//
// 缺口原样（改之前）：sandbox-exec **原地 exec** ⇒ 进程的 cmdline 就是目标程序本身
// （`/bin/sleep 300`），拿不到「这是本后端起的」这种痕迹；不验归属就下刀 = 允许一句
// `close <id>` 杀无关进程，所以本后端干脆不实现 HandleReaper，代价是 `close` 之后
// 后台档进程还活着（`sleep 300` 仍在，见补丁包 raw/e2e-cli.log 末段）。
//
// 改法（拍板：[X]-7 采纳）：把**起时刻**这一维也落进 meta，收尾时两值都对上才下刀。
//
//	pid     —— 证明「这个号」，会被系统复用；
//	lstart  —— 证明「这个进程」（同一个号在两次启动里必然不同，内核给的事实）。
//
// ★ 这一面证明的是**身份同一**，不是**父子归属**：归属的信任锚仍是「pid 由后端自己签发、
//   并写进 meta」这条链。起时刻只堵「号被复用之后误杀」这一个洞 —— 说清楚，不夸大。

// seatbeltPSBin — 读进程起时刻用的 ps（绝对路径：不受 PATH 影响）。
const seatbeltPSBin = "/bin/ps"

// seatbeltReapKillWait — SIGKILL 之后等组空的上限（超时就报「收不干净」，✗ 不报成功）。
const seatbeltReapKillWait = 2 * time.Second

// seatbeltNormStart — 起时刻归一：`Tue Oct 27 01:23:45 2026`（ps 的 lstart 原文，
// 日期与时刻之间是两个空格 ⇒ 折成单空格后逐字比较才稳）。
func seatbeltNormStart(s string) string { return strings.Join(strings.Fields(s), " ") }

// seatbeltSameStart — 两个起时刻是不是同一个（归一后逐字相等；任一方为空 ⇒ false）。
func seatbeltSameStart(a, b string) bool {
	a, b = seatbeltNormStart(a), seatbeltNormStart(b)
	return a != "" && b != "" && a == b
}

// seatbeltProcStart — 现读 pid 的起时刻（`ps -o lstart= -p <pid>`）。
//
// 进程不在 / 读不到 ⇒ err：调用方据此判「已死」或「拒收」。✗ 不许把 err 当成「对上了」，
// 也不许拿本进程的当前时间去凑一个值 —— 那是猜，猜错就是杀错。
func seatbeltProcStart(pid int) (string, error) {
	if pid <= 1 {
		return "", fmt.Errorf("cocoon: pid %d 没有可读的起时刻（init/内核/非法 pid）", pid)
	}
	cmd := exec.Command(seatbeltPSBin, "-o", "lstart=", "-p", strconv.Itoa(pid))
	// locale 固定 C：lstart 是格式化输出，跟着 LC_TIME 走 ⇒ 不钉死的话「同一次重放」会
	// 因为环境不同而比不相等（假红）。
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("cocoon: 读 pid %d 的起时刻失败（%s -o lstart= -p %d）: %w",
			pid, seatbeltPSBin, pid, err)
	}
	s := seatbeltNormStart(string(out))
	if s == "" {
		return "", fmt.Errorf("cocoon: %s 没给出 pid %d 的起时刻（进程可能已退出）", seatbeltPSBin, pid)
	}
	return s, nil
}

// seatbeltGroupAlive — 进程组还在不在（kill(-pid, 0)：ESRCH = 组已空）。
func seatbeltGroupAlive(pid int) bool {
	if pid <= 1 {
		return false
	}
	err := syscall.Kill(-pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// seatbeltProcZombie — 已退出、还没被回收（state=Z）。
//
// ★ 为什么要它：macOS 判不出僵尸（没有 /proc，见 [X]-8），`kill(pid,0)` 对僵尸照样成功。
//
//	收尾时把「僵尸」当「还在跑」会报成「收不干净」（假红）；僵尸自己会由收尸者回收，
//	不需要（也无法）再杀一次。
func seatbeltProcZombie(pid int) bool {
	if pid <= 1 {
		return false
	}
	cmd := exec.Command(seatbeltPSBin, "-o", "state=", "-p", strconv.Itoa(pid))
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	return strings.HasPrefix(strings.ToUpper(strings.TrimSpace(string(out))), "Z")
}

// seatbeltSortedPIDs — 收尾顺序固定（升序）：同一份 meta 重放两次，下刀顺序一致。
func seatbeltSortedPIDs(pids []int) []int {
	out := make([]int, 0, len(pids))
	for _, pid := range pids {
		if pid > 0 {
			out = append(out, pid)
		}
	}
	sort.Ints(out)
	return out
}

// InstancePIDStarts — 实现 PIDStartReporter：本进程记过的 pid → 起时刻。
//
// 只报「此刻还活着、且确实记过」的 pid：已退的 pid 的起时刻写进 meta 只会让 close 白跑一趟；
// 没记成的不许瞎填（填错 = 让 close 以为核过了）。
func (b *SeatbeltBackend) InstancePIDStarts(inst Instance) map[int]string {
	if inst.Backend != seatbeltBackendName {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	st, ok := b.insts[inst.ID]
	if !ok || st == nil || st.gone || len(st.starts) == 0 {
		return nil
	}
	out := make(map[int]string, len(st.starts))
	for pid, start := range st.starts {
		if _, live := st.pids[pid]; !live || strings.TrimSpace(start) == "" {
			continue
		}
		if !seatbeltPidRunning(pid) {
			continue
		}
		out[pid] = start
	}
	return out
}

// forgetPIDs — 收干净之后把 pid / 起时刻从本进程记账里摘掉。
//
// ★ 为什么要摘：`close` 收完进程接着调 `Destroy`，Destroy 的内存支会再按 pid 杀一遍；
//
//	那时组长已经死了，`kill(-pid)` 落在「号被复用的新组」上的概率虽小，但那是**误杀**。
//	摘掉 = Destroy 那时无刀可下。
func (b *SeatbeltBackend) forgetPIDs(id string, pids []int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	st, ok := b.insts[id]
	if !ok || st == nil {
		return
	}
	for _, pid := range pids {
		delete(st.pids, pid)
		delete(st.starts, pid)
		if st.pid == pid {
			st.pid = 0
		}
	}
}

// ReapPersisted — 实现 HandleReaper（**老入口**：没有起时刻可核）。
//
// ★ 语义如实说：活的 pid 一律**拒收**（ErrReapIdentityUnverified），已死的按幂等成功。
//
//	这是 [X]-7 修复前的行为被**明确化**，不是「顺手杀一下」：没有起时刻就没有防复用，
//	这一个入口不该成为绕过校验的后门（close 会优先走 HandleReaperVerified）。
func (b *SeatbeltBackend) ReapPersisted(ctx context.Context, inst Instance, pids []int) error {
	return b.ReapPersistedVerified(ctx, inst, pids, nil)
}

// ReapPersistedVerified — 实现 HandleReaperVerified（[X]-7 的落点）。
//
// 逐 pid 的判据（四值，见 cocoon.HandleReaperVerified 的注释）：
//
//	已死            ⇒ 跳过（幂等成功）
//	活着但没起时刻   ⇒ 拒收（ErrReapIdentityUnverified，一个都不杀）
//	活着且对不上     ⇒ 拒收（pid 号已被复用）
//	活着且对得上     ⇒ SIGTERM 组 → 宽限 → （再核一次身份）SIGKILL 组 → 验组空
//
// ★ 任何一个 pid 拒收 ⇒ 整体返回错误（errors.Join），调用方**必须**把话说明白并退非 0；
//
//	✗ 不许「其余都杀了就算过」：那会让「有一个 pid 拒收」这件事从结果里消失。
func (b *SeatbeltBackend) ReapPersistedVerified(ctx context.Context, inst Instance, pids []int, starts map[int]string) error {
	if inst.Backend != seatbeltBackendName {
		return fmt.Errorf("%w: 句柄后端是 %q，不是 %q", ErrInstanceNotFound, inst.Backend, seatbeltBackendName)
	}
	ids := seatbeltSortedPIDs(pids)
	if len(ids) == 0 {
		return nil // 没 pid 可收：目录面由 Destroy 管，这里不假装收过进程
	}
	var errs []error
	for _, pid := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		if rerr := b.seatbeltReapOne(pid, starts[pid]); rerr != nil {
			errs = append(errs, rerr)
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	b.forgetPIDs(inst.ID, ids)
	return nil
}

// seatbeltReapOne — 收一个 pid（组），**两值都对上才下刀**。
func (b *SeatbeltBackend) seatbeltReapOne(pid int, want string) error {
	// 便宜的自保闸：init（1）/ 内核 pid / 本进程自己，一律不碰。
	if pid <= 1 {
		return fmt.Errorf("%w: pid=%d 是 init/内核/非法 pid，不碰", ErrReapIdentityUnverified, pid)
	}
	if pid == os.Getpid() {
		return fmt.Errorf("%w: pid=%d 就是本进程（close 不该杀自己）", ErrReapIdentityUnverified, pid)
	}

	// ④ 进程已经不在 ⇒ 幂等成功（无刀可下，也就无所谓「杀错」；不看起时刻）。
	if !seatbeltPidRunning(pid) && !seatbeltGroupAlive(pid) {
		return nil
	}
	// 组长已是僵尸（state=Z）：它**已经停止运行**，再杀没有对象（收尸者会回收它）。
	//
	// ★ 这一档为什么必须收成 nil：僵尸在 kill(pid,0) 眼里是「活的」、`lstart` 也照样读得到，
	//   若不单列，第二次 close 会被判成「身份对上了但收不干净」或者（缺起时刻时）「拒收」——
	//   两种都是假红。★ 代价说清楚：组里若还有活着的孙进程，本函数不再追（[X]-2 的已知边界，
	//   macOS 没有 cgroup/pidns，整树回收本来就只是 best-effort）。
	if seatbeltProcZombie(pid) {
		return nil
	}

	// ③ 没记起时刻 ⇒ 拒收。宁可留一个进程，也不许盲杀（老 meta 正是这一格）。
	if strings.TrimSpace(want) == "" {
		return fmt.Errorf("%w: pid=%d 还活着，但本 meta 没记它的起时刻"+
			"（backend_pid_starts 缺这一格：老 meta 或 open 时没记成）⇒ 不杀。"+
			"人工确认后可用 kill -TERM -%d 收它", ErrReapIdentityUnverified, pid, pid)
	}

	live, lerr := seatbeltProcStart(pid)
	if lerr != nil {
		if !seatbeltPidRunning(pid) {
			return nil // 竞态：刚退
		}
		return fmt.Errorf("%w: pid=%d 读不到现读起时刻（%v）⇒ 不杀", ErrReapIdentityUnverified, pid, lerr)
	}
	// ② pid 被复用：现读起时刻与 meta 记的不是同一个进程。
	if !seatbeltSameStart(live, want) {
		return fmt.Errorf("%w: pid=%d 现读起时刻 %q 与 meta 记的 %q 不一致（这个号已被复用）⇒ 不杀",
			ErrReapIdentityUnverified, pid, live, want)
	}
	// 下刀**前一刻**再核一次：check 与 kill 之间还有窗口，窗口里号被换掉就打偏了。
	if again, aerr := seatbeltProcStart(pid); aerr != nil || !seatbeltSameStart(again, want) {
		return fmt.Errorf("%w: pid=%d 在下刀前一刻起时刻变了（%q → %q）⇒ 不杀",
			ErrReapIdentityUnverified, pid, live, again)
	}

	b.killGroup(pid, syscall.SIGTERM)
	b.waitGroupsGone([]int{pid}, b.KillGrace)
	if !seatbeltGroupAlive(pid) {
		return nil
	}
	// 组还在：先看**组长**还读不读得到。
	//
	//	读不到（组长已退，组里剩孤儿/僵尸）⇒ 这是本组的残组，可以 SIGKILL 收干净。
	//	  为什么敢：组号 = 组长 pid，而 pid 此刻已不被任何进程占用（读不到），
	//	  别的进程没法凭空 join 这个组（setpgid 只接受活着的组）⇒ 这一刀落不到无关进程上。
	//	读得到但起时刻变了 ⇒ 号被复用，**不再补刀**（返回拒收）。
	now, nerr := seatbeltProcStart(pid)
	if nerr == nil && !seatbeltSameStart(now, want) {
		return fmt.Errorf("%w: pid=%d SIGTERM 后起时刻变了（%q → %q）⇒ 不再 SIGKILL",
			ErrReapIdentityUnverified, pid, live, now)
	}
	b.killGroup(pid, syscall.SIGKILL)
	b.waitGroupsGone([]int{pid}, seatbeltReapKillWait)
	if seatbeltGroupAlive(pid) && !seatbeltProcZombie(pid) {
		return fmt.Errorf("cocoon: pid=%d 在 SIGKILL 后进程组仍在（收不干净，✗ 不报成功）", pid)
	}
	return nil
}
