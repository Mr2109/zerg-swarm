// spec_entry_escape_test.go — 契约里带转义双引号的 entry（缝 A 的针对性用例）。
//
// 判据（两格，一正一负）：
//
//	① 正控：`entry = ["/bin/sh", "-c", "exec \"/a b/x.sh\" arg"]`
//	   ⇒ 解析后的 argv[2] **逐字**是 `exec "/a b/x.sh" arg`（路径里的空格与引号都在）
//	② 负控：未闭合 / 未转义的裸引号
//	   ⇒ 必须**报错**（✗ 不静默截断），且报错里**点名** `服务[0].entry`
package cocoon

import (
	"strings"
	"testing"
)

func specForEntry(entry string) []byte {
	return []byte(`[茧]
name = "esc"
image = "img"

[资源]
cpu = 1
mem_gb = 1
disk_gb = 1

[[服务]]
name = "svc"
entry = ` + entry + `
`)
}

func TestSpecEntryEscapedDoubleQuote(t *testing.T) {
	spec, err := ParseSpec(specForEntry(`["/bin/sh", "-c", "exec \"/a b/x.sh\" arg"]`))
	if err != nil {
		t.Fatalf("含 \\\" 的 entry 应当解析成功，得到错误：%v", err)
	}
	got := spec.Services[0].Entry
	t.Logf("argv=%q", got)
	want := `exec "/a b/x.sh" arg`
	if len(got) != 3 || got[2] != want {
		t.Fatalf("解析后 argv=%q（len=%d），期望 argv[2] 逐字为 %q", got, len(got), want)
	}
	if got[0] != "/bin/sh" || got[1] != "-c" {
		t.Fatalf("argv[0]/[1] 被改动：%q", got[:2])
	}
}

func TestSpecEntryUnclosedQuoteNamesField(t *testing.T) {
	cases := []struct {
		name  string
		entry string
	}{
		{"未闭合引号", `["/bin/sh", "-c", "exec "/a b/x.sh"]`},
		{"文件结尾未闭合", `["/bin/sh", "-c", "exec "/a b/x.sh`},
		{"不支持的反斜杠转义", `["/bin/sh", "-c", "exec \q/a b"]`},
	}
	for _, c := range cases {
		_, err := ParseSpec(specForEntry(c.entry))
		if err == nil {
			t.Fatalf("%s：期望报错（✗ 不静默截断），却解析成功了", c.name)
		}
		t.Logf("%s：%v", c.name, err)
		msg := err.Error()
		if !strings.Contains(msg, "服务") || !strings.Contains(msg, "entry") {
			t.Fatalf("%s：报错必须点名「服务.entry」，实际：%v", c.name, err)
		}
	}
}
