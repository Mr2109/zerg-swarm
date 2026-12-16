// task_submit_depends_on_test.go —— `task submit --depends-on` 的**提交侧存在性预检**
// （缺口 `GAP-20261029-10`）三态回归。
//
// 落点与同族一致：`package main_test` + `runCapture`（跑**当前源码**行为）· 全部合成盘面：
// 主控由 `httptest` 起在本机随机端口（**不碰生产 8580** · 用完即关），账 = 合成主控内存里的
// 任务表（**不写真账**）。
//
// 判据（逐条对缺口）：
//
//	① 依赖**存在** ⇒ 照常发单（rc=0 · POST 恰好 1 次 · 账上有这笔）
//	② 依赖**不存在** ⇒ rc=2 · 逐项点名（每个悬空片各一行）· **POST 0 次**（没落账）
//	③ 片表**读不到** ⇒ rc=8（✗ 不默认为空 ⇒ ✗ 不当成「全都存在」、也 ✗ 不当成「全都悬空」）
//	④ 没给 `--depends-on` ⇒ **不读片表**（保住既有契约：dry-run/普通发单零多余往返）
package main_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// depProbe 合成主控的记账面：GET 片表几次、POST 发单几次、发单体都是什么。
type depProbe struct {
	mu    sync.Mutex
	board []map[string]any // GET /api/tasks 回的任务表
	gets  int
	posts []string
}

func (p *depProbe) snapshot() (int, []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.gets, append([]string(nil), p.posts...)
}

// startDepProbe 起合成主控并把 `ZERG_PORT` 指过去（命令面据此拼 base URL）。
// boardReadable=false 时 GET 直接 500 —— 造「片表读不到」那一态。
func startDepProbe(t *testing.T, board []map[string]any, boardReadable bool) *depProbe {
	t.Helper()
	p := &depProbe{board: board}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/tasks" {
			http.NotFound(w, r)
			return
		}
		switch r.Method {
		case http.MethodGet:
			if !boardReadable {
				w.WriteHeader(http.StatusInternalServerError)
				fmt.Fprint(w, `{"error":{"message":"state unreadable","type":"STATE_UNREADABLE"}}`)
				return
			}
			p.mu.Lock()
			p.gets++
			payload := map[string]any{"tasks": p.board, "count": len(p.board)}
			p.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(payload)
		case http.MethodPost:
			b, _ := io.ReadAll(r.Body)
			p.mu.Lock()
			p.posts = append(p.posts, string(b))
			p.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			fmt.Fprint(w, `{"id":"synthetic-task-1","status":"queued"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv("ZERG_PORT", strconv.Itoa(srv.Listener.Addr().(*net.TCPAddr).Port))
	return p
}

// sliceTask 造一条「板上已有」的任务快照（只有这两格是预检要的）。
func sliceTask(sliceID string, dependsOn ...string) map[string]any {
	return map[string]any{"id": "synthetic-" + sliceID, "slice_id": sliceID, "depends_on": dependsOn}
}

// TestTaskSubmitDependsOnExists —— ① 依赖存在 ⇒ rc=0，照常落账（POST 1 次）。
func TestTaskSubmitDependsOnExists(t *testing.T) {
	p := startDepProbe(t, []map[string]any{sliceTask("S3"), sliceTask("S1")}, true)

	rc, _, stderr := runCapture("task", "submit",
		"--desc", "依赖存在 ⇒ 照常发单", "--slice-id", "S3", "--depends-on", "S1",
		"--acceptance", "true", "--yes", "--step", "do: 合成", "--step", "check: test 1 -eq 1", "--step", "done: 合成")
	if rc != 0 {
		t.Fatalf("① 依赖存在应当照常发单（rc=0），实得 rc=%d\nstderr:\n%s", rc, stderr)
	}
	_, posts := p.snapshot()
	if len(posts) != 1 {
		t.Fatalf("① 应当恰好 POST 1 次（账上有这一笔），实得 %d 次", len(posts))
	}
	if !strings.Contains(posts[0], `"S1"`) {
		t.Fatalf("① 发单体应带上 depends_on:S1，实得：%s", posts[0])
	}
	if strings.Contains(stderr, "不存在") {
		t.Fatalf("① 依赖存在时不该出现「不存在」判词：%s", stderr)
	}
}

// TestTaskSubmitDependsOnDangling —— ② 有悬空 ⇒ rc=2、逐项点名、POST 0 次（没落账）。
// 顺带判「最接近的片名」建议：S1 对板上 S10 的距离为 1 ⇒ 必须点出 S10。
func TestTaskSubmitDependsOnDangling(t *testing.T) {
	p := startDepProbe(t, []map[string]any{sliceTask("S3"), sliceTask("S10")}, true)

	rc, _, stderr := runCapture("task", "submit",
		"--desc", "悬空依赖 ⇒ 不落账", "--slice-id", "S3",
		"--depends-on", "S1", "--depends-on", "NOPE-ZZ",
		"--acceptance", "true", "--yes", "--step", "do: 合成", "--step", "check: test 1 -eq 1", "--step", "done: 合成")
	if rc != 2 {
		t.Fatalf("② 悬空依赖应退 2，实得 rc=%d\nstderr:\n%s", rc, stderr)
	}
	for _, want := range []string{
		`片 "S1" 不存在`,      // 逐项点名第一枚
		`片 "NOPE-ZZ" 不存在`, // 逐项点名第二枚（不短路）
		`最接近的片名 "S10"`,    // 可选建议：最近的真实片名
		"不提交、不落账",
	} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("② 判词缺 %q\nstderr:\n%s", want, stderr)
		}
	}
	if gets, posts := p.snapshot(); gets != 1 || len(posts) != 0 {
		t.Fatalf("② 应当只读片表 1 次、**不发单**（POST 0 次），实得 gets=%d posts=%d", gets, len(posts))
	}
}

// TestTaskSubmitDependsOnBoardUnreadable —— ③ 片表读不到 ⇒ rc=8，且不发单。
func TestTaskSubmitDependsOnBoardUnreadable(t *testing.T) {
	p := startDepProbe(t, nil, false)

	rc, _, stderr := runCapture("task", "submit",
		"--desc", "片表读不到", "--slice-id", "S3", "--depends-on", "S1",
		"--acceptance", "true", "--yes", "--step", "do: 合成", "--step", "check: test 1 -eq 1", "--step", "done: 合成")
	if rc != 8 {
		t.Fatalf("③ 片表读不到应退 8（不默认为空），实得 rc=%d\nstderr:\n%s", rc, stderr)
	}
	if !strings.Contains(stderr, "片表读不到") {
		t.Fatalf("③ 判词应点名「片表读不到」：%s", stderr)
	}
	if _, posts := p.snapshot(); len(posts) != 0 {
		t.Fatalf("③ 片表读不到时**不许发单**，实得 POST %d 次", len(posts))
	}
}

// TestTaskSubmitNoDependsOnSkipsBoard —— ④ 没给 `--depends-on` ⇒ 不读片表（既有往返契约不变）。
func TestTaskSubmitNoDependsOnSkipsBoard(t *testing.T) {
	p := startDepProbe(t, []map[string]any{sliceTask("S3")}, true)

	rc, _, stderr := runCapture("task", "submit",
		"--desc", "不声明依赖 ⇒ 不读片表", "--slice-id", "S3",
		"--acceptance", "true", "--yes", "--step", "do: 合成", "--step", "check: test 1 -eq 1", "--step", "done: 合成")
	if rc != 0 {
		t.Fatalf("④ 无 --depends-on 应照常发单（rc=0），实得 rc=%d\nstderr:\n%s", rc, stderr)
	}
	gets, posts := p.snapshot()
	if gets != 0 {
		t.Fatalf("④ 无 --depends-on 时不该多读片表（GET /api/tasks），实得 %d 次", gets)
	}
	if len(posts) != 1 {
		t.Fatalf("④ 应照常 POST 1 次，实得 %d 次", len(posts))
	}
}
