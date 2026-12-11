// chat_recall_roundtrip_test.go — S12 端到端判据：压缩吞原文后 session_search 仍能搜回
//
// 三条断言：
//   1. 准备：建库 + 建会话 + 灌历史（前段含唯一关键词 ZMARKER9x）
//   2. 压缩：MaybeCompact 确实发生（did==true）
//   3. 召回：SessionSearchExecute 搜回 ZMARKER9x（证明压缩后原文仍可搜）
//
// 运行：go test ./internal/chat -run RecallRoundtrip

package chat

import (
	"context"
	"strings"
	"testing"
)

func TestRecallRoundtrip(t *testing.T) {
	// —— 断言 1：准备 ——
	st := newTestStore(t)
	se, err := st.CreateSession("gemma-12B", "desktop", "", "S12 端到端召回判据")
	if err != nil {
		t.Fatal(err)
	}

	// 前 3 条含唯一关键词（将被压缩），后 37 条用长文本越过阈值（≥30 条 AND token > 8000）
	contents := make([]string, 0, 40)
	contents = append(contents, "ZMARKER9x 这是被压缩前段的唯一标记")
	contents = append(contents, "ZMARKER9x 第二条含标记的消息")
	contents = append(contents, "ZMARKER9x 第三条含标记的消息")
	blob := strings.Repeat("这是一段用于触发压缩的长文本，包含足够多的字符以越过压缩阈值。", 30)
	for i := 3; i < 40; i++ {
		contents = append(contents, blob)
	}
	ssAddMsgs(t, st, se.ID, 1757700000.0, contents...)

	// —— 断言 2：压缩确实发生 ——
	msgs, err := st.GetActiveMessages(se.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) < 30 {
		t.Fatalf("消息数不足（%d），无法触发压缩", len(msgs))
	}

	// stub 摘要函数（不接真网关）
	sum := func(ctx context.Context, m []map[string]any) (string, error) {
		return "【S12 摘要】前段已压缩", nil
	}

	did, cerr := st.MaybeCompact(context.Background(), se.ID, "gemma-12B", msgs, nil, sum, false)
	if cerr != nil {
		t.Fatalf("压缩不应失败: %v", cerr)
	}
	if !did {
		t.Fatalf("压缩未发生（did=false），判据不成立")
	}

	// —— 断言 3：召回 —— 压缩后原文仍可搜回 ——
	out, err := SessionSearchExecute(map[string]any{
		"query":      "ZMARKER9x",
		"session_id": se.ID,
	}, st)
	if err != nil {
		t.Fatalf("session_search 失败: %v", err)
	}
	if !strings.Contains(out, "ZMARKER9x") {
		t.Fatalf("压缩后 ZMARKER9x 应仍可搜回，实际输出:\n%s", out)
	}

	t.Log("✓ S12 端到端判据通过：压缩吞原文 → session_search 搜回 ZMARKER9x")
}
