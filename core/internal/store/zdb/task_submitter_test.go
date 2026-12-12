package zdb

import (
	"path/filepath"
	"strings"
	"testing"
)

// openSubmitterDB —— 起一枚临时库（真跑迁移；✗ 不碰 ~/.zerg）。
func openSubmitterDB(t *testing.T) (*DB, string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "zerg-tasks.db")
	d, err := Open(p)
	if err != nil {
		t.Fatalf("Open(%s) 失败: %v", p, err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d, p
}

// taskColumns —— PRAGMA table_info(tasks) 的列名集合（取证用）。
func taskColumns(t *testing.T, d *DB) map[string]bool {
	t.Helper()
	rows, err := d.db.Query(`PRAGMA table_info(tasks)`)
	if err != nil {
		t.Fatalf("PRAGMA table_info(tasks) 失败: %v", err)
	}
	defer rows.Close()
	cols := map[string]bool{}
	for rows.Next() {
		var cid int
		var name, typ string
		var notnull, pk int
		var dflt interface{}
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			t.Fatalf("读 PRAGMA 行失败: %v", err)
		}
		cols[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("PRAGMA 行集错: %v", err)
	}
	return cols
}

// TestTaskSubmitter_MigrationIdempotent —— 判据④：迁移**二跑零变更**（同库连开两次）。
//
// 做法不是「再执行一遍 SQL 文件」（那本就该撞 duplicate column），而是走真迁移器：
// `Open` ⇒ migrate() 按 user_version 门控。第二次 Open 时 cur==max ⇒ 一步不跑 ⇒
// 版本号不变、列集合逐字不变、无错。
func TestTaskSubmitter_MigrationIdempotent(t *testing.T) {
	d, p := openSubmitterDB(t)

	v, err := d.UserVersion()
	if err != nil {
		t.Fatalf("读 user_version 失败: %v", err)
	}
	if v != 6 {
		t.Fatalf("迁移后 user_version 应 =6（0006__task_gap_id），实得 %d", v)
	}
	cols1 := taskColumns(t, d)
	for _, c := range []string{"submitter", "submitter_ref"} {
		if !cols1[c] {
			t.Fatalf("0004 之后 tasks 应含列 %q，实得列集合 %v", c, cols1)
		}
	}
	if err := d.Close(); err != nil {
		t.Fatalf("首跑后 Close 失败: %v", err)
	}

	// 二跑：同文件重开（迁移器会看到 user_version==4 并空跑）
	d2, err := Open(p)
	if err != nil {
		t.Fatalf("二次 Open（迁移重跑）必须零报错，实得: %v", err)
	}
	defer d2.Close()
	v2, err := d2.UserVersion()
	if err != nil {
		t.Fatalf("二跑读 user_version 失败: %v", err)
	}
	if v2 != 6 {
		t.Fatalf("二跑后 user_version 仍应 =6（幂等空跑），实得 %d", v2)
	}
	cols2 := taskColumns(t, d2)
	if len(cols2) != len(cols1) {
		t.Fatalf("二跑改了列数：前 %d(%v) 后 %d(%v)", len(cols1), cols1, len(cols2), cols2)
	}
	for c := range cols1 {
		if !cols2[c] {
			t.Fatalf("二跑后列 %q 消失（前 %v / 后 %v）", c, cols1, cols2)
		}
	}
}

// TestTaskSubmitter_LegacyRowReadsNull —— 判据③：0004 之前的旧行两列为 NULL，
// 读面返回 (nil, nil, nil) —— 是「未迁移」，**不是错误**，也**不回填**。
func TestTaskSubmitter_LegacyRowReadsNull(t *testing.T) {
	d, _ := openSubmitterDB(t)

	// 模拟「0004 之前落库的行」：只给非空列，两格不写 ⇒ NULL。
	if _, err := d.db.Exec(`INSERT INTO tasks(id, slice_id, state, created_at, updated_at)
        VALUES('legacy-1','slice-x','done',1,1)`); err != nil {
		t.Fatalf("造旧行失败: %v", err)
	}

	sub, ref, err := d.GetTaskSubmitter("legacy-1")
	if err != nil {
		t.Fatalf("旧行读来源不许报错（未迁移是正常态），实得: %v", err)
	}
	if sub != nil {
		t.Fatalf("旧行 submitter 应为 nil（未迁移），实得 %q", *sub)
	}
	if ref != nil {
		t.Fatalf("旧行 submitter_ref 应为 nil，实得 %q", *ref)
	}

	// 读口不许顺手回填（读一次后库里仍是 NULL）
	var n int
	if err := d.db.QueryRow(`SELECT COUNT(*) FROM tasks WHERE id='legacy-1' AND submitter IS NULL`).Scan(&n); err != nil {
		t.Fatalf("复核 NULL 失败: %v", err)
	}
	if n != 1 {
		t.Fatalf("读面把旧行回填了（submitter 不再是 NULL）")
	}

	if _, _, err := d.GetTaskSubmitter("no-such-task"); err == nil {
		t.Fatalf("不存在的任务必须报错（✗ 与「旧行 nil」混为一谈）")
	}
}

// TestTaskSubmitter_WriteAndReadBack —— 写面：来源两格落库、读面原样取回。
func TestTaskSubmitter_WriteAndReadBack(t *testing.T) {
	d, _ := openSubmitterDB(t)

	if err := d.InsertTask(Task{
		ID: "chat-1", SliceID: "s1", State: "queued", Descr: "对话里派的活",
		Submitter: "chat", SubmitterRef: "sess-abc123",
	}); err != nil {
		t.Fatalf("InsertTask 失败: %v", err)
	}
	sub, ref, err := d.GetTaskSubmitter("chat-1")
	if err != nil {
		t.Fatalf("读回失败: %v", err)
	}
	if sub == nil || *sub != "chat" {
		t.Fatalf("submitter 应回 chat，实得 %v", sub)
	}
	if ref == nil || *ref != "sess-abc123" {
		t.Fatalf("submitter_ref 应回 sess-abc123，实得 %v", ref)
	}

	// 空来源 ⇒ 落 unknown（✗ 写 NULL —— NULL 只属于旧行）
	if err := d.InsertTask(Task{ID: "anon-1", SliceID: "s1", State: "queued"}); err != nil {
		t.Fatalf("InsertTask（无来源）失败: %v", err)
	}
	sub, ref, err = d.GetTaskSubmitter("anon-1")
	if err != nil {
		t.Fatalf("读 anon-1 失败: %v", err)
	}
	if sub == nil || *sub != "unknown" {
		t.Fatalf("无来源应落 unknown，实得 %v", sub)
	}
	if ref != nil {
		t.Fatalf("无来源时 ref 应为 NULL，实得 %q", *ref)
	}

	// 幂等派单口（SubmitTask · idempotency.go）同口径：拿不到来源 ⇒ unknown，✗ 写 NULL
	if _, err := d.SubmitTask(Task{ID: "via-submit", SliceID: "s1", State: "queued"}, "k1", "fp1"); err != nil {
		t.Fatalf("SubmitTask 失败: %v", err)
	}
	sub, _, err = d.GetTaskSubmitter("via-submit")
	if err != nil {
		t.Fatalf("读 via-submit 失败: %v", err)
	}
	if sub == nil || *sub != "unknown" {
		t.Fatalf("SubmitTask 无来源应落 unknown（✗ NULL），实得 %v", sub)
	}

	// 闭集外的值 ⇒ 写侧早退（✗ 靠 DB 的 CHECK 兜底当成正常路径）
	err = d.InsertTask(Task{ID: "bad-1", SliceID: "s1", State: "queued", Submitter: "user"})
	if err == nil {
		t.Fatalf("submitter=user 应被写侧拒掉")
	}
	if !strings.Contains(err.Error(), "不在闭集") {
		t.Fatalf("报话要点名闭集，实得 %v", err)
	}

	// DB 侧第二道：绕过写侧直接 INSERT 也要被 CHECK 拦（本件 DDL 带闭集约束）
	if _, err := d.db.Exec(`INSERT INTO tasks(id, slice_id, state, created_at, updated_at, submitter)
        VALUES('bad-2','s1','queued',1,1,'bot')`); err == nil {
		t.Fatalf("DB CHECK 应拦下 submitter=bot")
	}
}
