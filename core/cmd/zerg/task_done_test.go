package main

// task_done_test.go —— `zerg task done` 的五组口径（缺口 GAP-20261027-01 ·
// 设计-task-done写入面-20261104 §2.2–§2.8）。
//
// 五组（开工单逐条）：
//
//	① queued → done 成功，且 done_evidence 真落在盘上（kind/machine/expected_rc/anchor/after 逐格）；
//	② running → done 被拒，判词点名 in_flight；
//	③ 非法证据（缺 reading）⇒ rc=2，且**一字节不落账**；
//	④ 重复 done 幂等（同指纹 0 变；异指纹 2 = evidence_conflict）；
//	⑤ cancelled → done 被拒（state_cancelled）。
//
// 每格都跑**真二进制**（`tdBinary`：本包 `go build .` 现编）+ **临时账**（t.TempDir）+
// **死端口**（ZERG_PORT 指一个刚释放的端口 ⇒ 主控「不在」，落账闸放行）。
// ★ 绝不对真任务账做写入：每格的 ZERG_STATE_DIR 都是 t.TempDir()。

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/api"
)

// 被测二进制：本包的 `go build .`（一次，全格共用）。
// ★ 不用现成 bin/zerg：那是上一版制品，测不到本刀的代码。
var (
	tdBinOnce sync.Once
	tdBinPath string
	tdBinErr  error
)

func tdBinary(t *testing.T) string {
	t.Helper()
	tdBinOnce.Do(func() {
		// （误报销案 · 2026-11-05）这里 `return` 只退**Once 闭包**：err 存进 tdBinErr，
		// 闭包外统一 t.Fatalf ⇒ 建不起/编不出即红，不是「缺件即绿」。
		dir, err := os.MkdirTemp("", "zerg-taskdone-")
		if err != nil {
			tdBinErr = err
			return
		}
		tdBinPath = filepath.Join(dir, "zerg")
		cmd := exec.Command("go", "build", "-o", tdBinPath, ".")
		var eb strings.Builder
		cmd.Stderr = &eb
		if err := cmd.Run(); err != nil {
			tdBinErr = fmt.Errorf("%w · %s", err, eb.String())
		}
	})
	if tdBinErr != nil {
		t.Fatalf("构建被测二进制失败（go build .）：%v", tdBinErr)
	}
	return tdBinPath
}

// tdEnv —— 临时状态目录 + 一个「没人听」的端口（主控不在的那一态）。
func tdEnv(t *testing.T) (dir, port string) {
	t.Helper()
	dir = t.TempDir()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("拿不到空闲端口：%v", err)
	}
	port = fmt.Sprint(ln.Addr().(*net.TCPAddr).Port)
	_ = ln.Close() // 立刻释放 ⇒ 这个端口上没人听
	return dir, port
}

// tdSeed —— 写一份最小账（只放本格要用的那一件）。
func tdSeed(t *testing.T, dir, body string) string {
	t.Helper()
	p := filepath.Join(dir, "zerg-tasks.json")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatalf("铺临时账失败：%v", err)
	}
	return p
}

// tdRun —— 跑真二进制（env 钉死临时账 + 死端口 + 固定主机名）。
func tdRun(t *testing.T, dir, port string, args ...string) (int, string, string) {
	t.Helper()
	bin := tdBinary(t)
	cmd := exec.Command(bin, args...)
	cmd.Env = append(os.Environ(),
		"ZERG_STATE_DIR="+dir,
		"ZERG_PORT="+port,
		"ZERG_HOST=testhost",
	)
	var ob, eb strings.Builder
	cmd.Stdout = &ob
	cmd.Stderr = &eb
	err := cmd.Run()
	rc := 0
	if err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("跑不起 %s %v：%v", bin, args, err)
		}
		rc = ee.ExitCode()
	}
	return rc, ob.String(), eb.String()
}

// tdRead —— 读回盘上的账（无类型树 ⇒ 能看「有没有多出 closed_*」）。
func tdRead(t *testing.T, dir string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "zerg-tasks.json"))
	if err != nil {
		t.Fatalf("读账失败：%v", err)
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil {
		t.Fatalf("账不是合法 JSON：%v", err)
	}
	return doc
}

// tdTask —— 从 history 里取回一件（done 之后它必在 history）。
func tdTask(t *testing.T, doc map[string]any, id string) map[string]any {
	t.Helper()
	h, _ := doc["history"].(map[string]any)
	m, ok := h[id].(map[string]any)
	if !ok {
		t.Fatalf("history 里没有 %q（落账没发生？）· history=%v", id, h)
	}
	return m
}

// tdSHA —— 盘上账的 sha256（幂等/拒执格用它证明「一字节未改」）。
func tdSHA(t *testing.T, dir string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "zerg-tasks.json"))
	if err != nil {
		t.Fatalf("读账失败：%v", err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

const tdQueuedLedger = `{"schema":1,"queue":[{"id":"t-queued","status":"queued","description":"真做完的活","slice_id":"s-1","acceptance":["` + "`zerg task show t-queued`" + ` 输出 status=queued"]}],"history":{},"running":{},"waiting":{},"saved_at":"2026-11-04T00:00:00Z"}`

const tdRunningLedger = `{"schema":1,"queue":[],"history":{},"running":{"t-run":{"id":"t-run","status":"running","description":"在飞的件"}},"waiting":{},"saved_at":"2026-11-04T00:00:00Z"}`

const tdCancelledLedger = `{"schema":1,"queue":[],"history":{"t-can":{"id":"t-can","status":"cancelled","closed_reason":"abandoned","closed_note":"已完成·证据见判定表"}},"running":{},"waiting":{},"saved_at":"2026-11-04T00:00:00Z"}`

// tdWitness —— 铺一件「可提交证的只读目标」（`ls <path>` 的真跑读数就是它自己）。
//
// ★ 这些格原先拿 `zerg task show …` 当证据：主控停着时它 rc=12、主控在跑时 rc=1 ——
// 也就是说**从来没真跑过**（正是 GAP-20261105-07 的病根）。现在强锚要真跑，证据就得真能跑。
func tdWitness(t *testing.T, dir string) string {
	t.Helper()
	p := filepath.Join(dir, "witness.txt")
	if err := os.WriteFile(p, []byte("done-7f3a\n"), 0o600); err != nil {
		t.Fatalf("铺见证件失败：%v", err)
	}
	return p
}

// ① queued → done：成功，且 done_evidence 逐格落盘；closed_* 一个都不许出现。
func TestTaskDone_QueuedToDone(t *testing.T) {
	dir, port := tdEnv(t)
	tdSeed(t, dir, tdQueuedLedger)
	w := tdWitness(t, dir)

	rc, out, errOut := tdRun(t, dir, port, "task", "done", "t-queued",
		"--evidence", "cmd=ls "+w+" · rc=0 · reading="+w,
		"--expect", "0", "--confirm", "testhost", "--yes")
	if rc != 0 {
		t.Fatalf("queued→done 要 rc=0，得到 %d · stdout=%s · stderr=%s", rc, out, errOut)
	}
	if !strings.Contains(out, "done") {
		t.Errorf("stdout 要报结局 done：%s", out)
	}

	doc := tdRead(t, dir)
	if q, _ := doc["queue"].([]any); len(q) != 0 {
		t.Errorf("done 之后 queue 要空，剩 %d 件", len(q))
	}
	task := tdTask(t, doc, "t-queued")
	if got := fmt.Sprint(task["status"]); got != "done" {
		t.Fatalf("status 要 done，得到 %q", got)
	}
	ev, ok := task["done_evidence"].(map[string]any)
	if !ok {
		t.Fatalf("done_evidence 没落盘：%v", task)
	}
	for _, k := range []string{"kind", "at", "machine", "expected_rc", "anchor", "before", "after"} {
		if _, ok := ev[k]; !ok {
			t.Errorf("done_evidence 缺第 %q 格（§2.5 七格一个不少）", k)
		}
	}
	if fmt.Sprint(ev["kind"]) != "manual" {
		t.Errorf("kind 要 manual（手报件不进自动化完成率分母），得到 %q", ev["kind"])
	}
	if fmt.Sprint(ev["machine"]) != "testhost" {
		t.Errorf("machine 要 testhost，得到 %q", ev["machine"])
	}
	if fmt.Sprint(ev["expected_rc"]) != "0" {
		t.Errorf("expected_rc 要 0，得到 %q", ev["expected_rc"])
	}
	if fmt.Sprint(ev["anchor"]) != "strong" {
		t.Errorf("真跑相符 ⇒ 锚要 strong（GAP-20261105-07），得到 %q", fmt.Sprint(ev["anchor"]))
	}
	after, _ := ev["after"].(map[string]any)
	if fmt.Sprint(after["reading"]) != w {
		t.Errorf("after.reading 要逐字落盘，得到 %q", fmt.Sprint(after["reading"]))
	}
	// 病根复检：done **绝不写 closed_***（closed_reason 闭集是「撤下」语义）。
	for _, k := range []string{"closed_at", "closed_by", "closed_reason", "closed_note"} {
		if _, bad := task[k]; bad {
			t.Errorf("done 写入了 %q —— closed_* 是「撤下」语义，混用正是病根", k)
		}
	}
	if fmt.Sprint(task["completed_at"]) == "" {
		t.Errorf("completed_at 要落（耗时要算）")
	}
}

// ② running → done：拒，判词点名 in_flight，盘上一字节未改。
func TestTaskDone_RunningInFlight(t *testing.T) {
	dir, port := tdEnv(t)
	tdSeed(t, dir, tdRunningLedger)
	before := tdSHA(t, dir)
	w := tdWitness(t, dir)

	rc, _, errOut := tdRun(t, dir, port, "task", "done", "t-run",
		"--evidence", "cmd=ls "+w+" · rc=0 · reading="+w,
		"--confirm", "testhost", "--yes")
	if rc != 2 {
		t.Fatalf("running 前态要 rc=2，得到 %d · stderr=%s", rc, errOut)
	}
	if !strings.Contains(errOut, "in_flight") {
		t.Errorf("判词要点名 in_flight：%s", errOut)
	}
	if tdSHA(t, dir) != before {
		t.Errorf("被拒的路径**一字节都不许改账**")
	}
}

// ③ 非法证据（缺 reading）：rc=2，一字节不落账。
func TestTaskDone_BadEvidenceMissingReading(t *testing.T) {
	dir, port := tdEnv(t)
	tdSeed(t, dir, tdQueuedLedger)
	before := tdSHA(t, dir)

	rc, _, errOut := tdRun(t, dir, port, "task", "done", "t-queued",
		"--evidence", "cmd=zerg task show t-queued · rc=0",
		"--confirm", "testhost", "--yes")
	if rc != 2 {
		t.Fatalf("缺 reading 要 rc=2，得到 %d · stderr=%s", rc, errOut)
	}
	if !strings.Contains(errOut, "reading") {
		t.Errorf("判词要点名缺的那一格 reading：%s", errOut)
	}
	if tdSHA(t, dir) != before {
		t.Errorf("证据不全的路径**一字节都不许改账**")
	}

	// rc 与期望退码不一致 ⇒ 同样退 2、同样不落账（§2.3 防刷绿 E1）。
	rc2, _, err2 := tdRun(t, dir, port, "task", "done", "t-queued",
		"--evidence", "cmd=zerg task show t-queued · rc=1 · reading=t-queued 失败",
		"--expect", "0", "--confirm", "testhost", "--yes")
	if rc2 != 2 || !strings.Contains(err2, "evidence_rc_mismatch") {
		t.Fatalf("rc=1 vs 期望 0 ⇒ 要 rc=2 + evidence_rc_mismatch，得到 %d · %s", rc2, err2)
	}
	if tdSHA(t, dir) != before {
		t.Errorf("rc 不符的路径**一字节都不许改账**")
	}
}

// ④ 重复 done：同指纹 0 变（rc=0 · already_done）；异指纹 2（evidence_conflict）。
func TestTaskDone_Idempotent(t *testing.T) {
	dir, port := tdEnv(t)
	tdSeed(t, dir, tdQueuedLedger)
	w := tdWitness(t, dir)
	ev := "cmd=ls " + w + " · rc=0 · reading=" + w

	rc, _, errOut := tdRun(t, dir, port, "task", "done", "t-queued",
		"--evidence", ev, "--confirm", "testhost", "--yes")
	if rc != 0 {
		t.Fatalf("首跑要 rc=0，得到 %d · %s", rc, errOut)
	}
	after1 := tdSHA(t, dir)

	rc2, out2, err2 := tdRun(t, dir, port, "task", "done", "t-queued",
		"--evidence", ev, "--confirm", "testhost", "--yes")
	if rc2 != 0 {
		t.Fatalf("同证据重跑要 rc=0（幂等），得到 %d · %s", rc2, err2)
	}
	if !strings.Contains(out2, "already_done") {
		t.Errorf("重跑的结局字段要 already_done：%s", out2)
	}
	if after1 != tdSHA(t, dir) {
		t.Errorf("同指纹重跑必须 0 变（账 sha 变了）")
	}

	rc3, _, err3 := tdRun(t, dir, port, "task", "done", "t-queued",
		"--evidence", "cmd=wc -l "+w+" · rc=0 · reading="+w,
		"--confirm", "testhost", "--yes")
	if rc3 != 2 {
		t.Fatalf("异指纹要 rc=2，得到 %d · %s", rc3, err3)
	}
	if !strings.Contains(err3, "evidence_conflict") {
		t.Errorf("异指纹判词要点名 evidence_conflict：%s", err3)
	}
	if after1 != tdSHA(t, dir) {
		t.Errorf("异指纹不许覆盖已落账的证据（账 sha 变了）")
	}
}

// ⑤ cancelled → done：拒（state_cancelled），一字节未改。
func TestTaskDone_CancelledRejected(t *testing.T) {
	dir, port := tdEnv(t)
	tdSeed(t, dir, tdCancelledLedger)
	before := tdSHA(t, dir)
	w := tdWitness(t, dir)

	rc, _, errOut := tdRun(t, dir, port, "task", "done", "t-can",
		"--evidence", "cmd=ls "+w+" · rc=0 · reading="+w,
		"--confirm", "testhost", "--yes")
	if rc != 2 {
		t.Fatalf("cancelled 前态要 rc=2，得到 %d · stderr=%s", rc, errOut)
	}
	if !strings.Contains(errOut, "state_cancelled") {
		t.Errorf("判词要点名 state_cancelled：%s", errOut)
	}
	if tdSHA(t, dir) != before {
		t.Errorf("被拒的路径**一字节都不许改账**")
	}
}

// ⑥ 唯一写者闸：主控在跑（端口上有人听）⇒ rc=8 · core_running，一字节未改。
func TestTaskDone_CoreRunningRefused(t *testing.T) {
	dir, _ := tdEnv(t)
	tdSeed(t, dir, tdQueuedLedger)
	before := tdSHA(t, dir)
	w := tdWitness(t, dir)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	_, port, err := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatalf("拆 httptest 端口失败：%v", err)
	}

	rc, _, errOut := tdRun(t, dir, port, "task", "done", "t-queued",
		"--evidence", "cmd=ls "+w+" · rc=0 · reading="+w,
		"--confirm", "testhost", "--yes")
	if rc != 8 {
		t.Fatalf("主控在跑要 rc=8，得到 %d · stderr=%s", rc, errOut)
	}
	if !strings.Contains(errOut, "core_running") {
		t.Errorf("判词要点名 core_running：%s", errOut)
	}
	if tdSHA(t, dir) != before {
		t.Errorf("拒执路径**一字节都不许改账**")
	}
}

// ⑦ `--help` 面：三格格式写清 ＋ 同三条合格样例（与 api.DoneEvidenceSamples 逐字同一份）。
func TestTaskDoneHelpCarriesEvidenceSamples(t *testing.T) {
	var c *command
	for _, x := range catalog() {
		if joinPath(x.path) == "task done" {
			c = x
			break
		}
	}
	if c == nil {
		t.Fatal("命令树里没有 task done")
	}
	var buf bytes.Buffer
	if rc := cmdUsageHelp(c, &buf); rc != 0 {
		t.Fatalf("`task done --help` 要退 0，得 %d", rc)
	}
	out := buf.String()
	if !strings.Contains(out, "cmd=… · rc=… · reading=…") {
		t.Errorf("`--help` 没写清三格格式：%s", out)
	}
	for i, s := range api.DoneEvidenceSamples {
		if !strings.Contains(out, s) {
			t.Errorf("`--help` 缺第 %d 条合格样例：%s", i+1, s)
		}
	}
}
