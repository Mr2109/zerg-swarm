package main

// emit_keyset_test.go —— 牙：「同一命令 + 同一字段请求 ⇒ 每行键集恒等」。
//
// 缺口 `GAP-20261029-06`：`marshalObjectRegistered` 对「在册但本行缺值」**整键略去**，
// ⇒ 同一命令不同行的键集随数据行变（设计稿实测 `resource ls`：`rows 2 / keysets 2`）。
// 本件的唯一职责：键集 = 用户给的字段序，**与数据行无关**；缺值 = JSON `null`。
//
// 本件只走 `emitSelected` 这一条出口，不碰四处处自建 `objs` 循环（第二批）。

import (
	"bytes"
	"encoding/json"
	"sort"
	"strings"
	"testing"
)

func TestEmitSelectedKeySetStable(t *testing.T) {
	// 夹具：同族资源两行；第 2 行只填 `machine`，另三格是「在册但本行缺」。
	fields := []string{"machine", "mem_total_gb", "gpu_pct", "fit"}
	rows := []map[string]string{
		{"machine": "Mr2109", "mem_total_gb": "64", "gpu_pct": "0", "fit": "ok"},
		{"machine": "edge-node"},
	}

	inv := &invocation{path: []string{"resource", "ledger"}, jsonGiven: true, fields: fields}
	var stdout, stderr bytes.Buffer
	if rc := emitSelected(&stdout, &stderr, inv, []string{"resource", "ledger"}, fields, rows); rc != exitOK {
		t.Fatalf("emitSelected rc=%d（要 0）stderr=%q", rc, stderr.String())
	}

	var env struct {
		Items []map[string]json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &env); err != nil {
		t.Fatalf("包封不是合法 JSON：%v\n%s", err, stdout.String())
	}
	if len(env.Items) != len(rows) {
		t.Fatalf("items 行数 = %d，要 %d\n%s", len(env.Items), len(rows), stdout.String())
	}

	keySet := func(m map[string]json.RawMessage) string {
		ks := make([]string, 0, len(m))
		for k := range m {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		return strings.Join(ks, ",")
	}

	want := keySet(env.Items[0])
	for i, it := range env.Items {
		if got := keySet(it); got != want {
			t.Fatalf("items[%d] 键集 = %q，要 %q —— 同一字段请求下，键集不许随数据行变\npayload=%s",
				i, got, want, stdout.String())
		}
		if len(it) != len(fields) {
			t.Fatalf("items[%d] 键数 = %d，要 %d（请求了几格就出几格）\npayload=%s",
				i, len(it), len(fields), stdout.String())
		}
	}

	// 缺值必须是 JSON `null`：不是键缺席、不是 `""`、不是 `0`。
	for i := 1; i < len(rows); i++ {
		for _, f := range []string{"mem_total_gb", "gpu_pct", "fit"} {
			raw, ok := env.Items[i][f]
			if !ok {
				t.Fatalf("items[%d] 缺键 %q（在册字段缺值要写 null，不许整键略去）\npayload=%s",
					i, f, stdout.String())
			}
			if string(raw) != "null" {
				t.Fatalf("items[%d][%q] = %s，要裸 null（不是字符串 \"null\"、不是 \"\"、不是 0）",
					i, f, raw)
			}
		}
	}

	// 有值的格一个字符都不许变 —— 本笔只动「缺值」那一支。
	if got := string(env.Items[0]["mem_total_gb"]); got != `"64"` {
		t.Fatalf(`items[0]["mem_total_gb"] = %s，要 "64"`, got)
	}
	if got := string(env.Items[1]["machine"]); got != `"edge-node"` {
		t.Fatalf(`items[1]["machine"] = %s，要 "edge-node"`, got)
	}
}
