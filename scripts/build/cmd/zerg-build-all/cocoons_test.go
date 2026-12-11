// cocoons_test.go —— 「茧从 default 摘到显式档」的回归牙（缺口 GAP-20261025-01 · 方案 A）。
//
// 判据（缺一即错）：
//
//	① 瘦身清单必须连 `cocoons` 汇总档一起摘：只摘 path 依赖而留着汇总档时，cargo 逐字报
//	   「feature `cocoons` includes `zerg-roundtable` which is neither a dependency nor another feature」
//	   ⇒ 缺仓瘦身副本整趟编不过（这是「改 default」之后最容易被漏掉的一环）；
//	② 真清单口径：`ui/Cargo.toml` 的 default 为空、茧只在 `cocoons` 档；②的瘦身结果不留任何茧引用；
//	③ 缺仓点名：逐枚列出不在盘的茧（默认档据此出声，--with-cocoons 据此 fail-closed）；
//	④ 旗标面：`--with-cocoons` 进 usage，且与 `--no-ui` / `--public` 互斥（✗ 静默忽略）。
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const slimSample = `[dependencies]
# 虫茧（T8——zerg-cocoon 圆桌派——path 跨仓独立 git）
zerg-roundtable = { path = "../../zerg-cocoon/圆桌派", optional = true }
zerg-cocoon-docs = { path = "../../zerg-cocoon/文档", optional = true }

[features]
default = []
cocoons = ["zerg-roundtable", "zerg-cocoon-docs"]
zerg-roundtable = ["dep:zerg-roundtable"]
zerg-cocoon-docs = ["dep:zerg-cocoon-docs"]
`

func TestUISlimManifest_DropsCocoonsAggregate(t *testing.T) {
	got := uiSlimManifest(slimSample)
	for _, banned := range []string{"path =", "cocoons =", "dep:zerg-roundtable", "dep:zerg-cocoon-docs"} {
		if strings.Contains(got, banned) {
			t.Fatalf("瘦身清单不该残留 %q（留着它 cargo 会报 feature 指向不存在依赖）：\n%s", banned, got)
		}
	}
	if !strings.Contains(got, "default = []") {
		t.Fatalf("瘦身清单应保留空 default：\n%s", got)
	}
}

// TestRealManifest_CocoonsAreOptIn —— 直接读**真**清单：default 空、茧只在 cocoons 档。
func TestRealManifest_CocoonsAreOptIn(t *testing.T) {
	p := filepath.Join("..", "..", "..", "..", "ui", "Cargo.toml")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Skipf("读不到 %s（%v）⇒ 跳过（本用例断言的是仓内真清单）", p, err)
	}
	s := string(b)
	if !strings.Contains(s, "default = []") {
		t.Fatalf("ui/Cargo.toml 的 default 必须为空（茧不进默认档）：找不到 `default = []`")
	}
	if !strings.Contains(s, `cocoons = ["zerg-roundtable", "zerg-cocoon-docs"]`) {
		t.Fatalf("ui/Cargo.toml 必须有显式汇总档 `cocoons = [...]`（否则完整构建没有一键入口）")
	}
	slim := uiSlimManifest(s)
	for _, banned := range []string{"cocoons =", "dep:zerg-roundtable", "dep:zerg-cocoon-docs"} {
		if strings.Contains(slim, banned) {
			t.Fatalf("真清单瘦身后不该残留 %q：\n%s", banned, slim)
		}
	}
}

// TestCocoonSiblingsMissing —— 缺哪枚点名哪枚（不笼统说「缺」）。
func TestCocoonSiblingsMissing(t *testing.T) {
	root := t.TempDir() // 假仓根：<tmp>/Zerg
	if got := cocoonSiblingsMissing(root); len(got) != 2 {
		t.Fatalf("两枚都不在盘时应点名 2 枚：%v", got)
	}
	if cocoonSiblingsPresent(root) {
		t.Fatalf("两枚都不在盘时 Present 应为 false")
	}
	mk := func(rel string) {
		d := filepath.Join(filepath.Dir(root), "zerg-cocoon", rel)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("建目录失败：%v", err)
		}
		if err := os.WriteFile(filepath.Join(d, "Cargo.toml"), []byte("[package]\nname=\"x\"\n"), 0o644); err != nil {
			t.Fatalf("写 manifest 失败：%v", err)
		}
	}
	mk("圆桌派")
	if got := cocoonSiblingsMissing(root); len(got) != 1 || got[0] != "文档" {
		t.Fatalf("只装圆桌派时应只点名「文档」：%v", got)
	}
	mk("文档")
	if got := cocoonSiblingsMissing(root); len(got) != 0 {
		t.Fatalf("两枚都在盘时不应点名：%v", got)
	}
	if !cocoonSiblingsPresent(root) {
		t.Fatalf("两枚都在盘时 Present 应为 true")
	}
}

func TestRun_WithCocoonsRejectsConflictingFlags(t *testing.T) {
	for _, args := range [][]string{
		{"--with-cocoons", "--no-ui"},
		{"--with-cocoons", "--public"},
	} {
		var out, errb strings.Builder
		rc := run(args, &out, &errb)
		if rc != 64 {
			t.Fatalf("%v 应退 64（用法错）：rc=%d stderr=%s", args, rc, errb.String())
		}
		if !strings.Contains(errb.String(), "互斥") {
			t.Fatalf("%v 的报话应说明互斥：%s", args, errb.String())
		}
	}
}

func TestUsage_DocumentsWithCocoons(t *testing.T) {
	var out, errb strings.Builder
	if rc := run([]string{"--help"}, &out, &errb); rc != 0 {
		t.Fatalf("--help 应退 0：rc=%d stderr=%s", rc, errb.String())
	}
	if !strings.Contains(out.String(), "--with-cocoons") {
		t.Fatalf("usage 必须列出 --with-cocoons（完整构建的唯一开关，藏起来等于没有）：\n%s", out.String())
	}
}

// TestCocoonDocsPlan —— 文档茧自带服务（cocoon-docs-service）的**编/不编**四档逐格（GAP-20261025-01）。
//
// 为什么单列：本件是**独立仓**的 Go 服务。病根与 UI 那条同族 —— 兄弟仓有在途改动时它的编译错
// 会把整仓 `make build` 拖成 rc=1，而它只是**可选茧件**。断言四件事（缺一即错）：
//
//	① 默认档 ⇒ 不编，且出声点名「默认档」（✗ 静默：要分得清「没编」与「编了没装」）；
//	② 显式档 + 非 darwin-arm64 ⇒ 不编，点名交叉编译；
//	③ 显式档 + 茧仓不在 / 无 go ⇒ 不编，点名原因；
//	④ 显式档 + 齐 ⇒ 编，且**不出声**（出声只留给跳过）；
//
// 负控（正题）：前置件**全齐**时默认档仍不编 —— 挡住「反正兄弟仓在盘就顺手编一下」的回潮。
func TestCocoonDocsPlan(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "no-such-cocoon")
	cases := []struct {
		name      string
		with      bool
		os, arch  string
		dir       string
		hasGo     bool
		wantBuild bool
		wantWhy   string
	}{
		{"默认档（前置件全齐）⇒ 不编 · 点名默认档", false, "Darwin", "arm64", dir, true, false, "默认档"},
		{"显式档 + 非 darwin-arm64 ⇒ 不编 · 点名交叉编译", true, "Linux", "amd64", dir, true, false, "交叉编译"},
		{"显式档 + 茧仓不在 ⇒ 不编 · 点名茧仓不在", true, "Darwin", "arm64", missing, true, false, "茧仓不在"},
		{"显式档 + 无 go ⇒ 不编 · 点名 go", true, "Darwin", "arm64", dir, false, false, "没有 go"},
		{"显式档 + 齐 ⇒ 编 · 不出声", true, "Darwin", "arm64", dir, true, true, ""},
	}
	for _, c := range cases {
		build, why := cocoonDocsPlan(c.with, c.os, c.arch, c.dir, c.hasGo)
		if build != c.wantBuild {
			t.Fatalf("%s：编/不编 = %v，期望 %v（why=%q）", c.name, build, c.wantBuild, why)
		}
		if !strings.Contains(why, c.wantWhy) {
			t.Fatalf("%s：出声短语 %q 不含 %q", c.name, why, c.wantWhy)
		}
		if !build && why == "" {
			t.Fatalf("%s：跳过必须出声（✗ 静默跳过）", c.name)
		}
	}
	// 负控（本缺口的正题）：前置件全齐 + 默认档 ⇒ 仍不编。
	if build, why := cocoonDocsPlan(false, "Darwin", "arm64", dir, true); build || why == "" {
		t.Fatalf("负控：兄弟仓完好时默认档也必须不编且出声，实得 build=%v why=%q", build, why)
	}
}
