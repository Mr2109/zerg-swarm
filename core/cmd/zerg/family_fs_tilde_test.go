package main

// family_fs_tilde_test.go —— 回归：`~/…` 必须展开成家目录（2026-11-07 实测事故）
//
// 事故：对话按宪法用 `zerg fs write ~/.zerg/state/.write-probe.txt --content "ok" --yes`，
// 回执 rc=0、审计也落了 `~/.zerg/state/.write-probe.txt`，但**真落点是 `<仓根>/~/.zerg/state/…`**
// —— 本命令不经 shell，`~` 没被展开，被当成字面目录名接在仓根下。
// 后果：写着「成功」、盘上找不到；`<仓根>/~/` 自 2026-11-05 起已堆了十几个探针件。
//
// 判据：解析结果必须是 `$HOME/…`，且**不得**出现 `仓根/~/…` 这种字面 `~` 段。

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFsResolveExpandsTildeToHome(t *testing.T) {
	root := t.TempDir()
	inv := &invocation{path: []string{"fs", "write"}, kv: map[string][]string{}}
	var errb bytes.Buffer

	abs, _, label, _, rc := fsToolResolveAllowedPath(inv, &errb, root, "", "", "~/.zerg/state/.probe-tilde.txt")
	if rc != exitOK {
		t.Fatalf("~/ 形态应被接受（退 0），实得 rc=%d · stderr=%s", rc, errb.String())
	}
	home, _ := os.UserHomeDir()
	want := filepath.Join(home, ".zerg", "state", ".probe-tilde.txt")
	if abs != want {
		t.Fatalf("应展开为 %q，实得 %q", want, abs)
	}
	if strings.Contains(filepath.ToSlash(abs), "/~/") {
		t.Fatalf("解析结果里仍有字面 `~` 段（旧 bug 形态）：%q", abs)
	}
	if strings.Contains(label, "~") {
		t.Fatalf("展示路径不该带 `~`（回执要与盘上一致）：%q", label)
	}
}

// 边界：单独的 `~` 也展开成家目录，但家目录**不在允许根内** ⇒ 应被拒执（不是写进仓根的字面 `~`）。
func TestFsResolveBareTilde(t *testing.T) {
	root := t.TempDir()
	inv := &invocation{path: []string{"fs", "write"}, kv: map[string][]string{}}
	var errb bytes.Buffer
	abs, _, _, _, rc := fsToolResolveAllowedPath(inv, &errb, root, "", "", "~")
	home, _ := os.UserHomeDir()
	if rc == exitOK {
		// 万一家目录被加进允许根（如 ZERG_FS_EXTRA_ROOTS），那也必须展开成家目录
		if abs != home {
			t.Fatalf("`~` 应展开为家目录 %q，实得 %q", home, abs)
		}
		return
	}
	// 拒执是对的（家目录默认不在允许根）；关键是不许落到 `<仓根>/~`
	if abs != "" {
		t.Fatalf("拒执时不该返回落点，实得 %q", abs)
	}
	if strings.Contains(filepath.ToSlash(errb.String()), filepath.ToSlash(filepath.Join(root, "~"))) {
		t.Fatalf("判词把 `~` 当成了仓根下的字面目录（旧 bug 形态）：%s", errb.String())
	}
}
