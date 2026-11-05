// chat_help_next_steps_test.go —— chat 族每条动作的 `--help` 末尾必须给**可直接照抄**的下一步。
//
// 判据（task-1793889408974786000）：本族 22 条动作的 `--help` 末尾此前只有一句
// 「见 'zerg help' 看命令树。」—— 一个可执行命令都没有。本条钉三件：
//
//	① 正控（逐条现跑）：每条动作的 `--help` 退 0，且末 6 行里**至少 2 条**以 `zerg ` 开头的命令
//	   （真实现读 3 条：本族全部动作 / 本动作完整用法 / 危险档三态），三条各自逐字在；
//	② 负控：旧尾句（`见 'zerg help' 看命令树。`）**必须消失** —— 否则「换了」这句话没有牙
//	   （旧句留着、新句顺手加一句，本条就抓不住）；
//	③ 裸入口 `chat`：用法串旁的 `|` 说明（三选一，不是字面分隔符）在人面上逐字在。
//
// 动作清单**不写死**：从 `zerg help chat` 现跑输出里读（`  zerg chat <路径…> [用法]`），
// 命令树加一条本族动作，本条跟着覆盖一条（本仓「现读 > 冻结常量」的同一条口径）。
//
// 落点：`package main_test` ＋ `zerg.RunForTest` —— 跑**当前源码**的行为（不是盘上旧制品），
// 只读、不起子进程、不碰状态目录。
package main_test

import (
	"bytes"
	"strings"
	"testing"

	zerg "github.com/Mr2109/zerg-swarm/core/cmd/zerg"
)

// chatHelpOldTail —— 修前的尾句（负控：它必须不再出现）。
const chatHelpOldTail = "见 'zerg help' 看命令树。"

// chatHelpActionPaths —— 从 `zerg help chat` 现跑读本族全部动作路径（`["chat","send"]` 这种）。
// 只认「`  zerg chat ` 开头 + 路径段一直读到第一个用法 token（`[`/`<`/`-`）」的行；
// 裸入口那一行首个 token 就是 `[--session …]` ⇒ 自然被排除（它不是一条子动作）。
func chatHelpActionPaths(t *testing.T) [][]string {
	t.Helper()
	var so, se bytes.Buffer
	if rc := zerg.RunForTest([]string{"help", "chat"}, &so, &se); rc != 0 {
		t.Fatalf("`zerg help chat` 应退 0，得 %d（stderr=%q）", rc, se.String())
	}
	var out [][]string
	for _, ln := range strings.Split(so.String(), "\n") {
		if !strings.HasPrefix(ln, "  zerg chat ") {
			continue
		}
		var seg []string
		usable := true
		for _, tok := range strings.Fields(strings.TrimPrefix(ln, "  zerg chat ")) {
			if strings.HasPrefix(tok, "[") || strings.HasPrefix(tok, "<") || strings.HasPrefix(tok, "-") {
				break
			}
			seg = append(seg, tok)
		}
		if !usable || len(seg) == 0 {
			continue
		}
		out = append(out, append([]string{"chat"}, seg...))
	}
	return out
}

// TestChatHelpNextStepsEveryAction —— ① 正控（逐条）+ ② 负控（旧尾句消失）。
func TestChatHelpNextStepsEveryAction(t *testing.T) {
	actions := chatHelpActionPaths(t)
	if len(actions) < 20 {
		t.Fatalf("`zerg help chat` 只读回 %d 条动作（<20 ⇒ 判据不可判，疑似读法坏了）", len(actions))
	}
	for _, path := range actions {
		argv := append(append([]string{}, path...), "--help")
		var so, se bytes.Buffer
		if rc := zerg.RunForTest(argv, &so, &se); rc != 0 {
			t.Errorf("%v：`--help` 应退 0，得 %d（stderr=%q）", argv, rc, se.String())
			continue
		}
		out := so.String()
		// ② 负控：旧尾句一个字都不许留。
		if strings.Contains(out, chatHelpOldTail) {
			t.Errorf("%v：旧尾句 %q 还在（下一步没换掉）", argv, chatHelpOldTail)
		}
		// ① 三条逐字在（族面 / 本条完整用法 / 危险档三态）。
		want := []string{
			"zerg help chat",
			"zerg " + strings.Join(path, " ") + " --help",
			"zerg help dangerous",
		}
		for _, w := range want {
			if !strings.Contains(out, w) {
				t.Errorf("%v：末尾缺可照抄的一条 %q", argv, w)
			}
		}
		// ① 形状：末 6 行里以 `zerg ` 开头的命令 ≥ 2 条（任务单判据栏逐字）。
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		if len(lines) > 6 {
			lines = lines[len(lines)-6:]
		}
		n := 0
		for _, ln := range lines {
			if strings.HasPrefix(strings.TrimLeft(ln, " "), "zerg ") {
				n++
			}
		}
		if n < 2 {
			t.Errorf("%v：末 6 行里可照抄的 `zerg ` 命令只有 %d 条（判据要 ≥2）：\n%s", argv, n, strings.Join(lines, "\n"))
		}
	}
}

// TestChatHelpBareExplainsPipe —— ③ 裸入口 `chat`：用法串里的 `|` 有三选一说明（不是字面分隔符）。
func TestChatHelpBareExplainsPipe(t *testing.T) {
	var so, se bytes.Buffer
	if rc := zerg.RunForTest([]string{"chat", "--help"}, &so, &se); rc != 0 {
		t.Fatalf("`zerg chat --help` 应退 0，得 %d（stderr=%q）", rc, se.String())
	}
	out := so.String()
	const note = "`|` = 三选一，不是字面分隔符"
	if !strings.Contains(out, note) {
		t.Errorf("裸 `chat --help` 缺 `|` 说明 %q：\n%s", note, out)
	}
	// 说明必须落在用法串之后（旁注），不是被塞进用法串本身。
	pipeIdx := strings.Index(out, note)
	usageIdx := strings.Index(out, "zerg chat [--session")
	if usageIdx < 0 || pipeIdx < usageIdx {
		t.Errorf("`|` 说明没落在用法串之后（usage=%d · note=%d）：\n%s", usageIdx, pipeIdx, out)
	}
	if strings.Contains(out, chatHelpOldTail) {
		t.Errorf("裸 `chat --help`：旧尾句 %q 还在", chatHelpOldTail)
	}
}
