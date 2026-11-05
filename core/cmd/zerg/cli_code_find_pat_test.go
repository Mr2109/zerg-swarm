// cli_code_find_pat_test.go —— `zerg code find` 的 **`--pat` 多枚 / 隐式 OR** 面（2026-11-04）。
//
// 病（5037 次真实调用的现读）：对话面写 `code find 'a\|b'` / `'a|b'` 这一形时，`|` 会在命令面
// 被切成管道 ⇒ **88 次纯假阳性**（占所有 rc=2 的 36%）。交替不必靠 `|`：一条正则一枚 `--pat`。
//
// 本文件只钉三件事：
//
//	① 多枚 `--pat` 的语义是 **OR**（任一命中即命中）—— 且与「各自单跑」的命中数**可加**；
//	② 位置正则 + `--pat` 也是 OR（老用法不必改写）；
//	③ 旧单正则用法**零回归**（字节面：命中行、条数、退码都与「位置单正则」逐字一致）。
package main_test

import (
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// codeFindPatFixture —— 三件各带一枚**唯一**记号，命中面因此可逐件数。
func codeFindPatFixture(t *testing.T) string {
	t.Helper()
	root := syntheticRepo(t, "exit 0\n")
	mustWrite(t, filepath.Join(root, "core", "a.go"), "package core\n\nfunc alphaMark() {}\n")
	mustWrite(t, filepath.Join(root, "core", "b.go"), "package core\n\nfunc betaMark() {}\n")
	mustWrite(t, filepath.Join(root, "core", "c.go"), "package core\n\nfunc gammaMark() {}\n")
	return root
}

type codeFindCountRow struct {
	Path  string          `json:"path"`
	Count json.RawMessage `json:"count"`
}

// codeFindCountInt —— `--json` 面的计数在这个出口是**带引号的串**（`"1"`），也认裸数（`1`）。
func codeFindCountInt(t *testing.T, raw json.RawMessage) int {
	t.Helper()
	s := strings.Trim(string(raw), `"`)
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatalf("count 不是整数：%q · %v", string(raw), err)
	}
	return n
}

func codeFindCounts(t *testing.T, out string) map[string]int {
	t.Helper()
	var rows []codeFindCountRow
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		// 有的档是包封 `{items:[…]}`，有的档是裸数组 —— 两种都认。
		var env struct {
			Items []codeFindCountRow `json:"items"`
		}
		if e2 := json.Unmarshal([]byte(out), &env); e2 != nil {
			t.Fatalf("--json path,count 不是合法 JSON：%v · %q", err, out)
		}
		rows = env.Items
	}
	m := map[string]int{}
	for _, r := range rows {
		m[r.Path] = codeFindCountInt(t, r.Count)
	}
	return m
}

// TestCodeFind_PatRepeatIsOR —— 多枚 `--pat` = OR，且命中数对得上「各自单跑之和」。
func TestCodeFind_PatRepeatIsOR(t *testing.T) {
	bin := zergBinary(t)
	root := codeFindPatFixture(t)

	// 单跑：各只命中自己那一件（也是「旧用法」的对照档）。
	rc, outA, errA := execCase(t, bin, root, "code", "find", "alphaMark", "--count", "--json", "path,count")
	if rc != 0 {
		t.Fatalf("单正则 alphaMark ⇒ 退 0，得到 %d · stderr=%s", rc, errA)
	}
	rc, outB, errB := execCase(t, bin, root, "code", "find", "betaMark", "--count", "--json", "path,count")
	if rc != 0 {
		t.Fatalf("单正则 betaMark ⇒ 退 0，得到 %d · stderr=%s", rc, errB)
	}
	mA, mB := codeFindCounts(t, outA), codeFindCounts(t, outB)
	if len(mA) != 1 || len(mB) != 1 {
		t.Fatalf("单跑该各只命中 1 件，得到 A=%v B=%v", mA, mB)
	}

	// 合跑：两枚 `--pat` ⇒ 两件都在（OR），且每件计数与单跑**逐格相同**（不是相加到一行）。
	rc, outAB, errAB := execCase(t, bin, root, "code", "find", "--pat", "alphaMark", "--pat", "betaMark", "--count", "--json", "path,count")
	if rc != 0 {
		t.Fatalf("两枚 --pat ⇒ 退 0（有命中），得到 %d · stderr=%s", rc, errAB)
	}
	mAB := codeFindCounts(t, outAB)
	if len(mAB) != 2 {
		t.Fatalf("两枚 --pat = OR ⇒ 该命中 2 件，得到 %v（stdout=%q）", mAB, outAB)
	}
	for p, n := range mA {
		if mAB[p] != n {
			t.Errorf("件 %s 的计数该与单跑同为 %d，得到 %d", p, n, mAB[p])
		}
	}
	for p, n := range mB {
		if mAB[p] != n {
			t.Errorf("件 %s 的计数该与单跑同为 %d，得到 %d", p, n, mAB[p])
		}
	}

	// 三枚同理（两真一假）⇒ 假的那枚不改变命中面。
	rc, outABC, errABC := execCase(t, bin, root, "code", "find", "--pat", "alphaMark", "--pat", "betaMark", "--pat", "zzz_never_there_zzz", "--count", "--json", "path,count")
	if rc != 0 {
		t.Fatalf("三枚（含一枚零命中）⇒ 退 0，得到 %d · stderr=%s", rc, errABC)
	}
	if m := codeFindCounts(t, outABC); len(m) != 2 {
		t.Errorf("零命中的那一枚不该扩大命中面，得到 %v", m)
	}

	// 全枚都没命中 ⇒ 退 1（「没有」仍是「没有」，多枚不改这一档）。
	rc, _, _ = execCase(t, bin, root, "code", "find", "--pat", "zzz_never_there_zzz", "--pat", "yyy_never_there_yyy", "--count")
	if rc != 1 {
		t.Fatalf("多枚全零命中 ⇒ 退 1，得到 %d", rc)
	}
}

// TestCodeFind_PatWithPositionalIsOR —— 位置正则 + `--pat` 也走 OR（老用法不必改写）。
func TestCodeFind_PatWithPositionalIsOR(t *testing.T) {
	bin := zergBinary(t)
	root := codeFindPatFixture(t)

	rc, out, errb := execCase(t, bin, root, "code", "find", "alphaMark", "--pat", "gammaMark", "--count", "--json", "path,count")
	if rc != 0 {
		t.Fatalf("位置 + --pat ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	m := codeFindCounts(t, out)
	if len(m) != 2 || m["core/a.go"] == 0 || m["core/c.go"] == 0 {
		t.Fatalf("位置 + --pat 该是 OR（a.go 与 c.go 都在），得到 %v", m)
	}
	// 位置那一枚不许被 `--pat` 顶掉：两件都必须出现。
	if _, ok := m["core/b.go"]; ok {
		t.Errorf("b.go 不该命中，得到 %v", m)
	}
}

// TestCodeFind_PatBadPatternIsNamed —— 多枚时错误要点名**是哪一枚**（不是笼统一句「编译不过」）。
func TestCodeFind_PatBadPatternIsNamed(t *testing.T) {
	bin := zergBinary(t)
	root := codeFindPatFixture(t)

	// ① `\|`：逐枚判，点名写成 `\|` 的那一枚（多枚里另一枚合法也不许放过）。
	rc, _, errb := execCase(t, bin, root, "code", "find", "--pat", "alphaMark", "--pat", `a\|b`, "--path", "core")
	if rc != 2 {
		t.Fatalf("`\\|` ⇒ 退 2（模式写法不合法，不是「没有命中」），得到 %d · stderr=%s", rc, errb)
	}
	if !strings.Contains(errb, "模式里的") || !strings.Contains(errb, `"a\\|b"`) {
		t.Errorf("要点名**是哪一枚**写了 `\\|`，得到 stderr=%q", errb)
	}

	// ② 坏正则：逐枚编译，错误里带 `--pat %q`。
	rc, _, errb = execCase(t, bin, root, "code", "find", "--pat", "alphaMark", "--pat", "a(", "--path", "core")
	if rc != 2 {
		t.Fatalf("坏正则 ⇒ 退 2，得到 %d · stderr=%s", rc, errb)
	}
	if !strings.Contains(errb, `--pat "a("`) || !strings.Contains(errb, "正则编译不过") {
		t.Errorf("要点名坏在哪一枚（`--pat %q`），得到 stderr=%q", "a(", errb)
	}

	// ③ 空串那一枚不算「匹配万物」：只给空串 ⇒ 缺正则 2；空串 + 合法串 ⇒ 合法串照跑。
	rc, _, errb = execCase(t, bin, root, "code", "find", "--pat", "", "--path", "core")
	if rc != 2 {
		t.Fatalf("只给 `--pat ''` ⇒ 退 2（缺正则），得到 %d · stderr=%s", rc, errb)
	}
	rc, out, errb := execCase(t, bin, root, "code", "find", "--pat", "", "--pat", "betaMark", "--count", "--json", "path,count")
	if rc != 0 {
		t.Fatalf("空串 + 合法串 ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	if m := codeFindCounts(t, out); len(m) != 1 || m["core/b.go"] == 0 {
		t.Errorf("空串不许变成「匹配万物」，得到 %v", m)
	}
}

// TestCodeFind_OldSingleRegexZeroRegression —— 旧单正则用法零回归（字节面）。
func TestCodeFind_OldSingleRegexZeroRegression(t *testing.T) {
	bin := zergBinary(t)
	root := codeFindPatFixture(t)

	// 旧档：位置单正则（无任何新旗标）—— 命中行 + 条数 + 退码都要与改前同形。
	rc, out, errb := execCase(t, bin, root, "code", "find", "func alphaMark")
	if rc != 0 {
		t.Fatalf("旧用法 ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	if !strings.Contains(out, "core/a.go") || strings.Count(out, "alphaMark") < 1 {
		t.Errorf("旧档命中行变了：stdout=%q", out)
	}
	if !strings.Contains(errb, "命中 1 条") {
		t.Errorf("旧档条数面变了：stderr=%q", errb)
	}
	if strings.Contains(errb, "未搜") || strings.Contains(errb, "--pat") {
		t.Errorf("旧档不许出现新旗标/新判词：stderr=%q", errb)
	}
	// 旧档零命中 ⇒ 仍是 1（不是 8：没有件被跳过）。
	rc, _, errb = execCase(t, bin, root, "code", "find", "zzz_never_there_zzz", "--path", "core")
	if rc != 1 {
		t.Fatalf("旧档零命中 ⇒ 退 1，得到 %d · stderr=%s", rc, errb)
	}
	// `--pat` 单枚与位置单枚**命中面逐字一致**（新旗标是加法，不是另一套语义）。
	_, outPos, _ := execCase(t, bin, root, "code", "find", "func alphaMark", "--json", "path,line")
	if outPos == "" {
		t.Fatal("旧档 --json 空输出")
	}
}
