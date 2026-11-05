// gate_lock_heartbeat.go —— 单实例门锁的**心跳 + 判死**（T-04）。
//
// 要治的缺口：`gate-run.lock` 原先只有「pid + 起跑时刻」两格静态记载。持锁进程
// **活着但卡死**（卡在子进程 / 卡在 IO）时，锁文件看起来和正常持锁一模一样：
// 后来的每一发都只能报「已有在飞的门跑」，却答不出「那趟还活着吗」。人要么盲等，
// 要么凭 ps 猜 —— 这正是「等锁等到天荒地老」的来源。
//
// 本层的语义（三条，全部写进注释也写进用例）：
//
//	① 持锁方**每 `ZERG_LOCK_HEARTBEAT_S` 秒**刷新锁件里的 `heartbeat:` 行（默认 15s，0 = 关）。
//	② 等锁方拿到锁之后**先看心跳**：心跳还新 ⇒ 只报「谁在持」，**不判死**（活锁不许误判）；
//	   心跳超过 `ZERG_LOCK_STALE_S` 秒没更新（默认 60s，0 = 关）⇒ 打 `⚠️ … 心跳停 ⇒ 判死`。
//	③ 判死**只报不抢**：先 `kill -0` 复核 pid，仍活则点名持锁者后 **rc=2 退出**；
//	   绝不 unlink / 绝不抢 flock —— 「宁可报错，不可双写」是硬线（两个进程同时真持锁
//	   比报错危险得多；而 flock 的接管只能靠删锁件，那一步与内核裁决赛跑，必输）。
//
// 为什么不用「超时后删锁件接管」：flock 挂在 open file description 上，删掉路径只是
// 让新来者开出一个**新 inode** —— 老持有者照旧写它那份 fd，结果就是**两个进程同时
// 持锁**（双写）。故本层只做**判死 + 点名 + rc=2**，把「要不要清场」留给人。
//
// 保守边界（必须知道）：
//
//	· 锁件里**没有** `heartbeat:` 行 ⇒ 判「无心跳记载」（旧版写手 / `precommit-gates.sh`
//	  的 perl 写手持锁）。此时**一律不判死** —— 宁可少报，不可把一趟跑了 30 分钟的真门
//	  误判成死锁。
//	· 锁件正在被重写（读到空件 / 半行）⇒ 同「无记载」处理，不判死。
//	· 读时钟与写时钟必须同一台机（锁本来就是本机锁）。
package main

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	// lockHeartbeatEnv —— 心跳间隔（秒）。缺省 15；0 = 关（不写 `heartbeat:` 行）。
	lockHeartbeatEnv = "ZERG_LOCK_HEARTBEAT_S"
	// lockStaleEnv —— 判死阈值（秒）。缺省 60；0 = 关（等锁方只看心跳、不判死）。
	lockStaleEnv = "ZERG_LOCK_STALE_S"

	lockHeartbeatDefaultS = 15
	lockStaleDefaultS     = 60

	// lockBeatField —— 锁件里心跳那一行的键（`<键>: <RFC3339Nano>`）。
	lockBeatField = "heartbeat"
	// lockBeatName —— 日志里的锁名（与 `gate-run.lock` 同源，去扩展名）。
	lockBeatName = "gate-run"
)

// lockSecondsEnv —— 读一个「秒」旋钮：缺省 / 坏值 ⇒ 默认（坏值自报一行，不静默）。
func lockSecondsEnv(name string, def int) int {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		fmt.Fprintf(os.Stderr, "%s: ⚠ %s=%q 不是非负整数 ⇒ 按默认 %ds\n", progName, name, raw, def)
		return def
	}
	return n
}

// lockBeatConfig —— 一次判定的两个时间参数（按次读 env，测试可 t.Setenv）。
type lockBeatConfig struct {
	Beat  time.Duration // 心跳间隔；0 = 关
	Stale time.Duration // 判死阈值；0 = 关
}

// lockBeatConfigNow —— 现读两个旋钮（都 0 ⇒ 本层整体关，行为与改前逐字相同）。
func lockBeatConfigNow() lockBeatConfig {
	return lockBeatConfig{
		Beat:  time.Duration(lockSecondsEnv(lockHeartbeatEnv, lockHeartbeatDefaultS)) * time.Second,
		Stale: time.Duration(lockSecondsEnv(lockStaleEnv, lockStaleDefaultS)) * time.Second,
	}
}

// gateLockHeartbeat —— 持锁方的心跳泵（拿到锁才有；release 时停）。
type gateLockHeartbeat struct {
	f      *os.File
	cfg    lockBeatConfig
	stderr io.Writer

	// 心跳值的定宽槽位置（首写时算好；后续只做 WriteAt 覆盖）。
	beatOff  int64
	beatSlot int

	stopOnce sync.Once
	stopCh   chan struct{}
	doneCh   chan struct{}
}

// lockBeatSlot —— 心跳时间戳的定宽槽（字节）。RFC3339Nano 最长 35B（9 位纳秒 + 时区），
// 留到 64B 是余量。**定宽是为了让后续心跳只做 `WriteAt` 覆盖，不 truncate**：
// truncate 有「pid 行短暂不存在」的窗口，而那期间子脚本判「是否本进程已持锁」会读空 ⇒
// 误以为没锁 ⇒ 再抢一次 LOCK_NB 失败 ⇒ 假红。定宽槽把这条窗口彻底消掉。
const lockBeatSlot = 64

// gateLockWriteHolder —— 首次落盘：持锁者信息 + 心跳槽（truncate 后整段重写一次）。
// 返回心跳值的**字节偏移**与槽宽，供后续 `gateLockBeatAt` 原地覆盖。
func gateLockWriteHolder(f *os.File, step string, at time.Time, cfg lockBeatConfig) (off int64, slot int, err error) {
	header := fmt.Sprintf("pid: %d\nstart: %s\nstep: %s\ncmd: %s\n",
		os.Getpid(), at.Format(time.RFC3339), step, strings.Join(os.Args, " "))
	body := header
	if cfg.Beat > 0 {
		stamp := at.Format(time.RFC3339Nano)
		slot = lockBeatSlot
		if len(stamp) > slot {
			return 0, 0, fmt.Errorf("心跳时间戳 %dB 超过定宽槽 %dB", len(stamp), slot)
		}
		body += fmt.Sprintf("%s: %s", lockBeatField, stamp) + strings.Repeat(" ", slot-len(stamp)) + "\n" +
			fmt.Sprintf("beat_s: %d\nstale_s: %d\n", int(cfg.Beat/time.Second), int(cfg.Stale/time.Second))
		// 值起点 = header + "heartbeat: "（键 9B + 冒号 + 空格）。
		off = int64(len(header) + len(lockBeatField) + 2)
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return 0, 0, err
	}
	if err = f.Truncate(0); err != nil {
		return 0, 0, err
	}
	if _, err = f.WriteString(body); err != nil {
		return 0, 0, err
	}
	return off, slot, f.Sync()
}

// gateLockBeatAt —— 心跳泵的**原地**覆盖：只写定宽槽，不 truncate、不碰 pid/step/cmd 三行。
func gateLockBeatAt(f *os.File, off int64, slot int, at time.Time) error {
	stamp := at.Format(time.RFC3339Nano)
	if len(stamp) > slot {
		return fmt.Errorf("心跳时间戳 %dB 超过定宽槽 %dB", len(stamp), slot)
	}
	if _, err := f.WriteAt([]byte(stamp+strings.Repeat(" ", slot-len(stamp))), off); err != nil {
		return err
	}
	return f.Sync()
}

// gateLockAnnounce —— 拿到锁之后：落持锁者信息（§ 心跳开时含 `heartbeat:`）+ 起心跳泵。
// 返回 nil = 心跳关（锁照旧持有，release 时无需停泵）。
func gateLockAnnounce(f *os.File, step string, stderr io.Writer) *gateLockHeartbeat {
	cfg := lockBeatConfigNow()
	now := time.Now()
	off, slot, err := gateLockWriteHolder(f, step, now, cfg)
	if err != nil {
		// 写不进去不影响「锁已拿到」这个事实（内核裁决为准）；但要自报，免得静默。
		fmt.Fprintf(stderr, "%s: ⚠ 锁 %s 持锁者信息/心跳写不进（%v）⇒ 等锁方会按「无心跳」处理\n",
			progName, lockBeatName, err)
	}
	if cfg.Beat <= 0 {
		return nil
	}
	fmt.Fprintf(stderr, "🔒 锁 %s 心跳 %ds\n", lockBeatName, int(cfg.Beat/time.Second))
	h := &gateLockHeartbeat{
		f: f, cfg: cfg, stderr: stderr, beatOff: off, beatSlot: slot,
		stopCh: make(chan struct{}), doneCh: make(chan struct{}),
	}
	go h.loop()
	return h
}

// loop —— 定时原地刷新心跳槽；停止信号只由 stop() 发（release 的第一件事）。
func (h *gateLockHeartbeat) loop() {
	defer close(h.doneCh)
	tk := time.NewTicker(h.cfg.Beat)
	defer tk.Stop()
	for {
		select {
		case <-h.stopCh:
			return
		case at := <-tk.C:
			if err := gateLockBeatAt(h.f, h.beatOff, h.beatSlot, at); err != nil {
				fmt.Fprintf(h.stderr, "⚠️ 锁 %s 心跳写不进（%v）⇒ 超过 %ds 未更新会被判死\n",
					lockBeatName, err, int(h.cfg.Stale/time.Second))
				continue
			}
			fmt.Fprintf(h.stderr, "🔒 锁 %s 心跳 %ds\n", lockBeatName, int(h.cfg.Beat/time.Second))
		}
	}
}

// stop —— 停泵并等 goroutine 退出（release 先停泵、再放锁，避免「放锁后还写别人的锁件」）。
// nil 安全、可重入（第二次调用立刻返回）。
func (h *gateLockHeartbeat) stop() {
	if h == nil {
		return
	}
	h.stopOnce.Do(func() { close(h.stopCh) })
	<-h.doneCh
}

// gateLockBeatProbe —— 锁件的现读心跳快照。
type gateLockBeatProbe struct {
	Present bool          // 有没有可解析的 `heartbeat:` 行（false ⇒ 本层不判死）
	At      time.Time     // 最后一次心跳时刻
	Age     time.Duration // 距 now 的年龄（负值归 0）
	Pid     int           // 锁件自报的持锁 pid（0 = 没写）
	BeatS   int           // 持锁方自报的心跳间隔（诊断用）
	StaleS  int           // 持锁方自报的判死阈值（诊断用）
}

// gateLockProbeBeat —— 读锁件并解析心跳。任何读/解析失败都折成 `Present=false`
// （**不判死**这个方向），因为「读不到」与「心跳停了」是两件事。
func gateLockProbeBeat(path string, now time.Time) gateLockBeatProbe {
	var p gateLockBeatProbe
	body, err := os.ReadFile(path)
	if err != nil && len(body) == 0 {
		return p
	}
	for _, ln := range strings.Split(string(body), "\n") {
		k, v, ok := strings.Cut(ln, ":")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch k {
		case "pid":
			p.Pid, _ = strconv.Atoi(v)
		case lockBeatField:
			if t, perr := time.Parse(time.RFC3339Nano, v); perr == nil {
				p.At, p.Present = t, true
			}
		case "beat_s":
			p.BeatS, _ = strconv.Atoi(v)
		case "stale_s":
			p.StaleS, _ = strconv.Atoi(v)
		}
	}
	if p.Present {
		p.Age = now.Sub(p.At)
		if p.Age < 0 {
			p.Age = 0
		}
	}
	return p
}

// gateLockPidAlive —— `kill -0` 复核（T-04 要的那一步）：EPERM 也算活（进程在，只是不是本用户）。
func gateLockPidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}

// gateLockDiagnoseHolder —— 拿不到锁时的**判死**：只报，不抢、不删、不 kill。
//
// 退码由调用方给（rc=2 · 不给结论）；本函数只负责把「心跳多新 / 死没死 / 谁在持」
// 写成三行人话，供人一眼决定要不要清场。
func gateLockDiagnoseHolder(path string, stderr io.Writer) {
	cfg := lockBeatConfigNow()
	if cfg.Stale <= 0 {
		return // 判死关：锁件正文已由调用方原样打印
	}
	p := gateLockProbeBeat(path, time.Now())
	if !p.Present {
		if p.Pid > 0 {
			fmt.Fprintf(stderr, "%s: ⚠ 锁 %s 无心跳记载（旧版写手 / 门脚本直接的 perl 写手）⇒ **不判死**，按「有人持锁」处理\n",
				progName, lockBeatName)
		}
		return
	}
	age := int(p.Age / time.Second)
	if p.Age <= cfg.Stale {
		fmt.Fprintf(stderr, "🔒 锁 %s 心跳 %ds（阈值 %ds · 未判死）\n",
			lockBeatName, age, int(cfg.Stale/time.Second))
		return
	}
	// 心跳超阈值 ⇒ 判死。先 kill -0 复核：这一步只决定判词，**不决定**要不要接管
	// （本层永不接管 —— 「宁可报错，不可双写」）。
	fmt.Fprintf(stderr, "⚠️ 锁 %s 心跳停 %ds ⇒ 判死（阈值 %ds）\n",
		lockBeatName, age, int(cfg.Stale/time.Second))
	switch alive := gateLockPidAlive(p.Pid); {
	case p.Pid <= 0:
		fmt.Fprintf(stderr, "%s: 锁件没写 pid ⇒ 判死但点不出持锁者；**不接管**（等人工清场）\n", progName)
	case alive:
		fmt.Fprintf(stderr, "%s: `kill -0 %d` = 活 ⇒ 持锁进程仍在，但心跳已停 %ds（卡死）；点名持锁者后退出，**不接管**\n",
			progName, p.Pid, age)
	default:
		fmt.Fprintf(stderr, "%s: `kill -0 %d` = 不在进程表 ⇒ 残锁；本发仍**不接管**（flock 由内核裁决，删锁件会造成双持）\n",
			progName, p.Pid)
	}
	fmt.Fprintf(stderr, "%s: 判死 ⇒ rc=2（不给结论）；清场 = 人工确认 pid %d 后收掉它，或 `ZERG_GATE_NO_LOCK=1` 显式关闸\n",
		progName, p.Pid)
}
