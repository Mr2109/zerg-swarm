// Package budget —— 工具回执分层阈值（**全仓唯一真源**）。
//
// 为什么要这一档（设计稿 v0.3 §4.1）：
//
//	对话侧给模型看工具输出时，按体量分三档处理：
//	  · ≤ 2000 字符：原样透传（grep 结果 / gap show / 命令 rc —— 答案本身就是内容）
//	  · 2001~8000：给骨架（符号名 + 行号 + 签名）+ 取件口，正文留盘上
//	  · > 8000：骨架 + 首尾各 N 行 + 取件口，并明确告知「正文未全给」
//
// ★ 为什么 TierSkeletonChars = 8000，不是别的数：
//
//	对齐 chat 侧**现有的**单次落盘阈值（`core/internal/loopcore/run.go:476` 注释逐字：
//	「单次限额（chat 侧 8000 字符 + 落盘）管不住**累计**」）。
//	这是**沿用既有口径**，不是随手取的 —— ✗ 不要改成 15000 或任何「看起来更大」的数：
//	设计稿 v0.2 曾误写 15000，那是把 `web_extract` 的工具参数名当成了仓里常量（v0.3 §0.1 已更正）。
//
// ★ 为什么单独成包（不放在 loopcore）：
//
//	阈值要被 loopcore（运行时引擎）与 chat / obs 两侧共用，而 **loopcore 不能被它们 import**
//	（证据：core/internal/obs/redact/summary.go:33）。放 loopcore 就只有引擎取得到，
//	第二处必然另写一份硬编码 ⇒ 两套阈值必然漂。所以放这里，两侧都 import 本包。
package budget

const (
	// TierPassthroughChars —— ≤ 此值的回执原样透传。
	TierPassthroughChars = 2000

	// TierSkeletonChars —— (TierPassthroughChars, 此值] 给骨架；> 此值给骨架 + 首尾。
	// 取 8000 的理由见包注释（对齐 chat 侧单次落盘阈值）。
	TierSkeletonChars = 8000

	// TierHeadTailLines —— 长文档给首尾各多少行。
	TierHeadTailLines = 20
)

// 三档的档名（闭集）。用常量而不是散落字面量，避免各处拼错。
const (
	TierNamePassthrough = "passthrough" // 原样透传
	TierNameSkeleton    = "skeleton"    // 骨架
	TierNameLong        = "long"        // 长文（骨架 + 首尾）
)

// TierOf —— 按字符数判档（纯函数，可测）。
//
// 边界口径：**含等于**。
//   - n <= TierPassthroughChars        ⇒ passthrough
//   - n <= TierSkeletonChars           ⇒ skeleton
//   - 其余                              ⇒ long
//
// 负数按 0 处理（不 panic：调用方可能传 len() 之外的估算值）。
func TierOf(n int) string {
	if n <= TierPassthroughChars {
		return TierNamePassthrough
	}
	if n <= TierSkeletonChars {
		return TierNameSkeleton
	}
	return TierNameLong
}
