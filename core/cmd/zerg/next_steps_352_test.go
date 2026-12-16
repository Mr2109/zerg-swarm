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
	"regexp"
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

// jobStartIDRe —— job id 的形状（`job-<yyyyMMdd>-<HHmmss>-<4 位十六进制>`；真源是 `cmdJobStart`）。
var jobStartIDRe = regexp.MustCompile(`^job-\d{8}-\d{6}-[0-9a-f]{4}$`)

// TestJobStartReceiptNextSteps —— `job start` 的回执末尾必须给**可照抄**的下一步，且印真 job id。
//
// 病根（2026-11-06 对话实测）：回执只有 `job 已提交 <id>（日志 …）` ⇒ 人拿到 id 后不知道
// 怎么看结果 / 怎么查状态 / 怎么清。四格判据（缺任一条，这套「下一步」就是摆设）：
//
//	① 首行给出**真 id**（形状对，且不是 `<id>` 占位符）；
//	② `下一步：` 段恰好 3 行，且**每行都含那个真 id**（照抄即用；占位符版本在这里死）；
//	③ 看状态那条**真跑得通**（`job status --id <真 id>` 退 0 —— 不许只长得像命令）；
//	④ 清理面如实：出现「暂无清理命令」，且**不出现**命令树里没有的 `job clean`。
func TestJobStartReceiptNextSteps(t *testing.T) {
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	var so, se bytes.Buffer
	if rc := zerg.RunForTest([]string{"job", "start", "--", "true"}, &so, &se); rc != 0 {
		t.Fatalf("`job start -- true` 应退 0，得 %d（stderr=%q）", rc, se.String())
	}
	text := so.String()
	first, _, _ := strings.Cut(text, "\n")
	if !strings.HasPrefix(first, "job 已提交 ") {
		t.Fatalf("回执首行应为提交结果，得 %q", first)
	}
	jobID, _, ok := strings.Cut(strings.TrimPrefix(first, "job 已提交 "), "（日志 ")
	if !ok || !jobStartIDRe.MatchString(jobID) {
		t.Fatalf("回执要给真 job id（形如 job-20260101-000000-abcd），得首行 %q", first)
	}
	steps := []string{}
	for _, ln := range strings.Split(text, "\n")[1:] {
		if strings.HasPrefix(ln, "下一步：") {
			steps = append(steps, ln)
		}
	}
	if len(steps) != 3 {
		t.Fatalf("下一步应为 3 行（看状态 / 看结果 / 清理），得 %d：%q", len(steps), steps)
	}
	for i, s := range steps {
		if !strings.Contains(s, jobID) {
			t.Errorf("第 %d 行下一步没带真 job id %q：%q", i+1, jobID, s)
		}
	}
	if !strings.Contains(steps[0], "job status --id") || !strings.Contains(steps[1], "job result --id") {
		t.Errorf("前两行应分别是看状态 / 看结果：%q", steps[:2])
	}
	// ③ 那条命令真跑一遍（状态面 rc=0 的两种情形：未退出=运行中 · 已退出=rc.txt 读得到）。
	var st, ste bytes.Buffer
	if rc := zerg.RunForTest([]string{"job", "status", "--id", jobID}, &st, &ste); rc != 0 {
		t.Errorf("下一步给的 `job status --id %s` 真跑退 %d（stderr=%q）", jobID, rc, ste.String())
	}
	// ④ 清理面：如实写「暂无」，不许编命令树里没有的名字。
	if !strings.Contains(steps[2], "暂无清理命令") {
		t.Errorf("清理那行应如实写「暂无清理命令」，得 %q", steps[2])
	}
	if strings.Contains(text, "job clean") {
		t.Errorf("回执给了命令树里不存在的 `job clean`：%q", text)
	}
}
