package api

// task_runs.go —— 断点续跑账本（P0-8）。
//
// 为什么不靠 `task.Steps[i].Done`：那份状态活在 `zerg-tasks.json` 里，是**任务账**；
// 而重派/重启/换机时真正要回答的是「这一步**跑过没有、产物在哪**」。
// 任务账一旦被重置（`task reset`）或落盘没跟上，重派就会从第 1 步重来 —— 今天的实测就是这样：
// 同一条任务的第 1 步被跑了 3 次，每次都是新会话，每次从零开始。
//
// 账本口径（只追加、不修改、按任务一文件）：
//
//	<状态目录>/runs/<taskID>.jsonl
//	{"ts":"...","step":2,"ok":true,"artifact":"...","sha":"..."}
//
// 读侧语义：**只有 ok=true 的行才算「这一步做完了」**；ok=false 只是留痕（失败现场），不阻断重试。

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// taskRunRow —— 账本一行。
type taskRunRow struct {
	TS       string `json:"ts"`
	Step     int    `json:"step"`
	OK       bool   `json:"ok"`
	Artifact string `json:"artifact,omitempty"`
	SHA      string `json:"sha,omitempty"`
	Note     string `json:"note,omitempty"`
	// FP —— 步骤内容指纹（do+check 的 sha256 前 16 位）。★ 2026-12-15 治本①：
	//   step edit / reopen 改了步文本 ⇒ 指纹变 ⇒ 旧跑账本行作废（否则「跑账本有⇒跳过重跑」
	//   会把重做吞掉，实测片1 reopen+step edit 后第 1 步永远跳过）。无 FP 的旧行一律不作数。
	FP string `json:"fp,omitempty"`
}

// StepFingerprint —— 步骤内容指纹（do + check）。
func StepFingerprint(st TaskStep) string {
	sum := sha256.Sum256([]byte(st.Do + "\n" + st.Check))
	return hex.EncodeToString(sum[:8])
}

// taskRunDoneStepsSinceFP —— 同 taskRunDoneStepsSince，但只认「FP 与该步当前内容指纹相同」的行
// （★ 2026-12-15 治本①：步文本改了 ⇒ 旧账作废；无 fp 的老行不作数）。
func taskRunDoneStepsSinceFP(taskID string, since time.Time, steps []TaskStep) map[int]bool {
	out := map[int]bool{}
	if taskID == "" {
		return out
	}
	fpOf := map[int]string{}
	for _, st := range steps {
		fpOf[st.N] = StepFingerprint(st)
	}
	f, err := os.Open(taskRunLedgerPath(taskID))
	if err != nil {
		return out
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		var row taskRunRow
		if err := json.Unmarshal(sc.Bytes(), &row); err != nil {
			continue
		}
		if !since.IsZero() && row.TS != "" {
			if ts, err := time.Parse(time.RFC3339, row.TS); err == nil && ts.Before(since) {
				continue
			}
		}
		if row.OK && row.Step > 0 && row.FP != "" && row.FP == fpOf[row.Step] {
			out[row.Step] = true
		}
	}
	return out
}

// taskRunLedgerMu —— 同一进程内串行追加（跨进程由 O_APPEND 保证行不撕裂）。
var taskRunLedgerMu sync.Mutex

// taskRunLedgerDir —— 账本目录：`<状态>/runs`。
func taskRunLedgerDir() string {
	return filepath.Join(statepath.Dir(), "runs")
}

// taskRunLedgerPath —— 单任务账本文件。
func taskRunLedgerPath(taskID string) string {
	return filepath.Join(taskRunLedgerDir(), taskID+".jsonl")
}

// appendTaskRunStep —— 追加一行（best-effort：写不进去不阻断任务，但会留 error 给调用方）。
func appendTaskRunStep(taskID string, row taskRunRow) error {
	if taskID == "" {
		return nil
	}
	if row.TS == "" {
		row.TS = time.Now().Format(time.RFC3339)
	}
	taskRunLedgerMu.Lock()
	defer taskRunLedgerMu.Unlock()
	if err := os.MkdirAll(taskRunLedgerDir(), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(row)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(taskRunLedgerPath(taskID), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(b, '\n'))
	return err
}

// taskRunDoneSteps —— 读账本，返回「已确认完成」的步号集合（ok=true 的那些）。
// 文件不存在 = 没跑过（返回空 map，不报错）。
// taskRunDoneStepsSince —— 同 taskRunDoneSteps，但**只认不早于 since 的行**（2026-12-08 · Q2′）。
//
// 病（实测 `go test -count=2` 不加 shuffle 即红 6 条）：账本按 `<id>.jsonl` 一文件、只按 step 号
// 判"跑过"，与**是哪一次提交**无关 ⇒ 同 id 任务被重提/重跑时，上一轮的账行把本轮第 1 步判成
// "已跑过"直接跳过（日志：`任务账没记但跑账本有 ⇒ 跳过`），于是本步 Done=false、会话 0 个。
// 判据：账行的 ts 早于本任务 created_at ⇒ 不属本轮，忽略（无 ts 的旧行按"属本轮"处理，向后兼容）。
func taskRunDoneStepsSince(taskID string, since time.Time) map[int]bool {
	out := map[int]bool{}
	if taskID == "" {
		return out
	}
	f, err := os.Open(taskRunLedgerPath(taskID))
	if err != nil {
		return out
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		var row taskRunRow
		if err := json.Unmarshal(sc.Bytes(), &row); err != nil {
			continue
		}
		if !since.IsZero() && row.TS != "" {
			if ts, err := time.Parse(time.RFC3339, row.TS); err == nil && ts.Before(since) {
				continue // 上一轮的行
			}
		}
		if row.OK && row.Step > 0 {
			out[row.Step] = true
		}
	}
	return out
}

func taskRunDoneSteps(taskID string) map[int]bool {
	out := map[int]bool{}
	if taskID == "" {
		return out
	}
	f, err := os.Open(taskRunLedgerPath(taskID))
	if err != nil {
		return out
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		var row taskRunRow
		if err := json.Unmarshal(sc.Bytes(), &row); err != nil {
			continue // 坏行跳过：账本是旁证，不是唯一真源
		}
		if row.OK && row.Step > 0 {
			out[row.Step] = true
		}
	}
	return out
}

// resumeStartIdx —— 重派时的起点：任务账 done ∪ 跑账本 ok 的**最长前缀**。
// 纯函数（无 IO）⇒ 单测直接喂两个入参就能覆盖「账本救回」「降级不跳」「全做完」三种情形。
func resumeStartIdx(steps []TaskStep, ledgerDone map[int]bool) int {
	idx := 0
	for i := range steps {
		done := steps[i].Done && !steps[i].Degraded
		// 降级步（Degraded）无论账本怎么写都不算通过 —— 降级是「跑过但没达标」，
		// 拿它当断点会把残缺产物当成完成品往下游传。
		if !done && !steps[i].Degraded && ledgerDone[steps[i].N] {
			done = true
		}
		if !done {
			return i
		}
		idx = i + 1
	}
	return idx
}

// taskRunLedgerLine —— 给日志/报告用的一行摘要（"已记 N 步：2,3,5"）。
func taskRunLedgerLine(taskID string) string {
	done := taskRunDoneSteps(taskID)
	if len(done) == 0 {
		return "账本空（本次从第一步起）"
	}
	steps := make([]int, 0, len(done))
	for n := range done {
		steps = append(steps, n)
	}
	// 小集合直接插排（步数不会大）
	for i := 1; i < len(steps); i++ {
		for j := i; j > 0 && steps[j] < steps[j-1]; j-- {
			steps[j], steps[j-1] = steps[j-1], steps[j]
		}
	}
	s := ""
	for i, n := range steps {
		if i > 0 {
			s += ","
		}
		s += strconv.Itoa(n)
	}
	return "已记 " + strconv.Itoa(len(steps)) + " 步：" + s
}
