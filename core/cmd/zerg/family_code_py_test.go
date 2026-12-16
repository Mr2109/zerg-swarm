// family_code_py_test.go —— `zerg code py`（缺口 `GAP-20261026-03`）的判据机检。
//
// 钉七件事（逐条可单独失败）：
//
//	① 扫的是**工作树 + 同一套目录/件闸**：`node_modules` / `.venv` / 点目录 / 点件不进面，
//	   非 `.py` 件不进面；
//	② 行数 = `\n` 个数（与 `wc -l` 同口径：缺尾换行的最后一行不计）；
//	③ 归类 = 固定词表（发布链 / 评测面 / 墙测面 / 沙箱探针 / 门禁夹具 / 脚本·其他 / 仓内·其他）；
//	④ 两种面同字段：默认目录聚合（files = 该目录件数）· `--full` 逐件（files 恒 1）；
//	⑤ 趋势只与**全仓**基线比（子面不比）；基线件缺失 = 不报趋势，不是「零差」；
//	⑥ 退码五档：0 / 1（`--fail-on-hit`）/ 2（用法错）/ 8（根或件读不了 —— 本组用空 `--path` 值覆盖 2 档）；
//	⑦ **只读**：整树（名 + 大小 + mtime）前后逐字相同；
//	⑧ 随仓基线把**五批逐批**记上（evals / wall 两批不得从任务单上掉下去），且批名都在词表里。
package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// cpyInv —— 造一枚调用（`kv` 是取值旗标的唯一读面）。
func cpyInv(kv map[string]string, full bool) *invocation {
	m := map[string][]string{}
	for k, v := range kv {
		m[k] = []string{v}
	}
	return &invocation{path: []string{"code", "py"}, kv: m, full: full}
}

func cpyRun(inv *invocation) (int, string, string) {
	var out, errb bytes.Buffer
	rc := cmdCodePy(inv, &out, &errb)
	return rc, out.String(), errb.String()
}

// cpyFixture —— 造一棵小仓（6 件 .py · 8 行），含三类「不许进面」的邻居。
func cpyFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"publish/release.py":       "a\nb\nc\n", // 3 行
		"scripts/evals/run.py":     "x\ny",      // 缺尾换行 ⇒ wc -l = 1
		"scripts/wall/wall.py":     "w\n",       // 1
		"scripts/gates/fix.py":     "",          // 0
		"scripts/build/tool.py":    "t\n",       // 1
		"tools/ocr/ocr.py":         "1\n2\n",    // 2
		"node_modules/pkg/skip.py": "s\n",       // 目录闸
		".venv/lib/skip.py":        "s\n",       // 目录闸
		".hidden/skip.py":          "s\n",       // 点目录闸
		".env.py":                  "s\n",       // 点件闸
		"core/main.go":             "package main\n",
		"publish/notes.md":         "# 不是码\n",
	}
	for rel, body := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func cpyRows(t *testing.T, out string) []string {
	t.Helper()
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) == 0 || lines[0] != "area\tpath\tfiles\tlines\tbytes\tshare" {
		t.Fatalf("表头不对：%q", lines)
	}
	return lines[1:]
}

func cpyRowFor(t *testing.T, rows []string, path string) []string {
	t.Helper()
	for _, ln := range rows {
		cols := strings.Split(ln, "\t")
		if len(cols) == 6 && cols[1] == path {
			return cols
		}
	}
	t.Fatalf("没找到 path=%q 的行：%v", path, rows)
	return nil
}

// ① + ② + ③ + ④：默认面 = 目录聚合 · 排除面 · 行数口径 · 归类。
func TestCodePySummaryFace(t *testing.T) {
	root := cpyFixture(t)
	rc, out, errText := cpyRun(cpyInv(map[string]string{"--root": root}, false))
	if rc != exitOK {
		t.Fatalf("rc=%d（要 0）· stderr=%s", rc, errText)
	}
	rows := cpyRows(t, out)
	if len(rows) != 6 {
		t.Fatalf("目录面应有 6 行，得到 %d：%v", len(rows), rows)
	}
	// 排除面：三类邻居一个都不许出现。
	for _, bad := range []string{"node_modules", ".venv", ".hidden", ".env.py", "main.go", "notes.md"} {
		if strings.Contains(out, bad) {
			t.Fatalf("排除面 %q 进了表：%s", bad, out)
		}
	}
	// 行数：publish/ 3 行 · tools/ocr/ 2 行 · run.py 缺尾换行只算 1 行（= wc -l）。
	if c := cpyRowFor(t, rows, "publish/"); c[2] != "1" || c[3] != "3" || c[0] != "发布链" {
		t.Fatalf("publish/ 行不对（要 发布链/1 件/3 行）：%v", c)
	}
	if c := cpyRowFor(t, rows, "tools/ocr/"); c[0] != "仓内·其他" || c[3] != "2" {
		t.Fatalf("tools/ocr/ 行不对：%v", c)
	}
	if c := cpyRowFor(t, rows, "scripts/evals/"); c[0] != "评测面" || c[3] != "1" {
		t.Fatalf("scripts/evals/ 行不对（缺尾换行被多算一行？）：%v", c)
	}
	if c := cpyRowFor(t, rows, "scripts/wall/"); c[0] != "墙测面" {
		t.Fatalf("scripts/wall/ 归类不对：%v", c)
	}
	if c := cpyRowFor(t, rows, "scripts/gates/"); c[0] != "门禁夹具" || c[3] != "0" {
		t.Fatalf("scripts/gates/ 行不对：%v", c)
	}
	if c := cpyRowFor(t, rows, "scripts/build/"); c[0] != "脚本·其他" {
		t.Fatalf("scripts/build/ 归类不对：%v", c)
	}
	// 摘要：6 件 · 8 行；占比之和 ≈ 100.0。
	if !strings.Contains(errText, "扫了 6 件 .py · 8 行") {
		t.Fatalf("摘要读数不对：%s", errText)
	}
}

// `--path` 点名单件：默认面也只出那一件（不摊成父目录一行）。
func TestCodePySingleFilePath(t *testing.T) {
	root := cpyFixture(t)
	rc, out, errText := cpyRun(cpyInv(map[string]string{"--root": root, "--path": "publish/release.py"}, false))
	if rc != exitOK {
		t.Fatalf("rc=%d（要 0）· stderr=%s", rc, errText)
	}
	rows := cpyRows(t, out)
	if len(rows) != 1 {
		t.Fatalf("单件面应只有 1 行，得到 %d：%v", len(rows), rows)
	}
	c := cpyRowFor(t, rows, "publish/release.py")
	if c[2] != "1" || c[3] != "3" {
		t.Fatalf("单件行不对：%v", c)
	}
	if !strings.Contains(errText, "单件面") {
		t.Fatalf("摘要没点名单件面：%s", errText)
	}
	// 非 .py 件 ⇒ 0 件（不是错）。
	rc2, out2, err2 := cpyRun(cpyInv(map[string]string{"--root": root, "--path": "core/main.go"}, false))
	if rc2 != exitOK || len(cpyRows(t, out2)) != 0 || !strings.Contains(err2, "没有 .py 件") {
		t.Fatalf("非 .py 单件 rc=%d out=%q err=%s", rc2, out2, err2)
	}
}

// ④ `--full`：逐件面，files 恒 1，按行数降序。
func TestCodePyFullFace(t *testing.T) {
	root := cpyFixture(t)
	rc, out, errText := cpyRun(cpyInv(map[string]string{"--root": root}, true))
	if rc != exitOK {
		t.Fatalf("rc=%d（要 0）· stderr=%s", rc, errText)
	}
	rows := cpyRows(t, out)
	if len(rows) != 6 {
		t.Fatalf("逐件面应有 6 行，得到 %d：%v", len(rows), rows)
	}
	c := cpyRowFor(t, rows, "publish/release.py")
	if c[2] != "1" || c[3] != "3" || c[0] != "发布链" {
		t.Fatalf("逐件行不对：%v", c)
	}
	// 首行必须是 3 行的那一件（降序）。
	first := strings.Split(rows[0], "\t")
	if first[3] != "3" {
		t.Fatalf("没按行数降序：%v", rows)
	}
	if !strings.Contains(errText, "逐件面") {
		t.Fatalf("摘要没点名逐件面：%s", errText)
	}
}

// 机器面：只投影点名的格 · 数值是真数字 · meta 带全跑总量。
func TestCodePyJSONShape(t *testing.T) {
	root := cpyFixture(t)
	inv := cpyInv(map[string]string{"--root": root}, false)
	inv.jsonGiven = true
	inv.fields = []string{"area", "path", "files", "lines", "bytes", "share"}
	rc, out, errText := cpyRun(inv)
	if rc != exitOK {
		t.Fatalf("rc=%d（要 0）· stderr=%s", rc, errText)
	}
	var env struct {
		Items []map[string]json.RawMessage `json:"items"`
		Meta  map[string]json.RawMessage   `json:"meta"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		head := out
		if len(head) > 300 {
			head = head[:300]
		}
		t.Fatalf("包封解不动：%v · %s", err, head)
	}
	if len(env.Items) != 6 {
		t.Fatalf("items 不是 6 行：%d", len(env.Items))
	}
	for _, it := range env.Items {
		if len(it) != 6 {
			t.Fatalf("item 的键不是点名的六格：%v", it)
		}
		var files int
		if err := json.Unmarshal(it["files"], &files); err != nil {
			t.Fatalf("files 不是数字（被当字符串了？）：%v", err)
		}
		var share float64
		if err := json.Unmarshal(it["share"], &share); err != nil {
			t.Fatalf("share 不是数字：%v", err)
		}
	}
	for k, want := range map[string]string{"total_files": "6", "total_lines": "8", "total_bytes": ""} {
		raw, ok := env.Meta[k]
		if !ok {
			t.Fatalf("meta 缺 %q：%v", k, env.Meta)
		}
		if want != "" && string(raw) != want {
			t.Fatalf("meta.%s=%s（要 %s）", k, raw, want)
		}
	}
	// 子集投影：只给两格 ⇒ item 只有两键。
	inv2 := cpyInv(map[string]string{"--root": root}, false)
	inv2.jsonGiven = true
	inv2.fields = []string{"path", "lines"}
	rc2, out2, _ := cpyRun(inv2)
	if rc2 != exitOK {
		t.Fatalf("子集投影 rc=%d", rc2)
	}
	var env2 struct {
		Items []map[string]json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal([]byte(out2), &env2); err != nil {
		t.Fatalf("子集包封解不动：%v", err)
	}
	for _, it := range env2.Items {
		if len(it) != 2 {
			t.Fatalf("子集投影多出键：%v", it)
		}
	}
}

// ⑤ 趋势：全仓面比基线 · 子面不比 · 基线缺失不报。
func TestCodePyTrend(t *testing.T) {
	root := cpyFixture(t)
	// 先跑一趟：没有基线件 ⇒ 不报趋势（缺席 ≠ 零差）。
	_, _, errNoBase := cpyRun(cpyInv(map[string]string{"--root": root}, false))
	if strings.Contains(errNoBase, "趋势") {
		t.Fatalf("基线件不在却报了趋势：%s", errNoBase)
	}
	bl := `{"total_files":4,"total_lines":6,"source":"测试基线","by_area":{"发布链":{"lines":2},"墙测面":{"lines":1}}}`
	if err := os.WriteFile(filepath.Join(root, "scripts", "gates", "py-residue-baseline.json"), []byte(bl), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, errText := cpyRun(cpyInv(map[string]string{"--root": root}, false))
	if !strings.Contains(errText, "趋势") || !strings.Contains(errText, "+2 件 · +2 行") {
		t.Fatalf("趋势读数不对：%s", errText)
	}
	// 按批：只有基线记过的批出差（发布链 3-2=+1 · 墙测面 1-1=0），没记的批不出差 ——
	// 但必须点名「未入任务单」（缺席 ≠ 0，也 ≠ 静默消失）。
	if !strings.Contains(errText, "按批趋势") || !strings.Contains(errText, "发布链 +1 行") || !strings.Contains(errText, "墙测面 0 行") {
		t.Fatalf("按批趋势不对：%s", errText)
	}
	if !strings.Contains(errText, "未入任务单") || !strings.Contains(errText, "评测面") {
		t.Fatalf("基线没记的批没被点名（批掉了也没人看见）：%s", errText)
	}
	// 点名 ≠ 当 0：不许出现「评测面 0 行」（那会把缺席说成零差）。
	if strings.Contains(errText, "评测面 0 行") || strings.Contains(errText, "评测面 +0 行") {
		t.Fatalf("基线没记的批被当成了 0：%s", errText)
	}
	// 兜底面（脚本·其他）不是批 ⇒ 不进「未入任务单」点名。
	if strings.Contains(errText, "脚本·其他") {
		t.Fatalf("兜底面被当成批点名了：%s", errText)
	}
	// 子面（--path）与全仓基线不同尺 ⇒ 不报趋势。
	_, _, errSub := cpyRun(cpyInv(map[string]string{"--root": root, "--path": "publish"}, false))
	if strings.Contains(errSub, "趋势") {
		t.Fatalf("子面硬比了全仓基线：%s", errSub)
	}
}

// ⑥ 退码：0 / 1 / 2 三档 + 空面「没有」。
func TestCodePyExitCodes(t *testing.T) {
	root := cpyFixture(t)
	// --fail-on-hit ⇒ 1；不给 ⇒ 0。
	if rc, _, _ := cpyRun(cpyInv(map[string]string{"--root": root, "--fail-on-hit": "true"}, false)); rc != exitFail {
		t.Fatalf("--fail-on-hit rc=%d（要 1）", rc)
	}
	// --limit 非法 ⇒ 2 · kind=usage。
	inv := cpyInv(map[string]string{"--root": root, "--limit": "0"}, false)
	if rc, _, _ := cpyRun(inv); rc != exitUsage || inv.err == nil || inv.err.Kind != "usage" {
		t.Fatalf("--limit 0 ⇒ rc=%d err=%+v（要 2/usage）", rc, inv.err)
	}
	// 路径不存在 ⇒ 2。
	inv2 := cpyInv(map[string]string{"--root": root, "--path": "no-such-dir-zz"}, false)
	if rc, _, _ := cpyRun(inv2); rc != exitUsage || inv2.err == nil || inv2.err.Kind != "usage" {
		t.Fatalf("--path 不存在 ⇒ rc=%d err=%+v", rc, inv2.err)
	}
	// 未知旗标 ⇒ 2。
	if rc, _, _ := cpyRun(cpyInv(map[string]string{"--root": root, "--zzz": "1"}, false)); rc != exitUsage {
		t.Fatalf("未知旗标 rc=%d（要 2）", rc)
	}
	// --path 出仓（绝对路径在根外）⇒ 2 · kind=usage（换树用 --root，不许用 --path 越界）。
	outside := t.TempDir()
	invOut := cpyInv(map[string]string{"--root": root, "--path": outside}, false)
	if rc, _, _ := cpyRun(invOut); rc != exitUsage || invOut.err == nil || invOut.err.Kind != "usage" {
		t.Fatalf("--path 出仓 ⇒ rc=%d err=%+v（要 2/usage）", rc, invOut.err)
	}
	// 未知字段 ⇒ 2 · stdout 0 字节。
	inv3 := cpyInv(map[string]string{"--root": root}, false)
	inv3.jsonGiven = true
	inv3.fields = []string{"zzz"}
	rc3, out3, _ := cpyRun(inv3)
	if rc3 != exitUsage || out3 != "" {
		t.Fatalf("未知字段 rc=%d stdout=%q（要 2/空）", rc3, out3)
	}
	// 空面 ⇒ 0 · 只有表头 · stderr 说「没有」。
	empty := t.TempDir()
	rc4, out4, err4 := cpyRun(cpyInv(map[string]string{"--root": empty}, false))
	if rc4 != exitOK || len(cpyRows(t, out4)) != 0 || !strings.Contains(err4, "没有 .py 件") {
		t.Fatalf("空面 rc=%d out=%q err=%s", rc4, out4, err4)
	}
}

// --limit：真裁了才置 truncated，并说清总数。
func TestCodePyLimit(t *testing.T) {
	root := cpyFixture(t)
	inv := cpyInv(map[string]string{"--root": root, "--limit": "2"}, false)
	inv.jsonGiven = true
	inv.fields = []string{"path", "lines"}
	rc, out, errText := cpyRun(inv)
	if rc != exitOK {
		t.Fatalf("rc=%d（要 0）· stderr=%s", rc, errText)
	}
	var env struct {
		Items     []map[string]json.RawMessage `json:"items"`
		Meta      map[string]json.RawMessage   `json:"meta"`
		Truncated bool                         `json:"truncated"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("包封解不动：%v", err)
	}
	if len(env.Items) != 2 {
		t.Fatalf("--limit 2 出了 %d 行", len(env.Items))
	}
	if !env.Truncated {
		t.Fatalf("真裁了却没置 truncated：%v", env.Meta)
	}
	// 块D `K-1` 四键 + 三数自校（`cut_from=tail` · kept+dropped=total）。
	var d struct {
		CutFrom string `json:"cut_from"`
		Kept    int    `json:"kept_items"`
		Dropped int    `json:"dropped_items"`
		Total   int    `json:"total_items"`
	}
	rawDetail, ok := env.Meta["truncated_detail"]
	if !ok {
		t.Fatalf("真裁了却没有 meta.truncated_detail：%v", env.Meta)
	}
	if err := json.Unmarshal(rawDetail, &d); err != nil {
		t.Fatalf("truncated_detail 解不动：%v", err)
	}
	if d.CutFrom != "tail" || d.Kept != len(env.Items) || d.Dropped != 4 || d.Total != 6 || d.Kept+d.Dropped != d.Total {
		t.Fatalf("truncated_detail 四键不对（要 tail/2/4/6 · 自校）：%s", rawDetail)
	}
	if !strings.Contains(errText, "共 6 行") {
		t.Fatalf("没报总行数：%s", errText)
	}
}

// ⑧ 缺口原话「把 evals+wall 两批纳入 Go 化任务单」：随仓发出去的基线必须把**五批逐批**
// 记上（缺一批，那一批就从任务单上掉下去），且 `by_area` 的键都得是本命令真认的批名
// （写错的批名永不匹配 ⇒ 永远是 0 差，等于没记）。件不在（公开树 / 新仓）⇒ 跳过：判不了。
func TestCodePyShippedBaselineCoversBatches(t *testing.T) {
	root := cpyRepoRootForTest(t)
	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(cpyBaselineRel)))
	if os.IsNotExist(err) {
		t.Skipf("%s 不在（公开树/新仓）⇒ 判不了", cpyBaselineRel)
	}
	if err != nil {
		t.Fatalf("读 %s: %v", cpyBaselineRel, err)
	}
	var b cpyBase
	if err := json.Unmarshal(raw, &b); err != nil {
		t.Fatalf("%s 解不动: %v", cpyBaselineRel, err)
	}
	batchLabel := map[string]bool{}
	for _, a := range cpyAreaTable {
		if a.batch {
			batchLabel[a.label] = true
		}
	}
	if len(batchLabel) != 5 {
		t.Fatalf("批词表应 5 批，得到 %d：%v", len(batchLabel), batchLabel)
	}
	for label := range batchLabel {
		v, ok := b.ByArea[label]
		if !ok {
			t.Fatalf("批 %q 没进 %s ⇒ 它会从 Go 化任务单上掉下去", label, cpyBaselineRel)
		}
		if v.Lines <= 0 {
			t.Fatalf("批 %q 的行数是 %d（读数为 0 等于没记）", label, v.Lines)
		}
	}
	for label, v := range b.ByArea {
		if !batchLabel[label] {
			t.Fatalf("%s 的 by_area 有 %q，但词表里没这一批（错名永不匹配 ⇒ 永远 0 差）", cpyBaselineRel, label)
		}
		if v.Lines <= 0 {
			t.Fatalf("%s 的 %q 行数 = %d（要 >0）", cpyBaselineRel, label, v.Lines)
		}
	}
	if b.Source == "" || b.TotalFiles <= 0 || b.TotalLines <= 0 {
		t.Fatalf("%s 抬头缺出处/总量：files=%d lines=%d source=%q", cpyBaselineRel, b.TotalFiles, b.TotalLines, b.Source)
	}
}

// cpyRepoRootForTest —— 从测试工作目录上溯找仓根（含 `VERSION` 与 `core/go.mod`）。
func cpyRepoRootForTest(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	for {
		_, vErr := os.Stat(filepath.Join(dir, "VERSION"))
		_, mErr := os.Stat(filepath.Join(dir, "core", "go.mod"))
		if vErr == nil && mErr == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("上溯不到仓根（缺 VERSION / core/go.mod）")
		}
		dir = parent
	}
}

// ⑦ 只读：整树（名 + 大小 + mtime）前后逐字相同。
func TestCodePyReadOnly(t *testing.T) {
	root := cpyFixture(t)
	snap := func() map[string]string {
		m := map[string]string{}
		err := filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, p)
			m[filepath.ToSlash(rel)] = info.Mode().String() + "|" + info.ModTime().Format("2006-01-02T15:04:05.000000000") + "|" + strconv.FormatInt(info.Size(), 10)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	before := snap()
	rc, _, errText := cpyRun(cpyInv(map[string]string{"--root": root}, true))
	if rc != exitOK {
		t.Fatalf("rc=%d · %s", rc, errText)
	}
	after := snap()
	if len(before) != len(after) {
		t.Fatalf("件数变了：%d → %d", len(before), len(after))
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("只读面被改：%q\n前：%s\n后：%s", k, v, after[k])
		}
	}
}
