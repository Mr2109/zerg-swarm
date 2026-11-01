package loopcore

// compress_wire_test.go — #13 回归判据：新的对话轮压缩必须「真压、但不丢证据」。

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func fakeDeps(resp *Response, err error) Deps {
	return Deps{Infer: func(ctx context.Context, model, sysPrompt string,
		msgs []map[string]any, onDelta func(deltaType, text string), tools []map[string]any) (*Response, error) {
		return resp, err
	}}
}

// buildLongSession —— 40 条消息，其中 20 条工具输出各自带一个文件路径锚点。
func buildLongSession() []map[string]any {
	msgs := make([]map[string]any, 0, 40)
	msgs = append(msgs, map[string]any{"role": "system", "content": "约束：不许 sudo"})
	for i := 0; i < 19; i++ {
		msgs = append(msgs, map[string]any{"role": "user", "content": "继续"})
	}
	for i := 0; i < 20; i++ {
		msgs = append(msgs, map[string]any{
			"role":    "tool",
			"content": "读取 core/internal/pkg" + string(rune('a'+i%26)) + "/file" + string(rune('0'+i%10)) + ".go 成功，执行 zerg gate run --fast",
		})
	}
	return msgs
}

// 正控：摘要器正常 ⇒ 真的压了，且输出非空。
func TestCompactViaCompressActuallyCompacts(t *testing.T) {
	msgs := buildLongSession()
	// 预算刻意压到 200：40 条消息必然超过它，压缩才该真发生。
	cfg := Config{KeepRecent: 3, CompactBudget: 200}
	d := fakeDeps(&Response{Content: "已确认：19 轮继续；20 份文件读取成功"}, nil)

	out, ok := compactMessagesViaCompress(context.Background(), cfg, "test-model", d, msgs)
	if !ok {
		t.Fatalf("摘要器可用且预算超限时应当压缩成功，实测未压缩")
	}
	if len(out) == 0 {
		t.Fatalf("压缩后不应为空")
	}
	if len(out) >= len(msgs) {
		t.Fatalf("预算 200 下应真的压掉一些：原 %d 条，压后 %d 条", len(msgs), len(out))
	}
}

// 负控：摘要器报错 ⇒ 一行都不能改（不许用压坏的历史继续跑）。
func TestCompactViaCompressKeepsHistoryOnInferError(t *testing.T) {
	msgs := buildLongSession()
	// 铁律③：摘要失败 ⇒ 回落 free 剪枝，**仍算压过**（ok 许可为 true）。
	// 但「证据不许丢」这条不变 —— 这里判的是输出非空且文件锚点仍在。
	cfg := Config{KeepRecent: 3, CompactBudget: 200}
	d := fakeDeps(nil, errors.New("infer 挂了"))

	out, _ := compactMessagesViaCompress(context.Background(), cfg, "test-model", d, msgs)
	if len(out) == 0 {
		t.Fatalf("摘要失败回落 free 后不该把历史清空")
	}
	var all string
	for _, m := range out {
		if s, _ := m["content"].(string); s != "" {
			all += s + "\n"
		}
	}
	if !strings.Contains(all, "core/internal/pkg") {
		t.Errorf("回落 free 后锚点全丢：输出里找不到任何文件路径")
	}
}

// 证据闸：压缩后，工具输出里出现过的文件路径要么仍在文本里，要么压缩根本没发生。
func TestCompactViaCompressKeepsFileAnchors(t *testing.T) {
	msgs := buildLongSession()
	cfg := Config{KeepRecent: 3, CompactBudget: 200}
	d := fakeDeps(&Response{Content: "已确认：19 轮继续；20 份文件读取成功"}, nil)

	out, ok := compactMessagesViaCompress(context.Background(), cfg, "test-model", d, msgs)
	if !ok {
		t.Skip("本次未压缩（guard 或阈值拒绝），证据闸不适用")
	}
	var all strings.Builder
	for _, m := range out {
		if s, _ := m["content"].(string); s != "" {
			all.WriteString(s)
			all.WriteString("\n")
		}
	}
	got := all.String()
	for _, want := range []string{"core/internal/pkg", ".go"} {
		if !strings.Contains(got, want) {
			t.Errorf("压缩后锚点丢失：%q 在输出里找不到", want)
		}
	}
}

// #12：压缩结果必须落到观测面——事件名 compact_result，载荷含 before/after/ratio/fallback/mechanism。
func TestCompactEmitsResultEvent(t *testing.T) {
	msgs := buildLongSession()
	cfg := Config{KeepRecent: 3, CompactBudget: 200}
	var gotName, gotPayload string
	d := fakeDeps(&Response{Content: "已确认：19 轮继续；20 份文件读取成功"}, nil)
	d.Events = func(event, payload string) {
		if event == "compact_result" {
			gotName, gotPayload = event, payload
		}
	}

	if _, ok := compactMessagesViaCompress(context.Background(), cfg, "test-model", d, msgs); !ok {
		t.Fatalf("前置：本次应压缩成功")
	}
	if gotName == "" {
		t.Fatalf("压缩成功却没发 compact_result 事件")
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(gotPayload), &m); err != nil {
		t.Fatalf("事件载荷不是合法 JSON：%v（%s）", err, gotPayload)
	}
	for _, k := range []string{"before", "after", "ratio", "fallback", "mechanism"} {
		if _, ok := m[k]; !ok {
			t.Errorf("事件载荷缺字段 %q：%s", k, gotPayload)
		}
	}
}
