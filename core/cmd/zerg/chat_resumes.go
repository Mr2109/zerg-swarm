package main

// chat_resumes.go —— 自动续跑的**登记 / 结局 / 查询面**（缺口 `GAP-20261125-09`）。
//
// 病（实测 2026-11-25）：`zerg chat send` 撞墙钟后 `exec.Command(...).Start()` 起一个续跑，
// **只 Start 不 Wait** ⇒ 父进程一退，续跑就脱管：跑完 / 超时 / 被杀都无人知道，
// 只能靠 `pgrep` + `chat turns` 轮询（而后者还分不清「在压缩」与「真卡死」）。
//
// 治：一条续跑 = 一份记录件 `<状态目录>/chat-resumes/<pid>.json`。
//   · 父进程 `Start()` 成功后**登记**（pid / 会话 / 起于 / 超时 / 父 pid）
//   · 续跑**自己**在退出时写**同一条**的结局（`rc=0 自然结束` / `rc=11 再撞钟` / 其他）
//   · `zerg chat resumes` 只读列出：在跑的 + 已结束的（含结局与存活判定）
//
// ✗ 不改自动续跑本身的行为（触发条件 / 超时时长 / 次数）—— 本件只加可观测性。

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// chatResumesLedger —— 续跑登记目录名（判据标识：`zerg code find chatResumesLedger`）。
const chatResumesLedger = "chat-resumes"

// 结局闭集（写进记录件；✗ 不许自造第四种）。
const (
	chatResumeOutcomeRunning = "running"
	chatResumeOutcomeNatural = "natural"
	chatResumeOutcomeTimeout = "timeout"
	chatResumeOutcomeError   = "error"
)

// chatResumeRecord —— 一条续跑记录（同一 pid 一份，登记与结局写同一件）。
type chatResumeRecord struct {
	Pid        int    `json:"pid"`
	Session    string `json:"session"`
	StartedAt  string `json:"started_at"`
	TimeoutSec int    `json:"timeout_sec"`
	ParentPid  int    `json:"parent_pid"`
	Outcome    string `json:"outcome"`
	EndedAt    string `json:"ended_at,omitempty"`
}

// chatResumesDir —— `<状态目录>/chat-resumes`。
func chatResumesDir() string { return filepath.Join(statepath.Dir(), chatResumesLedger) }

func chatResumeRecordPath(pid int) string {
	return filepath.Join(chatResumesDir(), strconv.Itoa(pid)+".json")
}

// chatResumeRegister —— 父进程在 `Start()` 成功后登记一条（pid 是**子进程**的 pid）。
func chatResumeRegister(pid int, sid string, timeout time.Duration, parent int) error {
	if pid <= 0 || strings.TrimSpace(sid) == "" {
		return fmt.Errorf("pid/session 为空")
	}
	if err := os.MkdirAll(chatResumesDir(), 0o755); err != nil {
		return err
	}
	rec := chatResumeRecord{
		Pid:        pid,
		Session:    sid,
		StartedAt:  time.Now().Format(time.RFC3339),
		TimeoutSec: int(timeout.Seconds()),
		ParentPid:  parent,
		Outcome:    chatResumeOutcomeRunning,
	}
	b, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	tmp := chatResumeRecordPath(pid) + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, chatResumeRecordPath(pid))
}

// chatResumeMarkOutcome —— 续跑**自己**退出时写**同一条**的结局（按退码定三态）。
func chatResumeMarkOutcome(pid int, rc int) error {
	p := chatResumeRecordPath(pid)
	b, err := os.ReadFile(p)
	if err != nil {
		return err // 没登记过就不写（✗ 不无中生有）
	}
	var rec chatResumeRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		return err
	}
	switch {
	case rc == 0:
		rec.Outcome = chatResumeOutcomeNatural
	case rc == exitTimeout:
		rec.Outcome = chatResumeOutcomeTimeout
	default:
		rec.Outcome = chatResumeOutcomeError
	}
	rec.EndedAt = time.Now().Format(time.RFC3339)
	nb, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, append(nb, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// chatResumeList —— 读全部记录（文件损坏 ⇒ 跳过并计数，✗ 不因此全表失败）。
func chatResumeList() ([]chatResumeRecord, int) {
	ents, err := os.ReadDir(chatResumesDir())
	if err != nil {
		return nil, 0
	}
	out := make([]chatResumeRecord, 0, len(ents))
	bad := 0
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(chatResumesDir(), e.Name()))
		if err != nil {
			bad++
			continue
		}
		var rec chatResumeRecord
		if json.Unmarshal(b, &rec) != nil {
			bad++
			continue
		}
		out = append(out, rec)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StartedAt > out[j].StartedAt })
	return out, bad
}

// chatResumeAlive —— 进程是否还活着（signal 0 探测；权限不足也算活着）。
func chatResumeAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}

var chatResumesFields = []string{"pid", "session", "started_at", "age_s", "timeout_sec", "outcome", "alive"}

// cmdChatResumes —— `zerg chat resumes [--json <字段>]`：只读列出续跑登记。
func cmdChatResumes(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr)
	}
	recs, bad := chatResumeList()
	rows := make([]map[string]string, 0, len(recs))
	now := time.Now()
	for _, r := range recs {
		age := 0
		if t, err := time.Parse(time.RFC3339, r.StartedAt); err == nil {
			age = int(now.Sub(t).Seconds())
		}
		alive := chatResumeAlive(r.Pid)
		outcome := r.Outcome
		// 记录说 running 但进程已经不在了 ⇒ 结局没写成（被硬杀 / 机器重启）
		if outcome == chatResumeOutcomeRunning && !alive {
			outcome = "vanished"
		}
		rows = append(rows, map[string]string{
			"pid":         strconv.Itoa(r.Pid),
			"session":     r.Session,
			"started_at":  r.StartedAt,
			"age_s":       strconv.Itoa(age),
			"timeout_sec": strconv.Itoa(r.TimeoutSec),
			"outcome":     outcome,
			"alive":       strconv.FormatBool(alive),
		})
	}
	if inv.jsonGiven {
		return selectJSONList(stdout, stderr, inv, inv.path, inv.fields, rows)
	}
	if len(rows) == 0 {
		fmt.Fprintf(stderr, "%s: 没有续跑登记（%s 为空）—— 撞过墙钟的续跑才会登记\n", progName, chatResumesDir())
		return exitOK
	}
	table := make([][]string, 0, len(rows))
	for _, r := range rows {
		table = append(table, []string{r["pid"], r["session"], r["started_at"], r["age_s"], r["timeout_sec"], r["outcome"], r["alive"]})
	}
	renderRows(stdout, stderr, inv.tty && !inv.plain,
		[]string{"pid", "会话", "起于", "已跑(s)", "超时(s)", "结局", "存活"}, table)
	if bad > 0 {
		fmt.Fprintf(stderr, "%s: ⚠ 有 %d 份记录读不了（已跳过，未计入上表）\n", progName, bad)
	}
	return exitOK
}
