// chat_readonly_test.go —— 只读会话位的落库判据（GAP-20261109-13）。
//
// 三格：
//
//	① 新建会话默认**不是**只读（别把普通会话锁死）
//	② 置位后读回来是 true，且**落库**（重开库仍 true —— 会话位不是内存态）
//	③ 会话不存在 ⇒ 置位报错（✗ 静默 0 行影响当成功）
package chat

import (
	"testing"
)

func TestSessionReadOnly_Persists(t *testing.T) {
	st := newTestStore(t)
	se, err := st.CreateSession("ornith-1.5-35b", "desktop", "", "只读位测试")
	if err != nil {
		t.Fatalf("建会话失败：%v", err)
	}

	// ① 默认非只读
	if st.SessionReadOnly(se.ID) {
		t.Fatalf("新会话默认不该是只读")
	}

	// ② 置位
	if err := st.SetSessionReadOnly(se.ID, true); err != nil {
		t.Fatalf("置只读位失败：%v", err)
	}
	if !st.SessionReadOnly(se.ID) {
		t.Fatalf("置位后读回来仍是 false")
	}

	// 落库验证：另开一个库句柄重读（证明不是内存态 —— 同一库文件、另一条连接）
	st2, err := OpenChatStore()
	if err != nil {
		t.Fatalf("重开库失败：%v", err)
	}
	t.Cleanup(func() { st2.Close() })
	if !st2.SessionReadOnly(se.ID) {
		t.Fatalf("重开库后只读位丢了 ⇒ 没落库")
	}

	// ③ 清位 + 不存在会话报错
	if err := st2.SetSessionReadOnly(se.ID, false); err != nil {
		t.Fatalf("清只读位失败：%v", err)
	}
	if st2.SessionReadOnly(se.ID) {
		t.Fatalf("清位后仍是 true")
	}
	if err := st2.SetSessionReadOnly("chat_不存在", true); err == nil {
		t.Fatalf("对不存在的会话置位必须报错")
	}
}
