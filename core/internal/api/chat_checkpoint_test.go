// chat_checkpoint_test.go —— GAP-20261123-04 片1：压缩耗尽必须留下可接手的检查点。
package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteCompressionCheckpoint(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)

	writeCompressionCheckpoint("chat_fx_cp", "compression_exhausted", "半个答案", "上下文压不动")

	latest := filepath.Join(dir, "chat-checkpoints", "chat_fx_cp.latest.json")
	b, err := os.ReadFile(latest)
	if err != nil {
		t.Fatalf("latest 检查点没落盘（%s）：%v", latest, err)
	}
	var rec compressionCheckpoint
	if err := json.Unmarshal(b, &rec); err != nil {
		t.Fatalf("检查点不是合法 JSON：%v", err)
	}
	if rec.SessionID != "chat_fx_cp" || rec.ExitKind != "compression_exhausted" {
		t.Fatalf("字段不对：%+v", rec)
	}
	if rec.ContentLen != len("半个答案") {
		t.Fatalf("ContentLen 应=%d，实得 %d", len("半个答案"), rec.ContentLen)
	}
	if _, err := os.Stat(filepath.Join(dir, "chat-checkpoints", rec.SessionID+"-"+"")); err == nil {
		t.Fatalf("不应存在空名归档件")
	}
}
