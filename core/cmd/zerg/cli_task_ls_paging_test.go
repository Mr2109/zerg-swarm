// cli_task_ls_paging_test.go —— `task ls` 分页读数（count / total / has_more）与旧行为零回归的回归牙
// （缺口 `GAP-20261102-07`）。
//
// 判据四格（每一格都要有牙）：
//
//	① `--limit 3`（5 条里取 3）⇒ `count=3`（=limit）且 `has_more=true`、`total=5`；
//	② `--offset 2` ⇒ 跳过前 2 条（首行 = task-3）；`--offset 4 --limit 2` ⇒ 只剩 1 条、`has_more=false`；
//	③ `--limit 0` ⇒ **用法错退 2**、stdout 0 字节、报话点名（`0` 不是「不限」，要全量就不给旗标）；
//	   负控：`--limit -1` / `--offset -1` / `--limit x` 同样退 2（✗ 别把校验放宽成只拦 0）；
//	④ **旧行为零回归**：不给旗标 ⇒ 全量 5 条（`--json` 面 count=total=5、has_more=false；非 `--json`
//	   面表头 + 5 行，与改前逐字同口径）。
//
// 夹具全部合成：`HOME`/`ZERG_STATE_DIR` 重定向到临时目录，主控地址走进程内 `httptest`
// （`newSyntheticMaster` 设 `ZERG_PORT`），不碰任何真机状态。
package main_test

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	zerg "github.com/Mr2109/zerg-swarm/core/cmd/zerg"
)

// taskLsPagingFixture —— 合成 `/api/tasks`：5 条任务，id 逐条可辨（顺序 = 服务端返回序 ⇒ 分页可验）。
const taskLsPagingFixture = `{"tasks":[` +
	`{"id":"task-1","status":"queued","model":"m1","machine":"Mr2109","priority":"P10","description":"甲"},` +
	`{"id":"task-2","status":"queued","model":"m1","machine":"Mr2109","priority":"P10","description":"乙"},` +
	`{"id":"task-3","status":"done","model":"m2","machine":"edge-node","priority":"P20","description":"丙"},` +
	`{"id":"task-4","status":"done","model":"m2","machine":"edge-node","priority":"P20","description":"丁"},` +
	`{"id":"task-5","status":"failed","model":"m3","machine":"Mr2109","priority":"P30","description":"戊"}]}`

// taskLsPagingEnvelope —— 只看 items 与三格 meta 读数。
type taskLsPagingEnvelope struct {
	Items []map[string]string `json:"items"`
	Meta  struct {
		Count   int  `json:"count"`
		Total   int  `json:"total"`
		HasMore bool `json:"has_more"`
	} `json:"meta"`
}

// taskLsPagingServer 起一枚隔离的合成主控（只认 `/api/tasks`）。
func taskLsPagingServer(t *testing.T) *httptest.Server {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ZERG_STATE_DIR", filepath.Join(home, ".zerg", "state"))
	return newSyntheticMaster(t, map[string]string{"/api/tasks": taskLsPagingFixture})
}

// taskLsPagingRun 跑一次 `task ls --json id <extra…>`，返回 (包封, stdout, stderr, rc)。
func taskLsPagingRun(t *testing.T, extra ...string) (taskLsPagingEnvelope, string, string, int) {
	t.Helper()
	argv := append([]string{"task", "ls", "--json", "id"}, extra...)
	var out, errb strings.Builder
	rc := zerg.RunForTest(argv, &out, &errb)
	var env taskLsPagingEnvelope
	if rc == 0 {
		if err := json.Unmarshal([]byte(out.String()), &env); err != nil {
			t.Fatalf("`--json` 不是合法包封：%v · stdout=%s", err, out.String())
		}
	}
	return env, out.String(), errb.String(), rc
}

// taskLsPagingIDs 摊出本页 id（按返回序）。
func taskLsPagingIDs(env taskLsPagingEnvelope) []string {
	ids := make([]string, 0, len(env.Items))
	for _, it := range env.Items {
		ids = append(ids, it["id"])
	}
	return ids
}

// TestTaskLsPaging_LimitUnderTotal —— 判据①：limit 小于总数 ⇒ count==limit 且 has_more==true。
func TestTaskLsPaging_LimitUnderTotal(t *testing.T) {
	srv := taskLsPagingServer(t)
	defer srv.Close()

	env, stdout, _, rc := taskLsPagingRun(t, "--limit", "3")
	if rc != 0 {
		t.Fatalf("`task ls --limit 3` 退码 %d（要 0）", rc)
	}
	if env.Meta.Count != 3 || len(env.Items) != 3 {
		t.Fatalf("limit=3、总数 5 ⇒ 本页应 3 条，实得 count=%d items=%d · stdout=%s",
			env.Meta.Count, len(env.Items), stdout)
	}
	if env.Meta.Total != 5 {
		t.Fatalf("total 应为**匹配总数** 5（不是本页条数），实得 %d · stdout=%s", env.Meta.Total, stdout)
	}
	if !env.Meta.HasMore {
		t.Fatalf("5 条里只取 3 条 ⇒ has_more 必须 true，实得 false · stdout=%s", stdout)
	}
	if got := strings.Join(taskLsPagingIDs(env), ","); got != "task-1,task-2,task-3" {
		t.Fatalf("limit=3 应取前 3 条（task-1,2,3），实得 %s", got)
	}
}

// TestTaskLsPaging_OffsetSkipsFirstN —— 判据②：offset 跳过前 N 条（含「跳完只剩尾巴」的那一档）。
func TestTaskLsPaging_OffsetSkipsFirstN(t *testing.T) {
	srv := taskLsPagingServer(t)
	defer srv.Close()

	// offset=2：前两条被跳过 ⇒ 首行 task-3；本页 3 条、还有没有下一页 = false（3..5 已是尾巴）
	env, stdout, _, rc := taskLsPagingRun(t, "--offset", "2")
	if rc != 0 {
		t.Fatalf("`task ls --offset 2` 退码 %d（要 0）", rc)
	}
	if got := strings.Join(taskLsPagingIDs(env), ","); got != "task-3,task-4,task-5" {
		t.Fatalf("offset=2 应跳过前两条（task-3,4,5），实得 %s · stdout=%s", got, stdout)
	}
	if env.Meta.Count != 3 || env.Meta.Total != 5 || env.Meta.HasMore {
		t.Fatalf("offset=2 全取尾部 ⇒ count=3 total=5 has_more=false，实得 count=%d total=%d has_more=%t",
			env.Meta.Count, env.Meta.Total, env.Meta.HasMore)
	}

	// offset=2 & limit=2：只出 2 条，且后面还有 1 条 ⇒ has_more=true（两旗标必须**一起**生效）
	env2, stdout2, _, rc2 := taskLsPagingRun(t, "--offset", "2", "--limit", "2")
	if rc2 != 0 {
		t.Fatalf("`task ls --offset 2 --limit 2` 退码 %d（要 0）", rc2)
	}
	if got := strings.Join(taskLsPagingIDs(env2), ","); got != "task-3,task-4" {
		t.Fatalf("offset=2 limit=2 应为 task-3,4，实得 %s · stdout=%s", got, stdout2)
	}
	if env2.Meta.Count != 2 || env2.Meta.Total != 5 || !env2.Meta.HasMore {
		t.Fatalf("offset=2 limit=2 ⇒ count=2 total=5 has_more=true，实得 count=%d total=%d has_more=%t",
			env2.Meta.Count, env2.Meta.Total, env2.Meta.HasMore)
	}
}

// TestTaskLsPaging_LimitZeroIsUsageError —— 判据③：`--limit 0` ⇒ rc=2、stdout 0 字节、报话点名。
func TestTaskLsPaging_LimitZeroIsUsageError(t *testing.T) {
	srv := taskLsPagingServer(t)
	defer srv.Close()

	_, stdout, stderr, rc := taskLsPagingRun(t, "--limit", "0")
	if rc != 2 {
		t.Fatalf("`--limit 0` 是用法错 ⇒ 退码应 2，实得 %d · stdout=%s · stderr=%s", rc, stdout, stderr)
	}
	if stdout != "" {
		t.Fatalf("用法错 ⇒ stdout 必须 0 字节（不给结论），实得 %q", stdout)
	}
	if !strings.Contains(stderr, "--limit") || !strings.Contains(stderr, "正整数") {
		t.Fatalf("报话要点名 `--limit` 与「正整数」（✗ 静默当成 0 条或全量），实得 %q", stderr)
	}

	// 负控：别的坏值同样退 2 —— 别只拦 0 这一格
	//   ★ 负数用 `--limit=-1`（等号形）给：空格形 `--limit -1` 在**解析层**就被当成「值看起来像旗标」
	//   而拦成 `rc=2 未知旗标 "-1"`（同样不给结论，但报话不经本命令）—— 两条路都退 2，断言各自的口径。
	for _, tc := range []struct {
		name string
		argv []string
		want string
	}{
		{"limit 负数", []string{"--limit=-1"}, "正整数"},
		{"limit 空值", []string{"--limit="}, "正整数"},
		{"limit 非数", []string{"--limit", "x"}, "正整数"},
		{"offset 负数", []string{"--offset=-1"}, "非负整数"},
		{"offset 空值", []string{"--offset="}, "非负整数"},
		{"offset 非数", []string{"--offset", "x"}, "非负整数"},
		{"limit 空格形负数（解析层拦）", []string{"--limit", "-1"}, "未知旗标"},
	} {
		_, out, errb, rc := taskLsPagingRun(t, tc.argv...)
		if rc != 2 {
			t.Fatalf("%s ⇒ 退码应 2，实得 %d · stderr=%s", tc.name, rc, errb)
		}
		if out != "" {
			t.Fatalf("%s ⇒ stdout 必须 0 字节，实得 %q", tc.name, out)
		}
		if !strings.Contains(errb, tc.want) {
			t.Fatalf("%s ⇒ 报话要含 %q，实得 %q", tc.name, tc.want, errb)
		}
	}
}

// TestTaskLsPaging_NoFlagsKeepsFullList —— 判据④：不给旗标 ⇒ 全量（旧行为零回归）。
func TestTaskLsPaging_NoFlagsKeepsFullList(t *testing.T) {
	srv := taskLsPagingServer(t)
	defer srv.Close()

	env, stdout, _, rc := taskLsPagingRun(t)
	if rc != 0 {
		t.Fatalf("`task ls` 退码 %d（要 0）", rc)
	}
	if env.Meta.Count != 5 || len(env.Items) != 5 || env.Meta.Total != 5 {
		t.Fatalf("不给旗标 ⇒ 全量 5 条（count=total=5），实得 count=%d items=%d total=%d · stdout=%s",
			env.Meta.Count, len(env.Items), env.Meta.Total, stdout)
	}
	if env.Meta.HasMore {
		t.Fatalf("全量给完 ⇒ has_more 必须 false，实得 true · stdout=%s", stdout)
	}
	if got := strings.Join(taskLsPagingIDs(env), ","); got != "task-1,task-2,task-3,task-4,task-5" {
		t.Fatalf("全量应逐条按原序出 5 条，实得 %s", got)
	}

	// 非 `--json` 面：表头 + 5 行（与改前的 TSV 口径一致 ⇒ 页大小没被悄悄收窄）
	var out, errb strings.Builder
	if rc := zerg.RunForTest([]string{"task", "ls"}, &out, &errb); rc != 0 {
		t.Fatalf("`task ls`（非 --json）退码 %d（要 0）· stderr=%s", rc, errb.String())
	}
	lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	if len(lines) != 6 {
		t.Fatalf("非 --json ⇒ 表头 + 5 行 = 6 行，实得 %d 行 · stdout=%q", len(lines), out.String())
	}
}

// taskLsStatusLabelFixture —— D18 夹具：在册七态 + 一枚**未登记**状态（未知必须直出英文）。
const taskLsStatusLabelFixture = `{"tasks":[` +
	`{"id":"task-q","status":"queued","description":"q"},` +
	`{"id":"task-p","status":"paused","description":"p"},` +
	`{"id":"task-d","status":"done","description":"d"},` +
	`{"id":"task-c","status":"cancelled","description":"c"},` +
	`{"id":"task-f","status":"failed","description":"f"},` +
	`{"id":"task-r","status":"running","description":"r"},` +
	`{"id":"task-w","status":"waiting_retry","description":"w"},` +
	`{"id":"task-x","status":"mystery_state","description":"x"}]}`

// taskLsStatusLabelServer 起一枚只认 `/api/tasks` 的隔离合成主控（HOME / 状态目录重定向）。
func taskLsStatusLabelServer(t *testing.T) *httptest.Server {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ZERG_STATE_DIR", filepath.Join(home, ".zerg", "state"))
	return newSyntheticMaster(t, map[string]string{"/api/tasks": taskLsStatusLabelFixture})
}

// TestTaskLsStatusLabel_HumanFaceBilingual —— D18 正控：人面 status 列 `英文（中文）`；未知直出英文。
func TestTaskLsStatusLabel_HumanFaceBilingual(t *testing.T) {
	srv := taskLsStatusLabelServer(t)
	defer srv.Close()
	var out, errb strings.Builder
	if rc := zerg.RunForTest([]string{"task", "ls"}, &out, &errb); rc != 0 {
		t.Fatalf("`task ls` 退码 %d（要 0）· stderr=%s", rc, errb.String())
	}
	want := []string{"queued（排队）", "paused（暂停）", "done（完成）", "cancelled（已取消）",
		"failed（失败）", "running（运行中）", "waiting_retry（等重试）", "mystery_state"}
	lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	if len(lines) != len(want)+1 {
		t.Fatalf("人面应为表头 + %d 行，实得 %d 行 · stdout=%q", len(want), len(lines)-1, out.String())
	}
	for i, w := range want {
		cols := strings.Split(lines[i+1], "\t")
		if len(cols) < 2 || cols[1] != w {
			t.Fatalf("第 %d 行 status 列应为 %q，实得 %q · 整行=%q", i+1, w, cols[1], lines[i+1])
		}
	}
	if last := lines[len(lines)-1]; strings.Contains(last, "（") {
		t.Fatalf("未登记状态被编了中文释义（✗ 未知直出英文）：%q", last)
	}
}

// TestTaskLsStatusLabel_JSONStaysRaw —— D18 机读面：`--json` 的 status 仍是英文原值（一字节不改）。
func TestTaskLsStatusLabel_JSONStaysRaw(t *testing.T) {
	srv := taskLsStatusLabelServer(t)
	defer srv.Close()
	var out, errb strings.Builder
	if rc := zerg.RunForTest([]string{"task", "ls", "--json", "id,status"}, &out, &errb); rc != 0 {
		t.Fatalf("`task ls --json id,status` 退码 %d（要 0）· stderr=%s", rc, errb.String())
	}
	var env taskLsPagingEnvelope
	if err := json.Unmarshal([]byte(out.String()), &env); err != nil {
		t.Fatalf("包封不是合法 JSON：%v · stdout=%s", err, out.String())
	}
	want := map[string]string{
		"task-q": "queued", "task-p": "paused", "task-d": "done", "task-c": "cancelled",
		"task-f": "failed", "task-r": "running", "task-w": "waiting_retry", "task-x": "mystery_state",
	}
	if len(env.Items) != len(want) {
		t.Fatalf("`--json` 应出 %d 条，实得 %d", len(want), len(env.Items))
	}
	for _, it := range env.Items {
		if got, ok := want[it["id"]]; !ok || it["status"] != got {
			t.Fatalf("`--json` 的 status 必须仍是英文原值：id=%q 期望 %q，实得 %q", it["id"], got, it["status"])
		}
	}
	if strings.Contains(out.String(), "（") {
		t.Fatalf("`--json` 里出现人面释义 ⇒ 机读面被污染：%s", out.String())
	}
}
