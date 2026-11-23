// family_task_workspace_test.go —— GAP-20261110-01 的判据。
//
// 判据（四条，缺一不算过）：
//  1. 已存在的任务 ⇒ 打印 `<状态目录>/tasks/<id>` 且**真的建出来**；
//  2. 再调一次 ⇒ 幂等（rc 仍 0，不报错）；
//  3. `--dry-run` ⇒ 只报路径、**目录不建**（零落盘）；
//  4. 库里没有的 id ⇒ rc=1（同 `task show` 的 task_not_found），且**不建目录**。
//
// 全部切在合成盘面：httptest 造 /api/tasks，ZERG_STATE_DIR 指临时目录 ⇒ 不碰真状态目录。
package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func workspaceTestServer(t *testing.T) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/tasks" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tasks":[{"id":"task-1793023652979780000","status":"queued"}]}`))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("ZERG_CORE_URL", srv.URL)
}

func TestTaskWorkspace(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", stateDir)
	workspaceTestServer(t)

	const id = "task-1793023652979780000"
	wantDir := filepath.Join(stateDir, "tasks", id)

	// ① dry-run：报路径但零落盘
	inv := &invocation{path: []string{"task", "workspace"}, args: []string{id}, dryRun: true}
	var out, errb strings.Builder
	if rc := cmdTaskWorkspace(inv, &out, &errb); rc != exitOK {
		t.Fatalf("dry-run 应退 0，实得 %d · stderr=%q", rc, errb.String())
	}
	if !strings.Contains(out.String(), wantDir) {
		t.Fatalf("dry-run 应打印目标目录 %q · stdout=%q", wantDir, out.String())
	}
	if _, err := os.Stat(wantDir); !os.IsNotExist(err) {
		t.Fatalf("dry-run 不许落盘，但 %q 已存在（err=%v）", wantDir, err)
	}

	// ② 真跑：建出来
	out.Reset()
	errb.Reset()
	inv = &invocation{path: []string{"task", "workspace"}, args: []string{id}}
	if rc := cmdTaskWorkspace(inv, &out, &errb); rc != exitOK {
		t.Fatalf("真跑应退 0，实得 %d · stderr=%q", rc, errb.String())
	}
	fi, err := os.Stat(wantDir)
	if err != nil || !fi.IsDir() {
		t.Fatalf("应建出目录 %q，实际 err=%v", wantDir, err)
	}
	if strings.TrimSpace(out.String()) != wantDir {
		t.Fatalf("stdout 应只输出目录路径 · 实得 %q", out.String())
	}

	// ③ 幂等：再调一次仍 0
	out.Reset()
	errb.Reset()
	if rc := cmdTaskWorkspace(inv, &out, &errb); rc != exitOK {
		t.Fatalf("重复调用应幂等退 0，实得 %d · stderr=%q", rc, errb.String())
	}

	// ④ 未知 id：rc=1 且不建目录
	ghost := filepath.Join(stateDir, "tasks", "task-9999999999999999999")
	out.Reset()
	errb.Reset()
	inv = &invocation{path: []string{"task", "workspace"}, args: []string{"task-9999999999999999999"}}
	if rc := cmdTaskWorkspace(inv, &out, &errb); rc != exitFail {
		t.Fatalf("未知 id 应退 %d，实得 %d · stderr=%q", exitFail, rc, errb.String())
	}
	if _, err := os.Stat(ghost); !os.IsNotExist(err) {
		t.Fatalf("未知 id 不许建目录，但 %q 存在", ghost)
	}
}
