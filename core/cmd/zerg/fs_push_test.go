package main

// fs_push_test.go —— T3a 判据（拆分 / D2 档 / dry-run 零副作用）

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestFSPushSplitHostPath(t *testing.T) {
	cases := []struct {
		in         string
		host, path string
		ok         bool
	}{
		{"edge-node:/data/a.bin", "edge-node", "/data/a.bin", true},
		{"/data/a.bin", "", "", false},
		{":/data", "", "", false},
	}
	for _, c := range cases {
		h, p, ok := fsPushSplitHostPath(c.in)
		if ok != c.ok || h != c.host || p != c.path {
			t.Fatalf("%q ⇒ (%q,%q,%v)，期望 (%q,%q,%v)", c.in, h, p, ok, c.host, c.path, c.ok)
		}
	}
}

// push 的源件必须在允许根内 ⇒ 造在状态目录下（允许根之一），跑完清掉。
func newStateFile(t *testing.T) string {
	t.Helper()
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, ".zerg", "state")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("建状态目录失败：%v", err)
	}
	p := filepath.Join(dir, "_test_push_"+t.Name()+".txt")
	if err := os.WriteFile(p, []byte("hello xfer\n"), 0o644); err != nil {
		t.Fatalf("写测试件失败：%v", err)
	}
	t.Cleanup(func() { os.Remove(p) })
	return p
}

func TestFSPushRequiresYes(t *testing.T) {
	src := newStateFile(t)
	inv := &invocation{
		args: []string{src, "edge-node:/data/xfer/x"},
		kv:   map[string][]string{},
	}
	var out, errb bytes.Buffer
	rc := cmdFSPush(inv, &out, &errb)
	if rc != 2 {
		t.Fatalf("不带 --yes 应退 2，实得 %d（stderr=%s）", rc, errb.String())
	}
}

func TestFSPushDryRunNoSideEffect(t *testing.T) {
	src := newStateFile(t)
	before, _ := os.ReadFile(src)
	inv := &invocation{
		args:   []string{src, "edge-node:/data/xfer/x"},
		kv:     map[string][]string{},
		dryRun: true,
	}
	var out, errb bytes.Buffer
	rc := cmdFSPush(inv, &out, &errb)
	if rc != 0 {
		t.Fatalf("dry-run 应退 0，实得 %d（stderr=%s）", rc, errb.String())
	}
	if !bytes.Contains(out.Bytes(), []byte("计划件")) {
		t.Fatalf("dry-run 应打印计划件，实得 %q", out.String())
	}
	after, _ := os.ReadFile(src)
	if !bytes.Equal(before, after) {
		t.Fatalf("dry-run 不许改源件")
	}
	// 本机不应产生 .part 类残留
	ents, _ := os.ReadDir(filepath.Dir(src))
	for _, e := range ents {
		if filepath.Ext(e.Name()) == ".part" {
			t.Fatalf("dry-run 产生了残留件 %s", e.Name())
		}
	}
}

func TestFSPushWhitelistReject(t *testing.T) {
	inv := &invocation{
		args:   []string{"/etc/hosts", "edge-node:/data/xfer/x"},
		kv:     map[string][]string{},
		dryRun: true,
	}
	var out, errb bytes.Buffer
	if rc := cmdFSPush(inv, &out, &errb); rc != 3 {
		t.Fatalf("白名单越界应退 3，实得 %d", rc)
	}
}
