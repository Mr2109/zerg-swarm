// repo_commit_only_dir_test.go —— `repo commit --only <目录>` 的事后对账（缺陷：第5笔 `2bcfa2fb2` /
// 第6笔 `ca1a993aa` 真落地却退 2）。
//
// 病根：`git commit --only -- <目录>` 落进提交的是目录下**逐件**，而事后对账把目录名当**件名**比 ⇒
// 差集必非空 ⇒ 真落地也判红。本件钉三格（目录 / 单件 / 混用）的**真退码** + 一枚负控（多带一件无关件 ⇒ 点名）。
// 负控落在**判定口**（`compareOnlySets` 的只读桥）：extra 在 `git commit --only` 之下结构上不可达
// （它只落 pathspec 内的件），而 rc=2 正是这一处判出来的 —— 故负控必须打在同一函数上才算数。
package main_test

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	zerg "github.com/Mr2109/zerg-swarm/core/cmd/zerg"
)

// writeTree 在合成仓里造几件（相对路径 · 自动建父目录）。
func writeTree(t *testing.T, root string, rels ...string) {
	t.Helper()
	for _, rel := range rels {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// committedNames 读 HEAD 这一笔的件清单（排序后比，不靠 git 的输出次序）。
func committedNames(t *testing.T, root string) []string {
	t.Helper()
	out := strings.Fields(mustGit(t, root, "show", "--name-only", "--pretty=format:", "HEAD"))
	sort.Strings(out)
	return out
}

// TestRepoCommitOnlyDirExpansionReconciles — 三格正控：目录 / 单件 / 混用，退码都必须是 **0**。
func TestRepoCommitOnlyDirExpansionReconciles(t *testing.T) {
	cases := []struct {
		name string
		rels []string
		only []string
		want []string
	}{
		{"目录", []string{"docs/publish/a.md", "docs/publish/b.md"},
			[]string{"docs/publish"}, []string{"docs/publish/a.md", "docs/publish/b.md"}},
		{"单件", []string{"solo.txt"}, []string{"solo.txt"}, []string{"solo.txt"}},
		{"混用", []string{"docs/publish/a.md", "docs/publish/b.md", "solo.txt"},
			[]string{"docs/publish", "solo.txt"},
			[]string{"docs/publish/a.md", "docs/publish/b.md", "solo.txt"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := fakeGateRepo(t, "0")
			writeTree(t, root, c.rels...)
			args := []string{"repo", "commit", "--message", "only 目录对账 " + c.name}
			for _, o := range c.only {
				args = append(args, "--only", o)
			}
			args = append(args, "--allow-stale-gates", "合成仓夹具：本测试只管事后对账，门新鲜度闸另件判", "--yes")
			var out, errb strings.Builder
			rc := zerg.RunForTest(args, &out, &errb)
			t.Logf("`--only %s` ⇒ rc=%d", strings.Join(c.only, " "), rc)
			if rc != 0 {
				t.Fatalf("`--only %s` 真落地却 rc=%d（假红）· stderr=%s",
					strings.Join(c.only, " "), rc, errb.String())
			}
			got := committedNames(t, root)
			if strings.Join(got, ",") != strings.Join(c.want, ",") {
				t.Errorf("落进提交的件集 = %v，期望 %v", got, c.want)
			}
			for _, f := range c.want {
				if !strings.Contains(out.String(), f) {
					t.Errorf("stdout 要逐件点名 %q：%q", f, out.String())
				}
			}
			if s := mustGit(t, root, "diff", "--cached", "--name-only"); strings.TrimSpace(s) != "" {
				t.Errorf("提交后索引面应为空，实测 %q", s)
			}
		})
	}
}

// TestRepoCommitOnlyJudgePointsOutExtra — 负控：多带一件无关件 ⇒ 判不同并**逐条点出**那一件。
// 附带两条边界：① 目录名不许吞同前缀的兄弟（`docs` 覆盖不了 `docs2/x`）；
// ② 点了目录却一件没落地 ⇒ 同样点名（「少」那一面在目录格上不许没人看）。
func TestRepoCommitOnlyJudgePointsOutExtra(t *testing.T) {
	if ok, extra, missing := zerg.CompareOnlySetsForTest([]string{"docs/publish", "solo.txt"},
		[]string{"docs/publish/a.md", "solo.txt", "stray/other.md"}); ok ||
		len(extra) != 1 || extra[0] != "stray/other.md" || len(missing) != 0 {
		t.Errorf("多带一件无关件 ⇒ 要判不同并点出 stray/other.md（实测 ok=%v extra=%v missing=%v）", ok, extra, missing)
	}
	if ok, extra, _ := zerg.CompareOnlySetsForTest([]string{"docs"}, []string{"docs/a.md", "docs2/x.md"}); ok ||
		len(extra) != 1 || extra[0] != "docs2/x.md" {
		t.Errorf("`docs` 不许覆盖 `docs2/x.md`（实测 ok=%v extra=%v）", ok, extra)
	}
	if ok, _, _ := zerg.CompareOnlySetsForTest([]string{"docs"}, []string{"docs/a.md", "docs/sub/b.md"}); !ok {
		t.Error("点目录、整棵子树都落进提交 ⇒ 应判相同")
	}
	if ok, _, missing := zerg.CompareOnlySetsForTest([]string{"docs", "solo.txt"}, []string{"other.txt"}); ok ||
		len(missing) != 2 {
		t.Errorf("点名项一件都没落地 ⇒ 逐个点名（实测 ok=%v missing=%v）", ok, missing)
	}
}
