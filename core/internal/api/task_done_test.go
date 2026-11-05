package api

// task_done_test.go —— done 写入面（POST /api/tasks/{id}/done）的判据。
//
// 为什么要有：主控在跑时 CLI 的 `task done` 被唯一写者闸拒，结算只能走 HTTP；
// 证据校验必须与 CLI 同口径（三格 + 锚），否则「自述完成」也能把任务标绿。

import (
	"strings"
	"testing"
)

// a) 合法三格（reading 含任务 id）⇒ 解得出、锚在。
func TestParseDoneEvidenceAcceptsAnchoredReading(t *testing.T) {
	ev, err := ParseDoneEvidence("cmd=zerg task ls --json · rc=0 · reading=task-123 已 done", "task-123", "")
	if err != nil {
		t.Fatalf("合法三格被拒：%v", err)
	}
	if ev == nil || ev.Anchor == "" {
		t.Fatalf("锚为空（ev=%+v）", ev)
	}
	if ev.After.Cmd != "zerg task ls --json" || ev.After.RC != 0 {
		t.Fatalf("证据读数被改写：%+v", ev.After)
	}
}

// b) 缺 reading ⇒ 拒。
func TestParseDoneEvidenceRejectsMissingReading(t *testing.T) {
	if _, err := ParseDoneEvidence("cmd=zerg task ls · rc=0", "task-123", ""); err == nil {
		t.Fatal("缺 reading 却通过了")
	}
}

// c) reading 定不住锚（既不含任务 id / slice_id，也不含 cmd 首词）⇒ 拒。
func TestParseDoneEvidenceRejectsUnanchoredReading(t *testing.T) {
	_, err := ParseDoneEvidence("cmd=zerg task ls · rc=0 · reading=一切都好，已处理", "task-123", "slice-9")
	if err == nil {
		t.Fatal("定不住锚却通过了 —— 自述式证据必须拒")
	}
	if !strings.Contains(err.Error(), "锚") {
		t.Fatalf("错误文本应点名「锚」，实得：%v", err)
	}
}

// f) 主控无从真跑客户端给的 cmd ⇒ **封顶 weak**（缺口 GAP-20261105-07）。
//
//	原先「reading 含 cmd 首词 ⇒ strong」是纯文本判定，`--help` 的用法串也能冒充「跑过」。
func TestParseDoneEvidenceCapsAtWeakStrongNeedsRun(t *testing.T) {
	ev, err := ParseDoneEvidence("cmd=zerg task ls --json · rc=0 · reading=zerg 一条都没有", "", "")
	if err != nil {
		t.Fatalf("只是封顶 weak，不该拒：%v", err)
	}
	if ev.Anchor != "weak" {
		t.Fatalf("主控没真跑过 ⇒ 锚必须 weak，实得 %q", ev.Anchor)
	}
}

// g) 弱证据源（`--help` 存在性 / `gap show` 自身状态）一律不收。
func TestParseDoneEvidenceRejectsWeakSources(t *testing.T) {
	for _, raw := range []string{
		"cmd=zerg task done --help · rc=0 · reading=zerg 用法",
		"cmd=zerg gap show GAP-20261105-07 · rc=0 · reading=GAP-20261105-07 open",
	} {
		if _, err := ParseDoneEvidence(raw, "t1", ""); err == nil {
			t.Fatalf("弱证据源被收下了：%s", raw)
		}
	}
}

// d) 非 queued/paused 状态不许结 done（夹具，不碰真机状态）。
func TestMarkTaskDoneRejectsNonQueuedStatus(t *testing.T) {
	s := &MasterScheduler{
		queue:   TaskQueue{{ID: "t1", Status: StatusRunning}},
		running: make(map[string]*Task),
		history: make(map[string]*Task),
		waiting: make(map[string]*Task),
	}
	ev, _ := ParseDoneEvidence("cmd=zerg task ls · rc=0 · reading=t1", "t1", "")
	if _, err := s.MarkTaskDone("t1", ev); err == nil {
		t.Fatal("running 状态被结成了 done")
	}
	if s.queue.Len() != 1 || s.queue[0].Status != StatusRunning {
		t.Fatalf("拒收时不许改态/移出队列：len=%d status=%s", s.queue.Len(), s.queue[0].Status)
	}
}

// e) 历史里已是 done ⇒ 幂等返回 already_done。
func TestMarkTaskDoneIdempotentWhenAlreadyDone(t *testing.T) {
	s := &MasterScheduler{
		queue:   TaskQueue{},
		running: make(map[string]*Task),
		history: map[string]*Task{"t2": {ID: "t2", Status: StatusDone}},
		waiting: make(map[string]*Task),
	}
	out, err := s.MarkTaskDone("t2", &DoneEvidence{})
	if err != nil {
		t.Fatalf("幂等重跑应成功，实得 %v", err)
	}
	if out != "already_done" {
		t.Fatalf("应返回 already_done，实得 %q", out)
	}
}
