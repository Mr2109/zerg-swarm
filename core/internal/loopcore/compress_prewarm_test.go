package loopcore

// compress_prewarm_test.go — 【压缩·14】异步预压判据 ＋【压缩·15】段边界键判据。
//
// 五组必带：
//
//	① 段未变 ⇒ 命中（日志带段边界 from..to）
//	② 段边界变 ⇒ 未命中并回同步（日志带 旧→新；产物用的是**新**摘要，不是旧缓存）
//	③ 命中产物与同步产物逐字节相同（表格：纯文本 / 旧摘要在场 / 工具配对 / 单条超长）
//	④ 并发仍只起一次（单飞闸）
//	⑤ 命中率夹具：同一真实节奏（每轮新增 1 条 + 0.45 起预压 + 0.5 撞线）下
//	   「改前·整集指纹」vs「改后·段边界键」vs「对照·预压紧跟追加」。
//
// 夹具口径（①–④）：预算 2000 的纯用户文本会话（没有工具输出 ⇒ free 剪枝无从下手），
// 这样「预压算出来的摘要」与「真压现场算的摘要」在同一 msgs 上必然同形可比。
// 用量 1990：落在预压带 [可用窗口×0.45=1800, 阈值线 2000) 内，且 toSum 1690
// 让真压的摘要闸（after/budget ≥ CompactPct 0.8 = 1600）放行 ⇒ 命中路径可被真正走到。

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/compress"
)

// prewarmReply —— 夹具摘要正文（每条臂同一个文本 ⇒ 命中/同步两条路的产物可直接比字节）。
const prewarmReply = "已确认：六段用户叙述，无未解决项"

// prewarmMessages —— 6 条用户消息共 1990 token（中文按 compress.EstimateTokens 一字一 token）。
func prewarmMessages() []map[string]any {
	sizes := []int{320, 360, 320, 360, 330, 300}
	msgs := make([]map[string]any, 0, len(sizes))
	for i, n := range sizes {
		msgs = append(msgs, map[string]any{
			"role":    "user",
			"content": strings.Repeat(string(rune('甲'+i)), n),
		})
	}
	return msgs
}

func prewarmClone(msgs []map[string]any) []map[string]any {
	return append([]map[string]any(nil), msgs...)
}

// prewarmNextRound —— 生产形态的「下一轮」：预压起在**预压带**那一刻，真压发生在之后的某一发请求上
// （主循环每轮 append，历史一定又长了一轮）。
//
// 为什么夹具必须多走这一步：触发闸判的是「整史用量 ≥ 触发线」，而预压带 [0.45B, 0.5B)
// 整段都在触发线**之下** ⇒ 同一份 msgs 不可能既「在预压带」又「撞线」。此前用例直接在
// 预压带那同一份 msgs 上断言「撞线后应真的压了」——那是没有用量闸时的旧口径残留
// （2026-11-07 该闸改成无条件生效后暴露）。
//
// 补的那条消息必须落进尾部（≤ 阈值×20% 且与末条合计不越上限）⇒ 段尾不动 ⇒ 键不变 ⇒ 必须命中。
func prewarmNextRound(t *testing.T, msgs []map[string]any, cfg Config) []map[string]any {
	t.Helper()
	trigger := resolveCompactBudget(cfg)
	used := compactUsageTokens(msgs)
	if used >= trigger {
		t.Fatalf("夹具不成立：预压带用量 %d 已 ≥ 触发线 %d", used, trigger)
	}
	tailCap := int(float64(trigger) * compactTailFraction)
	lastTok := 0
	if n := len(msgs); n > 0 {
		lastTok = compress.EstimateTokens(bridgeContentText(msgs[n-1]["content"]))
	}
	room := tailCap - lastTok // 尾部还能塞多少（塞完末条仍留在尾部）
	need := trigger - used + 1
	if need > room || need <= 0 {
		t.Fatalf("夹具不成立：越过触发线要 %d token，尾部只容得下 %d（会把段尾顶走）", need, room)
	}
	grown := append(prewarmClone(msgs), map[string]any{
		"role":    "assistant",
		"content": strings.Repeat("乙", need),
	})
	if got := compactUsageTokens(grown); got < trigger {
		t.Fatalf("新增后应撞线：used=%d 触发线=%d", got, trigger)
	}
	return grown
}

// prewarmDeps —— 计数器式摘要器（count 记「模型被叫了几次」）。
func prewarmDeps(t *testing.T, session string, count *int64, reply string) Deps {
	t.Helper()
	return Deps{
		Session: session,
		Infer: func(ctx context.Context, model, sysPrompt string,
			msgs []map[string]any, onDelta func(deltaType, text string), tools []map[string]any) (*Response, error) {
			atomic.AddInt64(count, 1)
			return &Response{Content: reply}, nil
		},
	}
}

// prewarmCountingDeps —— 每次调用给不同文本：用来证明命中/未命中各用了哪一版摘要。
func prewarmCountingDeps(session string, count *int64) Deps {
	return Deps{
		Session: session,
		Infer: func(ctx context.Context, model, sysPrompt string,
			msgs []map[string]any, onDelta func(deltaType, text string), tools []map[string]any) (*Response, error) {
			n := atomic.AddInt64(count, 1)
			return &Response{Content: fmt.Sprintf("已确认：第%d次摘要", n)}, nil
		},
	}
}

// prewarmSetup —— 每个用例的共同前置：清槽位、同步执行、生产键口径、日志捕获。
func prewarmSetup(t *testing.T) (*bytes.Buffer, func()) {
	t.Helper()
	compactPrewarm.reset()
	compactPrewarm.now = time.Now
	compactPrewarm.ttl = compactPrewarmTTLDefault
	oldAsync := compactPrewarmAsync
	compactPrewarmAsync = func(f func()) { f() } // 测试同步跑：结果可断言
	oldKey := compactPrewarmKeyFn
	compactPrewarmKeyFn = compactSegmentKey
	var buf bytes.Buffer
	oldOut := log.Writer()
	log.SetOutput(&buf)
	cleanup := func() {
		compactPrewarmAsync = oldAsync
		compactPrewarmKeyFn = oldKey
		log.SetOutput(oldOut)
		compactPrewarm.reset()
		compactPrewarm.now = time.Now
		compactPrewarm.ttl = compactPrewarmTTLDefault
	}
	return &buf, cleanup
}

func prewarmCfg() Config { return Config{CompactBudget: 2000, KeepRecent: 1} }

// ── ① 段未变 ⇒ 命中 ────────────────────────────────────────────────

// 达 0.45 起预压 ⇒ 达 0.5 撞线时**被摘要段一模一样** ⇒ 回放，摘要器一次都不再调。
func TestPrewarmHitWhenSegmentUnchanged(t *testing.T) {
	buf, cleanup := prewarmSetup(t)
	defer cleanup()

	msgs := prewarmMessages()
	cfg := prewarmCfg()
	used := compactUsageTokens(msgs)
	if used != 1990 {
		t.Fatalf("夹具用量应为 1990，实测 %d", used)
	}
	var calls int64
	d := prewarmDeps(t, "s-hit", &calls, prewarmReply)

	if !maybePrewarmCompaction(context.Background(), cfg, "m1", d, msgs) {
		t.Fatalf("预压未起（夹具不成立）")
	}
	if got := atomic.LoadInt64(&calls); got != 1 {
		t.Fatalf("预压应调一次摘要器，实测 %d", got)
	}
	// 夹具自检：被摘要段 = 前 5 条（尾部最后 1 条 300 token 逐字保留）
	bound := compactSegmentBoundOf(compactSummarizedSegment(msgs, resolveCompactBudget(cfg)))
	if bound.n != 5 {
		t.Fatalf("夹具段应为 5 条，实测 %d", bound.n)
	}
	buf.Reset() // 只留「撞线那一轮」的日志

	// 撞线那一轮 = 预压之后历史又长了一轮（多一条落进尾部）⇒ 段未变。
	grown := prewarmNextRound(t, msgs, cfg)
	out, ok := compactMessagesViaCompress(context.Background(), cfg, "m1", d, grown)
	if !ok {
		t.Fatalf("撞线后应真的压了")
	}
	if got := atomic.LoadInt64(&calls); got != 1 {
		t.Fatalf("命中后不应再调摘要器：预压后 1 次，压完 %d 次", got)
	}
	wantLog := fmt.Sprintf("✅ 预压命中 s-hit（段 %s..%s · 5 条 · 摘要 1 段）", bound.from, bound.to)
	if !strings.Contains(buf.String(), wantLog) {
		t.Fatalf("缺命中日志 %q，实得:\n%s", wantLog, buf.String())
	}
	t.Logf("真日志（① 段未变 ⇒ 命中）：\n%s", strings.TrimSpace(buf.String()))
	// 回放的是预压交出的同一段文本（标记 + 脱敏后的摘要正文）
	wantText := CompactSummaryMark + "\n" + prewarmReply
	found := false
	for _, m := range out {
		if strings.Contains(bridgeContentText(m["content"]), wantText) {
			found = true
		}
	}
	if !found {
		t.Fatalf("压后历史里没有预压摘要 %q：%s", wantText, prewarmJSON(t, out))
	}
}

// ── ② 段边界变 ⇒ 未命中并回同步 ────────────────────────────────────

// 撞线那一轮多了一条**把段尾顶走**的消息 ⇒ 段边界必变 ⇒ 不得复用旧摘要。
func TestPrewarmMissWhenSegmentBoundaryMoves(t *testing.T) {
	buf, cleanup := prewarmSetup(t)
	defer cleanup()

	msgs := prewarmMessages()
	cfg := prewarmCfg()
	var calls int64
	d := prewarmCountingDeps("s-miss", &calls)
	if !maybePrewarmCompaction(context.Background(), cfg, "m1", d, msgs) {
		t.Fatalf("预压未起（夹具不成立）")
	}
	oldBound := compactSegmentBoundOf(compactSummarizedSegment(msgs, resolveCompactBudget(cfg)))

	// 新增一条 500 token（> 尾上限 400 ⇒ 尾部只剩它一条，段向前吃掉原尾部消息）。
	grown := append(prewarmClone(msgs), map[string]any{
		"role": "assistant", "content": strings.Repeat("乙", 500),
	})
	if got := compactUsageTokens(grown); got < resolveCompactBudget(cfg) {
		t.Fatalf("新增后应撞线：used=%d 阈值=%d", got, resolveCompactBudget(cfg))
	}
	newBound := compactSegmentBoundOf(compactSummarizedSegment(grown, resolveCompactBudget(cfg)))
	if newBound.key("m1", resolveCompactBudget(cfg)) == oldBound.key("m1", resolveCompactBudget(cfg)) {
		t.Fatalf("夹具不成立：段边界没变（旧 %s 新 %s）", oldBound, newBound)
	}

	buf.Reset()
	out, ok := compactMessagesViaCompress(context.Background(), cfg, "m1", d, grown)
	if !ok {
		t.Fatalf("段边界变了仍应压缩（只是走同步路）")
	}
	if got := atomic.LoadInt64(&calls); got != 2 {
		t.Fatalf("段边界变了必须重新算：预压 1 次 + 真压 1 次，实测 %d", got)
	}
	wantLog := fmt.Sprintf("⚠️ 预压未命中 s-miss（段边界已变 %s..%s → %s..%s）⇒ 同步算",
		oldBound.from, oldBound.to, newBound.from, newBound.to)
	if !strings.Contains(buf.String(), wantLog) {
		t.Fatalf("缺未命中日志 %q，实得:\n%s", wantLog, buf.String())
	}
	t.Logf("真日志（② 段边界变 ⇒ 回同步）：\n%s", strings.TrimSpace(buf.String()))
	// 产物必须是**新算**的那一版（绝不能是旧缓存的「第1次摘要」）
	text := prewarmJSON(t, out)
	if !strings.Contains(text, "第2次摘要") {
		t.Fatalf("产物没有用同步路新算的摘要：%s", text)
	}
	if strings.Contains(text, "第1次摘要") {
		t.Fatalf("产物错用了旧预压摘要（这正是任务禁止的降级）：%s", text)
	}
}

// ── ③ 命中产物 == 同步产物（逐字节）─────────────────────────────────

func TestPrewarmHitProductByteIdenticalToSync(t *testing.T) {
	shapes := []struct {
		name string
		cfg  Config
		msgs []map[string]any
	}{
		// KeepRecent=1：末尾一段逐字保留，同时验「命中产物里保留段的位置与同步一致」。
		{"纯文本", prewarmCfg(), prewarmMessages()},
		{"旧摘要在场", prewarmCfg(), append([]map[string]any{
			{"role": "assistant", "content": CompactSummaryMark + "\n" + strings.Repeat("旧", 150)},
		}, func() []map[string]any {
			sizes := []int{850, 400, 230, 350}
			out := make([]map[string]any, 0, len(sizes))
			for i, n := range sizes {
				out = append(out, map[string]any{"role": "user", "content": strings.Repeat(string(rune('丙'+i)), n)})
			}
			return out
		}()...)},
		// KeepRecent=0：这两个形状考的是「工具段/超长段怎么过模型」，保护段会把
		// MaxRatio(0.25) 挤爆（必留正文本身就占满输出预算），故不叠这一层。
		{"工具配对", Config{CompactBudget: 2000, KeepRecent: 1}, []map[string]any{
			{"role": "user", "content": strings.Repeat("丁", 640)},
			{"role": "user", "content": strings.Repeat("戊", 640)},
			{"role": "user", "content": strings.Repeat("己", 370)},
			{"role": "assistant", "content": "", "tool_calls": []any{map[string]any{
				"id": "call-1", "type": "function",
				"function": map[string]any{"name": "fs_read", "arguments": `{"path":"a.go"}`},
			}}},
			{"role": "tool", "tool_call_id": "call-1", "content": strings.Repeat("具", 300)},
		}},
		{"单条超长", Config{CompactBudget: 8000, KeepRecent: 1}, []map[string]any{
			{"role": "user", "content": strings.Repeat("辛", 5600)},
			{"role": "assistant", "content": strings.Repeat("壬", 1700)},
			{"role": "user", "content": strings.Repeat("癸", 300)},
		}},
	}

	for _, sh := range shapes {
		sh := sh
		t.Run(sh.name, func(t *testing.T) {
			_, cleanup := prewarmSetup(t)
			defer cleanup()

			if used := compactUsageTokens(sh.msgs); used < compactPrewarmTokens(sh.cfg) || used >= resolveCompactBudget(sh.cfg) {
				t.Fatalf("夹具不在预压带：used=%d 预压线=%d 阈值=%d",
					used, compactPrewarmTokens(sh.cfg), resolveCompactBudget(sh.cfg))
			}
			msgsPre := prewarmDeepCopy(t, sh.msgs)
			var pcalls int64
			dHit := prewarmDeps(t, "s-bytes", &pcalls, prewarmReply)
			if !maybePrewarmCompaction(context.Background(), sh.cfg, "m1", dHit, msgsPre) {
				t.Fatalf("预压未起（夹具不成立）")
			}
			// 撞线那一轮：历史又多了一条（落进尾部 ⇒ 段一字不动）⇒ 两条臂都在这一份上跑。
			grown := prewarmNextRound(t, sh.msgs, sh.cfg)
			msgsHit, msgsSync := prewarmDeepCopy(t, grown), prewarmDeepCopy(t, grown)
			var hitEv []string
			dHit.Events = func(ev, payload string) { hitEv = append(hitEv, ev+" "+payload) }
			pre := atomic.LoadInt64(&pcalls)
			hitOut, ok := compactMessagesViaCompress(context.Background(), sh.cfg, "m1", dHit, msgsHit)
			if !ok {
				t.Fatalf("命中臂应真的压了（events=%v）", hitEv)
			}
			if got := atomic.LoadInt64(&pcalls); got != pre {
				t.Fatalf("命中的压缩不该再调摘要器：%d → %d", pre, got)
			}

			// 同一 msgs、清空槽位 ⇒ 纯同步路（旧行为）。
			compactPrewarm.reset()
			var scalls int64
			dSync := prewarmDeps(t, "s-bytes", &scalls, prewarmReply)
			var syncEv []string
			dSync.Events = func(ev, payload string) { syncEv = append(syncEv, ev+" "+payload) }
			syncOut, ok := compactMessagesViaCompress(context.Background(), sh.cfg, "m1", dSync, msgsSync)
			if !ok {
				t.Fatalf("同步臂应真的压了（events=%v）", syncEv)
			}
			if got := atomic.LoadInt64(&scalls); got == 0 {
				t.Fatalf("同步臂没调摘要器（夹具无效）")
			}

			hitJSON, syncJSON := prewarmJSON(t, hitOut), prewarmJSON(t, syncOut)
			if hitJSON != syncJSON {
				t.Fatalf("命中产物与同步产物不逐字节相同（= 改了压缩产物）:\n命中 %s\n同步 %s", hitJSON, syncJSON)
			}
		})
	}
}

// ── ④ 并发仍只起一次 ──────────────────────────────────────────────

func TestPrewarmSingleFlightPerSession(t *testing.T) {
	compactPrewarm.reset()
	compactPrewarm.now = time.Now
	oldAsync := compactPrewarmAsync
	compactPrewarmAsync = func(f func()) { go f() }
	oldKey := compactPrewarmKeyFn
	compactPrewarmKeyFn = compactSegmentKey
	defer func() {
		compactPrewarmAsync = oldAsync
		compactPrewarmKeyFn = oldKey
		compactPrewarm.reset()
	}()

	msgs := prewarmMessages()
	cfg := prewarmCfg()

	var calls int64
	started := make(chan struct{}, 4)
	release := make(chan struct{})
	d := Deps{Session: "s-race", Infer: func(ctx context.Context, model, sysPrompt string,
		m []map[string]any, onDelta func(deltaType, text string), tools []map[string]any) (*Response, error) {
		atomic.AddInt64(&calls, 1)
		started <- struct{}{}
		<-release // 卡住第一发，保证第二次调用发生在「飞」的窗口内
		return &Response{Content: "已确认：并发"}, nil
	}}

	if !maybePrewarmCompaction(context.Background(), cfg, "m1", d, msgs) {
		t.Fatalf("第一发预压应起")
	}
	<-started // 等它真的进到摘要调用里
	// 清掉 min-gap 记号，确保挡住第二发的是「单飞闸」而不是「刚压过」。
	compactPrewarm.mu.Lock()
	delete(compactPrewarm.lastAt, "s-race")
	compactPrewarm.mu.Unlock()

	if maybePrewarmCompaction(context.Background(), cfg, "m1", d, msgs) {
		t.Fatalf("同会话已有预压在飞时不得再起第二发")
	}
	close(release)
	// 等第一发收尾（done 会清 busy，槽位会落一份）
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		compactPrewarm.mu.Lock()
		busy := compactPrewarm.busy["s-race"]
		compactPrewarm.mu.Unlock()
		if !busy {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := atomic.LoadInt64(&calls); got != 1 {
		t.Fatalf("并发两次预压只该调一次摘要器，实测 %d 次", got)
	}
}

// ── 负控：未过线 / 过 TTL ────────────────────────────────────────

// 用量没过 0.45 ⇒ 一发都不起（也不该留槽位）。
func TestPrewarmNotStartedBelowLine(t *testing.T) {
	buf, cleanup := prewarmSetup(t)
	defer cleanup()

	msgs := prewarmMessages()[:5] // 1550 token < 1800
	cfg := prewarmCfg()
	if used := compactUsageTokens(msgs); used >= compactPrewarmTokens(cfg) {
		t.Fatalf("负控夹具用量 %d 应低于预压线 %d", used, compactPrewarmTokens(cfg))
	}
	var calls int64
	d := prewarmDeps(t, "s-low", &calls, "不该被调用")
	if maybePrewarmCompaction(context.Background(), cfg, "m1", d, msgs) {
		t.Fatalf("未过预压线不得起预压")
	}
	if got := atomic.LoadInt64(&calls); got != 0 {
		t.Fatalf("未过线不得调摘要器，实测 %d 次", got)
	}
	if strings.Contains(buf.String(), "预压起") {
		t.Fatalf("未过线不该有预压日志:\n%s", buf.String())
	}
}

// 过 TTL ⇒ 缓存过期，撞线走同步算（并顺手把过期格清掉）。
func TestPrewarmExpiresAfterTTL(t *testing.T) {
	buf, cleanup := prewarmSetup(t)
	defer cleanup()

	msgs := prewarmMessages()
	cfg := prewarmCfg()
	compactPrewarm.ttl = 30 * time.Second
	now := time.Now()
	compactPrewarm.now = func() time.Time { return now }

	var calls int64
	d := prewarmDeps(t, "s-ttl", &calls, prewarmReply)
	if !maybePrewarmCompaction(context.Background(), cfg, "m1", d, msgs) {
		t.Fatalf("预压未起（夹具不成立）")
	}
	key, _ := compactSegmentKey("m1", resolveCompactBudget(cfg), msgs)
	if _, st := compactPrewarm.lookup("s-ttl", key); st != prewarmLookupHit {
		t.Fatalf("预压后应当可查，实测状态 %v", st)
	}
	now = now.Add(31 * time.Second) // 过 TTL
	if _, st := compactPrewarm.lookup("s-ttl", key); st != prewarmLookupExpired {
		t.Fatalf("过 TTL 不得再命中，实测状态 %v", st)
	}
	buf.Reset()
	// 过 TTL 之后的那一发：历史又长了一轮（落进尾部）⇒ 真压该在，但摘要必须重算。
	if _, ok := compactMessagesViaCompress(context.Background(), cfg, "m1", d, prewarmNextRound(t, msgs, cfg)); !ok {
		t.Fatalf("过 TTL 后仍应压缩")
	}
	// 过期原因已由上面那次直接 lookup 钉住（它顺手清掉了过期格），这里只管「一定要记未命中」。
	if !strings.Contains(buf.String(), "⚠️ 预压未命中 s-ttl") {
		t.Fatalf("过 TTL 应记未命中，实得:\n%s", buf.String())
	}
	if got := atomic.LoadInt64(&calls); got < 2 {
		t.Fatalf("过 TTL 必须重新算：预压 1 次 + 真压应再来一次，实测 %d", got)
	}
}

// ── 键的语义：段外新增不失效 / 段内编辑要失效 ──────────────────────

// 撞线那一轮只多了一条**落进尾部**的消息 ⇒ 段一个字没变 ⇒ 键必须不变（改前的整集指纹必变）。
func TestSegmentKeyIgnoresTailGrowth(t *testing.T) {
	msgs := prewarmMessages()
	cfg := prewarmCfg()
	budget := resolveCompactBudget(cfg)
	grown := append(prewarmClone(msgs), map[string]any{
		"role": "assistant", "content": strings.Repeat("乙", 100),
	})
	if got := compactUsageTokens(grown); got < budget {
		t.Fatalf("新增后应撞线：used=%d 阈值=%d", got, budget)
	}

	oldB := compactSegmentBoundOf(compactSummarizedSegment(msgs, budget))
	newB := compactSegmentBoundOf(compactSummarizedSegment(grown, budget))
	if oldB.key("m1", budget) != newB.key("m1", budget) {
		t.Fatalf("段外新增（尾部吸收）不该让键失效：%s vs %s", oldB, newB)
	}
	// 同一对 msgs 上，旧键必变 —— 这就是「改前命中率 ≈ 0」的机械证明。
	if compactFingerprint("m1", budget, msgs) == compactFingerprint("m1", budget, grown) {
		t.Fatalf("旧整集指纹应当变（否则本单的前提不成立）")
	}

	// 端到端：预压 → 撞线（带尾部新增）⇒ 命中，摘要器不再被调。
	buf, cleanup := prewarmSetup(t)
	defer cleanup()
	var calls int64
	d := prewarmDeps(t, "s-tail", &calls, prewarmReply)
	if !maybePrewarmCompaction(context.Background(), cfg, "m1", d, msgs) {
		t.Fatalf("预压未起（夹具不成立）")
	}
	buf.Reset()
	if _, ok := compactMessagesViaCompress(context.Background(), cfg, "m1", d, grown); !ok {
		t.Fatalf("撞线后应真的压了")
	}
	if got := atomic.LoadInt64(&calls); got != 1 {
		t.Fatalf("段没变 ⇒ 必须命中（不该再调摘要器），实测 %d 次", got)
	}
	t.Logf("真日志（段外新增 ⇒ 仍命中）：\n%s", strings.TrimSpace(buf.String()))
}

// 段内一条正文被改（条数不变）⇒ digest 变 ⇒ 键必变（不能「同条数不同正文」错命中）。
func TestSegmentKeyChangesOnInteriorEdit(t *testing.T) {
	msgs := prewarmMessages()
	budget := resolveCompactBudget(prewarmCfg())
	edited := prewarmClone(msgs)
	edited[0] = map[string]any{"role": "user", "content": strings.Repeat("丙", 300)}

	oldB := compactSegmentBoundOf(compactSummarizedSegment(msgs, budget))
	newB := compactSegmentBoundOf(compactSummarizedSegment(edited, budget))
	if oldB.n != newB.n {
		t.Fatalf("夹具前提：条数不变（%d vs %d）", oldB.n, newB.n)
	}
	if oldB.key("m1", budget) == newB.key("m1", budget) {
		t.Fatalf("段内正文改了键必须变（否则会复用过期摘要）：%s", oldB)
	}
}

// ── ⑤ 命中率夹具：真实节奏下的「改前 vs 改后」──────────────────────
//
// 节奏照主循环时序（run.go:319-330 的 compact()，run.go:383 每轮开头调用）：
//
//	每轮开头：未到线 ⇒ maybePrewarm；到线 ⇒ 真压。之后模型跑一轮，msgs 追加 1 条。
//
// ⇒ 预压永远比撞线那一轮的 msgs **早一条**（这正是「整集指纹必变」的根因）。
//
// 三条臂：
//
//	改前 · 整集指纹                      —— 压缩·14 的键（生产命中率 ≈ 0 的来源）
//	改后 · 段边界键                      —— 本单
//	对照 · 段边界键 ＋ 预压紧跟追加        —— 模拟「把预压挪到 append 之后」的上限；
//	                                       这需要动 run.go 的调用点（本单的禁动面），
//	                                       只作读数对照，不落任何生产行为。

type prewarmRhythmArm struct {
	name             string
	keyFn            func(string, int, []map[string]any) (string, compactSegmentBound)
	prewarmAtTrigger bool
}

type prewarmRhythmResult struct {
	rounds   int
	triggers int
	hits     int
	short    int // 状态是「命中」但槽里段数不够（回放退化成现场算）
	segMiss  int // 段边界已变
	expMiss  int // 过期
	noneMiss int // 无缓存
	stuck    int // 撞线但本轮压不动（生产语义：原样返回、下轮再试）
}

func (r prewarmRhythmResult) rate() float64 {
	if r.triggers == 0 {
		return 0
	}
	return float64(r.hits) / float64(r.triggers)
}

func (r prewarmRhythmResult) String() string {
	return fmt.Sprintf("轮 %d · 撞线 %d · 命中 %d（%.0f%%）· 段变 %d · 无缓存 %d · 过期 %d · 段数不足 %d · 空转 %d",
		r.rounds, r.triggers, r.hits, 100*r.rate(), r.segMiss, r.noneMiss, r.expMiss, r.short, r.stuck)
}

// prewarmMsgGen —— 确定性 LCG（同一 seed ⇒ 改前/改后两条臂跑的是**同一条节奏**）。
type prewarmMsgGen struct {
	state uint64
	idx   int
}

func (g *prewarmMsgGen) next(lo, hi int) map[string]any {
	g.state = g.state*6364136223846793005 + 1442695040888963407
	n := lo + int((g.state>>33)%uint64(hi-lo+1))
	ch := rune(0x4E00 + (g.idx*37)%1800)
	g.idx++
	return map[string]any{"role": "user", "content": strings.Repeat(string(ch), n)}
}

func runPrewarmRhythm(t *testing.T, arm prewarmRhythmArm, budget, clockStepS, seed, wantTriggers int) prewarmRhythmResult {
	t.Helper()
	compactPrewarm.reset()
	compactPrewarm.ttl = compactPrewarmTTLDefault
	clock := time.Unix(1_760_000_000, 0)
	compactPrewarm.now = func() time.Time { return clock }
	oldKey := compactPrewarmKeyFn
	compactPrewarmKeyFn = arm.keyFn
	oldAsync := compactPrewarmAsync
	compactPrewarmAsync = func(f func()) { f() }
	defer func() {
		compactPrewarmAsync = oldAsync
		compactPrewarmKeyFn = oldKey
		compactPrewarm.now = time.Now
		compactPrewarm.reset()
	}()

	// KeepRecent 必须显式给：Config 的 0 会被 DefaultPolicy 的 2 顶掉（保护最后两段），
	// 摘要无处可压 ⇒ 撞线全成 fallback，命中率读数就没意义了。
	cfg := Config{CompactBudget: budget, KeepRecent: 1}
	var calls int64
	d := prewarmDeps(t, "s-rate", &calls, prewarmReply)

	gen := &prewarmMsgGen{state: uint64(seed)}
	msgs := make([]map[string]any, 0, 64)
	for i := 0; i < 6; i++ {
		msgs = append(msgs, gen.next(3000, 6000))
	}

	var res prewarmRhythmResult
	const maxRounds = 5000
	for round := 0; round < maxRounds && res.triggers < wantTriggers; round++ {
		res.rounds = round + 1
		if !shouldCompact(msgs, cfg) && len(msgs) > compactMinMsgs {
			// 条数闸（compress_wire.go:174）先于 token 闸 ⇒ 夹具必须守住 ≤30 条，
			// 否则节奏退化成「每轮都压」，量出来的不是 token 线附近的行为。
			t.Fatalf("夹具失控：条数 %d > compactMinMsgs=%d", len(msgs), compactMinMsgs)
		}
		if shouldCompact(msgs, cfg) {
			key, _ := arm.keyFn("m1", budget, msgs)
			_, st := compactPrewarm.lookup("s-rate", key)
			var ev []string
			d.Events = func(e, payload string) { ev = append(ev, e+" "+payload) }
			before := atomic.LoadInt64(&calls)
			out, ok := compactMessagesViaCompress(context.Background(), cfg, "m1", d, msgs)
			after := atomic.LoadInt64(&calls)
			d.Events = nil
			if ok {
				res.triggers++
				switch {
				case after == before:
					res.hits++
				case st == prewarmLookupHit:
					res.short++
				case st == prewarmLookupOtherSegment:
					res.segMiss++
				case st == prewarmLookupExpired:
					res.expMiss++
				default:
					res.noneMiss++
				}
				msgs = out
			} else {
				// 撞线但这一轮压不动（如末条自己就超尾上限 ⇒ toSum 掉到摘要线以下）：
				// 生产里 compact() 同样原样返回、下一轮再试，夹具照此继续往前走。
				res.stuck++
				if res.stuck > 30 {
					bound := compactSegmentBoundOf(compactSummarizedSegment(msgs, budget))
					t.Fatalf("连续 %d 轮撞线压不动：used=%d 条=%d 段=%d(%s) 事件=%v",
						res.stuck, compactUsageTokens(msgs), len(msgs), bound.n, bound, ev)
				}
			}
		} else {
			maybePrewarmCompaction(context.Background(), cfg, "m1", d, msgs)
		}
		// 每轮 amend 1 条（撞线那一轮也照样追加 —— 生产里 compact() 在模型调用之前）。
		msgs = append(msgs, gen.next(1000, 2000))
		// 对照臂：预压跟在本轮 amend **之后**（即 run.go 把那一行挪到追加之后）。
		// 这样预压看到的 msgs 与下一轮撞线时 compact() 看到的**逐字节相同** ⇒ 键必中。
		if arm.prewarmAtTrigger && compactUsageTokens(msgs) >= compactPrewarmTokens(cfg) {
			if segs := computePrewarmSummaries(context.Background(), cfg, "m1", d, msgs); len(segs) > 0 {
				key, bound := compactSegmentKey("m1", budget, msgs)
				compactPrewarm.put("s-rate", key, bound, segs)
			}
		}
		clock = clock.Add(time.Duration(clockStepS) * time.Second)
	}
	return res
}

func TestPrewarmHitRateFixture(t *testing.T) {
	const budget, seed, triggers = 36000, 20261105, 60
	// step=61s：min gap(60s) 不卡 ⇒ 预压每轮都能起（对设计最友好的情况）。
	// step=20s：真机快轮（模型一轮 15–20s）⇒ min gap 每 3 轮才放一发，预压更旧。
	var totalWhole, totalSeg, totalCtrl, totalTrig int
	for _, step := range []int{61, 20} {
		var whole, seg, ctrl prewarmRhythmResult
		for _, arm := range []prewarmRhythmArm{
			{"改前 · 整集指纹", compactWholeSetKey, false},
			{"改后 · 段边界键", compactSegmentKey, false},
			{"对照 · 段边界键＋预压紧跟追加（需动 run.go）", compactSegmentKey, true},
		} {
			res := runPrewarmRhythm(t, arm, budget, step, seed, triggers)
			t.Logf("[每轮 +%ds] %-34s %s", step, arm.name, res)
			switch arm.name {
			case "改前 · 整集指纹":
				whole = res
			case "改后 · 段边界键":
				seg = res
			default:
				ctrl = res
			}
		}
		totalWhole += whole.hits
		totalSeg += seg.hits
		totalTrig += seg.triggers
		totalCtrl += ctrl.hits
		// 判据 1：改前必须**恒 0**（整集指纹在「预压比撞线早一条」的节奏下必变）。
		if whole.hits != 0 {
			t.Errorf("[step=%ds] 整集指纹不该有任何命中，实测 %d/%d", step, whole.hits, whole.triggers)
		}
		// 判据 2：改后不得劣于改前（逐步比）。
		if seg.hits < whole.hits {
			t.Errorf("[step=%ds] 段边界键劣于整集指纹：%d vs %d", step, seg.hits, whole.hits)
		}
		// 判据 3：未命中的原因必须落在「段边界已变」——若过半是「无缓存」，说明预压压根没起。
		if seg.noneMiss > seg.triggers/2 {
			t.Errorf("[step=%ds] 未命中过半是「无缓存」⇒ 预压没起，夹具读数无意义：%s", step, seg)
		}
		// 判据 4：对照臂（预压看到的 msgs 与撞线完全相同）必须全中 ⇒ 键机制本身是对的。
		if ctrl.hits != ctrl.triggers {
			t.Errorf("[step=%ds] 对照臂应当全中，实测 %d/%d", step, ctrl.hits, ctrl.triggers)
		}
		t.Logf("[每轮 +%ds] 命中率：改前 %.0f%% → 改后 %.0f%%（撞线 %d 次）· 对照（预压与撞线同 msgs）%.0f%%",
			step, 100*whole.rate(), 100*seg.rate(), seg.triggers, 100*ctrl.rate())
	}
	// 判据 5：改后整体必须真的命中过（否则等于没改）。
	if totalSeg <= totalWhole || totalSeg == 0 {
		t.Errorf("段边界键整体没有命中：改前 %d / 改后 %d（撞线 %d 次）", totalWhole, totalSeg, totalTrig)
	}
	if totalCtrl != totalTrig {
		t.Errorf("对照臂整体应当全中：%d/%d", totalCtrl, totalTrig)
	}
	t.Logf("命中率汇总：整集指纹 %d/%d = %.0f%% · 段边界键 %d/%d = %.0f%% · 上限对照 %d/%d = %.0f%%",
		totalWhole, totalTrig, 100*float64(totalWhole)/float64(totalTrig),
		totalSeg, totalTrig, 100*float64(totalSeg)/float64(totalTrig),
		totalCtrl, totalTrig, 100*float64(totalCtrl)/float64(totalTrig))
	// 【读数口径 · 必读】段边界键的真实天花板由「尾段是不是满的」决定：
	// 尾段是 splitTail 取到的**最大后缀**（≤ budget×0.20）⇒ 每追加一条，常常正好把尾段最老的那条
	// 挤进被摘要段 ⇒ 段终点 1 条 1 条地往前挪。命中只发生在「这条新消息塞得进尾段余量」时。
	// 所以：预压若比撞线晚一条（现状，run.go:324 在 compact() 里、amend 之前），命中率就是
	// 「一条追加不挤动段边界」的概率；预压若紧跟 amend（对照臂），命中率 100%。中间那道坎在调用位，
	// 不在键上 —— 键改对了（改前 0%，对照 100%），剩下的差额只能靠挪 run.go:324 补。
}

func prewarmDeepCopy(t *testing.T, msgs []map[string]any) []map[string]any {
	t.Helper()
	var out []map[string]any
	if err := json.Unmarshal([]byte(prewarmJSON(t, msgs)), &out); err != nil {
		t.Fatalf("deep copy: %v", err)
	}
	return out
}

func prewarmJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}
