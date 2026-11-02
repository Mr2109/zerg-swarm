package main

// skills_refs_dangling_test.go —— 技能库死指针闸（GAP-20260926-48）
//
// 病：仓内死指针门（check-dangling-refs）只扫仓，**不扫技能库** ⇒ ~/.hermes/skills 里
// 指向仓内件的引用烂掉（件改名/搬走/删掉）没有任何闸会红。
//
// 做法（刻意**不加新命令面**，躲开「新命令要五处登记」那条发散）：
//   · 本件是判据件，随 `go test ./cmd/zerg` 自动跑 —— 贵步/受影响包两条路都覆盖到；
//   · 根：$ZERG_SKILLS_ROOT，缺省 ~/.hermes/skills；本机没有 ⇒ t.Skip（别的机器不误红）；
//   · 判据：每处 `前缀/…` 反引号引用，只要**仓根**或**该技能自己的目录**下存在 ⇒ 不是死指针；
//   · 基线：testdata/skills-refs-baseline.json（**只许缩减**）。新出现的死指针 ⇒ 红并逐条点名；
//     已修掉的 ⇒ 只提示「可以下调基线」，不当红（否则修一件就得改一次基线，修不动）。

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var skillsRefRE = regexp.MustCompile("`((?:scripts|core|agent|ui|wall|gateway|docs)/[A-Za-z0-9_./\\-]+)`")

func skillsRootForTest() string {
	if v := os.Getenv("ZERG_SKILLS_ROOT"); v != "" {
		return v
	}
	// 默认**不扫**：`~/.hermes/skills` 是 Hermes 的技能库，不是虫族的制品。
	// 虫族闸拿它当提交阻断条件属越界（GAP：Mr2109 2026-11-02 拍）。
	// 要跑这条闸就显式给 ZERG_SKILLS_ROOT（人工巡检用），默认 t.Skip。
	return ""
}

// skillsDeadRefs —— 现读死指针集（"<技能相对路径>|<引用>" ⇒ true）。
func skillsDeadRefs(t *testing.T, root, repoRoot string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	err := filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() || !strings.HasSuffix(p, ".md") {
			return nil
		}
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		dir := filepath.Dir(p)
		for _, m := range skillsRefRE.FindAllStringSubmatch(string(b), -1) {
			ref := m[1]
			if _, e := os.Stat(filepath.Join(repoRoot, ref)); e == nil {
				continue
			}
			if _, e := os.Stat(filepath.Join(dir, ref)); e == nil {
				continue
			}
			out[rel+"|"+ref] = true
		}
		return nil
	})
	if err != nil {
		t.Fatalf("扫技能库失败：%v", err)
	}
	return out
}

func loadSkillsBaseline(t *testing.T, path string) map[string]bool {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读基线失败（%s）：%v", path, err)
	}
	var rows []string
	if err := json.Unmarshal(b, &rows); err != nil {
		t.Fatalf("基线不是字符串数组：%v", err)
	}
	out := map[string]bool{}
	for _, r := range rows {
		out[r] = true
	}
	return out
}

// skillsRepoBasenameIndex —— 仓内 basename ⇒ 相对路径（跳过产物/工具目录）。
// 用途：死指针报红时给出「同名唯一候选 + 可直接粘的修正命令」，而不是只说"去改"。
//
// ★ skip 集合必须含 `venv` / `data`（本机 `tools/ocr/venv` 一个目录就 18,138 件；`data/` 是运行期
// 产物）：漏一个名字，索引就从 ~3 千项涨到 23,408 项 —— 而这**只在「已有死指针」的红路径上**点火
// （暖态 87–155ms，阵列排队档 74ms/stat ⇒ ~29 分钟）。
// ★ 跳过的代价必须写进提示文案（见 skillsIdxSkipNote）：候选可能不全，不许默默跳过。
var skillsIdxSkipDirs = map[string]bool{
	".git": true, "bin": true, "dist": true, "target": true, "node_modules": true, ".zerg": true,
	"venv": true, "data": true,
}

// skillsIdxSkipNote —— 上表跳过的目录，逐字写进「同名候选」提示里（文案要诚实，不默默跳）。
const skillsIdxSkipNote = "⚠ 已跳过工具目录（bin·dist·target·node_modules·.git·.zerg·venv·data），同名候选可能不全"

func skillsRepoBasenameIndex(repoRoot string) map[string][]string {
	idx := map[string][]string{}
	_ = filepath.Walk(repoRoot, func(p string, info os.FileInfo, err error) error {
		if err != nil || info == nil {
			return nil
		}
		if info.IsDir() {
			if p != repoRoot && skillsIdxSkipDirs[info.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		rel, e := filepath.Rel(repoRoot, p)
		if e != nil {
			return nil
		}
		idx[info.Name()] = append(idx[info.Name()], filepath.ToSlash(rel))
		return nil
	})
	return idx
}

// skillsRepoRootForRefs —— 死指针判「存在于不在」的那棵**树**（缺口 `GAP-20260927-79` 的残余面）。
//
// 病（快速档实测 · 2026-10-28）：`repo commit` 跑闸取**索引面**（`materializeIndex` ⇒ `.zerg-gate-idx-*`
// 物化树，只含**本次暂存的件**）。而技能库里点到 `ui/target` · `wall/target` · `agent/bin/` ·
// `core/internal/agent/.zerg/` 这类**本机产物面**（从不如库）的引用，在索引面里一律「不存在」
// ⇒ 判「技能库新增死指针」一批（实测 44 条，基线 331 不许抬）。可技能库指的是**真仓**里的路径 ——
// 本机产物也是真仓里的东西 ⇒ 判树该取**真仓**，不是这一笔的切片。
//
// 口径：只换**判树**，不换判据 —— 引用在真仓（或该技能自己的目录）下找不到 ⇒ **照旧算死指针**。
// 普通档（非物化树 / 两枚仓根旋钮不分叉）⇒ 逐字返回原树，行为一字不变。
// 真仓定位：物化树那枚 `.git` 是**指向真仓 `.git` 的符号链接**（`materializeIndex` 逐字如此）⇒
// 落点的父目录即真仓根。取不到 ⇒ 用原树（**不猜**、不放宽）。
func skillsRepoRootForRefs(t *testing.T, repoRoot string) string {
	t.Helper()
	abs, err := filepath.Abs(repoRoot)
	if err != nil {
		return repoRoot
	}
	isSlice := strings.HasPrefix(filepath.Base(abs), ".zerg-gate-idx-")
	gateRoot, cliRoot := os.Getenv("ZERG_GATE_REPO_ROOT"), os.Getenv("ZERG_REPO")
	diverged := false
	if gateRoot != "" && cliRoot != "" {
		ga, e1 := filepath.Abs(gateRoot)
		ca, e2 := filepath.Abs(cliRoot)
		diverged = e1 == nil && e2 == nil && ga != ca
	}
	if !isSlice && !diverged {
		return abs
	}
	// isRealRepo —— 「真仓」的判法：`core/` 在，且 `.git` 是**目录本身**（物化树那枚是链接 ⇒ 不算）。
	isRealRepo := func(p string) bool {
		if p == "" {
			return false
		}
		if st, e := os.Stat(filepath.Join(p, "core")); e != nil || !st.IsDir() {
			return false
		}
		st, e := os.Lstat(filepath.Join(p, ".git"))
		return e == nil && st.IsDir() && st.Mode()&os.ModeSymlink == 0
	}
	for _, cand := range []string{cliRoot, gateRoot} {
		if cand == "" {
			continue
		}
		ca, e := filepath.Abs(cand)
		if e != nil || ca == abs {
			continue
		}
		if isRealRepo(ca) {
			t.Logf("★ matRoot 面（物化索引树 %s）⇒ 死指针判**真仓** %s（本机产物面只在真仓里）", abs, ca)
			return ca
		}
	}
	if target, e := os.Readlink(filepath.Join(abs, ".git")); e == nil {
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(abs), target)
		}
		if r := filepath.Dir(filepath.Clean(target)); isRealRepo(r) {
			t.Logf("★ matRoot 面（物化索引树 %s）⇒ 死指针判**真仓** %s（由 `.git` 链接落点推得）", abs, r)
			return r
		}
	}
	return abs
}

func TestSkillsRefsNoNewDangling(t *testing.T) {
	root := skillsRootForTest()
	if root == "" {
		t.Skip("找不到技能库根")
	}
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		t.Skip("本机没有技能库（" + root + "）⇒ 不适用")
	}
	repoRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatalf("定位仓根失败：%v", err)
	}
	// ★ 缺口 `GAP-20260927-79` 的残余面：物化索引树（`repo commit` 跑闸的面）只含本次暂存的件 ⇒
	//   技能库点到本机产物面（`ui/target` 一类，从不如库）的引用会成片「死」⇒ 判树改取**真仓**。
	repoRoot = skillsRepoRootForRefs(t, repoRoot)
	now := skillsDeadRefs(t, root, repoRoot)
	base := loadSkillsBaseline(t, filepath.Join("testdata", "skills-refs-baseline.json"))

	var added []string
	for k := range now {
		if !base[k] {
			added = append(added, k)
		}
	}
	var fixed []string
	for k := range base {
		if !now[k] {
			fixed = append(fixed, k)
		}
	}
	sort.Strings(added)
	sort.Strings(fixed)

	if len(fixed) > 0 {
		t.Logf("↓ 已修掉 %d 条（基线可下调）：%v", len(fixed), fixed[:min(len(fixed), 5)])
	}
	if len(added) > 0 {
		idx := skillsRepoBasenameIndex(repoRoot)
		var lines []string
		for _, k := range added[:min(len(added), 20)] {
			parts := strings.SplitN(k, "|", 2)
			if len(parts) != 2 {
				lines = append(lines, k)
				continue
			}
			skillRel, ref := parts[0], parts[1]
			abs := filepath.Join(root, skillRel)
			cands := idx[filepath.Base(ref)]
			switch len(cands) {
			case 1:
				lines = append(lines, fmt.Sprintf("%s ⇒ %s 不存在\n    候选（同名唯一）：%s\n    %s\n    修法（可直接粘）：perl -0pi -e 's#\\Q%s\\E#%s#g' %q",
					skillRel, ref, cands[0], skillsIdxSkipNote, ref, cands[0], abs))
			case 0:
				lines = append(lines, fmt.Sprintf("%s ⇒ %s 不存在\n    无同名候选 ⇒ 占位/示例：去掉反引号，或写全限定名\n    %s（⇒「无候选」只在被索引的树里成立）",
					skillRel, ref, skillsIdxSkipNote))
			default:
				lines = append(lines, fmt.Sprintf("%s ⇒ %s 不存在\n    同名候选 %d 个（需人判）：%s\n    %s",
					skillRel, ref, len(cands), strings.Join(cands[:min(len(cands), 5)], " · "), skillsIdxSkipNote))
			}
		}
		t.Fatalf("技能库新增死指针 %d 条（基线 %d → 现读 %d）——\n  %s\n",
			len(added), len(base), len(now), strings.Join(lines, "\n  "))
	}
	t.Logf("技能库引用面：现读死指针 %d 条 · 基线 %d 条 · 新增 0", len(now), len(base))
}

// TestSkillsRefsMatRootJudgesRealRepo —— 缺口 `GAP-20260927-79` 的残余面的**成对负控**。
//
//	正控：物化索引树（`.zerg-gate-idx-*` · `.git` 是指向真仓的链接）下，点到「真仓有、切片没有」
//	      的本机产物面（`ui/target`）**不判死**（判树取真仓）。
//	负控㈠：两边都没有的引用（`ui/ghost`）**照旧判死** —— 换判树没把牙拔掉。
//	负控㈡：普通档（非物化树）⇒ 判树就是自己，行为逐字不变（真仓里没有的照旧死）。
func TestSkillsRefsMatRootJudgesRealRepo(t *testing.T) {
	// 本用例只碰夹具：把两枚仓根旋钮清空，免被外部（门跑/快速档）环境换掉判树的推理链
	t.Setenv("ZERG_REPO", "")
	t.Setenv("ZERG_GATE_REPO_ROOT", "")
	base := t.TempDir()
	real := filepath.Join(base, "Zerg")
	for _, d := range []string{filepath.Join(real, "core"), filepath.Join(real, "ui", "target"), filepath.Join(real, ".git")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("建夹具目录失败（%s）：%v", d, err)
		}
	}
	slice := filepath.Join(base, ".zerg-gate-idx-fixture")
	if err := os.MkdirAll(filepath.Join(slice, "core"), 0o755); err != nil {
		t.Fatalf("建切片夹具失败：%v", err)
	}
	if err := os.Symlink(filepath.Join(real, ".git"), filepath.Join(slice, ".git")); err != nil {
		t.Fatalf("建切片 `.git` 链接失败：%v", err)
	}
	skills := filepath.Join(base, "skills", "demo")
	if err := os.MkdirAll(skills, 0o755); err != nil {
		t.Fatalf("建技能夹具失败：%v", err)
	}
	if err := os.WriteFile(filepath.Join(skills, "x.md"),
		[]byte("产物面 `ui/target` · 幽灵 `ui/ghost`\n"), 0o644); err != nil {
		t.Fatalf("写技能夹具失败：%v", err)
	}

	// 正控：判树被换成真仓
	if got := skillsRepoRootForRefs(t, slice); got != real {
		t.Fatalf("正控：物化树的判树应取真仓 %s，实得 %s", real, got)
	}
	dead := skillsDeadRefs(t, filepath.Join(base, "skills"), skillsRepoRootForRefs(t, slice))
	if dead["demo/x.md|ui/target"] {
		t.Errorf("正控失败：`ui/target` 在真仓里在盘，不该判死")
	}
	// 负控㈠：真仓里也没有 ⇒ 必须仍判死（判据强度没放）
	if !dead["demo/x.md|ui/ghost"] {
		t.Errorf("负控㈠失败：`ui/ghost` 两边都没有，必须判死（判树换了、牙不能掉）")
	}
	// 负控㈡：普通档 ⇒ 判树逐字就是自己，两条引用照旧按原树判
	if got := skillsRepoRootForRefs(t, real); got != real {
		t.Errorf("负控㈡失败：普通档的判树应逐字不变（%s），实得 %s", real, got)
	}
	plain := skillsDeadRefs(t, filepath.Join(base, "skills"), real)
	if plain["demo/x.md|ui/target"] || !plain["demo/x.md|ui/ghost"] {
		t.Errorf("负控㈡失败：普通档读数应仍是「target 活 · ghost 死」，实得 %v", plain)
	}
}
