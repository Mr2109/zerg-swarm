// next_steps_352_test.go —— 全部在册命令的 `--help` 末段必须是**三条现跑可执行**的下一步。
//
// 判据（模板层一条渲染器 `usageNextSteps` 推开到全树，不逐条补文案）：
//
//	① 逐条（命令树现读，不抽样、不写死条数）：`zerg <路径> --help` 退 0；
//	② 末 4 行 = 标题（`下一步（N 条都能直接照抄）：`）+ N 条命令行，N == 3（本树每条命令的族面 / 自身 / 危险档面都在）；
//	③ 那三条**真的能执行**：逐条现跑退 0（`zerg help <族>` / `zerg <本体> --help` / `zerg help dangerous`）；
//	④ 负控：旧尾句「见 'zerg help' 看命令树。」一个字都不许留。
//
// 落点：`package main_test` ＋ `zerg.RunForTest` —— 跑当前源码，不起子进程、不碰状态目录。
package main_test

import (
	"bytes"
	"strings"
	"testing"

	zerg "github.com/Mr2109/zerg-swarm/core/cmd/zerg"
)

// helpTailOldSentence —— 修前 `--help` 末行（负控：必须消失）。
const helpTailOldSentence = "见 'zerg help' 看命令树。"

// helpTailCmds —— 从一份 `--help` 输出里取「下一步」段的命令行（去掉对齐与 `#` 说明列）。
func helpTailCmds(out string) []string {
	i := strings.Index(out, "下一步（")
	if i < 0 {
		return nil
	}
	var cmds []string
	for _, ln := range strings.Split(out[i:], "\n")[1:] {
		body := strings.TrimPrefix(ln, "  ")
		if body == ln || !strings.HasPrefix(body, "zerg ") {
			continue
		}
		if j := strings.Index(body, "  # "); j >= 0 {
			body = body[:j]
		}
		cmds = append(cmds, strings.TrimRight(body, " "))
	}
	return cmds
}

// TestNextStepsEveryCommandTail —— 全树逐条：末段三条 + 三条都现跑得通 + 旧尾句消失。
func TestNextStepsEveryCommandTail(t *testing.T) {
	paths := zerg.CommandPathsForTest()
	if len(paths) < 300 {
		t.Fatalf("命令树只读回 %d 条（<300 ⇒ 判据不可判，疑似读法坏了）", len(paths))
	}
	ran := map[string]int{} // 三条命令各自的现跑退码缓存（族面 67 条重复，只跑一次）
	tail := func(argv []string) (string, int) {
		key := strings.Join(argv, " ")
		if rc, ok := ran[key]; ok {
			return "", rc
		}
		var so, se bytes.Buffer
		rc := zerg.RunForTest(argv, &so, &se)
		ran[key] = rc
		return so.String(), rc
	}
	for _, p := range paths {
		argv := append(strings.Fields(p), "--help")
		out, rc := tail(argv)
		if rc != 0 {
			t.Errorf("%s：`--help` 退 %d（判据不可判）", p, rc)
			continue
		}
		if strings.Contains(out, helpTailOldSentence) {
			t.Errorf("zerg %s --help：旧尾句 %q 还在", p, helpTailOldSentence)
		}
		cmds := helpTailCmds(out)
		if len(cmds) != 3 {
			t.Errorf("zerg %s --help：末段只有 %d 条命令（要 3 条）：%v\n%s", p, len(cmds), cmds, out)
			continue
		}
		want := []string{
			"zerg help " + strings.Fields(p)[0],
			"zerg " + p + " --help",
			"zerg help dangerous",
		}
		for i := range want {
			if cmds[i] != want[i] {
				t.Errorf("zerg %s --help：第 %d 条应为 %q，得 %q", p, i+1, want[i], cmds[i])
			}
		}
		// ③ 三条**真的能执行**（不是只长得像命令）。`RunForTest` 收的是**不带程序名**的 argv。
		for _, c := range cmds {
			args := strings.Fields(c)
			if len(args) == 0 || args[0] != "zerg" {
				t.Errorf("zerg %s --help 给出的 %q 不以 zerg 起头", p, c)
				continue
			}
			args = args[1:]
			if rc, ok := ran[c]; ok && rc == 0 {
				continue
			}
			var so, se bytes.Buffer
			if rc := zerg.RunForTest(args, &so, &se); rc != 0 {
				t.Errorf("zerg %s --help 给出的 %q 真跑退 %d（stderr=%q）", p, c, rc, se.String())
			}
			ran[c] = 0
		}
	}
	t.Logf("覆盖 %d 条命令 · 现跑 %d 条不同的下一步命令", len(paths), len(ran))
}
