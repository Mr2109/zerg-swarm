package main

// helpfind_index_cmd_test.go —— 包 A（`zerg help --index`）的**成对判据**（每条一红一绿 · 零数据件）。
//
// 判据面（六条）：
//
//	① 形状：64 行 = 头 + 62 族 + 脚；三处格式用正则/逐字钉死；行内**不出现** `  zerg ` 用法行。
//	② 读数：族数 / 逐族条数 / 总数**现算自命令树**（`catalog()`），一个数都不写死的反证 = 与树独立复算相等。
//	③ 空结果闸：树空 ⇒ rc=2 ＋ stdout 零字节（✗ 不印空表头）。
//	④ 用法闸：`--index --json` / `--index <位置参数>` ⇒ rc=2 ＋ stdout 零字节。
//	⑤ 零依赖：说明表把它改成「缺一族」也照常出（占位行 ＋ stderr 明告），不读任何数据件。
//	⑥ 单向：说明表的族必须 ∈ 命令树（多一族 = 第二真源，红）。

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// hfIndexRun —— 跑一次 `cmdHelpIndex`，回 (rc, stdout, stderr)。
func hfIndexRun(inv *invocation) (int, string, string) {
	var out, errb bytes.Buffer
	rc := cmdHelpIndex(inv, &out, &errb)
	return rc, out.String(), errb.String()
}

func TestHFIndexSurfaceShape(t *testing.T) {
	rc, out, errs := hfIndexRun(&invocation{})
	if rc != exitOK {
		t.Fatalf("rc=%d（want 0）· stderr=%s", rc, errs)
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	rows, total := hfIndexRowsOf(catalog())
	if want := hfIndexLineCount(rows); len(lines) != want {
		t.Fatalf("行数 %d ≠ %d（头 + %d 族 + 脚）", len(lines), want, len(rows))
	}
	// 头：逐字格式 ＋ 三个数
	head := fmt.Sprintf("%s help --index —— 族级索引（%d 族 · %d 条命令）", progName, len(rows), total)
	if lines[0] != head {
		t.Fatalf("头行不符：\n  got  %q\n  want %q", lines[0], head)
	}
	// 行：`  <族名>  <N> 条  <说明>`（N ≥ 1 · 说明非空）
	reRow := regexp.MustCompile(`^  (\S+) +([1-9][0-9]*) 条  (\S.*)$`)
	for i, r := range rows {
		m := reRow.FindStringSubmatch(lines[i+1])
		if m == nil {
			t.Fatalf("第 %d 行形状不符：%q", i+2, lines[i+1])
		}
		if m[1] != r.Family {
			t.Fatalf("第 %d 行族名 %q ≠ %q", i+2, m[1], r.Family)
		}
		if m[2] != fmt.Sprint(r.Count) {
			t.Fatalf("第 %d 行条数 %q ≠ %d", i+2, m[2], r.Count)
		}
		if m[3] != r.Desc || strings.TrimSpace(m[3]) == "" {
			t.Fatalf("第 %d 行说明不符：%q", i+2, lines[i+1])
		}
	}
	// 脚：逐字 —— 脚**之后**多一行 `--find` 指路（2026-11-06 T46：`--find` 已上户口，脚必须指到它，
	// 否则「记得住说法、记不住命令名」这条路只有先知道旗标名的人找得到）。仍按逐字断言，一处不删。
	foot := fmt.Sprintf("（逐族 `%s help <族名>` 列该族全部动作 · 全量 `%s help --all` 看全部条目的用法）", progName, progName)
	if lines[len(lines)-2] != foot {
		t.Fatalf("脚行不符：\n  got  %q\n  want %q", lines[len(lines)-2], foot)
	}
	if wantFind := fmt.Sprintf("按说法找命令：%s help --find <词>（按关键词搜整条命令树）", progName); lines[len(lines)-1] != wantFind {
		t.Fatalf("`--find` 指路行不符：\n  got  %q\n  want %q", lines[len(lines)-1], wantFind)
	}
	// 索引面里不许混进 `  zerg ` 用法行（那是 help / help --all 的形态）
	if hfIndexHasTagLine(out) {
		t.Fatalf("索引面里出现了用法行：\n%s", out)
	}
}

func TestHFIndexCountsMatchTree(t *testing.T) {
	rows, total := hfIndexRowsOf(catalog())
	// 独立复算（不调 hfIndexRowsOf）：首段去重 + 逐族计数
	want := map[string]int{}
	sum := 0
	for _, c := range catalog() {
		if len(c.path) == 0 {
			continue
		}
		want[c.path[0]]++
		sum++
	}
	if total != sum {
		t.Fatalf("总数 %d ≠ 树条数 %d", total, sum)
	}
	if len(rows) != len(want) {
		t.Fatalf("族数 %d ≠ 树首段去重 %d", len(rows), len(want))
	}
	for _, r := range rows {
		if want[r.Family] != r.Count {
			t.Fatalf("族 %s 条数 %d ≠ %d", r.Family, r.Count, want[r.Family])
		}
		if r.Missing {
			t.Fatalf("族 %s 缺一行说明（hfIndexFamDesc 少一行）", r.Family)
		}
	}
}

func TestHFIndexEmptyGate(t *testing.T) {
	old := hfIndexCatalog
	defer func() { hfIndexCatalog = old }()
	hfIndexCatalog = func() []*command { return nil }
	rc, out, errs := hfIndexRun(&invocation{})
	if rc != exitUsage {
		t.Fatalf("空树 rc=%d（want 2）", rc)
	}
	if out != "" {
		t.Fatalf("空树 stdout 必须零字节（✗ 不印空表头）—— got %q", out)
	}
	if !strings.Contains(errs, "不给结论") {
		t.Fatalf("空树缺判词：%q", errs)
	}
}

func TestHFIndexUsageGates(t *testing.T) {
	// 包 A 补丁（2026-10-27）：四格互斥**逐格点名冲突的两枚旗标**（`--find`/`--depth` 那格在
	// dispatch 收口里判 —— 见 `main.go` 的未知旗标分支，此处只判命令面这三格 ＋ 正控）。
	cases := []struct {
		name  string
		inv   *invocation
		names []string // 判词里必须**同时**出现的两枚（点名判据 · ✗ 只报「未知旗标」）
	}{
		{"--index 与 --all 同给", &invocation{all: true}, []string{"`--index`", "`--all`"}},
		{"--index 与 --json 同给", &invocation{jsonGiven: true, fields: []string{"family"}}, []string{"`--index`", "`--json`"}},
		{"--index 带位置参数", &invocation{args: []string{"chat"}}, []string{"`--index`", "位置参数 `chat`"}},
	}
	for _, c := range cases {
		rc, out, errs := hfIndexRun(c.inv)
		if rc != exitUsage {
			t.Fatalf("%s：rc=%d（want 2）", c.name, rc)
		}
		if out != "" {
			t.Fatalf("%s：stdout 必须零字节 —— got %q", c.name, out)
		}
		for _, want := range c.names {
			if !strings.Contains(errs, want) {
				t.Fatalf("%s：判词没点名 %s —— got %q", c.name, want, errs)
			}
		}
	}
	// 正控：单独 `--index` 照旧 rc=0，行数随命令树（动态判），**字节数冻结**。
	// 冻结值随「语料」变、不随「口径」变：互斥改动本身必须零字节；
	// 6209 = 62→63 族、305→306 条（P2 落 `ai chat` 后重冻；原 6096 是 62 族/305 条时代的值）。
	// 6329 = 63→64 族、314→315 条（2026-10-29 新族 `web` 后重冻 —— 语料变了要重冻，口径未动）。
	// 6760 = 新增一条命令进索引后重冻（2026-11-05 收口 —— 语料变了要重冻，口径未动）。
	// 6890 = 新族 `signer` 补上说明行后重冻（2026-11-06 —— 语料变了要重冻，口径未动）。
	// 6970 = 2026-11-06 T46 在脚后加**一行** `--find` 指路（+80 字节 / +1 行）—— 这一趟是**故意的口径改动**
	//   （缺口：`--find` 好用但首屏不提 ⇒ 新人发现不了）；照实记一笔，不是语料漂。
	// 7219 = 新族 `flow` 补上说明行后重冻（2026-11-09 · 语料变了要重冻，口径未动）。
	// 7100 → 7219：索引面多一行族说明（`flow`）+ 行首对齐 ⇒ 输出长 119 字节。
	// 7797 = 2026-12-11 新命令 `repo apply-candidate` 进索引后重冻（语料变了要重冻，口径未动）。
	rc, out, _ := hfIndexRun(&invocation{})
	if rc != exitOK {
		t.Fatalf("正控 rc=%d（want 0）", rc)
	}
	if got := strings.Count(out, "\n"); got != hfIndexLineCount(mustHFIndexRows()) {
		t.Fatalf("正控行数 %d（want %d）", got, hfIndexLineCount(mustHFIndexRows()))
	}
	if len(out) != 7797 {
		t.Fatalf("正控字节 %d（want 7797 —— 语料变了要重冻；要动索引面输出必须同时改本条与上面那行注释）", len(out))
	}
}

// mustHFIndexRows —— 正控用（真命令树的行）。
func mustHFIndexRows() []hfIndexRow { rows, _ := hfIndexRowsOf(catalog()); return rows }

// TestHFIndexJSONConflictEnvelopeNamesBoth —— ② 那条口径的**机器面**判据：`--index --json` 的失败
// 包封 `error.message` 必须点名两枚旗标，**不许**落回「（命令未报出 kind，按退码兜底）」。
// 为什么单判一格：包封由 `run` 的出口补（`kind=usage` 不吐包封 ⇒ 本格走「命令给了专属判词」那条路），
// 命令面自己只写 stdout 零字节 ⇒ 两面分开判，谁也不替谁背书。
func TestHFIndexJSONConflictEnvelopeNamesBoth(t *testing.T) {
	inv := &invocation{jsonGiven: true, fields: []string{"family"}}
	rc, out, errs := hfIndexRun(inv)
	if rc != exitUsage || out != "" {
		t.Fatalf("命令面 rc=%d stdout=%q（want 2 / 零字节）", rc, out)
	}
	if !strings.Contains(errs, "`--json`") || !strings.Contains(errs, "`--index`") {
		t.Fatalf("stderr 判词没点名两枚旗标：%q", errs)
	}
	var env bytes.Buffer
	emitErrIfJSON(inv, &env, find([]string{"help"}), rc)
	body := env.String()
	if body == "" {
		t.Fatalf("失败包封没出（`--json` 给了字段 ⇒ 机器面必须有）")
	}
	for _, want := range []string{"`--index`", "`--json`"} {
		if !strings.Contains(body, want) {
			t.Fatalf("包封 message 没点名 %s：%s", want, body)
		}
	}
	if strings.Contains(body, "未报出 kind") {
		t.Fatalf("包封仍是兜底文案（不许）：%s", body)
	}
	// 负控：没有专属判词的命令照旧走兜底（✗ 不把这一格变成全局改写）。
	var env2 bytes.Buffer
	emitErrIfJSON(&invocation{jsonGiven: true, fields: []string{"family"}}, &env2, find([]string{"help"}), exitUsage)
	if !strings.Contains(env2.String(), "未报出 kind") {
		t.Fatalf("负控：没给专属判词时兜底文案应保持原样 —— got %s", env2.String())
	}
}

func TestHFIndexNoDataFileDependency(t *testing.T) {
	// 把数据件目录指到不存在的地方 —— 本面必须照常出（零依赖的**行为**证据）
	t.Setenv("ZERG_HF_DATA", "/nonexistent/zerg-hf-data-for-index")
	rc, out, _ := hfIndexRun(&invocation{})
	if rc != exitOK {
		t.Fatalf("数据件目录不存在时 rc=%d（本面零依赖，应为 0）", rc)
	}
	if !strings.HasPrefix(out, progName+" help --index") {
		t.Fatalf("输出不是索引面：%q", out[:hfIndexMin(len(out), 60)])
	}
}

func TestHFIndexMissingDescFallback(t *testing.T) {
	rows, _ := hfIndexRowsOf(catalog())
	if len(rows) == 0 {
		t.Skip("命令树空")
	}
	fam := rows[0].Family
	old, had := hfIndexFamDesc[fam]
	delete(hfIndexFamDesc, fam)
	defer func() {
		if had {
			hfIndexFamDesc[fam] = old
		}
	}()
	rc, out, errs := hfIndexRun(&invocation{})
	if rc != exitOK {
		t.Fatalf("缺一行说明就退 %d ⇒ 新加族会把整面打死（应为 0 ＋ 占位行）", rc)
	}
	if !strings.Contains(out, hfIndexDescFallback) {
		t.Fatalf("缺说明没落占位行：\n%s", out)
	}
	if !strings.Contains(errs, "缺一行说明") {
		t.Fatalf("缺说明必须 stderr 明告：%q", errs)
	}
}

func TestHFIndexDescNoSecondTruth(t *testing.T) {
	inTree := map[string]bool{}
	for _, c := range catalog() {
		if len(c.path) > 0 {
			inTree[c.path[0]] = true
		}
	}
	for fam := range hfIndexFamDesc {
		if !inTree[fam] {
			t.Fatalf("说明表里有命令树没有的族 %q（第二真源）", fam)
		}
	}
}

// TestHFIndexJSONSummaryCoversEveryFamily —— ④ 机器面同句（P82）：`help --json family,actions,summary`
// 逐族出 `summary`，**非空**且与人面索引的说明**逐字同值**（唯一真源 = `hfFamilyDescOf`）。
// ✗ 空串 / 占位行冒充「有说明」—— 那句人看不懂，等于零信息。
func TestHFIndexJSONSummaryCoversEveryFamily(t *testing.T) {
	var out, errb bytes.Buffer
	inv := &invocation{jsonGiven: true, fields: []string{"family", "actions", "summary"}}
	if rc := emitHelpFamilies(inv, &out, &errb); rc != exitOK {
		t.Fatalf("`help --json family,actions,summary` rc=%d（want 0）· stderr=%s", rc, errb.String())
	}
	var env struct {
		Items []map[string]string `json:"items"`
	}
	if err := json.Unmarshal(out.Bytes(), &env); err != nil {
		t.Fatalf("包封不是合法 JSON：%v · %s", err, out.String())
	}
	rows, _ := hfIndexRowsOf(catalog())
	if len(env.Items) != len(rows) {
		t.Fatalf("机器面 %d 行 ≠ 人面 %d 族（两面要同族同序）", len(env.Items), len(rows))
	}
	for i, r := range rows {
		got := env.Items[i]
		if got["family"] != r.Family || got["actions"] != fmt.Sprint(r.Count) {
			t.Fatalf("第 %d 行键值不符：%v（want family=%s actions=%d）", i+1, got, r.Family, r.Count)
		}
		if strings.TrimSpace(got["summary"]) == "" {
			t.Fatalf("族 %s 的 summary 为空（✗ 空格/空串冒充有说明）", r.Family)
		}
		if got["summary"] == hfIndexDescFallback {
			t.Fatalf("族 %s 落了占位说明（说明表缺行）", r.Family)
		}
		if got["summary"] != r.Desc {
			t.Fatalf("族 %s 的 summary 与人面说明不同源：%q ≠ %q", r.Family, got["summary"], r.Desc)
		}
	}
}

// TestHFIndexByteCap —— ④ 字节上限：索引面 ≤ 8 KiB（一族一句，**加族/加说明要算账**）。
// 与既有「逐字节冻结」互补：冻结值抓「无意漂移」，上限抓「有意膨胀炸屏」。
func TestHFIndexByteCap(t *testing.T) {
	const capBytes = 8192
	rc, out, _ := hfIndexRun(&invocation{})
	if rc != exitOK {
		t.Fatalf("rc=%d（want 0）", rc)
	}
	if n := len(out); n > capBytes {
		t.Fatalf("`help --index` %d B > 上限 %d B（✗ 无界膨胀：一族一句要收在 30 字量级）", n, capBytes)
	}
}

// TestHFIndexFamilySpellingAligned —— ④ 拼写逐字对齐：说明表的族名必须与命令树的族名**逐字一致**
// （大小写 / 首尾空白 / 全角都算不一致 —— 那就是同一个族记了两份拼法）。
func TestHFIndexFamilySpellingAligned(t *testing.T) {
	inTree := map[string]bool{}
	for _, c := range catalog() {
		if len(c.path) > 0 {
			inTree[c.path[0]] = true
		}
	}
	for fam := range hfIndexFamDesc {
		if fam != strings.TrimSpace(fam) {
			t.Fatalf("说明表族名 %q 带首尾空白（与树里对不上）", fam)
		}
		if fam != strings.ToLower(fam) {
			t.Fatalf("说明表族名 %q 含大写（树里的族名一律小写）", fam)
		}
		if !inTree[fam] {
			t.Fatalf("说明表族名 %q 逐字对不上命令树（第二真源）", fam)
		}
	}
	for _, r := range hfIndexRowsOf2(catalog()) {
		if !inTree[r.Family] {
			t.Fatalf("索引行族名 %q 不在命令树", r.Family)
		}
	}
}

// TestHFIndexFamilyFaceSummaryNotNull —— ② 同句也要落在**单族面**（`help <族> --json summary`）：
// 逐动作行都带我族那句，✗ 不许「有 summary 键恒 null」（那是空壳冒充说明）。
func TestHFIndexFamilyFaceSummaryNotNull(t *testing.T) {
	rows, _ := hfIndexRowsOf(catalog())
	if len(rows) == 0 {
		t.Skip("命令树空")
	}
	fam := rows[0].Family
	want, _ := hfFamilyDescOf(fam)
	var out, errb bytes.Buffer
	inv := &invocation{jsonGiven: true, fields: []string{"command", "summary"}}
	if rc, ok := emitHelpFamilyActions(inv, fam, &out, &errb); rc != exitOK || !ok {
		t.Fatalf("`help %s --json command,summary` rc=%d ok=%v stderr=%s", fam, rc, ok, errb.String())
	}
	var env struct {
		Items []map[string]string `json:"items"`
	}
	if err := json.Unmarshal(out.Bytes(), &env); err != nil {
		t.Fatalf("包封不是合法 JSON：%v · %s", err, out.String())
	}
	if len(env.Items) == 0 {
		t.Fatalf("族 %s 一行都没出", fam)
	}
	for _, it := range env.Items {
		if it["summary"] != want || strings.TrimSpace(it["summary"]) == "" {
			t.Fatalf("单族面 summary=%q（want %q · command=%s）", it["summary"], want, it["command"])
		}
	}
}

// hfIndexRowsOf2 —— 现算行（与本件既有断言同源；单列此名只为让上面的判据读起来不自指）。
func hfIndexRowsOf2(cmds []*command) []hfIndexRow { rows, _ := hfIndexRowsOf(cmds); return rows }

func hfIndexMin(a, b int) int {
	if a < b {
		return a
	}
	return b
}
