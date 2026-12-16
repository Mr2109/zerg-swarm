//go:build darwin

// seatbelt_ai_cmdpaths_it_darwin_test.go — 两处实现缝的**真跑**用例（真 sandbox-exec，不是读串）。
//
//	▸ TestSeatbeltNetNoneOnlyAISocket：net=none 档只放行 broker 的 ai.sock 那一个路径
//	  正控：连 ai.sock ⇒ rc=0（真回包）
//	  负控①：连同目录 other.sock ⇒ 非 0（不是「放行全部 unix socket」）
//	  负控②：同一枚 ai.sock、但不给 ZERG_AI_SOCKET ⇒ 非 0（放行口子只由控制面注入）
//
//	▸ TestSeatbeltServiceCanExecContractCommand：服务进程可 exec 契约 `[[命令]]` 登记过的程序
//	  正控：契约登记过 regcmd ⇒ rc=0（此前 rc=126 Operation not permitted）
//	  负控：同目录未登记的 othercmd ⇒ 仍非 0
package cocoon

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// aiSockServe — 起一个只回 "OK\n" 就关的 unix socket 服务。
func aiSockServe(t *testing.T, path string) {
	t.Helper()
	_ = os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatalf("listen %s: %v", path, err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_, _ = c.Write([]byte("OK\n"))
			_ = c.Close()
		}
	}()
}

func TestSeatbeltNetNoneOnlyAISocket(t *testing.T) {
	be, inst, _ := seatbeltLiveBackend(t)
	ctx := context.Background()
	// ★ 不用 t.TempDir()：lane 的 TMPDIR 很长，unix socket 路径上限 104 字节。
	dir, err := os.MkdirTemp("/tmp", "zs-it")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	ai := filepath.Join(dir, AISocketHostFileName)
	other := filepath.Join(dir, "other.sock")
	aiSockServe(t, ai)
	aiSockServe(t, other)

	// 正控：默认档（net=none）+ 控制面注入的那一个 socket ⇒ 真能连上并回包。
	res, err := be.Exec(ctx, inst, []string{"/usr/bin/nc", "-U", ai},
		ExecOpts{Env: map[string]string{EnvAISocket: ai}, Timeout: 10 * time.Second})
	if err != nil {
		t.Fatalf("正控 Exec: %v", err)
	}
	t.Logf("正控 ai.sock rc=%d out=%q err=%q", res.RC, res.Stdout, res.Stderr)
	if res.RC != 0 || !strings.Contains(string(res.Stdout), "OK") {
		t.Fatalf("正控期望 rc=0 且回包 OK，得到 rc=%d out=%q stderr=%q", res.RC, res.Stdout, res.Stderr)
	}

	// 负控①：同一个茧、同一个 net 档，只换 socket 路径 ⇒ 必须仍被拒。
	res, err = be.Exec(ctx, inst, []string{"/usr/bin/nc", "-U", other},
		ExecOpts{Env: map[string]string{EnvAISocket: ai}, Timeout: 10 * time.Second})
	if err != nil {
		t.Fatalf("负控① Exec: %v", err)
	}
	t.Logf("负控① other.sock rc=%d stderr=%q", res.RC, res.Stderr)
	if res.RC == 0 {
		t.Fatalf("负控① 期望非 0（未登记的 socket 仍拒），却通了：out=%q", res.Stdout)
	}

	// 负控②：不给 ZERG_AI_SOCKET ⇒ 连 ai.sock 也不放行（口子只由控制面注入）。
	res, err = be.Exec(ctx, inst, []string{"/usr/bin/nc", "-U", ai},
		ExecOpts{Timeout: 10 * time.Second})
	if err != nil {
		t.Fatalf("负控② Exec: %v", err)
	}
	t.Logf("负控② ai.sock 无注入 rc=%d stderr=%q", res.RC, res.Stderr)
	if res.RC == 0 {
		t.Fatalf("负控② 期望非 0（没有注入就不放行），却通了：out=%q", res.Stdout)
	}
}

// buildTinyProg — 用 go build 造一枚**自签名**的小程序（✗ 不用 cp /bin/echo 的副本：
// 那份在 sandbox 下即使 allow literal 也起不来，会造成假阴性）。
func buildTinyProg(t *testing.T, out string) {
	t.Helper()
	src := t.TempDir()
	code := "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"prog-ran\") }\n"
	if err := os.WriteFile(filepath.Join(src, "go.mod"), []byte("module probe\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatalf("写 go.mod: %v", err)
	}
	if err := os.WriteFile(filepath.Join(src, "main.go"), []byte(code), 0o644); err != nil {
		t.Fatalf("写 main.go: %v", err)
	}
	cmd := exec.Command("go", "build", "-o", out, ".")
	cmd.Dir = src
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, b)
	}
}

func TestSeatbeltServiceCanExecContractCommand(t *testing.T) {
	be, _, _ := seatbeltLiveBackend(t)
	ctx := context.Background()
	dir := t.TempDir()
	reg := filepath.Join(dir, "regcmd")
	other := filepath.Join(dir, "othercmd")
	buildTinyProg(t, reg)
	if err := os.WriteFile(other, mustRead(t, reg), 0o755); err != nil {
		t.Fatalf("写 othercmd: %v", err)
	}

	inst, err := be.Provision(ctx, &Spec{
		Cocoon:   CocoonSpec{Name: "cmdpaths", Net: NetNone},
		Commands: []CommandSpec{{Name: "regcmd", Entry: []string{reg}}},
	})
	if err != nil {
		t.Fatalf("Provision: %v", err)
	}

	// 正控：契约登记过的 argv[0] ⇒ 服务进程（sh -c）能起它（此前 126）。
	res, err := be.Exec(ctx, inst, []string{"/bin/sh", "-c", reg}, ExecOpts{Timeout: 20 * time.Second})
	if err != nil {
		t.Fatalf("正控 Exec: %v", err)
	}
	t.Logf("正控 regcmd rc=%d out=%q err=%q", res.RC, res.Stdout, res.Stderr)
	if res.RC != 0 {
		t.Fatalf("正控期望 rc=0（契约登记命令可 exec），得到 rc=%d stderr=%q", res.RC, res.Stderr)
	}

	// 负控：同目录、同权限、未登记 ⇒ 仍拒。
	res, err = be.Exec(ctx, inst, []string{"/bin/sh", "-c", other}, ExecOpts{Timeout: 20 * time.Second})
	if err != nil {
		t.Fatalf("负控 Exec: %v", err)
	}
	t.Logf("负控 othercmd rc=%d stderr=%q", res.RC, res.Stderr)
	if res.RC == 0 {
		t.Fatalf("负控期望非 0（未登记命令仍拒），却通了：out=%q", res.Stdout)
	}
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("读 %s: %v", p, err)
	}
	return b
}
