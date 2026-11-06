// chat_search_index_wire_test.go — 索引守卫接线的回归（一次性回填 / 无缺口零写 / ctx 超时 / 后台定时）
//
// 一律用临时库（newTestStore → ZERG_CHAT_DB_PATH 指向 t.TempDir），不碰 ~/.zerg-chat/chat.db。
// ★ 命中断言只用 ftsHits（直查 MATCH），不用 SearchMessages —— 它的 LIKE 兜底会把漏索引掩盖掉。

package chat

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// dropFTSIndexFor — 模拟「写入路径静默失败」：按 rowid 删掉 fts 行（messages 保留 ⇒ 形成漂移）
func dropFTSIndexFor(t *testing.T, st *ChatStore, ids ...int64) {
	t.Helper()
	for _, id := range ids {
		if _, err := st.db.Exec("DELETE FROM messages_fts WHERE rowid = ?", id); err != nil {
			t.Fatalf("删索引行(rowid=%d)失败: %v", id, err)
		}
	}
}

// ftsRowCount — messages_fts 直查行数（不经 MATCH，空内容行也算）
func ftsRowCount(t *testing.T, st *ChatStore) int {
	t.Helper()
	var n int
	if err := st.db.QueryRow(`SELECT count(*) FROM messages_fts`).Scan(&n); err != nil {
		t.Fatalf("统计 fts 行数失败: %v", err)
	}
	return n
}

// storeFileSignature — db 与 -wal 的 size+mtime 指纹：无缺口时 EnsureSearchIndex 必须**零写** ⇒ 指纹不变
func storeFileSignature(t *testing.T) string {
	t.Helper()
	base := ResolveChatDBPath()
	var parts []string
	for _, p := range []string{base, base + "-wal"} {
		fi, err := os.Stat(p)
		if err != nil {
			parts = append(parts, p+"=absent")
			continue
		}
		parts = append(parts, fmt.Sprintf("%s=%d:%d", p, fi.Size(), fi.ModTime().UnixNano()))
	}
	return strings.Join(parts, "|")
}

// TestEnsureSearchIndex_RepairsMissingOne — 缺 1 条 ⇒ 一次性回填后 drift 归零、无错误、MATCH 回血、二次调用幂等
func TestEnsureSearchIndex_RepairsMissingOne(t *testing.T) {
	st := newTestStore(t)
	se, err := st.CreateSession("example-35b-v2", "desktop", "", "索引守卫接线")
	if err != nil {
		t.Fatalf("建会话失败: %v", err)
	}
	id, err := st.AddMessage(&Message{SessionID: se.ID, Role: "user", Content: "索引守卫样本：三字以上中文检索应命中", Active: true, Timestamp: now()})
	if err != nil {
		t.Fatalf("写消息失败: %v", err)
	}
	if _, err := st.AddMessage(&Message{SessionID: se.ID, Role: "assistant", Content: "另一条索引完好的消息", Active: true, Timestamp: now()}); err != nil {
		t.Fatalf("写消息失败: %v", err)
	}
	dropFTSIndexFor(t, st, id)
	if n, err := st.IndexDrift(); err != nil || n != 1 {
		t.Fatalf("造洞后 drift 应为 1，得到 %d (err=%v)", n, err)
	}
	if hits := ftsHits(t, st, "索引守卫"); hits != 0 {
		t.Fatalf("造洞后 MATCH 应零命中，得到 %d", hits)
	}

	if err := st.EnsureSearchIndex(context.Background()); err != nil {
		t.Fatalf("EnsureSearchIndex 应成功，得到: %v", err)
	}
	if n, err := st.IndexDrift(); err != nil || n != 0 {
		t.Fatalf("回填后 drift 应归零，得到 %d (err=%v)", n, err)
	}
	if hits := ftsHits(t, st, "索引守卫"); hits != 1 {
		t.Fatalf("回填后 MATCH 应命中 1 条，得到 %d", hits)
	}

	// 幂等：再调一次仍无错误、仍零漂移（不重复插入）
	if err := st.EnsureSearchIndex(context.Background()); err != nil {
		t.Fatalf("二次 EnsureSearchIndex 应幂等成功，得到: %v", err)
	}
	if n, err := st.IndexDrift(); err != nil || n != 0 {
		t.Fatalf("二次调用后 drift 应仍为 0，得到 %d (err=%v)", n, err)
	}
}

// TestEnsureSearchIndex_NoDriftNoWrite — 无缺口 ⇒ 返回 nil 且**不写盘**（fts 行数 + db/-wal 指纹不变）
func TestEnsureSearchIndex_NoDriftNoWrite(t *testing.T) {
	st := newTestStore(t)
	se, err := st.CreateSession("example-35b-v2", "desktop", "", "零写")
	if err != nil {
		t.Fatalf("建会话失败: %v", err)
	}
	for _, c := range []string{"零写样本甲：索引完整", "零写样本乙：索引也完整"} {
		if _, err := st.AddMessage(&Message{SessionID: se.ID, Role: "user", Content: c, Active: true, Timestamp: now()}); err != nil {
			t.Fatalf("写消息失败: %v", err)
		}
	}
	if n, err := st.IndexDrift(); err != nil || n != 0 {
		t.Fatalf("前置：新库应零漂移，得到 %d (err=%v)", n, err)
	}
	// 先把 WAL 静下来，避免"造数据留下的后台 checkpoint"被误记为回填的写
	var a, b, c int
	_ = st.db.QueryRow("PRAGMA wal_checkpoint(PASSIVE)").Scan(&a, &b, &c)

	rowsBefore := ftsRowCount(t, st)
	sigBefore := storeFileSignature(t)

	if err := st.EnsureSearchIndex(context.Background()); err != nil {
		t.Fatalf("无缺口时 EnsureSearchIndex 应返回 nil，得到: %v", err)
	}
	if rowsAfter := ftsRowCount(t, st); rowsAfter != rowsBefore {
		t.Fatalf("无缺口时不应写 fts：前 %d 行，后 %d 行", rowsBefore, rowsAfter)
	}
	if sigAfter := storeFileSignature(t); sigAfter != sigBefore {
		t.Fatalf("无缺口时不应写盘：\n前 %s\n后 %s", sigBefore, sigAfter)
	}
}

// TestEnsureSearchIndex_ContextTimeout — ctx 已取消/极短超时 ⇒ 返回错误、不 panic；且不损毁后续可修性
func TestEnsureSearchIndex_ContextTimeout(t *testing.T) {
	st := newTestStore(t)
	se, err := st.CreateSession("example-35b-v2", "desktop", "", "超时")
	if err != nil {
		t.Fatalf("建会话失败: %v", err)
	}
	id, err := st.AddMessage(&Message{SessionID: se.ID, Role: "user", Content: "超时样本：中文检索命中", Active: true, Timestamp: now()})
	if err != nil {
		t.Fatalf("写消息失败: %v", err)
	}
	dropFTSIndexFor(t, st, id)

	// ① 已取消的 ctx：确定性路径，必须报错且零副作用（不补齐、不 panic）
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := st.EnsureSearchIndex(ctx); err == nil {
		t.Fatalf("已取消的 ctx 必须返回错误（不能静默当成功）")
	}
	if n, err := st.IndexDrift(); err != nil || n != 1 {
		t.Fatalf("取消的 ctx 不应产生副作用：drift 应仍为 1，得到 %d (err=%v)", n, err)
	}

	// ② 1ns deadline：超时路径（可能落在检测后/回填中，只断言"有错、不 panic"）
	ctx2, cancel2 := context.WithTimeout(context.Background(), time.Nanosecond)
	defer cancel2()
	_ = st.EnsureSearchIndex(ctx2) // 不 panic 即通过

	// ③ 超时/取消都不得留下坏状态：正常 ctx 仍能把洞补上
	if err := st.EnsureSearchIndex(context.Background()); err != nil {
		t.Fatalf("超时后正常调用应仍可补齐，得到: %v", err)
	}
	if n, err := st.IndexDrift(); err != nil || n != 0 {
		t.Fatalf("补齐后 drift 应归零，得到 %d (err=%v)", n, err)
	}
}

// TestEnsureSearchIndex_NilStore — 空 store 走错误分支，不 panic（守卫可能被提前接线）
func TestEnsureSearchIndex_NilStore(t *testing.T) {
	var st *ChatStore
	if err := st.EnsureSearchIndex(context.Background()); err == nil {
		t.Fatalf("nil store 应返回错误")
	}
	stop := st.StartSearchIndexGuard(context.Background(), time.Millisecond)
	if stop == nil {
		t.Fatalf("nil store 的 stop 不应为 nil（调用方会无条件调用）")
	}
	stop()
	stop() // 幂等
}

// TestSearchIndexGuard_AutoRepairs — 后台守卫：50ms 周期内自动把缺口补上；cancel 后 goroutine 退出（不阻塞）
func TestSearchIndexGuard_AutoRepairs(t *testing.T) {
	st := newTestStore(t)
	se, err := st.CreateSession("example-35b-v2", "desktop", "", "后台守卫")
	if err != nil {
		t.Fatalf("建会话失败: %v", err)
	}
	id, err := st.AddMessage(&Message{SessionID: se.ID, Role: "user", Content: "守卫样本：后台定时补齐索引", Active: true, Timestamp: now()})
	if err != nil {
		t.Fatalf("写消息失败: %v", err)
	}
	dropFTSIndexFor(t, st, id)
	if n, err := st.IndexDrift(); err != nil || n != 1 {
		t.Fatalf("造洞后 drift 应为 1，得到 %d (err=%v)", n, err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	start := time.Now()
	stop := st.StartSearchIndexGuard(ctx, 50*time.Millisecond)
	if d := time.Since(start); d > time.Second {
		t.Fatalf("StartSearchIndexGuard 不应阻塞调用方，耗时 %s", d)
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		n, ierr := st.IndexDrift()
		if ierr == nil && n == 0 {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			stop()
			t.Fatalf("守卫 5s 内未把缺口补上（drift=%d, err=%v）", n, ierr)
		}
		time.Sleep(10 * time.Millisecond)
	}

	// ctx 取消即退：stop 等待 goroutine 结束（关库前收尾，避免 t.Cleanup 与在跑的查打竞态）
	cancel()
	done := make(chan struct{})
	go func() { stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("cancel 后守卫 goroutine 未退出")
	}

	if hits := ftsHits(t, st, "守卫样本"); hits != 1 {
		t.Fatalf("守卫补齐后 MATCH 应命中 1 条，得到 %d", hits)
	}
}
