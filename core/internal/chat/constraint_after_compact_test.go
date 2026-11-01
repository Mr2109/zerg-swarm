package chat

// constraint_after_compact_test.go — #09 判据：压缩后能立刻发现「必须活着」的约束掉队。
//
// 机制：约束登记表存的是原文（抗压缩），但上下文里那一句可能被归档掉。
// 下一轮会重注入；本判据钉的是「压缩点当场能看到缺失」，不留到收尾才发现。

import "testing"

func TestCheckConstraintsAfterCompaction(t *testing.T) {
	st := newTestStore(t)
	se, err := st.CreateSession("example-35b-v2", "desktop", "", "压缩后约束自检")
	if err != nil {
		t.Fatalf("建会话失败: %v", err)
	}
	const text = "必须用中文回复，禁止使用英文"
	if !RegisterConstraint(se.ID, NewConstraint(text, 1, true, "history")) {
		t.Fatalf("登记约束失败")
	}
	idWith, err := st.AddMessage(&Message{SessionID: se.ID, Role: "user", Content: "要求：" + text, Active: true, Timestamp: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddMessage(&Message{SessionID: se.ID, Role: "user", Content: "别的事情", Active: true, Timestamp: 2}); err != nil {
		t.Fatal(err)
	}

	// 压缩前：上下文里带着这句 ⇒ 不缺失
	if obs := st.CheckConstraintsAfterCompaction(se.ID); len(obs.MustSurviveMissingIDs) != 0 {
		t.Fatalf("压缩前不应报缺失，实得 %v", obs.MustSurviveMissingIDs)
	}

	// 把带约束的那条压掉，且摘要里**不含**该句 ⇒ 应立刻报缺失
	if err := st.MarkCompacted(se.ID, []int64{idWith}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertSummaryMid(se.ID, "【历史摘要】这里故意不写那句约束", idWith); err != nil {
		t.Fatal(err)
	}
	obs := st.CheckConstraintsAfterCompaction(se.ID)
	if len(obs.MustSurviveMissingIDs) == 0 {
		t.Fatalf("压缩后应报 must_survive 缺失，实得 total=%d present=%d", obs.Total, obs.Present)
	}
}
