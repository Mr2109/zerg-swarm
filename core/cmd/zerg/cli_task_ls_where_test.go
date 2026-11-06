// cli_task_ls_where_test.go —— `task ls --where` 的解析档回归牙（假绿：非法谓词静默返全量）。
//
// 病（2026-11-04 实测）：`--where 'slice_id~GE'`（不支持的 `~`）与 `--where 'slice_id'`（缺运算符）
// 都 **rc=0 并返回全量 391 条**；`--where 'nonsense_zzz = 1'` 也不报字段错。根因＝旧
// `filterRowsByWhere` 对 `strings.Cut` 失败的条目直接 `continue`（跳过这一格）⇒ 非法谓词
// 反而等于「不过滤」。调用方以为筛过了，统计全错。
//
// 判据五格（每格一枚牙）：
//
//	① 合法谓词仍照常筛（`status=done` ⇒ 只剩 2 条，且**真取了数**）；
//	② 不支持的运算符 ⇒ rc=2、stdout 0 字节、报话点名 `不支持运算符 ~`、**0 次请求**；
//	③ 缺运算符 ⇒ rc=2、stdout 0 字节、点名 `缺运算符`、0 次请求；
//	④ 不存在的字段 ⇒ rc=2、点名 `字段不存在: nonsense_zzz` 并列出可用字段、0 次请求；
//	⑤ 合法但空集 ⇒ **rc=0**、0 条（✗ 不许把合法空集误判成错误）；
//	⑥ 字段表读不到 ⇒ rc=8（不猜、不放行）。
//
// 落点：`package main` —— 够得着包级桥 `RunForTest = run`，也够得着 `taskLsFields`（⑥ 要把它置空）。
package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// whereTaskLsFixture —— 合成 `/api/tasks`：5 条，状态可辨（queued/done/failed）。
const whereTaskLsFixture = `{"tasks":[` +
	`{"id":"task-1","status":"queued","model":"m1","machine":"Mr2109","priority":"P10","description":"甲"},` +
	`{"id":"task-2","status":"queued","model":"m1","machine":"Mr2109","priority":"P10","description":"乙"},` +
	`{"id":"task-3","status":"done","model":"m2","machine":"edge-node","priority":"P20","description":"丙"},` +
	`{"id":"task-4","status":"done","model":"m2","machine":"edge-node","priority":"P20","description":"丁"},` +
	`{"id":"task-5","status":"failed","model":"m3","machine":"Mr2109","priority":"P30","description":"戊"}]}`

// whereTaskLsMaster 起一枚隔离主控（只认 `/api/tasks`），返回收到请求的计数器。
// 计数器是「**不执行查询**」的硬判据 —— 只看 rc 无法区分「先查再报错」与「解析档就拒」。
func whereTaskLsMaster(t *testing.T) *int32 {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ZERG_STATE_DIR", filepath.Join(home, ".zerg", "state"))
	var hits int32
	mux := http.NewServeMux()
	mux.HandleFunc("/api/tasks", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, whereTaskLsFixture)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	t.Setenv("ZERG_PORT", strings.TrimPrefix(srv.URL, "http://127.0.0.1:"))
	return &hits
}

// whereTaskLsRun 跑一次 `task ls --json id <extra…>`。
func whereTaskLsRun(t *testing.T, extra ...string) (stdout, stderr string, rc int) {
	t.Helper()
	argv := append([]string{"task", "ls", "--json", "id"}, extra...)
	var out, errb strings.Builder
	rc = RunForTest(argv, &out, &errb)
	return out.String(), errb.String(), rc
}

// whereTaskLsIDs 摊出包封里的 id（按返回序）。
func whereTaskLsIDs(t *testing.T, stdout string) []string {
	t.Helper()
	var env struct {
		Items []map[string]string `json:"items"`
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("`--json` 不是合法包封：%v · stdout=%q", err, stdout)
	}
	ids := make([]string, 0, len(env.Items))
	for _, it := range env.Items {
		ids = append(ids, it["id"])
	}
	return ids
}

// TestTaskLsWhere_ValidPredicateStillFilters —— 判据①：合法谓词照常筛，且真取了数。
func TestTaskLsWhere_ValidPredicateStillFilters(t *testing.T) {
	hits := whereTaskLsMaster(t)

	stdout, stderr, rc := whereTaskLsRun(t, "--where", "status=done")
	if rc != 0 {
		t.Fatalf("`--where status=done` 退码 %d（要 0）· stderr=%s", rc, stderr)
	}
	if got := strings.Join(whereTaskLsIDs(t, stdout), ","); got != "task-3,task-4" {
		t.Fatalf("`status=done` 应只剩 task-3,task-4，实得 %s · stdout=%s", got, stdout)
	}
	if n := atomic.LoadInt32(hits); n == 0 {
		t.Fatalf("合法谓词必须真取数，实得请求 0 次")
	}

	// 负控：两条谓词按 AND 叠加（别把多谓词退化成「只看第一条」）
	stdout, stderr, rc = whereTaskLsRun(t, "--where", "status=done", "--where", "model=m2")
	if rc != 0 {
		t.Fatalf("`--where status=done --where model=m2` 退码 %d（要 0）· stderr=%s", rc, stderr)
	}
	if got := strings.Join(whereTaskLsIDs(t, stdout), ","); got != "task-3,task-4" {
		t.Fatalf("两条谓词应按 AND 叠加（task-3,task-4），实得 %s · stdout=%s", got, stdout)
	}
}

// TestTaskLsWhere_UnsupportedOperatorIsUsageError —— 判据②：`~` ⇒ rc=2、零输出、零请求。
func TestTaskLsWhere_UnsupportedOperatorIsUsageError(t *testing.T) {
	hits := whereTaskLsMaster(t)

	stdout, stderr, rc := whereTaskLsRun(t, "--where", "slice_id~GE")
	if rc != exitUsage {
		t.Fatalf("不支持的运算符 `~` ⇒ 退码应 %d，实得 %d · stdout=%s · stderr=%s",
			exitUsage, rc, stdout, stderr)
	}
	if stdout != "" {
		t.Fatalf("用法错 ⇒ stdout 必须 0 字节（不许给全量），实得 %q", stdout)
	}
	if !strings.Contains(stderr, "不支持运算符") || !strings.Contains(stderr, "~") {
		t.Fatalf("报话要点名「不支持运算符 ~」，实得 %q", stderr)
	}
	if n := atomic.LoadInt32(hits); n != 0 {
		t.Fatalf("解析档就该拒 ⇒ 不许先取数再报错，实得请求 %d 次", n)
	}
}

// TestTaskLsWhere_MissingOperatorIsUsageError —— 判据③：裸字段（缺运算符）⇒ rc=2、零输出、零请求。
func TestTaskLsWhere_MissingOperatorIsUsageError(t *testing.T) {
	hits := whereTaskLsMaster(t)

	stdout, stderr, rc := whereTaskLsRun(t, "--where", "slice_id")
	if rc != exitUsage {
		t.Fatalf("缺运算符 ⇒ 退码应 %d，实得 %d · stdout=%s · stderr=%s",
			exitUsage, rc, stdout, stderr)
	}
	if stdout != "" {
		t.Fatalf("用法错 ⇒ stdout 必须 0 字节，实得 %q", stdout)
	}
	if !strings.Contains(stderr, "缺运算符") {
		t.Fatalf("报话要点名「缺运算符」，实得 %q", stderr)
	}
	if n := atomic.LoadInt32(hits); n != 0 {
		t.Fatalf("解析档就该拒 ⇒ 不许先取数再报错，实得请求 %d 次", n)
	}
}

// TestTaskLsWhere_UnknownFieldIsUsageError —— 判据④：不存在的字段 ⇒ rc=2、点名并列出可用字段。
func TestTaskLsWhere_UnknownFieldIsUsageError(t *testing.T) {
	hits := whereTaskLsMaster(t)

	stdout, stderr, rc := whereTaskLsRun(t, "--where", "nonsense_zzz = 1")
	if rc != exitUsage {
		t.Fatalf("不存在的字段 ⇒ 退码应 %d，实得 %d · stdout=%s · stderr=%s",
			exitUsage, rc, stdout, stderr)
	}
	if stdout != "" {
		t.Fatalf("用法错 ⇒ stdout 必须 0 字节，实得 %q", stdout)
	}
	for _, want := range []string{"字段不存在", "nonsense_zzz", "可用字段", "slice_id"} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("报话要含 %q（点名坏字段 + 列出可用字段），实得 %q", want, stderr)
		}
	}
	if n := atomic.LoadInt32(hits); n != 0 {
		t.Fatalf("解析档就该拒 ⇒ 不许先取数再报错，实得请求 %d 次", n)
	}
}

// TestTaskLsWhere_LegalButEmptyIsOK —— 判据⑤：合法谓词但无匹配 ⇒ **rc=0**、0 条。
// 这一格专防「拿结果条数猜谓词合法性」的修法：空集是正常结论，不是错误。
func TestTaskLsWhere_LegalButEmptyIsOK(t *testing.T) {
	hits := whereTaskLsMaster(t)

	stdout, stderr, rc := whereTaskLsRun(t, "--where", "status=nope_zzz")
	if rc != 0 {
		t.Fatalf("合法谓词命中 0 条 ⇒ 退码应 0（✗ 别当错误），实得 %d · stderr=%s", rc, stderr)
	}
	if ids := whereTaskLsIDs(t, stdout); len(ids) != 0 {
		t.Fatalf("应 0 条，实得 %d 条：%v · stdout=%s", len(ids), ids, stdout)
	}
	if n := atomic.LoadInt32(hits); n == 0 {
		t.Fatalf("合法谓词必须真取数（空集只能由过滤得出），实得请求 0 次")
	}
}

// TestTaskLsWhere_FieldTableUnreadableIsBlocked —— 判据⑥：字段表读不到 ⇒ rc=8、零输出、零请求。
func TestTaskLsWhere_FieldTableUnreadableIsBlocked(t *testing.T) {
	hits := whereTaskLsMaster(t)

	saved := taskLsFields
	taskLsFields = nil
	defer func() { taskLsFields = saved }()

	stdout, stderr, rc := whereTaskLsRun(t, "--where", "status=done")
	if rc != exitBlocked {
		t.Fatalf("字段表读不到 ⇒ 退码应 %d（BLOCKED），实得 %d · stdout=%s · stderr=%s",
			exitBlocked, rc, stdout, stderr)
	}
	// 框架在 `--json` 面会给一枚**错误包封**（error.kind=blocked），那是判据不是数据；
	// 硬判据是「一条任务都不许出」。
	if strings.Contains(stdout, "task-") {
		t.Fatalf("不给结论 ⇒ 不许出任何数据行，实得 %q", stdout)
	}
	if !strings.Contains(stderr, "字段表读不到") {
		t.Fatalf("报话要点名「字段表读不到」，实得 %q", stderr)
	}
	if n := atomic.LoadInt32(hits); n != 0 {
		t.Fatalf("判不了就不许取数，实得请求 %d 次", n)
	}
}

// TestTaskLsUnknownFlag_StateIsRejected —— 三格判据①：`--state` 是**共享值旗标名字表**上的旗标，
// 但 `task ls` 一个字都不读 ⇒ 修前被静默吞：rc=0 且返**全量**（P93 实测 461 条，status 全 queued），
// 对照 `--where status=done` 是 165 条 —— 拼错旗标拿到「看着筛过、实则全量」。
// 本格判：rc=2、stdout 0 字节、判词**逐字点名**未知旗标与可用旗标、**0 次请求**。
func TestTaskLsUnknownFlag_StateIsRejected(t *testing.T) {
	hits := whereTaskLsMaster(t)

	stdout, stderr, rc := whereTaskLsRun(t, "--state", "done")
	if rc != exitUsage {
		t.Fatalf("`--state` 是未声明旗标 ⇒ 退码应 %d（用法错），实得 %d · stdout=%s · stderr=%s",
			exitUsage, rc, stdout, stderr)
	}
	// `--json` 面框架会给一枚错误包封（error.kind=usage）—— 那是判据不是数据；
	// 硬判据是「一条任务都不许出」（0 字节那一档由矩阵格 `task/ls#未知旗标` 覆盖）。
	if strings.Contains(stdout, "task-") {
		t.Fatalf("不给结论 ⇒ 不许出任何数据行，实得 %q", stdout)
	}
	for _, want := range []string{
		`未知旗标 "--state"`,
		"本命令可用：--where/--limit/--offset/--out/--json",
		"⇒ 不执行",
	} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("报话要含 %q（点名未知旗标 + 可用旗标），实得 %q", want, stderr)
		}
	}
	if n := atomic.LoadInt32(hits); n != 0 {
		t.Fatalf("执行前就该拒 ⇒ 不许取数，实得请求 %d 次", n)
	}
}

// TestTaskLsUnknownFlag_WhereStillWorks —— 三格判据②（别误杀）：合法旗标形态 `--where status=done`
// 必须仍 rc=0 且**真筛**（不是「全量也算过」），并真取数。
func TestTaskLsUnknownFlag_WhereStillWorks(t *testing.T) {
	hits := whereTaskLsMaster(t)

	stdout, stderr, rc := whereTaskLsRun(t, "--where", "status=done")
	if rc != exitOK {
		t.Fatalf("`--where status=done` 退码应 0，实得 %d · stderr=%s", rc, stderr)
	}
	if got := strings.Join(whereTaskLsIDs(t, stdout), ","); got != "task-3,task-4" {
		t.Fatalf("`--where status=done` 应只回 done 两条，实得 %s · stdout=%s", got, stdout)
	}
	if n := atomic.LoadInt32(hits); n == 0 {
		t.Fatalf("合法用法必须真取数，实得请求 0 次")
	}
}

// TestTaskLsUnknownFlag_TypoIsRejected —— 三格判据③：连拼错（`--stat`）也 rc=2，✗ 静默忽略。
func TestTaskLsUnknownFlag_TypoIsRejected(t *testing.T) {
	whereTaskLsMaster(t)

	stdout, stderr, rc := whereTaskLsRun(t, "--stat", "done")
	if rc != exitUsage {
		t.Fatalf("`--stat` 拼错 ⇒ 退码应 %d，实得 %d · stdout=%s · stderr=%s", exitUsage, rc, stdout, stderr)
	}
	// `--json` 面框架会给一枚错误包封（error.kind=usage）—— 那是判据不是数据；
	// 硬判据是「一条任务都不许出」（0 字节那一档由矩阵格 `task/ls#未知旗标` 覆盖）。
	if strings.Contains(stdout, "task-") {
		t.Fatalf("不给结论 ⇒ 不许出任何数据行，实得 %q", stdout)
	}
	if !strings.Contains(stderr, "--stat") {
		t.Fatalf("报话要点名坏旗标 `--stat`，实得 %q", stderr)
	}
}
