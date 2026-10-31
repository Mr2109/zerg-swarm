// chat_machine_test.go — 会话钉机（★ 2026-10-31 Mr2109 定：对话要能指定设备模型）
//
// 判据只认**真落库、真读回**：
//
//	① CreateSessionPinned 写进去的 machine，GetSession 能原样读出来；
//	② 老调用点（CreateSession 四参）仍能建会话，machine 为空且不报错 ——
//	   这是「不钉时行为与今天逐字一致」的可验证形式（55 处老调用点零改动的前提）；
//	③ 迁移是幂等的：同一个库再打开一次不会因重复 ALTER 而失败。
package chat

import (
	"os"
	"path/filepath"
	"testing"
)

// openTestStore 由 chat_test.go 提供（同包内共用）。

func TestSessionMachinePinned(t *testing.T) {
	dir := filepath.Join(os.TempDir(), "zerg-chat-machine-test")
	os.RemoveAll(dir)
	os.MkdirAll(dir, 0o755)
	defer os.RemoveAll(dir)

	db, err := openTestStore(dir)
	if err != nil {
		t.Fatalf("打开失败: %v", err)
	}

	// ① 钉机的会话
	se, err := db.CreateSessionPinned("Qwen3.8-27B", "cli", "", "钉 Mr2109", "Mr2109")
	if err != nil {
		t.Fatalf("建钉机会话失败: %v", err)
	}
	if se.Machine != "Mr2109" {
		t.Fatalf("返回值里 machine 丢了吗: %q", se.Machine)
	}
	got, err := db.GetSession(se.ID)
	if err != nil {
		t.Fatalf("回读失败: %v", err)
	}
	if got.Machine != "Mr2109" {
		t.Fatalf("回读 machine = %q，期望 Mr2109（落库/读取哪一环断了）", got.Machine)
	}

	// ② 不钉的会话（老路径）
	plain, err := db.CreateSession("example-35b-v2", "desktop", "", "不钉")
	if err != nil {
		t.Fatalf("老路径建会话失败: %v", err)
	}
	if plain.Machine != "" {
		t.Fatalf("不钉的会话 machine 应为空，实得 %q", plain.Machine)
	}

	// 列表面也要带出来（chat ls 走的是这条查询）
	list, err := db.ListSessions(10)
	if err != nil {
		t.Fatalf("列表失败: %v", err)
	}
	var seenPinned bool
	for _, x := range list {
		if x.ID == se.ID {
			seenPinned = true
			if x.Machine != "Mr2109" {
				t.Fatalf("列表里 machine = %q，期望 Mr2109", x.Machine)
			}
		}
	}
	if !seenPinned {
		t.Fatalf("列表里找不到刚建的会话 %s", se.ID)
	}

	// ③ 幂等：同一个库再打开一次
	db.Close()
	db2, err := openTestStore(dir)
	if err != nil {
		t.Fatalf("第二次打开失败（迁移不幂等？）: %v", err)
	}
	defer db2.Close()
	if _, err := db2.GetSession(se.ID); err != nil {
		t.Fatalf("第二次打开后读会话失败: %v", err)
	}
}
