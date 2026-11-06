// code_show_out_test.go —— `zerg code show --out` 与「第二层中间省略」的判据件（T60）。
//
// 病（edge-node 蛋实测 2026-11-06 · 会话 chat_20261106_193756_34cc7f）：壳内直跑
// `zerg code show README.md --full` 是 101 行 / 7316 字节、**零省略**；同一条命令经蛋的工具层回来
// 却是「中间省略 4792 字符（原 8792 字节）」—— 4792 = 8792-2400-1600，正是 `internal/gateway`
// 的 `maskToolOutput` **首尾窗**（不用 `--full` 的第二层，`code show` 自己并没有整体上限）。
//
// 治法（✗ 不改默认输出 · ✗ 不动 `code show` 的 stdout 口径）：① `code show --out <件>` 把整段正文
// 逐字节落盘（外壳照仓内先例 `outEmitRun`），stdout 只回一行回执；② 遮罩的省略记号对 `code show`
// 给出**确切**续读（件名 + 被挖掉那段的起止行 —— TSV 首列就是行号，算得准）。
//
// 两组判据：① `--out` 落盘内容与 `--full` 的 stdout **逐字节同**；② 省略记号里那条照抄命令**真跑**
// 拿得到被省掉的那段（含只在中段出现过的标记）。
package main_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/gateway"
)

// codeShowOutMidFile —— 造 n 行、每行约 60 字节的件；`mark` 落在 `markLine` 那行（检验中段是否被挖）。
func codeShowOutMidFile(t *testing.T, root, rel string, n, pad, markLine int) {
	t.Helper()
	var sb strings.Builder
	for i := 1; i <= n; i++ {
		mark := ""
		if i == markLine {
			mark = "MIDMARK"
		}
		fmt.Fprintf(&sb, "L%d %s%s\n", i, strings.Repeat("字", pad), mark)
	}
	mustWrite(t, filepath.Join(root, rel), sb.String())
}

// TestCodeShowOut_ByteIdentical —— ① 落盘与 stdout 逐字节同（`--out` 不是「再渲染一遍」）。
func TestCodeShowOut_ByteIdentical(t *testing.T) {
	bin := zergBinaryFromSource(t)
	root := syntheticRepo(t, "exit 0\n")
	rel := "big/big.txt"
	codeShowOutMidFile(t, root, rel, 120, 18, 80)

	rc, plain, errb := execCase(t, bin, root, "code", "show", rel, "--full")
	if rc != 0 {
		t.Fatalf("`--full` ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	if strings.Contains(plain, "省略") {
		t.Fatalf("壳内 `--full` 不该有省略记号（第二层在工具面、不在 code show）：%q", plain)
	}
	dump := filepath.Join(root, "dump.tsv")
	rc, out, errb := execCase(t, bin, root, "code", "show", rel, "--full", "--out", dump)
	if rc != 0 {
		t.Fatalf("`--out` ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	b, err := os.ReadFile(dump)
	if err != nil {
		t.Fatalf("落盘件读不到：%v", err)
	}
	if string(b) != plain {
		t.Fatalf("`--out` 落盘必须与 stdout 逐字节同：落盘 %d 字节 / stdout %d 字节", len(b), len(plain))
	}
	if out == plain {
		t.Errorf("落盘档 stdout 不该再吐一遍全文（正是本缺口要治的回包体积）")
	}
	for _, want := range []string{"已写入 " + dump, fmt.Sprintf(" %d 字节", len(b)), "sha256 "} {
		if !strings.Contains(out, want) {
			t.Errorf("回执缺 %q：%q", want, out)
		}
	}
}

// TestCodeShowGatewayContinuation —— ② 省略记号给的确切续读命令真跑得到被省掉的那段。
func TestCodeShowGatewayContinuation(t *testing.T) {
	bin := zergBinaryFromSource(t)
	root := syntheticRepo(t, "exit 0\n")
	rel := "big/mid.txt"
	codeShowOutMidFile(t, root, rel, 60, 120, 30) // 61 行 ≤ 101 ⇒ 走「字符窗」那一支（与 edge-node 实测同支）

	rc, full, errb := execCase(t, bin, root, "code", "show", rel, "--full")
	if rc != 0 {
		t.Fatalf("`--full` ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	if len(full) <= 4000 {
		t.Fatalf("夹具不够大（%d 字节）⇒ 撞不到 4000 字节首尾窗", len(full))
	}

	msgs := []map[string]interface{}{
		{"role": "assistant", "tool_calls": []interface{}{map[string]interface{}{
			"id": "c1",
			"function": map[string]interface{}{
				"arguments": `{"command":"zerg code show ` + rel + ` --full"}`,
			},
		}}},
		{"role": "tool", "tool_call_id": "c1", "content": full},
	}
	trimmed, changed := gateway.TrimNoise(msgs)
	if !changed || len(trimmed) != 2 {
		t.Fatalf("遮罩没生效：changed=%v len=%d", changed, len(trimmed))
	}
	masked, _ := trimmed[1]["content"].(string)
	if !strings.Contains(masked, "中间省略") {
		t.Fatalf("没有中间省略记号 ⇒ 夹具没撞上第二层：%q", masked[:120])
	}
	if strings.Contains(masked, "MIDMARK") {
		t.Fatalf("中段没被挖 ⇒ 夹具不成立")
	}

	re := regexp.MustCompile(`zerg code show ` + regexp.QuoteMeta(rel) + ` --offset (\d+) --limit (\d+) --full`)
	m := re.FindStringSubmatch(masked)
	if m == nil {
		t.Fatalf("省略记号没给**确切**续读命令（件名 + 行号）：%q", masked)
	}
	// 两层读数（本判据件自证）：真命令 stdout 字节 ⇄ 遮罩后回包字节 + 记号原文。
	if i, j := strings.Index(masked, "[中间省略 "), strings.Index(masked, "]...\n"); i >= 0 && j > i {
		t.Logf("读数：CLI stdout %d 字节 ⇒ 蛋侧回包 %d 字节；记号原文：%s", len(full), len(masked), masked[i:j+1])
	}
	if !strings.Contains(masked, "`zerg code show "+rel+" --full --out ") {
		t.Errorf("省略记号没给「落盘再分段读」那条：%q", masked)
	}
	rc, seg, errb := execCase(t, bin, root, "code", "show", rel, "--offset", m[1], "--limit", m[2], "--full")
	if rc != 0 {
		t.Fatalf("照抄的续读命令跑不通（--offset %s --limit %s）：rc=%d · stderr=%s", m[1], m[2], rc, errb)
	}
	if !strings.Contains(seg, "MIDMARK") {
		t.Fatalf("续读命令没拿到被省掉的那段（--offset %s --limit %s）", m[1], m[2])
	}
}

// TestCodeShowGatewayContinuationLines —— 第二层的**另一支**（行数窗：>101 行，README 101 行档就是它）
// 同样必须给 `code show` 的**确切**续读，✗ 只留一句「用 read offset/limit 分段重读」。
func TestCodeShowGatewayContinuationLines(t *testing.T) {
	bin := zergBinaryFromSource(t)
	root := syntheticRepo(t, "exit 0\n")
	rel := "big/lines.txt"
	codeShowOutMidFile(t, root, rel, 120, 18, 80)

	rc, full, errb := execCase(t, bin, root, "code", "show", rel, "--full")
	if rc != 0 {
		t.Fatalf("`--full` ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	msgs := []map[string]interface{}{
		{"role": "assistant", "tool_calls": []interface{}{map[string]interface{}{
			"id": "c1",
			"function": map[string]interface{}{
				"arguments": `{"command":"zerg code show ` + rel + ` --full"}`,
			},
		}}},
		{"role": "tool", "tool_call_id": "c1", "content": full},
	}
	trimmed, _ := gateway.TrimNoise(msgs)
	masked, _ := trimmed[1]["content"].(string)
	if !strings.Contains(masked, "此处省略") {
		t.Fatalf("没有行窗省略记号：%q", masked[:120])
	}
	re := regexp.MustCompile(`zerg code show ` + regexp.QuoteMeta(rel) + ` --offset (\d+) --limit (\d+) --full`)
	m := re.FindStringSubmatch(masked)
	if m == nil {
		t.Fatalf("行窗省略记号没给确切续读命令：%q", masked)
	}
	rc, seg, errb := execCase(t, bin, root, "code", "show", rel, "--offset", m[1], "--limit", m[2], "--full")
	if rc != 0 {
		t.Fatalf("照抄的续读命令跑不通：rc=%d · stderr=%s", rc, errb)
	}
	if !strings.Contains(seg, "MIDMARK") {
		t.Fatalf("续读命令没拿到被省掉那一行（--offset %s --limit %s）", m[1], m[2])
	}
}
