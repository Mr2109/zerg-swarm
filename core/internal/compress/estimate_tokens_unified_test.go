package compress_test

import (
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/chatlog"
	"github.com/Mr2109/zerg-swarm/core/internal/compress"
)

// estimate_tokens_unified_test.go —— 「中文 token 估算唯一实现」的判据件（四组）。
//
// 被测真源 = compress.EstimateTokens（policy.go）。本件**不重写分档**，只钉读数与调用点一致性：
//
//	① TestUnifiedTokens_AllCallSitesAgree —— 同一段中文在所有调用点算出**同一个值**
//	   （真源 vs chatlog；chat 与 cmd/zerg 影响卡各在自己包里有一件同形对拍）；
//	② TestUnifiedTokens_ASCIIReadings —— ASCII 段读数，**并量化与旧口径的差**；
//	③ TestUnifiedTokens_MixedStable —— 中英混排稳定（确定性 + 拼接取整界）；
//	④ TestUnifiedTokens_Boundaries —— 空串 / 纯空格 / emoji 等边界。
//
// ★ 本表是**冻结读数**：改算法必须同批改这里，并在 compress.EstimateTokens 的注里写清新依据。

type tokCase struct {
	name string
	in   string
	want int
}

func tokCases() []tokCase {
	return []tokCase{
		{"CJK 200 字", strings.Repeat("中文", 100), 200},
		{"CJK 4 字", "中文分词", 4},
		{"中英混排", "压缩阈值与上下文预算：token estimation drift 同一段中文在不同地方算出的数不同，压缩阈值跟着飘。", 41},
		{"ASCII 44 字符", "the quick brown fox jumps over lazy dog 1234", 11},
		{"ASCII 5 字符", "abcde", 1},
		{"emoji", "测试🙂😀", 4},
		{"纯空格 3", "   ", 1},
		{"空串", "", 0},
	}
}

// ① 同一段中文在所有调用点算出同一个值。
func TestUnifiedTokens_AllCallSitesAgree(t *testing.T) {
	for _, c := range tokCases() {
		canon := compress.EstimateTokens(c.in)
		if canon != c.want {
			t.Fatalf("%s：唯一真源读数 %d ≠ 冻结值 %d（改算法须同批改本表并写依据）", c.name, canon, c.want)
		}
		if got := chatlog.EstimateTokens(c.in); got != canon {
			t.Errorf("%s：chatlog.EstimateTokens=%d ≠ 真源 %d（仍有两套算法）", c.name, got, canon)
		}
		if chatlog.EstimateTokens(c.in) != compress.EstimateTokens(c.in) {
			t.Errorf("%s：chatlog 与真源不同源", c.name)
		}
	}
}

// ② ASCII 段读数 —— 并量化与旧口径的差。
//
// 真源口径：ASCII 4 字符 / token（**下取整**），全串非空且不足 4 字符时抬到 1（不许 0 token）。
//
// 旧口径对比（同一批输入）：
//
//	· 旧 chat.estimateTokens：ascii/4（下取整，**无抬底**）⇒ n=1..3 得 0，与真源差 1；
//	  其余 n 与真源**逐字相同**（这一档统一前后零差异）。
//	· 旧 chatlog.EstimateTokens：(ascii+3)/4（**上取整**）⇒ n=5 得 2、n=7 得 2，真源 1（差 1）；
//	  n=4/8/40/44 两者相同。
//	· 旧 impactTokenEstimate 保守口径：(rest+3)/4（上取整）⇒ 与旧 chatlog 同形同差。
//
// ⇒ 统一后 ASCII 一律下取整：余数非 0 时旧 chatlog / 旧 impact 会比真源多 1 token。
func TestUnifiedTokens_ASCIIReadings(t *testing.T) {
	cases := map[int]int{0: 0, 1: 1, 3: 1, 4: 1, 5: 1, 7: 1, 8: 2, 40: 10, 44: 11}
	for n, want := range cases {
		got := compress.EstimateTokens(strings.Repeat("a", n))
		if got != want {
			t.Errorf("ASCII %d 字符：%d ≠ 期望 %d（4 字符/token 下取整 · 非空抬底 1）", n, got, want)
		}
	}
	// 旧 chatlog 的上取整改法在这里看得最清楚：5 字符旧 2、新 1。
	if got, old := compress.EstimateTokens("abcde"), (5+3)/4; got != 1 || old != 2 {
		t.Errorf("ASCII 5 字符：新 %d（旧 chatlog 上取整 %d）—— 两口径必须能分辨", got, old)
	}
}

// ③ 中英混排稳定：确定性（连算同值）+ 分段与拼接的取整差 ≤ 1。
func TestUnifiedTokens_MixedStable(t *testing.T) {
	in := "压缩阈值 context budget 原文 keep 最近 20 条 · tokens_before/after 同源 estimation"
	first := compress.EstimateTokens(in)
	for i := 2; i <= 4; i++ {
		if got := compress.EstimateTokens(in); got != first {
			t.Fatalf("混排第 %d 次读数 %d ≠ 首次 %d（估算必须确定性）", i, got, first)
		}
		if got := chatlog.EstimateTokens(in); got != first {
			t.Fatalf("混排第 %d 次：chatlog %d ≠ 真源 %d", i, got, first)
		}
	}
	a, b := "中文压缩阈值预算", "context budget window"
	if d := compress.EstimateTokens(a+b) - (compress.EstimateTokens(a) + compress.EstimateTokens(b)); d < -1 || d > 1 {
		t.Errorf("分段求和与拼接的差 %d 超出 ±1 分档取整界", d)
	}
	if (compress.EstimateTokens(a) + compress.EstimateTokens(b)) <= 0 {
		t.Errorf("混排读数落到 0（中文段被漏算）")
	}
}

// ④ 边界：空串 / 纯空格 / emoji（含 ZWJ 组合 / 与 CJK 混排）。
func TestUnifiedTokens_Boundaries(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want int
	}{
		{"空串", "", 0},
		{"单空格", " ", 1},
		{"制表/换行/回车/空格", "\t\n\r ", 1},
		{"全角空格 ×2", "\u3000\u3000", 2},
		{"单 emoji", "🙂", 1},
		{"ZWJ 家庭 emoji（7 rune）", "👨‍👩‍👧‍👦", 7},
		{"emoji + CJK", "故障🙂复盘", 5},
		{"BOM", "\ufeff", 1},
	}
	for _, c := range cases {
		if got := compress.EstimateTokens(c.in); got != c.want {
			t.Errorf("%s：%d ≠ 期望 %d", c.name, got, c.want)
		}
		if got := chatlog.EstimateTokens(c.in); got != c.want {
			t.Errorf("%s：chatlog %d ≠ 期望 %d", c.name, got, c.want)
		}
	}
	// 空串必须严格 0（抬底规则只对**非空**串生效，否则空会话会被算成 1 token）。
	if n := compress.EstimateTokens(""); n != 0 {
		t.Fatalf("空串 = %d token，必须 0", n)
	}
}
