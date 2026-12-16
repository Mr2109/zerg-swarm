// infer_class.go —— /infer 的**档位入站面**（queue-class）：`X-Zerg-Class` 头 → prio.Class。
//
// 为什么走请求头而不是正文：档位是**令牌**的属性（签发时冻结，见 core/internal/api/token_class.go），
// 而正文属于调用方业务（OpenAI 兼容体里没有 class 这个键，塞进去就破坏兼容）。头随请求
// 一跳一跳传：主控/网关按令牌档写上，子端只读、只排序，**不猜、不推断**。
//
// 判据：
//   - 缺头 ⇒ cocoon（Q-F：老调用方零感知，行为与今天逐字一致）；
//   - 头在但不在三档闭集 ⇒ **400**（点名拒）。✗ 不许静默降档 —— 静默降档会让「人在等」
//     的件悄悄排到后台批量后面，而且不留任何痕迹（错得像一切正常）。
package server

import (
	"net/http"
	"strings"

	"github.com/Mr2109/zerg-swarm/shared/prio"
)

// inferClassHeader —— 档位头名（唯一字面量：主控/网关写、子端读，都引这一个）。
const inferClassHeader = "X-Zerg-Class"

// inferClassUnknown —— 头里给了闭集外的值（响应体 `error` 的机读字面量）。
const inferClassUnknown = "class_unknown"

// inferClassOf —— 读本次请求的档位。返回 (档, 错因)；错因非空 ⇒ 调用方必须回 400。
func inferClassOf(r *http.Request) (prio.Class, string) {
	raw := strings.TrimSpace(r.Header.Get(inferClassHeader))
	if raw == "" {
		return prio.Cocoon, ""
	}
	c, err := prio.Parse(raw)
	if err != nil {
		return prio.Cocoon, inferClassUnknown
	}
	return c, ""
}
