package api

import (
	"strings"
	"testing"
)

func TestFilterAgentEnvDropsRoutingKeys(t *testing.T) {
	in := []string{
		"PATH=/usr/bin:/bin",
		"HOME=/Users/ms01",
		"LANG=zh_CN.UTF-8",
		"ZERG_HOME=/Users/ms01/.zerg",
		"ZERG_STATE_DIR=/Users/ms01/.zerg/state",
		"ZERG_ROUTE_PINS=ms01=qwen4",
		"ZERG_SUBTASK=1",
		"ZERG_TASK_DIR=/tmp/zerg-tasks/x",
		"ZERG_SESSION_ID=chat_1",
		"ZERG_PIN_MODEL=ornith",
	}
	out := filterAgentEnv(in)
	got := map[string]string{}
	for _, kv := range out {
		i := strings.IndexByte(kv, '=')
		got[kv[:i]] = kv[i+1:]
	}
	for _, must := range []string{"PATH", "HOME", "LANG", "ZERG_HOME", "ZERG_STATE_DIR"} {
		if _, ok := got[must]; !ok {
			t.Fatalf("应保留 %s，实际输出 %v", must, out)
		}
	}
	for _, mustNot := range []string{"ZERG_ROUTE_PINS", "ZERG_SUBTASK", "ZERG_TASK_DIR", "ZERG_SESSION_ID", "ZERG_PIN_MODEL"} {
		if _, ok := got[mustNot]; ok {
			t.Fatalf("必须丢掉 %s，实际输出 %v", mustNot, out)
		}
	}
	if len(out) != 5 {
		t.Fatalf("应只留 5 项，得到 %d：%v", len(out), out)
	}
}

func TestFilterAgentEnvKeepsNonZerg(t *testing.T) {
	in := []string{"FOO=bar", "ZERG_UNKNOWN=x"}
	out := filterAgentEnv(in)
	if len(out) != 1 || out[0] != "FOO=bar" {
		t.Fatalf("非 ZERG 应原样保留、未知 ZERG_ 丢弃，得到 %v", out)
	}
}
