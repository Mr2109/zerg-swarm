// chat_pin_on_missing_test.go —— `on_missing` 的服务端兜底：闭集归一 + 坏值必拒。
//
// 命令面已经退 2（`cmd/zerg/chat_send_host_test.go`）；这里钉的是**别的调用方**直接打
// `POST /api/chat/sessions/{id}/send` 时，网关不会被切到未定义态（坏值不许被猜成 fallback）。
package api

import "testing"

func TestChatPinOnMissingMode(t *testing.T) {
	for _, tc := range []struct {
		raw, want string
		ok        bool
	}{
		{"", "", true},         // 缺省 ⇒ fail-closed（不写头）
		{"fail", "fail", true}, // 显式 fail
		{" Fallback ", "fallback", true},
		{"fallback", "fallback", true},
		{"sometimes", "", false}, // 坏值 ⇒ 400
	} {
		got, err := chatOnMissingMode(tc.raw)
		if tc.ok {
			if err != nil {
				t.Fatalf("%q 本该合法，实得错误 %v", tc.raw, err)
			}
			if got != tc.want {
				t.Fatalf("%q 应归一成 %q，实得 %q", tc.raw, tc.want, got)
			}
			continue
		}
		if err == nil {
			t.Fatalf("%q 是坏值，本该报错（不许猜成另一档）", tc.raw)
		}
	}
}
