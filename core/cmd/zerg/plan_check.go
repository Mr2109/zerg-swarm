// plan_check.go —— `zerg plan check <件>`：一份意图件的**十一条机检**（L1-T7 · task-1793904850630182000）。
//
// 为什么有这件：意图件（`zerg plan …` 产出的那份）是「先算计划、后动手」的唯一真源，可它此前
// **只有产出侧**，没有一条能当面判「这份计划照做会不会出事」的机检 ⇒ 一份把 `expect_rc` 写成 7、
// `targets` 整格漏掉、`<件>` 占位原样留着的计划，读起来跟合格件长得一样。本件把**十一类病**逐条判红，
// 其中第 11 条是「plan 步骤不允许写 git」（git 写面子命令：commit/push/reset/add/rm ＋
// checkout/switch/restore/stash/clean/merge/rebase/cherry-pick/revert/apply/am/mv/init/clone/tag -d）。
// 每条判词点名「哪一步 / 哪个字段 / 期望什么」—— 判词是给人照着改的，不是给机器打分的。
//
// 边界（照实）：
//
//	· 只读一件、零副作用（不写盘、不起进程、不联网）；
//	· ✗ 不改 `plan` 的结构定义（`planDoc` / `planEnvelope` 在 family_fusion.go —— 那一路正在改）：
//	  本件用**本文件自有的** JSON 视图（`planCheckStep`）读件 ⇒ 结构定义怎么演进都拖不红本件；
//	· 第 3 条**不是**「只认 zerg 命令树」：一份计划里必然有 `go build` / `gofmt -l` / `bash scripts/…`
//	  这类外部工具步，把它们判红等于逼人绕开机检（自锁）⇒ 外部工具走**短名单**（`planExternalToolNote`）；
//	· 只按题面那十条 ＋ 第 11 条判，✗ 不发明第十二条（「回指点得着」「摘要可复算」属 L2/L3，不在此）。
//
// 件的形状（三种都收，读到什么判什么）：
//
//	M6 包封 `{"items":[{…}]}` · 裸计划对象 `{"plan_id":…,"steps":[…]}` · 裸步数组 `[…]`
//	（裸步数组必然缺 plan_id ⇒ 第 1 条判红 —— 不替它编一个）。
//
// 退码：十一条全过 ⇒ 0；任一处判红 ⇒ 2（逐条点名）；件读不出来 / 不是合法 JSON ⇒ 2（不给结论）。
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const planCheckUsage = "zerg plan check <件> [--json <字段>]"

// planExpectedRCs —— 第 6 条检查的闭集（照 §三 主表：成功 / 失败 / 用法 / 部分 / 未认证 /
// 阻断 / 资源 / 超时 / 不可达 / 冲突 / 人打断）。✗ 不从「别处跑出过什么码」推，只认这张表。
var planExpectedRCs = []int{0, 1, 2, 3, 4, 8, 10, 11, 12, 14, 130}

func planRCInSet(rc int) bool {
	for _, v := range planExpectedRCs {
		if v == rc {
			return true
		}
	}
	return false
}

func planRCSetText() string {
	parts := make([]string, 0, len(planExpectedRCs))
	for _, v := range planExpectedRCs {
		parts = append(parts, strconv.Itoa(v))
	}
	return strings.Join(parts, "/")
}

// planCheckStep —— 一步的**本文件自有**视图（✗ 不引用 planDoc：那条结构另有其在改的一路）。
// 判「给了空值」与「没给」是两件事 ⇒ rollback / preconditions 收原始字节，其余可缺格收指针。
type planCheckStep struct {
	Step          *int            `json:"step"`
	Cmd           string          `json:"cmd"`
	Effect        string          `json:"effect"`
	Targets       []string        `json:"targets"`
	Rollback      json.RawMessage `json:"rollback"`
	ExpectRC      *int            `json:"expect_rc"`
	Preconditions json.RawMessage `json:"preconditions"`
	CheckCmd      string          `json:"check_cmd"`
	CheckExpectRC *int            `json:"check_expect_rc"`
	Why           string          `json:"why"`
}

type planCheckDoc struct {
	PlanID string          `json:"plan_id"`
	Steps  []planCheckStep `json:"steps"`
}

// planCheckLoad —— 读件：三种形状归一到一个 `planCheckDoc`。
func planCheckLoad(b []byte) (planCheckDoc, error) {
	trim := strings.TrimSpace(string(b))
	if trim == "" {
		return planCheckDoc{}, fmt.Errorf("件是空的（0 字节 / 只有空白）")
	}
	if strings.HasPrefix(trim, "[") {
		var steps []planCheckStep
		if err := json.Unmarshal([]byte(trim), &steps); err != nil {
			return planCheckDoc{}, err
		}
		return planCheckDoc{Steps: steps}, nil
	}
	var raw struct {
		PlanID string          `json:"plan_id"`
		Steps  []planCheckStep `json:"steps"`
		Items  []planCheckDoc  `json:"items"`
	}
	if err := json.Unmarshal([]byte(trim), &raw); err != nil {
		return planCheckDoc{}, err
	}
	if len(raw.Steps) > 0 || strings.TrimSpace(raw.PlanID) != "" {
		return planCheckDoc{PlanID: raw.PlanID, Steps: raw.Steps}, nil
	}
	if len(raw.Items) > 0 {
		return raw.Items[0], nil
	}
	// 空对象 / 只有别的键 ⇒ 原样交给检查（plan_id 与 steps 各自判红，不在这里替它补）。
	return planCheckDoc{}, nil
}

// planFinding —— 一条判词。`Step` 用**记录位置**（1 起 · 0 = 件级）—— 步号本身坏了的时候，
// 位置是唯一还指得准的东西（判词里另点名它自称的 `step` 值）。
type planFinding struct {
	Rule   int
	Step   int
	Field  string
	Expect string
	Got    string
	Text   string
}

func (f planFinding) stepText() string {
	if f.Step <= 0 {
		return "件级"
	}
	return "第 " + strconv.Itoa(f.Step) + " 步"
}

func (f planFinding) line() string {
	return fmt.Sprintf("[检查%d] %s · 字段 %s · 期望 %s · 实得 %s —— %s",
		f.Rule, f.stepText(), f.Field, f.Expect, f.Got, f.Text)
}

var planPlanIDRE = regexp.MustCompile(`^PLAN-[A-Za-z0-9-]{4,64}$`)
var planEnvAssignRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
var planVarRE = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}|\$([A-Za-z_][A-Za-z0-9_]*)`)
var planAngleRE = regexp.MustCompile(`<([^<>\s]{1,60})>`)
var planWordRE = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)

// planDeclaredNames —— 占位「已声明」的判据面：把 preconditions 整段序列化，键名与串值里的
// 标识符都算声明（`vars` 的键、`snapshot` 里的 `$X=…`、`ref` 散文里点到的名字）。
// ★ 这是**宽**的一侧（宁可少报「未声明」也不咬人）；题面要的只是「占位到底声明过没有」。
func planDeclaredNames(pre json.RawMessage) (map[string]bool, string) {
	names := map[string]bool{}
	if len(pre) == 0 || string(pre) == "null" {
		return names, ""
	}
	var v any
	if err := json.Unmarshal(pre, &v); err != nil {
		return names, string(pre)
	}
	blob, _ := json.Marshal(v)
	s := string(blob)
	var walk func(any)
	walk = func(x any) {
		switch t := x.(type) {
		case map[string]any:
			for k, val := range t {
				names[k] = true
				walk(val)
			}
		case []any:
			for _, val := range t {
				walk(val)
			}
		case string:
			for _, w := range planWordRE.FindAllString(t, -1) {
				names[w] = true
			}
		}
	}
	walk(v)
	// 串里出现过的 `$X` / `${X}` 形态也算（`snapshot` 里 `$ROOT=…` 这种写法）。
	for _, m := range planVarRE.FindAllStringSubmatch(s, -1) {
		for _, g := range m[1:] {
			if g != "" {
				names[g] = true
			}
		}
	}
	return names, s
}

// planPlaceholders —— 第 9 条要判的两种占位：`<…>` 与 `$X` / `${X}`。
func planPlaceholders(cmd string) []string {
	var out []string
	for _, m := range planAngleRE.FindAllStringSubmatch(cmd, -1) {
		out = append(out, m[0]+"\x00"+m[1])
	}
	for _, m := range planVarRE.FindAllStringSubmatch(cmd, -1) {
		name := m[1]
		if name == "" {
			name = m[2]
		}
		out = append(out, m[0]+"\x00"+name)
	}
	return out
}

// planCmdWords —— 剥掉前置 `ENV=VAL`、`env`、以及 zerg 二进制前缀（`zerg` / `./bin/zerg` /
// `$ZERG` / `$ZERG_BIN`）之后的词表：首词 = 命令根，其余留给「子命令」判据（git 那一条要）。
func planCmdWords(cmd string) ([]string, string) {
	fields := strings.Fields(cmd)
	i := 0
	for i < len(fields) && planEnvAssignRE.MatchString(fields[i]) {
		i++
	}
	if i < len(fields) && fields[i] == "env" {
		i++
	}
	if i >= len(fields) {
		return nil, "命令串里只有环境变量赋值 / 没有命令词"
	}
	base := filepath.Base(fields[i])
	isBin := base == "zerg" || base == "zerg.exe" || base == "$ZERG" || base == "${ZERG}" ||
		strings.HasPrefix(base, "$ZERG_") || strings.HasPrefix(base, "${ZERG_")
	if isBin {
		i++
		if i >= len(fields) {
			return nil, "命令串止于 zerg 二进制名，没给命令词"
		}
	}
	return fields[i:], ""
}

// planFirstWord —— 词表里的「首词」= 命令根：题面第 3 条要判的是**这一枚词**。
func planFirstWord(words []string) string {
	if len(words) == 0 {
		return ""
	}
	return strings.TrimSpace(words[0])
}

// planCommandRoots —— 命令树的**首词闭集**（现读 `commands`，✗ 不抄一份名单）。
func planCommandRoots() map[string]bool {
	roots := map[string]bool{}
	for _, c := range commands {
		if c != nil && len(c.path) > 0 && c.path[0] != "" {
			roots[c.path[0]] = true
		}
	}
	return roots
}

// ★ 第 3 条不是「只认 zerg 命令树」：计划里必然有 `go build -C core ./...` / `gofmt -l` /
// `bash scripts/…` 这类外部工具步，把它们判红等于逼人绕开机检（自锁）。⇒ 外部工具**按短名单放行**
// （可核、不含任何写仓面；git 只放行只读子命令，写面子命令另判第 11 条）。
const planExternalToolNote = "go/gofmt/bash/sh/make/git(log/show/diff/status/rev-parse)/ls/cat/wc/shasum/stat/jq/python3"

var planExternalTools = map[string]bool{
	"go": true, "gofmt": true, "bash": true, "sh": true, "make": true,
	"ls": true, "cat": true, "wc": true, "shasum": true, "stat": true,
	"jq": true, "python3": true,
}

// planGitReadSubs —— git 的只读子命令（第 3 条放行的全部 git 面）。
var planGitReadSubs = map[string]bool{
	"log": true, "show": true, "diff": true, "status": true, "rev-parse": true,
}

// planGitWriteSubs —— git 的写面子命令（第 11 条：plan 步骤一律不允许）。
//
// 覆盖面按「会不会改**本地**仓面（历史 / 索引 / 工作树 / 目录）」收：checkout / switch / restore /
// stash / clean / merge / rebase / cherry-pick / revert / apply / am / mv / init / clone 与五枚老面孔
// 同属一类；`tag` 只在带 `-d|--delete` 时才写（见 planGitWriteHit）。
// ✗ 不列 `fetch`：它只挪远端追踪引用，不动工作树。
var planGitWriteSubs = map[string]bool{
	"commit": true, "push": true, "reset": true, "add": true, "rm": true,
	"checkout": true, "switch": true, "restore": true, "stash": true, "clean": true,
	"merge": true, "rebase": true, "cherry-pick": true, "revert": true,
	"apply": true, "am": true, "mv": true, "init": true, "clone": true,
}

// planGitTagDeletes —— `git tag -d <名>` / `--delete`：tag 只有这一形会写（删引用）。
func planGitTagDeletes(words []string) bool {
	seenTag := false
	for i := 1; i < len(words); i++ {
		w := words[i]
		if planGitValueFlags[w] {
			i++
			continue
		}
		if !seenTag {
			if strings.HasPrefix(w, "-") {
				continue
			}
			if w != "tag" {
				return false
			}
			seenTag = true
			continue
		}
		if w == "-d" || w == "--delete" {
			return true
		}
	}
	return false
}

// planGitWriteHit —— 子命令是不是写面；是则返回判词要点名的那一形（`tag` 连带旗标写成 `tag -d`）。
func planGitWriteHit(words []string, sub string) (string, bool) {
	if planGitWriteSubs[sub] {
		return sub, true
	}
	if sub == "tag" && planGitTagDeletes(words) {
		return "tag -d", true
	}
	return "", false
}

// planGitValueFlags —— 带一枚取值的 git 全局旗标（`git -C core log` 里的 `core` 不是子命令）。
var planGitValueFlags = map[string]bool{
	"-C": true, "-c": true, "--git-dir": true, "--work-tree": true,
	"--namespace": true, "--exec-path": true,
}

// planGitSubcommand —— words[0] == "git" 时取子命令（跳过旗标与其取值）；取不到 ⇒ 空串。
func planGitSubcommand(words []string) string {
	if len(words) == 0 || words[0] != "git" {
		return ""
	}
	for i := 1; i < len(words); i++ {
		w := words[i]
		if planGitValueFlags[w] {
			i++
			continue
		}
		if strings.HasPrefix(w, "-") {
			continue
		}
		return w
	}
	return ""
}

// planToolKnown —— 首词是不是「已登记工具」：命令树首词（zerg 命令面）或外部工具短名单。
func planToolKnown(root string, roots map[string]bool) bool {
	return roots[root] || planExternalTools[root]
}

// planSnapshotEntries —— `preconditions.snapshot` 的逐项文本：字符串原样；对象取
// `target` / `ref` / `path` / `name` 四格之一（都没有 ⇒ 退它的原始 JSON）。
func planSnapshotEntries(pre json.RawMessage) []string {
	if len(pre) == 0 || string(pre) == "null" {
		return nil
	}
	var holder struct {
		Snapshot []json.RawMessage `json:"snapshot"`
	}
	if err := json.Unmarshal(pre, &holder); err != nil {
		return nil
	}
	out := make([]string, 0, len(holder.Snapshot))
	for _, raw := range holder.Snapshot {
		var s string
		if err := json.Unmarshal(raw, &s); err == nil {
			out = append(out, strings.TrimSpace(s))
			continue
		}
		var obj map[string]any
		if err := json.Unmarshal(raw, &obj); err == nil {
			picked := ""
			for _, k := range []string{"target", "ref", "path", "name"} {
				if v, ok := obj[k].(string); ok && strings.TrimSpace(v) != "" {
					picked = strings.TrimSpace(v)
					break
				}
			}
			if picked != "" {
				out = append(out, picked)
				continue
			}
		}
		out = append(out, strings.TrimSpace(string(raw)))
	}
	return out
}

// planSnapshotCovers —— snapshot 是否覆盖目标 t：全等，或 `t=旧值` 这种「目标=快照值」写法。
func planSnapshotCovers(entries []string, t string) bool {
	t = strings.TrimSpace(t)
	for _, e := range entries {
		if e == t {
			return true
		}
		if i := strings.Index(e, "="); i > 0 && strings.TrimSpace(e[:i]) == t {
			return true
		}
	}
	return false
}

// planRollbackEmpty —— 第 5 条：退点「缺」的三态（没给 / 空串 / 对象里 ref 与 steps 都空）。
func planRollbackEmpty(raw json.RawMessage) bool {
	if len(raw) == 0 || string(raw) == "null" {
		return true
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return strings.TrimSpace(s) == ""
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err == nil {
		for _, k := range []string{"ref", "cmd", "steps", "how"} {
			switch v := obj[k].(type) {
			case string:
				if strings.TrimSpace(v) != "" {
					return false
				}
			case []any:
				if len(v) > 0 {
					return false
				}
			}
		}
		return true
	}
	return strings.TrimSpace(string(raw)) == ""
}

// planCheckFindings —— 十一条检查的全部判词（定序：检查号升序，同号按步号）。
func planCheckFindings(doc planCheckDoc, roots map[string]bool) []planFinding {
	var out []planFinding
	add := func(rule, step int, field, expect, got, text string) {
		out = append(out, planFinding{Rule: rule, Step: step, Field: field, Expect: expect, Got: got, Text: text})
	}

	// ① plan_id 缺失 / 格式不符
	switch id := strings.TrimSpace(doc.PlanID); {
	case id == "":
		add(1, 0, "plan_id", "非空 · 形如 PLAN-<4..64 位 [A-Za-z0-9-]>", "（缺 / 空）",
			"plan_id 缺失：没有它，执行侧对不上干跑产出的对象集（`PLAN-` + 摘要派生的前缀）")
	case !planPlanIDRE.MatchString(id):
		add(1, 0, "plan_id", "形如 PLAN-<4..64 位 [A-Za-z0-9-]>", id,
			"plan_id 格式不符（期望 `PLAN-` 前缀 + 摘要字面，现得 "+id+"）")
	}

	// ② steps 非从 1 连续
	if len(doc.Steps) == 0 {
		add(2, 0, "steps", "≥1 步、编号 1..N 连续", "0 步",
			"steps 为空：一件计划至少要一步，否则下游无一步可对账")
	}
	for i, s := range doc.Steps {
		pos := i + 1
		switch {
		case s.Step == nil:
			add(2, pos, "step", "本步编号 = "+strconv.Itoa(pos)+"（从 1 连续）", "（缺）",
				"step 字段缺失：第 "+strconv.Itoa(pos)+" 条记录没写编号，排序与回指都无从对齐")
		case *s.Step != pos:
			add(2, pos, "step", strconv.Itoa(pos)+"（从 1 连续）", strconv.Itoa(*s.Step),
				"step 编号不连续：第 "+strconv.Itoa(pos)+" 条记录自称 step="+strconv.Itoa(*s.Step)+
					"，期望 "+strconv.Itoa(pos)+"（从 1 连续、不跳号、不重号）")
		}
	}

	for i, s := range doc.Steps {
		pos := i + 1
		effect := strings.ToLower(strings.TrimSpace(s.Effect))

		// ③ cmd 首词未登记 / ⑪ plan 步骤写 git（写面子命令）。
		//    判词只陈述**机检能证明的那件事**（「这枚首词不在已登记工具里」），✗ 不断言外部工具的退码
		//    —— `go build` 那种步照做不退 2，旧判词「照此执行会退 2」对外部工具是假的。
		words, why := planCmdWords(s.Cmd)
		root := planFirstWord(words)
		gitSub := planGitSubcommand(words)
		gitWrite, isGitWrite := planGitWriteHit(words, gitSub)
		switch {
		case strings.TrimSpace(s.Cmd) == "":
			add(3, pos, "cmd", "非空命令串（首词须是已登记命令或外部工具）", "（空）",
				"cmd 为空：这一步没有可执行动作")
		case root == "":
			add(3, pos, "cmd", "命令串里要有一枚命令词", why, "cmd 里取不到命令词："+why)
		case strings.HasPrefix(root, "$") || strings.HasPrefix(root, "<"):
			// 首词本身是占位 ⇒ 归第 9 条判（这里不重复点名「未登记」）。
		case root == "git" && isGitWrite:
			add(11, pos, "cmd", "cmd 里的 git 只用只读子命令（log/show/diff/status/rev-parse）", "git "+gitWrite,
				"plan 步骤不允许写 git：「git "+gitWrite+"」会改仓（历史 / 索引 / 工作树 / 目录），"+
					"执行侧无从校验「只动了计划里说的那几件」—— 写仓改走 `zerg` 命令（带退点与审计）")
		case root != "git" && !planToolKnown(root, roots):
			add(3, pos, "cmd", "首词 ∈ 命令树已登记命令 或 外部工具清单（"+planExternalToolNote+"）", root,
				"首词 "+strconv.Quote(root)+" 不是已登记工具（清单："+planExternalToolNote+
					"）；若确需执行请先登记或改用 zerg 命令")
		case root == "git" && !planGitReadSubs[gitSub]:
			// git 本身**不**进外部工具短名单：只有只读子命令放行（写面已由上一格判第 11 条）。
			add(3, pos, "cmd", "git 子命令 ∈ {log/show/diff/status/rev-parse}", "git "+gitSub,
				"首词 git 的子命令 "+strconv.Quote(gitSub)+" 不在只读清单（log/show/diff/status/rev-parse）"+
					"；若确需执行请先登记或改用 zerg 命令")
		}

		// ④ effect=write 缺 targets
		if effect == "write" && len(planNonEmptyTargets(s.Targets)) == 0 {
			add(4, pos, "targets", "effect=write 的步必须给 ≥1 个 targets", "（缺 / 空）",
				"写步没写落点：executor 无处校验「写的是不是计划里说的那几件」")
		}

		// ⑤ effect=write 缺 rollback
		if effect == "write" && planRollbackEmpty(s.Rollback) {
			add(5, pos, "rollback", "effect=write 的步必须给非空退点（ref / 命令）", "（缺 / 空）",
				"写步没有退点：真写下去之后没有可回指的回滚动作")
		}

		// ⑥ expect_rc 不在闭集
		switch {
		case s.ExpectRC == nil:
			add(6, pos, "expect_rc", "∈ {"+planRCSetText()+"}", "（缺）",
				"expect_rc 缺失：不写成功判定码，rc 对不上也没人知道")
		case !planRCInSet(*s.ExpectRC):
			add(6, pos, "expect_rc", "∈ {"+planRCSetText()+"}", strconv.Itoa(*s.ExpectRC),
				"expect_rc="+strconv.Itoa(*s.ExpectRC)+" 不在闭集里（主表没有这个码 ⇒ 谈不上「期望值」）")
		}

		// ⑦ preconditions.snapshot 未覆盖全部 targets
		snap := planSnapshotEntries(s.Preconditions)
		for _, t := range planNonEmptyTargets(s.Targets) {
			if !planSnapshotCovers(snap, t) {
				add(7, pos, "preconditions.snapshot", "覆盖 targets 全部项（缺 "+t+"）", planSnapshotGot(snap),
					"快照没覆盖落点 "+strconv.Quote(t)+"：改之前没取证，改完无法证明「只动了它」")
			}
		}

		// ⑧ check_cmd 有但缺 check_expect_rc（以及反向：判定码孤悬）
		hasCheck := strings.TrimSpace(s.CheckCmd) != ""
		switch {
		case hasCheck && s.CheckExpectRC == nil:
			add(8, pos, "check_expect_rc", "给了 check_cmd 必给 check_expect_rc（闭集同 expect_rc）", "（缺）",
				"有自检命令却没写期望码：自检跑完是好是坏无人判")
		case hasCheck && !planRCInSet(*s.CheckExpectRC):
			add(8, pos, "check_expect_rc", "∈ {"+planRCSetText()+"}", strconv.Itoa(*s.CheckExpectRC),
				"check_expect_rc="+strconv.Itoa(*s.CheckExpectRC)+" 不在闭集里")
		case !hasCheck && s.CheckExpectRC != nil:
			add(8, pos, "check_cmd", "给了 check_expect_rc 就要给 check_cmd", "（缺 check_cmd）",
				"期望码孤悬：没有 check_cmd，这枚判定码永远跑不到")
		}

		// ⑨ cmd 里含未展开的占位（`<…>` / `$X`），且没在 preconditions 声明
		declared, _ := planDeclaredNames(s.Preconditions)
		for _, ph := range planPlaceholders(s.Cmd) {
			parts := strings.SplitN(ph, "\x00", 2)
			raw, name := parts[0], parts[1]
			if declared[name] || strings.Contains(planDeclaredBlob(s.Preconditions), name) {
				continue
			}
			add(9, pos, "cmd", "占位 "+raw+" 须在 preconditions 里声明（或先展开成字面量）", "（未声明）",
				"cmd 里留着未展开的占位 "+raw+"：preconditions 里查不到 "+strconv.Quote(name)+
					" ⇒ 执行时要么退 2、要么被 shell 吞成空串")
		}
	}

	// ⑩ 同一 plan 内 targets 重复，且该步没写 why
	type dupHit struct {
		target string
		steps  []int
	}
	dmap := map[string][]int{}
	var order []string
	for i, s := range doc.Steps {
		for _, t := range planNonEmptyTargets(s.Targets) {
			if _, ok := dmap[t]; !ok {
				order = append(order, t)
			}
			dmap[t] = append(dmap[t], i+1)
		}
	}
	var dups []dupHit
	for _, t := range order {
		if len(dmap[t]) > 1 {
			dups = append(dups, dupHit{target: t, steps: dmap[t]})
		}
	}
	sort.SliceStable(dups, func(i, j int) bool { return dups[i].steps[0] < dups[j].steps[0] })
	for _, d := range dups {
		where := make([]string, 0, len(d.steps))
		for _, p := range d.steps {
			where = append(where, strconv.Itoa(p))
		}
		for _, p := range d.steps {
			if strings.TrimSpace(doc.Steps[p-1].Why) != "" {
				continue
			}
			add(10, p, "why", "重复 targets 的每一步都要给 why（说明同一对象为什么写两次）", "（空）",
				"落点 "+strconv.Quote(d.target)+" 在本件第 "+strings.Join(where, "、")+
					" 步重复出现，而本步 why 为空（重复写要么是笔误、要么必须有理由）")
		}
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Rule != out[j].Rule {
			return out[i].Rule < out[j].Rule
		}
		return out[i].Step < out[j].Step
	})
	return out
}

// planDeclaredBlob —— 声明面的原文（给 `<中文占位>` 这种非标识符形态做子串判）。
func planDeclaredBlob(pre json.RawMessage) string {
	if len(pre) == 0 || string(pre) == "null" {
		return ""
	}
	var v any
	if err := json.Unmarshal(pre, &v); err != nil {
		return string(pre)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func planNonEmptyTargets(ts []string) []string {
	out := make([]string, 0, len(ts))
	for _, t := range ts {
		if strings.TrimSpace(t) != "" {
			out = append(out, strings.TrimSpace(t))
		}
	}
	return out
}

func planSnapshotGot(entries []string) string {
	if len(entries) == 0 {
		return "（无 snapshot）"
	}
	return strings.Join(entries, " · ")
}

// cmdPlanCheck —— `zerg plan check <件>`（只读 · 零副作用）。
func cmdPlanCheck(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) != 1 || strings.TrimSpace(inv.args[0]) == "" {
		inv.setErr("usage", "spec_invalid", "plan check 要恰好一件意图件")
		fmt.Fprintf(stderr, "%s: 用法：%s\n", progName, planCheckUsage)
		fmt.Fprintf(stderr, "%s: 要判的是**一份**意图件（多给 / 不给都不判 ⇒ 退码 2）\n", progName)
		return exitUsage
	}
	path := inv.args[0]
	b, err := os.ReadFile(path)
	if err != nil {
		inv.setErr("usage", "spec_invalid", "意图件读不出来")
		fmt.Fprintf(stderr, "%s: 意图件 %q 读不出来：%v ⇒ 不给结论（rc=2）\n", progName, path, err)
		return exitUsage
	}
	doc, err := planCheckLoad(b)
	if err != nil {
		inv.setErr("usage", "spec_invalid", "意图件不是合法 JSON")
		fmt.Fprintf(stderr, "%s: 意图件 %q 不是合法 JSON：%v ⇒ 不给结论（rc=2）\n", progName, path, err)
		return exitUsage
	}

	findings := planCheckFindings(doc, planCommandRoots())
	rc := exitOK
	if len(findings) > 0 {
		rc = exitUsage
	}
	if inv.jsonGiven {
		rows := make([]map[string]string, 0, len(findings))
		for _, f := range findings {
			rows = append(rows, map[string]string{
				"step":    f.stepText(),
				"field":   f.Field,
				"expect":  f.Expect,
				"got":     f.Got,
				"verdict": f.Text,
			})
		}
		if c := selectJSONList(stdout, stderr, inv, inv.path, inv.fields, rows); c != exitOK {
			return c
		}
	} else {
		id := strings.TrimSpace(doc.PlanID)
		if id == "" {
			id = "（缺）"
		}
		fmt.Fprintf(stdout, "件：%s · plan_id=%s · 步数 %d\n", path, id, len(doc.Steps))
		for _, f := range findings {
			fmt.Fprintln(stdout, f.line())
		}
		if len(findings) == 0 {
			fmt.Fprintln(stdout, "结论：十一条检查全过（0 处判红）")
		} else {
			fmt.Fprintf(stdout, "结论：%d 处判红（逐条点名步号与字段 —— 照着改即可）\n", len(findings))
		}
	}
	if rc != exitOK {
		inv.setErr("usage", "precheck_rejected",
			fmt.Sprintf("十一条检查 %d 处判红（首处：%s）", len(findings), findings[0].line()))
	}
	return rc
}
