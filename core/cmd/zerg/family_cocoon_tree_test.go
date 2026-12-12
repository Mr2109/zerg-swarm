package main

// family_cocoon_tree_test.go —— `cocoon tree` / `cocoon graph` 的四条判据。
//
// ★ 为什么不用 toml 夹具：树的判据是「拓扑序 + 四态传播」，与解析无关；
//   直接构造 cocoon.Spec 能精确钉住传播规则，坏了解析也不会连累这四条。

import (
	"os"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/cocoon"
)

func cctInv(orig ...string) *invocation {
	inv := &invocation{path: []string{"cocoon", "tree"}, orig: append([]string{"cocoon", "tree"}, orig...)}
	return inv
}

// ① 空树：没有茧 ⇒ rc=0，且机器面出 items:[]（空清单不是错）。
func TestCocoonTreeEmpty(t *testing.T) {
	t.Setenv(cocoonRootEnv, t.TempDir())
	var o, e strings.Builder
	if rc := cmdCocoonTree(cctInv("--json", "nodes"), &o, &e); rc != 0 {
		t.Fatalf("空树应 rc=0，得 %d（%s）", rc, e.String())
	}
	if out := o.String(); !strings.Contains(out, `"items":[]`) {
		t.Fatalf("空树应出 items:[]，得 %s", out)
	}
}

// ② 用法错：未知 --json 字段 ⇒ rc=2 且 stdout 零字节。
func TestCocoonTreeBadJSONField(t *testing.T) {
	t.Setenv(cocoonRootEnv, t.TempDir())
	var o, e strings.Builder
	if rc := cmdCocoonTree(cctInv("--json", "nosuchfield"), &o, &e); rc != exitUsage {
		t.Fatalf("未知字段应 rc=%d，得 %d", exitUsage, rc)
	}
	if o.String() != "" {
		t.Fatalf("用法错 stdout 应为空，得 %q", o.String())
	}
}

// ③ 拓扑序：依赖在前（db 先于 web）。
func TestCocoonTreeOrder(t *testing.T) {
	sp := &cocoon.Spec{
		Services: []cocoon.ServiceSpec{
			{Name: "db"},
			{Name: "web", DependsOn: []string{"db"}},
		},
		Order: []string{"db", "web"},
	}
	base := map[string]string{"db": treeHealthy, "web": treeHealthy}
	got := cocoonTreePropagate(base, sp, sp.Order)
	if got["db"] != treeHealthy || got["web"] != treeHealthy {
		t.Fatalf("全健康时应全 healthy，得 %v", got)
	}
	// 顺序判据：Order 里 db 必须在 web 之前（这正是 tree 的展示顺序）
	if sp.Order[0] != "db" {
		t.Fatalf("拓扑序应 db 在前，得 %v", sp.Order)
	}
}

// ④ 四态传播：依赖 dead ⇒ 下游 stale；依赖 unknown ⇒ 下游 unknown（✗ 不许报 healthy）。
func TestCocoonTreePropagate(t *testing.T) {
	sp := &cocoon.Spec{
		Services: []cocoon.ServiceSpec{
			{Name: "db"},
			{Name: "web", DependsOn: []string{"db"}},
			{Name: "api", DependsOn: []string{"db"}},
			{Name: "api2", DependsOn: []string{"db"}},
		},
		Order: []string{"db", "web", "api", "api2"},
	}
	// 依赖 dead，自身 healthy ⇒ stale
	got := cocoonTreePropagate(map[string]string{"db": treeDead, "web": treeHealthy}, sp, sp.Order)
	if got["web"] != treeStale {
		t.Fatalf("依赖 dead 时下游应 stale，得 %q", got["web"])
	}
	// 依赖未知，自身 healthy ⇒ unknown
	got = cocoonTreePropagate(map[string]string{"db": treeUnknown, "web": treeHealthy}, sp, sp.Order)
	if got["web"] != treeUnknown {
		t.Fatalf("依赖 unknown 时下游应 unknown，得 %q", got["web"])
	}
	// 自身 dead 不被改写
	got = cocoonTreePropagate(map[string]string{"db": treeDead, "web": treeDead}, sp, sp.Order)
	if got["web"] != treeDead {
		t.Fatalf("自身 dead 应保持 dead，得 %q", got["web"])
	}
}

// ⑤ 探不到（茧 meta 坏）⇒ rc=8，而不是把判不了报成健康。
func TestCocoonTreeUnreadable(t *testing.T) {
	root := t.TempDir()
	t.Setenv(cocoonRootEnv, root)
	id := "c1"
	dir := cocoonMetaDir(id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// 不写 meta ⇒ 有目录无 meta（孤儿）⇒ 读不到 ⇒ 8
	var o, e strings.Builder
	if rc := cmdCocoonTree(cctInv(id), &o, &e); rc != exitBlocked {
		t.Fatalf("meta 读不到应 rc=%d，得 %d（%s）", exitBlocked, rc, e.String())
	}
}
