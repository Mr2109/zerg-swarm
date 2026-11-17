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
	ev, err := ParseDoneEvidence("cmd=zerg task ls --json · rc=0 · reading=task-123 已 done", "task-123", "", "", "")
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
	if _, err := ParseDoneEvidence("cmd=zerg task ls · rc=0", "task-123", "", "", ""); err == nil {
		t.Fatal("缺 reading 却通过了")
	}
}

// c) reading 定不住锚（既不含任务 id / slice_id，也不含 cmd 首词）⇒ 拒。
func TestParseDoneEvidenceRejectsUnanchoredReading(t *testing.T) {
	_, err := ParseDoneEvidence("cmd=zerg task ls · rc=0 · reading=一切都好，已处理", "task-123", "slice-9", "", "")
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
	ev, err := ParseDoneEvidence("cmd=zerg task ls --json · rc=0 · reading=zerg 一条都没有", "", "", "", "")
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
		if _, err := ParseDoneEvidence(raw, "t1", "", "", ""); err == nil {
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
	ev, _ := ParseDoneEvidence("cmd=zerg task ls · rc=0 · reading=t1", "t1", "", "", "")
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

// i) Steps 非空且有未完成步 ⇒ MarkTaskDone 必须返回错误（不许结账）。
func TestMarkTaskDoneRejectsIncompleteSteps(t *testing.T) {
	s := &MasterScheduler{
		queue:   TaskQueue{{ID: "t1", Status: StatusQueued, Steps: []TaskStep{{Kind: "do", Text: "a", Done: true}, {Kind: "check", Text: "b", Done: false}}}},
		running: make(map[string]*Task),
		history: make(map[string]*Task),
		waiting: make(map[string]*Task),
	}
	if _, err := s.MarkTaskDone("t1", &DoneEvidence{}); err == nil {
		t.Fatal("有步未 done 却结成了 done")
	}
	if s.queue.Len() != 1 || s.queue[0].Status != StatusQueued {
		t.Fatalf("拒收时不许改态/移出队列：len=%d status=%s", s.queue.Len(), s.queue[0].Status)
	}
}

// j) Steps 全部 done ⇒ 照常结 done。
func TestMarkTaskDoneAcceptsAllStepsDone(t *testing.T) {
	s := &MasterScheduler{
		queue:   TaskQueue{{ID: "t1", Status: StatusQueued, Steps: []TaskStep{{Kind: "do", Text: "a", Done: true}, {Kind: "check", Text: "b", Done: true}}}},
		running: make(map[string]*Task),
		history: make(map[string]*Task),
		waiting: make(map[string]*Task),
	}
	if _, err := s.MarkTaskDone("t1", &DoneEvidence{}); err != nil {
		t.Fatalf("全部 done 却报错：%v", err)
	}
	if s.queue.Len() != 0 {
		t.Fatalf("全部 done 应移出队列：len=%d", s.queue.Len())
	}
}

// h) ★ 五个拒因**逐条**都要带 `⇒ 合格样例：`（缺 evidence / 三格不齐 / rc 非整数 /
// 弱证据源 / 定不住锚），且样例本身能过同一枚校验器（判据一行未改）。
//
//   - 这张表就是拒因清单：五格 = 五个拒因；少一格说明有拒因没样例，多一格说明报错面漏登记；
//   - 逐条拿所指标样回跑 ParseDoneEvidence：「报错不给样例」与「样例自己不合格」都会红。
func TestParseDoneEvidenceErrorTextCarriesSample(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		why  string // 报错里必须点到的字（防表项悄悄指错拒因）
		want int    // DoneEvidenceSamples 下标
	}{
		{"缺 evidence", "", "缺 evidence", 0},
		{"三格不齐", "cmd=zerg task ls · rc=0", "三格不齐", 0},
		{"rc 非整数", "cmd=zerg task ls · rc=abc · reading=task-demo", "不是整数", 0},
		{"弱证据源", "cmd=zerg task done --help · rc=0 · reading=zerg 用法", "弱证据源", 1},
		{"定不住锚", "cmd=zerg task ls · rc=0 · reading=一切都好，已处理", "锚", 2},
	}
	if len(cases) != 5 {
		t.Fatalf("拒因清单不该是 %d 条 —— ParseDoneEvidence 的拒因正好五个", len(cases))
	}
	for _, tc := range cases {
		_, err := ParseDoneEvidence(tc.raw, "task-demo", "", "", "")
		if err == nil {
			t.Fatalf("%s：该拒却通过了", tc.name)
		}
		msg := err.Error()
		t.Logf("%s 报错原文：%v", tc.name, msg)
		if !strings.Contains(msg, tc.why) {
			t.Fatalf("%s：报错没点到 %q：%v", tc.name, tc.why, err)
		}
		if !strings.Contains(msg, "⇒ 合格样例：") {
			t.Fatalf("%s：五个拒因都该给样例，这条没给：%v", tc.name, err)
		}
		want := "⇒ 合格样例：" + DoneEvidenceSamples[tc.want]
		if !strings.Contains(msg, want) {
			t.Fatalf("%s：报错没有指向第 %d 条样例\n got=%v\nwant 含=%s", tc.name, tc.want+1, err, want)
		}
	}
	// 样例回跑同一枚校验器：每条都必须被接受（且锚不为空）。
	for i, s := range DoneEvidenceSamples {
		ev, err := ParseDoneEvidence(s, "task-demo", "", "", "")
		if err != nil {
			t.Fatalf("样例%d 被同一枚校验器拒了：%s ⇒ %v", i+1, s, err)
		}
		if ev == nil || ev.Anchor == "" {
			t.Fatalf("样例%d 没定住锚：%s", i+1, s)
		}
	}
}

// g) ★ 弱锚结账新路：三格齐全、rc 合法，但 reading 不含任务号/slice_id/cmd 形片段 —— 请求 weak ⇒ 放行并标 weak。
func TestParseDoneEvidenceAcceptsWeakWhenRequested(t *testing.T) {
	ev, err := ParseDoneEvidence("cmd=zerg task ls · rc=0 · reading=一切都好", "task-123", "", "", "weak")
	if err != nil {
		t.Fatalf("请求 weak 却遭拒：%v", err)
	}
	if ev == nil {
		t.Fatal("证据为 nil")
	}
	if ev.Anchor != "weak" {
		t.Fatalf("锚应标 weak，实得 %q", ev.Anchor)
	}
	if ev.AnchorRequested != "weak" {
		t.Fatalf("落账须原样保留 weak，实得 %q", ev.AnchorRequested)
	}
}

// h) 回归：不请求 weak（anchorWant 空）⇒ 定不住锚仍拒。
func TestParseDoneEvidenceRejectsUnanchoredWhenNotRequested(t *testing.T) {
	if _, err := ParseDoneEvidence("cmd=zerg task ls · rc=0 · reading=一切都好", "task-123", "", "", ""); err == nil {
		t.Fatal("未请求 weak 却放行了 —— 其余判据不得松动")
	}
}

// i) 即便请求 weak，rc 非整数 ⇒ 仍拒（rc 合法是弱锚放行的前置）。
func TestParseDoneEvidenceWeakStillRejectsBadRC(t *testing.T) {
	if _, err := ParseDoneEvidence("cmd=zerg task ls · rc=abc · reading=一切都好", "task-123", "", "", "weak"); err == nil {
		t.Fatal("rc 非整数却放行了")
	}
}
