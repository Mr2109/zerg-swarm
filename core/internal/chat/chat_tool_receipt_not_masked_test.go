// chat_tool_receipt_not_masked_test.go —— D02（2026-11-06）：`chat show --full` 的**工具回执**
// 进模型上下文时不许再被 observation masking 遮（前面 D01 只放开了 chat 层自己的 8000 窗）。
//
// 病灶：CLI 直跑 `zerg chat show <sid> --limit 20 --full` = 33154 字节、0 处「中间省略」；
// 同一发经工具跑，回执在 gateway.TrimNoise 里撞 maskToolOutput 的首尾 2400+1600 窗
// ⇒ 蛋看到「中间省略 9607 字符（原 13607 字节）」的残片（`--full` 在工具路径上等于空话）。
//
// 本件走**真链**：ChatZergCommand（真执行）→ gateway.TrimNoise（真遮罩口），量回执字节数。
package chat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/gateway"
)

// receiptThroughGateway —— 把工具回执按 loopcore 的实际形态挂成 assistant(tool_calls)+tool，
// 过一遍网关的快路径精简（gateway.go:816 调的就是它），返回模型侧真正看到的正文。
func receiptThroughGateway(command, receipt string) string {
	msgs := []map[string]interface{}{
		{"role": "user", "content": "把这个会话的全文读出来"},
		{"role": "assistant", "content": "", "tool_calls": []interface{}{
			map[string]interface{}{
				"id": "call_d02", "type": "function",
				"function": map[string]interface{}{"name": "zerg", "arguments": `{"command":"` + command + `"}`},
			},
		}},
		{"role": "tool", "tool_call_id": "call_d02", "content": receipt},
	}
	out, _ := gateway.TrimNoise(msgs)
	s, _ := out[len(out)-1]["content"].(string)
	return s
}

func TestToolReceiptChatShowFullSurvivesGatewayMask(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "zerg")
	// 13000 字节可打印输出（单行 ⇒ 正是 maskToolOutput 的字符窗分支）
	script := "#!/bin/sh\nhead -c 13000 /dev/zero | tr '\\0' 'a'\nprintf '\\n'\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("造夹具 zerg 失败：%v", err)
	}
	t.Setenv("ZERG_BIN", bin)

	full, err := ChatZergCommand(map[string]any{"command": "zerg chat show s-1 --limit 20 --full"}, dir)
	if err != nil {
		t.Fatalf("`chat show --full` 执行失败：%v", err)
	}
	seen := receiptThroughGateway("zerg chat show s-1 --limit 20 --full", full)
	if seen != full {
		t.Fatalf("工具路径上 `--full` 的回执被遮：%d 字节 ⇒ %d 字节（含省略记号=%v）",
			len(full), len(seen), strings.Contains(seen, "省略"))
	}
	if n := len([]rune(seen)); n < 12000 {
		t.Fatalf("模型只看到 %d 字符，回执被裁了（应逐字全给）", n)
	}

	// 负控：同一条真回执挂在普通命令名下 ⇒ 遮罩照旧生效（豁免没被一并放开）。
	ordinary, err := ChatZergCommand(map[string]any{"command": "zerg gap ls --all"}, dir)
	if err != nil {
		t.Fatalf("`gap ls --all` 执行失败：%v", err)
	}
	masked := receiptThroughGateway("zerg gap ls --all", ordinary)
	if !strings.Contains(masked, "中间省略") {
		t.Fatalf("负控失守：普通大输出的回执没被遮（%d 字节原样到了模型侧）", len(masked))
	}
	if n := len([]rune(masked)); n >= len([]rune(ordinary)) {
		t.Fatalf("负控失守：遮后 %d 字符 ≥ 原 %d 字符", n, len([]rune(ordinary)))
	}
}
