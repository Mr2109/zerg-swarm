// chat_compact_v2_test.go — 丙批 §4.2 压缩单一入口单测（2026-09-10）
// 覆盖: 阈值边界（不足不压/到达触发）/ LLMLingua-2 优先与失败回退 /
//       冷却 60→300→900 递增与冷却内不重试 / force 旁路一次 / 3 次硬熔断后不再尝试 /
//       journal 落盘字段正确 / 摘要尾部召回指针文本正确 / 上下文超限错误识别。
// 状态文件隔离: ZERG_STATE_DIR 指向 t.TempDir()；库文件由 newTestStore 隔离。

package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// newCompactStore — 隔离的状态目录 + 隔离的对话库
func newCompactStore(t *testing.T) (*ChatStore, string) {
	t.Helper()
	stateDir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", stateDir)
	return newTestStore(t), stateDir
}

// useCompactClock — 接管冷却时钟（返回可推进的当前时间指针）
func useCompactClock(t *testing.T, start time.Time) *time.Time {
	t.Helper()
	orig := compactNow
	cur := start
	compactNow = func() time.Time { return cur }
	t.Cleanup(func() { compactNow = orig })
	return &cur
}

// compactSeed — 批量插 n 条同内容消息（时间戳递增——保证顺序确定），返回消息 id
func compactSeed(t *testing.T, st *ChatStore, sid string, n int, content string) []int64 {
	t.Helper()
	ids := make([]int64, 0, n)
	for i := 0; i < n; i++ {
		id, err := st.AddMessage(&Message{
			SessionID: sid, Role: ssRoleFor(i), Content: content, Active: true,
			Timestamp: 1757500000.0 + float64(i),
		})
		if err != nil {
			t.Fatalf("插消息失败: %v", err)
		}
		ids = append(ids, id)
	}
	return ids
}

// compactActive — 取活动消息（MaybeCompact 的真实入参形态）
func compactActive(t *testing.T, st *ChatStore, sid string) []*Message {
	t.Helper()
	msgs, err := st.GetActiveMessages(sid)
	if err != nil {
		t.Fatalf("取活动消息失败: %v", err)
	}
	return msgs
}

// compactFindSummary — 找会话里的摘要消息（【历史摘要】开头）
func compactFindSummary(t *testing.T, st *ChatStore, sid string) *Message {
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

// readCompactJournal — 读 journal 全部记录
func readCompactJournal(t *testing.T, stateDir string) []compactJournalRecord {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(stateDir, "compact_journal.jsonl"))
	if err != nil {
		t.Fatalf("读 journal 失败: %v", err)
	}
	var out []compactJournalRecord
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var r compactJournalRecord
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("journal 行解析失败: %v (%s)", err, line)
		}
		out = append(out, r)
	}
	return out
}

// approxEq — 浮点近似比较（冷却到期时间）
func approxEq(a, b float64) bool {
	d := a - b
	if d < 0 {
		d = -d
	}
	return d < 0.01
}

// ── 阈值 ─────────────────────────────────────────────────────────────

// TestCompactThresholdBoundary — 不足不压（条数 < 极低拦截线 6 / token 未达阈值 均不压）
func TestCompactThresholdBoundary(t *testing.T) {
	st, _ := newCompactStore(t)
	se, err := st.CreateSession("gemma-12B", "desktop", "", "阈值边界会话")
	if err != nil {
		t.Fatal(err)
	}
	longCN := strings.Repeat("测", 300) // ≈428 token/条

	// 情形 A: 条数低于极低拦截线（5 条——token 虽超阈值也不压；GAP-20261018-02 后的口径：
	// 拦截线从 30 降到 6，只防「刚开局就压」，6 条以上一律交给 token 判）
	compactSeed(t, st, se.ID, 5, longCN)
	sumCalls := 0
	did, err := st.MaybeCompact(context.Background(), se.ID, "gemma-12B", compactActive(t, st, se.ID),
		nil, func(context.Context, []map[string]any) (string, error) { sumCalls++; return "摘要", nil }, false)
	if err != nil || did {
		t.Fatalf("条数低于极低拦截线不应压缩: did=%v err=%v", did, err)
	}
	if sumCalls != 0 {
		t.Fatalf("条数不足不应调用摘要函数（实调 %d 次）", sumCalls)
	}
	if f := compactGetFail(se.ID); f != nil {
		t.Fatalf("未压缩不应产生冷却态: %+v", f)
	}

	// 情形 B: 消息数够但 token 未达阈值（30 条极短消息）
	se2, _ := st.CreateSession("gemma-12B", "desktop", "", "低 token 会话")
	compactSeed(t, st, se2.ID, 30, "hi")
	did2, err2 := st.MaybeCompact(context.Background(), se2.ID, "gemma-12B", compactActive(t, st, se2.ID),
		nil, func(context.Context, []map[string]any) (string, error) { sumCalls++; return "摘要", nil }, false)
	if err2 != nil || did2 {
		t.Fatalf("token 未达阈值不应压缩: did=%v err=%v", did2, err2)
	}
	if sumCalls != 0 {
		t.Fatalf("token 未达阈值不应调用摘要函数（实调 %d 次）", sumCalls)
	}
	t.Logf("✓ 阈值边界: 条数不足(5，< 极低拦截线 %d) 与 token 不足(30×hi) 均不压缩", CompactHardMinMessages)
}

// TestCompactThresholdTrigger — 消息数 ≥30 且 token 超阈值 → 触发压缩
func TestCompactThresholdTrigger(t *testing.T) {
	st, _ := newCompactStore(t)
	se, err := st.CreateSession("gemma-12B", "desktop", "", "达阈值会话")
	if err != nil {
		t.Fatal(err)
	}
	compactSeed(t, st, se.ID, 30, strings.Repeat("测", 300))
	msgsPre := compactActive(t, st, se.ID)
	_, wantMid := compactMiddleSegment(msgsPre, CompactTailTokens("gemma-12B"))
	sumCalls := 0
	did, err := st.MaybeCompact(context.Background(), se.ID, "gemma-12B", msgsPre,
		nil, func(context.Context, []map[string]any) (string, error) { sumCalls++; return "达阈值摘要", nil }, false)
	if err != nil || !did {
		t.Fatalf("达阈值应触发压缩: did=%v err=%v", did, err)
	}
	if sumCalls != 1 {
		t.Fatalf("应恰好调用摘要函数 1 次（实 %d）", sumCalls)
	}
	if compactFindSummary(t, st, se.ID) == nil {
		t.Fatalf("压缩后应存在摘要消息")
	}
	// ★ 2026-11-25：尾段按 token 预算保 ⇒ 被压条数由策略决定，不写死 7
	active := compactActive(t, st, se.ID)
	if len(wantMid) == 0 {
		t.Fatal("夹具应在当前策略下可压")
	}
	if len(active) != 30-len(wantMid)+1 {
		t.Fatalf("压缩后活动消息数应为 %d（30 − 压 %d + 1），实得 %d", 30-len(wantMid)+1, len(wantMid), len(active))
	}
	t.Logf("✓ 阈值到达: 30 条超阈值 → 压缩中间段 7 条，活动窗口 %d 条", len(active))
}

// ── 算法选路 ─────────────────────────────────────────────────────────

// TestCompactLinguaPriority — LLMLingua-2 可用 → 优先，摘要函数不被调用
func TestCompactLinguaPriority(t *testing.T) {
	st, _ := newCompactStore(t)
	se, err := st.CreateSession("gemma-12B", "desktop", "", "LLMLingua 优先会话")
	if err != nil {
		t.Fatal(err)
	}
	compactSeed(t, st, se.ID, 30, strings.Repeat("测", 300))

	linguaCalls, sumCalls := 0, 0
	lingua := func(_ context.Context, text string) (string, error) {
		linguaCalls++
		if !strings.Contains(text, "测") {
			return "", errors.New("输入文本异常")
		}
		return "LLMLingua 删除式摘要正文", nil
	}
	sum := func(context.Context, []map[string]any) (string, error) { sumCalls++; return "不应被调用", nil }

	did, err := st.MaybeCompact(context.Background(), se.ID, "gemma-12B", compactActive(t, st, se.ID), lingua, sum, false)
	if err != nil || !did {
		t.Fatalf("LLMLingua 可用应压缩成功: did=%v err=%v", did, err)
	}
	if linguaCalls != 1 {
		t.Fatalf("LLMLingua 应被调用 1 次（实 %d）", linguaCalls)
	}
	if sumCalls != 0 {
		t.Fatalf("LLMLingua 成功时摘要函数不应被调用（实 %d 次）", sumCalls)
	}
	if s := compactFindSummary(t, st, se.ID); s == nil || !strings.Contains(s.Content, "LLMLingua 删除式摘要正文") {
		t.Fatalf("摘要应来自 LLMLingua: %+v", s)
	}
	t.Logf("✓ 选路: LLMLingua-2 成功 → 摘要函数零调用")
}

// TestCompactLinguaFallbackToLLM — LLMLingua 失败/未加载/返回空 → 回退 LLM 摘要
func TestCompactLinguaFallbackToLLM(t *testing.T) {
	cases := []struct {
		name   string
		lingua CompactFn
	}{
		{"未加载(nil)", nil},
		{"调用报错", func(context.Context, string) (string, error) { return "", errors.New("onnx 未加载") }},
		{"返回空串", func(context.Context, string) (string, error) { return "   ", nil }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st, _ := newCompactStore(t)
			se, err := st.CreateSession("gemma-12B", "desktop", "", "回退会话-"+tc.name)
			if err != nil {
				t.Fatal(err)
			}
			compactSeed(t, st, se.ID, 30, strings.Repeat("测", 300))
			sumCalls := 0
			sum := func(_ context.Context, msgs []map[string]any) (string, error) {
				sumCalls++
				// ★ 2026-11-25：中间段条数由 token 尾段预算决定 ⇒ 不写死 7；
				// 这里只守「确实压了一部分」（非空且少于全量）。
				if len(msgs) == 0 || len(msgs) >= 30 {
					return "", fmt.Errorf("摘要输入应是被压中段（非空且 <30），实得 %d", len(msgs))
				}
				return "LLM 结构化摘要正文", nil
			}
			did, err := st.MaybeCompact(context.Background(), se.ID, "gemma-12B", compactActive(t, st, se.ID), tc.lingua, sum, false)
			if err != nil || !did {
				t.Fatalf("回退应压缩成功: did=%v err=%v", did, err)
			}
			if sumCalls != 1 {
				t.Fatalf("回退应调用摘要函数 1 次（实 %d）", sumCalls)
			}
			if s := compactFindSummary(t, st, se.ID); s == nil || !strings.Contains(s.Content, "LLM 结构化摘要正文") {
				t.Fatalf("摘要应来自 LLM 回退: %+v", s)
			}
		})
	}
	t.Logf("✓ 回退: nil/报错/空串 三种情形均回退 LLM 摘要成功")
}

// ── 冷却 ─────────────────────────────────────────────────────────────

// TestCompactCooldownEscalation — 连续失败冷却 60→300→900 递增，冷却内不重试
func TestCompactCooldownEscalation(t *testing.T) {
	compactJitterRand = func() float64 { return 1 } // 钉住抖动（=base）——本用例断言精确冷却时长
	t.Cleanup(func() { compactJitterRand = rand.Float64 })
	st, _ := newCompactStore(t)
	se, err := st.CreateSession("gemma-12B", "desktop", "", "冷却递增会话")
	if err != nil {
		t.Fatal(err)
	}
	compactSeed(t, st, se.ID, 30, strings.Repeat("测", 300))

	t0 := time.Unix(1_800_000_000, 0)
	cur := useCompactClock(t, t0)

	sumCalls := 0
	failSum := func(context.Context, []map[string]any) (string, error) {
		sumCalls++
		return "", errors.New("摘要模型 500")
	}
	call := func(force bool) (bool, error) {
		return st.MaybeCompact(context.Background(), se.ID, "gemma-12B", compactActive(t, st, se.ID), nil, failSum, force)
	}

	// 第 1 次失败 → 冷却 60s
	did, err := call(false)
	if did || err == nil {
		t.Fatalf("第 1 次应失败: did=%v err=%v", did, err)
	}
	if f := compactGetFail(se.ID); f == nil || f.Streak != 1 || !approxEq(f.Until, float64(t0.Unix())+60) {
		t.Fatalf("第 1 次失败态应为 streak=1/until=+60: %+v", f)
	}

	// 冷却内立即再试 → 不重试（摘要函数不再被调用）
	before := sumCalls
	did, err = call(false)
	if did || err != nil {
		t.Fatalf("冷却内应静默跳过: did=%v err=%v", did, err)
	}
	if sumCalls != before {
		t.Fatalf("冷却内不应重试（摘要调用 %d→%d）", before, sumCalls)
	}

	// 冷却到期（+61s）→ 第 2 次失败 → 冷却 300s
	*cur = cur.Add(61 * time.Second)
	if did, err = call(false); did || err == nil {
		t.Fatalf("冷却到期后第 2 次应失败: did=%v err=%v", did, err)
	}
	if f := compactGetFail(se.ID); f == nil || f.Streak != 2 || !approxEq(f.Until, float64(cur.Unix())+300) {
		t.Fatalf("第 2 次失败态应为 streak=2/until=+300: %+v", f)
	}

	// 到期（+301s）→ 第 3 次失败 → 冷却 900s + 硬熔断
	*cur = cur.Add(301 * time.Second)
	if did, err = call(false); did || err == nil {
		t.Fatalf("冷却到期后第 3 次应失败: did=%v err=%v", did, err)
	}
	f3 := compactGetFail(se.ID)
	if f3 == nil || f3.Streak != 3 || !f3.Disabled || !approxEq(f3.Until, float64(cur.Unix())+900) {
		t.Fatalf("第 3 次失败态应为 streak=3/disabled/until=+900: %+v", f3)
	}

	// 到期（+901s）→ 恢复可试（第 4 次失败——streak=4，冷却封顶 900）
	*cur = cur.Add(901 * time.Second)
	if did, err = call(false); did || err == nil {
		t.Fatalf("冷却到期后应恢复可试: did=%v err=%v", did, err)
	}
	if f := compactGetFail(se.ID); f == nil || f.Streak != 4 || !approxEq(f.Until, float64(cur.Unix())+900) {
		t.Fatalf("第 4 次失败态应为 streak=4/until=+900（封顶）: %+v", f)
	}
	t.Logf("✓ 冷却: 60→300→900 递增，冷却内零重试，到期恢复，streak=%d", compactGetFail(se.ID).Streak)
}

// TestCompactHardTrip — 连续 3 次失败硬熔断后不再尝试；手动重置可恢复
func TestCompactHardTrip(t *testing.T) {
	compactJitterRand = func() float64 { return 1 } // 钉住抖动（=base）——本用例断言精确冷却时长
	t.Cleanup(func() { compactJitterRand = rand.Float64 })
	st, _ := newCompactStore(t)
	se, err := st.CreateSession("gemma-12B", "desktop", "", "硬熔断会话")
	if err != nil {
		t.Fatal(err)
	}
	compactSeed(t, st, se.ID, 30, strings.Repeat("测", 300))

	t0 := time.Unix(1_800_000_000, 0)
	cur := useCompactClock(t, t0)
	sumCalls := 0
	failSum := func(context.Context, []map[string]any) (string, error) {
		sumCalls++
		return "", errors.New("摘要模型 429")
	}
	call := func(force bool) (bool, error) {
		return st.MaybeCompact(context.Background(), se.ID, "gemma-12B", compactActive(t, st, se.ID), nil, failSum, force)
	}

	// 累计 3 次失败（每次跨过冷却）→ 硬熔断
	for i := 0; i < 3; i++ {
		if _, err := call(false); err == nil {
			t.Fatalf("第 %d 次应失败", i+1)
		}
		*cur = cur.Add(time.Duration(compactCooldownFor(i+1)) + time.Second)
	}
	// 回到第 3 次失败冷却窗口内（未到期）验证硬熔断
	*cur = cur.Add(-30 * time.Second)
	if f := compactGetFail(se.ID); f == nil || !f.Disabled || f.Streak != 3 {
		t.Fatalf("应为硬熔断态: %+v", f)
	}
	// 熔断期间（未到期）不再尝试
	before := sumCalls
	if did, err := call(false); did || err != nil {
		t.Fatalf("硬熔断期间应静默跳过: did=%v err=%v", did, err)
	}
	if sumCalls != before {
		t.Fatalf("硬熔断期间不应尝试（摘要调用 %d→%d）", before, sumCalls)
	}

	// 手动重置 → 失败态清空 → 可再试
	ResetCompactSession(se.ID)
	if f := compactGetFail(se.ID); f != nil {
		t.Fatalf("手动重置后应无失败态: %+v", f)
	}
	if _, err := call(false); err == nil {
		t.Fatalf("重置后应可再次尝试（此摘要桩必然失败）")
	}
	t.Logf("✓ 硬熔断: 3 次失败停用（期间零尝试）→ 手动重置恢复尝试")
}

// TestCompactForceBypass — force 旁路一次（无视冷却与硬熔断），成功后失败态清零
func TestCompactForceBypass(t *testing.T) {
	st, _ := newCompactStore(t)
	se, err := st.CreateSession("gemma-12B", "desktop", "", "force 旁路会话")
	if err != nil {
		t.Fatal(err)
	}
	compactSeed(t, st, se.ID, 30, strings.Repeat("测", 300))

	t0 := time.Unix(1_800_000_000, 0)
	useCompactClock(t, t0)

	failing := true
	sumCalls := 0
	sum := func(context.Context, []map[string]any) (string, error) {
		sumCalls++
		if failing {
			return "", errors.New("摘要模型 500")
		}
		return "手动触发摘要正文", nil
	}
	call := func(force bool) (bool, error) {
		return st.MaybeCompact(context.Background(), se.ID, "gemma-12B", compactActive(t, st, se.ID), nil, sum, force)
	}

	// 制造一次失败 → 进入 60s 冷却
	if did, err := call(false); did || err == nil {
		t.Fatalf("首次应失败: did=%v err=%v", did, err)
	}
	// 冷却内普通调用 → 跳过
	before := sumCalls
	if did, err := call(false); did || err != nil {
		t.Fatalf("冷却内普通调用应跳过: did=%v err=%v", did, err)
	}
	if sumCalls != before {
		t.Fatalf("冷却内普通调用不应尝试")
	}
	// force=true 旁路（摘要现可成功）→ 压缩成功且失败态清零
	failing = false
	did, err := call(true)
	if err != nil || !did {
		t.Fatalf("force 应旁路冷却并成功: did=%v err=%v", did, err)
	}
	if f := compactGetFail(se.ID); f != nil {
		t.Fatalf("成功后失败态应清零: %+v", f)
	}
	if s := compactFindSummary(t, st, se.ID); s == nil || !strings.Contains(s.Content, "手动触发摘要正文") {
		t.Fatalf("force 触发的摘要应落盘: %+v", s)
	}
	t.Logf("✓ force: 冷却内旁路一次成功，失败态清零")
}

// ── 召回指针 / journal ───────────────────────────────────────────────

// TestCompactJournalAndPointer — journal 落盘字段正确 + 摘要尾部召回指针文本正确
func TestCompactJournalAndPointer(t *testing.T) {
	st, stateDir := newCompactStore(t)
	se, err := st.CreateSession("gemma-12B", "desktop", "", "召回指针会话")
	if err != nil {
		t.Fatal(err)
	}
	ids := compactSeed(t, st, se.ID, 30, strings.Repeat("测", 300))

	t0 := time.Unix(1_800_000_000, 0)
	useCompactClock(t, t0)

	msgsPreJ := compactActive(t, st, se.ID) // 压前快照（压后中段已归档，算不出来）
	did, err := st.MaybeCompact(context.Background(), se.ID, "gemma-12B", msgsPreJ,
		nil, func(context.Context, []map[string]any) (string, error) { return "召回指针摘要正文", nil }, false)
	if err != nil || !did {
		t.Fatalf("压缩应成功: did=%v err=%v", did, err)
	}

	// ★ 2026-11-25：中段切点由 token 尾段预算决定 ⇒ 用策略算出应有的 from/to，不按固定 20 条推。
	var wantFrom, wantTo int64
	if mid, _ := compactMiddleSegment(msgsPreJ, CompactTailTokens("gemma-12B")); len(mid) > 0 {
		wantFrom, wantTo = mid[0].ID, mid[len(mid)-1].ID
		// 首段之后第一条必是中段起点（保护段不许被压）
		if wantFrom != ids[CompactProtectFirstN] {
			t.Fatalf("中段起点 %d 应为首段之后第一条 %d", wantFrom, ids[CompactProtectFirstN])
		}
	}

	// 摘要尾部指针
	sumMsg := compactFindSummary(t, st, se.ID)
	if sumMsg == nil {
		t.Fatalf("应有摘要消息")
	}
	wantPtr := fmt.Sprintf("(可搜回:session_search(session_id=%s, around_id=%d))", se.ID, wantFrom)
	if !strings.HasPrefix(sumMsg.Content, "【历史摘要】") {
		t.Fatalf("摘要应带【历史摘要】前缀: %s", sumMsg.Content)
	}
	if !strings.HasSuffix(strings.TrimSpace(sumMsg.Content), wantPtr) {
		t.Fatalf("摘要尾部指针不正确\nwant 后缀: %s\n实得: %s", wantPtr, sumMsg.Content)
	}
	if !strings.Contains(sumMsg.Content, "召回指针摘要正文") {
		t.Fatalf("摘要正文缺失: %s", sumMsg.Content)
	}

	// journal 字段
	recs := readCompactJournal(t, stateDir)
	if len(recs) != 1 {
		t.Fatalf("journal 应有 1 条记录（实 %d）", len(recs))
	}
	r := recs[0]
	if r.SessionID != se.ID {
		t.Fatalf("journal session_id 错误: %s ≠ %s", r.SessionID, se.ID)
	}
	if r.FromID != wantFrom || r.ToID != wantTo {
		t.Fatalf("journal from_id/to_id 错误: got %d..%d want %d..%d", r.FromID, r.ToID, wantFrom, wantTo)
	}
	if r.SummaryID != sumMsg.ID {
		t.Fatalf("journal summary_id 应指向摘要消息: got %d want %d", r.SummaryID, sumMsg.ID)
	}
	if !approxEq(r.At, float64(t0.Unix())) {
		t.Fatalf("journal at 错误: %f ≠ %d", r.At, t0.Unix())
	}

	// 软归档语义: 被压缩消息 active=0/compacted=1（可搜回）
	all, _ := st.ListMessages(se.ID)
	archived := 0
	for _, m := range all {
		if m.ID >= wantFrom && m.ID <= wantTo {
			if m.Active || !m.Compacted {
				t.Fatalf("被压缩消息应 active=0/compacted=1: id=%d active=%v compacted=%v", m.ID, m.Active, m.Compacted)
			}
			archived++
		}
	}
	if archived != int(wantTo-wantFrom+1) {
		t.Fatalf("软归档条数错误: %d", archived)
	}

	// session_search 可用指针读回该段（集成验证——指针语义）
	out, err := SessionSearchExecute(map[string]any{"session_id": se.ID, "around_id": float64(wantFrom)}, st)
	if err != nil {
		t.Fatalf("session_search 读回失败: %v", err)
	}
	if ids := ssExtractIDs(out); len(ids) == 0 || ids[0] > wantFrom {
		t.Fatalf("指针 around_id=%d 应能读回该段: %s", wantFrom, out)
	}
	t.Logf("✓ journal+指针: from=%d to=%d summary=#%d at=%d；指针可经 session_search 读回",
		r.FromID, r.ToID, r.SummaryID, t0.Unix())
}

// TestCompactContextLimitErrorDetect — provider 上下文超限错误识别（供调用方决定 force）
func TestCompactContextLimitErrorDetect(t *testing.T) {
	hits := []error{
		errors.New("This model's maximum context length is 8192 tokens"),
		errors.New("context_length_exceeded"),
		errors.New("请求超过上下文窗口上限"),
	}
	for _, e := range hits {
		if !IsContextLimitError(e) {
			t.Fatalf("应识别为上下文超限: %v", e)
		}
	}
	if IsContextLimitError(errors.New("connection refused")) || IsContextLimitError(nil) {
		t.Fatalf("普通错误/空错误不应识别为上下文超限")
	}
	t.Logf("✓ 上下文超限识别: 3 命中 / 2 未命中")
}

// TestCompactCooldownFullJitter — 冷却含 full jitter：random(0, base)，且 base 随失败次数递增
func TestCompactCooldownFullJitter(t *testing.T) {
	defer func() { compactJitterRand = rand.Float64 }()
	// 抖动因子 0.5 → 冷却 = base/2
	compactJitterRand = func() float64 { return 0.5 }
	if got := compactCooldownFor(1); got != 30*time.Second {
		t.Fatalf("streak=1 抖动 0.5 → 期望 30s(60×0.5)，实际 %v", got)
	}
	if got := compactCooldownFor(2); got != 150*time.Second {
		t.Fatalf("streak=2 抖动 0.5 → 期望 150s(300×0.5)，实际 %v", got)
	}
	// 抖动因子 0 → 冷却为 0（full jitter 允许立即重试）；因子 1 → 等于 base
	compactJitterRand = func() float64 { return 0 }
	if got := compactCooldownFor(3); got != 0 {
		t.Fatalf("抖动 0 → 期望 0s，实际 %v", got)
	}
	compactJitterRand = func() float64 { return 1 }
	if got := compactCooldownFor(3); got != 900*time.Second {
		t.Fatalf("抖动 1 → 期望 900s（上限不变），实际 %v", got)
	}
	t.Log("✓ full jitter：随机(0,base) 生效；base 分级 60/300/900s 不变")
}

// ── GAP-20261018-02：条数只防频繁压，✗ 不当「token 已超也不压」的一票否决 ──────────

// TestCompactByTokens_Under30MessagesStillCompacts — 验收②：
//
//	20 条（< 30）但估算 token 已超阈值 ⇒ 触发（旧判据在这里 return false）
//	26 条（< 30 · 有中间段）        ⇒ 真压出摘要（端到端）
//	5 条小消息                      ⇒ 不压（极低拦截线：防首轮就压）
func TestCompactByTokens_Under30MessagesStillCompacts(t *testing.T) {
	longCN := strings.Repeat("测", 300) // estimateTokens（= compress.EstimateTokens，1 token/字）⇒ 300 token/条；旧 0.7 字/token 口径为 428
	small := func(n int) []Message {
		out := make([]Message, n)
		for i := range out {
			out[i] = Message{ID: int64(i + 1), Role: "user", Content: longCN, Active: true}
		}
		return out
	}

	// ① 触发面：20 条 < 30 —— 先现读 token 总量，确认它真超了阈值（不然本格测的是空气）
	msgs20 := small(20)
	total := 0
	for _, m := range msgs20 {
		total += compactMessageTokens(m)
	}
	trig := CompactTriggerTokens("gemma-12B")
	if total <= trig {
		t.Fatalf("夹具有问题：20 条合计 %d token 未超阈值 %d", total, trig)
	}
	if !ShouldCompact(msgs20, "gemma-12B") {
		t.Fatalf("20 条（< %d）但 %d token > 阈值 %d ⇒ 必须触发压缩", CompactMinMessages, total, trig)
	}
	t.Logf("✓ 触发面: 20 条（< %d）· %d token > %d ⇒ ShouldCompact=true", CompactMinMessages, total, trig)

	// ② 端到端：26 条 < 30，中间段 = 26−3−20 = 3 条 ⇒ 真压（摘要落库 + 首 3 尾 20 保留）
	st, _ := newCompactStore(t)
	se, err := st.CreateSession("gemma-12B", "desktop", "", "少于30条也要压")
	if err != nil {
		t.Fatal(err)
	}
	compactSeed(t, st, se.ID, 26, longCN)
	msgs26 := compactActive(t, st, se.ID) // 压前快照：供后面按策略算被压条数
	sumCalls := 0
	did, err := st.MaybeCompact(context.Background(), se.ID, "gemma-12B", msgs26,
		nil, func(context.Context, []map[string]any) (string, error) { sumCalls++; return "少于30条摘要", nil }, false)
	if err != nil || !did {
		t.Fatalf("26 条（< %d）超阈值应触发压缩: did=%v err=%v", CompactMinMessages, did, err)
	}
	if sumCalls != 1 {
		t.Fatalf("应恰好调用摘要函数 1 次（实 %d）", sumCalls)
	}
	if compactFindSummary(t, st, se.ID) == nil {
		t.Fatal("压缩后应存在摘要消息（摘要区在）")
	}
	// ★ 2026-11-25：活动数 = 总条数 − 被压条数 + 1（被压条数由 token 尾段预算决定，不写死）
	_, wantSum := compactMiddleSegment(msgs26, CompactTailTokens("gemma-12B"))
	if len(wantSum) == 0 {
		t.Fatal("夹具应在当前策略下可压")
	}
	if active := compactActive(t, st, se.ID); len(active) != 26-len(wantSum)+1 {
		t.Fatalf("压缩后活动消息数应为 %d（26 − 压 %d + 1），实得 %d", 26-len(wantSum)+1, len(wantSum), len(active))
	}
	t.Logf("✓ 端到端: 26 条 ⇒ 压中间 3 条 + 摘要 1 条 ⇒ 活动 24 条（首 %d + 尾 %d + 摘要）",
		CompactProtectFirstN, CompactProtectLastN)

	// ③ 对照：5 条小消息 ⇒ 不压（低于极低拦截线；且 token 也远不够）
	small5 := make([]Message, 5)
	for i := range small5 {
		small5[i] = Message{ID: int64(i + 1), Role: "user", Content: "hi", Active: true}
	}
	if ShouldCompact(small5, "gemma-12B") {
		t.Fatal("5 条小消息不应触发压缩（防首轮就压）")
	}
	t.Logf("✓ 对照: 5 条小消息（< %d）⇒ ShouldCompact=false", CompactHardMinMessages)
}

// ── GAP-20261018-03：压缩阈值扣掉实际固定开销（✗ 不硬编码 16K）────────────────

// overheadASCII — 造一个恰好 tokens 个 token 的 ASCII 串（本包 estimateTokens: ascii/4）。
func overheadASCII(tokens int) string {
	if tokens <= 0 {
		return ""
	}
	return strings.Repeat("x", tokens*4) // ascii/4 = tokens
}

// overheadMsgs — 造 n 条消息，合计约 tokensPerMsg×n token（ASCII 口径：4 字节/token）。
func overheadMsgs(n, tokensPerMsg int) []Message {
	body := overheadASCII(tokensPerMsg)
	out := make([]Message, n)
	for i := range out {
		out[i] = Message{ID: int64(i + 1), Role: "user", Content: body, Active: true}
	}
	return out
}

// wantThreshold — 测试侧**独立复算**新公式（✗ 调被测函数自证）：
//
//	avail = ctx − system − tools − out − margin；threshold = avail × 0.5，夹 [MinWindow, avail]
func wantThreshold(ctx, sys, tools int) int {
	avail := ctx - sys - tools - compactOutputReserve(ctx) - CompactSafetyMarginTokens
	if avail < CompactFixedOverheadFloor {
		avail = CompactFixedOverheadFloor
	}
	th := int(float64(avail) * CompactThresholdRatio)
	if th < CompactMinWindow {
		th = CompactMinWindow
	}
	if th > avail {
		th = avail
	}
	return th
}

// TestCompactTriggerTokensOverhead — 动态扣减：四个量都进算式。
func TestCompactTriggerTokensOverhead(t *testing.T) {
	tools := estimateTokens(CompactFixedOverheadToolsJSON())

	// ① 不传固定开销 ⇒ 降级路径（system 保守下限 + 工具面反查），且必小于旧口径 ctx×0.5
	got := CompactTriggerTokens("gemma-12B")
	if want := wantThreshold(8192, CompactUnknownSystemFloor, tools); got != want {
		t.Fatalf("空参数阈值 %d ≠ 降级公式 %d（sys=%d tools=%d）", got, want, CompactUnknownSystemFloor, tools)
	}
	if old := 8192 / 2; got >= old {
		t.Fatalf("新阈值 %d 应小于旧口径 %d（否则本单白改）", got, old)
	}
	if CompactTriggerTokensWithOverhead("gemma-12B", "", "") != got {
		t.Fatal("显式传空应与不带参同一口径（都是降级路径）")
	}
	// ② system 6000 ⇒ 8K 窗口扣完触底 ⇒ MinWindow
	if got := CompactTriggerTokensWithOverhead("gemma-12B", overheadASCII(6000), ""); got != CompactMinWindow {
		t.Fatalf("system 6000 ⇒ 阈值应落到 MinWindow %d，实得 %d", CompactMinWindow, got)
	}
	// ③ 只给工具定义也走同一条扣减路
	if got := CompactTriggerTokensWithOverhead("gemma-12B", "", overheadASCII(6000)); got != CompactMinWindow {
		t.Fatalf("只有工具定义 6000 ⇒ 阈值也应落到 %d，实得 %d", CompactMinWindow, got)
	}
	// ④ 大窗模型：★ 2026-11-24 按部署注册表纠正 —— Qwen3.8-27B 的引擎是 `-c 262144`
	//   （~/agent/agent_models.yaml:48），旧值 32768 是过期部署残留。
	//   ⇒ 算式按 262144 复算：可用 = ctx − 固定 2000 − 输出预留 − 安全余量；阈值 = 可用 × 0.5（夹边界）。
	ctx, fixed, budget, threshold := CompactBudgetReadout("Qwen3.8-27B", overheadASCII(1000), overheadASCII(1000))
	if ctx != 262144 || fixed != 2000 {
		t.Fatalf("读数不符：ctx=%d fixed=%d", ctx, fixed)
	}
	if want := 262144 - 2000 - compactOutputReserve(262144) - CompactSafetyMarginTokens; budget != want {
		t.Fatalf("可用窗口 %d ≠ %d（ctx−fixed−out−余量）", budget, want)
	}
	if want := wantThreshold(262144, 1000, 1000); threshold != want {
		t.Fatalf("大窗模型阈值 %d ≠ %d", threshold, want)
	}
	t.Logf("✓ 四量：gemma %d（旧 %d）；Qwen ctx=%d fixed=%d avail=%d 阈值=%d",
		CompactTriggerTokens("gemma-12B"), 8192/2, ctx, fixed, budget, threshold)
}

// TestCompactBudgetOverheadFloor — 固定开销 ≥ ctx ⇒ 有效预算不为负，回落 2048。
func TestCompactBudgetOverheadFloor(t *testing.T) {
	ctx, fixed, budget, threshold := CompactBudgetReadout("gemma-12B", overheadASCII(32000), "")
	// 压缩·02：固定开销 = system + 工具定义（工具定义不再漏扣）
	tools := estimateTokens(CompactFixedOverheadToolsJSON())
	if fixed != 32000+tools {
		t.Fatalf("固定开销应为 32000(system)+%d(tools)，实得 %d", tools, fixed)
	}
	if budget < 0 || budget != CompactFixedOverheadFloor {
		t.Fatalf("有效预算必须非负且回落到 %d，实得 %d（ctx=%d）", CompactFixedOverheadFloor, budget, ctx)
	}
	if threshold != CompactMinWindow {
		t.Fatalf("触底后阈值应为 MinWindow %d（1024 → 抬到 2000），实得 %d", CompactMinWindow, threshold)
	}
	// 固定开销 > ctx 也绝不为负
	if _, _, b2, _ := CompactBudgetReadout("gemma-12B", overheadASCII(40000), ""); b2 != CompactFixedOverheadFloor {
		t.Fatalf("固定开销 40000 > ctx ⇒ 仍应回落 %d，实得 %d", CompactFixedOverheadFloor, b2)
	}
	t.Logf("✓ 下限保护：ctx=%d 固定开销=%d ⇒ 有效预算=%d（非负）· 阈值=%d", ctx, fixed, budget, threshold)
}

// TestShouldCompactWithOverhead — 判据接线两态：同一批消息，给不给 system 开销结论相反。
func TestShouldCompactWithOverhead(t *testing.T) {
	// ★ 2026-11-24：Qwen3.8-27B 的真实部署已是 `-c 262144`（~/agent/agent_models.yaml:48），
	//   下面这些用例要的是**32K 小窗**夹具 ⇒ 用 ctx 环境变量钉死，别指望模型常量是 32768。
	t.Setenv("ZERG_CHAT_CTX_TOKENS", "32768")
	const model = "Qwen3.8-27B"   // 32K 夹具（见上方说明）
	msgs := overheadMsgs(32, 250) // 32 条 × 250 = 8000 token（≥ 极低拦截线 6）

	base := CompactTriggerTokensWithOverhead(model, "", "")
	if base <= 8000 {
		t.Fatalf("夹具有问题：降级阈值 %d 已 ≤ 8000，测不出两态", base)
	}
	if ShouldCompact(msgs, model) {
		t.Fatalf("8000 token 未超降级阈值 %d ⇒ 不该压", base)
	}
	if ShouldCompactWithOverhead(msgs, model, "", "") {
		t.Fatal("显式空参数应与不带参同判（都按降级路径，不压）")
	}
	ptr := make([]*Message, len(msgs))
	for i := range msgs {
		m := msgs[i]
		ptr[i] = &m
	}
	if ShouldCompactPtrWithOverhead(ptr, model, "", "") != ShouldCompactPtr(ptr, model) {
		t.Fatal("指针版空参数应与切片版同判")
	}
	// 同一批消息 + system 20K ⇒ 可用窗口只剩 ~5.6K，阈值 ~2.8K ⇒ 8000 已超 ⇒ 压
	tight := CompactTriggerTokensWithOverhead(model, overheadASCII(20000), "")
	if tight >= 8000 {
		t.Fatalf("夹具有问题：system 20K 后阈值 %d 仍 ≥ 8000", tight)
	}
	if !ShouldCompactWithOverhead(msgs, model, overheadASCII(20000), "") {
		t.Fatal("system 20K 后阈值已降，8000 token 应触发压缩")
	}
	if !ShouldCompactPtrWithOverhead(ptr, model, overheadASCII(20000), "") {
		t.Fatal("指针版同样应触发压缩")
	}
	t.Logf("✓ 两态：8000 token / %s：降级阈值 %d ⇒ 不压；system 20K（阈值 %d）⇒ 压", model, base, tight)
}

// TestMaybeCompactWithFixedOverhead — 单一入口真正吃 WithFixedOverhead（含观测行四量）。
func TestMaybeCompactWithFixedOverhead(t *testing.T) {
	// ★ 2026-11-24：Qwen3.8-27B 的真实部署已是 `-c 262144`（~/agent/agent_models.yaml:48），
	//   下面这些用例要的是**32K 小窗**夹具 ⇒ 用 ctx 环境变量钉死，别指望模型常量是 32768。
	t.Setenv("ZERG_CHAT_CTX_TOKENS", "32768")
	st, _ := newCompactStore(t)
	const model = "Qwen3.8-27B"
	se, err := st.CreateSession(model, "desktop", "", "固定开销会话")
	if err != nil {
		t.Fatal(err)
	}
	// 24 条 × 160 token = 3,840：低于降级阈值（~10.2K）⇒ 不压；
	// 高于「system 20K」阈值（~2.8K）⇒ 压。两态都能测到。
	longCN := strings.Repeat("测", 160) // 估算器 1 token/CJK 字 ⇒ 160 token/条
	ids := compactSeed(t, st, se.ID, 24, longCN)
	msgs := compactActive(t, st, se.ID)
	if len(msgs) != len(ids) {
		t.Fatalf("夹具消息数不符：%d ≠ %d", len(msgs), len(ids))
	}
	total := 0
	for _, m := range msgs {
		total += compactMessageTokens(*m)
	}
	if total > CompactTriggerTokens(model) {
		t.Fatalf("夹具有问题：%d token 已超降级阈值 %d", total, CompactTriggerTokens(model))
	}
	if tight := CompactTriggerTokensWithOverhead(model, overheadASCII(20000), ""); total <= tight {
		t.Fatalf("夹具有问题：%d token 未超「system 20K」阈值 %d，测不出压缩", total, tight)
	}

	var buf strings.Builder
	origOut, origFlags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	log.SetFlags(0)
	defer func() { log.SetOutput(origOut); log.SetFlags(origFlags) }()

	// ① 不传固定开销 ⇒ 按降级路径判：3000 < 阈值 ⇒ 不压（不静默按 0 也别乱压）
	did, err := st.MaybeCompact(context.Background(), se.ID, model, msgs,
		nil, func(context.Context, []map[string]any) (string, error) { return "不该被调用", nil }, false)
	if err != nil || did {
		t.Fatalf("不传开销时 3000 token 不应触发: did=%v err=%v", did, err)
	}
	buf.Reset()

	// ② 传 system 20K ⇒ 压，且打出 📐 行（ctx/system/tools/out/余量/可用 全在）
	did, err = st.MaybeCompact(context.Background(), se.ID, model, msgs,
		nil, func(context.Context, []map[string]any) (string, error) { return "扣开销摘要", nil }, false,
		WithFixedOverhead(overheadASCII(20000), ""))
	if err != nil || !did {
		t.Fatalf("扣固定开销后应触发压缩: did=%v err=%v", did, err)
	}
	line := buf.String()
	tools := estimateTokens(CompactFixedOverheadToolsJSON())
	avail := 32768 - 20000 - tools - compactOutputReserve(32768) - CompactSafetyMarginTokens
	th := wantThreshold(32768, 20000, tools)
	for _, want := range []string{
		fmt.Sprintf("📐 压缩阈 %d = 可用 %d × 0.5", th, avail),
		"ctx=32768", "system=20000", fmt.Sprintf("tools=%d", tools),
		fmt.Sprintf("out=%d", compactOutputReserve(32768)), "余量=1024",
	} {
		if !strings.Contains(line, want) {
			t.Fatalf("观测行缺 %q：\n%s", want, line)
		}
	}
	t.Logf("✓ 端到端：%d token ⇒ 扣 system 20K 后压；观测行：%s", total, strings.TrimSpace(line))
}

// TestMaybeCompactNoOverheadConservative — 压缩·02 ③：不传固定开销**也不按 0 算**。
// 解析不出 system ⇒ 保守下限 5,120 ⇒ 8K 模型可用窗口立即触底 ⇒ 阈值 2,000 ⇒ 3,000 token 必压。
func TestMaybeCompactNoOverheadConservative(t *testing.T) {
	st, _ := newCompactStore(t)
	se, err := st.CreateSession("gemma-12B", "desktop", "", "无固定开销会话")
	if err != nil {
		t.Fatal(err)
	}
	compactSeed(t, st, se.ID, 24, strings.Repeat("测", 88)) // 24 × 125 = 3,000 token
	msgs := compactActive(t, st, se.ID)

	var buf strings.Builder
	origOut, origFlags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	log.SetFlags(0)
	defer func() { log.SetOutput(origOut); log.SetFlags(origFlags) }()

	did, err := st.MaybeCompact(context.Background(), se.ID, "gemma-12B", msgs,
		nil, func(context.Context, []map[string]any) (string, error) { return "保守下限摘要", nil }, false)
	if err != nil || !did {
		t.Fatalf("算不出固定开销时应按保守下限判压: did=%v err=%v", did, err)
	}
	line := buf.String()
	for _, want := range []string{"📐 压缩阈 2000 = 可用 2048 × 0.5", "ctx=8192", "system=5120", "out=4096", "余量=1024", "⚠️ 压缩阈值"} {
		if !strings.Contains(line, want) {
			t.Fatalf("保守下限日志缺 %q：\n%s", want, line)
		}
	}
}

// TestCompactMarginKnob — 余量可配（ZERG_COMPACT_MARGIN），非法值回落缺省；比例可配但不许变成「不压」。
func TestCompactMarginKnob(t *testing.T) {
	t.Setenv("ZERG_COMPACT_MARGIN", "2048")
	if got := CompactThresholdFor("Qwen3.8-27B", overheadASCII(1000), overheadASCII(1000)).Margin; got != 2048 {
		t.Fatalf("余量旋钮未生效：%d", got)
	}
	t.Setenv("ZERG_COMPACT_MARGIN", "-1")
	r := CompactThresholdFor("Qwen3.8-27B", overheadASCII(1000), overheadASCII(1000))
	if r.Margin != CompactSafetyMarginTokens {
		t.Fatalf("非法余量应回落 %d，实得 %d", CompactSafetyMarginTokens, r.Margin)
	}
	if !strings.Contains(r.Line(), fmt.Sprintf("余量=%d", CompactSafetyMarginTokens)) {
		t.Fatalf("回落也要进观测行：%s", r.Line())
	}
	// 比例旋钮给到 0 也不许「永不压缩」：非法值回落缺省 0.5（阈值仍 > 0）
	t.Setenv("ZERG_COMPACT_RATIO", "0")
	r0 := CompactThresholdFor("Qwen3.8-27B", overheadASCII(1000), overheadASCII(1000))
	if r0.Ratio != CompactThresholdRatio || r0.Threshold <= 0 || r0.Threshold == CompactMinWindow {
		t.Fatalf("比例 0 ⇒ 应回落缺省 %g 且阈值非 0：ratio=%g th=%d", CompactThresholdRatio, r0.Ratio, r0.Threshold)
	}
	t.Setenv("ZERG_COMPACT_RATIO", "0.9")
	rr := CompactThresholdFor("Qwen3.8-27B", overheadASCII(1000), overheadASCII(1000))
	if int(float64(rr.Avail)*0.9) != rr.Threshold || rr.Threshold <= 0 {
		t.Fatalf("比例 0.9 ⇒ 阈值应为可用窗口×0.9：th=%d avail=%d", rr.Threshold, rr.Avail)
	}
}

// ── 压缩·02：阈值按「可用窗口」算（system/tools/输出预留/余量 全扣）─────────────────

// TestCompactThresholdAvailableWindow — ① 有 system+tools 时阈值必须小于旧值（ctx×ratio）。
func TestCompactThresholdAvailableWindow(t *testing.T) {
	// ★ 2026-11-24：Qwen3.8-27B 的真实部署已是 `-c 262144`（~/agent/agent_models.yaml:48），
	//   下面这些用例要的是**32K 小窗**夹具 ⇒ 用 ctx 环境变量钉死，别指望模型常量是 32768。
	t.Setenv("ZERG_CHAT_CTX_TOKENS", "32768")
	const model = "Qwen3.8-27B" // 32K 夹具
	sys, tools := overheadASCII(6000), overheadASCII(2000)
	r := CompactThresholdFor(model, sys, tools)
	if r.Ctx != 32768 || r.System != 6000 || r.Tools != 2000 ||
		r.Out != compactOutputReserve(32768) || r.Margin != CompactSafetyMarginTokens || r.Ratio != 0.5 {
		t.Fatalf("读数构成不符: %+v", r)
	}
	// ★ 2026-11-24：本用例用 ZERG_CHAT_CTX_TOKENS 钉住 32K 夹具 ⇒ ctx 来源是「环境」
	//   （环境 > 档案 > 注册表 > 适配器，这是既有优先级，不是本用例要验的面）。
	if r.CtxSrc != "环境" || r.SystemSrc != "会话提示" || r.ToolsSrc != "调用方" {
		t.Fatalf("来源标签不符: ctx=%s system=%s tools=%s", r.CtxSrc, r.SystemSrc, r.ToolsSrc)
	}
	wantAvail := 32768 - 6000 - 2000 - r.Out - r.Margin
	if r.Avail != wantAvail {
		t.Fatalf("可用窗口 = %d，want %d", r.Avail, wantAvail)
	}
	if want := int(float64(wantAvail) * 0.5); r.Threshold != want {
		t.Fatalf("阈值 = %d，want %d", r.Threshold, want)
	}
	// 旧口径 = ctx × 0.5 = 16384；新阈值必须更低（压缩提前）
	if old := 32768 / 2; r.Threshold >= old {
		t.Fatalf("扣固定开销后阈值 %d 应小于旧值 %d", r.Threshold, old)
	}
	for _, want := range []string{"📐 压缩阈", fmt.Sprintf("可用 %d × 0.5", wantAvail),
		"ctx=32768", "system=6000", "tools=2000", fmt.Sprintf("out=%d", r.Out), "余量=1024"} {
		if !strings.Contains(r.Line(), want) {
			t.Fatalf("观测行缺 %q：%s", want, r.Line())
		}
	}
}

// TestCompactThresholdZeroOverhead — ② system/tools 都为空 ⇒ 降级（保守下限），✗ 按 0、✗ 回落 ctx×ratio。
func TestCompactThresholdZeroOverhead(t *testing.T) {
	tools := estimateTokens(CompactFixedOverheadToolsJSON())
	for _, m := range []string{"gemma-12B", "Qwen3.8-27B", "example-35b-v2", "未注册模型"} {
		ctx, src := compactCtxFor(m)
		got := CompactTriggerTokensWithOverhead(m, "", "")
		if want := wantThreshold(ctx, CompactUnknownSystemFloor, tools); got != want {
			t.Fatalf("%s: 空开销阈值 %d ≠ 降级公式 %d（ctx 来源 %s）", m, got, want, src)
		}
		if got != CompactTriggerTokens(m) {
			t.Fatalf("%s: 不传参 %d ≠ 传空 %d（必须同一口径）", m, CompactTriggerTokens(m), got)
		}
		if old := int(float64(ctx) * CompactThresholdRatio); got >= old {
			t.Fatalf("%s: 降级阈值 %d 应小于旧口径 %d", m, got, old)
		}
	}
	// 未注册模型 ⇒ 走默认 ctx 并告警（✗ 静默）
	r := compactThresholdReadout("未注册模型", "", "")
	found := false
	for _, w := range r.Warnings {
		if strings.Contains(w, "ctx 未标定") && strings.Contains(w, "默认") {
			found = true
		}
	}
	if !found {
		t.Fatalf("ctx 降级必须留告警: %v", r.Warnings)
	}
}

// TestCompactThresholdUnknownFloor — ③ 算不出 system/tools ⇒ 保守下限 + 告警（✗ 按 0）。
func TestCompactThresholdUnknownFloor(t *testing.T) {
	// ★ 2026-11-24：Qwen3.8-27B 的真实部署已是 `-c 262144`（~/agent/agent_models.yaml:48），
	//   下面这些用例要的是**32K 小窗**夹具 ⇒ 用 ctx 环境变量钉死，别指望模型常量是 32768。
	t.Setenv("ZERG_CHAT_CTX_TOKENS", "32768")
	orig := compactToolsJSONResolver
	defer func() { compactToolsJSONResolver = orig }()
	compactToolsJSONResolver = func() string { return "" } // 造「工具定义算不出」

	var buf strings.Builder
	origOut, origFlags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	log.SetFlags(0)
	defer func() { log.SetOutput(origOut); log.SetFlags(origFlags) }()

	r := CompactThresholdFor("Qwen3.8-27B", "", "") // system 与 tools 都算不出
	if r.System != CompactUnknownSystemFloor || r.Tools != CompactUnknownToolsFloor {
		t.Fatalf("算不出时应取保守下限: %+v", r)
	}
	if len(r.Warnings) < 2 {
		t.Fatalf("应至少两条告警: %v", r.Warnings)
	}
	if r.Threshold < CompactMinWindow || r.Threshold <= 0 {
		t.Fatalf("保守下限下阈值异常（落 0 会每轮触发压缩）: %d", r.Threshold)
	}
	out := buf.String()
	for _, want := range []string{"📐 压缩阈", "ctx=32768", "system=5120", "tools=2048", "余量=1024", "⚠️ 压缩阈值", "保守下限"} {
		if !strings.Contains(out, want) {
			t.Fatalf("日志缺 %q：\n%s", want, out)
		}
	}
}

// TestCompactThresholdRatioKnob — ④ 旋钮 ZERG_COMPACT_RATIO：合法生效、非法回落缺省。
func TestCompactThresholdRatioKnob(t *testing.T) {
	cases := []struct {
		raw  string
		want float64
	}{
		{"", 0.5}, {"0.7", 0.7}, {"abc", 0.5}, {"0", 0.5}, {"1", 0.5}, {"-0.3", 0.5}, {"1.5", 0.5},
	}
	for _, c := range cases {
		t.Setenv("ZERG_COMPACT_RATIO", c.raw)
		if got := compactThresholdRatio(); got != c.want {
			t.Fatalf("ZERG_COMPACT_RATIO=%q ⇒ %v，want %v", c.raw, got, c.want)
		}
	}
	// 合法值要真的进算式：avail × 0.7
	t.Setenv("ZERG_COMPACT_RATIO", "0.7")
	r := CompactThresholdFor("Qwen3.8-27B", overheadASCII(1000), overheadASCII(1000))
	if want := int(float64(r.Avail) * 0.7); r.Threshold != want {
		t.Fatalf("0.7 旋钮未生效：%d want %d", r.Threshold, want)
	}
}
