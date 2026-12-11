package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// 本测试件是 `gen_cli_reference.go`（gen-cli-reference.py 的 Go 真搬）的**成对负控**。
// 每条用例都钉住一处「把实现哑化 / 换成标准库近似就会红」的语义点（py 与 Go 的判准差异）。
// 哑化验证：把 `gcrPyStrip` 换成 `strings.TrimSpace` ⇒ `TestGcrPyStripUnicodeSpace`
// 在下方对应 `t.Fatalf` 行（本文件行号）报错 —— 即「哑化 ⇒ FAIL 带行号」。

func TestGcrPyJoinSemantics(t *testing.T) {
	cases := []struct {
		parts []string
		want  string
	}{
		{[]string{"a", "", "b"}, "a/b"},    // 空段忽略
		{[]string{"a", ""}, "a/"},          // 尾空段保留尾斜杠
		{[]string{"", "a"}, "a"},           // 前空段
		{[]string{"repo", "/abs"}, "/abs"}, // 后段绝对 ⇒ 丢弃前段（filepath.Join 会拼成 repo/abs）
		{[]string{"a", "../b"}, "a/../b"},  // `..` 原样留串（filepath.Join 会归一成 b）
		{[]string{"root", "core/cmd/zerg"}, "root/core/cmd/zerg"},
	}
	for _, c := range cases {
		if got := gcrPyJoin(c.parts[0], c.parts[1:]...); got != c.want {
			t.Fatalf("gcrPyJoin(%q) = %q, want %q", c.parts, got, c.want)
		}
	}
}

func TestGcrPyStripUnicodeSpace(t *testing.T) {
	// py str.strip() 剥 \x1c-\x1f 与 U+00A0；strings.TrimSpace 不剥 \x1c-\x1f ⇒ 哑化即红。
	if got := gcrPyStrip(" \x1c\x1d\x1e\x1f x \u00a0 "); got != "x" {
		t.Fatalf("gcrPyStrip unicode space = %q, want %q", got, "x")
	}
	if got := gcrPyStrip("\u3000y\u3000"); got != "y" {
		t.Fatalf("gcrPyStrip ideographic space = %q, want %q", got, "y")
	}
}

func TestGcrPySplitlines(t *testing.T) {
	got := gcrPySplitlines("a\r\nb\vc\fd\x1ce\n")
	want := []string{"a", "b", "c", "d", "e"}
	if len(got) != len(want) {
		t.Fatalf("gcrPySplitlines len = %d (%q), want %d", len(got), got, len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("gcrPySplitlines[%d] = %q, want %q", i, got[i], want[i])
		}
	}
	if got := gcrPySplitlines("a\n\n"); len(got) != 2 || got[1] != "" {
		t.Fatalf("gcrPySplitlines trailing blank = %q, want [a ]", got)
	}
}

func TestGcrPyDirnameAndNormpath(t *testing.T) {
	if got := gcrPyDirname("/a/b/"); got != "/a/b" {
		t.Fatalf("gcrPyDirname trailing slash = %q, want /a/b", got)
	}
	if got := gcrPyDirname("/"); got != "/" {
		t.Fatalf("gcrPyDirname root = %q, want /", got)
	}
	if got := gcrPyNormpath("//a/b/../c"); got != "//a/c" {
		t.Fatalf("gcrPyNormpath double leading slash = %q, want //a/c", got)
	}
	if got := gcrPyNormpath("///a/b"); got != "/a/b" {
		t.Fatalf("gcrPyNormpath triple slash = %q, want /a/b", got)
	}
}

// gcrStripCitations 循环到不动点 ⇒ 嵌套 `（见（§x））` 只剥内层 `（§x）`（外层无 § 不入面）。
func TestGcrStripCitations(t *testing.T) {
	in := "命令说明（§5.6②）续（见（§x））尾"
	if got := gcrStripCitations(in); got != "命令说明续（见）尾" {
		t.Fatalf("gcrStripCitations = %q, want %q", got, "命令说明续（见）尾")
	}
}

func TestGcrIdentFields(t *testing.T) {
	f, ok := gcrIdentFields("zerg 2.5.13 41357be4 2026-10-06T18:10:30Z")
	if !ok || f.component != "zerg" || f.commit != "41357be4" || f.buildTime != "2026-10-06T18:10:30Z" {
		t.Fatalf("gcrIdentFields ok=%v f=%+v", ok, f)
	}
	if _, ok := gcrIdentFields("zerg 2.5.13"); ok {
		t.Fatalf("gcrIdentFields 三段应判形状不认")
	}
}

func TestGcrMapUsageLongestFirst(t *testing.T) {
	paths := []string{"dev", "dev proposal new"}
	lines := []string{"zerg dev proposal new --x", "zerg dev --y"}
	m := gcrMapUsage(paths, lines)
	if m["dev proposal new"] != "zerg dev proposal new --x" {
		t.Fatalf("gcrMapUsage longest not matched: %+v", m)
	}
	if m["dev"] != "zerg dev --y" {
		t.Fatalf("gcrMapUsage dev = %q", m["dev"])
	}
}

func TestGcrAlignRowAnchor(t *testing.T) {
	header := []string{"命令", "说明", "茧壁层级"}
	// 说明列里的 `|` 被切开 ⇒ 靠锚列（命令/茧壁层级）拼回
	got, err := gcrAlignRow([]string{"`zerg x`", "a", "b", "`host`"}, header)
	if err != nil {
		t.Fatalf("gcrAlignRow err=%v", err)
	}
	if got[1] != "a | b" {
		t.Fatalf("gcrAlignRow free col = %q, want %q", got[1], "a | b")
	}
}

func TestGcrRegionSpanNotes(t *testing.T) {
	page := "x\n" + gcrMarkBegin + " x -->\n\n> note1\n> note2\nbody\n" + gcrMarkEnd + " y -->\nz"
	bi, ei, ok := gcrRegionSpan(page)
	if !ok || bi >= ei {
		t.Fatalf("gcrRegionSpan ok=%v bi=%d ei=%d", ok, bi, ei)
	}
	body := gcrTestJoin(gcrPySplitlines(page)[bi+1 : ei])
	notes := gcrRegionNotes(body)
	if len(notes) != 2 || notes[0] != "> note1" {
		t.Fatalf("gcrRegionNotes = %q", notes)
	}
}

func gcrTestJoin(xs []string) string {
	out := ""
	for i, x := range xs {
		if i > 0 {
			out += "\n"
		}
		out += x
	}
	return out
}

func TestGcrPadRight(t *testing.T) {
	got := gcrPadRight("参考", 6)
	if len([]rune(got)) != 6 {
		t.Fatalf("gcrPadRight rune width = %d, want 6 (%q)", len([]rune(got)), got)
	}
}

func TestGcrCodeSpansIgnoresComments(t *testing.T) {
	a := gcrCodeSpans("`keep` <!-- `drop` -->")
	b := gcrCodeSpans("`keep`")
	if len(a) != 1 || !a["keep"] || len(b) != 1 {
		t.Fatalf("gcrCodeSpans comment strip: %v vs %v", a, b)
	}
}

// ── argparse 面（唯一前缀缩写 + 互斥必填 + 擦除面）───────────────────────

func TestGcrParseArgsPrefixAbbrev(t *testing.T) {
	cases := []struct {
		argv []string
		rc   int
		emit bool
		chk  bool
	}{
		{[]string{"--emi"}, 0, true, false},
		{[]string{"--ch"}, 0, false, true},
		{[]string{"--e"}, 0, true, false},
		{[]string{"--emit"}, 0, true, false},
		{[]string{"--target", "x", "--ch"}, 0, false, true},
	}
	for _, c := range cases {
		var ob, eb bytes.Buffer
		o, rc, done := gcrParseArgs(&ob, &eb, c.argv)
		if done || rc != c.rc || o.emit != c.emit || o.check != c.chk {
			t.Fatalf("gcrParseArgs(%q) rc=%d done=%v emit=%v check=%v（成功档应 done=false）", c.argv, rc, done, o.emit, o.check)
		}
	}
}

func TestGcrParseArgsErrors(t *testing.T) {
	cases := []struct {
		argv    []string
		wantMsg string
	}{
		{[]string{}, "one of the arguments --emit --check is required"},
		{[]string{"--bogus"}, "one of the arguments --emit --check is required"},
		{[]string{"--emit", "--check"}, "argument --check: not allowed with argument --emit"},
		{[]string{"--check", "--emit"}, "argument --emit: not allowed with argument --check"},
		{[]string{"--target"}, "argument --target: expected one argument"},
		{[]string{"--emit", "--bogus"}, "unrecognized arguments: --bogus"},
	}
	for _, c := range cases {
		var ob, eb bytes.Buffer
		_, rc, done := gcrParseArgs(&ob, &eb, c.argv)
		if !done || rc != gcrRCblocked {
			t.Fatalf("gcrParseArgs(%q) done=%v rc=%d want rc=2", c.argv, done, rc)
		}
		if !bytes.Contains(eb.Bytes(), []byte(c.wantMsg)) {
			t.Fatalf("gcrParseArgs(%q) stderr=%q 不含 %q", c.argv, eb.String(), c.wantMsg)
		}
		if !bytes.Contains(eb.Bytes(), []byte(gcrUsageLine)) {
			t.Fatalf("gcrParseArgs(%q) 缺 usage 行", c.argv)
		}
	}
}

func TestGcrHelpPrintsNoErrors(t *testing.T) {
	var ob, eb bytes.Buffer
	_, rc, done := gcrParseArgs(&ob, &eb, []string{"--help"})
	if !done || rc != gcrRCok || eb.Len() != 0 {
		t.Fatalf("--help rc=%d done=%v stderr=%q", rc, done, eb.String())
	}
	if !bytes.Contains(ob.Bytes(), []byte("usage: gen-cli-reference.py")) {
		t.Fatalf("--help stdout 缺 usage 行")
	}
}

// ── 端到端：缺制品 ⇒ fail-closed（rc=2 口径）──────────────────────────
// ★ 不做 os.Chdir（go test 的 cwd 在真仓内 ⇒ 上溯会命中真仓、测不到缺件档）；
//
//	改直接测取数函数 `gcrLiveData(root)`（它收显式根）—— 同一 fail-closed 面。
func TestGcrLiveDataFailClosedNoBin(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "core", "cmd", "zerg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "core", "cmd", "zerg", "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := gcrLiveData(dir)
	if err == "" || !strings.Contains(err, "找不到 bin/zerg") {
		t.Fatalf("缺 bin/zerg 应 fail-closed（不给结论），实得 err=%q", err)
	}
}

// ── `Q-211` 方案 B：页内 commit 的**收窄**判据（祖先 ∧ 窄集零改动 ∧ 无 +dirty）──────
//
// 成对负控（合成仓 · 不碰真仓 · 不读 `bin/`）：
//
//	① 窄集**没动**的后续提交（改 `other.go`）⇒ 页仍作数（绿）—— 这就是收窄买到的宽松；
//	② 窄集**动了**的后续提交（改 `main.go`）⇒ 红（牙还在）；
//	③ 页内 commit 在窄集上干净、但在**另一条历史**上（不是 HEAD 祖先）⇒ 红；
//	④ 本仓历史里**查不到**的 commit ⇒ 红（不是「判不了」）；
//	⑤ `+dirty` ⇒ 红（脏树制品不对应任何提交）；
//	⑥ `build_time` **不比** ⇒ 页内 `build_time` 与现跑不同仍绿（口径 3）。
func TestGcrPageCommitVerdictNarrow(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("本机无 git ⇒ 收窄判据测不了")
	}
	dir := t.TempDir()
	git := func(args ...string) string {
		base := []string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid",
			"-c", "commit.gpgsign=false"}
		rc, out, errOut := gcrRunCmd("git", append(base, args...))
		if rc != 0 {
			t.Fatalf("git %v rc=%d out=%q err=%q", args, rc, out, errOut)
		}
		return gcrPyStrip(out)
	}
	write := func(rel, body string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	commit := func(msg string) string {
		git("add", "-A")
		git("commit", "-q", "-m", msg)
		return git("rev-parse", "--short", "HEAD")
	}
	git("init", "-q")

	// 收窄集里的四件（只为让 git 有路径可 diff，内容不重要）。
	write(gcrMainRel, "package main\n// v1\n")
	write("core/cmd/zerg/exitcodes.go", "package main\n")
	write("core/cmd/zerg/export.go", "package main\n")
	write("core/internal/version/version.go", "package version\n")
	c1 := commit("c1 · 窄集首版")

	// ① 窄集外改动 ⇒ 页仍作数。
	write("core/cmd/zerg/family_zz.go", "package main\n// impl only\n")
	c2 := commit("c2 · 只动窄集外的实现件")

	// ② 窄集动了 ⇒ 页作废。
	write(gcrMainRel, "package main\n// v2 · 说明面改了\n")
	c4 := commit("c4 · 动 main.go")

	// ③ 另一条历史：从 **c4**（窄集内容与 HEAD 相同）拉一支再提交 ⇒ c3 的窄集与 HEAD 逐字相同，
	//    唯有「祖先」这一格能判它红 —— 这一枚就是祖先判定的判别性负控。
	git("checkout", "-q", "-b", "side", c4)
	write("core/cmd/zerg/family_side.go", "package main\n// side only\n")
	c3 := commit("c3 · 侧枝（窄集与 c4 同）")
	git("checkout", "-q", "-")
	git("checkout", "-q", c4)

	if msg, blk := gcrPageCommitVerdict(dir, c1, c4); msg == "" || blk {
		t.Fatalf("② 反过来：HEAD=c4（动过 main.go）⇒ c1 必须红；实得 msg=%q blk=%v", msg, blk)
	}
	// 收窄该宽松的那一格：c2 时点窄集未动。
	git("checkout", "-q", c2)
	if msg, blk := gcrPageCommitVerdict(dir, c1, c2); msg != "" || blk {
		t.Fatalf("① 收窄该宽松的那一格：c1→c2 只动窄集外件，应绿；实得 msg=%q blk=%v", msg, blk)
	}
	// ⑥ `build_time` 不比 —— 判据只看 commit，函数签名里根本没有 build_time 这一格；
	//   这里用同一 commit 直接再判一次，确认判定与时间无关（页内时间已由调用方剥离）。
	if msg, blk := gcrPageCommitVerdict(dir, c1, c2); msg != "" || blk {
		t.Fatalf("⑥ build_time 不进判据：应绿；实得 msg=%q blk=%v", msg, blk)
	}
	git("checkout", "-q", c4)
	if msg, blk := gcrPageCommitVerdict(dir, c1, c4); msg == "" || blk {
		t.Fatalf("② 窄集（main.go）自 c1 起动过 ⇒ 必须红；实得 msg=%q blk=%v", msg, blk)
	}
	if msg, blk := gcrPageCommitVerdict(dir, c3, c4); msg == "" || blk {
		t.Fatalf("③ 侧枝 commit 不是 HEAD 祖先 ⇒ 必须红；实得 msg=%q blk=%v", msg, blk)
	}
	if msg, blk := gcrPageCommitVerdict(dir, "deadbee", c4); msg == "" || blk {
		t.Fatalf("④ 查不到的 commit ⇒ 必须红（不是判不了）；实得 msg=%q blk=%v", msg, blk)
	}
	if msg, blk := gcrPageCommitVerdict(dir, c1+"+dirty", c4); msg == "" || blk {
		t.Fatalf("⑤ `+dirty` ⇒ 必须红；实得 msg=%q blk=%v", msg, blk)
	}
	// 正控：c4 自己 ⟷ HEAD=c4 ⇒ 零改动 ⇒ 绿（否则「收了窄就永远红」也测不出来）。
	if msg, blk := gcrPageCommitVerdict(dir, c4, c4); msg != "" || blk {
		t.Fatalf("正控：页内 commit == HEAD ⇒ 应绿；实得 msg=%q blk=%v", msg, blk)
	}
}

// TestGcrStageOnOpenFace —— 待落档的**成对负控**（`GAP-20261027-05` 判据侧）。
//
// 正控：源码面未收口 + 两页都落后 ⇒ 两件都进 `dist/pending-docs/`，**正式面 0 字节被改**。
// 负控①：源码面已收口（无 `+dirty`）⇒ 一件都不落（该 `--emit` 落正式面）。
// 负控②：红里有「缺产物」这种待落解释不了的一条 ⇒ 一件都不落（✗ 拿待落当豁免档）。
// 负控③：判不了（blk）⇒ 待落档不启用（✗ 拿待落盖住 rc=2）。
func TestGcrStageOnOpenFace(t *testing.T) {
	newRoot := func(t *testing.T) (string, *gcrPages) {
		t.Helper()
		root := t.TempDir()
		for _, rel := range []string{gcrZHRel, gcrENRel} {
			p := gcrPyJoin(root, rel)
			if err := os.MkdirAll(gcrPyDirname(p), 0o777); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte("---\ntitle: x\n---\n\n# 旧页\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		d := &gcrData{
			sourceFace: gcrFace{sha: "c0ffee", dirtySuffix: true},
			liveIdent:  gcrIdent{commit: "c0ffee+dirty", line: "zerg 2.5.16 c0ffee+dirty"},
		}
		return root, &gcrPages{
			zh:   "---\ntitle: x\n---\n\n# 新页 zh\n",
			en:   "---\ntitle: x\n---\n\n# 新页 en\n",
			data: d,
		}
	}
	driftErrs := func() []string {
		return []string{"面指纹不符：面 `zh`（参照 aaaaaaa · 现算 bbbbbbb）—— 逐行点名（最多 10 行）：",
			"面指纹不符：面 `en`（参照 aaaaaaa · 现算 bbbbbbb）—— 逐行点名（最多 10 行）："}
	}
	// 正控
	root, pages := newRoot(t)
	docs, why := gcrStageOnOpenFace(root, pages, nil, driftErrs(), false)
	if why != "" || len(docs) != 2 {
		t.Fatalf("正控：未收口 + 两页落后 ⇒ 应落 2 件暂存面；实得 docs=%d why=%q", len(docs), why)
	}
	for _, doc := range docs {
		body := gcrReadOr(gcrPyJoin(root, doc.pending))
		if !strings.Contains(body, "> pending：`true`") {
			t.Fatalf("暂存面 %s 缺 pending 抬头", doc.pending)
		}
		if !strings.Contains(body, "# 新页") {
			t.Fatalf("暂存面 %s 不是现读渲染（拿错了应然内容）", doc.pending)
		}
		if doc.lines != len(gcrPySplitlines(body)) || doc.bytes != len([]byte(body)) {
			t.Fatalf("暂存面 %s 读数不符：报 %d 字节 / %d 行（实得 %d / %d）",
				doc.pending, doc.bytes, doc.lines, len([]byte(body)), len(gcrPySplitlines(body)))
		}
	}
	// ★ 正式面 0 字节被改
	for _, rel := range []string{gcrZHRel, gcrENRel} {
		if got := gcrReadOr(gcrPyJoin(root, rel)); got != "---\ntitle: x\n---\n\n# 旧页\n" {
			t.Fatalf("正式面 %s 被写了（%q）—— 待落档只许写暂存面", rel, got)
		}
	}
	// 负控①：源码面已收口
	root2, pages2 := newRoot(t)
	pages2.data.sourceFace.dirtySuffix = false
	if docs, why := gcrStageOnOpenFace(root2, pages2, nil, driftErrs(), false); len(docs) != 0 || why == "" {
		t.Fatalf("负控①：源码面已收口 ⇒ 一件都不许落；实得 docs=%d why=%q", len(docs), why)
	}
	// 负控②：红里有待落解释不了的一条
	root3, pages3 := newRoot(t)
	errs3 := append(driftErrs(), "缺产物：docs/zh/参考-命令行.md（本版按 --emit 生成过吗）")
	if docs, why := gcrStageOnOpenFace(root3, pages3, nil, errs3, false); len(docs) != 0 || why == "" {
		t.Fatalf("负控②：有解释不了的红 ⇒ 一件都不许落；实得 docs=%d why=%q", len(docs), why)
	}
	if got := gcrReadOr(gcrPyJoin(root3, gcrPendingRel("zh"))); got != "" {
		t.Fatalf("负控②：既然拒了，暂存面也不许留件；实得 %q", got)
	}
	// 负控③：判不了（blk）⇒ 待落档不启用
	root4, pages4 := newRoot(t)
	if docs, why := gcrStageOnOpenFace(root4, pages4, nil, driftErrs(), true); len(docs) != 0 || why == "" {
		t.Fatalf("负控③：rc=2 那一态 ⇒ 待落档不许启用；实得 docs=%d why=%q", len(docs), why)
	}
}

func TestGcrPendingRelOf(t *testing.T) {
	cases := map[string]string{
		gcrZHRel:                    "dist/pending-docs/参考-命令行.zh-CN.md",
		gcrENRel:                    "dist/pending-docs/参考-命令行.en.md",
		"publish/docs/CLI.zh-CN.md": "dist/pending-docs/CLI.zh-CN.md",
		"publish/docs/CLI.en.md":    "dist/pending-docs/CLI.en.md",
	}
	for rel, want := range cases {
		if got := gcrPendingRelOf(rel); got != want {
			t.Fatalf("gcrPendingRelOf(%q) = %q · want %q", rel, got, want)
		}
	}
}
