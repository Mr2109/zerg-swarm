// constraint_compact_guard_test.go — #09b 判据：压缩不碰约束登记表。
//
// 四组用例（任务书要求逐条对应）：
//  ① 有约束 ⇒ 压后逐条相等（承载消息不进压缩段、仍在活动上下文里）
//  ② 无约束 ⇒ 零行为变化（压缩覆盖范围与旧口径逐条相同，不出现守卫日志）
//  ③ 故意让压缩吃掉一条（保护失效）⇒ 不落盘（无摘要/无归档）且返回错误
//  ④ 约束标记长在工具轮 / 思考段里也不被折（工具结果不被剪、思考段原样在）

package chat

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"testing"
)

func newGuardStore(t *testing.T) *ChatStore {
	t.Helper()
	st, _ := newCompactStore(t)
	resetConstraintRegistryCache()
	t.Cleanup(resetConstraintRegistryCache)
	return st
}

func guardCaptureLog(t *testing.T) *strings.Builder {
	t.Helper()
	var buf strings.Builder
	origOut, origFlags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	log.SetFlags(0)
	t.Cleanup(func() { log.SetOutput(origOut); log.SetFlags(origFlags) })
	return &buf
}

func guardAdd(t *testing.T, st *ChatStore, sid, role, content, reasoning, toolName string, i int) int64 {
	t.Helper()
	id, err := st.AddMessage(&Message{
		SessionID: sid, Role: role, Content: content, Reasoning: reasoning, ToolName: toolName,
		Active: true, Timestamp: 1757500000.0 + float64(i),
	})
	if err != nil {
		t.Fatalf("插消息失败: %v", err)
	}
	return id
}

// guardSeedLong — 40 条长消息（够触发阈值；首 3 + 尾 20 之外有 17 条可压）。
func guardSeedLong(t *testing.T, st *ChatStore, sid string) []int64 {
	t.Helper()
	long := strings.Repeat("测", 300)
	ids := make([]int64, 0, 40)
	for i := 0; i < 40; i++ {
		ids = append(ids, guardAdd(t, st, sid, ssRoleFor(i), fmt.Sprintf("第%d轮：%s", i, long), "", "", i))
	}
	return ids
}

func guardSummary() SummarizeFn {
	return func(context.Context, []map[string]any) (string, error) {
		return "【摘要】这一段被压缩了", nil
	}
}

func guardActiveIDs(t *testing.T, st *ChatStore, sid string) map[int64]*Message {
	t.Helper()
	msgs, err := st.GetActiveMessages(sid)
	if err != nil {
		t.Fatalf("取活动消息失败: %v", err)
	}
	out := make(map[int64]*Message, len(msgs))
	for _, m := range msgs {
		out[m.ID] = m
	}
	return out
}

func guardFindSummary(t *testing.T, st *ChatStore, sid string) *Message {
	t.Helper()
	msgs, err := st.ListMessages(sid)
	if err != nil {
		t.Fatalf("列消息失败: %v", err)
	}
	for _, m := range msgs {
		if strings.HasPrefix(m.Content, "【历史摘要】") {
			return m
		}
	}
	return nil
}

// ① 有约束：承载消息不进压缩段，压后逐条仍在场
func TestCompactGuardKeepsConstraintEntries(t *testing.T) {
	st := newGuardStore(t)
	se, err := st.CreateSession("gemma-12B", "desktop", "", "约束守卫①")
	if err != nil {
		t.Fatal(err)
	}
	const text = "必须用中文回复，禁止使用英文"
	long := strings.Repeat("测", 300)
	var ids []int64
	for i := 0; i < 40; i++ {
		content := fmt.Sprintf("第%d轮：%s", i, long)
		if i == 8 {
			content = "要求：" + text + "。" + long
		}
		ids = append(ids, guardAdd(t, st, se.ID, ssRoleFor(i), content, "", "", i))
	}
	// 确认 8 号落在中间段（首 3 + 尾 20 之外）
	if !(CompactProtectFirstN <= 8 && 8 < 40-CompactProtectLastN) {
		t.Fatalf("夹具不对：8 号不在可压中间段")
	}
	msgs := compactActive(t, st, se.ID)

	buf := guardCaptureLog(t)
	did, cerr := st.MaybeCompact(context.Background(), se.ID, "gemma-12B", msgs, nil, guardSummary(), true)
	if cerr != nil || !did {
		t.Fatalf("有约束且能保住 ⇒ 应正常压完: did=%v err=%v", did, cerr)
	}

	reg := SessionConstraints(se.ID)
	if len(reg) != 1 {
		t.Fatalf("应登记 1 条约束，实得 %d: %+v", len(reg), reg)
	}
	active := guardActiveIDs(t, st, se.ID)
	if _, ok := active[ids[8]]; !ok {
		t.Fatalf("承载约束的消息 #%d 被压掉了（必须留在活动上下文）", ids[8])
	}
	after := constraintPresenceIDs(se.ID, func() []*Message {
		m, err := st.GetActiveMessages(se.ID)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}())
	if len(after) != 1 || after[0] != reg[0].ID {
		t.Fatalf("压后在场约束集应与登记逐条相等：reg=%v present=%v", []string{reg[0].ID}, after)
	}
	if obs := st.CheckConstraintsAfterCompaction(se.ID); len(obs.MustSurviveMissingIDs) != 0 {
		t.Fatalf("压后不应报 must_survive 缺失: %v", obs.MustSurviveMissingIDs)
	}
	if guardFindSummary(t, st, se.ID) == nil {
		t.Fatal("应仍有本次摘要（约束保住 ⇒ 压缩正常落盘）")
	}
	out := buf.String()
	for _, want := range []string{"🔒 压缩保留约束 1 条", "压前在场 1 条 · 压后在场 1 条 ⇒ 逐条相等"} {
		if !strings.Contains(out, want) {
			t.Fatalf("日志缺 %q：\n%s", want, out)
		}
	}
}

// ② 无约束：压缩覆盖范围与旧口径逐条相同，且不出现守卫日志
// isLastIdx —— 是否为最后一条（尾段至少留一条的判据用）。
func isLastIdx(i, n int) bool { return i == n-1 }

func TestCompactGuardNoConstraintZeroChange(t *testing.T) {
	st := newGuardStore(t)
	se, err := st.CreateSession("gemma-12B", "desktop", "", "约束守卫②")
	if err != nil {
		t.Fatal(err)
	}
	ids := guardSeedLong(t, st, se.ID)
	if len(SessionConstraints(se.ID)) != 0 {
		t.Fatalf("夹具不该有约束登记")
	}
	msgs := compactActive(t, st, se.ID)

	buf := guardCaptureLog(t)
	did, cerr := st.MaybeCompact(context.Background(), se.ID, "gemma-12B", msgs, nil, guardSummary(), true)
	if cerr != nil || !did {
		t.Fatalf("无约束 ⇒ 照旧压: did=%v err=%v", did, cerr)
	}
	active := guardActiveIDs(t, st, se.ID)
	// ★ 2026-11-25：尾段已按 token 预算保（不再固定 20 条）⇒ 「零改动」的判据改为
	// **与当前策略算出的切点一致**（守卫不得额外吞掉或放过多余消息），不再钉死旧条数。
	_, wantSum := compactMiddleSegment(msgs, CompactTailTokens("gemma-12B"))
	if len(wantSum) == 0 {
		t.Fatal("夹具应在当前策略下可压（否则本用例测不到东西）")
	}
	wantActive := len(msgs) - len(wantSum) + 1 // 保留段 + 1 条摘要
	if len(active) != wantActive {
		t.Fatalf("无约束时压缩覆盖范围应与策略切点一致：活动 %d 条，期望 %d 条（压 %d 条）",
			len(active), wantActive, len(wantSum))
	}
	// 首段 3 条与最后一条必在活动面
	for _, idx := range []int{0, 1, 2, len(ids) - 1} {
		if _, ok := active[ids[idx]]; !ok {
			t.Fatalf("保护段消息 #%d 不该被归档", ids[idx])
		}
	}
	// 策略判定的中段必须全部归档（守卫既不许多压也不许少压）
	inSum := map[int64]bool{}
	for _, id := range wantSum {
		inSum[id] = true
	}
	for i, id := range ids {
		_, alive := active[id]
		if inSum[id] && alive {
			t.Fatalf("策略中段消息 #%d（索引 %d）应被归档，却还在活动面", id, i)
		}
		if !inSum[id] && i >= CompactProtectFirstN && !alive && !isLastIdx(i, len(ids)) {
			t.Fatalf("保留段消息 #%d（索引 %d）被多压了（守卫不该改变范围）", id, i)
		}
	}
	if strings.Contains(buf.String(), "🔒 压缩保留约束") {
		t.Fatalf("无约束时不该出现守卫日志：\n%s", buf.String())
	}
}

// ③ 故意让压缩吃掉一条（保护失效）⇒ 不落盘 + 报错
func TestCompactGuardRollsBackOnConstraintLoss(t *testing.T) {
	st := newGuardStore(t)
	se, err := st.CreateSession("gemma-12B", "desktop", "", "约束守卫③")
	if err != nil {
		t.Fatal(err)
	}
	const text = "必须用中文回复，禁止使用英文"
	long := strings.Repeat("测", 300)
	var ids []int64
	for i := 0; i < 40; i++ {
		content := fmt.Sprintf("第%d轮：%s", i, long)
		if i == 8 {
			content = "要求：" + text + "。" + long
		}
		ids = append(ids, guardAdd(t, st, se.ID, ssRoleFor(i), content, "", "", i))
	}
	msgs := compactActive(t, st, se.ID)

	// 模拟保护失效：守卫一条都不跳过（压缩就会吃掉那条约束）。
	orig := compactConstraintGuardFn
	compactConstraintGuardFn = func(string, []*Message) (map[int64]bool, int) { return nil, 0 }
	t.Cleanup(func() { compactConstraintGuardFn = orig })

	buf := guardCaptureLog(t)
	did, cerr := st.MaybeCompact(context.Background(), se.ID, "gemma-12B", msgs, nil, guardSummary(), true)
	if cerr == nil {
		t.Fatalf("约束被吃掉时必须报错（rc≠0）；did=%v", did)
	}
	if did {
		t.Fatalf("回滚后 did 必须为 false（本次压缩不算完成）")
	}
	if !strings.Contains(cerr.Error(), "回滚") {
		t.Fatalf("错误应点名回滚：%v", cerr)
	}
	// 不落盘：全部消息仍是活动态、没有摘要、没有 journal
	active := guardActiveIDs(t, st, se.ID)
	if len(active) != 40 {
		t.Fatalf("回滚后应恢复全部 40 条活动消息，实得 %d", len(active))
	}
	for _, id := range ids {
		if _, ok := active[id]; !ok {
			t.Fatalf("消息 #%d 未被回滚恢复", id)
		}
	}
	if sum := guardFindSummary(t, st, se.ID); sum != nil {
		t.Fatalf("回滚后不该留下摘要：%+v", sum)
	}
	if _, statErr := os.Stat(compactJournalFile()); statErr == nil {
		t.Fatalf("回滚后不该落 compact_journal")
	}
	out := buf.String()
	for _, want := range []string{"压缩后约束校验不等", "回滚本次压缩"} {
		if !strings.Contains(out, want) {
			t.Fatalf("日志缺 %q：\n%s", want, out)
		}
	}
}

// ④ 约束标记在工具轮 / 思考段也不被折
func TestCompactGuardProtectsToolAndReasoning(t *testing.T) {
	st := newGuardStore(t)
	se, err := st.CreateSession("gemma-12B", "desktop", "", "约束守卫④")
	if err != nil {
		t.Fatal(err)
	}
	const toolConstraint = "工具轮日志里必须保留令牌轮换记录"
	const thinkConstraint = "禁止在思考段删除约束提醒"
	if !RegisterConstraint(se.ID, NewConstraint(toolConstraint, 0, true, injectWhereHistory)) {
		t.Fatal("登记工具轮约束失败")
	}
	if !RegisterConstraint(se.ID, NewConstraint(thinkConstraint, 0, true, injectWhereHistory)) {
		t.Fatal("登记思考段约束失败")
	}
	long := strings.Repeat("测", 300)
	var ids []int64
	for i := 0; i < 40; i++ {
		content := fmt.Sprintf("第%d轮：%s", i, long)
		reasoning, tool := "", ""
		switch i {
		case 10:
			// 工具轮：>200 字才会被剪 ⇒ 若没被保护，Pruned 会被写占位符
			content = toolConstraint + "。" + long
			tool = "exec"
		case 14:
			// 思考段：约束只出现在 reasoning 里
			reasoning = "推理：" + thinkConstraint + "。" + long
		}
		ids = append(ids, guardAdd(t, st, se.ID, ssRoleFor(i), content, reasoning, tool, i))
	}
	msgs := compactActive(t, st, se.ID)

	buf := guardCaptureLog(t)
	did, cerr := st.MaybeCompact(context.Background(), se.ID, "gemma-12B", msgs, nil, guardSummary(), true)
	if cerr != nil || !did {
		t.Fatalf("工具轮/思考段约束保住 ⇒ 应正常压完: did=%v err=%v", did, cerr)
	}
	active := guardActiveIDs(t, st, se.ID)
	toolMsg, ok := active[ids[10]]
	if !ok {
		t.Fatalf("承载约束的工具轮消息被归档了")
	}
	if toolMsg.Pruned != "" {
		t.Fatalf("工具轮约束消息被剪（pruned=%q）", toolMsg.Pruned)
	}
	thinkMsg, ok := active[ids[14]]
	if !ok {
		t.Fatalf("思考段约束消息被归档了")
	}
	if !strings.Contains(thinkMsg.Reasoning, thinkConstraint) {
		t.Fatalf("思考段约束被改：%q", thinkMsg.Reasoning)
	}
	if !strings.Contains(buf.String(), "🔒 压缩保留约束 2 条") {
		t.Fatalf("应报保护 2 条约束：\n%s", buf.String())
	}
}
