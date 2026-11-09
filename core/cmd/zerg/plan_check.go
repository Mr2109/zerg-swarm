// plan_check.go —— `zerg plan check <件>`：一份意图件的**十三条机检**（L1-T7 · task-1793904850630182000）。
//
// 为什么有这件：意图件（`zerg plan …` 产出的那份）是「先算计划、后动手」的唯一真源，可它此前
// **只有产出侧**，没有一条能当面判「这份计划照做会不会出事」的机检 ⇒ 一份把 `expect_rc` 写成 7、
// `targets` 整格漏掉、`<件>` 占位原样留着的计划，读起来跟合格件长得一样。本件把**十三类病**逐条判红，
// 其中第 11 条是「plan 步骤不允许写 git」（git 写面子命令：commit/push/reset/add/rm ＋
// checkout/switch/restore/stash/clean/merge/rebase/cherry-pick/revert/apply/am/mv/init/clone/tag -d）。
//
// 后两条补的是「机检绿、真跑必炸」的那一类（复查实测暴露的盲区）：
//
//	· 第 12 条 —— `rollback` 与 `check_cmd` 也扫 git 写面：这两格**执行侧真会跑**，而它们此前完全
//	  不在机检范围内 ⇒ 退点写 `git restore <件>` 仍全绿，人一按退点就动工作树。退点只能是 zerg 命令
//	  （`zerg dev rollback <件> --session <id>` 或本族回退动作），✗ 手抄 git / shell / 脚本；
//	· 第 13 条 —— 占位符形态：`cmd` / `check_cmd` / `rollback` / `preconditions.snapshot[].expect`
//	  里留着 `sha_before` / `sha_after` / `<…>` / `…` / `TODO|TBD|xxx|占位|PLACEHOLDER`，或
//	  `--replace-inline-b64` 的取值解不出合法 JSON 数组（= 假补丁）⇒ 判红并点名字段：
//	  这几个形态「读起来像值、其实是空」，机检绿不代表真跑得动。
//
// 每条判词点名「哪一步 / 哪个字段 / 期望什么」—— 判词是给人照着改的，不是给机器打分的。
//
// 边界（照实）：
//
//	· 只读一件、零副作用（不写盘、不起进程、不联网）；
//	· ✗ 不改 `plan` 的结构定义（`planDoc` / `planEnvelope` 在 family_fusion.go —— 那一路正在改）：
//	  本件用**本文件自有的** JSON 视图（`planCheckStep`）读件 ⇒ 结构定义怎么演进都拖不红本件；
//	· 第 3 条**不是**「只认 zerg 命令树」：一份计划里必然有 `go build` / `gofmt -l` / `bash scripts/…`
//	  这类外部工具步，把它们判红等于逼人绕开机检（自锁）⇒ 外部工具走**短名单**（`planExternalToolNote`）；
//	· 只按题面那十条 ＋ 第 11/12/13 条判（后两条见上），✗ 不发明第十四条
//	  （「回指点得着」「摘要可复算」属 L2/L3，不在此）。
//
// 件的形状（三种都收，读到什么判什么）：
//
//	M6 包封 `{"items":[{…}]}` · 裸计划对象 `{"plan_id":…,"steps":[…]}` · 裸步数组 `[…]`
//	（裸步数组必然缺 plan_id ⇒ 第 1 条判红 —— 不替它编一个）。
//
// 退码：十三条全过 ⇒ 0；任一处判红 ⇒ 2（逐条点名）；件读不出来 / 不是合法 JSON ⇒ 2（不给结论）。
package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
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

// planCheckRule —— 一条机检的登记格（号 ＋ 一句人面短名）。
//
// ★ **唯一真源**：`planCheckRules` 同时供三处读 ——
//
//	① 帮助正文（`planCheckSummary` 按号逐项渲染 ⇒ 帮助里「几条」不是手写的）；
//	② 判词号（`planCheckFindings` 的 `add(号, …)` 第一参 · 由 `TestPlanCheckHelpMatchesRules`
//	   现解源码核对，两处对不上就红）；
//	③ 条数（`len(planCheckRules)` ⇒ 改条数只改这里）。
//
// 旧帮助把 ④ targets 与 ⑤ rollback 合成一段 ⇒ 斜杠只数得出 9 段，与「十条」自相矛盾。
// 逐项编号后每格一段，读者数得出的就是真条数。
type planCheckRule struct {
	Num  int
	Text string
}

var planCheckRules = []planCheckRule{
	{1, "plan_id 形态"},
	{2, "step 从 1 连续"},
	{3, "cmd 首词在命令树（外部工具放行）"},
	{4, "effect=write 的 targets 非空"},
	{5, "effect=write 的 rollback 非空"},
	{6, "expect_rc ∈ 闭集"},
	{7, "preconditions.snapshot 覆盖 targets"},
	{8, "check_cmd 与 check_expect_rc 成对"},
	{9, "cmd 占位已在 preconditions 声明"},
	{10, "重复 targets 的 why"},
	{11, "cmd 不写 git（写面子命令判红）"},
	{12, "退点与自检只走 zerg 只读面"},
	{13, "只收具体值（✗ 占位符 / 假补丁）"},
	{14, "判据不许恒真（✗ `true` / `echo ok` / `test 1 = 1`）"},
	{15, "声明了产物就必须有引用它的判据"},
	{16, "needs 只指向更小的步（✗ 自指 / ✗ 成环）"},
	{17, "kind ∈ 闭集（V1 只收 cli）"},
	{18, "产物声明可验（sha256 / 谓词）且路径不是系统生成物"},
	{19, "追加只增不改：父件 hash 对得上，老步逐字不变"},
}

// planCheckMarks —— ①…⑳（只用于帮助正文的逐项编号；超过 20 条退回阿拉伯数字）。
const planCheckMarks = "①②③④⑤⑥⑦⑧⑨⑩⑪⑫⑬⑭⑮⑯⑰⑱⑲⑳"

func planCheckMark(n int) string {
	rs := []rune(planCheckMarks)
	if n >= 1 && n <= len(rs) {
		return string(rs[n-1])
	}
	return strconv.Itoa(n)
}

// planCheckCountText —— 1..20 的汉字数词（「十三条」同样由格数算出来，✗ 手写）。
func planCheckCountText(n int) string {
	words := []string{"零", "一", "二", "三", "四", "五", "六", "七", "八", "九", "十",
		"十一", "十二", "十三", "十四", "十五", "十六", "十七", "十八", "十九", "二十"}
	if n >= 0 && n < len(words) {
		return words[n]
	}
	return strconv.Itoa(n)
}

// planCheckSummary —— `plan check` 的命令表摘要：条数与每一项都从 planCheckRules 现算。
func planCheckSummary() string {
	var b strings.Builder
	b.WriteString("机检一份意图件（只读 · ")
	b.WriteString(planCheckCountText(len(planCheckRules)))
	b.WriteString("条逐条点名）：")
	for i, r := range planCheckRules {
		if i > 0 {
			b.WriteString(" / ")
		}
		b.WriteString(planCheckMark(r.Num))
		b.WriteString(" ")
		b.WriteString(r.Text)
	}
	b.WriteString(" —— 全过 ⇒ 0 · 任一处判红 ⇒ 2（判词点名步号与字段）")
	return b.String()
}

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
//
// ★ 2026-11-09 T3：10 格 → **18 格**（flow v0.5 §D1）。新加八格分两类：
//   - 提案者填（六格）：outputs / needs / kind / idempotent / retries / timeout_secs
//   - 系统侧注入（两格，✗ 提案者填）：expect_sha256 / evidence_source
//
// 另有两格是**计划级**（total / sig_revision），落在 planCheckDoc 上，不在此结构。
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

	// —— 以下为 T3 新增（提案者填）——
	Outputs     map[string]planCheckOutput `json:"outputs,omitempty"`
	Needs       []int                      `json:"needs,omitempty"`
	Kind        string                     `json:"kind,omitempty"`
	Idempotent  *bool                      `json:"idempotent,omitempty"`
	Retries     *int                       `json:"retries,omitempty"`
	TimeoutSecs *int                       `json:"timeout_secs,omitempty"`

	// —— 以下为 T3 新增（**系统侧注入** · ✗ 提案者填 · 由 amend/执行侧写入）——
	ExpectSHA256   string `json:"expect_sha256,omitempty"`
	EvidenceSource string `json:"evidence_source,omitempty"`
}

// planCheckOutput —— 一格产物声明（flow v0.6 §D3+）。
//
// 为什么不叫 must_contain：那个词在仓里已是「退码契约」的意思
// （exitcode-namespaces.json / check_exit_codes.go），产物内容谓词再叫它必撞语义。
type planCheckOutput struct {
	Path         string `json:"path"`
	ExpectSHA256 string `json:"expect_sha256,omitempty"`
	TextContains string `json:"text_contains"`
	MinBytes     *int   `json:"min_bytes"`
}

type planCheckDoc struct {
	PlanID string          `json:"plan_id"`
	Steps  []planCheckStep `json:"steps"`
	// 计划级系统侧注入两格（T3）：总步数与签名版本；✗ 提案者填。
	Total       *int   `json:"total"`
	SigRevision string `json:"sig_revision,omitempty"`
	// 追加链四格（T5）：本件是 r(N)，父件是 r(N-1)。
	//   Revision      —— 本件版本（r1 / r2 …）
	//   ParentPlan    —— 父件路径（只增不改的比对对象）
	//   ParentDigest  —— 父件整件 sha256（64 位小写 hex）
	//   RevisionNote  —— 这次追加为什么（人读 · 可空）
	Revision     string `json:"revision,omitempty"`
	ParentPlan   string `json:"parent_plan,omitempty"`
	ParentDigest string `json:"parent_digest,omitempty"`
	RevisionNote string `json:"revision_note,omitempty"`
	// 审查三格（T6b）：require_review 在**已签件**里 ⇒ 删掉审查件也绕不过。
	RequireReview   bool   `json:"require_review,omitempty"`
	ProposerSession string `json:"proposer_session,omitempty"`
	ProposerModel   string `json:"proposer_model,omitempty"`
	ProposerMachine string `json:"proposer_machine,omitempty"`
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
		// 计划级两格（T3）：✗ 在这里丢掉 —— 丢了上面那两条判据就永远看不到它们。
		Total       *int   `json:"total"`
		SigRevision string `json:"sig_revision,omitempty"`
		// 追加链四格（T5）：同样必须在这里透传。
		Revision     string `json:"revision,omitempty"`
		ParentPlan   string `json:"parent_plan,omitempty"`
		ParentDigest string `json:"parent_digest,omitempty"`
		RevisionNote string `json:"revision_note,omitempty"`
	}
	if err := json.Unmarshal([]byte(trim), &raw); err != nil {
		return planCheckDoc{}, err
	}
	if len(raw.Steps) > 0 || strings.TrimSpace(raw.PlanID) != "" {
		return planCheckDoc{
			PlanID: raw.PlanID, Steps: raw.Steps, Total: raw.Total, SigRevision: raw.SigRevision,
			Revision: raw.Revision, ParentPlan: raw.ParentPlan, ParentDigest: raw.ParentDigest,
			RevisionNote: raw.RevisionNote,
		}, nil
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

// ---- 第 12 条：退点 / 自检字段的写面（这两格执行侧真会跑）--------------------------------

var planCmdSegRE = regexp.MustCompile("&&|\\|\\||[;\\n|]")

// planQuoteTrim —— 段内取词时剥掉的引号 / 逗号（`bash -c "git restore ."` 里的 `"git` 仍是 git）。
const planQuoteTrim = "\"'`,"

// planSegmentsOf —— 把一格文本按命令分隔符（`&&` / `||` / `;` / 换行 / `|`）切段：
// 退点与自检是**一整格**（可能串了几条命令），每段的首词都要过一遍。
func planSegmentsOf(s string) []string {
	var out []string
	for _, seg := range planCmdSegRE.Split(s, -1) {
		if t := strings.TrimSpace(seg); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// planGitWriteInSegment —— 段内**任意位置**的 git 写面（不只首词：`cd core && git restore .` 的第二段、
// `bash -c "git restore ."` 的引号内都算）。返回判词要点名的那一形（`restore` / `tag -d` …）。
func planGitWriteInSegment(seg string) (string, bool) {
	fields := strings.Fields(seg)
	for i := 0; i < len(fields); i++ {
		if strings.Trim(filepath.Base(fields[i]), planQuoteTrim) != "git" {
			continue
		}
		sub := ""
		for j := i + 1; j < len(fields); j++ {
			w := strings.Trim(fields[j], planQuoteTrim)
			if planGitValueFlags[w] {
				j++
				continue
			}
			if strings.HasPrefix(w, "-") {
				continue
			}
			sub = w
			break
		}
		if sub == "" {
			continue
		}
		if hit, ok := planGitWriteHit(fields[i:], sub); ok {
			return hit, true
		}
	}
	return "", false
}

// planRollbackTexts —— 退点字段里的**可执行文本**：字符串原样；对象取 `ref` / `cmd` / `how`，
// `steps[]` 逐项再取一层（字符串，或同形的对象）。取不到 ⇒ nil（「给了没有」由第 5 条判）。
func planRollbackTexts(raw json.RawMessage) []string {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		if t := strings.TrimSpace(s); t != "" {
			return []string{t}
		}
		return nil
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		if t := strings.TrimSpace(string(raw)); t != "" {
			return []string{t}
		}
		return nil
	}
	var out []string
	for _, k := range []string{"ref", "cmd", "how"} {
		if v, ok := obj[k].(string); ok && strings.TrimSpace(v) != "" {
			out = append(out, strings.TrimSpace(v))
		}
	}
	if steps, ok := obj["steps"].([]any); ok {
		for _, st := range steps {
			switch v := st.(type) {
			case string:
				if strings.TrimSpace(v) != "" {
					out = append(out, strings.TrimSpace(v))
				}
			case map[string]any:
				for _, k := range []string{"cmd", "ref", "how"} {
					if sv, ok := v[k].(string); ok && strings.TrimSpace(sv) != "" {
						out = append(out, strings.TrimSpace(sv))
					}
				}
			}
		}
	}
	return out
}

// planRollbackSegOK —— 一段退点是不是**合格格式**：首词是 zerg 二进制（`zerg dev rollback …
// --session <id>` / 本族回退动作），或显式回指 `dev rollback`（产侧兜底件形
// 「回滚方式见 dev rollback（本件只记退点回指）」也在此列 —— 那份件的真退点由 `dev rollback` 给）。
// ✗ 手抄 git / shell / 脚本：不经 `zerg` 的退点门（无审计、无单步限制）。
func planRollbackSegOK(seg string) bool {
	return planCmdIsZerg(seg) || strings.Contains(seg, "dev rollback")
}

// planCmdIsZerg —— 这一段的首词是不是 zerg 二进制（`zerg` / `./bin/zerg` / `$ZERG` / `${ZERG_BIN}`）。
// ★ 只看**二进制名**（`planCmdWords` 会把 zerg 前赘剥掉、首词变成子命令 ⇒ 这里自己走前缀）。
func planCmdIsZerg(seg string) bool {
	fields := strings.Fields(seg)
	i := 0
	for i < len(fields) && planEnvAssignRE.MatchString(fields[i]) {
		i++
	}
	if i < len(fields) && fields[i] == "env" {
		i++
	}
	if i >= len(fields) {
		return false
	}
	base := filepath.Base(strings.Trim(fields[i], planQuoteTrim))
	return base == "zerg" || base == "zerg.exe" || base == "$ZERG" || base == "${ZERG}" ||
		strings.HasPrefix(base, "$ZERG_") || strings.HasPrefix(base, "${ZERG_")
}

// ---- 第 13 条：占位符形态 ------------------------------------------------------------------

var (
	// `sha_before` / `sha_after` / `TODO|TBD|xxx|PLACEHOLDER|占位`：像值、其实是空。
	// ★ 逐词全等（✗ 子串）：`core/todo.go` 这种**路径**不是占位。
	planPlaceholderWordRE = regexp.MustCompile(`(?i)^(?:sha_(?:before|after)|todo|tbd|x{3,}|placeholder)$`)
	// `…`（纯省略号，✗ 收 `...`：`core/...` 是合法路径，`./...` 是合法包模式）。
	planEllipsisRE = regexp.MustCompile(`…|(?:^|\s)\.\.\.(?:\s|$)`)
)

// planPlaceholderHit —— 一处占位：`Form` 是判词「实得」里点名的字面，`Reason` 是为什么算占位。
type planPlaceholderHit struct {
	Form   string
	Reason string
}

// planInlineB64IsJSONArray —— `--replace-inline-b64` 的取值是不是「base64 → 合法 JSON 数组」
// （或直接是 JSON 数组字面）。解不出 ⇒ 假补丁占位符（`d2-4672-plain` 这种）。
func planInlineB64IsJSONArray(v string) bool {
	v = strings.Trim(strings.TrimSpace(v), planQuoteTrim)
	if v == "" {
		return false
	}
	var arr []json.RawMessage
	if strings.HasPrefix(v, "[") {
		return json.Unmarshal([]byte(v), &arr) == nil
	}
	dec, err := base64.StdEncoding.DecodeString(v)
	if err != nil {
		dec, err = base64.RawStdEncoding.DecodeString(v)
	}
	if err != nil {
		return false
	}
	return json.Unmarshal(dec, &arr) == nil
}

// planPlaceholderHits —— 一块文本里的**占位形态**（去重、保序）。
// ★ `$X` / `${X}` 不在此列：那是 `preconditions.vars` 的合法机制，是否声明归第 9 条。
func planPlaceholderHits(text string) []planPlaceholderHit {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	var out []planPlaceholderHit
	seen := map[string]bool{}
	push := func(form, reason string) {
		key := form + "\x00" + reason
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, planPlaceholderHit{Form: form, Reason: reason})
	}
	for _, m := range planAngleRE.FindAllStringSubmatch(text, -1) {
		push(m[0], "`<…>` 角标占位")
	}
	// 占位词：按**整词**判（先剥 `--flag=` 前缀与引号 / 标点）⇒ 路径里的 `todo` 不误咬。
	for _, tok := range strings.Fields(text) {
		cand := strings.Trim(tok, planQuoteTrim+"()（）[]{}:：，。；、")
		if i := strings.LastIndex(cand, "="); i >= 0 {
			cand = cand[i+1:]
		}
		if cand == "" {
			continue
		}
		if planPlaceholderWordRE.MatchString(cand) || strings.Contains(cand, "占位") {
			push(cand, "占位词（不是具体值）")
		}
	}
	for _, m := range planEllipsisRE.FindAllString(text, -1) {
		push(strings.TrimSpace(m), "省略号占位（没给具体值）")
	}
	fields := strings.Fields(text)
	for i := 0; i < len(fields); i++ {
		if !strings.HasPrefix(fields[i], "--replace-inline-b64") {
			if !strings.HasSuffix(fields[i], "=") || !strings.Contains(fields[i], "--replace-inline-b64") {
				continue
			}
			// `--replace-inline-b64=<值>` 紧贴写法
			val := strings.TrimSpace(strings.SplitN(fields[i], "=", 2)[1])
			if !planInlineB64IsJSONArray(val) {
				push("--replace-inline-b64="+val, "取值解不出 JSON 数组（假补丁）")
			}
			continue
		}
		if i+1 < len(fields) {
			val := fields[i+1]
			if !planInlineB64IsJSONArray(val) {
				push("--replace-inline-b64 "+val, "取值解不出 JSON 数组（假补丁）")
			}
			i++
		}
	}
	return out
}

// planSnapshotExpect —— `preconditions.snapshot[i].expect` 的取值（字符串项没有 expect ⇒ 跳过）。
type planSnapshotExpect struct {
	Index int
	Value string
}

func planSnapshotExpects(pre json.RawMessage) []planSnapshotExpect {
	if len(pre) == 0 || string(pre) == "null" {
		return nil
	}
	var holder struct {
		Snapshot []json.RawMessage `json:"snapshot"`
	}
	if err := json.Unmarshal(pre, &holder); err != nil {
		return nil
	}
	var out []planSnapshotExpect
	for i, raw := range holder.Snapshot {
		var obj map[string]any
		if err := json.Unmarshal(raw, &obj); err != nil {
			continue
		}
		if v, ok := obj["expect"].(string); ok && strings.TrimSpace(v) != "" {
			out = append(out, planSnapshotExpect{Index: i + 1, Value: strings.TrimSpace(v)})
		}
	}
	return out
}

// planAlwaysTrueReason —— ⑭ 判据是不是「恒真写法」；是 ⇒ 回原因，否则空串（T3）。
//
// 为什么不能只封字面闭集：`test 1 = 1`、`[ 1 = 1 ]`、`printf ok` 都不在闭集里，
// 但它们的退码永远是 0 —— 判出来的绿与自己证明的那件事无关（这是 A 路复验打的那一枪）。
func planAlwaysTrueReason(cmd string) string {
	s := strings.TrimSpace(cmd)
	if s == "" {
		return "空命令"
	}
	if strings.HasPrefix(s, "#") {
		return "只有注释"
	}
	// 复合命令（管道 / 分号 / 与或 / 子壳 / 换行）交别条与执行侧判；这里只判「单条恒真」。
	for _, sep := range []string{"|", ";", "&&", "$(", "`", "\n"} {
		if strings.Contains(s, sep) {
			return ""
		}
	}
	lower := strings.ToLower(s)
	switch lower {
	case "true", ":", "exit 0", "echo", "printf", "echo ok", "printf ok":
		return "字面恒真写法「" + s + "」"
	}
	f := strings.Fields(lower)
	// test 1 = 1 / test x -eq x / [ 1 = 1 ] 这类「自己跟自己比」。
	if len(f) == 4 && (f[0] == "test" || f[0] == "[") && (f[2] == "=" || f[2] == "==" || f[2] == "-eq") {
		if f[1] == f[3] {
			return "字面自比恒真「" + s + "」"
		}
	}
	if len(f) == 5 && f[0] == "[" && f[4] == "]" && (f[2] == "=" || f[2] == "==" || f[2] == "-eq") {
		if f[1] == f[3] {
			return "字面自比恒真「" + s + "」"
		}
	}
	// echo / printf 打什么都只交回 0（单条形态）。
	if len(f) > 0 && (f[0] == "echo" || f[0] == "printf") {
		return "echo/printf 只交回 0，判不了任何东西"
	}
	return ""
}

// planCheckOutputRefMissing —— ⑮ 自检有没有引用本步产物；没引用 ⇒ 回一格产物名（报话用），引用了 ⇒ 空串。
func planCheckOutputRefMissing(checkCmd string, outs map[string]planCheckOutput) string {
	if len(outs) == 0 {
		return ""
	}
	for name, o := range outs {
		if name != "" && strings.Contains(checkCmd, name) {
			return ""
		}
		if p := strings.TrimSpace(o.Path); p != "" && strings.Contains(checkCmd, p) {
			return ""
		}
	}
	// 全都没引用：挑一个名字报给作者看（定序 ⇒ 报话稳定）。
	names := make([]string, 0, len(outs))
	for n := range outs {
		names = append(names, n)
	}
	sort.Strings(names)
	if len(names) > 0 {
		return names[0]
	}
	return "（未命名产物）"
}

// planSHA256Of —— 整件 sha256（小写 hex · 与 plan_digest 的形态一致）。
func planSHA256Of(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// planSameStepJSON —— 两步是否**逐字相同**（序列化后比字节；结构体字段序固定 ⇒ 稳定）。
// ⑲ 用它比父件老步：比较的是「作者写下的内容」，✗ 语义等价。
func planSameStepJSON(a, b planCheckStep) bool {
	x, e1 := json.Marshal(a)
	y, e2 := json.Marshal(b)
	return e1 == nil && e2 == nil && string(x) == string(y)
}

// planSHA256Hex —— 是不是 64 位小写十六进制（sha256 的唯一合法形态；大写也不收，避免两套写法）。
func planSHA256Hex(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) != 64 {
		return false
	}
	for _, r := range s {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return false
		}
	}
	return true
}

// planCheckFindings —— 十七条检查的全部判词（定序：检查号升序，同号按步号）。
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
		reported9 := map[string]bool{} // 第 9 条已点名的占位字面 ⇒ 第 13 条不重报（同一处不判两遍红）
		for _, ph := range planPlaceholders(s.Cmd) {
			parts := strings.SplitN(ph, "\x00", 2)
			raw, name := parts[0], parts[1]
			if declared[name] || strings.Contains(planDeclaredBlob(s.Preconditions), name) {
				continue
			}
			reported9[raw] = true
			add(9, pos, "cmd", "占位 "+raw+" 须在 preconditions 里声明（或先展开成字面量）", "（未声明）",
				"cmd 里留着未展开的占位 "+raw+"：preconditions 里查不到 "+strconv.Quote(name)+
					" ⇒ 执行时要么退 2、要么被 shell 吞成空串")
		}

		// ⑫ 退点 / 自检字段禁写 git，且退点只能是 zerg 命令面。
		//    为什么：`rollback` 与 `check_cmd` 是**执行侧真会跑**的两格（此前完全不在机检里）⇒
		//    退点写 `git restore <件>` 时机检全绿，人一按退点就动工作树。
		rollbackTexts := planRollbackTexts(s.Rollback)
		git12 := false
		for _, txt := range rollbackTexts {
			for _, seg := range planSegmentsOf(txt) {
				hit, ok := planGitWriteInSegment(seg)
				if !ok {
					continue
				}
				git12 = true
				add(12, pos, "rollback", "退点只能是 zerg 命令（`zerg dev rollback <件> --session <id>`）",
					"git "+hit,
					"退点/自检不允许写 git，请用 `zerg dev rollback`（「git "+hit+
						"」会改本地仓：历史 / 索引 / 工作树 / 目录 —— 退点跑起来就等于绕过所有写门）")
			}
		}
		if !git12 {
			for _, txt := range rollbackTexts {
				for _, seg := range planSegmentsOf(txt) {
					if planRollbackSegOK(seg) {
						continue
					}
					add(12, pos, "rollback",
						"退点首词是 zerg（`zerg dev rollback <件> --session <id>` 或本族回退动作）", seg,
						"退点不是合格格式：这一段首词不是 zerg ⇒ 手抄 shell / git / 脚本的退点不经 `zerg` 的退点门"+
							"（无审计、无单步限制）—— 请写成 `zerg dev rollback`")
				}
			}
		}
		for _, seg := range planSegmentsOf(s.CheckCmd) {
			hit, ok := planGitWriteInSegment(seg)
			if !ok {
				continue
			}
			add(12, pos, "check_cmd", "自检只用只读命令（`zerg fs read` / `zerg code show` / `git diff`）",
				"git "+hit,
				"退点/自检不允许写 git，请用 `zerg dev rollback`（自检若靠「git "+hit+
					"」造状态，判出来的绿是它自己写出来的，不是被测件的真状态）")
		}

		// ⑬ 占位符形态：`cmd` / `check_cmd` / `rollback` / `preconditions.snapshot[].expect`。
		//    判的是「像个值、其实是空」的那些写法 —— 机检看着绿，真跑不是退 2 就是被吞成空串。
		for _, ph := range planPlaceholderHits(s.Cmd) {
			if reported9[ph.Form] {
				continue
			}
			add(13, pos, "cmd", "具体值（✗ 占位符 / 省略号 / 假补丁）", ph.Form,
				"cmd 里留着占位符「"+ph.Form+"」："+ph.Reason+" ⇒ 它不是可执行的具体值，机检绿也真跑不通")
		}
		for _, ph := range planPlaceholderHits(s.CheckCmd) {
			add(13, pos, "check_cmd", "具体值（✗ 占位符 / 省略号 / 假补丁）", ph.Form,
				"check_cmd 里留着占位符「"+ph.Form+"」："+ph.Reason+" ⇒ 自检跑的是空值，绿了也证明不了什么")
		}
		for _, txt := range rollbackTexts {
			for _, ph := range planPlaceholderHits(txt) {
				add(13, pos, "rollback", "具体值（✗ 占位符 / 省略号 / 假补丁）", ph.Form,
					"rollback 里留着占位符「"+ph.Form+"」："+ph.Reason+" ⇒ 退点到时按空值跑，退不回去")
			}
		}
		for _, ex := range planSnapshotExpects(s.Preconditions) {
			for _, ph := range planPlaceholderHits(ex.Value) {
				add(13, pos, "preconditions.snapshot.expect", "具体值（✗ 占位符 / 省略号 / 假补丁）",
					fmt.Sprintf("[%d].expect=%q · %s", ex.Index, ex.Value, ph.Form),
					"snapshot 的 expect 留着占位符「"+ph.Form+"」："+ph.Reason+
						" ⇒ 取证没取到真值，改完无法证明「只动了它」")
			}
		}

		// ⑭ 判据不许恒真（T3）：字面恒真与**逻辑恒真**都要拦。
		//    只封字面闭集不够 —— `test 1 = 1` / `[ 1 = 1 ]` / `printf ok` 同样是「看起来判了、其实永远绿」。
		for _, pair := range []struct{ field, cmd string }{
			{"check_cmd", s.CheckCmd},
			{"cmd", s.Cmd},
		} {
			if strings.TrimSpace(pair.cmd) == "" {
				continue
			}
			if why := planAlwaysTrueReason(pair.cmd); why != "" {
				add(14, pos, pair.field, "判据必须能真判（✗ 恒真写法）", why,
					pair.field+"「"+strings.TrimSpace(pair.cmd)+"」恒真（"+why+
						"）⇒ 它永远回绿，判出来的绿证明不了任何事")
			}
		}

		// ⑮ 声明了产物 ⇒ 必须有一条引用它的判据（T3 + v0.6 §D3+）。
		//    没有产物声明的步（老件）**不判**（向后兼容）：这一条的语义是「你声明了就得验」。
		if len(s.Outputs) > 0 {
			if strings.TrimSpace(s.CheckCmd) == "" {
				add(15, pos, "check_cmd", "声明了 outputs 就必须有 check_cmd", "（缺）",
					"本步声明了 "+fmt.Sprint(len(s.Outputs))+" 格产物却没有自检 ⇒ 产物做没做对无人验")
			} else if key := planCheckOutputRefMissing(s.CheckCmd, s.Outputs); key != "" {
				add(15, pos, "check_cmd", "自检须引用本步产物（"+key+"）", strings.TrimSpace(s.CheckCmd),
					"自检既没提产物路径也没提产物名 ⇒ 它判的是别的东西，产物坏了照样绿")
			}
		}

		// ⑯ needs 只许指向更小的步号（T3）：≥ 本步号即自指或指后，一律红；
		//    因为只会指向更小号，成环在构造上不可能 ⇒ 这一条同时排掉环。
		for _, dep := range s.Needs {
			if dep <= 0 || dep >= pos {
				add(16, pos, "needs", fmt.Sprintf("只许指向 < %d 的步号", pos), strconv.Itoa(dep),
					"needs 指向了不小于本步的步号 ⇒ 依赖倒挂（自指或指后），拓扑序无从成立")
			}
		}

		// ⑰ kind ∈ 闭集（T3）：V1 只收 cli；chat/human 尚未有产物与失败映射契约（v0.6 §三）。
		if k := strings.ToLower(strings.TrimSpace(s.Kind)); k != "" && k != "cli" {
			add(17, pos, "kind", "V1 只收 cli（chat/human 待契约，见 flow v0.6 §三）", k,
				"kind="+k+" 的步在今天没有产物落盘与失败映射契约 ⇒ 真跑了也无从判它对不对")
		}

		// ⑱ 产物声明必须可验（T4）：三件事一次判 ——
		//    a) path 非空；b) 路径不是系统生成物；c) 至少一种校验（sha256 / 内容谓词 / 下界字节）。
		//    「只声明存在」等于没声明 —— 空文件也算存在，签过的契约就成了摆设。
		outNames := make([]string, 0, len(s.Outputs))
		for n := range s.Outputs {
			outNames = append(outNames, n)
		}
		sort.Strings(outNames)
		for _, n := range outNames {
			o := s.Outputs[n]
			if strings.TrimSpace(o.Path) == "" {
				add(18, pos, "outputs."+n+".path", "非空路径", "（空）",
					"产物 "+n+" 没有 path：声明了一件不知道在哪的东西")
				continue
			}
			if why := planForbiddenOutputPath(o.Path); why != "" {
				add(18, pos, "outputs."+n+".path", "不是系统生成物（日志 / 临时件 / pid）", o.Path, why)
			}
			hasSHA := strings.TrimSpace(o.ExpectSHA256) != ""
			hasPred := strings.TrimSpace(o.TextContains) != "" || o.MinBytes != nil
			if !hasSHA && !hasPred {
				add(18, pos, "outputs."+n, "至少一种校验（expect_sha256 / text_contains / min_bytes）", "（都没有）",
					"产物 "+n+" 只声明了路径：存在性证明不了内容对不对（空文件也「存在」）")
			}
			if hasSHA && !planSHA256Hex(o.ExpectSHA256) {
				add(18, pos, "outputs."+n+".expect_sha256", "64 位小写十六进制", o.ExpectSHA256,
					"sha256 形态不对 ⇒ 真产物永远对不上，闸门永远红或永远被绕过")
			}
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

	// ⑲ 追加只增不改（T5）：带父件的本件必须 ——
	//    a) 父件路径与 64 位 sha256 都给；b) 父件现值 hash == 声明（父件被改过就红）；
	//    c) 父件的每一步在本件里**逐字不变**（同位置、同内容）。
	//    这条是「计划可以长出来」的牙 —— 没有它，追加就能悄悄改掉已签过的步。
	pp := strings.TrimSpace(doc.ParentPlan)
	pd := strings.TrimSpace(doc.ParentDigest)
	if pp != "" || pd != "" {
		switch {
		case pp == "":
			add(19, 0, "parent_plan", "给了 parent_digest 就也要给 parent_plan", "（缺）",
				"只有摘要没有父件路径 ⇒ 无从比对「只增不改」")
		case pd == "":
			add(19, 0, "parent_digest", "给了 parent_plan 就也要给 parent_digest", "（缺）",
				"没有父件摘要 ⇒ 父件被换掉也看不出来")
		case !planSHA256Hex(pd):
			add(19, 0, "parent_digest", "64 位小写十六进制", pd, "摘要形态不对 ⇒ 永远对不上")
		default:
			b, err := os.ReadFile(pp)
			if err != nil {
				add(19, 0, "parent_plan", "父件读得出来", pp,
					"父件读不出来（"+err.Error()+"）⇒ 无法证明只增不改")
			} else if got := planSHA256Of(b); got != pd {
				add(19, 0, "parent_digest", "与父件现值一致", planLedgerSHA16(pd)+"…",
					"父件现值是 "+planLedgerSHA16(got)+"… ⇒ 父件被改过（或摘要写错），追加链断开")
			} else {
				pdoc, perr := planCheckLoad(b)
				switch {
				case perr != nil:
					add(19, 0, "parent_plan", "父件是合法意图件", pp, "父件读不成意图件："+perr.Error())
				case len(pdoc.Steps) > len(doc.Steps):
					add(19, 0, "parent_plan", "父件步数 ≤ 本件步数",
						fmt.Sprintf("父 %d 步 / 本 %d 步", len(pdoc.Steps), len(doc.Steps)),
						"本件比父件还短 ⇒ 那不是追加，是把步删了")
				default:
					for i := range pdoc.Steps {
						if !planSameStepJSON(pdoc.Steps[i], doc.Steps[i]) {
							add(19, i+1, fmt.Sprintf("steps[%d]", i+1), "与父件逐字相同", "被改过",
								"第 "+strconv.Itoa(i+1)+" 步与父件不一致 ⇒ 追加只许在末尾加步，✗ 改老步")
							break
						}
					}
				}
			}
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
			fmt.Fprintf(stdout, "结论：%s条检查全过（0 处判红）\n", planCheckCountText(len(planCheckRules)))
		} else {
			fmt.Fprintf(stdout, "结论：%d 处判红（逐条点名步号与字段 —— 照着改即可）\n", len(findings))
		}
	}
	if rc != exitOK {
		inv.setErr("usage", "precheck_rejected",
			fmt.Sprintf("%s条检查 %d 处判红（首处：%s）", planCheckCountText(len(planCheckRules)), len(findings), findings[0].line()))
	}
	return rc
}
