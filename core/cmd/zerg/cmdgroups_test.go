package main

// cmdgroups_test.go —— 命令组表的四组判据（`cmdgroups.go` 的配套锁）。
//
// 为什么要有这四组（每一条都对着一种「表看着对、其实已经脱钩」的假）：
//
//	① 族全有归属：命令树加了一个族、组表没跟 ⇒ 该族的命令全落进「零组」静默区
//	   （帮助面看不见、权限档给不出）⇒ 这里逐族点名，不是数一下总数就算。
//	② 命令总数前后相等（且逐命令对拍）：总数相等**不等于**覆盖相等 ——
//	   表中漏一条 `task retry`、多一条早已删掉的 `chat compact-log`，总数照样 341。
//	   ⇒ 两条清单（命令树 / 组表成员）各自排序后**逐字**比，且与冻结常量三者相等。
//	③ 零组 = 0、多组 = 0：多组才是最难发现的（`cmdGroupOf` 取第一个 ⇒ 后一组永远不生效，
//	   权限档按「后一组」给的那一格静默失效）。
//	④ 帮助面带组名：表建好了但 `zerg help groups` 不印组名 = 白建
//	   ⇒ 逐组 id 与标题必须在渲染面上出现。
//
// 另加两条防复发的：组 id 唯一、组的 `Family` 与成员命令的 `path[0]` 一致
// （后者防「把 `chat` 的命令塞进 `agent` 组」—— 帮助面会按族分段，塞错就印到别族底下）。

import (
	"bytes"
	"fmt"
	"sort"
	"strings"
	"testing"
)

// cgTestCommands —— 命令树里全部命令的全路径（空格分隔），升序。
func cgTestCommands() []string {
	out := make([]string, 0, len(catalog()))
	for _, c := range catalog() {
		out = append(out, strings.Join(c.path, " "))
	}
	sort.Strings(out)
	return out
}

// cgTestMembers —— 组表全部成员（全路径），升序。
func cgTestMembers() []string {
	out := make([]string, 0, cmdGroupsFrozenCommands)
	for _, g := range cmdGroupTable {
		out = append(out, g.Member...)
	}
	sort.Strings(out)
	return out
}

// ① 族全有归属：命令树里出现的每个族，组表至少有一组。
func TestCmdGroupsFamilies(t *testing.T) {
	fams := cmdGroupFamilyOrder(catalog())
	if len(fams) != cmdGroupsFrozenFamilies {
		t.Fatalf("命令树的族数 = %d，冻结值 = %d（加/删族必须同步改 cmdgroups.go 的冻结格与本表）",
			len(fams), cmdGroupsFrozenFamilies)
	}
	for _, fam := range fams {
		if gs := cmdGroupsOfFamily(fam); len(gs) == 0 {
			t.Errorf("族 %q 在组表里一组都没有（零族归属）—— 该族的命令会落进「零组」静默区", fam)
		}
	}
	// 反向：组表里出现的族必须是命令树里真有的族（防「表里留着一个已删的族」）。
	have := map[string]bool{}
	for _, fam := range fams {
		have[fam] = true
	}
	seen := map[string]bool{}
	for _, g := range cmdGroupTable {
		if !have[g.Family] && !seen[g.Family] {
			seen[g.Family] = true
			t.Errorf("组表里的族 %q 在命令树里不存在（表比树多一族）", g.Family)
		}
	}
}

// ② 命令总数前后相等 + 逐命令对拍（总数相等不等于覆盖相等）。
func TestCmdGroupsCountUnchanged(t *testing.T) {
	tree := cgTestCommands()
	mem := cgTestMembers()
	if len(mem) != cmdGroupsFrozenCommands {
		t.Fatalf("组表成员总数 = %d，冻结值 = %d", len(mem), cmdGroupsFrozenCommands)
	}
	if len(tree) != len(mem) {
		t.Fatalf("命令树 %d 条 ≠ 组表 %d 条（总数前后不等）", len(tree), len(mem))
	}
	// 逐命令对拍：先比长度（已比），再逐位比；不等就把两边的差集点名，别只说「不相等」。
	if strings.Join(tree, "\n") != strings.Join(mem, "\n") {
		inMem := map[string]int{}
		for _, m := range mem {
			inMem[m]++
		}
		inTree := map[string]int{}
		for _, p := range tree {
			inTree[p]++
		}
		for _, p := range tree {
			if inMem[p] == 0 {
				t.Errorf("命令 %q 在命令树里、组表里没有（零组）", p)
			}
		}
		for _, p := range mem {
			if inTree[p] == 0 {
				t.Errorf("组表里的 %q 在命令树里不存在（表比树多一条）", p)
			}
		}
		t.Fatalf("逐命令对拍不等（上面已逐条点名）")
	}
}

// ③ 零组 = 0、多组 = 0（含组 id 唯一 + 组/成员的族一致）。
func TestCmdGroupsPartition(t *testing.T) {
	idx, dup := cmdGroupByPath()
	if len(dup) != 0 {
		t.Errorf("多组命令 %d 条（每条命令必须恰好属于一组）：%s", len(dup), strings.Join(dup, " · "))
	}
	var missing []string
	for _, p := range cgTestCommands() {
		if _, ok := idx[p]; !ok {
			missing = append(missing, p)
		}
	}
	if len(missing) != 0 {
		t.Errorf("零组命令 %d 条（每条命令必须恰好属于一组）：%s", len(missing), strings.Join(missing, " · "))
	}
	ids := map[string]bool{}
	for _, g := range cmdGroupTable {
		if g.ID == "" || g.Title == "" {
			t.Errorf("组 %+v 缺 id 或标题", g)
		}
		if ids[g.ID] {
			t.Errorf("组 id 重复：%q", g.ID)
		}
		ids[g.ID] = true
		if len(g.Member) == 0 {
			t.Errorf("组 %q 没有成员（空组）", g.ID)
		}
		for _, m := range g.Member {
			if fam := strings.SplitN(m, " ", 2)[0]; fam != g.Family {
				t.Errorf("组 %q（族 %s）里塞了别族的命令 %q", g.ID, g.Family, m)
			}
		}
	}
}

// ④ 档位对拍：组表写死的 Tier == 组内成员的最高 danger 档（D3 > D2 > ro）。
func TestCmdGroupsTierParity(t *testing.T) {
	byPath := map[string]*command{}
	for _, c := range catalog() {
		byPath[strings.Join(c.path, " ")] = c
	}
	for _, g := range cmdGroupTable {
		switch g.Tier {
		case cmdGroupTierRO, cmdGroupTierD2, cmdGroupTierD3:
		default:
			t.Errorf("组 %q 的档位 %q 不在闭集 {ro,D2,D3}", g.ID, g.Tier)
			continue
		}
		want := cmdGroupTierRO
		for _, m := range g.Member {
			c, ok := byPath[m]
			if !ok {
				continue // 零组/多组另有判据点名，这里不重复报
			}
			if c.danger == nil {
				continue
			}
			if cmdGroupTierRank(c.danger.Level) > cmdGroupTierRank(want) {
				want = c.danger.Level
			}
		}
		if want != g.Tier {
			t.Errorf("组 %q 的档位 = %s，但组内最高 danger 档 = %s（改档位必须同步改组表）", g.ID, g.Tier, want)
		}
	}
}

// ⑤ 帮助面带组名：`zerg help groups` 逐组印 id + 标题 + 三格计数。
func TestCmdGroupsHelpFace(t *testing.T) {
	s := helpCmdGroups()
	if !strings.Contains(s, "命令组") {
		t.Fatalf("帮助面缺标题行：%q", s)
	}
	for _, g := range cmdGroupTable {
		if !strings.Contains(s, g.ID) {
			t.Errorf("帮助面缺组 id %q", g.ID)
		}
		if !strings.Contains(s, g.Title) {
			t.Errorf("帮助面缺组标题 %q（组 %s）", g.Title, g.ID)
		}
	}
	// 三格计数（族 / 组 / 命令）必须在合计行里现算印出。
	wantTail := fmt.Sprintf("合计：%d 族 · %d 组 · %d 条命令",
		cmdGroupsFrozenFamilies, cmdGroupsFrozenGroups, cmdGroupsFrozenCommands)
	if !strings.Contains(s, wantTail) {
		t.Errorf("帮助面合计行缺 %q", wantTail)
	}
	// 逐族段头：每族一行「<族>（N 组 · M 条）」。
	for _, fam := range cmdGroupFamilyOrder(catalog()) {
		if !strings.Contains(s, fam+"（") {
			t.Errorf("帮助面缺族段头 %q", fam)
		}
	}
}

// ⑥ 组表结构：Family 与 id 前缀一致（id 的第一段就是族名）。
func TestCmdGroupsIDShape(t *testing.T) {
	for _, g := range cmdGroupTable {
		if !strings.HasPrefix(g.ID, g.Family+".") {
			t.Errorf("组 id %q 与族 %q 不同源（id 必须以 `<族>.` 开头）", g.ID, g.Family)
		}
	}
}

// ⑦ 检索面带组名：`zerg help --find <词>` 的每条命中行尾带〔组 id · 标题〕。
// 这条锁的是**真出口**（`cmdHelpFind`），不是库面：表建好了而命中行不印组名 = 白建。
func TestCmdGroupsFindFaceCarries(t *testing.T) {
	var out, errb bytes.Buffer
	inv := &invocation{kv: map[string][]string{"--find": {"chat"}}}
	if rc := cmdHelpFind(inv, &out, &errb); rc != exitOK {
		t.Fatalf("`help --find chat` rc=%d（want 0）· stderr=%q", rc, errb.String())
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) == 0 || lines[0] == "" {
		t.Fatal("`help --find chat` 零输出")
	}
	for _, line := range lines {
		p := strings.TrimPrefix(line, progName+" ")
		if i := strings.Index(p, " —— "); i >= 0 {
			p = p[:i]
		}
		g, ok := cmdGroupOf(p)
		if !ok {
			t.Errorf("命中行命令 %q 在组表里找不到组（零组）", p)
			continue
		}
		tag := "〔组 " + g.ID + " · " + g.Title + "〕"
		if !strings.Contains(line, tag) {
			t.Errorf("命中行缺组名 %s：%q", tag, line)
		}
	}
}
