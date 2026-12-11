package ticket

import "testing"

// J1 判据（§16 逐字名）：指挥件八态迁移合法、悬空必进清单。
// 薄壳：矩阵真值在 TestAllowedMatrix，这里钉住「§16 要求的名字」这一条契约 +
// 走一遍合法主链、拒一条非法回退、并证明悬空件会进清单。
func TestCommandTicketLifecycle(t *testing.T) {
	const (
		drafted   = State("drafted")
		submitted = State("submitted")
		accepted  = State("accepted")
		running   = State("running")
		done      = State("done")
		expired   = State("expired")
	)

	// 合法主链：drafted → submitted → accepted → running → done
	chain := []State{drafted, submitted, accepted, running, done}
	cur := chain[0]
	for _, next := range chain[1:] {
		got, err := Transition(cur, next)
		if err != nil {
			t.Fatalf("合法迁移 %s → %s 被拒: %v", cur, next, err)
		}
		if got != next {
			t.Fatalf("迁移后状态应为 %s，实得 %s", next, got)
		}
		cur = next
	}
	if !Terminal(cur) {
		t.Fatalf("走完主链应落在终态，实得 %s", cur)
	}

	// 非法回退必须拒
	if _, err := Transition(running, submitted); err == nil {
		t.Fatal("running → submitted 是非法回退，必须拒")
	}
	// 终态无出边
	if Allowed(done, drafted) {
		t.Fatal("done 是终态，不许再回 drafted")
	}

	// 悬空必进清单：非终态且已停放超阈值
	ts := []Ticket{
		{ID: "t-live", State: running, At: 1000},
		{ID: "t-stale", State: accepted, At: 10},
		{ID: "t-done", State: done, At: 10},
		{ID: "t-exp", State: expired, At: 10},
	}
	got := Dangling(ts, 100, 1000)
	if len(got) != 1 || got[0] != "t-stale" {
		t.Fatalf("悬空清单应只含 t-stale，实得 %v", got)
	}
}
