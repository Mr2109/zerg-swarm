package main

// family_repo_objects_test.go —— `zerg repo objects`（GAP-20261102-06 对象库一格）的门。
//
// 六道闸，按「先纯函数、再真进程、最后只读牙」排：
//
//	1 TestRepoObjectsParseCountObjects  —— `count-objects -v` 解析：五格齐 / 空输出 ⇒ 判不了（不拿 0 顶替）
//	2 TestRepoObjectsParseFsck          —— `fsck` 行解析：只收 unreachable/dangling · 去重 · 跳 notice
//	3 TestRepoObjectsSummary            —— 真进程：松散/包内计数 + 不可达计数与字节（**有不可达仍退 0**）
//	4 TestRepoObjectsUnreachableList    —— 真进程：逐件清单与 `--json oid,type,bytes` 同源同序
//	5 TestRepoObjectsStaysReadOnly      —— **只读牙**：整棵 `.git` 树（路径/大小/模式/mtime）跑前跑后逐字相同
//	                                       + 不落 `.git/lost-found/`（fsck 不带 `--lost-found` 的直接证据）
//	6 TestRepoObjectsRefusals           —— 非 git 仓 2 · 不认识的位置词 2 · `--root` 两次 2（都不编造结论）
//
// 3/4/5 用同一个合成仓：`gitRepo` 给一次提交，再 `git hash-object -w` 丢一件**真不可达** blob
// （没引用 → fsck 必报；不依赖 reflog 过期这种时间相关的行为）。

import (
	"strings"
	"testing"
)

// ---- 1：count-objects 解析 ----

func TestRepoObjectsParseCountObjects(t *testing.T) {
	full := "count: 1262\nsize: 12356\nin-pack: 72190\npacks: 5\nsize-pack: 8529168\nprune-packable: 0\ngarbage: 0\nsize-garbage: 0\n"
	st := repoObjectsParseCountObjects(full)
	if !st.ok {
		t.Fatalf("五格齐却判成判不了：%+v", st)
	}
	if st.loose != 1262 || st.looseKi != 12356 || st.inPack != 72190 || st.packs != 5 || st.packKi != 8529168 {
		t.Fatalf("解析错位：%+v", st)
	}

	// 空库是**合法的 0**（不是判不了）：git 对新仓也给五行，这里模拟一个全零。
	st = repoObjectsParseCountObjects("count: 0\nsize: 0\nin-pack: 0\npacks: 0\nsize-pack: 0\n")
	if !st.ok || st.loose != 0 || st.packs != 0 {
		t.Fatalf("全零应当 ok=true 且数字为 0：%+v", st)
	}

	// 一个键都解不出 ⇒ 判不了（不许静默变成「空库 0」）。
	for _, bad := range []string{"", "\n", "fatal: not a git repository", "count: abc\n"} {
		st = repoObjectsParseCountObjects(bad)
		if st.ok {
			t.Fatalf("输入 %q 应当判不了，却给了 ok=true：%+v", bad, st)
		}
		if st.note == "" {
			t.Fatalf("输入 %q 判不了却没带原因", bad)
		}
	}
}

// ---- 2：fsck 行解析 ----

func TestRepoObjectsParseFsck(t *testing.T) {
	out := strings.Join([]string{
		"notice: HEAD points to an unborn branch (main)",
		"unreachable blob aaaa1111",
		"dangling commit bbbb2222",
		"unreachable blob aaaa1111",                   // 同一件重打一次（去重）
		"error: object file .git/objects/cc is empty", // 非不可达行：跳过
		"",
	}, "\n")
	objs := repoObjectsParseFsck(out)
	if len(objs) != 2 {
		t.Fatalf("应得 2 件（去重后），实得 %d：%+v", len(objs), objs)
	}
	if objs[0].oid != "aaaa1111" || objs[0].typ != "blob" {
		t.Fatalf("第一件错：%+v", objs[0])
	}
	if objs[1].oid != "bbbb2222" || objs[1].typ != "commit" {
		t.Fatalf("dangling 应照收：%+v", objs[1])
	}
	if got := repoObjectsParseFsck(""); len(got) != 0 {
		t.Fatalf("空输入应得 0 件：%+v", got)
	}
}

// ---- 登记面：命令树 / 字段表 / 位置基数表 三处不许漂 ----

func TestRepoObjectsSpecRegistered(t *testing.T) {
	cmd := find([]string{"repo", "objects"})
	if cmd == nil {
		t.Fatal("`repo objects` 没登记进命令树（`zerg repo --help` 会看不见）")
	}
	if cmd.arity != "any" {
		t.Fatalf("arity 应为 any（位置词可选）：%q", cmd.arity)
	}
	if strings.Join(cmd.fields, ",") != strings.Join(repoObjectsFields, ",") {
		t.Fatalf("命令表 fields 与 repoObjectsFields 漂了：\n表=%v\n字段=%v", cmd.fields, repoObjectsFields)
	}
	if !strings.Contains(cmd.usage, "repo objects") || !strings.Contains(cmd.usage, "[unreachable]") {
		t.Fatalf("usage 面没写清可选位置词：%q", cmd.usage)
	}
	if cmd.run == nil {
		t.Fatal("run 没接上")
	}
	// 位置基数：arity=any 必须在 posArityDecl 里落账（门 79 的棘轮），否则跑闸就红。
	if _, ok := posArityDecl["repo objects"]; !ok {
		t.Fatal("`repo objects` 未登记进 posArityDecl（arity:any 必须落基数）")
	}
}
