// cli_code_find_skipped_test.go —— `zerg code find` 的**超阈值件**面（2026-11-04 · 真实调用现读）。
//
// 病（5037 次真实调用的机器面现读）：>2MB 的件**静默跳过并退 1** ——
//
//	· 人面只剩「· 跳过 >2MB 的件 N 个」一行计数，件名/大小/阈值一个字都没有；
//	· `--json` 面**一个键都不落**（`meta` 里没有 `skipped`）；
//	· 零命中时照退 1「这不是错，是「没有」」—— 件**压根没读**，却被说成「没有」。
//	实测对 `--path ~/.zerg/state/zerg-cli-gaps.jsonl`（4.5MB）就是 rc=1 ∧ 零命中 = **纯假阴**。
//
// 口径（本文件的判据）：跳过 ≠ 没有。凡有件没搜 ⇒ ① 逐件判词（件名 + 字节 + 阈值 + 「未搜」）
// ② `meta.skipped[]` 完整清单 ③ 零命中那一档退 **8（不给结论）**。三档退码成对钉住：
// 搜到 0 · 未搜到 1 · 跳过 8（**不是 1**）。
package main_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// codeFindBigBytes —— 超阈值件的真身（阈值 2MiB ⇒ 多写 64 字节，判据是「真超了」而非边界）。
var codeFindBigBytes = codeFindFill(2*1024*1024 + 64)

func codeFindFill(n int) []byte {
	b := bytes.Repeat([]byte("x"), n)
	copy(b[n-8:], "\nneedle\n")
	return b
}

// codeFindEnvelope —— 只解本文件要判的那几个键（kind/detail/exit_code · meta.count/skipped）。
type codeFindEnvelope struct {
	Kind  string `json:"kind"`
	Items []struct {
		Path string `json:"path"`
	} `json:"items"`
	Meta struct {
		Count   int `json:"count"`
		Skipped []struct {
			Path  string `json:"path"`
			Size  int64  `json:"size"`
			Limit int64  `json:"limit"`
		} `json:"skipped"`
	} `json:"meta"`
	Error *struct {
		Kind     string `json:"kind"`
		Detail   string `json:"detail"`
		ExitCode int    `json:"exit_code"`
	} `json:"error"`
}

// TestCodeFind_BigFileSkipThreeStates —— 三档退码 + 一行汇总/`--verbose` 明细 + `meta.skipped[]` 真值。
func TestCodeFind_BigFileSkipThreeStates(t *testing.T) {
	bin := zergBinary(t)
	root := syntheticRepo(t, "exit 0\n")
	mustWrite(t, filepath.Join(root, "core", "hit.go"), "package core\n\n// needle\n")
	bigRel := "huge.txt"
	if err := os.WriteFile(filepath.Join(root, bigRel), codeFindBigBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	// ① 搜到（小件命中）+ 有件没搜 ⇒ 退 0（有结论），但**两边都必须自报**跳过面。
	rc, out, errb := execCase(t, bin, root, "code", "find", "needle", "--json", "path,line")
	if rc != 0 {
		t.Fatalf("有命中 ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	var env codeFindEnvelope
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("--json 不是合法包封：%v · %q", err, out)
	}
	if env.Meta.Count != 1 || len(env.Items) != 1 || env.Items[0].Path != "core/hit.go" {
		t.Errorf("命中面该只有 core/hit.go 一件 ⇒ %+v（items=%+v）", env.Meta, env.Items)
	}
	if len(env.Meta.Skipped) != 1 {
		t.Fatalf("有件没搜 ⇒ `meta.skipped[]` 必须落 1 条（缺席 ≠ 空数组），得到 %d 条 · %q", len(env.Meta.Skipped), out)
	}
	if got := env.Meta.Skipped[0]; got.Path != bigRel || got.Size != int64(len(codeFindBigBytes)) || got.Limit != 2*1024*1024 {
		t.Errorf("skipped[0] 三键要逐字对得上（path/size/limit），得到 %+v", got)
	}
	// T56 默认档：**一行汇总**（件名/字节/阈值只在 `--verbose` 下逐件列）。
	if !strings.Contains(errb, "有 1 件超阈值未扫") || !strings.Contains(errb, "--verbose") {
		t.Errorf("默认档要有一行汇总（N 件/最大 X MB/--verbose），得到 stderr=%q", errb)
	}
	if strings.Contains(errb, "字节 > 阈值") {
		t.Errorf("默认档不该逐件列明细（明细归 --verbose），得到 stderr=%q", errb)
	}

	// ② 未搜到（无跳过）⇒ 退 1，且**不许**出现跳过面（旧档字节不变）。
	rc, out, errb = execCase(t, bin, root, "code", "find", "zzz_never_there_zzz", "--path", "core", "--json", "path")
	if rc != 1 {
		t.Fatalf("零命中且无跳过 ⇒ 退 1（不是错，是「没有」），得到 %d · stderr=%s", rc, errb)
	}
	if strings.Contains(errb, "未搜") {
		t.Errorf("无跳过却打了跳过判词（假信号）：%q", errb)
	}
	var env2 codeFindEnvelope
	if err := json.Unmarshal([]byte(out), &env2); err != nil {
		t.Fatalf("--json 不是合法包封：%v · %q", err, out)
	}
	if len(env2.Meta.Skipped) != 0 {
		t.Errorf("无跳过 ⇒ `meta.skipped` 这一格**缺席**（缺席 ≠ 空数组），得到 %+v", env2.Meta.Skipped)
	}
	if env2.Error == nil || env2.Error.Detail != "no_match" {
		t.Errorf("零命中 ⇒ error.detail=no_match，得到 %+v", env2.Error)
	}

	// ③ 整个扫描面被跳过 + 零命中 ⇒ 退 8（不给结论），**不是 1**。
	rc, out, errb = execCase(t, bin, root, "code", "find", "zzz_never_there_zzz", "--json", "path")
	if rc != 8 {
		t.Fatalf("零命中但**有件没搜** ⇒ 退 8（不给结论），得到 %d · stderr=%s", rc, errb)
	}
	if !strings.Contains(errb, "不给结论") || !strings.Contains(errb, "退码 8") {
		t.Errorf("退 8 那一档要把「这一跑不等于没有」说清，得到 %q", errb)
	}
	var env3 codeFindEnvelope
	if err := json.Unmarshal([]byte(out), &env3); err != nil {
		t.Fatalf("--json 不是合法包封：%v · %q", err, out)
	}
	if env3.Error == nil || env3.Error.Kind != "blocked" || env3.Error.Detail != "big_file_skipped" || env3.Error.ExitCode != 8 {
		t.Errorf("机器面要自报 blocked/big_file_skipped/exit_code=8，得到 %+v", env3.Error)
	}
	if len(env3.Meta.Skipped) != 1 || env3.Meta.Skipped[0].Path != bigRel {
		t.Errorf("退 8 那一档同样要带完整 skipped[]，得到 %+v", env3.Meta.Skipped)
	}

	// ③′ 聚合两档（`--count`）是**另一条出口** ⇒ 同一判据也钉一次。
	rc, out, errb = execCase(t, bin, root, "code", "find", "zzz_never_there_zzz", "--count", "--json", "path,count")
	if rc != 8 {
		t.Fatalf("--count 出口同样要退 8，得到 %d · stderr=%s", rc, errb)
	}
	var env4 codeFindEnvelope
	if err := json.Unmarshal([]byte(out), &env4); err != nil {
		t.Fatalf("--json 不是合法包封：%v · %q", err, out)
	}
	if env4.Error == nil || env4.Error.Detail != "big_file_skipped" || len(env4.Meta.Skipped) != 1 {
		t.Errorf("--count 出口的面要与默认档同形，得到 error=%+v skipped=%+v", env4.Error, env4.Meta.Skipped)
	}
}

// TestCodeFind_SingleFileBigIsRC8 —— 直跑**单件**且它超阈值 ⇒ 退 8（这一跑什么都没搜）。
//
// 这是缺口最贵的一格：`--path <4.5MB 件>` 过去是「扫了 0 件 · 命中 0 条 ⇒ 退 1」，
// 与「我搜了、真没有」**逐字同形**。
func TestCodeFind_SingleFileBigIsRC8(t *testing.T) {
	bin := zergBinary(t)
	root := syntheticRepo(t, "exit 0\n")
	big := filepath.Join(root, "huge.txt")
	if err := os.WriteFile(big, codeFindBigBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	rc, out, errb := execCase(t, bin, root, "code", "find", "needle", "--path", "huge.txt", "--json", "path")
	if rc != 8 {
		t.Fatalf("单件超阈值 ⇒ 退 8（不给结论），得到 %d · stdout=%q · stderr=%s", rc, out, errb)
	}
	// T56 默认档不逐件点名（件名归 `--verbose`）：一行汇总 + rc8 的「不给结论」必须都在；
	// 件的身份由下面的 `meta.skipped[]` 兜住（机器面一字不差）。
	if !strings.Contains(errb, "有 1 件超阈值未扫") || !strings.Contains(errb, "不给结论") {
		t.Errorf("默认档要给一行汇总 + 「不给结论」，得到 %q", errb)
	}
	var env codeFindEnvelope
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("--json 不是合法包封：%v · %q", err, out)
	}
	if env.Kind != "CodeFind" || len(env.Meta.Skipped) != 1 || env.Meta.Skipped[0].Path != "huge.txt" {
		t.Errorf("单件档同样要带 skipped[]（path 用仓相对名），得到 kind=%q skipped=%+v", env.Kind, env.Meta.Skipped)
	}
	if env.Error == nil || env.Error.ExitCode != 8 {
		t.Errorf("包封 error.exit_code 要 8，得到 %+v", env.Error)
	}
}

// TestCodeFind_OldFormNoSkipNoVerdict —— 旧单正则用法**零回归**：无跳过 ⇒ 判词面/新键都不出。
func TestCodeFind_OldFormNoSkipNoVerdict(t *testing.T) {
	bin := zergBinary(t)
	root := syntheticRepo(t, "exit 0\n")
	mustWrite(t, filepath.Join(root, "core", "a.go"), "package core\n\nfunc targetSymbol() {}\n")
	mustWrite(t, filepath.Join(root, "README.md"), "targetSymbol 也在这里\n")

	rc, out, errb := execCase(t, bin, root, "code", "find", "func targetSymbol")
	if rc != 0 {
		t.Fatalf("旧用法（位置正则）⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	if !strings.Contains(out, "core/a.go") || !strings.Contains(errb, "命中 1 条") {
		t.Errorf("旧档输出面变了：stdout=%q stderr=%q", out, errb)
	}
	if strings.Contains(errb, "未搜") || strings.Contains(errb, "skipped") {
		t.Errorf("无跳过时不许出现新判词/新键（旧档字节不变）：%q", errb)
	}
	// `-i` 这一枚旧档照旧（大件面改动不许碰到它）。
	rc, _, errb = execCase(t, bin, root, "code", "find", "FUNC targetsymbol", "-i")
	if rc != 0 {
		t.Errorf("`-i` 旧档 ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
}

// TestCodeFind_SkipVerdictDefaultOneLine —— T56 ①：默认档 stderr 只有**一行**超阈值汇总。
//
// 口径：源码面的大件折成一行（N 件 + 最大 X MB + `--verbose` 指路）；二进制 / 模型权重 /
// 已构建产物（本格用 `core/zerg`）**完全不提**（不计 N、也不出现在 stderr）。
func TestCodeFind_SkipVerdictDefaultOneLine(t *testing.T) {
	bin := zergBinary(t)
	root := syntheticRepo(t, "exit 0\n")
	mustWrite(t, filepath.Join(root, "core", "hit.go"), "package core\n\n// needle\n")
	for _, rel := range []string{"big-a.txt", "big-b.txt"} {
		if err := os.WriteFile(filepath.Join(root, rel), codeFindBigBytes, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "core", "zerg"), codeFindBigBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	rc, _, errb := execCase(t, bin, root, "code", "find", "needle")
	if rc != 0 {
		t.Fatalf("有命中 ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	var warn []string
	for _, ln := range strings.Split(errb, "\n") {
		if strings.Contains(ln, "超阈值未扫") {
			warn = append(warn, ln)
		}
	}
	if len(warn) != 1 {
		t.Fatalf("默认档超阈值警告必须恰好 1 行，得到 %d 行 · stderr=%q", len(warn), errb)
	}
	if !strings.Contains(warn[0], "有 2 件超阈值未扫") || !strings.Contains(warn[0], "最大 2.0 MB") ||
		!strings.Contains(warn[0], "--verbose") {
		t.Errorf("汇总行要含 N=2 / 最大 2.0 MB / --verbose，得到 %q", warn[0])
	}
	if strings.Contains(errb, "未搜（超阈值）") {
		t.Errorf("默认档不许逐件列明细，得到 %q", errb)
	}
	if strings.Contains(errb, "core/zerg") {
		t.Errorf("已构建产物不属源码面，默认档连提都不该提，得到 %q", errb)
	}
}

// TestCodeFind_SkipVerdictVerboseListsEveryFile —— T56 ②：`--verbose` 明细条数 == 超阈值件数。
func TestCodeFind_SkipVerdictVerboseListsEveryFile(t *testing.T) {
	bin := zergBinary(t)
	root := syntheticRepo(t, "exit 0\n")
	mustWrite(t, filepath.Join(root, "core", "hit.go"), "package core\n\n// needle\n")
	bigs := []string{"big-a.txt", "big-b.txt", "big-c.txt"}
	for _, rel := range bigs {
		if err := os.WriteFile(filepath.Join(root, rel), codeFindBigBytes, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	rc, _, errb := execCase(t, bin, root, "code", "find", "needle", "--verbose")
	if rc != 0 {
		t.Fatalf("有命中 ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	detail := 0
	for _, ln := range strings.Split(errb, "\n") {
		if !strings.Contains(ln, "未搜（超阈值）") {
			continue
		}
		detail++
		if !strings.Contains(ln, "字节 > 阈值") || !strings.Contains(ln, "2097152") {
			t.Errorf("逐件明细的既有措词不许变（件名+字节+阈值+未搜），得到 %q", ln)
		}
	}
	if detail != len(bigs) {
		t.Fatalf("--verbose 下明细条数 == 超阈值件数（want %d），得到 %d · stderr=%q", len(bigs), detail, errb)
	}
	if strings.Contains(errb, "超阈值未扫") {
		t.Errorf("--verbose 档不该再打汇总行，得到 %q", errb)
	}
}
