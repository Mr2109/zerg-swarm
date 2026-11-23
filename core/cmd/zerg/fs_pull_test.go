package main

// family_fs_pull_test.go —— `zerg fs pull` 解析与白名单（T3b · 不联网）。
//
// 两枚判据：
//   - `fsPullSplitHostPath`：`edge-node:/data/a` ⇒ host=edge-node path=/data/a；`/data/a`（无冒号）⇒ ok=false（退码 2 的判定前提）。
//   - `cmdFSPull` 白名单：落点 `/etc/x` ⇒ 退码 3（白名单越界）。

import (
	"bytes"
	"testing"
)

// TestFSPullParseHostPath —— 源 `<机器>:<远端路径>` 拆分。
func TestFSPullParseHostPath(t *testing.T) {
	host, path, ok := fsPullSplitHostPath("edge-node:/data/a")
	if !ok {
		t.Fatalf("`edge-node:/data/a` 必须 ok=true（收到 ok=false）")
	}
	if host != "edge-node" || path != "/data/a" {
		t.Fatalf("`edge-node:/data/a` 期望 host=edge-node path=/data/a，实际 host=%q path=%q", host, path)
	}

	if _, _, ok2 := fsPullSplitHostPath("/data/a"); ok2 {
		t.Fatalf("`/data/a`（无冒号）必须 ok=false")
	}
}

// TestFSPullWhitelistReject —— 本机落点越界退码 3。
func TestFSPullWhitelistReject(t *testing.T) {
	inv := &invocation{
		path: []string{"zerg", "fs", "pull"},
		args: []string{"edge-node:/data/a", "/etc/x"},
		kv:   map[string][]string{},
	}
	var out, errb bytes.Buffer
	rc := cmdFSPull(inv, &out, &errb)
	if rc != exitWhitelist {
		t.Fatalf("落点 `/etc/x` 期望退码 %d（白名单越界），实际 rc=%d。stderr=%q", exitWhitelist, rc, errb.String())
	}
}
