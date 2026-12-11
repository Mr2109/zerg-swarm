package main

// plan_binding.go — 写面 × 计划绑定 的登记表 ＋ 棘轮（任务 task-1793904850573773000 · L1-T6）。
//
// 病：三处写面（`fs write` / `dev edit` / `dev rollback`）各落各的审计行，但没有一处把这一笔写
//   绑到一份**已批的计划**（`plan_id`）上 —— 审计说得清「改了哪件」，说不清「按哪份计划改」；
//   契约链（plan/apply 那条 `plan_id`）与落地之间断了一节。
//
// 治法（本单只做**登记表 ＋ 棘轮**，✗ 不改三处写面实现）：
//   表   = scripts/gates/plan-bindings.json（schema ＋ unbound_max ＋ bindings_min ＋ 四个说明格）；
//   棘轮 = `--check` 现读盘面比对 · `--emit` 按现读收紧（上限取小、下限取大 · 同 afmRatchetTighten 口径）。
//
// 现读口径（✗ 读表里的自述数：表是派生物，新写面 / 新绑定都不改它）：
//   · 写面调用点 = core/cmd/zerg 下**非测试件**里 `run:` 字段指向该面处理器的那一行。
//     三处逐一现读；某面 0 处或多处 ⇒ 读数域不全 ⇒ rc=2（不拿半份读数冒充全量）。
//   · 已绑 = 该处理器**正文**（`func <名>(` 起按花括号精确切 · 去注释、跳字符串）里真把 `PlanID`
//     落进审计行（`PlanID: planTraceID(inv)` 这一形态），**或**沿包内顶层函数的调用闭包（深度 ≤ 3）
//     走到这样一个正文 —— 写面的审计行常在辅助件里拼（`fs write` 在 `cmdFSWrite` 本体 ·
//     `dev edit` 在 `editAuditLine` 那一格），只看一层会把已绑的写面读成未绑。
//     ★ 判的是**落审计行**，不是「受守卫拦」：`dev rollback` 经 `writeActorGuard` 同受 plan 守卫，
//       但它的回滚行不落 `PlanID` ⇒ 读到未绑（拦得住，记不下来 —— 这正是本表要留的那一格缺口）。
//     ☆ 只在注释 / 帮助文本里提一句 ⇒ 仍算未绑（那是话，不是闸）。
//
// 判据（失败面）：
//   P1 未绑写面数 > unbound_max ⇒ 红（写面没接绑定 · 或既有绑定被拆）
//   P2 已绑写面数 < bindings_min ⇒ 红（有处绑定失效）
//   表读不到 / 解析失败 / 缺 unbound_max 或 bindings_min / 调用点不全 ⇒ rc=2（fail-closed）。
//
// 接线（照实）：入口 `planBindingGateMain` 与 inproc 表同签名，但本单**不往 gate_inproc_table.go
//   加键** —— 加键就进 `check-py-go-pairing-drift` 的扫描面（在册键要求 scripts/gates 下同名真身
//   ＋ judge-registry 里给出路径），那是另一条登记链。接线时一行：`check-plan-bindings` ⇒ 本入口。

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	pbTableRel = pathScriptsGates + "/plan-bindings.json"
	pbProg     = "check-plan-bindings"
	pbUsage    = "用法：check-plan-bindings (--check | --emit) [--root <仓根>]\n"
	// pbMarker / pbMarkerAlt —— 「已绑」的机械判据：处理器正文里的绑定读点标识。
	pbMarker    = "PlanID"
	pbMarkerAlt = "planBinding"
)

// pbSurface —— 一处写面：人面命令名 ＋ 其处理器函数名（`run:` 指的就是它）。
type pbSurface struct {
	Cmd   string
	Entry string
}

// pbSurfaces —— 写面名册（三处 · 顺序即人面报数序）。新增写面加一行即可（P1 会当场要求绑）。
var pbSurfaces = []pbSurface{
	{"fs write", "cmdFSWrite"},
	{"dev edit", "cmdDevEdit"},
	{"dev rollback", "cmdDevRollback"},
}

// pbBase —— 登记表里的两个数。用指针：缺键（nil）与 0 **不是**一回事 ⇒ 缺键 rc=2。
type pbBase struct {
	Schema      string `json:"schema"`
	UnboundMax  *int   `json:"unbound_max"`
	BindingsMin *int   `json:"bindings_min"`
}

// pbLive —— 现读结果：已绑 / 未绑（人面命令名，已排序）。
type pbLive struct {
	Bound   []string
	Unbound []string
}

// pbPkgSources —— 现读 core/cmd/zerg 下**非测试** Go 件正文（判据的唯一输入面）。
func pbPkgSources(root string) (map[string]string, error) {
	dir := filepath.Join(root, pathCmdZergDir)
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("%s 读不到：%v", pathCmdZergDir, err)
	}
	out := map[string]string{}
	for _, e := range ents {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			return nil, fmt.Errorf("%s/%s 读不到：%v", pathCmdZergDir, n, err)
		}
		out[n] = string(b)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s 下 0 件 Go（读数域为空 ≠ 全绿）", pathCmdZergDir)
	}
	return out, nil
}

// pbRunSites —— 一个件里 `run:` 指向该处理器的调用点行数。
func pbRunSites(text, entry string) int {
	re := regexp.MustCompile(`(?m)^[ \t]*run:[ \t]*` + regexp.QuoteMeta(entry) + `[ \t]*,?[ \t]*$`)
	return len(re.FindAllString(text, -1))
}

// pbStripComments —— 去 // 与 /* */ 注释（保留换行，行号无关紧要但正文要真）。
func pbStripComments(s string) string {
	var b strings.Builder
	inBlock := false
	for i := 0; i < len(s); i++ {
		if inBlock {
			if i+1 < len(s) && s[i] == '*' && s[i+1] == '/' {
				inBlock = false
				i++
				continue
			}
			if s[i] == '\n' {
				b.WriteByte('\n')
			}
			continue
		}
		if i+1 < len(s) && s[i] == '/' && s[i+1] == '/' {
			for i < len(s) && s[i] != '\n' {
				i++
			}
			if i < len(s) {
				b.WriteByte('\n')
			}
			continue
		}
		if i+1 < len(s) && s[i] == '/' && s[i+1] == '*' {
			inBlock = true
			i++
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// pbDepth —— 调用闭包的深度上限（够到「处理器 → 审计/守卫辅助」这三跳 · 再深就难免误连）。
const pbDepth = 3

// pbCallRe —— 调用形（只认包内顶层函数名 · 落表时再筛）。
var pbCallRe = regexp.MustCompile(`\b([A-Za-z_][A-Za-z0-9_]*)\s*\(`)

var pbFuncHeadRe = regexp.MustCompile(`(?m)^func ([A-Za-z_][A-Za-z0-9_]*)[ \t]*\(`)

// pbSliceBody —— 从 `func` 起按**花括号**精确切正文；字符串 / rune / 反引号内的括号不计数
// （按 `\nfunc ` 切会把函数之后的结构体定义卷进来 —— `json:"plan_id"` 那种标签会造出假绑定）。
func pbSliceBody(text string, start int) string {
	i := strings.IndexByte(text[start:], '{')
	if i < 0 {
		return text[start:]
	}
	depth := 0
	for j := start + i; j < len(text); j++ {
		switch c := text[j]; c {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return text[start : j+1]
			}
		case '"', '\'':
			q := c
			for j++; j < len(text); j++ {
				if text[j] == '\\' {
					j++
					continue
				}
				if text[j] == q {
					break
				}
			}
		case '`':
			for j++; j < len(text) && text[j] != '`'; j++ {
			}
		}
	}
	return text[start:]
}

// pbFuncBodies —— 全包**顶层函数**正文表：名 → 去注释、花括号精确切的正文。
func pbFuncBodies(srcs map[string]string) map[string]string {
	out := map[string]string{}
	for _, raw := range srcs {
		txt := pbStripComments(raw)
		for _, m := range pbFuncHeadRe.FindAllStringSubmatchIndex(txt, -1) {
			out[txt[m[2]:m[3]]] = pbSliceBody(txt, m[0])
		}
	}
	return out
}

// pbBoundVia —— 从处理器出发沿包内调用闭包（深度 ≤ pbDepth）找「落 PlanID 的审计行」。
func pbBoundVia(bodies map[string]string, entry string) (bool, string) {
	type node struct {
		name string
		d    int
	}
	seen := map[string]bool{entry: true}
	queue := []node{{entry, 0}}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		body, ok := bodies[cur.name]
		if !ok {
			continue
		}
		if strings.Contains(body, pbMarker) || strings.Contains(body, pbMarkerAlt) {
			return true, cur.name
		}
		if cur.d >= pbDepth {
			continue
		}
		for _, m := range pbCallRe.FindAllStringSubmatch(body, -1) {
			callee := m[1]
			if seen[callee] {
				continue
			}
			if _, isFunc := bodies[callee]; !isFunc {
				continue
			}
			seen[callee] = true
			queue = append(queue, node{callee, cur.d + 1})
		}
	}
	return false, ""
}

// pbReadLive —— 现读三处写面：调用点恰 1 处 ＋ 处理器正文找得到，才敢判绑定。
func pbReadLive(root string) (pbLive, error) {
	var out pbLive
	srcs, err := pbPkgSources(root)
	if err != nil {
		return out, err
	}
	bodies := pbFuncBodies(srcs)
	for _, s := range pbSurfaces {
		sites := 0
		for _, txt := range srcs {
			sites += pbRunSites(txt, s.Entry)
		}
		if sites != 1 {
			return out, fmt.Errorf("写面「%s」的调用点现读 %d 处（期望恰 1 处：`run:` 字段 → %s）⇒ 读数域不全",
				s.Cmd, sites, s.Entry)
		}
		if _, ok := bodies[s.Entry]; !ok {
			return out, fmt.Errorf("写面「%s」的处理器 %s 正文找不着 ⇒ 判不了", s.Cmd, s.Entry)
		}
		if bound, _ := pbBoundVia(bodies, s.Entry); bound {
			out.Bound = append(out.Bound, s.Cmd)
		} else {
			out.Unbound = append(out.Unbound, s.Cmd)
		}
	}
	sort.Strings(out.Bound)
	sort.Strings(out.Unbound)
	return out, nil
}

// pbJoinOrDash —— 空集给人面一个 `—`（✗ 印空串让人以为是漏印）。
func pbJoinOrDash(xs []string) string {
	if len(xs) == 0 {
		return "—"
	}
	return strings.Join(xs, " / ")
}

// pbPct —— 已绑比例（整数百分比 · 分母 0 时印 0）。
func pbPct(a, b int) int {
	if b <= 0 {
		return 0
	}
	return a * 100 / b
}

// pbLoadBase —— 读表；读不到 / 解析失败 / 缺数键一律 error（调用方 rc=2 · 表缺失不比「无绑定」轻）。
func pbLoadBase(root string) (pbBase, string, string, error) {
	var base pbBase
	basePath := filepath.Join(root, pathScriptsGates, "plan-bindings.json")
	bb, err := os.ReadFile(basePath)
	if err != nil {
		return base, basePath, "", fmt.Errorf("登记表读不到（%s）：%v", pbTableRel, err)
	}
	text := string(bb)
	if err := json.Unmarshal(bb, &base); err != nil {
		return base, basePath, text, fmt.Errorf("登记表解析失败（%s）：%v", pbTableRel, err)
	}
	if base.UnboundMax == nil || base.BindingsMin == nil {
		return base, basePath, text, fmt.Errorf("登记表缺键（unbound_max / bindings_min 都必需 —— 缺键 ≠ 0）：%s", pbTableRel)
	}
	return base, basePath, text, nil
}

// planBindingCheck —— 0 通过 / 1 红 / 2 判不了（本门**无表即 2**：表是判据的唯一分母，缺了不许绿）。
func planBindingCheck(stdout, stderr io.Writer, root string) int {
	base, basePath, _, err := pbLoadBase(root)
	if err != nil {
		fmt.Fprintf(stderr, "✗ %v ⇒ 判不了（fail-closed）\n", err)
		return 2
	}
	live, err := pbReadLive(root)
	if err != nil {
		fmt.Fprintf(stderr, "✗ 写面读数域不全：%v ⇒ 判不了\n", err)
		return 2
	}
	rc := 0
	if len(live.Unbound) > *base.UnboundMax {
		fmt.Fprintf(stderr, "✗ P1 未绑写面 %d > 上限 %d ⇒ 有写面没接 plan_id 绑定（现读未绑：%s · 棘轮只许变好）\n",
			len(live.Unbound), *base.UnboundMax, pbJoinOrDash(live.Unbound))
		rc = 1
	}
	if len(live.Bound) < *base.BindingsMin {
		fmt.Fprintf(stderr, "✗ P2 已绑写面 %d < 下限 %d ⇒ 有处绑定失效（现读已绑：%s · 基线承诺的那处绑定已被拆）\n",
			len(live.Bound), *base.BindingsMin, pbJoinOrDash(live.Bound))
		rc = 1
	}
	if rc == 0 {
		fmt.Fprintf(stdout, "✓ 计划绑定：已绑 %d/%d（%d%%）· 未绑 %d ≤ %d · 已绑 %d ≥ %d（现读盘面 · 表 %s）\n",
			len(live.Bound), len(pbSurfaces), pbPct(len(live.Bound), len(pbSurfaces)),
			len(live.Unbound), *base.UnboundMax, len(live.Bound), *base.BindingsMin, basePath)
	}
	return rc
}

// planBindingEmit —— 按现读**收紧**两个数：上限取小、下限取大；✗ 反向不上调（自动放宽 = 把关拆掉）。
// 只改已存在的键（缺键已在 pbLoadBase 里 rc=2 · 不代填）。
func planBindingEmit(stdout, stderr io.Writer, root string) int {
	base, basePath, text, err := pbLoadBase(root)
	if err != nil {
		fmt.Fprintf(stderr, "✗ %v ⇒ 本次未收紧（✗ 无表不代建：首次上线由人写）\n", err)
		return 2
	}
	live, err := pbReadLive(root)
	if err != nil {
		fmt.Fprintf(stderr, "✗ 写面读数域不全：%v ⇒ 本次未收紧\n", err)
		return 2
	}
	fromU, fromB := *base.UnboundMax, *base.BindingsMin
	toU := minInt(fromU, len(live.Unbound))
	toB := maxInt(fromB, len(live.Bound))
	parts := []string{}
	if toU != fromU {
		nt, ok := afmBaseSetInt(text, "unbound_max", toU)
		if !ok {
			fmt.Fprintf(stderr, "✗ 登记表里 unbound_max 改不动（%s）⇒ 本次未收紧\n", pbTableRel)
			return 2
		}
		text = nt
		parts = append(parts, fmt.Sprintf("unbound_max %d → %d", fromU, toU))
	}
	if toB != fromB {
		nt, ok := afmBaseSetInt(text, "bindings_min", toB)
		if !ok {
			fmt.Fprintf(stderr, "✗ 登记表里 bindings_min 改不动（%s）⇒ 本次未收紧\n", pbTableRel)
			return 2
		}
		text = nt
		parts = append(parts, fmt.Sprintf("bindings_min %d → %d", fromB, toB))
	}
	liveLine := fmt.Sprintf("（现读：已绑 %d/%d ＝ %d%% · 未绑 %d）",
		len(live.Bound), len(pbSurfaces), pbPct(len(live.Bound), len(pbSurfaces)), len(live.Unbound))
	if len(parts) == 0 {
		fmt.Fprintf(stdout, "✓ 计划绑定登记表已是最严（未变）：unbound_max %d · bindings_min %d %s\n",
			fromU, fromB, liveLine)
		return 0
	}
	if err := os.WriteFile(basePath, []byte(text), 0o644); err != nil {
		fmt.Fprintf(stderr, "✗ 登记表写回失败（%s）：%v\n", pbTableRel, err)
		return 2
	}
	fmt.Fprintf(stdout, "✓ 计划绑定登记表已按现读收紧（✗ 反向不上调）：%s %s\n", strings.Join(parts, " · "), liveLine)
	return 0
}

// planBindingGateMain —— 入口（与 gateCheckGoEntry 同签名 · 缺 --check/--emit 一律 rc=2）。
func planBindingGateMain(stdout, stderr io.Writer, argv []string) int {
	check, emit := false, false
	root := ""
	for i := 0; i < len(argv); i++ {
		tok := argv[i]
		switch {
		case tok == "--check":
			check = true
		case tok == "--emit":
			emit = true
		case tok == "--root" && i+1 < len(argv):
			i++
			root = argv[i]
		case strings.HasPrefix(tok, "--root="):
			root = strings.TrimPrefix(tok, "--root=")
		case tok == "-h" || tok == "--help":
			fmt.Fprint(stdout, pbUsage)
			return 0
		default:
			fmt.Fprintf(stderr, "%s: unrecognized arguments: %s\n", pbProg, tok)
			return 2
		}
	}
	if check == emit {
		fmt.Fprint(stderr, pbUsage)
		return 2
	}
	if root == "" {
		root = afmDefaultRoot()
	}
	if check {
		return planBindingCheck(stdout, stderr, root)
	}
	return planBindingEmit(stdout, stderr, root)
}
