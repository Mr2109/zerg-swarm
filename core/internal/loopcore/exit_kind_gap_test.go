package loopcore

// GAP-20261104-02 的钉子：ExitKind 为空 = **未定**，必须按证据回填；
// 只有轮次确实用尽才是 max_rounds；一条证据都拿不到时必须是 unknown 且写清为何判不出。
// 反向同样钉住：真 max_rounds 的正常路径不许被这次改动碰掉。

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// 上游真实形态（chat 侧 ChatInferError 的 Error() 前缀 + net/http 原文）。
var errUpstreamTimeoutFixture = errors.New(`upstream_timeout: Post "http://127.0.0.1:9400/v1/chat/completions": net/http: Client.Timeout exceeded while awaiting headers`)

// 实测形态（2026-11-05 00:05 真会话 chat_20261105_000516_ef1917 的 turn 错误）：
// 上游先报 upstream_timeout，随之 context deadline exceeded —— 判别不能只看「超时」二字。
var errUpstreamDeadlineFixture = errors.New(`upstream_timeout: Post "http://127.0.0.1:8082/v1/chat/completions": context deadline exceeded`)

func TestResolveExitKindEvidenceFirst(t *testing.T) {
	cases := []struct {
		name      string
		ev        exitEvidence
		want      string
		reasonHas string
	}{
		{
			name: "上游超时不是 max_rounds（即便已到末轮）",
			ev: exitEvidence{
				lastErr:   errUpstreamTimeoutFixture,
				lastRound: 15, lastRoundSeen: 15,
			},
			want: "upstream_timeout", reasonHas: "上游推理超时",
		},
		{
			name: "墙钟用尽",
			ev: exitEvidence{
				wallClock: 30 * time.Minute, elapsed: 31 * time.Minute,
				lastRound: 15, lastRoundSeen: 3,
			},
			want: "wall_clock", reasonHas: "墙钟预算",
		},
		{
			name: "真轮数耗尽仍是 max_rounds",
			ev: exitEvidence{
				wallClock: 30 * time.Minute, elapsed: 2 * time.Minute,
				lastRound: 15, lastRoundSeen: 15,
			},
			want: "max_rounds", reasonHas: "轮次确实用尽",
		},
		{
			name: "无证据必须 unknown 且带原因",
			ev: exitEvidence{
				wallClock: 30 * time.Minute, elapsed: time.Second,
				lastRound: 15, lastRoundSeen: 4,
			},
			want: "unknown", reasonHas: "判不出",
		},
		{
			// 想要②：判不出时不能只说「判不出」，得把手上的硬证据带上 ——
			// 否则这条 unknown 仍然是个黑箱（正是 GAP-20261104-02 要治的归因缺失）。
			name: "判不出 ⇒ 带最后一条工具错误",
			ev: exitEvidence{
				lastRound: 15, lastRoundSeen: 4,
				lastToolErr: `fs write: permission denied`,
			},
			want: "unknown", reasonHas: "最后一条工具错误：fs write: permission denied",
		},
		{
			name: "判不出 ⇒ 带终止器最后一句反馈",
			ev: exitEvidence{
				lastRound: 15, lastRoundSeen: 6,
				termReason: "还差一步：请把结论落成文件",
			},
			want: "unknown", reasonHas: "终止器最后一句反馈：还差一步",
		},
		{
			// 两者都空也必须**明写「无」**：让「交不出证据」与「没查证据」在观测面可分辨。
			name: "判不出 ⇒ 无证据也要明说无",
			ev: exitEvidence{
				lastRound: 15, lastRoundSeen: 6,
			},
			want: "unknown", reasonHas: "最后一条工具错误：无",
		},
		{
			name: "ctx 截止按墙钟（证据优先于轮次）",
			ev: exitEvidence{
				ctxErr:    context.DeadlineExceeded,
				lastRound: 15, lastRoundSeen: 15,
			},
			want: "wall_clock", reasonHas: "ctx",
		},
		{
			name: "空转达阈值按 no_progress",
			ev: exitEvidence{
				lastRound: 15, lastRoundSeen: 7,
				idleRounds: NoProgressRoundLimit, idleLimit: NoProgressRoundLimit,
			},
			want: "no_progress", reasonHas: "无新事实",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			kind, reason := resolveExitKind(c.ev)
			if kind != c.want {
				t.Fatalf("kind=%q，期望 %q（reason=%q）", kind, c.want, reason)
			}
			if c.want != "max_rounds" && kind == "max_rounds" {
				t.Fatalf("非轮次用尽却被报成 max_rounds：%+v", c.ev)
			}
			if strings.TrimSpace(reason) == "" {
				t.Fatal("每一条回填都必须带理由（unknown 时尤其要写清为何判不出）")
			}
			if c.reasonHas != "" && !strings.Contains(reason, c.reasonHas) {
				t.Fatalf("reason=%q 应含 %q", reason, c.reasonHas)
			}
		})
	}
}

// 上游超时在真跑里走的是「推理失败 ⇒ 提前 return」那条路（不经过循环末尾兜底），
// 以前这条路 ExitKind 直接留空 —— 必须同样按证据回填。
func TestRunUpstreamTimeoutNotMaxRounds(t *testing.T) {
	infer := Infer(func(ctx context.Context, model, sysPrompt string, msgs []map[string]any,
		onDelta func(deltaType, text string), tools []map[string]any) (*Response, error) {
		return nil, errUpstreamTimeoutFixture
	})
	res := Run(context.Background(), Config{MaxRounds: 15}, "m", "sys", nil, Deps{Infer: infer})
	if res.ExitKind == "max_rounds" {
		t.Fatalf("上游超时被报成 max_rounds（GAP-20261104-02 回归）：%+v", res)
	}
	if res.ExitKind != "upstream_timeout" {
		t.Fatalf("上游超时应记 upstream_timeout：kind=%q err=%q", res.ExitKind, res.Err)
	}
	if !strings.Contains(res.ExitReason, "上游推理超时") {
		t.Fatalf("ExitReason 要写清凭什么：%q", res.ExitReason)
	}
	if res.Err == "" {
		t.Fatal("Err 仍须保留（异常终止语义不变）")
	}
}

// 正常路径不许被改动：真轮数用尽仍报 max_rounds。
func TestRunTrueMaxRoundsUnchanged(t *testing.T) {
	n := 0
	infer := Infer(func(ctx context.Context, model, sysPrompt string, msgs []map[string]any,
		onDelta func(deltaType, text string), tools []map[string]any) (*Response, error) {
		n++
		return &Response{ToolCalls: []ToolCall{{
			ID: "c" + string(rune('0'+n)), Name: "tool_x",
			Args: map[string]any{"i": n}, RawArgs: `{"i":1}`,
		}}}, nil
	})
	res := Run(context.Background(), Config{MaxRounds: 3}, "m", "sys", nil, Deps{
		Infer: infer,
		Exec: func(ctx context.Context, name string, args map[string]any) (string, string, error) {
			return "out", "1ms", nil
		},
	})
	if res.ExitKind != "max_rounds" {
		t.Fatalf("真轮数耗尽应仍是 max_rounds：kind=%q reason=%q", res.ExitKind, res.ExitReason)
	}
}

// 上游自己超时（本层 roundCtx 没到点）⇒ upstream_timeout，不许记 round_timeout。
func TestRunUpstreamTimeoutAtInferRound(t *testing.T) {
	infer := Infer(func(ctx context.Context, model, sysPrompt string, msgs []map[string]any,
		onDelta func(deltaType, text string), tools []map[string]any) (*Response, error) {
		return nil, errUpstreamDeadlineFixture
	})
	res := Run(context.Background(), Config{MaxRounds: 15, RoundTimeout: 0}, "m", "sys", nil, Deps{Infer: infer})
	if res.ExitKind != "upstream_timeout" {
		t.Fatalf("上游超时应记 upstream_timeout：kind=%q reason=%q", res.ExitKind, res.ExitReason)
	}
	if !strings.Contains(res.ExitReason, "上游推理超时") {
		t.Fatalf("ExitReason 要写清凭什么：%q", res.ExitReason)
	}
}

// 正常路径反证：本层 roundCtx 真到点 ⇒ 仍是 round_timeout（没被这次改动带跑）。
func TestRunLocalRoundTimeoutStillRoundTimeout(t *testing.T) {
	calls := 0
	infer := Infer(func(ctx context.Context, model, sysPrompt string, msgs []map[string]any,
		onDelta func(deltaType, text string), tools []map[string]any) (*Response, error) {
		calls++
		if calls == 1 {
			<-ctx.Done() // 等本层轮超时真的到点
			return nil, ctx.Err()
		}
		return nil, context.DeadlineExceeded // 收尾轮也失败：已标的 round_timeout 不许被覆盖成 unknown
	})
	res := Run(context.Background(), Config{MaxRounds: 15, RoundTimeout: 20 * time.Millisecond}, "m", "sys", nil, Deps{Infer: infer})
	if res.ExitKind != "round_timeout" {
		t.Fatalf("本层轮超时应仍是 round_timeout：kind=%q reason=%q", res.ExitKind, res.ExitReason)
	}
}

// lastToolError —— 兜底归因取的是「停下之前最后一条工具失败」，不是第一串错误。
// 反证同样钉住：全成功（Error 全空）必须回空，否则会把「没失败」写成「有个失败」。
func TestLastToolErrorPicksMostRecent(t *testing.T) {
	traces := []Trace{
		{Name: "tool_a", Error: "旧的失败"},
		{Name: "tool_b", Error: ""}, // 后来成功了 ⇒ 不该被当成「最后一次失败」
		{Name: "tool_c", Error: "最新失败: 404"},
		{Name: "tool_d", Error: ""},
	}
	if got := lastToolError(traces); got != "tool_c: 最新失败: 404" {
		t.Fatalf("应取最近一条工具错误，实得 %q", got)
	}
	if got := lastToolError([]Trace{{Name: "tool_a"}}); got != "" {
		t.Fatalf("没有工具错误时应回空，实得 %q", got)
	}
	if got := lastToolError(nil); got != "" {
		t.Fatalf("空轨迹应回空，实得 %q", got)
	}
}

// loopExitUnknown 的纪律钉死：值必须是 unknown（不是 max_rounds、也不是自然收尾），
// 且原因里必须同时交代「轮次到哪」与两条证据位 —— 少一条就退回黑箱。
func TestLoopExitUnknownCarriesEvidence(t *testing.T) {
	kind, reason := loopExitUnknown(exitEvidence{
		lastRound: 20, lastRoundSeen: 3,
		lastToolErr: "bash: exit status 1",
		termReason:  "请继续",
	})
	if kind != "unknown" {
		t.Fatalf("兜底判不出必须是 unknown（不许冒充 max_rounds）：%q", kind)
	}
	for _, want := range []string{"第 3/20 轮", "最后一条工具错误：bash: exit status 1", "终止器最后一句反馈：请继续"} {
		if !strings.Contains(reason, want) {
			t.Fatalf("原因里缺 %q：%q", want, reason)
		}
	}
}

// 反证：兜底归因**永不**产出 max_rounds —— 只要轮次没真用尽，各种证据组合都只能是 unknown。
func TestUnknownFallbackNeverMaxRounds(t *testing.T) {
	evs := []exitEvidence{
		{lastRound: 20, lastRoundSeen: 0},
		{lastRound: 20, lastRoundSeen: 19},
		{lastRound: 20, lastRoundSeen: 19, lastToolErr: "x: y"},
		{lastRound: 20, lastRoundSeen: 5, termReason: "继续"},
		{lastRound: 0, lastRoundSeen: 7}, // 无上限：MaxToolRounds=0 的无限轮，永远不可能是轮次用尽
	}
	for i, ev := range evs {
		kind, reason := resolveExitKind(ev)
		if kind == "max_rounds" {
			t.Fatalf("case %d：轮次未用尽却报 max_rounds（GAP-20261104-02 回归）：%+v", i, ev)
		}
		if kind != "unknown" {
			t.Fatalf("case %d：判不出时应是 unknown，实得 %q（reason=%q）", i, kind, reason)
		}
	}
}

// 手搓现场（GAP 原文）：**无限轮**（MaxRounds=0、主控 env 无 ZERG_MAX_ROUNDS）+ 只跑 92 秒，
// 却被记成「退出原因：max_rounds」。这里把同一形状钉在 Run 层：
// 无上限 ⇒ 结构上不可能「轮次用尽」，终局必须是具体原因（此形是 no_progress）且带理由。
func TestRunUnlimitedRoundsNeverMaxRounds(t *testing.T) {
	n := 0
	infer := Infer(func(ctx context.Context, model, sysPrompt string, msgs []map[string]any,
		onDelta func(deltaType, text string), tools []map[string]any) (*Response, error) {
		n++
		if len(tools) == 0 { // 收尾轮：内核不带工具来要结论
			return &Response{Content: "收尾：已尽力"}, nil
		}
		// 每轮同工具同参数 ⇒ 无新事实 ⇒ 应由进度门收尾，绝不该落到「轮次用尽」
		return &Response{ToolCalls: []ToolCall{{ID: "c" + string(rune('0'+n)), Name: "tool_read",
			Args: map[string]any{"p": "/tmp/x"}}}}, nil
	})
	res := Run(context.Background(), Config{MaxRounds: 0}, "m", "sys", nil, Deps{
		Infer: infer,
		Tools: []map[string]any{{"type": "function", "function": map[string]any{"name": "tool_read"}}},
		Exec: func(ctx context.Context, name string, args map[string]any) (string, string, error) {
			return "same", "1ms", nil
		},
	})
	if res.ExitKind == "max_rounds" {
		t.Fatalf("无限轮却报 max_rounds（GAP-20261104-02 手搓现场复现）：rounds=%d reason=%q", len(res.Traces), res.ExitReason)
	}
	if res.ExitKind == "" {
		t.Fatal("终局必须回填，不许留空")
	}
	if res.ExitKind == "unknown" && strings.TrimSpace(res.ExitReason) == "" {
		t.Fatal("unknown 必须带理由（否则归因仍是黑箱）")
	}
}
