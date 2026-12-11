package main

// chat_recall_cli_test.go —— S30/A01 判据：`zerg chat recall` 的参数校验（离线，不发请求）。
//
// 口径：invocation 的旗标存在 `kv`（map[string][]string），不是从 args 里解析 ——
// 所以测试必须直接构造 kv，不能只给 args（实测这么写会一直被当成"缺 --grep"）。

import (
	"bytes"
	"strings"
	"testing"
)

const crSid = "chat_20261209_231942_b6cd70" // 合法形状（O-12 只认完整 id）

func crFace(t *testing.T, args []string, kv map[string][]string) (int, string, string) {
	t.Helper()
	var o, e bytes.Buffer
	inv := &invocation{path: []string{"chat", "recall"}, args: args, kv: kv}
	rc := cmdChatRecall(inv, &o, &e)
	return rc, o.String(), e.String()
}

// 断言①：不给 --grep ⇒ 非 0 退码 + stderr 点名 missing_grep。
func TestChatRecallCLI_MissingGrep(t *testing.T) {
	rc, _, errOut := crFace(t, []string{crSid}, map[string][]string{})
	if rc == 0 {
		t.Fatalf("缺 --grep 应非 0 退码，实得 rc=0")
	}
	if !strings.Contains(errOut, "missing_grep") {
		t.Fatalf("stderr 应含 missing_grep，实得：%s", errOut)
	}
}

// 断言②：--limit 非正整数 ⇒ 非 0 退码 + stderr 点名 bad_limit。
func TestChatRecallCLI_BadLimit(t *testing.T) {
	kv := map[string][]string{"--grep": {"w"}, "--limit": {"0"}}
	rc, _, errOut := crFace(t, []string{crSid}, kv)
	if rc == 0 {
		t.Fatalf("--limit 0 应非 0 退码，实得 rc=0")
	}
	if !strings.Contains(errOut, "bad_limit") {
		t.Fatalf("stderr 应含 bad_limit，实得：%s", errOut)
	}
}
