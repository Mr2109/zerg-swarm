// family_agent_measured_at_test.go —— `agent bench` / `agent engines` 的**读数时刻**（`measured_at`）回归牙。
//
// 病（蛋评审）：两条命令的输出没有「这个数是**什么时候读的**」——看到 tok/s 或 uptime 空，不知道是不是刚测的。
// 治法（只增 · 不改冻结九键/冻结字段表）：`measured_at` 走**可选字段层**（`optFields`），人面末行点名读数时刻。
//
// 三格：① bench 的 `--json` 有 measured_at（RFC3339 · 带本地偏移 · 就是刚才）② engines 的 measured_at 补上
// ③ 冻结字段表与键序一字不动（可选层只**追加**）。
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// agentMeasuredAtStubFleet 造一个临时仓根（只有 `gateway/fleet.yaml`），把 Mr2109 指到合成子端。
func agentMeasuredAtStubFleet(t *testing.T, childPort int) {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "gateway"), 0o755); err != nil {
		t.Fatalf("造临时仓根失败：%v", err)
	}
	body := fmt.Sprintf("fleet:\n  Mr2109: {host: 127.0.0.1, port: %d}\n", childPort)
	if err := os.WriteFile(filepath.Join(root, "gateway", "fleet.yaml"), []byte(body), 0o644); err != nil {
		t.Fatalf("写临时名册失败：%v", err)
	}
	t.Setenv("ZERG_REPO", root)
}

// agentMeasuredAtStubEngine 合成引擎：chat 面回定形 timings，/props 回 model_path。
func agentMeasuredAtStubEngine(t *testing.T) int {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/props":
			_, _ = io.WriteString(w, `{"model_path":"/w/example-35b-v2.gguf"}`)
		case "/v1/chat/completions":
			_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"stop","message":{"content":"虫族是异星生物集合体。"}}],`+
				`"timings":{"prompt_n":18,"predicted_n":12,"prompt_per_second":900.5,"predicted_per_second":41.25}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	_, portStr, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	p, _ := strconv.Atoi(portStr)
	return p
}

// agentMeasuredAtStubChild 合成子端：/eggs 报一枚在跑（port=引擎端口）、无 uptime。
func agentMeasuredAtStubChild(t *testing.T, enginePort int) int {
	t.Helper()
	body := fmt.Sprintf(`{"eggs":[{"egg_id":"example-35b-v2","model":"example-35b-v2","state":"ready","port":%d,"pid":4242,"managed":true}]}`, enginePort)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/eggs" {
			_, _ = io.WriteString(w, body)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	_, portStr, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	p, _ := strconv.Atoi(portStr)
	return p
}

// assertRecentMeasuredAt 校验 ISO 8601 本地时区 + 偏移、且就是刚才（±2 分钟）。
func assertRecentMeasuredAt(t *testing.T, got string) {
	t.Helper()
	ts, err := time.Parse(time.RFC3339, got)
	if err != nil {
		t.Fatalf("measured_at 不是 ISO 8601 带偏移（RFC3339）：%q（%v）", got, err)
	}
	if _, off := ts.Zone(); off == 0 && !strings.HasSuffix(got, "Z") {
		t.Fatalf("measured_at 缺本地时区偏移：%q", got)
	}
	if d := time.Since(ts); d < -2*time.Minute || d > 2*time.Minute {
		t.Fatalf("measured_at 不是本次读数时刻（%q 距现在 %v）", got, d)
	}
}

// ① bench：`--json machine,measured_at` 点得出来，且是刚才那一刻；人面末行也点名读数时刻。
func TestAgentBench_MeasuredAt(t *testing.T) {
	enginePort := agentMeasuredAtStubEngine(t)
	agentMeasuredAtStubFleet(t, agentMeasuredAtStubChild(t, enginePort))

	var out, errb strings.Builder
	inv := &invocation{path: []string{"agent", "bench"}, args: []string{"Mr2109"}, jsonGiven: true,
		fields: []string{"machine", "measured_at"}}
	if rc := cmdAgentBench(inv, &out, &errb); rc != exitOK {
		t.Fatalf("bench 退 %d（要 0）· stderr=%s", rc, errb.String())
	}
	var env struct {
		Items []map[string]string `json:"items"`
	}
	if err := json.Unmarshal([]byte(out.String()), &env); err != nil || len(env.Items) != 1 {
		t.Fatalf("--json 包封不合形：err=%v stdout=%s", err, out.String())
	}
	if env.Items[0]["machine"] != "Mr2109" {
		t.Fatalf("machine 格不对：%+v", env.Items[0])
	}
	assertRecentMeasuredAt(t, env.Items[0]["measured_at"])

	var hout, herr strings.Builder
	hInv := &invocation{path: []string{"agent", "bench"}, args: []string{"Mr2109"}}
	if rc := cmdAgentBench(hInv, &hout, &herr); rc != exitOK {
		t.Fatalf("人面退 %d（要 0）· stderr=%s", rc, herr.String())
	}
	if !strings.Contains(herr.String(), "measured_at=") {
		t.Fatalf("人面末行没注明读数时刻：stderr=%s", herr.String())
	}
}

// ② engines：uptime 空 ⇒ measured_at 补上（不是编启动时刻）；③ 冻结表与键序一字不动。
func TestAgentEngines_MeasuredAtOnEmptyUptime(t *testing.T) {
	enginePort := agentMeasuredAtStubEngine(t)
	agentMeasuredAtStubFleet(t, agentMeasuredAtStubChild(t, enginePort))

	var out, errb strings.Builder
	inv := &invocation{path: []string{"agent", "engines"}, args: []string{"Mr2109"}, jsonGiven: true,
		fields: []string{"machine", "uptime", "measured_at"}}
	if rc := cmdAgentEngines(inv, &out, &errb); rc != exitOK {
		t.Fatalf("engines 退 %d（要 0）· stderr=%s", rc, errb.String())
	}
	var env struct {
		Items []map[string]string `json:"items"`
	}
	if err := json.Unmarshal([]byte(out.String()), &env); err != nil || len(env.Items) != 1 {
		t.Fatalf("--json 包封不合形：err=%v stdout=%s", err, out.String())
	}
	row := env.Items[0]
	if row["uptime"] != "" {
		t.Fatalf("uptime 应如实缺席（空串），实得 %q —— 不许拿读数时刻冒充启动时刻", row["uptime"])
	}
	assertRecentMeasuredAt(t, row["measured_at"])

	// 人面：头两行要点名读数时刻。
	var hout, herr strings.Builder
	hInv := &invocation{path: []string{"agent", "engines"}, args: []string{"Mr2109"}}
	if rc := cmdAgentEngines(hInv, &hout, &herr); rc != exitOK {
		t.Fatalf("人面退 %d（要 0）· stderr=%s", rc, herr.String())
	}
	if !strings.Contains(herr.String(), "measured_at=") {
		t.Fatalf("人面没注明读数时刻：stderr=%s", herr.String())
	}
}

// ③ 可选层只增：冻结表逐字不动、measured_at 只在可选层、键序 = 冻结在前 + 可选追加。
func TestAgentMeasuredAt_OptionalLayerOnly(t *testing.T) {
	for _, c := range []struct {
		name   string
		frozen []string
		all    []string
		opt    []string
	}{
		{"bench", agentBenchFields, agentBenchJSONFields, agentBenchOptionalFields},
		{"engines", agentEnginesFields, agentEnginesJSONFields, agentEnginesOptionalFields},
	} {
		if strings.Join(c.all[:len(c.frozen)], ",") != strings.Join(c.frozen, ",") {
			t.Errorf("%s：键序变了（冻结表必须逐字在前的同一序）：%v", c.name, c.all)
		}
		if len(c.all) != len(c.frozen)+len(c.opt) {
			t.Errorf("%s：全集 ≠ 冻结 ∪ 可选：%v", c.name, c.all)
		}
		found := false
		for _, f := range c.frozen {
			if f == agentFieldMeasuredAt {
				t.Errorf("%s：measured_at 不该进冻结字段表", c.name)
			}
		}
		for _, f := range c.opt {
			if f == agentFieldMeasuredAt {
				found = true
			}
		}
		if !found {
			t.Errorf("%s：measured_at 没登可选字段层", c.name)
		}
		if rc := agentCheckFields(&invocation{fields: []string{agentFieldMeasuredAt}}, io.Discard, c.all); rc != exitOK {
			t.Errorf("%s：measured_at 应被 --json 收下，实得 rc=%d", c.name, rc)
		}
	}
}
