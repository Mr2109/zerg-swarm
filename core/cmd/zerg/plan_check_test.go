// plan_check_test.go —— `zerg plan check <件>` 十三条机检的机检（L1-T7 · task-1793904850630182000）。
//
// 验收面（照题面）：
//
//	① 十个畸形样本逐条判红，且**判词点名「哪一步 · 哪个字段 · 期望什么」**（形态由
//	  `planCheckLineRE` 逐字钉住 —— 判词退化成「有错」就当场红）；
//	② 正样本 rc=0（十条全过，一条判词都不许出）；
//	③ `go test ./cmd/zerg -run 'PlanCheck'` rc=0；
//	④ 第 3 条**不误杀外部工具**（`go build` / `bash` / `git log` 放行），且 `git commit` 走第 11 条 ——
//	  判词 ✗ 再写「照此执行会退 2」（对外部工具不成立）；
//	⑤ 第 12 / 13 条（`TestPlanCheckRollbackAndPlaceholder`）：退点 / 自检的 git 写面、占位符形态
//	  （`sha_before` · `<…>` · `…` · `TODO|TBD|xxx|占位` · `--replace-inline-b64` 假补丁）逐格一红一绿，
//	  且既有十一条用例不回归。
//
// ★ 每个畸形样本都只差**一处**（其余格照正样本填满）⇒ 断言「判词条数 = 1」同时钉住**精确性**
// （多报一条当场红），不只是「好歹报了点东西」。
package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// planCheckLineRE —— 判词的**形态判据**：检查号 · 哪一步 · 哪个字段 · 期望 · 实得 · 一句为什么。
var planCheckLineRE = regexp.MustCompile(`^\[检查(?:1[0-3]|[1-9])\] (?:件级|第 [0-9]+ 步) · 字段 [a-z_.]+ · 期望 .+ · 实得 .+ —— .+$`)

// planShaHex —— 具体值（40 位十六进制 sha）：第 13 条只收「占位形态」，真 sha 必须放行。
const planShaHex = "3f2a1b9c4d5e6f708192a3b4c5d6e7f8091a2b3c"

// planRollbackOK —— 合格退点：zerg 命令面（`zerg dev rollback <件> --session <id>`）。
const planRollbackOK = "zerg dev rollback core/a.go --session s-0123456789ab"

// planStep1 —— 正样本的第 1 步（写步 · 六格齐全）。
const planStep1 = `{"step":1,"cmd":"zerg fs write core/a.go","effect":"write","targets":["core/a.go"],` +
	`"rollback":"zerg dev rollback core/a.go --session s-0123456789ab","expect_rc":0,` +
	`"preconditions":{"snapshot":[{"target":"core/a.go","expect":"` + planShaHex + `"}]},` +
	`"check_cmd":"zerg fs read core/a.go","check_expect_rc":0,"why":""}`

// planStep2 —— 正样本的第 2 步（读步 · 无 targets）。
const planStep2 = `{"step":2,"cmd":"zerg fs read core/b.go","effect":"read","expect_rc":2,"why":""}`

// planStep3 —— 正样本的第 3 步：cmd 里带 `$OUT` 占位，**已在 preconditions.vars 声明** ⇒ 第 9 条放行。
const planStep3 = `{"step":3,"cmd":"zerg fs read $OUT","effect":"read","expect_rc":0,` +
	`"preconditions":{"snapshot":[],"vars":{"OUT":"~/.zerg/state/out.md"}},"why":"占位已在 preconditions.vars 声明"}`

func planJSON(steps ...string) string {
	return `{"plan_id":"PLAN-0123456789ab","steps":[` + strings.Join(steps, ",") + `]}`
}

func TestPlanCheckTenRules(t *testing.T) {
	cases := []struct {
		name      string
		plan      string
		wantRule  int    // 该样本要触发的检查号
		wantField string // 判词点名的字段
		wantStep  string // 判词点名的步（「件级」/「第 N 步」）
		wantCount int    // 判词总条数（多报也算红 ⇒ 钉住精确性）
	}{
		{
			name:      "① plan_id 缺失",
			plan:      `{"steps":[` + planStep1 + `]}`,
			wantRule:  1,
			wantField: "plan_id",
			wantStep:  "件级",
			wantCount: 1,
		},
		{
			name:      "① plan_id 格式不符",
			plan:      `{"plan_id":"PLAN-zz","steps":[` + planStep1 + `]}`,
			wantRule:  1,
			wantField: "plan_id",
			wantStep:  "件级",
			wantCount: 1,
		},
		{
			name:      "② step 非从 1 连续（跳号）",
			plan:      planJSON(planStep1, `{"step":3,"cmd":"zerg fs read core/b.go","effect":"read","expect_rc":2}`),
			wantRule:  2,
			wantField: "step",
			wantStep:  "第 2 步",
			wantCount: 1,
		},
		{
			name:      "③ cmd 首词未登记",
			plan:      planJSON(`{"step":1,"cmd":"zerg frobnicate core/a.go","effect":"read","expect_rc":0}`),
			wantRule:  3,
			wantField: "cmd",
			wantStep:  "第 1 步",
			wantCount: 1,
		},
		{
			name: "④ effect=write 缺 targets",
			plan: planJSON(`{"step":1,"cmd":"zerg fs write core/a.go","effect":"write",` +
				`"rollback":"zerg dev rollback core/a.go --session s-0123456789ab","expect_rc":0}`),
			wantRule:  4,
			wantField: "targets",
			wantStep:  "第 1 步",
			wantCount: 1,
		},
		{
			name: "⑤ effect=write 缺 rollback",
			plan: planJSON(`{"step":1,"cmd":"zerg fs write core/a.go","effect":"write","targets":["core/a.go"],` +
				`"expect_rc":0,"preconditions":{"snapshot":["core/a.go"]}}`),
			wantRule:  5,
			wantField: "rollback",
			wantStep:  "第 1 步",
			wantCount: 1,
		},
		{
			name:      "⑥ expect_rc 不在闭集",
			plan:      planJSON(`{"step":1,"cmd":"zerg fs read core/b.go","effect":"read","expect_rc":7}`),
			wantRule:  6,
			wantField: "expect_rc",
			wantStep:  "第 1 步",
			wantCount: 1,
		},
		{
			name: "⑦ snapshot 未覆盖全部 targets",
			plan: planJSON(`{"step":1,"cmd":"zerg fs write core/a.go","effect":"write",` +
				`"targets":["core/a.go","core/b.go"],"rollback":"zerg dev rollback core/a.go --session s-0123456789ab","expect_rc":0,` +
				`"preconditions":{"snapshot":["core/a.go"]}}`),
			wantRule:  7,
			wantField: "preconditions.snapshot",
			wantStep:  "第 1 步",
			wantCount: 1,
		},
		{
			name: "⑧ check_cmd 有但缺 check_expect_rc",
			plan: planJSON(`{"step":1,"cmd":"zerg fs read core/b.go","effect":"read","expect_rc":0,` +
				`"check_cmd":"zerg fs read core/b.go"}`),
			wantRule:  8,
			wantField: "check_expect_rc",
			wantStep:  "第 1 步",
			wantCount: 1,
		},
		{
			name:      "⑨ cmd 里含未展开的占位",
			plan:      planJSON(`{"step":1,"cmd":"zerg fs write <件>","effect":"read","expect_rc":0}`),
			wantRule:  9,
			wantField: "cmd",
			wantStep:  "第 1 步",
			wantCount: 1,
		},
		{
			name: "⑩ 同一 plan 内 targets 重复且该步无 why",
			plan: planJSON(
				`{"step":1,"cmd":"zerg fs write core/a.go","effect":"write","targets":["core/a.go"],`+
					`"rollback":"zerg dev rollback core/a.go --session s-0123456789ab","expect_rc":0,"preconditions":{"snapshot":["core/a.go"]}}`,
				`{"step":2,"cmd":"zerg fs write core/a.go","effect":"write","targets":["core/a.go"],`+
					`"rollback":"zerg dev rollback core/a.go --session s-0123456789ab","expect_rc":0,"preconditions":{"snapshot":["core/a.go"]}}`),
			wantRule:  10,
			wantField: "why",
			wantStep:  "第 2 步",
			wantCount: 2, // 两步都没写 why ⇒ 两步各一条
		},
	}

	roots := planCommandRoots()
	if len(roots) == 0 {
		t.Fatal("命令树首词闭集是空的（`commands` 没装配？）⇒ 第 3 条判不了")
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			doc, err := planCheckLoad([]byte(c.plan))
			if err != nil {
				t.Fatalf("样本本身不是合法 JSON：%v", err)
			}
			got := planCheckFindings(doc, roots)
			if len(got) != c.wantCount {
				lines := make([]string, 0, len(got))
				for _, f := range got {
					lines = append(lines, f.line())
				}
				t.Fatalf("判词条数 = %d（要 %d）⇒ 多报/漏报都算红：\n%s",
					len(got), c.wantCount, strings.Join(lines, "\n"))
			}
			for _, f := range got {
				line := f.line()
				if !planCheckLineRE.MatchString(line) {
					t.Errorf("判词没按「检查号 · 哪一步 · 哪个字段 · 期望 · 实得」的形态给：%q", line)
				}
			}
			hit := false
			for _, f := range got {
				if f.Rule == c.wantRule && f.Field == c.wantField && f.stepText() == c.wantStep {
					hit = true
				}
			}
			if !hit {
				lines := make([]string, 0, len(got))
				for _, f := range got {
					lines = append(lines, f.line())
				}
				t.Fatalf("没点名「检查%d · %s · %s」：\n%s", c.wantRule, c.wantStep, c.wantField, strings.Join(lines, "\n"))
			}
		})
	}
}

// TestPlanCheckPositiveSample —— ② 正样本：十条全过 ⇒ 0 条判词、rc=0（端到端走命令面）。
func TestPlanCheckPositiveSample(t *testing.T) {
	doc, err := planCheckLoad([]byte(planJSON(planStep1, planStep2, planStep3)))
	if err != nil {
		t.Fatalf("正样本不是合法 JSON：%v", err)
	}
	if got := planCheckFindings(doc, planCommandRoots()); len(got) != 0 {
		lines := make([]string, 0, len(got))
		for _, f := range got {
			lines = append(lines, f.line())
		}
		t.Fatalf("正样本被判红 %d 条（要 0）⇒ 判据过严 = 假阳：\n%s", len(got), strings.Join(lines, "\n"))
	}

	path := filepath.Join(t.TempDir(), "plan.json")
	if err := os.WriteFile(path, []byte(planJSON(planStep1, planStep2, planStep3)), 0o644); err != nil {
		t.Fatalf("写临时件失败：%v", err)
	}
	var out, errb bytes.Buffer
	rc := cmdPlanCheck(&invocation{args: []string{path}, path: []string{"plan", "check"}}, &out, &errb)
	if rc != exitOK {
		t.Fatalf("正样本 rc = %d（要 0）· stdout=%s · stderr=%s", rc, out.String(), errb.String())
	}
	if !strings.Contains(out.String(), planCheckCountText(len(planCheckRules))+"条检查全过") {
		t.Errorf("正样本结论行没写「%s条检查全过」：%s", planCheckCountText(len(planCheckRules)), out.String())
	}
}

// TestPlanCheckMalformedEndToEnd —— 畸形件走命令面：rc=2，且 stdout 逐条点名步号与字段。
func TestPlanCheckMalformedEndToEnd(t *testing.T) {
	bad := planJSON(`{"step":1,"cmd":"zerg frobnicate core/a.go","effect":"read","expect_rc":7}`)
	path := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(path, []byte(bad), 0o644); err != nil {
		t.Fatalf("写临时件失败：%v", err)
	}
	var out, errb bytes.Buffer
	rc := cmdPlanCheck(&invocation{args: []string{path}, path: []string{"plan", "check"}}, &out, &errb)
	if rc != exitUsage {
		t.Fatalf("畸形件 rc = %d（要 2）· stdout=%s", rc, out.String())
	}
	for _, want := range []string{"[检查3] 第 1 步 · 字段 cmd", "[检查6] 第 1 步 · 字段 expect_rc"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("判词里缺 %q：\n%s", want, out.String())
		}
	}
}

// TestPlanCheckUnreadable —— 读不出来 / 不是 JSON ⇒ 2（不给结论，✗ 不退 0 假绿）。
func TestPlanCheckUnreadable(t *testing.T) {
	var out, errb bytes.Buffer
	rc := cmdPlanCheck(&invocation{args: []string{filepath.Join(t.TempDir(), "nope.json")},
		path: []string{"plan", "check"}}, &out, &errb)
	if rc != exitUsage {
		t.Fatalf("读不出来的件 rc = %d（要 2）", rc)
	}
	out.Reset()
	errb.Reset()
	bad := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(bad, []byte("{不是 JSON"), 0o644); err != nil {
		t.Fatalf("写临时件失败：%v", err)
	}
	rc = cmdPlanCheck(&invocation{args: []string{bad}, path: []string{"plan", "check"}}, &out, &errb)
	if rc != exitUsage {
		t.Fatalf("坏 JSON rc = %d（要 2）", rc)
	}
	if !strings.Contains(errb.String(), "不是合法 JSON") {
		t.Errorf("坏 JSON 的判词没写「不是合法 JSON」：%s", errb.String())
	}
}

// TestPlanCheckRouteRegistered —— `plan check <件>` 真在命令树上（✗ 只加了一个无人可达的 run）。
func TestPlanCheckRouteRegistered(t *testing.T) {
	var found *command
	for _, c := range commands {
		if strings.Join(c.path, " ") == "plan check" {
			found = c
			break
		}
	}
	if found == nil {
		t.Fatal("命令树里没有 `plan check`（cmdtable_plan.go 没登记？）")
	}
	if found.run == nil || found.kind != "PlanCheck" {
		t.Fatalf("`plan check` 登记不全：run=%v kind=%q", found.run != nil, found.kind)
	}
	if found.usage != planCheckUsage {
		t.Errorf("usage = %q（要与 planCheckUsage 逐字同源）", found.usage)
	}
	c, rest := resolve([]string{"plan", "check", "x.json"})
	if c == nil || strings.Join(c.path, " ") != "plan check" {
		t.Fatalf("`plan check x.json` 派发不到 `plan check`（落到 %v）", c)
	}
	if len(rest) != 1 || rest[0] != "x.json" {
		t.Errorf("位置参数被吃掉：rest=%v（要 [x.json]）", rest)
	}
}

// TestPlanCheckExternalToolsAndGitWrite —— ③ 第 3 条的两侧：合法外部工具**不许误杀**，
// 未知首词**仍拉**，git 写面子命令走第 11 条（新红），且判词不再断言「会退 2」。
func TestPlanCheckExternalToolsAndGitWrite(t *testing.T) {
	cases := []struct {
		name     string
		cmd      string
		wantRule int    // 0 ⇒ 一条判词都不许出
		wantGot  string // 判词「实得」里必须点到的字面
	}{
		{name: "go build 放行", cmd: "go build -C core ./..."},
		{name: "gofmt 放行", cmd: "gofmt -l core"},
		{name: "bash 脚本 放行", cmd: "bash scripts/gates/check-x.sh"},
		{name: "git log 放行", cmd: "git -C core log --oneline -1"},
		{name: "git show 放行", cmd: "git show HEAD:core/a.go"},
		{name: "git -C core log -1 放行", cmd: "git -C core log -1"},
		{name: "git commit 判红", cmd: "git commit -m x", wantRule: 11, wantGot: "git commit"},
		{name: "git push 判红", cmd: "git push origin main", wantRule: 11, wantGot: "git push"},
		// 写面扩集：会改工作树 / 索引 / 目录的都归第 11 条（✗ 不再落到「子命令不在只读清单」）。
		{name: "git checkout 判红", cmd: "git checkout -- core/a.go", wantRule: 11, wantGot: "git checkout"},
		{name: "git stash 判红", cmd: "git stash", wantRule: 11, wantGot: "git stash"},
		{name: "git clean -fd 判红", cmd: "git clean -fd", wantRule: 11, wantGot: "git clean"},
		{name: "git -c k=v restore 判红", cmd: "git -c core.pager=cat restore .", wantRule: 11, wantGot: "git restore"},
		{name: "git tag -d 判红", cmd: "git tag -d v1", wantRule: 11, wantGot: "git tag -d"},
		// 只读清单之外、又确非写面的子命令：仍按现行为判第 3 条（不漏、不误升）。
		{name: "git blame 判检查3", cmd: "git blame core/a.go", wantRule: 3, wantGot: "git blame"},
		{name: "git ls-files 判检查3", cmd: "git ls-files", wantRule: 3, wantGot: "git ls-files"},
		{name: "frobnicate 判红", cmd: "frobnicate core/a.go", wantRule: 3, wantGot: "frobnicate"},
		{name: "zerg 未登记子命令 判红", cmd: "zerg frobnicate core/a.go", wantRule: 3, wantGot: "frobnicate"},
	}
	roots := planCommandRoots()
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			plan := planJSON(`{"step":1,"cmd":"` + c.cmd + `","effect":"read","expect_rc":0}`)
			doc, err := planCheckLoad([]byte(plan))
			if err != nil {
				t.Fatalf("样本本身不是合法 JSON：%v", err)
			}
			got := planCheckFindings(doc, roots)
			if c.wantRule == 0 {
				if len(got) != 0 {
					lines := make([]string, 0, len(got))
					for _, f := range got {
						lines = append(lines, f.line())
					}
					t.Fatalf("%q 是合法外部工具步，却被判红 %d 条（误杀）：\n%s",
						c.cmd, len(got), strings.Join(lines, "\n"))
				}
				return
			}
			if len(got) != 1 {
				lines := make([]string, 0, len(got))
				for _, f := range got {
					lines = append(lines, f.line())
				}
				t.Fatalf("%q 应恰好 1 条判词（检查%d），实得 %d 条：\n%s",
					c.cmd, c.wantRule, len(got), strings.Join(lines, "\n"))
			}
			f := got[0]
			if f.Rule != c.wantRule {
				t.Fatalf("%q 落到检查%d（要检查%d）：%s", c.cmd, f.Rule, c.wantRule, f.line())
			}
			if !strings.Contains(f.Got, c.wantGot) {
				t.Errorf("判词「实得」没点到 %q：%s", c.wantGot, f.line())
			}
			if !planCheckLineRE.MatchString(f.line()) {
				t.Errorf("判词没按「检查号 · 哪一步 · 哪个字段 · 期望 · 实得」的形态给：%q", f.line())
			}
			// 旧判词「照此执行会退 2（未知命令）」对外部工具不成立 ⇒ 不许再出现在第 3 条里。
			if f.Rule == 3 && strings.Contains(f.Text, "退 2") {
				t.Errorf("第 3 条判词仍在断言退码（对外部工具不成立）：%s", f.line())
			}
			// 第 3 条有两形：未知首词（「不是已登记工具（清单：…）」）与 git 子命令不在只读清单。
			if f.Rule == 3 && !strings.Contains(f.Text, "不是已登记工具（清单：") &&
				!strings.Contains(f.Text, "不在只读清单") {
				t.Errorf("第 3 条判词没点名「不是已登记工具（清单：…）」或「不在只读清单」：%s", f.line())
			}
			if f.Rule == 11 && !strings.Contains(f.Text, "plan 步骤不允许写 git") {
				t.Errorf("第 11 条判词没写「plan 步骤不允许写 git」：%s", f.line())
			}
		})
	}
}

// TestPlanCheckRollbackAndPlaceholder —— 第 12 / 13 条（补 11 之后的两处盲区 · 复查实测暴露的那一类
// 「机检绿、真跑必炸」）：
//
//	① rollback=git restore ⇒ 12 红        ② rollback=zerg dev rollback … ⇒ 12 绿
//	③ cmd 带 --replace-inline-b64 d2-4672-plain ⇒ 13 红   ④ snapshot.expect=sha_before ⇒ 13 红
//	⑤ 真 sha 十六进制 ⇒ 绿                ⑥ 既有十一条用例不回归（正样本仍 0 条判词）
//
// ★ 每格仍只差**一处**（其余格照正样本填满）⇒ 断言「判词条数」同时钉住精确性。
func TestPlanCheckRollbackAndPlaceholder(t *testing.T) {
	shaPre := `{"snapshot":[{"target":"core/a.go","expect":"` + planShaHex + `"}]}`
	// writeStep —— 一格写步：cmd / rollback / preconditions 三个受判面可换，其余格填满。
	writeStep := func(cmd, rollback, pre string) string {
		return `{"step":1,"cmd":"` + cmd + `","effect":"write","targets":["core/a.go"],` +
			`"rollback":"` + rollback + `","expect_rc":0,"preconditions":` + pre + `,"why":""}`
	}
	const editCmd = "zerg dev edit --proposal d2-4672 --file core/a.go"
	cases := []struct {
		name      string
		plan      string
		wantRule  int
		wantField string
		wantGot   string
		wantCount int
	}{
		{
			name:      "① rollback 写 git restore ⇒ 12 红",
			plan:      planJSON(writeStep("zerg fs write core/a.go", "git restore core/a.go", shaPre)),
			wantRule:  12,
			wantField: "rollback",
			wantGot:   "git restore",
			wantCount: 1,
		},
		{
			name:      "② rollback=zerg dev rollback ⇒ 12 绿",
			plan:      planJSON(writeStep("zerg fs write core/a.go", planRollbackOK, shaPre)),
			wantCount: 0,
		},
		{
			name:      "③ cmd 带假补丁 --replace-inline-b64 d2-4672-plain ⇒ 13 红",
			plan:      planJSON(writeStep(editCmd+" --replace-inline-b64 d2-4672-plain", planRollbackOK, shaPre)),
			wantRule:  13,
			wantField: "cmd",
			wantGot:   "d2-4672-plain",
			wantCount: 1,
		},
		{
			name: "④ snapshot.expect=sha_before ⇒ 13 红",
			plan: planJSON(writeStep("zerg fs write core/a.go", planRollbackOK,
				`{"snapshot":[{"target":"core/a.go","expect":"sha_before"}]}`)),
			wantRule:  13,
			wantField: "preconditions.snapshot.expect",
			wantGot:   "sha_before",
			wantCount: 1,
		},
		{
			name:      "⑤ 真 sha 十六进制 ⇒ 绿",
			plan:      planJSON(writeStep("zerg fs write core/a.go", planRollbackOK, shaPre)),
			wantCount: 0,
		},
		{
			// 正形：真 base64（`W10=` = `[]`）解得出 JSON 数组 ⇒ 不许误判成假补丁。
			name:      "⑤b --replace-inline-b64 收真 base64 JSON 数组 ⇒ 绿",
			plan:      planJSON(writeStep(editCmd+" --replace-inline-b64 W10=", planRollbackOK, shaPre)),
			wantCount: 0,
		},
		{
			// 12 的另一半：check_cmd 也真会跑 ⇒ 同样不许写 git（`&&` 之后的第二段也要扫到）。
			name: "⑫ check_cmd 第二段写 git restore ⇒ 12 红",
			plan: planJSON(`{"step":1,"cmd":"zerg fs write core/a.go","effect":"write","targets":["core/a.go"],` +
				`"rollback":"` + planRollbackOK + `","expect_rc":0,"preconditions":` + shaPre + `,` +
				`"check_cmd":"zerg fs read core/a.go && git restore core/a.go","check_expect_rc":0}`),
			wantRule:  12,
			wantField: "check_cmd",
			wantGot:   "git restore",
			wantCount: 1,
		},
		{
			// 退点格式：非 zerg 的「手抄」退点（不走退点门）也判红。
			name:      "⑫ rollback 手抄 cp ⇒ 12 红（格式）",
			plan:      planJSON(writeStep("zerg fs write core/a.go", "cp /tmp/bak core/a.go", shaPre)),
			wantRule:  12,
			wantField: "rollback",
			wantGot:   "cp /tmp/bak",
			wantCount: 1,
		},
		{
			// 词界：路径里带 `todo` 不是占位（✗ 按子串咬人）。
			name:      "⑤c cmd 路径含 todo 不误判 ⇒ 绿",
			plan:      planJSON(writeStep("zerg fs write core/todo.go", planRollbackOK, shaPre)),
			wantCount: 0,
		},
		{
			// 产侧兜底件形（`plan --out` 的每一件都长这样）⇒ 不许误杀：退点显式回指 `dev rollback`。
			name:      "②b rollback=「回滚方式见 dev rollback」⇒ 绿",
			plan:      planJSON(writeStep("zerg fs write core/a.go", "回滚方式见 dev rollback（本件只记退点回指）", shaPre)),
			wantCount: 0,
		},
		{
			name:      "⑥ 既有十一条正样本不回归（十三条全绿）",
			plan:      planJSON(planStep1, planStep2, planStep3),
			wantCount: 0,
		},
	}

	roots := planCommandRoots()
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			doc, err := planCheckLoad([]byte(c.plan))
			if err != nil {
				t.Fatalf("样本本身不是合法 JSON：%v", err)
			}
			got := planCheckFindings(doc, roots)
			if len(got) != c.wantCount {
				lines := make([]string, 0, len(got))
				for _, f := range got {
					lines = append(lines, f.line())
				}
				t.Fatalf("判词条数 = %d（要 %d）⇒ 多报/漏报都算红：\n%s",
					len(got), c.wantCount, strings.Join(lines, "\n"))
			}
			if c.wantCount == 0 {
				return
			}
			for _, f := range got {
				if !planCheckLineRE.MatchString(f.line()) {
					t.Errorf("判词没按「检查号 · 哪一步 · 哪个字段 · 期望 · 实得」的形态给：%q", f.line())
				}
			}
			for _, f := range got {
				if f.Rule != c.wantRule || f.Field != c.wantField || !strings.Contains(f.Got, c.wantGot) {
					continue
				}
				// 第 12 条的 git 写面判词必须给出那条唯一的出路（`zerg dev rollback`）。
				if strings.Contains(f.Got, "git ") && !strings.Contains(f.Text, "请用 `zerg dev rollback`") {
					t.Errorf("第 12 条 git 判词没给出路「请用 `zerg dev rollback`」：%s", f.line())
				}
				return
			}
			lines := make([]string, 0, len(got))
			for _, f := range got {
				lines = append(lines, f.line())
			}
			t.Fatalf("没点名「检查%d · %s · %s」：\n%s", c.wantRule, c.wantField, c.wantGot, strings.Join(lines, "\n"))
		})
	}
}

// TestPlanCheckHelpMatchesRules —— 帮助条数 ⟷ 实现判项数**同源**（防再漂）。
//
// 三处对拍：
//
//	① 命令表里 `plan check` 的摘要（= `help --all` 那一行）逐项编号的**项数**；
//	② `planCheckRules` 的格数（帮助正文由它渲染 ⇒ 两者必须逐字相等）；
//	③ `planCheckFindings` 里 `add(号, …)` 实际用到的**号集**（现解源码取值，不比口头约定）。
//
// 旧病复现点：帮助写「十条」而斜杠只有 9 段、实现真判 13 条 —— 三处各说各话。本格任意一处
// 单独改（帮助加一条 / 实现减一条 / 登记表漏一格）都当场红。
func TestPlanCheckHelpMatchesRules(t *testing.T) {
	var summary string
	for _, c := range commands {
		if strings.Join(c.path, " ") == "plan check" {
			summary = c.summary
			break
		}
	}
	if summary == "" {
		t.Fatal("命令表里找不到 `plan check` 的 summary")
	}
	if summary != planCheckSummary() {
		t.Fatalf("命令表 summary 与 planCheckSummary() 不同源：\n表：%s\n算：%s", summary, planCheckSummary())
	}

	marks := []rune(planCheckMarks)
	var got []int
	for _, r := range summary {
		for i, m := range marks {
			if m == r {
				got = append(got, i+1)
				break
			}
		}
	}
	if len(got) != len(planCheckRules) {
		t.Fatalf("帮助里的编号项数 = %d，登记格 = %d（✗ 各改各的）", len(got), len(planCheckRules))
	}
	for i, r := range planCheckRules {
		if r.Num != i+1 {
			t.Fatalf("第 %d 格登记号 = %d（要 1..N 连续）", i+1, r.Num)
		}
		if got[i] != r.Num {
			t.Fatalf("帮助第 %d 项是 %s，登记格是检查%d（逐项错位）", i+1, planCheckMark(got[i]), r.Num)
		}
	}
	if !strings.Contains(summary, planCheckCountText(len(planCheckRules))+"条") {
		t.Errorf("帮助正文的条数词与格数不一致：%s", summary)
	}

	src, err := os.ReadFile("plan_check.go")
	if err != nil {
		t.Fatalf("读实现件失败：%v", err)
	}
	used := map[int]bool{}
	for _, m := range planCheckAddRE.FindAllSubmatch(src, -1) {
		n, err := strconv.Atoi(string(m[1]))
		if err != nil {
			t.Fatalf("判词号解析失败：%q", m[1])
		}
		used[n] = true
	}
	for _, r := range planCheckRules {
		if !used[r.Num] {
			t.Errorf("登记了检查%d（%s），实现里一个 add(%d, …) 都没有 ⇒ 帮助在编条目", r.Num, r.Text, r.Num)
		}
	}
	for n := range used {
		if n < 1 || n > len(planCheckRules) {
			t.Errorf("实现里判了检查%d，登记表没有 ⇒ 帮助会少报", n)
		}
	}
}

// planCheckAddRE —— 解实现件里 `add(<检查号>, …)` 的号（同源判据的唯一取号口）。
var planCheckAddRE = regexp.MustCompile(`\badd\((\d+),`)
