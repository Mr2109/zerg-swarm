package main

// family_cocoon_logs_test.go —— `zerg cocoon logs` 的三格：tail 取尾 / 未知服务 / NDJSON 机器面。

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/cocoon"
)

func cclFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv(cocoonRootEnv, root)
	id := "c1"
	dir := cocoonMetaDir(id)
	if err := os.MkdirAll(filepath.Join(dir, "logs"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := cocoon.New(id, "", "")
	m.Phase = cocoon.PhaseRunning
	m.Backend = cocoonBackendFake
	m.PID = os.Getpid()
	if err := cocoon.Save(cocoon.MetaPath(dir), m); err != nil {
		t.Fatal(err)
	}
	body := "line1\nline2\nline3\nline4\nline5\n"
	if err := os.WriteFile(filepath.Join(dir, "logs", "api.log"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return id
}

func cclRun(t *testing.T, argv ...string) (int, string, string) {
	t.Helper()
	inv := &invocation{path: []string{"cocoon", "logs"}, orig: argv}
	for _, a := range argv {
		if a == "--json" {
			inv.jsonGiven = true
		}
	}
	var o, e strings.Builder
	rc := cmdCocoonLogs(inv, &o, &e)
	return rc, o.String(), e.String()
}

func TestCocoonLogs(t *testing.T) {
	id := cclFixture(t)

	// ① tail 2 ⇒ 只要最后两行
	rc, out, errs := cclRun(t, "cocoon", "logs", id, "--tail", "2")
	if rc != 0 {
		t.Fatalf("① tail 应 rc=0，得 %d（%s）", rc, errs)
	}
	if strings.TrimSpace(out) != "line4\nline5" {
		t.Fatalf("① tail 2 应只出 line4/line5，得 %q", out)
	}

	// ② 没有的服务 ⇒ rc=1 + 点名
	if rc, _, errs := cclRun(t, "cocoon", "logs", id, "--service", "nope"); rc != exitFail || !strings.Contains(errs, "没有服务") {
		t.Fatalf("② 未知服务应 rc=1 且点名，得 rc=%d err=%q", rc, errs)
	}

	// ③ 机器面：逐行 NDJSON（service + line）
	rc, out, _ = cclRun(t, "cocoon", "logs", id, "--tail", "1", "--json")
	if rc != 0 {
		t.Fatalf("③ 机器面应 rc=0，得 %d", rc)
	}
	line := strings.TrimSpace(out)
	if !strings.Contains(line, `"service":"api"`) || !strings.Contains(line, `"line":"line5"`) {
		t.Fatalf("③ NDJSON 应含 service/line，得 %s", line)
	}

	// ④ 不存在的茧 ⇒ rc=1
	if rc, _, _ := cclRun(t, "cocoon", "logs", "zz-nope"); rc != exitFail {
		t.Fatalf("④ 不存在的茧应 rc=1，得 %d", rc)
	}
	_ = context.Background
}
