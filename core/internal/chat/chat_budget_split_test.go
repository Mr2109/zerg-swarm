package chat

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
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
		capEnv    string // 可选：钉死思考上限（验"切分算法"的用例用，与"上限来源"解耦）
		promptB   int
		wantMax   int
		wantThink int
		wantBody  int
		wantWorst int
		wantErr   bool
	}{
		// ★ 2026-11-17：ctx 现在有「注册表 / 适配器镜像」两档兜底 ⇒ 这四格不再回落 16384 平顶，
		// 改由「三格恒等式」判（wantMax=0 ⇒ 不钉死绝对值，只查 max == 思考上限 + 正文可得 且正文不低于下限）。
		// ★ 2026-11-24 口径（Mr2109 定）：思考上限 = **ctx 的 10%**（262144→26214；524288→52428）。
		{"example-35b-v2·思考上限 = ctx 的 10%", "example-35b-v2", "", "", 4000, 0, 26214, 0, 0, false},
		{"qwen3.8·同上（ctx 已按部署纠正为 262144）", "Qwen3.8-27B", "", "", 4000, 0, 26214, 0, 0, false},
		{"gemma·非思考型全给正文", "gemma-4-26B", "", "", 4000, 0, 0, 0, 0, false},
		{"deepseek·ctx 524288 ⇒ 上限 52428", "deepseek-r1", "", "", 4000, 0, 52428, 0, 0, false},
		// 以下四例验的是「上限与正文下限怎么互相让位」⇒ 上限钉死，与来源解耦
		{"ctx 已知·正常只收窄总额", "example-35b-v2", "32768", "4096", 4 * 24000, 5492, 1396, 4096, 1396, false},
		{"ctx 紧·正文下限吃掉思考（引擎上限改不了）", "example-35b-v2", "32768", "4096", 4 * 23500, 5992, 1896, 4096, 1896, false},
		{"ctx 已知·极紧 ⇒ 正文下限降级、思考让位", "example-35b-v2", "32768", "4096", 4 * 27000, 2492, 0, 2492, 0, false},
		{"提示超窗 ⇒ 拒发（fail-closed）", "example-35b-v2", "32768", "4096", 4 * 30000, 0, 0, 0, 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.capEnv != "" {
				t.Setenv("ZERG_ENGINE_THINK_CAP", tc.capEnv)
			} else {
				t.Setenv("ZERG_ENGINE_THINK_CAP", "")
			}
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
			if tc.wantMax > 0 {
				if p.MaxTokens != tc.wantMax || p.ThinkCap != tc.wantThink || p.BodyRoom != tc.wantBody || p.BodyWorst != tc.wantWorst {
					t.Fatalf("档位不符: got max=%d think=%d body=%d worst=%d, want max=%d think=%d body=%d worst=%d (plan=%+v)",
						p.MaxTokens, p.ThinkCap, p.BodyRoom, p.BodyWorst, tc.wantMax, tc.wantThink, tc.wantBody, tc.wantWorst, p)
				}
			} else {
				// 不钉绝对值：只查三格恒等式与思考上限（这两条才是本用例要守的不变量）
				if p.MaxTokens != p.ThinkCap+p.BodyRoom {
					t.Fatalf("三格恒等式破了: max=%d != 思考上限 %d + 正文可得 %d (plan=%+v)",
						p.MaxTokens, p.ThinkCap, p.BodyRoom, p)
				}
				if p.ThinkCap != tc.wantThink {
					t.Fatalf("思考上限不符: got %d, want %d (plan=%+v)", p.ThinkCap, tc.wantThink, p)
				}
			}
			if p.BodyRoom < p.BodyFloor {
				t.Fatalf("正文可得 %d < 正文下限 %d ⇒ 思考把正文吃掉了", p.BodyRoom, p.BodyFloor)
			}
			if p.MaxTokens != p.ThinkCap+p.BodyRoom {
				t.Fatalf("总额度 %d ≠ 思考 %d + 正文 %d（三格账不平）", p.MaxTokens, p.ThinkCap, p.BodyRoom)
			}
			// 正文最坏 = 总额 − max(账面思考, 引擎硬上限)：引擎侧截断客户端改不了，这一格必须如实。
			eff := p.ThinkCap
			if cp := chatEngineThinkCapFor(tc.model); cp > eff {
				eff = cp
			}
			want := p.MaxTokens - eff
			if want < 0 {
				want = 0
			}
			if p.BodyWorst != want {
				t.Fatalf("正文最坏 %d ≠ max_tokens %d − max(思考 %d, 引擎 %d) = %d", p.BodyWorst, p.MaxTokens, p.ThinkCap, eff, want)
			}
			// 正文最坏低于下限 ⇒ 必须点名叫「引擎上限改不了」，不许拿账面数字冒充保障。
			if p.BodyWorst < p.BodyFloor && !strings.Contains(p.Note, "引擎") {
				t.Fatalf("正文最坏 %d < 下限 %d，却没点名引擎侧上限: note=%q", p.BodyWorst, p.BodyFloor, p.Note)
			}
		})
	}
}

// TestChatEngineThinkCapMirrorMatchesAdapters — 镜像漂移守卫（GAP-20261029-12 判据①）。
//
// core 与 agent 是两个 module（不能 import），镜像只能靠对表：直接读适配器源码里的
// `--reasoning-budget` 真值，与 chatEngineThinkCapFor 逐族比对。
// 失效方式（2026-11-05 实证）：适配器已改 4096、本文件仍写 256 ⇒ 预算把「正文可得」记大 3840
// token，紧 ctx 下正文实际被思考挤短，正是本缺口的形状。
func TestChatEngineThinkCapMirrorMatchesAdapters(t *testing.T) {
	cases := []struct{ file, model string }{
		{"example-35b-v2", "example-35b-v2"},
		{"qwen38flash", "Qwen3.8-27B"},
		{"k2horizon", "example-moe-36b"},
	}
	re := regexp.MustCompile(`--reasoning-budget",\s*"(\d+)"`)
	dir := filepath.Join("..", "..", "..", "agent", "internal", "modeladapter")
	for _, tc := range cases {
		b, err := os.ReadFile(filepath.Join(dir, tc.file+".go"))
		if err != nil {
			if os.IsNotExist(err) {
				t.Skipf("拿不到适配器源码（%v）⇒ 本判据无锚，不猜", err)
			}
			t.Fatalf("读适配器 %s 失败: %v", tc.file, err)
		}
		m := re.FindSubmatch(b)
		if m == nil {
			t.Fatalf("%s 里找不到 --reasoning-budget 声明（判据失锚，可能改了写法）", tc.file)
		}
		want, perr := strconv.Atoi(string(m[1]))
		if perr != nil {
			t.Fatalf("%s 的 --reasoning-budget 值不可解析: %q", tc.file, m[1])
		}
		got := chatEngineThinkCapFor(tc.model)
		// ★ 2026-11-24 口径变更（Mr2109 定）：思考上限 = **模型最大上下文的 10%**。
		//   ⇒ 常量镜像退为「ctx 未知时」的兜底；已知 ctx 时以 10% 为准（可被环境/部署注册表覆盖）。
		if ctx, _ := chatCtxWindowFor(tc.model); ctx > 0 {
			if wantPolicy := ctx / 10; got != wantPolicy {
				t.Fatalf("统一口径（ctx 的 10%%）未生效：%s ⇒ 记 %d，应为 %d（ctx=%d）",
					tc.model, got, wantPolicy, ctx)
			}
			if got > want {
				t.Logf("提示：%s 的 10%% 口径(%d) > 适配器常量(%d) ⇒ 上限放宽，由部署注册表压回", tc.model, got, want)
			}
			continue
		}
		if got != want {
			t.Fatalf("镜像漂移（ctx 未知，走兜底）：%s ⇒ 记 %d，适配器声明 %d", tc.model, got, want)
		}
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

// TestChatBudgetLogLine — 可观测：一行里必须同时出现「思考上限」「正文可得」「正文最坏」。
func TestChatBudgetLogLine(t *testing.T) {
	p, err := chatBudgetFor("example-35b-v2", 4000)
	if err != nil {
		t.Fatalf("算预算失败: %v", err)
	}
	line := p.String()
	// ★ 2026-11-17：ctx 现在有注册表/适配器兜底 ⇒ 不再钉死 16384 平顶；
	// 本用例守的是「一行里五格都在、且数字与 plan 自洽」（语义不变量在 SplitPerModel 里查）。
	for _, want := range []string{
		fmt.Sprintf("思考上限=%d", p.ThinkCap),
		fmt.Sprintf("正文下限=%d", p.BodyFloor),
		fmt.Sprintf("正文可得=%d", p.BodyRoom),
		fmt.Sprintf("正文最坏=%d", p.BodyWorst),
		fmt.Sprintf("max_tokens=%d", p.MaxTokens),
	} {
		if !strings.Contains(line, want) {
			t.Fatalf("观测行缺 %q: %s", want, line)
		}
	}
}
