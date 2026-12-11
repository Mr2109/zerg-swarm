// check_artifact_source_parity_test.go —— 判据件 `check-artifact-source-parity.py` Go 真搬（门74）的
// **成对负控**测试件。✗ 禁恒绿：每条正控都配一条会真分叉的负控/反误报，且专测把 py 的 B 类真口子钉住。
//
// 用例面（逐条）：
//
//	· TestAsp_SelfTest          —— 入口自检档 53 断言 0 失败（py 19 条 + 面B 内容指纹 src_fp 五格 15 条
//	                               + 面B 清单面 src_fp_names ⑩f-⑩j 15 条 + 面A 身份判据 ⑦a 4 条）。
//	· TestAsp_Flags             —— 旗标面各跑一格（--list-rules / -h / 未知旗标 / 缺值）；`--self-test` 不在此
//	                               重复（由上面 TestAsp_SelfTest 独家覆盖 —— 同入口同 argv，且断言严格更强）。
//	· TestAsp_Fixtures          —— 正控 0 · 负控（真落后）1 · 反误报（dirty+落后）0 · 空转 2 · 缺制品 2。
//	· TestAsp_JSON              —— --json 面：键序 / `behind: null` / `lagging: []` 三形态（✗ 禁 omitempty 吞键）。
//	· TestAsp_PyPathSemantics   —— py join/normpath/abspath/relpath/fnmatch/glob 的已知语义差各钉一格。
//	· TestAsp_BClassSilentSkip  —— B 类真口子：读不了的件/目录**静默**少判（现状钉死，修了口子立刻红）。
//	· TestAsp_SrcFP             —— 面B 内容指纹（src_fp）四格：同树相等 ⇒ 0 · 改一个字节 ⇒ 1 并点名 ·
//	                               记录无 src_fp ⇒ 回退 mtime 且输出含「回退：制品无 src_fp」· matRoot 形状 ⇒ 0。
//	· TestAsp_SelfRefNoEmbedHit —— 自指：本件＋测试件**零物理行**匹配自门嵌入口径（命中数 0）。
//	· TestAsp_SameCommitParityGate6 —— 面A 身份判据与闸⑥ 逐格**对拍**（9 格 · 同结果）+ 端到端：
//	                               前缀相撞但不同笔 ⇒ 旧三向前缀比判绿（假绿）· 新口径判「落后 1 笔」（behind=1）。
package main

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// aspRunEntry —— 进程内复用入口（argv 不含程序名 · 与 py sys.argv[1:] 同形）。
func aspRunEntry(argv ...string) (int, string, string) {
	var so, se bytes.Buffer
	rc := checkArtifactSourceParityGateMain(&so, &se, argv)
	return rc, so.String(), se.String()
}

func aspGitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	var so bytes.Buffer
	cmd.Stdout = &so
	cmd.Stderr = &so
	if err := cmd.Run(); err != nil {
		t.Fatalf("git %v 失败：%v（%s）", args, err, so.String())
	}
	return strings.TrimSpace(so.String())
}

// aspNewRepo —— 合成一棵真 git 仓：core/a.go 一筆提交 · 返回 (仓根, HEAD)。
func aspNewRepo(t *testing.T, name string) (string, string) {
	t.Helper()
	r := aspPyJoin(t.TempDir(), name)
	if err := os.MkdirAll(aspPyJoin(r, "core"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(aspPyJoin(r, "core", "a.go"), []byte("package main\n// v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	aspGitIn(t, r, "init", "-q")
	aspGitIn(t, r, "-c", "user.email=s@x", "-c", "user.name=s", "add", "-A")
	aspGitIn(t, r, "-c", "user.email=s@x", "-c", "user.name=s", "commit", "-qm", "x")
	return r, aspGitIn(t, r, "rev-parse", "HEAD")
}

func TestAsp_SelfTest(t *testing.T) {
	rc, out, _ := aspRunEntry("--self-test")
	if rc != 0 {
		t.Fatalf("自检 rc=%d（期望 0）\n%s", rc, out)
	}
	if !strings.Contains(out, "断言 53 条 · 失败 0 条") {
		t.Fatalf("自检结论行不符（应为 49/0：py 19 + src_fp 五格 15 + 清单面 ⑩f-⑩j 15）：\n%s", out)
	}
}

func TestAsp_Flags(t *testing.T) {
	rc, out, _ := aspRunEntry("--list-rules")
	if rc != 0 || !strings.Contains(out, "门74 制品↔源码两代分离 · 规则表") {
		t.Fatalf("--list-rules rc=%d：\n%s", rc, out)
	}
	rc, out, _ = aspRunEntry("-h")
	if rc != 0 || !strings.HasPrefix(out, "usage: check-artifact-source-parity.py") {
		t.Fatalf("-h rc=%d：\n%q", rc, out)
	}
	// ★ 此处原有一次 `aspRunEntry("--self-test")`（`rc != 0` 判红）—— 与 `TestAsp_SelfTest`（本件 `:61`）
	//   **同一入口 · 同一 argv · 同一默认根**，而那边断言的是 `rc == 0` **加**「断言 53 条 · 失败 0 条」，
	//   严格更强 ⇒ 这一次是纯重复，跑一次要十几秒（30+ 个合成仓 + 制品 stub 冷启）。
	//   本用例的价值是**旗标面四格**（`--list-rules` / `-h` / 未知旗标 / `--root` 缺值），四格一条未动。
	rc, _, se := aspRunEntry("--no-such-flag")
	if rc != 2 || !strings.Contains(se, "unrecognized arguments: --no-such-flag") {
		t.Fatalf("未知旗标 rc=%d stderr=%q（期望 rc=2）", rc, se)
	}
	rc, _, se = aspRunEntry("--root")
	if rc != 2 || !strings.Contains(se, "argument --root: expected one argument") {
		t.Fatalf("--root 缺值 rc=%d stderr=%q（期望 rc=2）", rc, se)
	}
}

func TestAsp_Fixtures(t *testing.T) {
	// ① 正控：制品 sha = HEAD 短 sha · 建构晚于输入面 ⇒ rc=0
	r1, h1 := aspNewRepo(t, "same")
	a1 := aspFakeArtifact(r1, "bin-art", aspFirst16(h1), "2026-09-28T10:00:00Z", false)
	aspSetMtime(aspPyJoin(r1, "core", "a.go"), "2026-09-28T09:00:00Z")
	rc, out, _ := aspRunEntry("--root", r1, "--artifact", a1)
	if rc != 0 {
		t.Fatalf("① 正控 rc=%d（期望 0）\n%s", rc, out)
	}
	if !strings.Contains(out, "面A 提交面：同一笔") {
		t.Fatalf("① 面A 未判同笔：\n%s", out)
	}

	// ② 负控（真落后）：制品建构早于输入面 ⇒ rc=1 且逐条点名
	r2, h2 := aspNewRepo(t, "lag")
	a2 := aspFakeArtifact(r2, "bin-art", aspFirst16(h2), "2026-09-27T00:00:00Z", false)
	aspSetMtime(aspPyJoin(r2, "core", "a.go"), "2026-09-28T09:00:00Z")
	rc, out, _ = aspRunEntry("--root", r2, "--artifact", a2)
	if rc != 1 {
		t.Fatalf("② 负控 rc=%d（期望 1 · 若恒 0 说明判据哑了）\n%s", rc, out)
	}
	if n := aspCountContains(aspSplitLines(out), "· core/a.go（源码侧"); n != 1 {
		t.Fatalf("② 未逐条点名 core/a.go（命中 %d）", n)
	}

	// ③ 反误报：dirty 常态 + 提交面落后 1 笔 + 建构不早于输入面 ⇒ 必须 rc=0
	r3, _ := aspNewRepo(t, "dirty")
	aspGitIn(t, r3, "-c", "user.email=s@x", "-c", "user.name=s", "commit", "-q", "--allow-empty", "-m", "y")
	old := aspGitIn(t, r3, "rev-list", "--max-count=1", "HEAD~1")
	a3 := aspFakeArtifact(r3, "bin-art", aspFirst16(old), "2026-09-28T10:00:00Z", true)
	aspSetMtime(aspPyJoin(r3, "core", "a.go"), "2026-09-28T09:00:00Z")
	rc, out, _ = aspRunEntry("--root", r3, "--artifact", a3)
	if rc != 0 {
		t.Fatalf("③ 反误报失败：dirty+落后被误判 rc=%d（应 0）\n%s", rc, out)
	}
	if !strings.Contains(out, "面C 脏标记：制品自报 +dirty") {
		t.Fatalf("③ 面C 未如实登记 dirty")
	}

	// ④ 空转 ≠ 绿：仓在但制品不在盘 ⇒ rc=2
	rc, out, _ = aspRunEntry("--root", r1, "--artifact", aspPyJoin(t.TempDir(), "没有这一件", "zerg"))
	if rc != 2 || !strings.Contains(out, "制品不在盘") {
		t.Fatalf("④ 缺制品 rc=%d（期望 2）\n%s", rc, out)
	}

	// ⑤ 自报面认不出 ⇒ rc=2
	bad := aspPyJoin(r1, "art-bad")
	if err := os.WriteFile(bad, []byte("#!/bin/sh\necho 我不知道\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	rc, out, _ = aspRunEntry("--root", r1, "--artifact", bad)
	if rc != 2 || !strings.Contains(out, "自报面认不出") {
		t.Fatalf("⑤ 认不出 rc=%d（期望 2）\n%s", rc, out)
	}

	// ⑥ 制品那一代不在本仓对象库 ⇒ rc=2
	a6 := aspFakeArtifact(r1, "art6", "deadbee1234", "2026-09-28T10:00:00Z", false)
	rc, _, _ = aspRunEntry("--root", r1, "--artifact", a6)
	if rc != 2 {
		t.Fatalf("⑥ 非本仓 sha rc=%d（期望 2 · 判不了不得当绿）", rc)
	}

	// ⑦ *_test.go 不算输入面 ⇒ rc=0
	r7, h7 := aspNewRepo(t, "testonly")
	a7 := aspFakeArtifact(r7, "bin-art", aspFirst16(h7), "2026-09-28T10:00:00Z", false)
	aspSetMtime(aspPyJoin(r7, "core", "a.go"), "2026-09-28T09:00:00Z")
	tp := aspPyJoin(r7, "core", "a_test.go")
	if err := os.WriteFile(tp, []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	aspSetMtime(tp, "2026-09-28T11:00:00Z")
	rc, out, _ = aspRunEntry("--root", r7, "--artifact", a7)
	if rc != 0 {
		t.Fatalf("⑦ 只改 *_test.go 被误判 rc=%d（应 0）\n%s", rc, out)
	}
}

func TestAsp_JSON(t *testing.T) {
	r, h := aspNewRepo(t, "json")
	a := aspFakeArtifact(r, "bin-art", aspFirst16(h), "2026-09-28T10:00:00Z", false)
	aspSetMtime(aspPyJoin(r, "core", "a.go"), "2026-09-28T09:00:00Z")
	rc, out, _ := aspRunEntry("--json", "--root", r, "--artifact", a)
	if rc != 0 {
		t.Fatalf("--json rc=%d", rc)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("--json 不可解析：%v\n%s", err, out)
	}
	for _, k := range []string{"rc", "artifact_commit", "head_full", "lagging", "behind"} {
		if _, ok := m[k]; !ok {
			t.Fatalf("--json 缺键 %s：\n%s", k, out)
		}
	}
	// 空值三形态：`behind: null` 与 `lagging: []` 必须**键在场**（✗ 禁被 omitempty 吞掉）。
	if !strings.Contains(out, "\"behind\": null") {
		t.Fatalf("behind 应为显式 null（键在场）：\n%s", out)
	}
	if !strings.Contains(out, "\"lagging\": []") {
		t.Fatalf("lagging 应为显式空数组（键在场）：\n%s", out)
	}
	// 键序（py 插入序 · 头两键固定为 root / artifact）。
	if !strings.HasPrefix(out, "{\n  \"root\": ") {
		t.Fatalf("--json 键序不符（首键应为 root）：\n%s", out[:min(len(out), 80)])
	}
}

// TestAsp_SrcFP —— 面B **内容指纹**（P4 · src_fp · 2026-10-28）的入口级成对负控。
//
// 四格（与 `--self-test` 的 ⑩a-⑩d 同判据、走**入口** `--root/--artifact` 而非只调 aspJudge）：
//
//	① 记录 src_fp == 同树现算 ⇒ rc=0（且走内容面、不印回退）；
//	② 改输入面一个字节（不重建）⇒ rc=1 且点名该件（内容面看得见、mtime 面看不见的改法）；
//	③ 记录无 src_fp（旧制品）⇒ 回退 mtime，输出**必带**「回退：制品无 src_fp」；
//	④ matRoot 形状（同内容 · 每个输入件 mtime 都推到建构之后）⇒ rc=0，且 lagging_count>0
//	   （证明旧时点面在这一格确会判红 —— 这正是 34 号物化索引树上的假红）。
func TestAsp_SrcFP(t *testing.T) {
	r, h := aspNewRepo(t, "srcfp")
	a := aspFakeArtifact(r, "bin-art", aspFirst16(h), "2026-09-28T10:00:00Z", false)
	aspSetMtime(aspPyJoin(r, "core", "a.go"), "2026-09-28T09:00:00Z")
	if _, fp := aspWriteSrcFPRecord(r, "2026-09-28T10:00:00Z", true); fp == "" {
		t.Fatal("夹具失灵：造不出 src_fp 记录")
	}
	rc, out, _ := aspRunEntry("--root", r, "--artifact", a)
	if rc != 0 {
		t.Fatalf("① 正控 rc=%d（期望 0）\n%s", rc, out)
	}
	if strings.Contains(out, aspNoFPFallback) || !strings.Contains(out, "内容指纹 · src_fp") {
		t.Fatalf("① 应走内容面而不是回退：\n%s", out)
	}

	// ② 负控一：改一个字节（不重建）⇒ 1 并点名
	if err := os.WriteFile(aspPyJoin(r, "core", "a.go"), []byte("package main\n// v1!\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rc, out, _ = aspRunEntry("--root", r, "--artifact", a)
	if rc != 1 {
		t.Fatalf("② 改一个字节 rc=%d（期望 1 · 若 0 说明比的是 mtime 或判据哑了）\n%s", rc, out)
	}
	if n := aspCountContains(aspSplitLines(out), "· core/a.go（mtime 提示"); n != 1 {
		t.Fatalf("② 未点名 core/a.go（命中 %d）\n%s", n, out)
	}

	// ③ 负控二：记录无 src_fp ⇒ 回退 + 明写字样
	aspWriteSrcFPRecord(r, "2026-09-28T10:00:00Z", false)
	rc, out, _ = aspRunEntry("--root", r, "--artifact", a)
	if !strings.Contains(out, aspNoFPFallback) {
		t.Fatalf("③ 回退未明写「%s」：\n%s", aspNoFPFallback, out)
	}
	if rc != 1 { // 回退后按 mtime 判：a.go 刚改过 ⇒ 落后
		t.Fatalf("③ 回退后应按 mtime 判红（rc=1），得到 %d：\n%s", rc, out)
	}

	// ④ matRoot 形状：同内容、mtime 全新 ⇒ 0（旧时点面在这一格必红）
	r2, h2 := aspNewRepo(t, "srcfp-matroot")
	a2 := aspFakeArtifact(r2, "bin-art", aspFirst16(h2), "2026-09-28T10:00:00Z", false)
	aspWriteSrcFPRecord(r2, "2026-09-28T10:00:00Z", true)
	face, _, _, _ := aspCollectInputFace(r2)
	if len(face) == 0 {
		t.Fatal("夹具失灵：输入面空")
	}
	for _, fm := range face {
		aspSetMtime(fm.path, "2026-09-28T12:00:00Z")
	}
	rc, out, _ = aspRunEntry("--json", "--root", r2, "--artifact", a2)
	if rc != 0 {
		t.Fatalf("④ matRoot 形状 rc=%d（期望 0 · 旧判据在这一格必判 1）\n%s", rc, out)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("④ --json 不可解析：%v\n%s", err, out)
	}
	if n, _ := m["lagging_count"].(float64); n <= 0 {
		t.Fatalf("④ 夹具没造出「mtime 面判落后」（lagging_count=%v）⇒ 这一格证明不了「比内容不比 mtime」", m["lagging_count"])
	}
	if mode, _ := m["fp_mode"].(string); mode != "content" {
		t.Fatalf("④ fp_mode=%v（期望 content）", m["fp_mode"])
	}
}

func TestAsp_PyPathSemantics(t *testing.T) {
	cases := []struct {
		name string
		got  string
		want string
	}{
		{"join 后段保 `..`", aspPyJoin("a", "../b"), "a/../b"},
		{"join 后段绝对 ⇒ 丢弃前段", aspPyJoin("repo", "/abs"), "/abs"},
		{"join 空段保分隔符 a/", aspPyJoin("a", ""), "a/"},
		{"join 空段 a/b", aspPyJoin("a", "", "b"), "a/b"},
		{"join 空首段", aspPyJoin("", "a"), "a"},
		{"normpath 保留恰两个前导斜杠", aspPyNormpath("//a/b"), "//a/b"},
		{"normpath 三个斜杠折成一个", aspPyNormpath("///a/b"), "/a/b"},
		{"normpath 空 ⇒ .", aspPyNormpath(""), "."},
		{"abspath 词法 normpath 一次（不解析符号链接）", aspPyAbspath("/w", "a/../b"), "/w/b"},
		{"dirname 剥尾斜杠", aspPyDirname("/a/b/"), "/a/b"},
		{"dirname 根", aspPyDirname("/a"), "/"},
		{"relpath 同路径 ⇒ .", aspPyRelpath("/w", "/w/x", "/w/x"), "."},
		{"relpath 下钻", aspPyRelpath("/w", "/w/x/y", "/w"), "x/y"},
		{"relpath 上溯", aspPyRelpath("/w", "/w", "/w/x"), ".."},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Fatalf("%s：得到 %q 期望 %q", c.name, c.got, c.want)
		}
	}
	// fnmatch：`*` 必须**跨 `/`**（Go path.Match/filepath.Match 不跨 ⇒ 用它会整批假失配）。
	if !aspFnmatchCase("a/b/c.json", "*.json") {
		t.Fatal("fnmatch `*` 未跨 `/`（应用 path.Match 就会这样）")
	}
	if !aspFnmatchCase("x.txt", "x.[t]xt") {
		t.Fatal("fnmatch `[seq]` 未实现")
	}
	// glob：无 magic 且不存在 ⇒ 空；字面存在 ⇒ 自身。
	if got := aspGlob("/definitely/not/here/x.json"); len(got) != 0 {
		t.Fatalf("glob 不存在的字面量应为空，得到 %v", got)
	}
	d := t.TempDir()
	_ = os.WriteFile(aspPyJoin(d, "a.json"), []byte("{}"), 0o644)
	_ = os.WriteFile(aspPyJoin(d, "b.txt"), []byte(""), 0o644)
	_ = os.WriteFile(aspPyJoin(d, ".hidden.json"), []byte("{}"), 0o644)
	got := aspGlob(aspPyJoin(d, "*.json"))
	if len(got) != 1 || !strings.HasSuffix(got[0], "a.json") {
		t.Fatalf("glob *.json 应只命中 a.json（隐藏项不参与），得到 %v", got)
	}
}

// TestAsp_BClassSilentSkip —— ★ B 类读失败（读不了 ⇒ 静默少判）**已翻正**为：登记 + 判红 rc=2。
// 旧态：`.go` 件读不了时**跳过 embed 扫描**（`except OSError: pass`）⇒ 它点到的资产被静默漏判。
// 新态：读不了的件登记进 BLOCKED 明细 ⇒ rc=2（不给结论）。谁改回静默少判，本用例立刻 FAIL。
func TestAsp_BClassSilentSkip(t *testing.T) {
	r, h := aspNewRepo(t, "bclass")
	a := aspFakeArtifact(r, "bin-art", aspFirst16(h), "2026-09-28T10:00:00Z", false)
	aspSetMtime(aspPyJoin(r, "core", "a.go"), "2026-09-28T09:00:00Z")
	// core/emb.go 现读一条自门嵌入口径 ⇒ 它点到的资产会进输入面。
	emb := aspPyJoin(r, "core", "emb.go")
	if err := os.WriteFile(emb, []byte("package main\n\n//go:embed asset.json\nvar raw string\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	asset := aspPyJoin(r, "core", "asset.json")
	if err := os.WriteFile(asset, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	aspSetMtime(emb, "2026-09-28T09:00:00Z")
	aspSetMtime(asset, "2026-09-28T11:00:00Z") // 建构之后改过 ⇒ 该资产落后
	rcBefore, outBefore, _ := aspRunEntry("--root", r, "--artifact", a)
	if rcBefore != 1 {
		t.Fatalf("前置：emb.go 可读时 embed 面应认出资产 ⇒ rc=1，得到 %d（夹具失灵）\n%s", rcBefore, outBefore)
	}
	if err := os.Chmod(emb, 0o000); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(emb, 0o644) }()
	rcAfter, outAfter, _ := aspRunEntry("--root", r, "--artifact", a)
	if rcAfter != 2 {
		t.Fatalf("读不了的 `.go` 件应 登记 + 判红 rc=2（不变红即口子仍在），得到 %d\n%s", rcAfter, outAfter)
	}
}

// TestAsp_SameCommitParityGate6 —— 面A 提交身份「同笔」判据与闸⑥ 逐格**对拍**（2026-10-29 收口）：
// 生产口径 `aspSameCommit`（委托 `mfCommitBase` ＋ `mfSameCommit`）⟷ 闸⑥ 原式 `mfSameCommit(root, mfCommitBase(art), head)`
// **必须同结果**；每格同时钉住旧三向前缀比（`aspLegacyPrefixSame`）的方向 —— 尤其「前缀相撞但不同笔」：
// 旧口径**判绿**（假绿）· 新口径**判红**（不同笔）。
// 末段端到端：制品自报的正是那个相撞前缀 ⇒ 面A 必须落「落后 1 笔」且 `behind=1`（旧前缀比会写「同一笔」· behind 留 null）。
func TestAsp_SameCommitParityGate6(t *testing.T) {
	fx := aspNewIdentFixture(t)
	cases := []struct {
		name    string
		art     string
		want    aspCommitIdentity
		wantG6  bool // 闸⑥ 结论
		wantOld bool // 旧三向前缀比结论（假绿/假红基准）
	}{
		{"全串相等（40 位 = HEAD 全串）", fx.commitB, aspCommitSame, true, true},
		// ★ 旧口径在**这一格也是假绿**：`HasPrefix(artCommit, headShort)` 方向 ⇒ 任何 40 位 sha 只要前 7 位
		//   撞上 HEAD 短号就判同笔（末位改了、对象根本不在本仓，照样绿）。
		{"末位不同（40 位 · 本仓无此对象）", aspFlipLastHex(fx.commitB), aspCommitDifferent, false, true},
		{"短 sha（--short · 真同一笔）", fx.shortB, aspCommitSame, true, true},
		{"短 sha（前 12 位 · 真同一笔）", fx.commitB[:12], aspCommitSame, true, true},
		{"不同笔但本仓存在（祖先 A 的短 sha）", fx.commitA[:12], aspCommitDifferent, false, false},
		{"★ 前缀相撞但不同笔（HEAD 前 9 位 ⟷ 同名 ref 钉在 A 上）", fx.shadowed, aspCommitDifferent, false, true},
		{"短串歧义（同 4 位前缀两件对象）", fx.ambiguous, aspCommitDifferent, false, false},
		{"本仓无此对象（deadbeef1234）", "deadbeef1234", aspCommitDifferent, false, false},
		// 闸⑥ 剥 `+<后缀>` ⇒ 同一笔；旧口径同样因「前 7 位撞上」误打误撞判绿（方向对、理由错）。
		{"`+dirty` 后缀（闸⑥ 剥第一个 + 及其后）", fx.commitB[:12] + "+dirty", aspCommitSame, true, true},
	}
	for _, c := range cases {
		got, why := aspSameCommit(fx.root, c.art, fx.commitB)
		if got != c.want {
			t.Errorf("%s：aspSameCommit 得 %d，期望 %d", c.name, got, c.want)
		}
		if (why == "") == (got == aspCommitUnjudgeable) {
			t.Errorf("%s：判词与档位不匹配（档 %d · 判词 %q）", c.name, got, why)
		}
		g6 := mfSameCommit(fx.root, mfCommitBase(c.art), fx.commitB)
		if g6 != c.wantG6 {
			t.Errorf("%s：闸⑥ 得 %v，期望 %v（对拍基准表写错了）", c.name, g6, c.wantG6)
		}
		if (got == aspCommitSame) != g6 {
			t.Errorf("%s：新口径 %d ⟷ 闸⑥ %v **不同结果**（一份口径已被抄成两份）", c.name, got, g6)
		}
		if old := aspLegacyPrefixSame(fx.commitB, fx.shortB, c.art); old != c.wantOld {
			t.Errorf("%s：旧三向前缀比得 %v，期望 %v（假绿/假红方向变了）", c.name, old, c.wantOld)
		}
	}
	// 拿不到判树 repo ⇒ 判不了（BLOCKED）：✗ 不许回退成前缀比（闸⑥ 在此档是 false=不同笔，两者都非绿，门74 更保守）。
	if v, why := aspSameCommit("", fx.commitB, fx.commitB); v != aspCommitUnjudgeable || why == "" {
		t.Fatalf("repo 为空必须判不了（BLOCKED）：档 %d · 判词 %q", v, why)
	}
	if v, why := aspSameCommit(fx.root, fx.commitB, ""); v != aspCommitUnjudgeable || why == "" {
		t.Fatalf("HEAD 全串为空必须判不了（BLOCKED）：档 %d · 判词 %q", v, why)
	}
	// 空自报 sha：不同笔（✗ 让「制品没写 sha」空过）。
	if v, _ := aspSameCommit(fx.root, "", fx.commitB); v != aspCommitDifferent {
		t.Fatalf("空自报 sha 必须判不同笔，得到档 %d", v)
	}

	// ── 端到端：那个相撞前缀真进面A ⇒ 判词与 behind 都变（旧口径在此处是「同一笔」+ behind=null）──
	r2, _, b2, pfx2 := aspNewShadowRepo(t)
	if !aspLegacyPrefixSame(b2, aspGitIn(t, r2, "rev-parse", "--short", "HEAD"), pfx2) {
		t.Fatalf("夹具失灵：旧三向前缀比对 %s 应判绿", pfx2)
	}
	art := aspFakeArtifact(r2, "art-shadow", pfx2, "2026-09-28T10:00:00Z", false)
	rc, lines, data := aspJudge(r2, art)
	if got := aspDictGetStr(data, "face_a"); !strings.Contains(got, "落后 1 笔") {
		t.Fatalf("面A 应判「落后 1 笔」（旧前缀比会写「同一笔」），得到：%q\n%s", got, strings.Join(lines, "\n"))
	}
	if got := aspDictGetInt(data, "behind"); got != 1 {
		t.Fatalf("behind 应 = 1（旧口径同笔时是 null），得到 %d", got)
	}
	if rc != 0 {
		t.Fatalf("本格只钉面A 判词：面B 未落后 ⇒ rc 仍应 0，得到 %d\n%s", rc, strings.Join(lines, "\n"))
	}
}

// aspLegacyPrefixSame —— 2026-10-29 收口**前**的生产实现（面A 三向前缀比），**只**留作测试件的假绿基准：
// 「前缀相撞即判同笔」这条假绿通道的本体。✗ 任何生产路径不许引它（引了就是把口子放回去）。
func aspLegacyPrefixSame(headFull, headShort, artCommit string) bool {
	return strings.HasPrefix(headFull, artCommit) || strings.HasPrefix(headShort, artCommit) ||
		strings.HasPrefix(artCommit, headShort)
}

func aspFlipLastHex(s string) string {
	if s == "" {
		return "0"
	}
	c := byte('0')
	if s[len(s)-1] == '0' {
		c = '1'
	}
	return s[:len(s)-1] + string(c)
}

// aspIdentFixture —— 身份判据对拍夹具：真 git 仓 · 两笔提交（A → B=HEAD）· 一组同 4 位前缀的 blob（短串歧义）·
// 一个与 HEAD 前 9 位同名的 ref 钉在 A 上（前缀相撞 · git 自己报 refname ambiguous 并解析到 A）。
type aspIdentFixture struct {
	root      string
	commitA   string
	commitB   string
	shortB    string
	ambiguous string
	shadowed  string
}

func aspNewIdentFixture(t *testing.T) aspIdentFixture {
	t.Helper()
	r, _ := aspNewRepo(t, "ident")
	a := aspGitIn(t, r, "rev-parse", "HEAD")
	aspGitIn(t, r, "-c", "user.email=s@x", "-c", "user.name=s", "commit", "-q", "--allow-empty", "-m", "y")
	b := aspGitIn(t, r, "rev-parse", "HEAD")
	sb := aspGitIn(t, r, "rev-parse", "--short", "HEAD")
	pfx := b[:9]
	aspGitIn(t, r, "update-ref", "refs/heads/"+pfx, a)
	return aspIdentFixture{root: r, commitA: a, commitB: b, shortB: sb, ambiguous: aspAmbiguousPrefix(t, r), shadowed: pfx}
}

// aspNewShadowRepo —— 端到端夹具：A 一笔（含 core/a.go）→ B 空提交当 HEAD，再把 B 的前 9 位同名 ref 钉在 A 上。
func aspNewShadowRepo(t *testing.T) (root, commitA, commitB, shadowed string) {
	t.Helper()
	r, _ := aspNewRepo(t, "ident-e2e")
	a := aspGitIn(t, r, "rev-parse", "HEAD")
	aspGitIn(t, r, "-c", "user.email=s@x", "-c", "user.name=s", "commit", "-q", "--allow-empty", "-m", "y")
	b := aspGitIn(t, r, "rev-parse", "HEAD")
	pfx := b[:9]
	aspGitIn(t, r, "update-ref", "refs/heads/"+pfx, a)
	aspSetMtime(aspPyJoin(r, "core", "a.go"), "2026-09-28T09:00:00Z")
	return r, a, b, pfx
}

// aspAmbiguousPrefix —— 造「短串歧义」：两件内容不同、blob sha 前 4 位相撞的对象（生日撞在 65536 个桶里，
// 几百轮必出）⇒ `git rev-parse <4 位>^{commit}` 必报歧义（rc≠0 ⇒ 判据 fail-closed 落「不同笔」）。
// sha1 在 Go 侧算，只为省掉上千次 git 子进程；落盘仍走 `git hash-object -w`。
func aspAmbiguousPrefix(t *testing.T, root string) string {
	t.Helper()
	seen := make(map[string]string, 4096)
	for i := 0; i < 500000; i++ {
		body := fmt.Sprintf("asp-amb-%d\n", i)
		sum := sha1.Sum([]byte(fmt.Sprintf("blob %d\x00%s", len(body), body)))
		h := hex.EncodeToString(sum[:])
		if prev, ok := seen[h[:4]]; ok && prev != body {
			for _, b := range []string{prev, body} {
				cmd := exec.Command("git", "hash-object", "-w", "--stdin")
				cmd.Dir = root
				cmd.Stdin = strings.NewReader(b)
				if _, err := cmd.Output(); err != nil {
					t.Fatalf("落歧义对象失败：%v", err)
				}
			}
			return h[:4]
		}
		seen[h[:4]] = body
	}
	t.Fatal("撞不出 4 位前缀（夹具失灵）")
	return ""
}

// TestAsp_SelfRefNoEmbedHit —— 自指：本件与测试件落在自门扫描面（core/**/*.go）内 ⇒
// 全文**零物理行**可匹配自门嵌入口径（命中数 0）⇒ 自门现读本件不新增 embed 资产。
func TestAsp_SelfRefNoEmbedHit(t *testing.T) {
	for _, f := range []string{"check_artifact_source_parity.go", "check_artifact_source_parity_test.go"} {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("读本件失败（测试须在 core/cmd/zerg 下跑）：%v", err)
		}
		hits := 0
		for _, line := range aspIterLines(string(data)) {
			if aspEmbedRE.MatchString(line) {
				hits++
			}
		}
		if hits != 0 {
			t.Fatalf("%s 有 %d 行匹配自门嵌入口径 ⇒ 会让自门凭空多出 embed 资产（自指形态①）", f, hits)
		}
	}
}
