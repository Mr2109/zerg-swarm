// next_steps_exist_test.go —— 「下一步」三条的**存在性过滤**：负控 + 前四行逐字不动（内部包 · 够得着 `usageNextSteps`）。
//
// 为什么落在 `package main`：负控要喂**命令树里根本没有的**路径（`command{path: …}` 合成体），
// 外部包只能按真路径跑 ⇒ 造不出「不存在」那一态，判据就只能是恒绿空转。真跑/逐条面在
// `next_steps_352_test.go`（`package main_test` · `zerg.RunForTest`）。
package main

import (
	"bytes"
	"strings"
	"testing"
)

// nextStepHead / nextStepCmds —— 把渲染输出切成「下一步」之前的那几行与「下一步」里的命令行。
func nextStepHead(out string) (string, []string) {
	i := strings.Index(out, "下一步（")
	if i < 0 {
		return out, nil
	}
	head := out[:i]
	var cmds []string
	for _, ln := range strings.Split(out[i:], "\n")[1:] {
		body := strings.TrimPrefix(ln, "  ")
		if body == ln || !strings.HasPrefix(body, progName+" ") {
			continue
		}
		if j := strings.Index(body, "  # "); j >= 0 {
			body = body[:j]
		}
		cmds = append(cmds, strings.TrimRight(body, " "))
	}
	return head, cmds
}

// legacyUsageHead —— 修前 `cmdUsageHelp` 的前四段（用法 / summary / 参数 / `--json`）逐字重建，
// 再接上「示例：」段（T39 新增 · 排在 `--json` 之后、「下一步」之前）。
// 本函数是**对照物**：新渲染出来的 head 与它逐字节不等即红（任务硬线：这四行不许动；
// 示例段同样逐字对拍 —— ✗ 不许因为「多了示例」就把对照物削成只剩四行，那等于删掉对四行的校验）。
func legacyUsageHead(c *command) string {
	var b strings.Builder
	usage := strings.TrimSpace(c.usage)
	if usage == "" {
		usage = progName + " " + strings.Join(c.path, " ")
	}
	b.WriteString(usage + "\n")
	if s := strings.TrimSpace(c.summary); s != "" {
		b.WriteString("  " + s + "\n")
	}
	for _, a := range c.args {
		b.WriteString("  参数: " + a + "\n")
	}
	if len(c.fields) > 0 {
		b.WriteString("  --json <字段>: " + strings.Join(c.fields, ",") + "\n")
	}
	for _, e := range c.examples {
		b.WriteString("  示例：" + e + "\n")
	}
	return b.String()
}

// TestNextStepsKeepLegacyFourLines —— 前四行（用法/summary/参数/--json）字节顺序与内容一字不动。
func TestNextStepsKeepLegacyFourLines(t *testing.T) {
	for _, c := range catalog() {
		var buf bytes.Buffer
		if rc := cmdUsageHelp(c, &buf); rc != 0 {
			t.Fatalf("%s：`--help` 应退 0，得 %d", joinPath(c.path), rc)
		}
		head, _ := nextStepHead(buf.String())
		if want := legacyUsageHead(c); head != want {
			t.Errorf("%s：前四行被改了\n got=%q\nwant=%q", joinPath(c.path), head, want)
		}
	}
}

// TestNextStepsExistenceFilterNegControl —— 负控：命令树里不存在的「下一步」必须**静默剔除**。
//
// 三格对照（同一条判据、三种合成路径），缺任何一格这条过滤都可能是恒绿：
//
//	① 族与动作都不在册 ⇒ 三条只剩 `zerg help dangerous`（主题表真有的那一条）；
//	② 族在册、动作不在册 ⇒ 留下族面 + 危险档，**本条 --help 那条被剔**（证明是逐条过滤，不是全灭/全留）；
//	③ 真命令（`chat send`）⇒ 三条齐（证明过滤没有误杀）。
func TestNextStepsExistenceFilterNegControl(t *testing.T) {
	cases := []struct {
		name string
		cmd  *command
		want []string
	}{
		{"族与动作都不在册", &command{path: []string{"nosuchfam", "nosuchact"}},
			[]string{progName + " help dangerous"}},
		{"族在册·动作不在册", &command{path: []string{"chat", "nosuchact"}},
			[]string{progName + " help chat", progName + " help dangerous"}},
		{"真命令·三条齐", &command{path: []string{"chat", "send"}},
			[]string{progName + " help chat", progName + " chat send --help", progName + " help dangerous"}},
	}
	for _, tc := range cases {
		var buf bytes.Buffer
		cmdUsageHelp(tc.cmd, &buf)
		_, got := nextStepHead(buf.String())
		if strings.Join(got, "|") != strings.Join(tc.want, "|") {
			t.Errorf("%s：下一步应为 %v，得 %v（全文=%q）", tc.name, tc.want, got, buf.String())
		}
		for _, g := range got {
			if !usageNextStepLive(strings.Fields(g)) {
				t.Errorf("%s：印出来的 %q 存在性判据为假（印了跑不了的一条）", tc.name, g)
			}
		}
	}
	// ② 的额外一条：被剔掉的那条**不许**以任何形式出现（含说明列）。
	var buf bytes.Buffer
	cmdUsageHelp(&command{path: []string{"chat", "nosuchact"}}, &buf)
	if strings.Contains(buf.String(), "chat nosuchact --help") {
		t.Errorf("不存在的动作仍被印出：%q", buf.String())
	}
}

// TestNextStepsNilAndEmptyCommand —— 没有路径的合成体（族根）不出下一步段（不 panic、不印空标题）。
func TestNextStepsNilAndEmptyCommand(t *testing.T) {
	for _, c := range []*command{nil, {path: nil}} {
		if got := usageNextSteps(c); len(got) != 0 {
			t.Errorf("空路径命令不该有下一步，得 %v", got)
		}
	}
}
