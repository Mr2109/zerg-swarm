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

// TestZergCmdContentAllowsBacktickAndDollarParen —— 正文里反引号 / `$(` 也放行。
//
// ★ 2026-12-14（Mr2109 实测 · S2）：Go 代码里结构体 tag 是反引号、字面量里常有 `$(`，
//
//	执行面是 exec.Command 直调 argv（不经 shell）⇒ 这些字符在参数里没有注入语义。
//	旧规则「正文里恒禁」让模型永远写不进带 tag 的 Go 代码（报「多行 fs write 被拒」）。
func TestZergCmdContentAllowsBacktickAndDollarParen(t *testing.T) {
	for _, c := range []string{
		"zerg fs write a.go --content \"type T struct {\n\tV int `json:\\\"v\\\"`\n}\n\" --yes",
		"zerg fs write a.md --content \"x $(id)\" --yes",
		"zerg fs write a.md --content \"echo `whoami`\" --yes",
	} {
		if bad, hint := zergCmdBannedOnRaw(c); bad != "" {
			t.Fatalf("正文里的反引号/`$(` 应放行，实得 bad=%q hint=%q\n命令：%s", bad, hint, c)
		}
	}
}

// TestZergCmdContentEscapedQuoteIsInside —— 正文里被转义的 `\"` 不能当成正文结束
// （否则余下的换行落到 span 外 ⇒ 整条被拒）。
func TestZergCmdContentEscapedQuoteIsInside(t *testing.T) {
	c := "zerg fs write a.go --content \"s := \\\"hi\\\"\nline2\" --yes"
	if bad, hint := zergCmdBannedOnRaw(c); bad != "" {
		t.Fatalf("转义引号后的换行仍在正文里，不该拒：bad=%q hint=%q", bad, hint)
	}
}

// TestZergCmdCmdSpanExempt —— `work run --cmd "<shell>"` 的整段 shell 正文豁免
// （S1 治本 A：判据首词必须 zerg，而 go test/grep 的 `&&`/`|` 原来一律 rc=2）。
func TestZergCmdCmdSpanExempt(t *testing.T) {
	c := "zerg work run --cmd \"cd core && go test ./internal/cocoon -run TestSpec -count=1 | tail -3\""
	if bad, hint := zergCmdBannedOnRaw(c); bad != "" {
		t.Fatalf("--cmd 正文应放行，实得 bad=%q hint=%q", bad, hint)
	}
}

// TestZergCmdOutsideContentStillBanned —— 负控：正文之外的管道仍拒（豁免只能罩住正文）。
func TestZergCmdOutsideContentStillBanned(t *testing.T) {
	c := "zerg task ls | head -3"
	if bad, _ := zergCmdBannedOnRaw(c); bad == "" {
		t.Fatalf("正文外的管道必须仍被拒：%s", c)
	}
}
