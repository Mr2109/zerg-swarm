package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/cocoon"
)

const onboardSpecTOML = `[茧]
name   = "roundtable"
image  = "python:3.12-slim"
digest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

[[服务]]
name  = "api"
entry = ["uvicorn", "app:api"]

[资源]
cpu     = 1
mem_gb  = 2
disk_gb = 5
`

func TestCocoonOnboardWritesAppJSON(t *testing.T) {
	root := t.TempDir()
	t.Setenv("ZERG_COCOON_ROOT", root)
	dir := filepath.Join(t.TempDir(), "roundtable")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cocoon.toml"), []byte(onboardSpecTOML), 0o644); err != nil {
		t.Fatal(err)
	}
	inv := &invocation{path: []string{"cocoon", "onboard"}, orig: []string{"cocoon", "onboard", dir}}
	var out, errb bytes.Buffer
	if rc := cmdCocoonOnboard(inv, &out, &errb); rc != 0 {
		t.Fatalf("onboard rc=%d stderr=%s", rc, errb.String())
	}
	app, err := cocoon.LoadApp(root, "roundtable")
	if err != nil {
		t.Fatalf("app.json 未落盘或读失败：%v\nstdout=%s", err, out.String())
	}
	if app.Title != "roundtable" || app.Repo != dir {
		t.Fatalf("app 字段不符：%+v", app)
	}
	// 幂等：再跑一次不报错、不覆盖
	var out2, errb2 bytes.Buffer
	if rc := cmdCocoonOnboard(inv, &out2, &errb2); rc != 0 {
		t.Fatalf("二次 onboard rc=%d", rc)
	}
}

func TestCocoonOnboardMissingSpec(t *testing.T) {
	t.Setenv("ZERG_COCOON_ROOT", t.TempDir())
	dir := t.TempDir()
	inv := &invocation{path: []string{"cocoon", "onboard"}, orig: []string{"cocoon", "onboard", dir}}
	var out, errb bytes.Buffer
	if rc := cmdCocoonOnboard(inv, &out, &errb); rc == 0 {
		t.Fatal("缺 cocoon.toml 应非 0")
	}
}
