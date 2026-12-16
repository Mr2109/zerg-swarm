// 包 untrusted 实现「脑读到的一切外部内容默认不可信」的硬隔离。
//
// 规则：网页、他机回执、子对话产出等外部内容默认 untrusted；未签的外部指令
// 不得驱动高危动作。本机人签（SrcLocal）视为可信，不贴标签。
package untrusted

import "strings"

// Source 标注外部内容的来源。
type Source string

// 各来源常量。SrcLocal 为本机人签，视为可信。
const (
	SrcWeb      Source = "web"
	SrcRemote   Source = "remote"
	SrcSubAgent Source = "subagent"
	SrcLocal    Source = "local"
	SrcMemory   Source = "memory"
)

// Tag 给外部内容打上 untrusted 标签。
//
// 除 SrcLocal（本机人签，可信）外，其余来源均返回
// "[untrusted:<src>]\n" + body 的前缀标记。
func Tag(src Source, body string) string {
	if src == SrcLocal {
		return body
	}
	return "[untrusted:" + string(src) + "]\n" + body
}

// Action 描述一个待判定是否允许执行的动作。
//
// Risk 为闭集：low（低危）| high（高危）。
type Action struct {
	Name string
	Risk string
}

// Guards 判定一个带标签的内容能否驱动指定动作。
//
//   - 非 untrusted 内容：放行。
//   - untrusted 且 high：拦截，理由点名「外部内容不得驱动高危动作」并附动作名。
//   - untrusted 且 low：放行，理由注明「低危动作允许，但引用需标注来源」。
func Guards(tagged string, a Action) (allow bool, why string) {
	if !strings.HasPrefix(tagged, "[untrusted:") {
		return true, "可信内容，动作允许"
	}
	switch a.Risk {
	case "high":
		return false, "外部内容不得驱动高危动作：" + a.Name
	default:
		return true, "低危动作允许，但引用需标注来源"
	}
}
