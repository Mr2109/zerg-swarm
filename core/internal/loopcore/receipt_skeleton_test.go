package loopcore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/budget"
)

// 清单透传的牙（设计稿 v0.3 §8 步 3）。
//
// 要守住五条：
//  1. 小回执原样透传（不许动）
//  2. 大只读回执换骨架，且**行号是真行号**（从源文件本体抽，不是从切片）
//  3. 带 offset/limit 的调用不换（模型明确要那一段，别驳回）
//  4. 路径不在盘上 / 抽不出骨架 ⇒ 保持原样（绝不给出空地图）
//  5. 非读工具不换（写、命令、grep 一律不动）
func writeTempGo(t *testing.T, dir string) string {
	t.Helper()
	src := "package demo\n\nimport \"fmt\"\n\n// Foo 注释\nfunc Foo() { fmt.Println(1) }\n\nfunc Bar() int { return 2 }\n"
	p := filepath.Join(dir, "demo.go")
	if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSkeletonize_SmallReceiptUntouched(t *testing.T) {
	dir := t.TempDir()
	p := writeTempGo(t, dir)
	small := "package demo\nfunc Foo(){}"
	if got, ok := maybeSkeletonizeReceipt(dir, "read", map[string]any{"path": p}, small); ok {
		t.Errorf("小回执不该换骨架，实得 %q", got)
	}
}

func TestSkeletonize_BigReceiptGetsManifest(t *testing.T) {
	dir := t.TempDir()
	p := writeTempGo(t, dir)
	big := strings.Repeat("x", budget.TierSkeletonChars+100)
	got, ok := maybeSkeletonizeReceipt(dir, "read", map[string]any{"path": p}, big)
	if !ok {
		t.Fatal("超阈值的大回执必须换骨架")
	}
	// 必须声明「文件还在盘上，没丢」
	if !strings.Contains(got, "没丢") {
		t.Errorf("清单必须说清原文没丢（治失忆感）：%s", got[:minInt(200, len(got))])
	}
	// 必须有真行号：Foo 在第 6 行、Bar 在第 8 行（源文件本体）
	for _, want := range []string{"6  func Foo()", "8  func Bar()"} {
		if !strings.Contains(got, want) {
			t.Errorf("行号必须是源文件真行号，缺 %q：\n%s", want, got)
		}
	}
	// 必须印取件命令
	if !strings.Contains(got, "zerg code show") {
		t.Errorf("清单必须印取件命令：%s", got)
	}
	// 必须有「别当 old」的警告
	if !strings.Contains(got, "不是原文") {
		t.Errorf("清单必须警告「签名不是原文」：%s", got)
	}
}

func TestSkeletonize_OffsetLimitNotRewritten(t *testing.T) {
	dir := t.TempDir()
	p := writeTempGo(t, dir)
	big := strings.Repeat("x", budget.TierSkeletonChars+100)
	for _, k := range []string{"offset", "limit", "start", "end"} {
		args := map[string]any{"path": p, k: float64(1)}
		if _, ok := maybeSkeletonizeReceipt(dir, "read", args, big); ok {
			t.Errorf("带 %q 的调用是模型明确要某一段，不该被换骨架", k)
		}
	}
}

func TestSkeletonize_MissingFileKeepsOriginal(t *testing.T) {
	dir := t.TempDir()
	big := strings.Repeat("x", budget.TierSkeletonChars+100)
	args := map[string]any{"path": filepath.Join(dir, "nope.go")}
	got, ok := maybeSkeletonizeReceipt(dir, "read", args, big)
	if ok || got != big {
		t.Errorf("路径不在盘上 ⇒ 保持原样（不许给出空地图）")
	}
}

func TestSkeletonize_NonSourceKeepsOriginal(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "data.bin")
	if err := os.WriteFile(p, []byte("a\nb\nc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	big := strings.Repeat("x", budget.TierSkeletonChars+100)
	if _, ok := maybeSkeletonizeReceipt(dir, "read", map[string]any{"path": p}, big); ok {
		t.Errorf("抽不出骨架（非源码件）⇒ 保持原样")
	}
}

func TestSkeletonize_NonReadToolsUntouched(t *testing.T) {
	dir := t.TempDir()
	p := writeTempGo(t, dir)
	big := strings.Repeat("x", budget.TierSkeletonChars+100)
	for _, tool := range []string{"write_file", "patch_file", "zerg", "grep"} {
		if _, ok := maybeSkeletonizeReceipt(dir, tool, map[string]any{"path": p}, big); ok {
			t.Errorf("%s 不是「读一个文件」的工具，不该换骨架", tool)
		}
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// ★ 2026-11-29 真凶的牙：`zerg code show <件>` 整件读也必须换骨架。
//
// 这条是「写码路零写盘」的直接守门人：改前 here 是 false ⇒ 89 KB 的 run.go 整件进上下文
// ⇒ 一条打满 turnToolBudgetChars=40000 ⇒ 之后每条被 1500 截断 ⇒ 模型看不到要改的段。
func TestSkeletonize_CodeShowWholeFile(t *testing.T) {
	dir := t.TempDir()
	p := writeTempGo(t, dir)
	big := strings.Repeat("x", budget.TierSkeletonChars+100)
	args := map[string]any{"command": "code show", "argv": []any{p}}
	got, ok := maybeSkeletonizeReceipt(dir, "zerg", args, big)
	if !ok {
		t.Fatal("`zerg code show <件>`（整件读）必须换骨架 —— 这就是三路写码零写盘的根因")
	}
	if !strings.Contains(got, "回执已换骨架") {
		t.Errorf("清单缺抬头：%s", got[:minInt(160, len(got))])
	}
	if !strings.Contains(got, "6  func Foo()") {
		t.Errorf("清单缺真行号：%s", got)
	}
}

// 反过来：模型已经在取片段/要别的形态时，一律不许换。
func TestSkeletonize_CodeShowPartialNotRewritten(t *testing.T) {
	dir := t.TempDir()
	p := writeTempGo(t, dir)
	big := strings.Repeat("x", budget.TierSkeletonChars+100)
	cases := []struct {
		name string
		argv []any
	}{
		{"件:行", []any{p + ":6"}},
		{"件:起-止", []any{p + ":6-8"}},
		{"--ctx", []any{p, "--ctx", "15"}},
		{"--symbol", []any{p, "--symbol", "Foo"}},
		{"--outline", []any{p, "--outline"}},
		{"--match", []any{p, "--match", "Foo"}},
		{"--json", []any{p, "--json", "line"}},
	}
	for _, c := range cases {
		args := map[string]any{"command": "code show", "argv": c.argv}
		if _, ok := maybeSkeletonizeReceipt(dir, "zerg", args, big); ok {
			t.Errorf("%s 形态不该换骨架（模型要的是片段/符号/别的格式）", c.name)
		}
	}
}

// 非 code show 的 zerg 子命令不该被本路径接管。
func TestSkeletonize_OtherZergSubcommandsUntouched(t *testing.T) {
	dir := t.TempDir()
	p := writeTempGo(t, dir)
	big := strings.Repeat("x", budget.TierSkeletonChars+100)
	for _, cmd := range []string{"code find", "agent ls", "gap ls", "egg ls"} {
		args := map[string]any{"command": cmd, "argv": []any{p}}
		if _, ok := maybeSkeletonizeReceipt(dir, "zerg", args, big); ok {
			t.Errorf("%s 不该换骨架", cmd)
		}
	}
}

// ★ 2026-11-29（设计稿 v1.0 §2.3 支柱③ 第 3 条 · DEV-3340 的牙）：岔路口指路语
//
// 病：模型整件读源码、回执被换成骨架的那一刻，它已经走错了 —— 而那一刻是唯一能把
// 「新工具」和「改函数」这个意图绑定起来的窗口（实测 14 路写码对话全部扑向 read_file）。
//
// 这条测试锁两件事：
//  1. 换骨架的回执里**必须**含 `code context --symbol`（否则指路语没落地）
//  2. 保持原样的路径（缺文件 / 非源码 / 带 offset）里**不许**含（否则污染原样语义）
func TestSkeletonize_GuideLinePresent(t *testing.T) {
	dir := t.TempDir()
	p := writeTempGo(t, dir)
	big := strings.Repeat("x", budget.TierSkeletonChars+100)
	got, ok := maybeSkeletonizeReceipt(dir, "read", map[string]any{"path": p}, big)
	if !ok {
		t.Fatal("大回执必须换骨架")
	}
	if !strings.Contains(got, "code context --symbol") {
		t.Errorf("换骨架的回执里必须指向 code context（岔路口指路语）：\n%s", got)
	}
}

func TestSkeletonize_GuideLineAbsentOnPassthrough(t *testing.T) {
	dir := t.TempDir()
	p := writeTempGo(t, dir)
	big := strings.Repeat("x", budget.TierSkeletonChars+100)

	// ① 缺文件 ⇒ 原样返回，不许有指路语
	got1, ok1 := maybeSkeletonizeReceipt(dir, "read", map[string]any{"path": filepath.Join(dir, "nope.go")}, big)
	if ok1 || strings.Contains(got1, "code context --symbol") {
		t.Error("缺文件路径必须原样返回且不含指路语")
	}
	// ② 带 offset ⇒ 原样返回
	got2, ok2 := maybeSkeletonizeReceipt(dir, "read", map[string]any{"path": p, "offset": float64(1)}, big)
	if ok2 || strings.Contains(got2, "code context --symbol") {
		t.Error("带 offset 的切片读必须原样返回且不含指路语")
	}
	// ③ 非读工具 ⇒ 原样返回
	got3, ok3 := maybeSkeletonizeReceipt(dir, "write_file", map[string]any{"path": p}, big)
	if ok3 || strings.Contains(got3, "code context --symbol") {
		t.Error("非读工具必须原样返回且不含指路语")
	}
}
