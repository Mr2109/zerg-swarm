package api

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"

	"github.com/Mr2109/zerg-swarm/shared/protocol"
)

// 本文件 = 主控收**子端/茧消息**的协议闸（心跳、重连对账上报这两条入站信封都走它）。
//
// 为什么单开一个闸而不是在每个 handler 里各写一份：信封校验必须是**一处规则**；
// 各写一份的下场就是「心跳严、上报松」——对端只要挑松的那条路就能绕过版本协商。
// 判定逻辑本身在 shared/protocol（与子端同一份），这里只做 HTTP 落地（读体 / 拒执 / 日志）。

// maxEnvelopeBytes —— 入站信封上限（心跳/上报都是小体；8 MiB 只防呆，不是业务配额）。
const maxEnvelopeBytes = 8 << 20

// readProtocolEnvelope 读消息体并过协议闸。返回 (体, true) = 放行；(nil,false) = 已写拒执响应。
//
// 拒执的三种形态（与 shared/protocol 的 RejectKind 一一对应）：
//   - 缺 `schema` 键		⇒ PROTOCOL_INCOMPATIBLE / protocol_missing
//   - 主号高于本端上限	⇒ PROTOCOL_INCOMPATIBLE / protocol_too_new（提示升级**本端**）
//   - 主号低于本端下限	⇒ PROTOCOL_INCOMPATIBLE / protocol_too_old（提示升级**对端**）
//
// ★ 只拒这三种。同主版本内**缺别的字段一律放行**（规则①：旧端可能来自上一版次号）——
// 必填字段的校验仍归各 handler 自己（`machine` 缺席仍报 MISSING_MACHINE，语义不变）。
func readProtocolEnvelope(w http.ResponseWriter, r *http.Request, scope string) ([]byte, bool) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxEnvelopeBytes))
	if err != nil {
		writeErrorCode(w, http.StatusBadRequest, "INVALID_BODY", "读请求体失败: "+err.Error())
		return nil, false
	}
	peer, perr := protocol.ValidateEnvelope(body)
	if perr != nil {
		writeProtocolReject(w, scope, peer, perr)
		return nil, false
	}
	return body, true
}

// writeProtocolReject 是协议不兼容的**唯一出口**：一行逐字日志 + 机读响应体。
//
// 响应体刻意沿用 `{"error":{"type","message"}}`（与 writeErrorCode 同一信封，UI 的
// parse_api_error 照常能读），另加 protocol/peer_schema/supported/rc 四个**只增**键。
func writeProtocolReject(w http.ResponseWriter, scope, peer string, perr error) {
	var inc *protocol.Incompatible
	reason := string(protocol.KindMalformed)
	if errors.As(perr, &inc) {
		reason = string(inc.Kind)
		// 逐字：📜 协议 <v> 不兼容（本端支持 <min>-<max>）⇒ 拒
		log.Printf("[api] %s: %s", scope, inc.LogLine())
	}
	writeJSON(w, http.StatusBadRequest, map[string]interface{}{
		"schema": protocol.Schema, // 响应信封也报本端协议号（只加键，不改旧键）
		"ok":     false,
		"error": map[string]string{
			"type":    "PROTOCOL_INCOMPATIBLE",
			"message": redactedMessage(perr.Error()),
		},
		"reason":      reason,
		"peer_schema": peer,
		"supported":   protocol.Supported(),
		"rc":          protocol.RCode, // rc 约定：2 = 这次调用不成立，别拿回执当结果
	})
}

// decodeEnvelopeBody 把已过闸的体解进目标结构（解不动 ⇒ INVALID_BODY，语义与旧解码一致）。
func decodeEnvelopeBody(w http.ResponseWriter, body []byte, dst interface{}) bool {
	if err := json.Unmarshal(body, dst); err != nil {
		writeErrorCode(w, http.StatusBadRequest, "INVALID_BODY", "请求体 JSON 解析失败: "+err.Error())
		return false
	}
	return true
}
