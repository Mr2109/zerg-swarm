// truncation.go — 「成稿被截断 / 被闸下的稿被丢」的两枚**可见标记**（本单 C-1/C-2）
//
// 症状（实测 · 会话 chat_20261029_004117_163ab0 · 2026-10-29 00:41–00:45）：
// 模型真写了成稿，DB（~/.zerg-chat/chat.db messages.content）只落了 **557 字符**，断在
// 「7. `zerg chat ls [--archived] [--source 名」半个词上；Q2/Q3 根本没写。同一发的网关日志
// 逐字给出 `predicted_n=4096`（== chat.MaxTokens 默认 4096）⇒ 上游 `finish_reason=length`。
//
// 为什么没人看得见：`chat.Infer/InferStream` 把上游原值抄进 `InferResult.Finish`，
// loopcore 的适配器也照样转进 `Response.Finish` —— 但**内核从来不读它**（本单改前
// `grep -n '\.Finish' core/internal/loopcore/*.go`（非测试）零命中）⇒ 截断对调用方与用户
// 都是隐形的：正文就是半句话，没有任何标记。
//
// 纪律（与 loopcore 既有标注同一套）：
//   - 标在**正文里**（人面与机器面都能读），且**幂等**（同一段不会被打两遍）；
//   - **空正文不加料**（既有契约「空产出 ⇒ 原样返回」由 output_claims_test/gap15 钉着）；
//   - 只标注、不改终局名（不新造状态名：ExitKind 仍是 natural/max_rounds/…）。
package loopcore

import "strings"

// TruncatedMark — 机器可读标记（`finish_reason=length` 原值，便于 grep/断言）。
const TruncatedMark = "finish_reason=length"

// TruncatedNote — 人面说明：**已截断**（内容没丢，但只到模型写出来的那一截）。
func TruncatedNote() string {
	return "（⚠ 已截断：本轮输出撞到上游上限（" + TruncatedMark + "）——上面这段是模型实际写出的全部，后半截没有生成；" +
		"已写出的内容一字未删。要完整结论请再发一次（单轮上限见 chatMaxOutputTokens / ZERG_CHAT_MAX_TOKENS）。）"
}

// IsTruncatedFinish — 上游收尾原因是不是「长度截断」。
//
// 只认逐字 `length`（大小写不敏感）：openai 兼容面里 `stop`/`tool_calls`/`null` 都不是截断，
// ✗ 不猜别的方言（猜错会给正常终答加假标）。
func IsTruncatedFinish(finish string) bool {
	return strings.EqualFold(strings.TrimSpace(finish), "length")
}

// TruncationOnlyNote — **零正文 + 截断**时的说明（没有正文可标，但事实必须报白）。
//
// 为什么必须有这一支：实测（2026-10-29 本单负控 · ZERG_CHAT_MAX_TOKENS=64）整轮 64 token
// 全被思考段吃掉 ⇒ 正文为空、`finish_reason=length`、ExitKind=no_conclusion ⇒ 用户看到的是
// 「什么都没有」，与「模型没查到」同形。这里只报**事实**（被截断、正文没写出来），
// ✗ 不编任何结论文字 —— 「空产出不加料」的契约仍由 Finish=stop 的那一支守着。
func TruncationOnlyNote() string {
	return "（⚠ 已截断：本轮输出撞到上游上限（" + TruncatedMark + "），**模型没吐出任何正文**——" +
		"额度被思考段吃光了。这不是「没有结论」，而是「没写完」：请重发一次，或提高单轮上限（ZERG_CHAT_MAX_TOKENS）。）"
}

// AppendTruncationNote — 给非空正文补「已截断」标（空正文/已标过 ⇒ 原样返回）。
func AppendTruncationNote(content string) string {
	if strings.TrimSpace(content) == "" || strings.Contains(content, TruncatedMark) {
		return content
	}
	return content + "\n\n" + TruncatedNote()
}

// DraftKeptMark — 机器可读标记：交付的是**被闸下的草稿**（未成稿），不是结论。
const DraftKeptMark = "draft_not_final"

// DraftKeptNote — 人面说明：这一版没成稿，但已有内容一字未丢。
//
// 为什么需要它：`forced_answer` 闸判「本轮正文是下一步打算、不算交付」，旧版把正文从
// `Content` 抹成 `""`、寄存在局部变量里等循环尾巴补回来 —— 一旦走的是中途出口
// （推理报错 `res.Err` 早退、补轮又空产出），那份稿子就彻底丢了（DB 里留过 content=""）。
// 现在草稿留在 `Content`（结构上不可能丢），代价只是它可能**不是结论** ⇒ 用这枚标如实说明。
func DraftKeptNote() string {
	return "（⚠ 未成稿：这段正文被判为「下一步打算」而不是结论（forced_answer），循环没拿到更完整的一版；" +
		"以上是**已有内容**原样保留，未覆盖的部分没写 · " + DraftKeptMark + "）"
}

// AppendDraftKeptNote — 给非空草稿补「未成稿」标（空正文/已标过 ⇒ 原样返回）。
func AppendDraftKeptNote(content string) string {
	if strings.TrimSpace(content) == "" || strings.Contains(content, DraftKeptMark) {
		return content
	}
	return content + "\n\n" + DraftKeptNote()
}

// DraftDeliveryNotice —— ★ 2026-12-10（设计稿 v0.4 · D4）：半成品交付时**正文首行**的统一标注。
// 消费端（父代理 / UI / 回执）据此区分「终答」与「被中断的半成品」，✗ 不得归档为终答。
const DraftDeliveryNotice = "（不完整 · draft_not_final：本轮被中断，以下是已产出的半成品，不是结论）\n\n"
