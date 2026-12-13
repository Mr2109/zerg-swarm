package chat

import "testing"

// TestZergCmdContentPayloadExempt —— `fs write --content` 的多行正文必须放行。
//
// 实测事故（2026-12-14 · ls-stuck）：任务三次续跑、21 次工具调用 **0 次写盘**，
// 唯一一次写尝试被「含换行/`|` 拒执」打回，而该步判据正是 `test -f <测试件>`
// ⇒ 多行测试件没有任何合法写入口，attempt 耗尽后转 paused。
// 正文是 argv 直传、不过 shell，换行与 `|` 无注入语义 ⇒ 按补丁载荷同例豁免。
func TestZergCmdContentPayloadExempt(t *testing.T) {
	cases := []string{
		"zerg fs write core/cmd/zerg/x_test.go --content \"package main\n\nfunc TestX(t *testing.T) {\n\tif a | b {\n\t}\n}\" --yes",
		"zerg fs write ../out.md --content 'line1\nline2; line3 > line4' --yes",
	}
	for _, c := range cases {
		if bad, hint := zergCmdBannedOnRaw(c); bad != "" {
			t.Fatalf("正文里的换行/`|`/`;`/`>` 不该拒，实得 bad=%q hint=%q\n命令：%s", bad, hint, c)
		}
	}
}

// TestZergCmdContentKeepsAlwaysBanned —— 负控：正文仍不许 `$(` 与反引号（命令替换是真风险）。
func TestZergCmdContentKeepsAlwaysBanned(t *testing.T) {
	for _, c := range []string{
		"zerg fs write a.md --content \"echo `whoami`\" --yes",
		"zerg fs write a.md --content \"x $(id)\" --yes",
	} {
		if bad, _ := zergCmdBannedOnRaw(c); bad == "" {
			t.Fatalf("正文里的命令替换必须仍被拒：%s", c)
		}
	}
}

// TestZergCmdOutsideContentStillBanned —— 负控：正文之外的管道仍拒（豁免只能罩住正文）。
func TestZergCmdOutsideContentStillBanned(t *testing.T) {
	c := "zerg task ls | head -3"
	if bad, _ := zergCmdBannedOnRaw(c); bad == "" {
		t.Fatalf("正文外的管道必须仍被拒：%s", c)
	}
}
