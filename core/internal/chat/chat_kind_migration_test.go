package chat

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

// TestKindMigrationIdempotent — 中枢 T1 · 数据面地基：
// sessions 加 kind 列的迁移必须幂等。连跑两次打开/迁移均无错；
// 用 PRAGMA table_info(sessions) 实读断言「列存在且默认值 sub」。
func TestKindMigrationIdempotent(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "chat.db")
	t.Setenv("ZERG_CHAT_DB_PATH", dbPath)

	// 第一次打开：建库 + 迁移（新库建表已带 kind 列，再走版本闸外的迁移分支）
	st1, err := OpenChatStore()
	if err != nil {
		t.Fatalf("第一次打开测试库失败: %v", err)
	}
	if err := st1.Close(); err != nil {
		t.Fatalf("关闭第一个库失败: %v", err)
	}

	// 第二次打开：老库 version 已等于 schemaVersion，版本闸不进来，
	// 仍走闸外的迁移分支 —— 此时列已存在，迁移必须幂等（不应报错）。
	st2, err := OpenChatStore()
	if err != nil {
		t.Fatalf("第二次打开测试库失败: %v", err)
	}
	defer st2.Close()

	// 第三次：在同一老库上再打开一次（反复迁移也不应报错）
	st3, err := OpenChatStore()
	if err != nil {
		t.Fatalf("第三次打开测试库失败: %v", err)
	}
	defer st3.Close()

	// 实读 sessions 列定义
	rows, err := st2.db.Query("PRAGMA table_info(sessions)")
	if err != nil {
		t.Fatalf("PRAGMA table_info(sessions) 失败: %v", err)
	}
	defer rows.Close()

	var (
		hasKind    bool
		kindDefAlt string
		kindDefNot string
	)
	for rows.Next() {
		var (
			cid       int
			name      string
			ctype     string
			notnull   int
			dfltValue sql.NullString
			pk        int
		)
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dfltValue, &pk); err != nil {
			t.Fatalf("扫描 PRAGMA 列失败: %v", err)
		}
		if name == "kind" {
			hasKind = true
			kindDefAlt = dfltValue.String
			kindDefNot = "nullable"
			if notnull == 1 {
				kindDefNot = "NOT NULL"
			}
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("遍历 PRAGMA 结果失败: %v", err)
	}

	if !hasKind {
		t.Fatalf("sessions 表缺少 kind 列（迁移未落库）")
	}
	if kindDefNot != "NOT NULL" {
		t.Fatalf("kind 列应 NOT NULL，实际判定: %q", kindDefNot)
	}
	if !strings.EqualFold(strings.Trim(kindDefAlt, "'\""), "sub") {
		t.Fatalf("kind 列默认值应等于 'sub'，实际: %q", kindDefAlt)
	}
	t.Logf("✓ kind 迁移幂等：三次打开均无错，PRAGMA 实读 kind 存在、NOT NULL、默认 'sub'")
}
