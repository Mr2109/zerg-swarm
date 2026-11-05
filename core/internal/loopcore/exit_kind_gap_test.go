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
