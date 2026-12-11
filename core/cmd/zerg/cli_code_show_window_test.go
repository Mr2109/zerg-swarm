// cli_code_show_window_test.go —— `zerg code show <件> --offset/--limit` 行窗口面的判据件。
//
// 病（扫单时发现）：`code show` 整件读只有「一页 2000 行」一条路 —— 大件想取中间一段
// 只能整件吐（与 `work read --offset/--limit` 不一致）。
//
// 治法（只增 · 向后兼容）：整件读加行号窗口 `[offset, offset+limit-1]`，`--limit` 有**硬上限**
// `codeShowFileRowCap`（2000），真裁时**明报** `truncated=true total_lines=N`；不给旗标 ⇒ 与改前逐字同一段。
//
// 四组判据：① 窗口（100-110 行逐行对）· ② 越界/负值 ⇒ rc=2 并点名 · ③ 无参 ⇒ 行为与改前一致 ·
// ④ 硬上限（`--limit 9999` ⇒ 2000 行 + `truncated=true total_lines=3000`）· ⑤ 机器面四字段。
package main_test

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// codeShowWindowFile —— 造一件 N 行、行号可认的文本（第 i 行 = `L<i>`）。
func codeShowWindowFile(t *testing.T, root, rel string, n int) {
	t.Helper()
	var sb strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&sb, "L%d\n", i)
	}
	mustWrite(t, filepath.Join(root, rel), sb.String())
}

type codeShowWindowEnv struct {
	Items     []map[string]string `json:"items"`
	Truncated bool                `json:"truncated"`
}

func decodeCodeShowWindow(t *testing.T, out string) codeShowWindowEnv {
	t.Helper()
	var env codeShowWindowEnv
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("机器面不是 JSON：%v · out=%q", err, out)
	}
	return env
}

// TestCodeShowWindow_OffsetLimit —— ① 窗口逐行 + ⑤ 机器面四字段（100-110 行这一档，任务单验收同形）。
func TestCodeShowWindow_OffsetLimit(t *testing.T) {
	bin := zergBinaryFromSource(t)
	root := syntheticRepo(t, "exit 0\n")
	codeShowWindowFile(t, root, "big/big.txt", 120)

	rc, out, errb := execCase(t, bin, root, "code", "show", "big/big.txt",
		"--offset", "100", "--limit", "11", "--json", "line,text,offset,limit,total_lines,truncated")
	if rc != 0 {
		t.Fatalf("窗口档 ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	env := decodeCodeShowWindow(t, out)
	if len(env.Items) != 11 {
		t.Fatalf("100-110 应是 11 行，得到 %d 行", len(env.Items))
	}
	if env.Items[0]["line"] != "100" || env.Items[10]["line"] != "110" || env.Items[0]["text"] != "L100" || env.Items[10]["text"] != "L110" {
		t.Fatalf("窗口首尾不对：首=%v 末=%v", env.Items[0], env.Items[10])
	}
	// ⑤ 四字段：offset/limit/total_lines/truncated 逐行同值（窗口面同源）。
	for _, it := range env.Items {
		if it["offset"] != "100" || it["limit"] != "11" || it["total_lines"] != "120" || it["truncated"] != "false" {
			t.Fatalf("四字段不对：%v", it)
		}
	}
	if env.Truncated {
		t.Errorf("取到末段且窗口之后无行 ⇒ 包封 truncated 必须 false")
	}
	// 人面抬头点明窗口（不许只说「共 N 行」让人误以为整件）。
	if !strings.Contains(errb, "第 100-110 行") || !strings.Contains(errb, "共 120 行") {
		t.Errorf("人面抬头没点明窗口：%q", errb)
	}
	if strings.Contains(errb, "truncated=true") {
		t.Errorf("没裁就不许打 truncated=true：%q", errb)
	}
}

// TestCodeShowWindow_OutOfRangeAndNegative — ② 越界 / 负值 / 坏值 ⇒ rc=2 且点名（零副作用）。
func TestCodeShowWindow_OutOfRangeAndNegative(t *testing.T) {
	bin := zergBinaryFromSource(t)
	root := syntheticRepo(t, "exit 0\n")
	codeShowWindowFile(t, root, "big/big.txt", 120)

	cases := []struct {
		argv []string
		want string // stderr 必须点到的词
	}{
		{[]string{"code", "show", "big/big.txt", "--offset", "121"}, "--offset 越界"},
		{[]string{"code", "show", "big/big.txt", "--offset", "0"}, "--offset 要从 1 起"},
		// 负值：裸形 `--offset -5` 会被**旗标解析层**先拦（`-5` 看着像旗标 ⇒ 未知旗标 · rc=2），
		// 那是全命令同一套裸形语义；`--offset=-5` 才是值真进到本命令的写法，此处判它。
		{[]string{"code", "show", "big/big.txt", "--offset=-5"}, "--offset 要从 1 起"},
		{[]string{"code", "show", "big/big.txt", "--offset", "abc"}, "--offset 要从 1 起"},
		{[]string{"code", "show", "big/big.txt", "--limit", "0"}, "--limit 要从 1 起"},
		{[]string{"code", "show", "big/big.txt", "--limit=-3"}, "--limit 要从 1 起"},
		// 窗口旗标 vs 自带行号的两条入口：二选一，不猜。
		{[]string{"code", "show", "big/big.txt:5", "--offset", "3"}, "只给**整件读**"},
		{[]string{"code", "show", "--batch", "big/big.txt:5", "--limit", "3"}, "只给**整件读**"},
	}
	for _, c := range cases {
		rc, out, errb := execCase(t, bin, root, c.argv...)
		if rc != 2 {
			t.Errorf("%v ⇒ 退 2，得到 %d · stderr=%s", c.argv, rc, errb)
		}
		if !strings.Contains(errb, c.want) {
			t.Errorf("%v 的报话没点到 %q：%q", c.argv, c.want, errb)
		}
		if out != "" {
			t.Errorf("%v 用法错必须 stdout 0 字节，得到 %q", c.argv, out)
		}
	}
}

// TestCodeShowWindow_NoFlagUnchanged — ③ 不给窗口旗标 ⇒ 行为与改前一致（整件读 · 抬头逐字）。
func TestCodeShowWindow_NoFlagUnchanged(t *testing.T) {
	bin := zergBinaryFromSource(t)
	root := syntheticRepo(t, "exit 0\n")
	codeShowWindowFile(t, root, "big/big.txt", 120)

	rc, out, errb := execCase(t, bin, root, "code", "show", "big/big.txt",
		"--json", "line,offset,limit,total_lines,truncated")
	if rc != 0 {
		t.Fatalf("整件读 ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	env := decodeCodeShowWindow(t, out)
	if len(env.Items) != 120 {
		t.Fatalf("整件读应出 120 行，得到 %d 行", len(env.Items))
	}
	if env.Items[0]["line"] != "1" || env.Items[119]["line"] != "120" {
		t.Fatalf("整件读行号不对：首=%v 末=%v", env.Items[0], env.Items[119])
	}
	// 缺省口径：offset=1 · limit=一页上限 2000（不是 120 —— 它是「窗口宽度」，不是「本件行数」）。
	if env.Items[0]["offset"] != "1" || env.Items[0]["limit"] != "2000" ||
		env.Items[0]["total_lines"] != "120" || env.Items[0]["truncated"] != "false" {
		t.Fatalf("无参四字段不对：%v", env.Items[0])
	}
	if !strings.Contains(errb, "整件读（共 120 行）") {
		t.Errorf("无参抬头必须与改前逐字一致：%q", errb)
	}
	if env.Truncated || strings.Contains(errb, "已裁") {
		t.Errorf("没裁就不许报截断：truncated=%v stderr=%q", env.Truncated, errb)
	}
}

// TestCodeShowWindow_HardCap — ④ `--limit` 硬上限：超限钳到 2000 行 + 真裁明报。
func TestCodeShowWindow_HardCap(t *testing.T) {
	bin := zergBinaryFromSource(t)
	root := syntheticRepo(t, "exit 0\n")
	codeShowWindowFile(t, root, "big/huge.txt", 3000)

	rc, out, errb := execCase(t, bin, root, "code", "show", "big/huge.txt",
		"--limit", "9999", "--json", "line,total_lines,truncated")
	if rc != 0 {
		t.Fatalf("硬上限档 ⇒ 退 0（钳住 · 不报用法错），得到 %d · stderr=%s", rc, errb)
	}
	env := decodeCodeShowWindow(t, out)
	if len(env.Items) != 2000 {
		t.Fatalf("--limit 9999 必须钳到 2000 行，得到 %d 行", len(env.Items))
	}
	if env.Items[1999]["line"] != "2000" {
		t.Fatalf("钳住后末行应是 2000，得到 %q", env.Items[1999]["line"])
	}
	if !env.Truncated {
		t.Errorf("真裁（3000 行只给 2000）⇒ 包封 truncated 必须 true")
	}
	if !strings.Contains(errb, "truncated=true total_lines=3000") {
		t.Errorf("真裁必须明报 `truncated=true total_lines=3000`：%q", errb)
	}
	if !strings.Contains(errb, "--offset=2001") {
		t.Errorf("真裁要给出下一跳照抄口令：%q", errb)
	}
}

// TestCodeShowWindow_MisuseGivesFixForms —— ★ D26：`--help` 三形态**并列示例** ＋ 写错时**直接给正解**。
//
// 病（蛋实跑自述）：三种行号形态只写在 usage 串的 `<件:行 | 件:起-止 | 件>` 里，
// 「`--offset` 配 `<件:行>`」连撞三遍才摸对 ⇒ 帮助面要一次摆出三条正解；报错面要按**他真敲的
// 那枚目标**现算等价口令（只报 rc=2 = 把人留在原地）。
func TestCodeShowWindow_MisuseGivesFixForms(t *testing.T) {
	bin := zergBinaryFromSource(t)
	root := syntheticRepo(t, "exit 0\n")
	codeShowWindowFile(t, root, "big/big.txt", 120)

	// ① `--help`：三形态并列、逐行可照抄。
	rc, out, errb := execCase(t, bin, root, "code", "show", "--help")
	if rc != 0 {
		t.Fatalf("`code show --help` ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	help := out + errb
	for _, want := range []string{
		"zerg code show core/go.mod:12",
		"zerg code show core/go.mod:5-20",
		"zerg code show core/cmd/zerg/family_code.go --offset 100 --limit 50",
	} {
		if !strings.Contains(help, want) {
			t.Errorf("`--help` 缺三形态之一 %q：%q", want, help)
		}
	}

	// ② 单行目标 ＋ 窗口旗标 ⇒ 退 2，且正解按**他给的** big/big.txt 现算（不是抄帮助里的 core/go.mod）。
	rc, out, errb = execCase(t, bin, root, "code", "show", "big/big.txt:5", "--limit", "11")
	if rc != 2 || out != "" {
		t.Fatalf("写法错 ⇒ 退 2 且 stdout 0 字节，得到 rc=%d out=%q", rc, out)
	}
	for _, want := range []string{
		"正解",
		"zerg code show big/big.txt:5",
		"zerg code show big/big.txt --limit 11",
	} {
		if !strings.Contains(errb, want) {
			t.Errorf("报错没给正解 %q：%q", want, errb)
		}
	}

	// ③ 区间目标 ＋ 两枚旗标都给 ⇒ 再给**等价区间**那一条（5..14）。
	rc, _, errb = execCase(t, bin, root, "code", "show", "big/big.txt:5-9", "--offset", "5", "--limit", "10")
	if rc != 2 {
		t.Fatalf("区间 ＋ 窗口旗标 ⇒ 退 2，得到 %d · stderr=%s", rc, errb)
	}
	if !strings.Contains(errb, "zerg code show big/big.txt:5-14") {
		t.Errorf("两枚都给时要给等价区间正解 `big/big.txt:5-14`：%q", errb)
	}
}
