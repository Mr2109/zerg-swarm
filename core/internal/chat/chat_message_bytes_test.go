package chat

// chat_message_bytes_test.go — S31 判据：messages.bytes 列 = len([]byte(content))（UTF-8 字节数，非字符数）。
//
// 四条断言：纯 ASCII=5 · 中文「压缩器」=9（3字×3字节，证按字节不按字符）· 空=0 · emoji「a😀」=5（1+4）。
// 读回入口：st.db.QueryRow（照抄 bad_round_test.go:68 既有读法）；夹具：newTestStore（chat_abatch_test.go:13）。

import (
	"testing"
)

func TestMessageBytesColumn(t *testing.T) {
	st := newTestStore(t)
	se, err := st.CreateSession("example-35b-v2", "desktop", "", "bytes判据")
	if err != nil {
		t.Fatalf("建会话失败: %v", err)
	}

	cases := []struct {
		name    string
		content string
		want    int
	}{
		{"纯ASCII", "hello", 5},
		{"中文按字节非字符", "压缩器", 9},
		{"空内容不报错", "", 0},
		{"emoji按UTF8字节", "a😀", 5},
	}
	for _, c := range cases {
		id, err := st.AddMessage(&Message{SessionID: se.ID, Role: "assistant", Content: c.content, Active: true, Timestamp: 1})
		if err != nil {
			t.Fatalf("%s: 写消息失败: %v", c.name, err)
		}
		var got int
		if err := st.db.QueryRow("SELECT bytes FROM messages WHERE id = ?", id).Scan(&got); err != nil {
			t.Fatalf("%s: 回读失败: %v", c.name, err)
		}
		if got != c.want {
			t.Fatalf("%s: want bytes=%d got %d（content=%q）", c.name, c.want, got, c.content)
		}
	}
}
