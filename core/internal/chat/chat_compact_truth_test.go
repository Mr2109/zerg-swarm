package chat

import (
	"context"
	"strconv"
	"testing"
)

// ★ 2026-11-25 治本判据（GAP：超线仍判 below_threshold）
//
// 病态现场：last_prompt_tokens=125,537 已超阈值 109,587，但 MaybeCompact 只估 msgs（≈54k）
// ⇒ 连续 below_threshold，压缩永不触发。真值与估算的差额正是 system 提示 + 工具 schema。

// ① 纯函数：真值 ≥ 阈值即判超，即使历史很小
func TestCompactOverThresholdWithTruth(t *testing.T) {
	msgs := make([]*Message, 0, 6)
	for i := 0; i < 6; i++ {
		msgs = append(msgs, &Message{Role: "user", Content: "ok"})
	}
	const trigger = 109587

	if compactOverThresholdWithTruth(msgs, trigger, 125537) != true {
		t.Fatal("真值 125,537 ≥ 阈值 109,587 ⇒ 必须判超")
	}
	if compactOverThresholdWithTruth(msgs, trigger, 50000) != false {
		t.Fatal("真值 50,000 < 阈值，且历史很小 ⇒ 不该判超")
	}
	if compactOverThresholdWithTruth(msgs, trigger, 0) != false {
		t.Fatal("无真值、历史很小 ⇒ 不该判超（回落估算）")
	}
}

// ② 集成：历史估算远低于阈值，靠真值触发压缩，且落一条边界快照
func TestMaybeCompactTriggersByPromptTruth(t *testing.T) {
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	st := newTestStore(t)
	se, err := st.CreateSession("gemma-12B", "desktop", "", "真值触发验收")
	if err != nil {
		t.Fatal(err)
	}

	// 40 条但每条极短 ⇒ 估算远低于阈值（不靠估算触发）
	contents := make([]string, 0, 40)
	for i := 0; i < 40; i++ {
		contents = append(contents, "短"+strconv.Itoa(i+1))
	}
	ssAddMsgs(t, st, se.ID, 1757700000.0, contents...)
	msgs, err := st.GetActiveMessages(se.ID)
	if err != nil {
		t.Fatal(err)
	}

	// 引擎真值：远超阈值
	if err := st.TouchSession(se.ID, 999999, 1000, 0); err != nil {
		t.Fatal(err)
	}

	sum := func(ctx context.Context, m []map[string]any) (string, error) {
		return "【历史摘要】真值触发验收", nil
	}
	did, cerr := st.MaybeCompact(context.Background(), se.ID, "gemma-12B", msgs, nil, sum, false)
	if cerr != nil {
		t.Fatalf("压缩不应失败: %v", cerr)
	}
	if !did {
		t.Fatalf("真值 999,999 已超阈值，必须执行压缩（实际未压）")
	}

	snaps, err := st.ListCompactSnapshots(se.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(snaps) != 1 {
		t.Fatalf("应落 1 条压缩边界快照（compact-log 一行），实际 %d", len(snaps))
	}
}
