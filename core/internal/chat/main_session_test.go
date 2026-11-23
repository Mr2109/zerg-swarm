package chat

import (
	"errors"
	"path/filepath"
	"testing"
)

// 中枢 T1.2 判据：主对话（kind=main）全库最多一条；子对话（kind=sub）不限。
func TestOnlyOneMainSession(t *testing.T) {
	t.Setenv("ZERG_CHAT_DB_PATH", filepath.Join(t.TempDir(), "chat.db"))
	st, err := OpenChatStore()
	if err != nil {
		t.Fatalf("打开库失败: %v", err)
	}
	defer st.Close()

	s1, err := st.CreateSessionKind("example-35b-v2", "test", "", "主对话一", "", "main")
	if err != nil {
		t.Fatalf("第一条 main 应可建，却被拒: %v", err)
	}
	if s1.Kind != "main" {
		t.Fatalf("落库 kind 应为 main，实得 %q", s1.Kind)
	}

	_, err = st.CreateSessionKind("example-35b-v2", "test", "", "主对话二", "", "main")
	if !errors.Is(err, ErrMainSessionExists) {
		t.Fatalf("第二条 main 必须被拒且错误为 ErrMainSessionExists，实得 %v", err)
	}

	// 子对话不限条数
	for i := 0; i < 3; i++ {
		if _, err := st.CreateSessionKind("example-35b-v2", "test", s1.ID, "子", "", "sub"); err != nil {
			t.Fatalf("第 %d 条 sub 应可建: %v", i+1, err)
		}
	}

	var nMain, nSub int
	if err := st.db.QueryRow("SELECT COUNT(*) FROM sessions WHERE kind='main'").Scan(&nMain); err != nil {
		t.Fatalf("计数 main 失败: %v", err)
	}
	if err := st.db.QueryRow("SELECT COUNT(*) FROM sessions WHERE kind='sub'").Scan(&nSub); err != nil {
		t.Fatalf("计数 sub 失败: %v", err)
	}
	if nMain != 1 || nSub != 3 {
		t.Fatalf("库内应为 main=1/sub=3，实得 main=%d/sub=%d", nMain, nSub)
	}

	// 越界 kind 必须被拒（闭集）
	if _, err := st.CreateSessionKind("m", "test", "", "x", "", "brain"); err == nil {
		t.Fatal("kind=brain 不在闭集 main|sub，应被拒")
	}
}
