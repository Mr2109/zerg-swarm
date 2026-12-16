// family_gate_lock_read.go —— 门单实例锁的**真读数**（只读 · 零锁状态变更 · 不建件）。
//
// 病（`gate ps` 的 `lock_held` 假读数 · P1 · 2026-10-27）：锁件**常驻不删是设计**
// （`gateInstanceLock.release()` 只 `LOCK_UN`+`Close()`，从不 unlink —— 与 `loopcore/lease.go` 同口径），
// 而旧读侧只做 `os.ReadFile` 成功就比较出 `lock_held=yes` ⇒ 「件在」被读成「有人持锁」。
// 实测：锁件写 `pid: 99999`（进程不存在）、内核 flock **FREE**，`gate ps` 仍报 `lock_held=yes`。
//
// 三条纪律（本件逐条落地）：
//
//	① **锁件常驻是设计，读数不许常驻**：每一格的值都带「这是**此刻**的判定」语义，
//	  不是「文件里有什么字」；
//	② **只读**：只 `os.Open`（`O_RDONLY`，**绝不 `O_CREAT`**）＋ `fcntl(F_GETLK)`。
//	  ✗ 不用 `flock(LOCK_SH|LOCK_NB)` 试锁 —— 那会瞬时占一把共享锁，把并发 `gate run` 的
//	  `LOCK_EX|LOCK_NB` 撞成 rc=2（假绿换成假红，不可接受）；`F_GETLK` 是**纯查询**，零状态变更；
//	③ **拿不准就报判不出**（`unknown`），✗ 不二值化：flock 说「有人持着」而锁件内容说「是谁」
//	  —— 两路证据互斥（pid 已死 / lstart 对不上 = 疑 PID 重用）时只能判 `unknown`。
//
// 三合一（`lock_held` 的定义）：
//
//	lock_state=held ∧ lock_pid_alive=yes ∧ lock_start_match=yes ⇒ lock_held=yes
//	lock_state=free                                          ⇒ lock_held=no
//	其余（含 held 但后两格任一为 no/unknown、探针失败）         ⇒ lock_held=unknown
//
// 为什么必须带 `lstart`：内核**不告诉我们持锁者是谁**（flock 的 `F_GETLK` 回 `l_pid=-1`，实测），
// 锁件里的 `pid:` 可能是上一趟的残值、也可能被内核**复用**给了无关进程 ⇒ pid 活 + lstart 不符
// = 典型复用冒充，必须落 `unknown`。
//
// 平台注记（照实登记）：macOS（XNU）上 flock 锁对 `F_GETLK` 可见（实测）；Linux 上 flock 与
// POSIX 记录锁互不可见、且 `F_GETLK` 忽略**本进程自己**的锁 ⇒ 若将来跨平台，本探针在 Linux 会
// **恒报 free**（假绿），那时须换 `F_OFD_GETLK`（Linux 5.1+）或补「我是否就是持锁者」旁证。
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// gateLockInfo —— 一次锁读数的全部格：机器面五格 ＋ 锁件记载（解析值，供人面/进度面复用）。
//
// ★ 锁件记载（Pid/Start/Step/Cmd/Outdir）是**真值**（写手确实那么写的），但语义是
// 「**锁件记载**，可能是上一趟残留」—— 只有 `Held=="yes"`（三合一成立）时才可归信于本趟。
type gateLockInfo struct {
	Path string

	// 机器面五格（`gate ps --json` 逐格输出；`lock_held` 由 Held 给出）
	State      string // lock_state：held / free / unknown —— 唯一的 flock 真态格
	FileState  string // lock_file：present / absent / unknown —— 旧 lock_held 的「件在不在」语义
	PidAlive   string // lock_pid_alive：yes / no / unknown / -（无件、无记载）
	StartMatch string // lock_start_match：yes / no / unknown / -
	Probe      string // lock_probe：getlk / nofile / err:<原因> —— 这一格读数**怎么来的**
	Held       string // lock_held：三合一（yes / no / unknown）

	// 锁件记载（解析值）
	Pid    int
	Start  string
	Step   string
	Cmd    string
	Outdir string

	// Why —— Held=unknown 的人面成因（人面/进度面「判不出」的后缀）。
	Why string
}

// trusted —— 三合一成立 ⇒ 锁件记载可归信于「此刻有一趟门跑持着锁」。
func (l gateLockInfo) trusted() bool { return l.Held == "yes" }

// conflict —— 证据互斥/探不动：既不能当「在跑」、也不能当「已收工」。
// ★ 只有 `unknown` 落这一档：`free`（含「锁件在但无人持锁」的残件常态）是**确定**的结论。
func (l gateLockInfo) conflict() bool { return l.Held == "unknown" }

// holderPid —— 锁件记载的 pid（无记载 ⇒ 0）。给只想要一个号的调用方。
func (l gateLockInfo) holderPid() int { return l.Pid }

// gateLockRead —— 读**默认锁件**（`$ZERG_GATE_LOCK_DIR` 或 `<TMPDIR>/zerg-gate-instance/`）。
func gateLockRead() gateLockInfo { return gateLockReadPath(gateInstanceLockPath()) }

// gateLockPathForRunRoot —— 某一趟根对应的锁件路径。
//
// ★ `ZERG_GATE_LOCK_DIR` 置位时它就是**唯一**锁件（与 `gateInstanceLockPath()` **同源**，
// 不是第二套解算）；否则按趟根映射。修前 `family_gate_results.go:476` 硬编码
// `<趟根>/zerg-gate-instance/gate-run.lock` ⇒ 设了 env 时读的**不是那把锁**（沙箱/多仓共用
// 同一个 `TMPDIR` 时等于读**别人**那把，实测 E5(2)）。
func gateLockPathForRunRoot(root string) string {
	if d := strings.TrimSpace(os.Getenv(gateLockDirEnv)); d != "" {
		return filepath.Join(d, gateInstanceLockFile)
	}
	return filepath.Join(root, "zerg-gate-instance", gateInstanceLockFile)
}

// gateLockReadPath —— 锁件**真态**（只读 · 不改锁状态 · 不建件）。
func gateLockReadPath(path string) gateLockInfo {
	l := gateLockInfo{
		Path: path, State: "unknown", FileState: "unknown",
		PidAlive: "unknown", StartMatch: "unknown", Held: "unknown",
		Probe: "err:未探",
	}
	f, err := os.Open(path) // ★ O_RDONLY · 绝不 O_CREAT（只读面不许建件）
	if err != nil {
		if os.IsNotExist(err) {
			// 无件 = **确定** free（不是「判不出」）—— 与「件在但无人持锁」靠 lock_file 区分。
			l.FileState, l.State, l.Probe, l.Held = "absent", "free", "nofile", "no"
			l.PidAlive, l.StartMatch = "-", "-"
			return l
		}
		// 权限/IO ⇒ 判不了（✗ 不当 free）
		l.Probe = "err:" + err.Error()
		l.Why = "锁件打不开：" + err.Error()
		return l
	}
	defer f.Close()
	l.FileState = "present"

	// 正文（锁件记载）先解析 —— 探针失败时人面仍要看得到「写的是什么」。
	body, rerr := io.ReadAll(f)

	// 内核 flock 真态：`F_GETLK` 查「有没有与 F_WRLCK 冲突的锁」。
	// 闸用的是 `LOCK_EX`（`family_gate_run_step.go:1019`）⇒ 判据对齐；`F_UNLCK` ⇒ 无人持。
	var lk syscall.Flock_t
	lk.Type = int16(syscall.F_WRLCK) // darwin 的 Flock_t.Type 是 int16
	lk.Whence = io.SeekStart
	if err := syscall.FcntlFlock(f.Fd(), syscall.F_GETLK, &lk); err != nil {
		l.Probe = "err:" + err.Error()
		l.Why = "flock 探针失败：" + err.Error()
		if rerr == nil {
			l.parseHolder(string(body))
		}
		return l
	}
	l.Probe = "getlk"
	l.State = "free"
	if lk.Type != syscall.F_UNLCK {
		l.State = "held"
	}
	if rerr != nil {
		l.State, l.Probe = "unknown", "err:"+rerr.Error()
		l.Why = "锁件正文读不到：" + rerr.Error()
		return l
	}
	l.parseHolder(string(body))
	l.verifyHolder()
	l.verdict()
	return l
}

// parseHolder —— 锁件正文 ⇒ 记载格。**唯一**的解析实现（`gate progress` 侧同用它，✗ 不另写一份）。
//
// 认五种行：`pid/start/step/cmd/outdir`。写手有**两种方言**（都照认）：
//
//	Go 写手（`gateRunAcquireInstance`）：`pid` + `start`(RFC3339) + `step` + `cmd`（无 `outdir`）
//	perl 写手（`precommit-gates.sh`）：`pid` + `start`(`scalar(gmtime)` · UTC 无时区) + `cmd`（无 `step`/`outdir`）
func (l *gateLockInfo) parseHolder(body string) {
	for _, ln := range strings.Split(body, "\n") {
		k, v, ok := strings.Cut(ln, ":") // 首个 ":" 切分 ⇒ `start` 的 RFC3339 冒号不受影响
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch k {
		case "pid":
			l.Pid, _ = strconv.Atoi(v) // 坏值 ⇒ 0（= 无记载）
		case "start":
			l.Start = v
		case "step":
			l.Step = v
		case "cmd":
			l.Cmd = v
		case "outdir":
			l.Outdir = v
		}
	}
}

// verifyHolder —— 锁件记载的 pid 活性 ＋ lstart 对拍（挡 PID 复用）。
//
// ★ 两格都取自 `gateProcTable()`（`family_gate_progress.go` 的现成原语：一次
// `ps -axo …,lstart=`）—— ✗ 不另起 `ps`、✗ 不另写 lstart 解析。
func (l *gateLockInfo) verifyHolder() {
	if l.Pid <= 0 {
		// 无记载（空件/缺 `pid:` 行）⇒ 判不了「是谁」（✗ 不说「已死」）
		l.PidAlive, l.StartMatch = "unknown", "unknown"
		return
	}
	procs, ok := gateProcTable()
	if !ok {
		l.PidAlive, l.StartMatch = "unknown", "unknown"
		return
	}
	node, live := procs[l.Pid]
	if !live {
		l.PidAlive, l.StartMatch = "no", "unknown" // pid 不在表里 ⇒ 无从对拍 lstart
		return
	}
	l.PidAlive = "yes"
	want, okW := gateLockStartInstant(l.Start)
	have, okH := gateLockLstartInstant(node.start)
	if !okW || !okH {
		l.StartMatch = "unknown"
		return
	}
	d := have.Sub(want)
	if d < 0 {
		d = -d
	}
	// 容差 2s：写手记的是「拿锁时刻」，`lstart` 是「进程起跑时刻」，两写法下都在 1s 量级内。
	if d <= 2*time.Second {
		l.StartMatch = "yes"
	} else {
		l.StartMatch = "no"
	}
}

// verdict —— 三合一判 `lock_held`（本件唯一的判定口）。
func (l *gateLockInfo) verdict() {
	switch l.State {
	case "free":
		l.Held = "no" // 内核说没人持 ⇒ 内容全是残值
	case "held":
		if l.PidAlive == "yes" && l.StartMatch == "yes" {
			l.Held = "yes"
			return
		}
		l.Held = "unknown"
		switch {
		case l.PidAlive == "no":
			l.Why = "有进程持锁，但锁件里的 pid 已不在进程表（凭据不可信）"
		case l.StartMatch == "no":
			l.Why = "持锁者 pid 活着但与锁件记载的起跑时刻对不上（疑 PID 重用）"
		default:
			l.Why = "持锁者身份无法核实（pid 活性或起跑时刻判不出）"
		}
	default:
		l.Held = "unknown"
		if l.Why == "" {
			l.Why = "flock 真态判不出"
		}
	}
}

// gateLockStartInstant —— 锁件 `start:` ⇒ 时刻。**两方言**都认：
//
//	① RFC3339（Go 写手，带偏移，如 `2026-10-27T10:00:00+08:00`）；
//	② `Mon Jan _2 15:04:05 2006`（perl `scalar(gmtime)` ⇒ **UTC**、无时区标注，
//	   见 `scripts/gates/precommit-gates.sh:700`）—— 必须按 UTC 解，否则时区差 8h 恒判不符。
func gateLockStartInstant(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, true
	}
	if t, err := time.ParseInLocation("Mon Jan _2 15:04:05 2006", s, time.UTC); err == nil {
		return t, true
	}
	if t, err := time.ParseInLocation("Mon Jan 2 15:04:05 2006", s, time.UTC); err == nil {
		return t, true
	}
	return time.Time{}, false
}

// gateLockLstartInstant —— `ps … lstart=` ⇒ 时刻。`ps` 的 lstart 是**本地时区**
// `Mon Jan  2 15:04:05 2026`（日 <10 用空格补位；`gateProcTable` 用 `Fields` 拼回后是单空格）。
func gateLockLstartInstant(s string) (time.Time, bool) {
	s = strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{"Mon Jan _2 15:04:05 2006", "Mon Jan 2 15:04:05 2006"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// gateLockMismatch —— `lock_start_match` 的两条**方言口径**逐条说清（人面/报告用，纯文本）。
func gateLockMismatchNote(start string) string {
	if _, ok := gateLockStartInstant(start); ok {
		return ""
	}
	return fmt.Sprintf("锁件 `start:` 认不出方言（%q）⇒ 起跑时刻对不上判", start)
}
