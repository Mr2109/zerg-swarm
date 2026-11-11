// no_text_gate.go —— 「一直在调工具、却一句话不说」的收口闸（GAP-20261109-10 / 12）。
//
// 病（实测两例，都不是模型"不行"）：
//
//	· chat_20261109_131041_646a35：34 轮 / 206 次工具调用 / 正文 0 字，被 7 分钟墙钟掐断；
//	· Mr2109 深度勘察：finish_reason=length ⇒ 思考把输出额度吃光，正文零字（今天三次）。
//
// 为什么既有两道闸接不住：
//
//	· progressGate（NoProgressRoundLimit=6）判的是「同工具+同参数重复」——
//	  而实测量空转恰恰是**每次读不同文件**（206 次调用没有一次重复）⇒ 按它的定义这叫「有新事实」；
//	· final_answer_gate 只在**终轮**判（本轮零工具调用），空转根本走不到终轮。
//
// 两条新闸的分工（都不猜模型意图，只判本层可知的事实）：
//
//	① 正文闸：连续 K 轮「有工具调用 + 正文为空」⇒ 下一发**硬禁工具**，并要它交正文；
//	② 截断重跑：finish_reason=length 且正文为空 ⇒ 补一发「不许推理，只交结论」。
//
// 两条都以「一次」为上限（noTextNudged / truncRetried）—— 闸是为了收口，不是为了造死循环。
package loopcore

import (
	"fmt"
	"unicode"
)

// NoTextRoundLimit —— 连续多少轮「只调工具不说话」就判「跑偏了」。
//
// 20 是量出来的，不是拍的（两侧都有读数）：
//
//	· 正常链的上界：实测正常勘察 3–8 轮；既有「十步任务压缩」判据里的工具轨迹是 13–14 次
//	  （设 8 会在那种合法长链上误杀 —— 第一版就是 8，TestCompact10StepTaskSurvivesCompaction 当场红）；
//	· 空转的读数：GAP-20261109-10 那趟是 34 轮 / 206 次调用 / 正文 0 字。
//
// 20 落在「合法长链 ≤14」与「空转 34+」之间。
const NoTextRoundLimit = 20

// NoTextHint —— 正文闸注入的那一发（逐字固定，判据件钉着）。
//
// 三条纪律（与 ForcedAnswerHint 同源）：
//
//	· 首句写明来源是系统、不是用户的新要求（否则模型把它读成用户的命令）；
//	· 明说「不再提供工具」——这一发是真的不带工具（系统硬禁），不是吓唬；
//	· 明确要什么（查到了什么 / 结论 / 哪里没查到），✗ 只说「停手」。
const NoTextHint = "（【系统提示 · 不是用户的新要求】最近若干轮你在持续调用工具，但正文一直是空的。）" +
	"（这一轮起系统**不再提供任何工具**。请只依据已经拿到的事实，直接写出最终回答：查到了什么 / 结论是什么 / 哪里没查到。不要继续推理，也不要再要工具。）"

// NoReasoningHint —— 零正文截断后补的那一发。
//
// 为什么这么写：finish_reason=length 的根因是**思考吃光了输出额度**，
// 所以这一发必须显式禁推理（"不要推理 / 不要解释过程"），否则同样的额度会被再吃一遍。
const NoReasoningHint = "（【系统提示 · 不是用户的新要求】上一发因为思考耗尽输出额度被截断，正文是空的。）" +
	"（请**不要推理、不要复述过程**，直接用一两句话写出你已查到的结论；没查到就直说没查到。）"

// noTextHintMsg —— 注入「先交正文」那一发（角色与 ForcedAnswerHint 同口径：user）。
func noTextHintMsg() map[string]any {
	return map[string]any{"role": "user", "content": NoTextHint}
}

// NoTextWithdrawSuffix —— 收回工具时**补一句原因**。
//
// 为什么必须写：撤工具是系统动作，模型那一发只看到一个空工具列表，
// 于是把自己的中断解释成「本轮没有工具可以用」——父代看到的就是一句
// 查不出归属的话（实测 E2a/E3a 两路都这样交回，看起来像模型在找借口）。
// 写清原因后，它能如实转述「被正文闸收回」，父代才知道该修系统还是改任务。
const NoTextWithdrawSuffix = "（**本次工具是被系统收回的**：原因 = 连续 %d 轮只调工具、正文为空，触发了正文闸。" +
	"若任务尚未完成，请在回答结尾如实写一句「因系统按正文闸收回工具而中断」，✗ 谎称已完成或谎称没有工具。）"

// noTextHintMsgWithReason —— 带原因的正文闸那一发（文字与 noTextHintMsg 同源，只多末尾一句）。
func noTextHintMsgWithReason(streak int) map[string]any {
	return map[string]any{"role": "user", "content": NoTextHint + fmt.Sprintf(NoTextWithdrawSuffix, streak)}
}

// noReasoningHintMsg —— 注入「只交结论」那一发。
func noReasoningHintMsg() map[string]any {
	return map[string]any{"role": "user", "content": NoReasoningHint}
}

// meaningfulLen —— 「有效正文」的字符数（两闸共用一处口径，✗ 两边各写一遍）。
//
// 为什么不能只用 strings.TrimSpace（双路复核实测的三个绕过点）：
//
//	· 填充符：正文只写「…」「。」「-」时 TrimSpace 判**非空** ⇒ 计数清零 ⇒ 闸永远不响；
//	· 零宽符：U+200B / U+FEFF 这类格式字符不是 unicode.IsSpace ⇒ TrimSpace 剥不掉；
//	· 控制符：\u0000–\u001F 同理。
//
// 口径：剥掉空白 / 零宽 / 控制 / 纯标点之后，还剩几个字符 —— 剩 0 就是「没说话」。
func meaningfulLen(s string) int {
	n := 0
	for _, r := range s {
		switch {
		case unicode.IsSpace(r), unicode.IsControl(r):
			continue
		case r == '\u200b', r == '\u200c', r == '\u200d', r == '\u2060', r == '\ufeff':
			continue
		case unicode.IsPunct(r), unicode.IsSymbol(r):
			continue // 纯标点/符号填充（… 。 - * ---- ）不算正文
		}
		n++
	}
	return n
}

// MeaningfulTextMin —— 「算说了话」的下限（字符数）。
//
// 取 2：一个字的结论（「无」「否」）也该被认，但单个标点/字母噪声不算。
const MeaningfulTextMin = 2

// 两闸各自的重试上限（✗ 无限：闸是为了收口，不是造死循环）。
// 为什么是 2 而不是 1 —— 双路复核逐条点出「一生一次」会白丢机会：
// 补轮自己也可能被截断 / 返回 error / 正文纯空白（三种都实测）；
// 第二次仍不成就交给既有 no_conclusion 路径如实报白。
const (
	maxNoTextNudges = 2
	maxTruncRetries = 2
)

// hasMeaningfulText —— 这一发是不是真的交了正文。
func hasMeaningfulText(s string) bool { return meaningfulLen(s) >= MeaningfulTextMin }
