package api

import (
	"net/http"
	"testing"
	"time"
)

// TestSwitchingBlocksLock —— 换装窗口内加锁必须 409（GAP-20261207-03）。
func TestSwitchingBlocksLock(t *testing.T) {
	h, _ := newLockTestHandlers(t)
	markSwitching("Mr2109")
	defer clearSwitching("Mr2109")

	if left, busy := switchingSince("Mr2109"); !busy || left <= 0 {
		t.Fatalf("标记该生效，实得 busy=%v left=%v", busy, left)
	}
	rec := doLock(t, h, `{"machine":"Mr2109","model":"qwen4-35b","locked":true}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("换装中加锁应 409，实得 %d：%s", rec.Code, rec.Body.String())
	}

	clearSwitching("Mr2109")
	if rec := doLock(t, h, `{"machine":"Mr2109","model":"qwen4-35b","locked":true}`); rec.Code != http.StatusOK {
		t.Fatalf("清标记后应 200，实得 %d：%s", rec.Code, rec.Body.String())
	}
}

// TestSwitchingExpires —— TTL 到点自动失效（防换装崩了把该机永久锁不上）。
func TestSwitchingExpires(t *testing.T) {
	markSwitching("pc01")
	defer clearSwitching("pc01")

	switchingMu.Lock()
	switchingTill["pc01"] = time.Now().Add(-time.Second) // 人为过期
	switchingMu.Unlock()

	if _, busy := switchingSince("pc01"); busy {
		t.Fatal("过期标记不该再生效")
	}
}
