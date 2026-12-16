// check_manifest_freshness_profile_test.go —— Go 真搬的**成对负控**定向单测（M2 批 · 甲案 C 类）。
//
// ✗ 禁恒绿：本件同时钉「必然判绿」「必然判红」「不给结论（rc=2）」三态，
// 任一态被写死（例如把 rc 恒置 0 或恒置 1）都必有断言失败。
// 用例名：TestCheckManifestFreshnessProfileGatePort（定向：go test -run TestCheckManifestFreshnessProfileGatePort）。
//
// 夹具策略：需要真仓的用例只在本测试的 t.TempDir()（**仓外**）里 `git init` + `commit`；
// ✗ 不碰真仓、✗ 不 git add/commit 到真仓、✗ 不写任何真实状态目录。
package main

import (
	"bytes"
	"crypto/sha1"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// mfpTestInitWD —— 包初始化时的 cwd（= 被测包目录 · 早于任何 `t.Chdir`）。
// ★ 本件用例会 `t.Chdir(夹具根)` 让入口自根推导落在夹具上 ⇒ 仓根上溯**不得**随 Chdir 漂
// （否则第二次 `mfpTestFixture` 从夹具上溯、找不到同族标记 ⇒ 假红）。故上溯起点钉在包初始化 cwd。
var mfpTestInitWD, _ = os.Getwd()

// mfpTestRepoRoot —— 由**包初始化 cwd** 上溯找同族 py 原件所在仓根（与入口缺省推导同一枚标记）。
// ★ 退役稳态（B轨 · 2026-10-07）：认「自指 py **或** `cmfRootMarkerRel`（退役稳态标记）」⇒
// 自指 py 退役后仍能定位真仓根（与 `cmfTestRepoRoot` 同口径 · 复用同一枚标记，✗ 不新造第二套）。
func mfpTestRepoRoot(t *testing.T) string {
	t.Helper()
	d := mfpTestInitWD
	if d == "" {
		var err error
		if d, err = os.Getwd(); err != nil {
			t.Fatal(err)
		}
	}
	cur := d
	for i := 0; i < 32; i++ {
		if mfpFileExists(filepath.Join(cur, mfpSelfRel)) || mfpFileExists(filepath.Join(cur, cmfRootMarkerRel)) {
			return cur
		}
		p := filepath.Dir(cur)
		if p == cur {
			break
		}
		cur = p
	}
	t.Fatalf("找不到同族标记所在仓根（由 %s 上溯）", d)
	return ""
}

// mfpTestFixture —— 在 t.TempDir() 下落一份真仓（仓外 git init），并返回 (repoRoot, manifestDir)。
// withNeighbor=false ⇒ 把邻件真源从夹具的 scripts/gates/ 里挪走（用来钉「真源不在场」那一支）。
func mfpTestFixture(t *testing.T, withNeighbor bool) (string, string) {
	t.Helper()
	src := mfpTestRepoRoot(t)
	root := t.TempDir()
	g := filepath.Join(root, "scripts", "gates")
	if err := os.MkdirAll(g, 0o755); err != nil {
		t.Fatal(err)
	}
	// 退役稳态标记 `precommit-gates.sh`（仓根上溯用）＋ 保证夹具非空（夹具 `git commit` 需有件）。
	if err := os.WriteFile(filepath.Join(g, "precommit-gates.sh"), []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 自指 py（本件被判件 · `check-manifest-freshness-profile.py`）退役：Go 半在进程内自证 ⇒
	// 夹具不拷它即可（入口根推导由 cwd 回落夹具根 · `mfpResolveRoot`）。
	if b, err := os.ReadFile(filepath.Join(src, "scripts", "gates", "check-manifest-freshness-profile.py")); err == nil {
		if err := os.WriteFile(filepath.Join(g, "check-manifest-freshness-profile.py"), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if withNeighbor {
		// ★ 内化金标哨兵（DEV-2143 同口径 · 甲类同族三处之一）：邻件真源 `check-manifest-freshness.py`
		// 已退场（2026-10-07 M2 退役批）⇒ 旧哨兵「真源 py 缺席 ∧ Go 半在盘 ⇒ t.Skipf」恒真（整测零断言）。
		// 改锚其 **Go 半** `core/cmd/zerg/check_manifest_freshness.go`（本门已在进程内重建其 diagnose()）；
		// 找不到 = 真仓结构被破 ⇒ **fail-closed**（✗ 不留 Skip）。夹具落 Go 半 ⇒ 入口 `mfpNeighborRetired`
		// 判「已退役」⇒ neiPresent=true ⇒ 判据照常出结论。
		b, err := os.ReadFile(filepath.Join(src, "core", "cmd", "zerg", "check_manifest_freshness.go"))
		if err != nil {
			t.Fatalf("邻件真源 Go 半不在盘 ⇒ fail-closed：%v（✗ 不留 Skip）", err)
		}
		gd := filepath.Join(root, "core", "cmd", "zerg")
		if err := os.MkdirAll(gd, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(gd, "check_manifest_freshness.go"), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	env := append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	for _, args := range [][]string{
		{"init", "-q"},
		{"add", "-A"},
		{"commit", "-q", "-m", "seed"},
	} {
		c := exec.Command("git", args...)
		c.Dir = root
		c.Env = env
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("夹具 git %v 失败：%v\n%s", args, err, out)
		}
	}
	mfDir := filepath.Join(root, "mf")
	if err := os.MkdirAll(mfDir, 0o755); err != nil {
		t.Fatal(err)
	}
	return root, mfDir
}

func mfpTestWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// mfpTestRun —— 真调入口，返回 (rc, stdout, stderr)。
func mfpTestRun(argv []string) (int, string, string) {
	var so, se bytes.Buffer
	rc := checkManifestFreshnessProfileGateMain(&so, &se, argv)
	return rc, so.String(), se.String()
}

func TestCheckManifestFreshnessProfileGatePort(t *testing.T) {
	repo, mfDir := mfpTestFixture(t, true)
	t.Chdir(repo) // 让入口的自根推导落在夹具上（同 py 的 HERE 面）

	// 夹具清单：source_sha 与夹具 HEAD 对齐 ⇒ 两条判据都「成立」。
	head := mfpGitTolerant(repo, []string{"rev-parse", "HEAD"})
	if head == "" {
		t.Fatal("夹具 HEAD 取不到")
	}
	fresh := filepath.Join(mfDir, "fresh.json")
	mfpTestWrite(t, fresh, `{"commit":"`+head+`","source_sha":"`+head+`","dirty":false,"generated_at":"`+mfpFreshStamp()+`"}`)
	mismatch := filepath.Join(mfDir, "mismatch.json")
	mfpTestWrite(t, mismatch, `{"commit":"`+head+`","source_sha":"ffffffffffff","dirty":false}`)
	dirty := filepath.Join(mfDir, "dirty.json")
	mfpTestWrite(t, dirty, `{"commit":"`+head+`","source_sha":"`+head+`","dirty":true}`)
	bad := filepath.Join(mfDir, "bad.json")
	mfpTestWrite(t, bad, "{not json")

	// ① 必然判绿：dev 档 + 新鲜清单（两条判据皆「成立」）⇒ rc=0。
	rc, out, _ := mfpTestRun([]string{"--profile", "dev", "--manifest", fresh, "--repo", "", "--release-head", head})
	if rc != 0 {
		t.Fatalf("① dev+新鲜 应 rc=0，实得 rc=%d\n%s", rc, out)
	}
	if !strings.Contains(out, "成立") || !strings.Contains(out, "rc=0") {
		t.Fatalf("① 判定行不对：\n%s", out)
	}

	// ② 必然判红：public 档 + source_sha 不符 ⇒ rc=1（且必须点明「不是 stale 告警，是红」）。
	rc, out, _ = mfpTestRun([]string{"--profile", "public", "--manifest", mismatch, "--repo", "", "--release-head", head})
	if rc != 1 {
		t.Fatalf("② public+不符 应 rc=1，实得 rc=%d\n%s", rc, out)
	}
	if !strings.Contains(out, "**阻断**") || !strings.Contains(out, "用 A 打包、声称是 B") {
		t.Fatalf("② 阻断判定行不对：\n%s", out)
	}

	// ③ 同一条命中在 dev 档只告警 ⇒ rc=0（档位真的改退码，不是写死）。
	rc, out, _ = mfpTestRun([]string{"--profile", "dev", "--manifest", mismatch, "--repo", "", "--release-head", head})
	if rc != 0 {
		t.Fatalf("③ dev+不符 应 rc=0（只告警），实得 rc=%d\n%s", rc, out)
	}
	if !strings.Contains(out, "**只告警**") {
		t.Fatalf("③ 告警判定行不对：\n%s", out)
	}

	// ④ public + dirty=true ⇒ 命中 J2 ⇒ rc=1（第二条判据也真的参与退码）。
	rc, out, _ = mfpTestRun([]string{"--profile", "public", "--manifest", dirty, "--repo", "", "--release-head", head})
	if rc != 1 {
		t.Fatalf("④ public+dirty 应 rc=1，实得 rc=%d\n%s", rc, out)
	}

	// ⑤ 不给结论：清单件读不到 ⇒ rc=2（且必须自陈「不给结论」）。
	rc, out, _ = mfpTestRun([]string{"--profile", "dev", "--manifest", filepath.Join(mfDir, "nope.json")})
	if rc != 2 {
		t.Fatalf("⑤ 缺件 应 rc=2，实得 rc=%d\n%s", rc, out)
	}
	if !strings.Contains(out, "缺件") || !strings.Contains(out, "不许静默放绿") {
		t.Fatalf("⑤ 缺件文案不对：\n%s", out)
	}

	// ⑥ 不给结论：JSON 坏 ⇒ rc=2。
	rc, out, _ = mfpTestRun([]string{"--profile", "dev", "--manifest", bad})
	if rc != 2 {
		t.Fatalf("⑥ JSON 坏 应 rc=2，实得 rc=%d\n%s", rc, out)
	}
	if !strings.Contains(out, "JSON 解析失败") {
		t.Fatalf("⑥ JSON 坏文案不对：\n%s", out)
	}

	// ⑦ 不给结论：给的仓与 --release-head 都取不到 ⇒ rc=2（「都取不到」才退 2）。
	rc, out, _ = mfpTestRun([]string{"--profile", "dev", "--manifest", fresh, "--repo", "", "--release-head", ""})
	if rc != 2 {
		t.Fatalf("⑦ 取不到 HEAD 应 rc=2，实得 rc=%d\n%s", rc, out)
	}
	if !strings.Contains(out, "取不到发布提交 HEAD") {
		t.Fatalf("⑦ 取不到文案不对：\n%s", out)
	}

	// ⑧ 只给 --release-head（仓取不到）⇒ 不算「都取不到」⇒ 照走判据 rc=0。
	rc, out, _ = mfpTestRun([]string{"--profile", "dev", "--manifest", fresh, "--repo", "", "--release-head", head})
	if rc != 0 {
		t.Fatalf("⑧ 显式 release-head 应 rc=0，实得 rc=%d\n%s", rc, out)
	}

	// ⑨ Q-176：--json 里有不认的字段名 ⇒ rc=2 ＋ 印可选字段表（stdout 为空）。
	rc, out, se := mfpTestRun([]string{"--profile", "dev", "--manifest", fresh, "--json", "hits,warnings"})
	if rc != 2 {
		t.Fatalf("⑨ 不认字段 应 rc=2，实得 rc=%d\nstdout=%s", rc, out)
	}
	if out != "" || !strings.Contains(se, "不认的字段名") || !strings.Contains(se, "可选字段表") {
		t.Fatalf("⑨ Q-176 面不对：stdout=%q stderr=%q", out, se)
	}

	// ⑩ 合法字段照旧走命中面：--json profile,rc ⇒ 出 JSON 行且 rc 照判。
	rc, out, _ = mfpTestRun([]string{"--profile", "public", "--manifest", fresh, "--repo", "", "--release-head", head, "--json", "profile,rc"})
	if rc != 0 {
		t.Fatalf("⑩ public+新鲜 应 rc=0，实得 rc=%d\n%s", rc, out)
	}
	if !strings.Contains(out, `{"profile": "public", "rc": 0}`) {
		t.Fatalf("⑩ JSON 行不对：\n%s", out)
	}

	// ⑪ --now 注入旋钮确定化：同一 --now 两次逐字节相同（且与不给 --now 同构）。
	old := filepath.Join(mfDir, "old.json")
	mfpTestWrite(t, old, `{"commit":"x","source_sha":"x","dirty":false,"generated_at":"2020-01-01T00:00:00Z"}`)
	a := []string{"--profile", "dev", "--manifest", old, "--repo", "", "--release-head", "x", "--max-age-hours", "1", "--now", "2026-10-01T00:00:00Z"}
	rcA, outA, _ := mfpTestRun(a)
	_, outB, _ := mfpTestRun(a)
	if outA != outB {
		t.Fatalf("⑪ --now 未确定化：两次输出不同\n%s\n---\n%s", outA, outB)
	}
	if rcA != 0 || !strings.Contains(outA, "> 上限 1h") || !strings.Contains(outA, "清单过旧") {
		t.Fatalf("⑪ --now 注入后的过龄判词不对（rc=%d）：\n%s", rcA, outA)
	}

	// ⑫ 真源不在场 ⇒ stale 面照实报「取不到」，不自己编一份（rc 仍由两条判据定）。
	repo2, mfDir2 := mfpTestFixture(t, false)
	t.Chdir(repo2)
	head2 := mfpGitTolerant(repo2, []string{"rev-parse", "HEAD"})
	fresh2 := filepath.Join(mfDir2, "fresh.json")
	mfpTestWrite(t, fresh2, `{"commit":"`+head2+`","source_sha":"`+head2+`","dirty":false}`)
	rc, out, _ = mfpTestRun([]string{"--profile", "dev", "--manifest", fresh2, "--repo", "", "--release-head", head2})
	if rc != 0 {
		t.Fatalf("⑫ 真源不在场应仍判绿 rc=0，实得 rc=%d\n%s", rc, out)
	}
	if !strings.Contains(out, "取不到") {
		t.Fatalf("⑫ 真源不在场文案不对：\n%s", out)
	}

	// ⑬ --list-rules 走静态表，rc=0 且不含判定面（防把静态面写成判据面）。
	rc, out, _ = mfpTestRun([]string{"--list-rules"})
	if rc != 0 || !strings.Contains(out, "R-23") {
		t.Fatalf("⑬ --list-rules 不对（rc=%d）：\n%s", rc, out)
	}
}

// mfpRetiredFixture —— 造一枚「邻件已退役」的仓外夹具：本件 py 在盘（自根推导用）＋ 邻件 Go 半在盘，
// 邻件 py **缺席**。☆ 真仓不受影响（全在 t.TempDir()）。
func mfpRetiredFixture(t *testing.T, withGoHalf bool) string {
	t.Helper()
	root := t.TempDir()
	g := filepath.Join(root, "scripts", "gates")
	if err := os.MkdirAll(g, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(g, "check-manifest-freshness-profile.py"), []byte("# stub\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if withGoHalf {
		gh := filepath.Join(root, "core", "cmd", "zerg")
		if err := os.MkdirAll(gh, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(gh, "check_manifest_freshness.go"), []byte("package main\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	env := append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"commit", "-q", "-m", "seed"}} {
		c := exec.Command("git", args...)
		c.Dir = root
		c.Env = env
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("夹具 git %v 失败：%v\n%s", args, err, out)
		}
	}
	return root
}

// TestCheckManifestFreshnessProfileRetired —— 退役容忍（B轨 · 2026-10-07 · 类①）：邻件
// `check-manifest-freshness.py` 退役（py 缺席 · 其 Go 半在盘）⇒ 本件视同「单一口径可得」
// ⇒ 判据照常出结论（✗ 不得 rc=2 fail-closed）；真消失（无 Go 半）⇒ 仍 fail-closed（⑫ 格不破）。
//
// ★ 哑化负控：抽掉 `mfpNeighborRetired`（恒 false）⇒ 本用例退役两格必 FAIL 带行号。
func TestCheckManifestFreshnessProfileRetired(t *testing.T) {
	// ① 退役态：邻件 py 缺席 + Go 半在盘 ⇒ 缺省档（不给 --release-head，靠仓 HEAD）照常出结论。
	root := mfpRetiredFixture(t, true)
	t.Chdir(root)
	head := mfpGitTolerant(root, []string{"rev-parse", "HEAD"})
	fresh := filepath.Join(root, "fresh.json")
	mfpTestWrite(t, fresh, `{"commit":"`+head+`","source_sha":"`+head+`","dirty":false,"generated_at":"`+mfpFreshStamp()+`"}`)
	rc, out, _ := mfpTestRun([]string{"--profile", "dev", "--manifest", fresh})
	if rc == 2 {
		t.Fatalf("退役态 fail-closed（rc=2）—— 邻件退役不得让判据判不出：\n%s", out)
	}
	if strings.Contains(out, "真源不在场") {
		t.Fatalf("退役态仍报「真源不在场」（未走退役容忍分支）：\n%s", out)
	}
	// ①′ 自检也不得因邻件退役而不过（门 all.sh 会逐门跑自检档）。
	rcST, outST, _ := mfpTestRun([]string{"--self-test"})
	if rcST != 0 {
		t.Fatalf("退役态 --self-test 应 rc=0（真源由 Go 半承载），实得 rc=%d：\n%s", rcST, outST)
	}

	// ② 真消失（邻件 py 缺席 **且** 无 Go 半）⇒ 未退役 ⇒ 旧 fail-closed 语义必须保留（仅 --release-head 缺时退 2）。
	root2 := mfpRetiredFixture(t, false)
	t.Chdir(root2)
	head2 := mfpGitTolerant(root2, []string{"rev-parse", "HEAD"})
	fresh2 := filepath.Join(root2, "fresh.json")
	mfpTestWrite(t, fresh2, `{"commit":"`+head2+`","source_sha":"`+head2+`","dirty":false}`)
	rc2, out2, _ := mfpTestRun([]string{"--profile", "dev", "--manifest", fresh2})
	if !strings.Contains(out2, "取不到") {
		t.Fatalf("真消失（无 Go 半）应仍报「取不到」（⑫ 格语义被误改）：\n%s", out2)
	}
	if rc2 != 2 {
		t.Fatalf("真消失（无 Go 半）应仍 fail-closed rc=2（取不到发布提交 HEAD），实得 rc=%d", rc2)
	}
}

// ── 内化金标（DEV-2143 同口径）：旧 py 对拍退场 ⇒ 逐格金标收 Go 常量 · 两态自证（✗ 不 Skip）─────
//
// 为什么这么测（与 `check_manifest_freshness_test.go` 的 `TestCheckManifestFreshnessGoldenInternalized`
// / `...GoldenTwoStates` 同族）：本件旧「py 真身 ⟷ Go 真搬」对拍源 `scripts/gates/check-manifest-freshness-profile.py`
// 已退场（2026-10-07 M2 退役批）⇒ 对拍源消失、断言恒 Skip（假绿、零保护）。按 DEV-2143 先例把金标真源
// **收回 Go 半现役行为本身**：
//
//	★ 金标计算式（✗ 不臆造 · 由「Go 半现役行为」现算再冻）：逐格「输入（profile + manifest + argv）
//	  ⇒ (rc, stdout 关键行)」由 `mfpTestRun` 现跑捕获（一次性现算、只读夹具、✗ 不落仓），冻成 `want`；
//	  **本机时点类量**比对前归一化（✗ 不冻结）：发布头前 12 位 `mfpCut(head,12)` ⇒ `<HEAD12>`。
//
// 两态（✗ 不许 Skip）：A 态 = 夹具邻件**Go 半**在盘（真仓现态 · 退役 py 不在盘）；B 态 = 合成「旧态」
// 夹具（把退役邻件 py `scripts/gates/check-manifest-freshness.py` 以**打标桩**放回）⇒ 本门**不读邻件 py
// 正文**（`mfpDiagnose` 已在进程内重建）⇒ 两态对同一套金标**逐字同命中**（证 py 在/不在盘都不改判据结论）。
//
// ★ 哑化负控（"牙" · 见交付读数）：抽掉 `mfpNeighborRetired`（恒 false）⇒ `TestCheckManifestFreshnessProfileRetired`
//   退役两格必 FAIL 且带行号（✗ 不真改仓内源）。

// mfpGoldenNorm —— 归一本机时点类量（夹具根 / 发布头前 12 位）⇒ 金标跨机跨提交可复现。
func mfpGoldenNorm(s, head, root string) string {
	if root != "" {
		s = strings.ReplaceAll(s, root, "<FX>")
	}
	if h12 := mfpCut(head, 12); h12 != "" {
		s = strings.ReplaceAll(s, h12, "<HEAD12>")
	}
	return s
}

// mfpRunGolden —— 金标自证：dev+fresh 现跑本入口 · 归一（现算自证 · ✗ 手写）⇒ 返回 (rc, 归一化 stdout)。
// withStubNeighbor=true ⇒ 合成「旧态」：把退役邻件 py 以**打标桩**放回（本门不读其正文）。
func mfpRunGolden(t *testing.T, withStubNeighbor bool) (int, string) {
	t.Helper()
	repo, mfDir := mfpTestFixture(t, true)
	t.Chdir(repo)
	if withStubNeighbor {
		if err := os.WriteFile(filepath.Join(repo, "scripts", "gates", "check-manifest-freshness.py"),
			[]byte("# stub：造「旧态」——退役邻件 py 在位（本门不读其正文）\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	head := mfpGitTolerant(repo, []string{"rev-parse", "HEAD"})
	if head == "" {
		t.Fatal("夹具 HEAD 取不到")
	}
	fresh := filepath.Join(mfDir, "fresh.json")
	mfpTestWrite(t, fresh, `{"commit":"`+head+`","source_sha":"`+head+`","dirty":false,"generated_at":"`+mfpFreshStamp()+`"}`)
	rc, out, _ := mfpTestRun([]string{"--profile", "dev", "--manifest", fresh, "--repo", "", "--release-head", head})
	return rc, mfpGoldenNorm(out, head, repo)
}

// TestCheckManifestFreshnessProfileGoldenInternalized —— 内化金标自证（A 态：真仓 · 退役 py 不在盘）。
// 旧 py 对拍（恒 Skip、零保护）已删；本用例✗ 不 Skip、逐行真断言（✗ 不放宽为「只判非空」）。
func TestCheckManifestFreshnessProfileGoldenInternalized(t *testing.T) {
	rc, out := mfpRunGolden(t, false)
	if rc != 0 {
		t.Fatalf("金标 rc=%d（冻值 0）\n%s", rc, out)
	}
	want := []string{
		"── 清单新鲜度分档（R-23）· 档=dev（开发机）──",
		"发布提交 HEAD：<HEAD12>（显式给出 --release-head）",
		"判定：**只告警**（rc 不拦，命中不红）",
		"   [J1] 成立 —— source_sha 等于发布提交 HEAD：source_sha=<HEAD12> == 发布提交 HEAD=<HEAD12>",
		"   [J2] 成立 —— dirty == false：dirty=false（出清单时工作树干净）",
		"── 三条 stale 判据（现调 check-manifest-freshness.py 的 diagnose() · 单一口径 · 语义一字未改）──",
		"   无（清单新鲜）",
		"⇒ 档=dev · 判据 2 条（命中 0）· rc=0",
	}
	for _, w := range want {
		if !strings.Contains(out, w+"\n") {
			t.Errorf("金标行缺失：%q\n--- 实得 ---\n%s", w, out)
		}
	}
}

// TestCheckManifestFreshnessProfileGoldenTwoStates —— 两态逐字同：A 态 = 夹具邻件 Go 半在盘（真仓现态 ·
// 退役 py 不在盘）；B 态 = 合成「旧态」夹具（退役邻件 py 以打标桩放回）⇒ 两态对同一套金标逐字同命中
// （✗ 不 Skip · ✗ 不放宽为「只判非空」）。
func TestCheckManifestFreshnessProfileGoldenTwoStates(t *testing.T) {
	rcA, outA := mfpRunGolden(t, false)

	// B 态：另起一枚合成「旧态」夹具（退役邻件 py 以打标桩放回）。本门不读其正文 ⇒ 输出必须逐字同。
	rcB, outB := mfpRunGolden(t, true)

	if rcA != rcB {
		t.Fatalf("两态 rc 不同：A=%d B=%d", rcA, rcB)
	}
	if outA != outB {
		t.Fatalf("两态逐字不同（py 在/不在盘不得改判据结论）：\n--- A ---\n%s\n--- B ---\n%s", outA, outB)
	}
}

// mfpFreshStamp —— 夹具用的「新鲜」时间戳（缺口 GAP-20260926-18 实施中现读到的**时间炸弹**：
// 原夹具把 generated_at 写死成 2026-09-23T00:00:00Z，而 stale 线的上限是 **720h** ⇒
// 2026-10-23 之后这条用例**必然变红**（实测 725.6h > 720h），与代码对不对无关。
// 治：取「当前时刻 - 1h」，永远在 720h 之内；判据本身（新鲜/过旧）一字未改。
func mfpFreshStamp() string {
	return time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
}

// ── 身份格对拍（2026-10-29 · 本件两处身份比较 ⟷ 闸⑥ `mfCommitBase` ＋ `mfSameCommit` 同一口径）──
//
// 改前两处：① J1（原 `:310`）前缀已判红，但**无剥 `+<后缀>` · 无唯一化** ⇒ 短 sha 撞前缀即假红；
// ② `diagnose`（原 `:467`）与门㉕ 改前**逐字同形**（纯串相等）⇒ `short+dirty` 与本笔 40 位全串
// 结构上永不等 ⇒ 假红。
// 现口径 = 同包复用闸⑥（✗ 不写第二份）：`mfCommitBase` 剥第一个 `+` 及其后 ⇒ `mfSameCommit` 在
// **被测清单对应的那个仓**（`--repo`；✗ cwd）里把两侧唯一化成 40 位全串 ⇒ 逐字全等；
// 仓面取不到 ⇒ 「不可判」（fail-closed · ✗ 回退成串相等 · ✗ 前缀当相等）。
//
// 本用例逐组对拍：`mfpSameCommitVerdict`（本件入口）与 `mfSameCommit`（闸⑥ 本体）**必须同结果**，
// 并把两个落点钉住 —— J1 ∈ {成立 · 命中 · 不给结论}，`diagnose` ∈ {不告警 · 不一致 · 不可判}。
// 夹具全在 t.TempDir()（仓外真 `git init` ＋ 真提交）；歧义／前缀相撞由两笔**真提交**现造
// （40 位全串前 4 位相同 ⇒ git 自己报「短对象 ID 存在歧义」）。✗ 不 git add/commit 到真仓。
func TestCheckManifestFreshnessProfileSameCommitParity(t *testing.T) {
	root := t.TempDir()
	mfpTestGit(t, root, "init", "-q")
	for i, body := range []string{"one\n", "two\n"} {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("f%d.txt", i)), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		mfpTestGit(t, root, "add", "-A")
		mfpTestGit(t, root, "commit", "-q", "-m", fmt.Sprintf("c%d", i+1))
	}
	c1 := mfpGitTolerant(root, []string{"rev-parse", "HEAD~1"})
	c2 := mfpGitTolerant(root, []string{"rev-parse", "HEAD"})
	if len(c1) != 40 || len(c2) != 40 || c1 == c2 {
		t.Fatalf("夹具提交取不到：c1=%q c2=%q", c1, c2)
	}
	x1, x2, amb := mfpTestCommitsSharingPrefix(t, root, c1)

	// flip —— 基串换一位（负控：必须红且点名）。换末位 ⇒ 仍是 hex 形，但已不是那一笔。
	flip := func(s string) string {
		b := []byte(s)
		if b[len(b)-1] == 'a' {
			b[len(b)-1] = 'b'
		} else {
			b[len(b)-1] = 'a'
		}
		return string(b)
	}

	cases := []struct {
		name   string
		commit string // 清单 `commit` 字段原文（可带 `+<后缀>`）
		src    string // `source_sha`（J1 的另一侧 = 发布提交 HEAD；diagnose 的另一侧 = 真实来源）
		want   string // "same" / "diff"
	}{
		{"① 全串相同", c1, c1, "same"},
		{"② 后缀不同（+dirty）", mfpCut(c1, 12) + "+dirty", c1, "same"},
		{"③ 后缀不同（+dirty+extra）", mfpCut(c1, 12) + "+dirty+extra", c1, "same"},
		{"④ 短 sha（唯一前缀）⟷ 40 位全串", mfpCut(c1, 12), c1, "same"},
		{"⑤ 歧义短 sha（前 4 位撞两笔 ⇒ 是本笔前缀却不唯一）", amb, x1, "diff"},
		{"⑥ 不存在（仓里查无此笔）", "deadbeefdeadbeef", c1, "diff"},
		{"⑦ 前缀相撞但不同笔（两笔前 4 位同）", x1, x2, "diff"},
		{"⑧ 负控 · 基串换一位", flip(mfpCut(c1, 12)), c1, "diff"},
	}
	for _, c := range cases {
		base := mfCommitBase(c.commit)
		gotSame, decidable := mfpSameCommitVerdict(root, base, c.src)
		refSame := mfSameCommit(root, base, c.src)
		if gotSame != refSame {
			t.Errorf("%s：与闸⑥ `mfSameCommit` **结论不同**（本件=%v 闸⑥=%v · base=%s src=%s）",
				c.name, gotSame, refSame, base, c.src)
		}
		if !decidable {
			t.Errorf("%s：本仓 git 面可判，却给出「判不了」", c.name)
		}
		wantSame := c.want == "same"
		if gotSame != wantSame {
			t.Errorf("%s：期望 same=%v，实得 same=%v（base=%s src=%s）", c.name, wantSame, gotSame, base, c.src)
		}

		// J1 落点：same ⇒ hit=false（成立）· diff ⇒ hit=true（命中）；本轮全部可判 ⇒ 不许 nil。
		hits, err := mfpJudge(map[string]any{"source_sha": c.src, "dirty": false}, root, c.commit)
		if err != nil {
			t.Fatalf("%s：J1 入口报错：%v", c.name, err)
		}
		if len(hits) != 2 || hits[0].id != mfpJ1 {
			t.Fatalf("%s：J1 判据条数/顺序不对：%+v", c.name, hits)
		}
		j1 := hits[0]
		if j1.hit == nil {
			t.Fatalf("%s：本仓可判，J1 却「不给结论」：%s", c.name, j1.note)
		}
		if *j1.hit == wantSame {
			t.Errorf("%s：J1 落点错 —— same=%v 时应 hit=%v，实得 hit=%v（note=%s）",
				c.name, wantSame, !wantSame, *j1.hit, j1.note)
		}
		if wantSame && !strings.Contains(j1.note, "==") && !strings.Contains(j1.note, "同一笔") {
			t.Errorf("%s：J1 成立文案没交代判据（逐字全串 == ／唯一化后同一笔）：%s", c.name, j1.note)
		}
		if !wantSame && !strings.Contains(j1.note, "≠") {
			t.Errorf("%s：J1 命中未点名两侧差异：%s", c.name, j1.note)
		}

		// diagnose 落点：same ⇒ 无身份告警 · diff ⇒ 告警且明说「不一致」（✗ 不许是「不可判」蒙混）。
		warns, derr := mfpDiagnose(map[string]any{"commit": c.commit, "source_sha": c.src,
			"dirty": false, "generated_at": mfpFreshStamp()}, root, 720, time.Now().UTC())
		if derr != nil {
			t.Fatalf("%s：diagnose 报错：%v", c.name, derr)
		}
		identityWarn := ""
		for _, w := range warns {
			if strings.Contains(w, "声明身份") {
				identityWarn = w
			}
		}
		if wantSame && identityWarn != "" {
			t.Errorf("%s：同笔却落了身份告警（假红）：%s", c.name, identityWarn)
		}
		if !wantSame && identityWarn == "" {
			t.Errorf("%s：不同笔却没落身份告警（假绿）：warns=%v", c.name, warns)
		}
		if !wantSame && !strings.Contains(identityWarn, "不一致") {
			t.Errorf("%s：告警没点名「不一致」：%s", c.name, identityWarn)
		}
	}

	// ── 端到端（真入口 · `--repo` = 夹具仓）：同笔绿 ／ 基串换一位必红点名 ／ 仓面取不到 ⇒ rc=2 ──
	mfDir := filepath.Join(root, "mf")
	if err := os.MkdirAll(mfDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeMf := func(name, commit, src string) string {
		p := filepath.Join(mfDir, name)
		mfpTestWrite(t, p, fmt.Sprintf(`{"commit":%q,"source_sha":%q,"dirty":false,"generated_at":%q}`,
			commit, src, mfpFreshStamp()))
		return p
	}
	good := writeMf("good.json", mfpCut(c1, 12)+"+dirty+extra", c1)
	rc, out, _ := mfpTestRun([]string{"--profile", "public", "--manifest", good, "--repo", root, "--release-head", c1})
	if rc != 0 {
		t.Fatalf("端到端 · 短 sha ＋ `+dirty+extra` ⟷ 本笔全串 应绿（rc=0），实得 rc=%d\n%s", rc, out)
	}
	if strings.Contains(out, "不一致") || strings.Contains(out, "不可判") {
		t.Fatalf("端到端 · 同笔却落身份告警（假红）：\n%s", out)
	}

	// 负控（J1 面）：`source_sha` 基串换一位 ⇒ J1 必红且**点名**换位后的串（✗ 前缀/近似放过）
	badSrc := flip(c1)
	bad := writeMf("bad.json", mfpCut(c1, 12)+"+dirty", badSrc)
	rc, out, _ = mfpTestRun([]string{"--profile", "public", "--manifest", bad, "--repo", root, "--release-head", c1})
	if rc != 1 || !strings.Contains(out, "≠ 发布提交 HEAD=") {
		t.Fatalf("端到端 · 基串换一位必须红且点名，实得 rc=%d\n%s", rc, out)
	}
	if !strings.Contains(out, badSrc) {
		t.Fatalf("端到端 · 红判词没点名换位后的基串 %s：\n%s", badSrc, out)
	}

	// 精度面：`commit` 换一位**不动** J1（J1 只比 `source_sha ⟷ 发布提交 HEAD`）；身份面另由
	// `diagnose`（= 三条 stale 判据）判 —— 见上表 ⑧ 的 diagnose 断言。这里只钉 J1 不被带红。
	commitFlip := writeMf("commitflip.json", flip(mfpCut(c1, 12))+"+dirty", c1)
	rc, out, _ = mfpTestRun([]string{"--profile", "public", "--manifest", commitFlip, "--repo", root, "--release-head", c1})
	if rc != 0 || !strings.Contains(out, "[J1] 成立") {
		t.Fatalf("端到端 · `commit` 换一位不该把 J1 带红（字段语义不同），实得 rc=%d\n%s", rc, out)
	}

	// 仓面取不到（`--repo ""`）＋ 短 sha 撞前缀 ⇒ J1「不给结论」（rc=2）· ✗ 回退成串相等（✗ 也不许假绿）
	ambMf := writeMf("amb.json", mfpCut(c1, 12)+"+dirty", mfpCut(c1, 12))
	rc, out, _ = mfpTestRun([]string{"--profile", "public", "--manifest", ambMf, "--repo", "", "--release-head", c1})
	if rc != 2 || !strings.Contains(out, "判不了同笔") {
		t.Fatalf("端到端 · 仓面取不到 ＋ 短前缀 应 rc=2 且点名「判不了同笔」，实得 rc=%d\n%s", rc, out)
	}
	if strings.Contains(out, "== 发布提交 HEAD=") {
		t.Fatalf("端到端 · 仓面取不到时不许拿串/前缀当「相等」：\n%s", out)
	}
}

// mfpTestGit —— 夹具里跑 git（带固定作者/提交者，✗ 不依赖本机 identity）。
func mfpTestGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("夹具 git %v 失败：%v\n%s", args, err, errb.String())
	}
	return strings.TrimSpace(out.String())
}

// mfpTestGitIn —— 同上，但把 stdin 喂给 git（造提交对象用）。
func mfpTestGitIn(t *testing.T, dir, stdin string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(stdin)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("夹具 git %v 失败：%v\n%s", args, err, errb.String())
	}
	return strings.TrimSpace(out.String())
}

// mfpTestCommitsSharingPrefix —— 造两笔**真提交**，其 40 位全串前 4 位相同 ⇒ 返回 (x1, x2, 该 4 位前缀)。
//
// 为什么这么造：`git rev-parse --verify <4 位>^{commit}` 在仓里有两笔同前缀提交时**报歧义**
// （rc≠0）⇒ 闸⑥ `mfResolveCommit` 解析不出 ⇒ `mfSameCommit` 判「不同笔」= fail-closed。这正是
// 「歧义」与「前缀相撞但不同笔」两格要钉的真相：前缀撞了**不等于**同一笔。
// 做法：在 Go 里按 git 的 commit 对象字节（`commit <len>\0…`）直接算 sha1 找碰撞（✗ 起几百次子进程），
// 只有撞到的那两枚才落盘（`git hash-object -t commit -w --stdin`）⇒ 两笔都是仓里的真提交。
func mfpTestCommitsSharingPrefix(t *testing.T, root, parent string) (string, string, string) {
	t.Helper()
	tree := mfpGitTolerant(root, []string{"rev-parse", parent + "^{tree}"})
	if tree == "" {
		t.Fatalf("夹具 %s 的 tree 取不到", parent)
	}
	type cand struct{ sha, body string }
	seen := map[string]cand{}
	var pair [2]cand
	found := false
	for i := 0; i < 200000 && !found; i++ {
		body := fmt.Sprintf("tree %s\nparent %s\nauthor mfp <mfp@t> 1700000000 +0000\n"+
			"committer mfp <mfp@t> 1700000000 +0000\n\nmfp-ambig-%d\n", tree, parent, i)
		sum := sha1.Sum([]byte(fmt.Sprintf("commit %d\x00%s", len(body), body)))
		sha := fmt.Sprintf("%x", sum)
		key := sha[:4]
		if prev, ok := seen[key]; ok && prev.sha != sha {
			pair = [2]cand{prev, {sha, body}}
			found = true
			break
		}
		seen[key] = cand{sha, body}
	}
	if !found {
		t.Fatal("造不出「同 4 位前缀的两笔提交」⇒ 夹具失败（fail-closed，✗ 跳过）")
	}
	for _, c := range pair {
		got := mfpTestGitIn(t, root, c.body, "hash-object", "-t", "commit", "-w", "--stdin")
		if got != c.sha {
			t.Fatalf("落盘提交 sha 与本地算的不同（%s ≠ %s）⇒ 对象字节口径变了", got, c.sha)
		}
	}
	if typ := mfpGitTolerant(root, []string{"cat-file", "-t", pair[0].sha}); typ != "commit" {
		t.Fatalf("碰撞件不是提交：%q", typ)
	}
	if _, ok := mfResolveCommit(root, pair[0].sha[:4]); ok {
		t.Fatalf("4 位前缀 %q 竟唯一化成功（没造出歧义 ⇒ 该格失去鉴别力）", pair[0].sha[:4])
	}
	return pair[0].sha, pair[1].sha, pair[0].sha[:4]
}
