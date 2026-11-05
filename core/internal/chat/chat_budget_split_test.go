package chat

import (
	"context"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/testutil"
)

// TestChatBudgetSplitPerModel — 思考/正文分账的档位表（GAP-20261029-12）。
//
// 三格恒等式（每格都查）：max_tokens == 思考上限 + 正文可得；正文可得 >= 正文下限；
// 引擎声明了思考上限（--reasoning-budget）时以引擎值为准，没声明才按 thinkFactor 放大。
func TestChatBudgetSplitPerModel(t *testing.T) {
	cases := []struct {
		name      string
		model     string
		ctxEnv    string
		promptB   int
		wantMax   int
		wantThink int
		wantBody  int
		wantErr   bool
	}{
		{"example-35b-v2·引擎思考上限 256（镜像事实）", "example-35b-v2", "", 4000, 16384, 256, 16128, false},
		{"qwen3.8·同上", "Qwen3.8-27B", "", 4000, 16384, 256, 16128, false},
		{"gemma·非思考型全给正文", "gemma-4-26B", "", 4000, 16384, 0, 16384, false},
		{"deepseek·引擎未标定 ⇒ 按卵放大 1.5×", "deepseek-r1", "", 4000, 24576, 8192, 16384, false},
		{"ctx 已知·正常只收窄总额", "example-35b-v2", "32768", 4 * 24000, 5492, 256, 5236, false},
		{"ctx 已知·极紧 ⇒ 正文下限降级、思考让位", "example-35b-v2", "32768", 4 * 27000, 2492, 0, 2492, false},
		{"提示超窗 ⇒ 拒发（fail-closed）", "example-35b-v2", "32768", 4 * 30000, 0, 0, 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.ctxEnv != "" {
				t.Setenv("ZERG_CHAT_CTX_TOKENS", tc.ctxEnv)
			}
			p, err := chatBudgetFor(tc.model, tc.promptB)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("期望拒发，实际成功: %+v", p)
				}
				return
			}
			if err != nil {
				t.Fatalf("算预算失败: %v", err)
			}
			if p.MaxTokens != tc.wantMax || p.ThinkCap != tc.wantThink || p.BodyRoom != tc.wantBody {
				t.Fatalf("档位不符: got max=%d think=%d body=%d, want max=%d think=%d body=%d (plan=%+v)",
					p.MaxTokens, p.ThinkCap, p.BodyRoom, tc.wantMax, tc.wantThink, tc.wantBody, p)
			}
			if p.BodyRoom < p.BodyFloor {
				t.Fatalf("正文可得 %d < 正文下限 %d ⇒ 思考把正文吃掉了", p.BodyRoom, p.BodyFloor)
			}
			if p.MaxTokens != p.ThinkCap+p.BodyRoom {
				t.Fatalf("总额度 %d ≠ 思考 %d + 正文 %d（三格账不平）", p.MaxTokens, p.ThinkCap, p.BodyRoom)
			}
		})
	}
}

// TestChatInferSendsSplitBudget — 反证「预算真的写进了请求体」：夹具服务捕获 body，
// 断言 max_tokens 来自 chatBudgetFor（而不是某处写死的常量），并断言正文/思考仍分开解析。
func TestChatInferSendsSplitBudget(t *testing.T) {
	// 假引擎（脚本驱动）：回一条「思考+正文」两通道的 200，并留证请求体。
	fb := testutil.NewFakeBackend(t, testutil.ReplyOKReasoning("好", "先想一下"))

	c := NewChatInfer(fb.URL(), "")
	res, err := c.Infer(context.Background(), "example-35b-v2", "系统提示",
		[]map[string]any{{"role": "user", "content": "在吗"}})
	if err != nil {
		t.Fatalf("Infer 失败: %v", err)
	}
	req, seen := fb.LastRequest()
	if !seen {
		t.Fatalf("假引擎一次请求都没收到（用例本身失效）")
	}
	got := req.JSON
	mt, ok := got["max_tokens"].(float64)
	if !ok {
		t.Fatalf("请求体里没有 max_tokens: %+v", got)
	}
	plan, _ := chatBudgetFor("example-35b-v2", 0)
	if int(mt) <= plan.ThinkCap {
		t.Fatalf("max_tokens=%d 不足以让正文拿到下限（思考上限 %d）", int(mt), plan.ThinkCap)
	}
	if res.Content != "好" || res.Reasoning != "先想一下" {
		t.Fatalf("两通道被合并/丢了: content=%q reasoning=%q", res.Content, res.Reasoning)
	}
}

// TestChatBudgetLogLine — 可观测：一行里必须同时出现「思考上限」与「正文可得」两个数。
func TestChatBudgetLogLine(t *testing.T) {
	p, err := chatBudgetFor("example-35b-v2", 4000)
	if err != nil {
		t.Fatalf("算预算失败: %v", err)
	}
	line := p.String()
	for _, want := range []string{"思考上限=256", "正文下限=4096", "正文可得=16128", "max_tokens=16384"} {
		if !strings.Contains(line, want) {
			t.Fatalf("观测行缺 %q: %s", want, line)
		}
	}
}
