// resume.go —— 换件后的「续驻」（2026-11-06）。
//
// 病（实测两次）：`make build` 换掉 bin/zerg-agentd ⇒ 必须重启 agentd 才生效；而 agentd 收
// SIGTERM 会走 `Manager.Stop()`（backend/manager.go:672）逐枚卸载在跑引擎 ⇒ 换完件 9400 从
// 200 变 000、chat 报 503「模型未驻留」，事后没人说得清当初跑的是哪一枚。
//
// 治法（只加两件小事，**不动「换件必须重启 agentd」**）：
//
//	① 退出前（Stop 之前）把在跑引擎记到 `<状态目录>/engine-resume.json`：model id ＋ 端口 ＋ 真 argv；
//	② 新进程 Ready 之后读该件，逐枚重新驻留（走 `Manager.Start` —— 与 `zerg model start <id>` 同一条路）。
//	   续驻不成 ⇒ 明写「已卸载：<id>，请跑 zerg model start <id>」到 stderr 与日志，✗ 不静默。
//
// 三条实测口径（2026-11-06 真机 Mr2109）：
//   - `Manager.Start` 的**失败也是 nil error**（拒绝走 errResponse 的 ok=false 回应）⇒ 只看 err 会把
//     「拒装」谎报成「已续驻」。判定一律看回应 `ok`，见 respOK。
//   - launchd `kickstart -k` 会在旧进程还在收尾时就拉起新进程 ⇒ 续驻头几秒可能撞上「单槽装载中」
//     或上一代还没退干净；**重试有界**（6 次 × 10s），已驻留即算成。
//   - 续驻件**成功后才删**：新进程若又被打断，下一趟还能再续（读完就删会丢一次机会）。
//
// 边界：只续**上一代自己托管**的那几枚（来源 ResidentEngines）；`ZERG_ENGINE_RESUME=off` 一处关停；
// 件写不出/读不出/过期都出声，不假装续驻。
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/agent/internal/backend"
	"github.com/Mr2109/zerg-swarm/agent/internal/logx"
)

const (
	resumeSchema = "zerg-engine-resume/1"
	// resumeStaleAfter 续驻件的最长寿命：超龄不续（防一份陈年快照把早已下线的模型又拉起来）。
	resumeStaleAfter = 15 * time.Minute
	// resumeAttempts / resumeRetryGap 有界重试（见件头第 2 条口径）。
	resumeAttempts = 6
	resumeRetryGap = 10 * time.Second
)

// resumeDoc 落盘形状（件头带 schema 与生成时刻 —— 读端只认 schema）。
type resumeDoc struct {
	Schema  string                   `json:"schema"`
	SavedAt string                   `json:"saved_at"`
	By      string                   `json:"by"`
	Engines []backend.ResidentEngine `json:"engines"`
}

// resumeDisabled 关闸（`ZERG_ENGINE_RESUME=off`）。
func resumeDisabled() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("ZERG_ENGINE_RESUME")), "off")
}

// resumePath 续驻件路径：`ZERG_ENGINE_RESUME=<件>` 可覆盖；否则落状态目录（`ZERG_STATE_DIR` ⇒ 缺省 `~/.zerg/state`）。
func resumePath() string {
	if p := strings.TrimSpace(os.Getenv("ZERG_ENGINE_RESUME")); p != "" && !strings.EqualFold(p, "off") {
		return p
	}
	d := strings.TrimSpace(os.Getenv("ZERG_STATE_DIR"))
	if d == "" {
		home, err := os.UserHomeDir()
		if err != nil || strings.TrimSpace(home) == "" {
			return ""
		}
		d = filepath.Join(home, ".zerg", "state")
	}
	return filepath.Join(d, "engine-resume.json")
}

// saveResumeSnapshot 退出前落盘「现在跑着哪几枚」。0 枚 ⇒ 不写（顺手清掉上一趟的旧件）。
func saveResumeSnapshot(engines []backend.ResidentEngine) {
	p := resumePath()
	if p == "" {
		return
	}
	if len(engines) == 0 {
		_ = os.Remove(p)
		return
	}
	b, err := json.MarshalIndent(resumeDoc{
		Schema:  resumeSchema,
		SavedAt: time.Now().UTC().Format(time.RFC3339),
		By:      "agentd-exit",
		Engines: engines,
	}, "", "  ")
	if err == nil {
		err = os.MkdirAll(filepath.Dir(p), 0o755)
	}
	if err == nil {
		err = os.WriteFile(p, append(b, '\n'), 0o644)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "⚠ 换件续驻：记不下在跑引擎（%s）：%v ⇒ 新进程不会自动续驻\n", p, err)
		logx.Errorf("main", "换件续驻：写在跑引擎失败", "path", p, "err", err)
		return
	}
	names := make([]string, 0, len(engines))
	for _, e := range engines {
		names = append(names, e.Model)
	}
	logx.Infof("main", "换件续驻：已记在跑引擎", "count", len(engines), "path", p, "engines", strings.Join(names, ","))
}

// readResumeSnapshot 读续驻件（**不删** —— 成功后才由 clearResumeSnapshot 删）。
// 读不出/坏件/超龄 ⇒ 出声 + 空。
func readResumeSnapshot() []backend.ResidentEngine {
	if resumeDisabled() {
		return nil
	}
	p := resumePath()
	if p == "" {
		return nil
	}
	b, err := os.ReadFile(p)
	if err != nil {
		if !os.IsNotExist(err) {
			fmt.Fprintf(os.Stderr, "⚠ 换件续驻：读不了续驻件 %s：%v ⇒ 本趟不续驻\n", p, err)
		}
		return nil
	}
	var doc resumeDoc
	if err := json.Unmarshal(b, &doc); err != nil || doc.Schema != resumeSchema {
		fmt.Fprintf(os.Stderr, "⚠ 换件续驻：续驻件不可用 %s（schema=%q err=%v）⇒ 本趟不续驻\n", p, doc.Schema, err)
		return nil
	}
	if ts, perr := time.Parse(time.RFC3339, doc.SavedAt); perr != nil || time.Since(ts) > resumeStaleAfter {
		fmt.Fprintf(os.Stderr, "⚠ 换件续驻：续驻件已过期（saved_at=%q）⇒ 不拿陈年快照拉起模型，请手工 zerg model start\n", doc.SavedAt)
		_ = os.Remove(p)
		return nil
	}
	return doc.Engines
}

// clearResumeSnapshot 续驻成功后删件（一次性）；删不掉只出声。
func clearResumeSnapshot() {
	p := resumePath()
	if p == "" {
		return
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		logx.Warnf("main", "换件续驻：续驻件删不掉（下一趟会重复续驻）", "path", p, "err", err)
	}
}

// respOK 判定 `Manager.Start` 的回应：拒绝也走 nil error（errResponse 的 ok=false），只认 `ok=true`。
func respOK(resp map[string]interface{}) bool {
	if resp == nil {
		return false
	}
	ok, _ := resp["ok"].(bool)
	return ok
}

// respReason 把拒绝回应压成一句可读原因（code/status/error）。
func respReason(resp map[string]interface{}, err error) string {
	if err != nil {
		return err.Error()
	}
	if resp == nil {
		return "无回应"
	}
	return fmt.Sprintf("code=%v status=%v error=%v", resp["code"], resp["status"], resp["error"])
}

// alreadyResident 该模型此刻已在 m 的驻留表里（另一实例/别的路径刚装好 ⇒ 不必再装）。
func alreadyResident(m *backend.Manager, name string) bool {
	for _, e := range m.ResidentEngines() {
		if e.Model == name {
			return true
		}
	}
	return false
}

// resumeEngines 逐枚重新驻留上一代的在跑引擎（串行：并发装载会互相挤占单槽）。
// 返回已续驻枚数；失败逐枚明写「已卸载：<id>，请跑 zerg model start <id>」。
func resumeEngines(m *backend.Manager) int {
	if resumeDisabled() || m == nil {
		return 0
	}
	engines := readResumeSnapshot()
	if len(engines) == 0 {
		return 0
	}
	logx.Infof("main", "换件续驻：开始续驻上一代引擎", "count", len(engines))
	ok := 0
	for _, e := range engines {
		name := strings.TrimSpace(e.Model)
		if name == "" {
			continue
		}
		reason := "未尝试"
		done := false
		for attempt := 1; attempt <= resumeAttempts; attempt++ {
			resp, err := m.Start(name)
			if err == nil && respOK(resp) {
				done = true
				logx.Infof("main", "换件续驻完成：已重新驻留", "model", name, "port", resp["port"], "attempt", attempt)
				break
			}
			if err == nil && alreadyResident(m, name) {
				done = true
				logx.Infof("main", "换件续驻完成：该模型已在驻留表里（上一趟/另一路已装好）", "model", name, "attempt", attempt)
				break
			}
			reason = respReason(resp, err)
			logx.Warnf("main", "换件续驻未成，重试", "model", name, "attempt", attempt, "reason", reason)
			if attempt < resumeAttempts {
				time.Sleep(resumeRetryGap)
			}
		}
		if done {
			ok++
			continue
		}
		msg := fmt.Sprintf("⚠ 换件续驻失败：已卸载：%s，请跑 zerg model start %s（原因：%s）", name, name, reason)
		fmt.Fprintln(os.Stderr, msg)
		logx.Errorf("main", msg)
	}
	if ok < len(engines) {
		fmt.Fprintf(os.Stderr, "⚠ 换件续驻：%d/%d 枚已重新驻留（其余见上行的 zerg model start 命令）\n", ok, len(engines))
	}
	if ok == len(engines) {
		clearResumeSnapshot()
	}
	return ok
}
