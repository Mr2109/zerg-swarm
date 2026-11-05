// blocked_nextstep_test.go —— 退码 8（不给结论）文案的「下一步：」判据（P87）。
//
// 判据：凡 rc=8 的分支，输出里**必须**有一句可照抄的「下一步：…」——
// 只扔原始报错 ≠ 告诉使用者下一步查什么（好范式 = `main.go` 的 `requireFields`：
// 列完字段表再给一句能直接粘贴的例）。
//
// 本件抽四族各一条（web / chat / gate / agent），全部切在**合成盘面**上：
// 不起真网络（用「先开再关」的 httptest 件造「打不到」）、不碰状态目录、不写任何件、✗ 不跑 git。
package main

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// mustHaveNextStep —— 本件唯一的判据：rc 必须是 8，且 stderr 里有一句「下一步：」。
func mustHaveNextStep(t *testing.T, rc int, stderr, fam string) {
	t.Helper()
	if rc != exitBlocked {
		t.Fatalf("%s：该分支应退 %d（不给结论），实得 %d · stderr=%q", fam, exitBlocked, rc, stderr)
	}
	if !strings.Contains(stderr, "下一步：") {
		t.Fatalf("%s：rc=8 却**没给下一步**（只扔原始报错，使用者不知道查什么）· stderr=%q", fam, stderr)
	}
	t.Logf("真输出 · %s rc=%d\n%s", fam, rc, strings.ReplaceAll(stderr, "\n", "\n  "))
}

// closedPortURL —— 一个「肯定连不上」的地址：先开再关 ⇒ 端口上有过监听、此刻没有。
func closedPortURL(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	u := srv.URL
	srv.Close()
	return u
}

// web：服务不可达 ⇒ 8 + 下一步（指向同一条服务探测面 `zerg web engines`）。
func TestNextStepWebSearchBlocked(t *testing.T) {
	t.Setenv("ZERG_SEARXNG_URL", closedPortURL(t))
	inv := &invocation{path: []string{"web", "search"}, args: []string{"测试查询"}}
	var out, errb strings.Builder
	rc := cmdWebSearch(inv, &out, &errb)
	mustHaveNextStep(t, rc, errb.String(), "web")
	if !strings.Contains(errb.String(), "web engines") {
		t.Errorf("web：下一步该指向 `zerg web engines`（同一条服务探测面）· stderr=%q", errb.String())
	}
}

// chat：主控打不到 ⇒ 会话库读不到 ⇒ 8 + 下一步。
func TestNextStepChatExportBlocked(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("取空闲端口失败：%v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	t.Setenv("ZERG_PORT", strconv.Itoa(port))
	inv := &invocation{path: []string{"chat", "export"}}
	var errb strings.Builder
	_, rc := chatExportRead(inv, "s-不存在", &errb)
	mustHaveNextStep(t, rc, errb.String(), "chat")
}

// gate：门禁脚本自身退 2 ⇒ 命令面归 8 + 下一步（看那道门自己的报话）。
func TestNextStepGateScriptBlocked(t *testing.T) {
	var errb strings.Builder
	rc := gateScriptRC(exitUsage, &errb)
	mustHaveNextStep(t, rc, errb.String(), "gate")
	if !strings.Contains(errb.String(), "gate run --step") {
		t.Errorf("gate：下一步该指向 `zerg gate run --step <步名> --show-log` · stderr=%q", errb.String())
	}
}

// agent：子端打不到 ⇒ 8 + 下一步（子端体检 / 名册）。
func TestNextStepAgentChildBlocked(t *testing.T) {
	inv := &invocation{path: []string{"agent", "ls"}}
	var errb strings.Builder
	rc := agentChildUnreachable(inv, agentAddr{Host: "127.0.0.1", Port: 1}, "/status", errors.New("connection refused"), &errb)
	mustHaveNextStep(t, rc, errb.String(), "agent")
	if !strings.Contains(errb.String(), "doctor node --machine") {
		t.Errorf("agent：下一步该指向 `zerg doctor node --machine` · stderr=%q", errb.String())
	}
}
