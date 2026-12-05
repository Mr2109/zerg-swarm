package main

import (
	"os"
	"strings"
	"testing"
)

// GAP-20261205-02（P1 · 命令面）· 反例探针（2026-12-05 落 RED）
//
// 病：`chat ask` 的未交付退码只在 `--json` 分支里返回；非 json 路径打印「⇒ 退码 9」后
// 落到 `return rc` ⇒ 实退 0。两次实测（只读会话、零写盘、判词 partial）都是打印 9、实退 0。
// 同一条判据（chatIsUndelivered）在 `chat send` 路径成立 ⇒ 两处各写一份退码 ⇒ 分叉。
//
// 口径（Mr2109 2026-12-05 拍板）：退码只准走**同一处** `chatExitForDelivery`，
// 两个调用点不许自己 return 退码。

func TestChatExitForDeliverySinglePoint(t *testing.T) {
	if got := chatExitForDelivery(true, exitOK); got != exitUndelivered {
		t.Fatalf("未交付必须退 %d，实得 %d（ask 非 json 路径实退就是 0）", exitUndelivered, got)
	}
	if got := chatExitForDelivery(false, exitOK); got != exitOK {
		t.Errorf("已交付不该改退码，实得 %d", got)
	}

	src, err := os.ReadFile("family_chat.go")
	if err != nil {
		t.Fatalf("读不到调用点源文件（判据靠源码对拍）：%v", err)
	}
	s := string(src)
	for _, name := range []string{"cmdChatSend", "cmdChatAsk"} {
		i := strings.Index(s, "func "+name+"(")
		if i < 0 {
			t.Fatalf("找不到 %s（对拍锚点失效）", name)
		}
		end := strings.Index(s[i:], "\n}\n")
		if end < 0 {
			t.Fatalf("%s 读不到函数尾", name)
		}
		body := s[i : i+end]
		if !strings.Contains(body, "chatExitForDelivery(") {
			t.Errorf("%s 没走同一处退码函数（自己写了一份 ⇒ 分叉）", name)
		}
		if strings.Contains(body, "return exitUndelivered") {
			t.Errorf("%s 里不许自己 return 退码（同一处才算单源）", name)
		}
	}
}
