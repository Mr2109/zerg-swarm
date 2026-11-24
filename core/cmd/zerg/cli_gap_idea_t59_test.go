// cli_gap_idea_t59_test.go —— T59「建议闭环」的机检：池行七格 + `dispatch` + `sync`。
//
// 全部合成盘面（`t.TempDir()` 当状态目录）+ 合成主控（`httptest` 冒充 `GET/POST /api/tasks`）：
// **不碰真 `~/.zerg/state`**、不碰真主控。跑的是当前源码（`zerg.RunForTest`）。
package main_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	zerg "github.com/Mr2109/zerg-swarm/core/cmd/zerg"
)

// t59Fake —— 合成主控：`POST /api/tasks` 收一条、`GET /api/tasks` 回 `tasks`（可变）。
type t59Fake struct {
	mu      sync.Mutex
	created []map[string]any
	tasks   []map[string]any
	nextID  string
	getFail bool
}

func (f *t59Fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/api/tasks":
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.created = append(f.created, body)
		id := f.nextID
		if id == "" {
			id = "task-合成-" + strconv.Itoa(len(f.created))
		}
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "status": "queued", "priority": 3, "type": "internal"})
	case r.Method == http.MethodGet && r.URL.Path == "/api/tasks":
		if f.getFail {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"炸了"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"items": f.tasks})
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/tasks/"):
		if f.getFail {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/api/tasks/")
		for _, t := range f.tasks {
			if t["id"] == id {
				_ = json.NewEncoder(w).Encode(t)
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"not found"}`))
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// t59Env —— 合成状态目录 + 合成主控端口（`ZERG_PORT` ⇒ `newClient()` 打到这里）。
func t59Env(t *testing.T, f *t59Fake) (state string) {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("合成主控 URL 解不开：%v", err)
	}
	_, port, _ := net.SplitHostPort(u.Host)
	state = t.TempDir()
	t.Setenv("ZERG_STATE_DIR", state)
	t.Setenv("ZERG_PORT", port)
	t.Setenv("ZERG_BY", "合成夹具")
	t.Setenv("ZERG_TOKEN", "") // 合成主控不看令牌；别让真令牌从环境漏进来
	return state
}

func t59Run(t *testing.T, argv ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	rc := zerg.RunForTest(argv, &out, &errb)
	return rc, out.String(), errb.String()
}

func t59Pool(t *testing.T, state string) []map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(state, "zerg-cli-gap-candidates.jsonl"))
	if err != nil {
		t.Fatalf("读不了池件：%v", err)
	}
	rows := []map[string]any{}
	for _, ln := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		var m map[string]any
		if uerr := json.Unmarshal([]byte(ln), &m); uerr != nil {
			t.Fatalf("池行不是 JSON：%v · %s", uerr, ln)
		}
		rows = append(rows, m)
	}
	return rows
}

func t59FileSHA(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("读不了 %s：%v", p, err)
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// TestGapIdeaAddSuggestionFields —— ① 七格落行；② 归一后同句 ⇒ 幂等 + seen=2（✗ 不新增行）。
func TestGapIdeaAddSuggestionFields(t *testing.T) {
	state := t59Env(t, &t59Fake{})

	rc, out, errb := t59Run(t, "gap", "idea", "add",
		"--symptom", "建议1：GAP IDEA 指纹归一（第一写法）",
		"--want", "建议1：GAP IDEA 指纹归一",
		"--why", "同句异写不该在池里长两行",
		"--anchor", "core/cmd/zerg/family_gap.go:6142",
		"--yes")
	if rc != 0 {
		t.Fatalf("add rc=%d（want 0）· stdout=%s · stderr=%s", rc, out, errb)
	}
	rows := t59Pool(t, state)
	if len(rows) != 1 {
		t.Fatalf("池行数 = %d（want 1）", len(rows))
	}
	r := rows[0]
	if r["want"] != "建议1：GAP IDEA 指纹归一" || r["why"] == "" || r["anchor"] != "core/cmd/zerg/family_gap.go:6142" {
		t.Fatalf("三格没落对：want=%v why=%v anchor=%v", r["want"], r["why"], r["anchor"])
	}
	if seen, ok := r["seen"].(float64); !ok || seen != 1 {
		t.Fatalf("seen = %v（want 1）", r["seen"])
	}
	fp, _ := r["fp"].(string)
	if len(fp) != 16 {
		t.Fatalf("fp = %q（want 16 位建议指纹）", fp)
	}
	for _, k := range []string{"task_id", "close_evidence", "merged_into"} {
		if _, has := r[k]; has {
			t.Fatalf("新行不该带 %q（omitempty）", k)
		}
	}
	oldFP := func(source, raw string) string {
		h := sha256.Sum256([]byte(source + "\x00" + raw))
		return hex.EncodeToString(h[:])[:12]
	}("human", r["raw"].(string))
	if fp == oldFP {
		t.Fatalf("给了 --want 仍走旧 fp（%s）⇒ 没生效", fp)
	}

	// 同句异写（全角冒号 → 半角 + 尾部句号 + 多空格）⇒ 同一个 fp ⇒ 幂等 0、不新增行、seen=2。
	rc, out, errb = t59Run(t, "gap", "idea", "add",
		"--symptom", "另一个症状（无关）",
		"--want", "  建议 1:  gap   idea 指纹归一。 ",
		"--anchor", "core/cmd/zerg/family_gap.go:6142",
		"--yes")
	if rc != 0 {
		t.Fatalf("幂等 add rc=%d（want 0）· stdout=%s · stderr=%s", rc, out, errb)
	}
	rows = t59Pool(t, state)
	if len(rows) != 1 {
		t.Fatalf("幂等后池行数 = %d（want 1 · 归一失效会把同句写成两行）", len(rows))
	}
	if seen, _ := rows[0]["seen"].(float64); seen != 2 {
		t.Fatalf("seen = %v（want 2）", rows[0]["seen"])
	}
}

// TestGapIdeaDispatch —— 派活：task 建出来（submitter_ref=cid）· 池行 dispatched + task_id。
func TestGapIdeaDispatch(t *testing.T) {
	f := &t59Fake{nextID: "task-t59-dispatch"}
	state := t59Env(t, f)

	if rc, _, e := t59Run(t, "gap", "idea", "add", "--symptom", "s1", "--want", "把建议派成任务", "--yes"); rc != 0 {
		t.Fatalf("前置 add rc=%d · %s", rc, e)
	}
	cid := t59Pool(t, state)[0]["cid"].(string)

	// ★ 2026-11-24（三阶证据闸）：**未核证**（无 verdict）⇒ 2，且池行不动。
	if rc, _, e := t59Run(t, "gap", "idea", "dispatch", cid, "--slice-id", "建议闭环", "--yes"); rc != 2 {
		t.Fatalf("未核证 dispatch rc=%d（want 2）· %s", rc, e)
	}
	// 核证为 verified（带证据三格）后才有资格派活。
	if rc, _, e := t59Run(t, "gap", "idea", "apply", cid, "--verdict", "verified",
		"--evidence", "E2:echo t59:0:判据用的人造证据读数", "--yes"); rc != 0 {
		t.Fatalf("前置 apply rc=%d · %s", rc, e)
	}

	// 缺 --yes ⇒ 2 且池行不动。
	if rc, _, _ := t59Run(t, "gap", "idea", "dispatch", cid, "--slice-id", "建议闭环"); rc != 2 {
		t.Fatalf("缺 --yes rc=%d（want 2）", rc)
	}
	// 缺 --slice-id ⇒ 2。
	if rc, _, _ := t59Run(t, "gap", "idea", "dispatch", cid, "--yes"); rc != 2 {
		t.Fatalf("缺 --slice-id rc=%d（want 2）", rc)
	}
	rc, out, errb := t59Run(t, "gap", "idea", "dispatch", cid, "--slice-id", "建议闭环", "--yes")
	if rc != 0 {
		t.Fatalf("dispatch rc=%d（want 0）· stdout=%s · stderr=%s", rc, out, errb)
	}
	if len(f.created) != 1 {
		t.Fatalf("合成主控收到 %d 条 task（want 1）", len(f.created))
	}
	body := f.created[0]
	if body["submitter_ref"] != cid {
		t.Fatalf("submitter_ref = %v（want %s）", body["submitter_ref"], cid)
	}
	if body["slice_id"] != "建议闭环" {
		t.Fatalf("slice_id = %v（want 建议闭环）", body["slice_id"])
	}
	if _, has := body["acceptance"]; !has {
		t.Fatalf("body 缺 acceptance ⇒ 服务端会拒（SLICE_MISSING_ACCEPTANCE）")
	}
	r := t59Pool(t, state)[0]
	if r["status"] != "dispatched" || r["task_id"] != "task-t59-dispatch" {
		t.Fatalf("池行 = status:%v task_id:%v（want dispatched/task-t59-dispatch）", r["status"], r["task_id"])
	}
	// 再派一次 ⇒ 幂等（不再建 task）。
	if rc, _, _ := t59Run(t, "gap", "idea", "dispatch", cid, "--slice-id", "建议闭环", "--yes"); rc != 0 {
		t.Fatalf("重复 dispatch rc=%d（want 0 幂等）", rc)
	}
	if len(f.created) != 1 {
		t.Fatalf("重复 dispatch 建了第 %d 条 task（幂等失效）", len(f.created))
	}
}

// TestGapIdeaSync —— 两路：task done ⇒ 池行 done + close_evidence；读不到 task ⇒ 8 且 sha 未变。
func TestGapIdeaSync(t *testing.T) {
	f := &t59Fake{}
	state := t59Env(t, f)

	if rc, _, e := t59Run(t, "gap", "idea", "add", "--symptom", "s1", "--want", "同步回来的那条", "--yes"); rc != 0 {
		t.Fatalf("前置 add rc=%d · %s", rc, e)
	}
	cid := t59Pool(t, state)[0]["cid"].(string)
	// ★ 2026-11-24（三阶证据闸）：派活前必须先核证为 verified。
	if rc, _, e := t59Run(t, "gap", "idea", "apply", cid, "--verdict", "verified",
		"--evidence", "E2:echo t59:0:判据用的人造证据读数", "--yes"); rc != 0 {
		t.Fatalf("前置 apply rc=%d · %s", rc, e)
	}
	if rc, _, e := t59Run(t, "gap", "idea", "dispatch", cid, "--slice-id", "建议闭环", "--yes"); rc != 0 {
		t.Fatalf("前置 dispatch rc=%d · %s", rc, e)
	}

	task1, _ := t59Pool(t, state)[0]["task_id"].(string)
	if task1 == "" {
		t.Fatalf("前置 dispatch 没写 task_id")
	}
	// 甲·task 还没 done ⇒ 0 且池行一个字节不改。
	f.tasks = []map[string]any{{"id": task1, "status": "running", "submitter_ref": cid}}
	poolPath := filepath.Join(state, "zerg-cli-gap-candidates.jsonl")
	sha0 := t59FileSHA(t, poolPath)
	if rc, _, e := t59Run(t, "gap", "idea", "sync", cid, "--yes"); rc != 0 {
		t.Fatalf("sync(未完成) rc=%d（want 0）· %s", rc, e)
	}
	if got := t59FileSHA(t, poolPath); got != sha0 {
		t.Fatalf("task 未 done 却改了池件")
	}

	// 乙·task done ⇒ 池行 done + close_evidence。
	f.tasks = []map[string]any{{"id": task1, "status": "done", "submitter_ref": cid}}
	rc, out, errb := t59Run(t, "gap", "idea", "sync", cid, "--yes")
	if rc != 0 {
		t.Fatalf("sync(done) rc=%d（want 0）· stdout=%s · stderr=%s", rc, out, errb)
	}
	r := t59Pool(t, state)[0]
	if r["status"] != "done" {
		t.Fatalf("池行 status = %v（want done）", r["status"])
	}
	ev, ok := r["close_evidence"].(map[string]any)
	if !ok {
		t.Fatalf("close_evidence 没写：%v", r["close_evidence"])
	}
	if cmd, _ := ev["cmd"].(string); !strings.HasPrefix(cmd, "zerg task show "+task1) || ev["rc"] != float64(0) || ev["sha16"] == "" {
		t.Fatalf("close_evidence = %v（want cmd/rc=0/sha16 齐）", ev)
	}
	if r["task_id"] != task1 {
		t.Fatalf("task_id 被改：%v", r["task_id"])
	}

	// 丙·读不到 task ⇒ 8 且**池行不改**（sha 逐字不变）。
	if rc, _, e := t59Run(t, "gap", "idea", "add", "--symptom", "s2", "--want", "对不上任务的那条", "--yes"); rc != 0 {
		t.Fatalf("第二行 add rc=%d · %s", rc, e)
	}
	cid2 := ""
	for _, row := range t59Pool(t, state) {
		if row["cid"] != cid {
			cid2 = row["cid"].(string)
		}
	}
	if cid2 == "" {
		t.Fatalf("没找到第二行")
	}
	// ★ 三阶证据闸：第二行同样要先核证才能派。
	if rc, _, e := t59Run(t, "gap", "idea", "apply", cid2, "--verdict", "verified",
		"--evidence", "E2:echo t59:0:判据用的人造证据读数", "--yes"); rc != 0 {
		t.Fatalf("第二行 apply rc=%d · %s", rc, e)
	}
	if rc, _, e := t59Run(t, "gap", "idea", "dispatch", cid2, "--slice-id", "建议闭环", "--yes"); rc != 0 {
		t.Fatalf("第二行 dispatch rc=%d · %s", rc, e)
	}
	// 主控只回第一行那条 ⇒ 第二行（task-t59-ghost）读不到。
	f.tasks = []map[string]any{{"id": task1, "status": "done", "submitter_ref": cid}}
	sha1 := t59FileSHA(t, poolPath)
	rc, out, errb = t59Run(t, "gap", "idea", "sync", cid2, "--yes")
	if rc != 8 {
		t.Fatalf("sync(读不到 task) rc=%d（want 8）· stdout=%s · stderr=%s", rc, out, errb)
	}
	if got := t59FileSHA(t, poolPath); got != sha1 {
		t.Fatalf("读不到 task 却改了池件（sha 变了）")
	}
	// 丁·主控读失败 ⇒ 8 且池行不改。
	f.getFail = true
	if rc, _, _ := t59Run(t, "gap", "idea", "sync", cid2, "--yes"); rc != 8 {
		t.Fatalf("sync(主控 500) rc=%d（want 8）", rc)
	}
	if got := t59FileSHA(t, poolPath); got != sha1 {
		t.Fatalf("主控读失败却改了池件")
	}
}

// TestGapIdeaAddTTLDays30 —— T65：`--ttl-days 30`（设计稿 §5 建议行档）⇒ 池行 ttl_days=30。
func TestGapIdeaAddTTLDays30(t *testing.T) {
	state := t59Env(t, &t59Fake{})
	rc, out, errb := t59Run(t, "gap", "idea", "add",
		"--symptom", "建议1：建议池 TTL 太短（要 30 天档）",
		"--ttl-days", "30",
		"--yes")
	if rc != 0 {
		t.Fatalf("add --ttl-days 30 rc=%d（want 0）· stdout=%s · stderr=%s", rc, out, errb)
	}
	rows := t59Pool(t, state)
	if len(rows) != 1 {
		t.Fatalf("池行数 = %d（want 1）", len(rows))
	}
	if got, _ := rows[0]["ttl_days"].(float64); got != 30 {
		t.Fatalf("ttl_days = %v（want 30 · 旗标没落进行）", rows[0]["ttl_days"])
	}

	// 非正整数 ⇒ 2 且池里不多行（值旗标的闭集面）。
	if rc, _, _ := t59Run(t, "gap", "idea", "add", "--symptom", "x", "--ttl-days", "0", "--yes"); rc != 2 {
		t.Fatalf("--ttl-days 0 rc=%d（want 2）", rc)
	}
	if rows = t59Pool(t, state); len(rows) != 1 {
		t.Fatalf("拒执后池行数 = %d（want 1 · 拒执不许落行）", len(rows))
	}
}

// TestGapIdeaAddTTLDaysDefault7 —— T65：不传 `--ttl-days` ⇒ **逐字节旧行**（ttl_days=7 · 键集/键序一个不动）。
func TestGapIdeaAddTTLDaysDefault7(t *testing.T) {
	state := t59Env(t, &t59Fake{})
	const raw = "建议1：默认档仍是 7 天"
	if rc, out, errb := t59Run(t, "gap", "idea", "add", "--symptom", raw, "--yes"); rc != 0 {
		t.Fatalf("add rc=%d（want 0）· stdout=%s · stderr=%s", rc, out, errb)
	}
	rows := t59Pool(t, state)
	if len(rows) != 1 {
		t.Fatalf("池行数 = %d（want 1）", len(rows))
	}
	r := rows[0]
	if got, _ := r["ttl_days"].(float64); got != 7 {
		t.Fatalf("ttl_days = %v（want 7 · 缺省必须保旧行为）", r["ttl_days"])
	}
	// 整行逐字节对拍：缺省档的键集与键序必须还是老那八个（多一格 = 旧行形状被改了）。
	b, err := os.ReadFile(filepath.Join(state, "zerg-cli-gap-candidates.jsonl"))
	if err != nil {
		t.Fatalf("读不了池件：%v", err)
	}
	got := strings.TrimRight(string(b), "\n")
	want := `{"cid":"` + r["cid"].(string) + `","source":"human","raw":"` + raw +
		`","created_at":"` + r["created_at"].(string) + `","ttl_days":7,"status":"pending","fp":"` +
		r["fp"].(string) + `","seen":1}`
	if got != want {
		t.Fatalf("缺省档池行不是旧行为：\n got=%s\nwant=%s", got, want)
	}
}
