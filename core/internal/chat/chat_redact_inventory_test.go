package chat

// chat_redact_inventory_test.go — 只读盘点的判据（压缩·07）。
//
// 三条要钉的：
//  1. **只数摘要行**：普通消息里的邮箱不算（否则读数里混进用户正文，不可比）；
//  2. **逐类计数正确**：一条命中行 + 一条干净行 ⇒ HitRows=1 / CleanRows=1；
//  3. **真只读**：跑两遍读数一致，且 content 逐字节没变（盘点不许顺手「修」库）。

import (
	"os"
	"testing"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/obs/redact"
)

func TestRedactInventory_ReadOnlyCounts(t *testing.T) {
	st := newTestStore(t)
	se, err := st.CreateSession("ornith-1.5-35b", "test", "", "盘点用例")
	if err != nil {
		t.Fatalf("建会话失败: %v", err)
	}

	const sha = "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
	dirty := "【历史摘要】口令 api_key=" + sha + " 落在 /Users/ms01/项目/x.go，抄送 ops@zerg.internal"
	clean := "【上下文摘要】压缩阈值调到 0.6；sha256 " + sha + " 未变"
	plain := "普通消息里有 ops@zerg.internal 与 /Users/ms01/a.go，但**不是摘要**，不计入"

	ins := `INSERT INTO messages (session_id, role, content, timestamp) VALUES (?, 'user', ?, ?)`
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, c := range []string{dirty, clean, plain} {
		if _, err := st.db.Exec(ins, se.ID, c, now); err != nil {
			t.Fatalf("插消息失败: %v", err)
		}
	}

	inv, err := st.RedactInventory()
	if err != nil {
		t.Fatalf("盘点失败: %v", err)
	}
	if inv.Scanned != 2 {
		t.Fatalf("应只扫 2 条摘要行，实得 %d", inv.Scanned)
	}
	if inv.Sessions != 1 || inv.HitRows != 1 || inv.CleanRows != 1 {
		t.Fatalf("读数不对：sessions=%d hit=%d clean=%d", inv.Sessions, inv.HitRows, inv.CleanRows)
	}
	if inv.Hits["token"] != 1 || inv.Hits["home"] != 1 || inv.Hits["email"] != 1 {
		t.Fatalf("逐类计数不对：%v", inv.Hits)
	}
	if inv.Hits["internal_ip"] != 0 {
		t.Fatalf("没写内网地址却命中内网：%v", inv.Hits)
	}

	// 只读：再盘一遍，读数一模一样
	again, err := st.RedactInventory()
	if err != nil {
		t.Fatalf("二次盘点失败: %v", err)
	}
	if again.Scanned != inv.Scanned || again.HitRows != inv.HitRows || again.CleanRows != inv.CleanRows {
		t.Fatalf("盘点不是只读的：%+v → %+v", inv, again)
	}

	// 原文逐字节没变（盘点不许顺手「修」库）
	var got string
	if err := st.db.QueryRow(`SELECT content FROM messages WHERE content LIKE '%api_key=%'`).Scan(&got); err != nil {
		t.Fatalf("回读失败: %v", err)
	}
	if got != dirty {
		t.Fatalf("原文被改了：\n got=%q\nwant=%q", got, dirty)
	}
}

// TestRedactInventory_RealCopy — 对**真库副本**盘点（默认 skip；只在显式点名时跑）。
//
// 为什么用「副本」而不是真库：prd 库有服务端在写，OpenChatStore 会跑迁移（DDL）——
// 盘点只许读，所以这里要求调用方先 `VACUUM INTO` 出一份副本，再把路径塞进环境变量。
//
//	ZERG_REDACT_INVENTORY_DB=/path/to/copy.db go test ./internal/chat -run RealCopy -v
func TestRedactInventory_RealCopy(t *testing.T) {
	p := os.Getenv("ZERG_REDACT_INVENTORY_DB")
	if p == "" {
		t.Skip("未点名真库副本（ZERG_REDACT_INVENTORY_DB 空）")
	}
	db, err := openRaw(p)
	if err != nil {
		t.Fatalf("打开副本失败: %v", err)
	}
	st := &ChatStore{db: db}
	defer st.Close()
	inv, err := st.RedactInventory()
	if err != nil {
		t.Fatalf("盘点失败: %v", err)
	}
	t.Logf("存量盘点：摘要行=%d 会话=%d 命中行=%d 干净行=%d 逐类=%v 合计=%d",
		inv.Scanned, inv.Sessions, inv.HitRows, inv.CleanRows, inv.Hits, redact.SummaryHitTotal(inv.Hits))
}
