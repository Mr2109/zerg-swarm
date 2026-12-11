package api

// protocol_testkit_test.go —— 测试夹具用的两个小工具（**只存在于测试包**）。
//
// 为什么要它们：协议闸上线后，「对端消息必须带 schema」成了两端契约 ——
// 老夹具里手搓的心跳体/假子端响应都是「旧协议对端」，会让本该验业务语义的用例
// 全部红在协议闸上（把真缺陷淹掉）。让夹具统一盖一枚真信封印章，业务断言保持逐条不变。

import (
	"net/http"
	"testing"

	"github.com/Mr2109/zerg-swarm/shared/protocol"
)

// withSchema 给测试消息体补信封印章（模拟「已按新协议升级的对端」）。
func withSchema(t *testing.T, body []byte) []byte {
	t.Helper()
	return protocol.StampJSON(body)
}

// writeEnvelope 假子端写响应：与新协议子端同形（响应信封带协议号，走真实的响应侧校验）。
func writeEnvelope(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(protocol.StampJSON([]byte(body)))
}
