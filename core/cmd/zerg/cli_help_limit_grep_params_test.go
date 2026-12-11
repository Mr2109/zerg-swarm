// cli_help_limit_grep_params_test.go —— `approve ls` / `propose ls` / `script ls` 的 `--help`
// 「参数:」段各含 `--limit` 与 `--grep` 说明行（缺口：三条 usage 里已有这两旗标，但 --help 的
// 「参数:」段漏了说明行 ⇒ 人查帮助看不到「缺省 20」「零命中退 0」这类口径）。
//
// 为什么只读「参数:」段：`--limit`/`--grep` 在 **usage 行**（首行）已出现 ⇒ 若断言「输出含」会被
// usage 一行就喂饱（假绿）。本断言只挑行首 `  参数:` 的行拼成参数段再判 ⇒ 排除了 usage 凑数，
// 钉住「说明真的落到参数段」而非「只在用法串露个旗标名」。
package main_test

import (
	"bytes"
	"strings"
	"testing"

	zerg "github.com/Mr2109/zerg-swarm/core/cmd/zerg"
)

// wantParamLimit / wantParamGrep —— 任务给定的两行逐字（「参数:」前缀 + 两个空格）。
const (
	wantParamLimit = "  参数: `--limit <n>`: 只回最后 n 条（缺省 20 · `0`=不分页 · 砍掉的条数会自报）"
	wantParamGrep  = "  参数: `--grep <词>`: 只保留逐行文本含该词的条（可与 --limit 叠 · 零命中 = 空结论退 0）"
)

// helpParamSection —— 取 `--help` 输出里行首为 `  参数:` 的所有行（「参数:」段），不含 usage 行。
func helpParamSection(t *testing.T, argv ...string) string {
	t.Helper()
	var out, errb bytes.Buffer
	if rc := zerg.RunForTest(argv, &out, &errb); rc != 0 {
		t.Fatalf("`zerg %s --help` ⇒ 要 rc=0，得到 %d · stderr=%q", strings.Join(argv, " "), rc, errb)
	}
	var sec []string
	for _, ln := range strings.Split(out.String(), "\n") {
		if strings.HasPrefix(ln, "  参数:") {
			sec = append(sec, ln)
		}
	}
	return strings.Join(sec, "\n")
}

// TestLimitGrepParamSectionPresent —— 三条 `--help` 的「参数:」段都同时含 `--limit` 与 `--grep` 说明。
func TestLimitGrepParamSectionPresent(t *testing.T) {
	for _, cmd := range []string{"approve ls", "propose ls", "script ls"} {
		argv := append(append([]string{}, strings.Split(cmd, " ")...), "--help")
		sec := helpParamSection(t, argv...)
		if !strings.Contains(sec, wantParamLimit) {
			t.Errorf("`zerg %s --help` 参数段要含 --limit 说明，实得：%q", cmd, sec)
		}
		if !strings.Contains(sec, wantParamGrep) {
			t.Errorf("`zerg %s --help` 参数段要含 --grep 说明，实得：%q", cmd, sec)
		}
	}
}
