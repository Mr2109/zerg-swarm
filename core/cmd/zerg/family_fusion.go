// family_fusion.go —— 模型与命令面的融合面（§十八.3 四件 · §十八.1 三层分工 · §十八.2 三条铁律）。
//
// 本件落「四件」里的**后三件**（第一件「能力路由」的 id 规范化真源由 T-41 落成）：
//
//	① `zerg ask`        问一次推理、**不落任务队列**（`task submit` 的对偶）——
//	                    能力筛是**硬**筛（`--capability`，可重复），`--prefer` 只加权不排除。
//	② `zerg plan`       **算**：产出一份**意图件**（M6 包封 · `kind:"Plan"` · 七语义件 `F1`–`F7`
//	                    + 四附加件）—— **零副作用**（不触后端写面、不落系统状态）。
//	③ `zerg apply <件>` **做**：**只吃那一份件**，不重新规划 —— 四层按序判，
//	                    **任一层不过 ⇒ 后续层不跑**（§十八.3-3 判据③）。
//	④ 意图 schema       真源 = `core/internal/contract/intent-plan.json`（四闭集 + 必备字段），
//	                    生产侧（`plan`）与消费侧（`apply`）**读同一份**，不各写一份。
//
// 退码纪律（§十八.3-4 · `调研-R2:466`：**一律不新增码** ✗）：
//
//	词表外 ⇒ `2`（usage）；在词表但无候选 ⇒ `1`（failed）；件被改 / 旧值变 / 换机 /
//	缺确认 / 传了规划旗标 ⇒ `2`。
//
// 依赖次序（§十八.3 逐字「不许倒」）：能力路由（T-41 的 id 规范化真源）→ `ask` →
// 意图 schema → `plan`/`apply` —— 本件按序落，且 `apply` 的 L2 层就是「引用回指既有编号」。
//
// 本版边界（照实说）：`apply` 的 **L4 人在环**到「确认档齐了」为止 —— 写面在批 A 起
// 一律未开放（§6.2 零写操作），故齐了也**不给结论**（退码 `2` · `detail=not_opened`），
// 与 `cmdGuarded` 同一档口径；真执行等人批通道（M18 `C4` ② 段）通。
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/contract"
	"github.com/Mr2109/zerg-swarm/core/internal/modelreg"
	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// ── 意图件（Plan 对象）的形状（§十八.3-3）──────────────────────────────────────
//
// 七语义件 `F1`–`F7`（动作 / 目标 / 作用域 / 前置 / 预期 / 回滚 / 依据）
// + 四附加件（`plan_id` / `plan_digest` / `approval` / `status`）。
// 一律**结构体**（不是 map）：序列化顺序确定 ⇒ `plan_digest` 可复算、`apply` 可对拍。

type planTarget struct {
	Kind string `json:"kind"` // 闭集：model / agent / core / task
	Name string `json:"name"`
}

type planScope struct {
	Nodes []string `json:"nodes"`
	Layer string   `json:"layer"`
	Host  string   `json:"host"` // 产出这件时的主机（「换机 ⇒ 2」的判据来源）
}

type planPrecondition struct {
	Ref    string `json:"ref"`    // 指回一处可读的现状（命令 + 对象）
	Expect string `json:"expect"` // 旧值（缺失 ⇒ 空串，语义 = 「只判存在」）
}

type planExpected struct {
	Before string `json:"before"`
	After  string `json:"after"`
}

type planRollback struct {
	Ref string `json:"ref"` // 退点（回指既有编号 —— L2 层判）
}

type planEvidence struct {
	Source   string `json:"source"`   // 出处类型（human / 命令面 / 证据单）
	Ref      string `json:"ref"`      // 回指既有编号（L2 层判）
	Producer string `json:"producer"` // 产出者（MF1：模型名 + 版本 + 引擎 / 或人）
}

// planApproval —— 批的七格：`status` 是判头（none|approved|expired|consumed），
// 后七格是批的内容。**缺 `status` / 整个 `approval` 键都缺 ⇒ 读作「未批」**（老件读得进）。
type planApproval struct {
	Status          string `json:"status,omitempty"`           // 批到哪一态（缺 ⇒ 未批）
	StatementSHA256 string `json:"statement_sha256,omitempty"` // 批的是哪一份陈述（摘要）
	FPR             string `json:"fpr,omitempty"`              // 批者指纹
	Scope           string `json:"scope,omitempty"`            // 批的边界
	IssuedAt        string `json:"issued_at,omitempty"`        // 签发时刻
	ExpiresAt       string `json:"expires_at,omitempty"`       // 失效时刻
	MaxRuns         int    `json:"max_runs,omitempty"`         // 最多可用几次
	Runs            int    `json:"runs,omitempty"`             // 已用几次
	DryRun          bool   `json:"dry_run"`                    // 旧档兼容：这件是干跑产出的吗（L3 层判）
	By              string `json:"by"`                         // 旧档兼容：谁批的（人 · §十七 铁律④）
}

// planApprovalCell —— 批的展示格：缺键 / `status` 空或 none ⇒「未批」（✗ 不报错）。
func planApprovalCell(a *planApproval) string {
	if a == nil || a.Status == "" || a.Status == "none" {
		return "未批"
	}
	return fmt.Sprintf("%s %d/%d", a.Status, a.Runs, a.MaxRuns)
}

type planDoc struct {
	Action        string             `json:"action"` // F1
	Target        planTarget         `json:"target"` // F2
	Scope         planScope          `json:"scope"`  // F3
	Preconditions []planPrecondition `json:"preconditions"`
	Expected      planExpected       `json:"expected"` // F5
	Rollback      planRollback       `json:"rollback"` // F6
	Evidence      planEvidence       `json:"evidence"` // F7
	// Steps —— 与 `zerg plan check` 同一件形（L1-T4 收口）：每步 step/cmd/effect/expect_rc，
	// 写步另带 targets + rollback。老件没有这一格 ⇒ `omitempty` 保证规范字节逐字节不变。
	Steps      []planStep    `json:"steps,omitempty"`
	PlanID     string        `json:"plan_id"`
	PlanDigest string        `json:"plan_digest"`
	Approval   *planApproval `json:"approval,omitempty"`
	Status     string        `json:"status"`
}

// planStep —— `plan check` 认的那一步（step 从 1 连续 · expect_rc ∈ 主表闭集）。
type planStep struct {
	Step          int                   `json:"step"`
	Cmd           string                `json:"cmd"`
	Effect        string                `json:"effect"`
	Targets       []string              `json:"targets,omitempty"`
	Rollback      planRollback          `json:"rollback"`
	ExpectRC      int                   `json:"expect_rc"`
	Preconditions planStepPreconditions `json:"preconditions,omitempty"`
	Why           string                `json:"why,omitempty"`
}

// planStepSnapshot —— 一步里的一格取证：落点 ＋ **计划生成那一刻它的 sha256**。
//
// 两个键名是与 `plan check` 共用的口径（`target` 供第 7 条覆盖判、`expect` 供第 13 条占位判），
// 执行侧（plan_run.go）按 `target` 取路径、`expect` 取摘要 ⇒ 键名 ✗ 改名。
type planStepSnapshot struct {
	Target string `json:"target"`
	Expect string `json:"expect"`
}

type planStepPreconditions struct {
	Snapshot []planStepSnapshot `json:"snapshot,omitempty"`
}

// planStepSnapPath —— 快照落点的**可读路径**：`kind:名字` 取冒号后那段（`core:core/x.go` ⇒
// `core/x.go`；与执行侧 `planRunSnapPath` 同一口径）。
func planStepSnapPath(t string) string {
	t = strings.TrimSpace(t)
	if _, tail, ok := strings.Cut(t, ":"); ok && strings.TrimSpace(tail) != "" {
		return filepath.Clean(strings.TrimSpace(tail))
	}
	return filepath.Clean(t)
}

// planStepSnapshots —— 一步的取证格：逐 target **现读现算 sha256**（本单收口②）。
//
// 病：产侧只写 `ref/expect`、全树没有摘要生产者 ⇒ 正规签批件进 `plan run` 的陈旧检查
// 必然撞上空快照（空快照 fail-closed ⇒ 四门永远过不去，人只剩「手抄 sha」一条路）。
// 治法：落点逐项现算，**真值**写进 `expect`。算不出（件不存在 / 读不到）就**不写这一项** ——
// 空着让 `plan check` 第 7 条当场判红（「快照没覆盖落点」），✗ 写占位符糊过去
// （`expect: "TODO"` 那种写法机检绿、真判陈旧必假）。
func planStepSnapshots(targets []string) []planStepSnapshot {
	out := make([]planStepSnapshot, 0, len(targets))
	for _, t := range targets {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		b, err := os.ReadFile(planStepSnapPath(t))
		if err != nil {
			continue
		}
		sum := sha256.Sum256(b)
		out = append(out, planStepSnapshot{Target: t, Expect: hex.EncodeToString(sum[:])})
	}
	return out
}

// planStepSnapGaps —— 有 targets 却**没取到证**的那些落点（人面点名用；判红归 plan check 第 7 条）。
func planStepSnapGaps(steps []planStep) []string {
	var out []string
	for i, s := range steps {
		have := map[string]bool{}
		for _, sn := range s.Preconditions.Snapshot {
			have[sn.Target] = true
		}
		for _, t := range s.Targets {
			if t = strings.TrimSpace(t); t != "" && !have[t] {
				out = append(out, fmt.Sprintf("第 %d 步落点 %q 算不出 sha256（件不存在 / 读不到）", i+1, t))
			}
		}
	}
	return out
}

// planStepsOf —— `plan --out` 产出的那一步。抽成函数：**产侧与测试共用同一条路**
// （✗ 测试里另抄一份 —— 抄的那份漂了也测不出）。四条硬要求一次配齐：
// targets ≥1 · rollback 非空 · expect_rc ∈ 主表闭集 · snapshot 覆盖全部 targets（带**真 sha256**）。
func planStepsOf(family, action, name, kind string, rb planRollback) []planStep {
	t := kind + ":" + name
	return []planStep{{
		Step:          1,
		Cmd:           strings.Join([]string{"zerg", family, action, name}, " "),
		Effect:        "write",
		Targets:       []string{t},
		Rollback:      rb,
		ExpectRC:      0,
		Preconditions: planStepPreconditions{Snapshot: planStepSnapshots([]string{t})},
		Why:           "执行侧按本步对账落点与退点（plan check 十一条同一件形）",
	}}
}

// planEnvelopeMeta —— 包封的 `meta`（结构体 ⇒ 序列化确定）。
type planEnvelopeMeta struct {
	Count     int    `json:"count"`
	Source    string `json:"source"`
	Changed   string `json:"changed"`
	Host      string `json:"host"`
	CreatedAt string `json:"created_at"`
}

// planEnvelope —— M6 六键包封（`items` 里恒一枚 `Plan`）。
type planEnvelope struct {
	Schema    string           `json:"schema"`
	Kind      string           `json:"kind"`
	Items     []planDoc        `json:"items"`
	Meta      planEnvelopeMeta `json:"meta"`
	Warnings  []string         `json:"warnings"`
	Truncated bool             `json:"truncated"`
}

// ---- 意图件真源的读法（读侧只读这一处）--------------------------------------------

func intentSpec(stderr io.Writer) (*contract.IntentPlanSpec, bool) {
	ip, err := contract.IntentPlan()
	if err != nil {
		fmt.Fprintf(stderr, "%s: 意图件真源读不出来：%v ⇒ 不给结论\n", progName, err)
		return nil, false
	}
	return ip, true
}

// planCanonical —— 件的**规范字节**：整份包封按结构体序序列化（单行）。
// `apply` 用它做两件事：① 复算 `plan_digest`；② 与盘上原字节对拍（**改一字节即现形**）。
func planCanonical(env planEnvelope) []byte {
	b, _ := json.Marshal(env)
	return b
}

// planDigestOf —— 规范摘要：对**整份包封**求 sha256（把 `plan_id` 与 `plan_digest` 两个
// 「由摘要派生的格」先清空再算 ⇒ 可复算：产出侧与消费侧算的是同一串字节）。
//
// ★ 批块（`approval`）**不进摘要**（L1-T4 收口 · 与 `family_approval.go` 的
// `approvalSubjectDigest` 同一口径）：批是「签批之后回写进件」的派生格 —— 若算进
// `plan_digest`，签一次就把件里的 `plan_digest` 改坏 ⇒ `apply` 的 L1 复算必红
// （自己改自己，自证不符）。无批块的件（老件）⇒ `Approval == nil` ⇒ 这一行是 no-op，
// 规范字节与改前逐字节相同（老件 digest 不变）。
//
// ★ 为什么要在函数里**复制一份 Items**：Go 传结构体是值传递，但 `Items` 是**切片**
//
//	—— 片头值被复制、**底层数组是同一个**。不复制就会把调用方的 `plan_id`/`plan_digest`
//	真的清空（实测症状：`apply` 判摘要前先把自己的两格擦了，于是规范字节对拍必然不符）。
func planDigestOf(env planEnvelope) string {
	cp := env
	items := make([]planDoc, len(env.Items))
	copy(items, env.Items)
	cp.Items = items
	if len(cp.Items) > 0 {
		cp.Items[0].PlanDigest = ""
		cp.Items[0].PlanID = ""
		cp.Items[0].Approval = nil
	}
	sum := sha256.Sum256(planCanonical(cp))
	return hex.EncodeToString(sum[:])
}

// planIDOf —— 干跑集指纹（§十五 `RC12`：干跑产出的对象集指纹 `plan_id`，执行时逐条对不上即拒）。
func planIDOf(digest string) string {
	if len(digest) < 12 {
		return "PLAN-" + digest
	}
	return "PLAN-" + digest[:12]
}

func planDir() string {
	if d := strings.TrimSpace(os.Getenv("ZERG_PLAN_DIR")); d != "" {
		return d
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".zerg", "plans")
}

func planHost() string {
	if h := strings.TrimSpace(os.Getenv("ZERG_HOST")); h != "" {
		return h
	}
	h, err := os.Hostname()
	if err != nil || h == "" {
		return "unknown"
	}
	return h
}

// ── ① `zerg ask` ───────────────────────────────────────────────────────────────

// askFields —— `--json` 面的全部字段（K1：机器面先定）。
// ★ GAP-20261019-01：served_* / pinned = 「真正回答的是谁」的五格（来自子端响应头
// X-Zerg-Served-*，经网关透传）。`model/host` 是**路由选中**的那一条，served_* 是**实际应答**
// 的那一枚 —— 两者可能不同（默认模型被挤掉时正是这样），调用方必须能分辨。
var askFields = []string{"model", "host", "backend", "matched", "capabilities", "registry_id", "reply", "dry_run",
	"served_model", "served_host", "served_port", "served_pid", "pinned"}

// askRoute —— 一条候选路线（能力筛之后剩下的一行）。
type askRoute struct {
	Model        string
	Host         string
	Backend      string
	RegistryID   string
	Capabilities []string
}

// cmdAsk —— `zerg ask <提示> [--capability 名]… [--prefer 名]… [--model 名] [--node 名]…
//
//	[--min-ctx n] [--min-mem-gb n] [--dry-run] [--timeout 时长] [--json 字段]
//
// 退码：能力名**不在词表** ⇒ `2`；**在词表但无候选** ⇒ `1`（**不新增码**）。
// `--dry-run` = 只算路线、**零副作用**（不推理、不占槽、不发请求）。
func cmdAsk(inv *invocation, stdout, stderr io.Writer) int {
	// 0) 词表闸（`§十八.3-4`：词表真源 = modelreg.CapabilityNames，**18 值闭集**）——
	//    这一闸**在任何 HTTP 之前**判 ⇒ 词表外的名字永远不碰主控。
	caps := []string{}
	for _, c := range inv.flagVals("--capability") {
		for _, one := range strings.Split(c, ",") {
			one = strings.TrimSpace(one)
			if one == "" {
				continue
			}
			if !modelreg.CapabilityNames[one] {
				inv.setErr("usage", "bad_capability",
					fmt.Sprintf("能力名 %q 不在词表里", one))
				fmt.Fprintf(stderr, "%s: 能力名 %q **不在词表**里（`--capability` 只认闭集）⇒ 退码 2\n", progName, one)
				fmt.Fprintf(stderr, "词表真源：modelreg.CapabilityNames（18 值闭集）· 今能判的 5 条：text / vision / tools / embedding / rerank\n")
				fmt.Fprintf(stderr, "error.kind=usage · detail=bad_capability · retryable=false（§十八.3-4：词表外 ⇒ 2 · **不新增码**）\n")
				return exitUsage
			}
			caps = append(caps, one)
		}
	}
	prefer := []string{}
	for _, p := range inv.flagVals("--prefer") {
		for _, one := range strings.Split(p, ",") {
			if one = strings.TrimSpace(one); one != "" {
				if !modelreg.CapabilityNames[one] {
					inv.setErr("usage", "bad_capability", fmt.Sprintf("--prefer %q 不在词表里", one))
					fmt.Fprintf(stderr, "%s: `--prefer` 的能力名 %q 不在词表里 ⇒ 退码 2\n", progName, one)
					return exitUsage
				}
				prefer = append(prefer, one)
			}
		}
	}
	prompt := strings.TrimSpace(strings.Join(inv.args, " "))
	if prompt == "" {
		inv.setErr("usage", "missing_prompt", "缺提示（`zerg ask <提示>`）")
		fmt.Fprintf(stderr, "%s: `zerg ask` 缺提示 —— 用法：zerg ask <提示> [--capability 名]… [--prefer 名]… [--model 名] [--node 名]… [--min-ctx n] [--min-mem-gb n] [--timeout 时长] [--dry-run]\n", progName)
		return exitUsage
	}

	// 1) 取路由表 + 能力快照（**只读**：GET /api/fleet/models + /api/models/registry）
	c := newClient()
	var fleet jsonObj
	if rc := fetchInv(inv, c, "/api/fleet/models", &fleet, stderr); rc != exitOK {
		return rc
	}
	var reg jsonObj
	if rc := fetchInv(inv, c, "/api/models/registry", &reg, stderr); rc != exitOK {
		return rc
	}

	// 2) 能力筛（**先**能力、**后**打分 —— §十八.3-4 的次序逐字）
	routes, screen := askFilter(fleet, reg, caps, inv)
	if len(routes) == 0 {
		// ★GAP-20260925-30：`--model`/`--node` 点名了**不存在**的目标 ⇒ exit 2 + 明确报错 + 列可选值。
		// 与「在词表但无候选」（exit 1）严格分开：缺目标 ≠ 缺能力证据 —— 不许静默退回默认。
		if inv.modelWant != "" && !fleetHasModel(fleet, strings.TrimSpace(inv.modelWant)) {
			inv.setErr("usage", "no_such_model",
				fmt.Sprintf("没有叫 %q 的模型（`--model` 点名不在 fleet 里）", inv.modelWant))
			fmt.Fprintf(stderr, "%s: `--model %q` 无此模型 —— 路由表里查不到这个 id ⇒ 退码 2（**不静默退回默认**）\n", progName, inv.modelWant)
			fmt.Fprintf(stderr, "可选模型（fleet）：%s\n", orDash(strings.Join(listFleetModels(fleet), ", ")))
			fmt.Fprintf(stderr, "error.kind=usage · detail=no_such_model · retryable=false（GAP-20260925-30：点名不存在 ⇒ 2）\n")
			return exitUsage
		}
		if len(inv.nodes) > 0 && !fleetHasHost(fleet, inv.nodes) {
			inv.setErr("usage", "no_such_node",
				fmt.Sprintf("没有叫 %q 的机器（`--node` 点名不在 fleet 里）", strings.Join(inv.nodes, ", ")))
			fmt.Fprintf(stderr, "%s: `--node %q` 无此机器 —— 路由表里查不到这台 host ⇒ 退码 2（**不静默退回默认**）\n", progName, strings.Join(inv.nodes, ", "))
			fmt.Fprintf(stderr, "可选机器（fleet）：%s\n", orDash(strings.Join(listFleetHosts(fleet), ", ")))
			fmt.Fprintf(stderr, "error.kind=usage · detail=no_such_node · retryable=false（GAP-20260925-30：点名不存在 ⇒ 2）\n")
			return exitUsage
		}
		// ★GAP-20260925-30 治法⑴：**点名档**（`--model`/`--node`）把两种失败理由拆开报。
		//   现读两种失败压成同一句「无候选」⇒ 使用者分不出「模型没接线」（`registry_id` 空，
		//   接不上能力面 ✗）与「模型没证据」（接了面、没证过该能力 ✗）—— 这正是本笔缺口
		//   收窄后的定义。**只改报错面**：筛选语义、退码一律不动（仍是 1）。
		//   未点名档**一字不动**（那一档的 `no_capability_candidate` 有既有正控钉着）。
		if askPinned(inv) && screen.pinned > 0 && screen.noLink > 0 && screen.unproven == 0 {
			inv.setErr("failed", "no_registry_link",
				fmt.Sprintf("点名的目标在路由表里有 %d 行，但都接不上能力面（registry_id 空或在名册里查不到）",
					screen.pinned))
			fmt.Fprintf(stderr, "%s: 点名目标在路由表里（%d 行），但这 %d 行**接不上能力面**（`registry_id` 空 · 或在 `GET /api/models/registry` 的名册里查不到）⇒ 退码 1\n",
				progName, screen.pinned, screen.noLink)
			fmt.Fprintf(stderr, "口径：这**不是**「没证过该能力」—— 是**没接线**（能力面只认经 `registry_id` 接上的断言）⇒ 分辨点看 `error.detail`\n")
			fmt.Fprintf(stderr, "error.kind=failed · detail=no_registry_link · retryable=false（GAP-20260925-30：**接不上面 ≠ 没证过**）\n")
			return exitFail
		}
		// 在词表但无候选 ⇒ `1`（**不新增码**）。缺证据 ≠ 有证据（`调研-R2` `R2-D1`）。
		inv.setErr("failed", "no_capability_candidate",
			"能力在词表里，但路由表里没有任何一条候选**证过**该能力")
		fmt.Fprintf(stderr, "%s: 能力 %v 在词表里，但**无候选**（没任何一条证据过它）⇒ 退码 1\n",
			progName, orDash(strings.Join(caps, ",")))
		fmt.Fprintf(stderr, "口径：缺证据 ≠ 有证据 —— 能力面只认**断言**（source+evidence+engines），不认「大概支持」\n")
		fmt.Fprintf(stderr, "error.kind=failed · detail=no_capability_candidate · retryable=false\n")
		return exitFail
	}

	best := routes[0]
	row := map[string]string{
		"model":        best.Model,
		"host":         best.Host,
		"backend":      best.Backend,
		"registry_id":  best.RegistryID,
		"matched":      strings.Join(caps, ","),
		"capabilities": strings.Join(best.Capabilities, ","),
		"dry_run":      fmt.Sprintf("%t", inv.dryRun),
	}

	if inv.dryRun {
		// 零副作用：只打印算出来的路线 —— 不推理、不占槽、不发任何请求。
		fmt.Fprintf(stdout, "路线（--dry-run · 零副作用 —— 未推理、未占槽、未发请求）\n")
		fmt.Fprintf(stdout, "  模型     : %s（%s · %s）\n", best.Model, best.Host, best.Backend)
		fmt.Fprintf(stdout, "  能力命中 : %s\n", orDash(strings.Join(caps, ",")))
		fmt.Fprintf(stdout, "  候选条数 : %d（能力筛后）\n", len(routes))
		if inv.jsonGiven {
			row["reply"] = ""
			if rc := requireFields(inv, stderr); rc != exitOK {
				return rc
			}
			return selectJSON(stdout, stderr, inv, inv.path, askFields, row)
		}
		return exitOK
	}

	// 3) 真问一次（这就是 `task submit` 的对偶：**不进队列**、没有 worktree、没有复查模型）
	reply, served, rerr := askInfer(best, prompt, inv)
	if rerr != nil {
		inv.setErr("failed", "inference_failed", rerr.Error())
		fmt.Fprintf(stderr, "%s: 推理失败：%v\n", progName, rerr)
		return exitFail
	}
	row["reply"] = reply
	// ★ GAP-20261019-01：把「谁在应答」写进机器面（--json）与人面的 stderr 一行。
	//   正文不动（stdout 仍然只有成稿）；取不到就留空（✗ 不编造）。
	row["served_model"] = served.Model
	row["served_host"] = served.Host
	row["served_port"] = served.Port
	row["served_pid"] = served.Pid
	row["pinned"] = served.Pinned
	if served.Model != "" {
		fmt.Fprintf(stderr, "served: %s@%s:%s pid=%s pinned=%s\n",
			served.Model, served.Host, served.Port, served.Pid, orDash(served.Pinned))
	}
	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		return selectJSON(stdout, stderr, inv, inv.path, askFields, row)
	}
	fmt.Fprintln(stdout, reply)
	return exitOK
}

// askFilter 是**能力路由**的判定器（一处实现，`ask` 与将来的路由面共用）。
//
// 次序（§十八.3-4 逐字）：L3 作用域（`--node`）→ `--model` 收窄 → **能力筛（硬）** → 打分（软）。
// 能力证据取自 `/api/models/registry` 的能力快照，经 **T-41 的 id 规范化真源**（`registry_id`）
// 与路由表接起来 —— 这条接缝不拍（`R2-P1`），`ask` 就永远无表可查。
//
// ★GAP-20260925-30 配套：下面三个小助手只读 fleet 面，用来在 `--model`/`--node`
// 点名不存在时「报此目标 + 列可选值」—— 它们不碰主控写面，纯判定。
func fleetHasModel(fleet jsonObj, want string) bool {
	want = strings.TrimSpace(want)
	if want == "" {
		return false
	}
	for _, it := range asList(fleet["models"]) {
		if o := asObj(it); o != nil {
			if id, _ := o["id"].(string); id == want {
				return true
			}
		}
	}
	return false
}

func fleetHasHost(fleet jsonObj, want []string) bool {
	need := map[string]bool{}
	for _, n := range want {
		need[n] = true
	}
	for _, it := range asList(fleet["models"]) {
		if o := asObj(it); o != nil {
			if host, _ := o["host"].(string); host != "" && need[host] {
				delete(need, host)
				if len(need) == 0 {
					return true
				}
			}
		}
	}
	return false
}

func listFleetModels(fleet jsonObj) []string {
	out := []string{}
	for _, it := range asList(fleet["models"]) {
		if o := asObj(it); o != nil {
			if id, _ := o["id"].(string); id != "" {
				out = append(out, id)
			}
		}
	}
	sort.Strings(out)
	return out
}

func listFleetHosts(fleet jsonObj) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, it := range asList(fleet["models"]) {
		if o := asObj(it); o != nil {
			if host, _ := o["host"].(string); host != "" && !seen[host] {
				seen[host] = true
				out = append(out, host)
			}
		}
	}
	sort.Strings(out)
	return out
}

func askFilter(fleet, reg jsonObj, caps []string, inv *invocation) ([]askRoute, askScreen) {
	// registry_id ⇒ 记录（能力断言）
	byRegistry := map[string]jsonObj{}
	for _, it := range asList(reg["records"]) {
		if o := asObj(it); o != nil {
			if id, _ := o["id"].(string); id != "" {
				byRegistry[id] = o
			}
		}
	}
	nodeWant := map[string]bool{}
	for _, n := range inv.nodes {
		nodeWant[n] = true
	}
	modelWant := strings.TrimSpace(inv.modelWant)
	minCtx := atoiSafe(inv.flagVal("--min-ctx"))
	minMem := atofSafe(inv.flagVal("--min-mem-gb"))

	out := []askRoute{}
	screen := askScreen{}
	for _, it := range asList(fleet["models"]) {
		o := asObj(it)
		if o == nil {
			continue
		}
		id, _ := o["id"].(string)
		host, _ := o["host"].(string)
		backend, _ := o["backend"].(string)
		registryID, _ := o["registry_id"].(string)
		if modelWant != "" && id != modelWant {
			continue
		}
		if len(nodeWant) > 0 && !nodeWant[host] {
			continue
		}
		if minMem > 0 {
			if v, ok := o["mem_gb"].(float64); !ok || v < minMem {
				continue
			}
		}
		screen.pinned++
		// ★GAP-20260925-30：点名档（`--model`/`--node`）在**未给 `--capability`** 时，能力面的
		//   「接线硬筛」**不得**否决用户显式点名的目标 ——「空/未登记能力」= 未知 ≠ 不匹配、
		//   「没能力」≠「不能跑」（现读 25/30 fleet 行 `registry_id` 空 ⇒ 这批目标此前永不可 pin ✗）。
		//   未点名档保留既有「按证据收窄」语义（默认路由**行为不变**）；给了 `--capability` 的档
		//   硬筛**一字不动**（接不上面 / 没证过 ⇒ 都不是候选 —— 防呆保留）。
		rec, linked := byRegistry[registryID]
		if registryID == "" {
			linked = false
		}
		if !linked && (len(caps) > 0 || !askPinned(inv)) {
			screen.noLink++
			continue
		}
		proven := map[string]bool{}
		if linked {
			for _, cit := range asList(rec["capabilities"]) {
				co := asObj(cit)
				if co == nil {
					continue
				}
				name, _ := co["name"].(string)
				val, _ := co["value"].(bool)
				if name != "" && val {
					proven[name] = true
				}
			}
		}
		// `--min-ctx` 只对**接上了名册**的行有效（`context_window` 只在名册里有）—— 与既有语义一致。
		if linked && minCtx > 0 {
			if v, ok := rec["context_window"].(float64); !ok || int(v) < minCtx {
				continue
			}
		}
		pass := true
		for _, want := range caps {
			if !proven[want] {
				pass = false
			}
		}
		if !pass {
			screen.unproven++
			continue
		}
		all := []string{}
		for k := range proven {
			all = append(all, k)
		}
		sort.Strings(all)
		out = append(out, askRoute{Model: id, Host: host, Backend: backend,
			RegistryID: registryID, Capabilities: all})
	}
	// 打分（软）：`--prefer` 只**加权不排除** —— 命中的排在前面，其余保持字典序（可复现）。
	sort.SliceStable(out, func(i, j int) bool {
		si, sj := 0, 0
		for _, p := range inv.flagVals("--prefer") {
			for _, one := range strings.Split(p, ",") {
				one = strings.TrimSpace(one)
				if one == "" {
					continue
				}
				if contract.Has(out[i].Capabilities, one) {
					si++
				}
				if contract.Has(out[j].Capabilities, one) {
					sj++
				}
			}
		}
		if si != sj {
			return si > sj
		}
		if out[i].Model != out[j].Model {
			return out[i].Model < out[j].Model
		}
		return out[i].Host < out[j].Host
	})
	return out, screen
}

// askScreen —— 能力筛的**丢弃归因**（`GAP-20260925-30` 治法⑴ · 算法**只此一处**）。
//
// 为什么要有它：`askFilter` 把两种完全不同的失败压成同一个空结果 ——
// ① 该行**接不上能力面**（`registry_id` 空 / 名册里查不到）✗；
// ② 接了面、但没证过要的那个能力 ✗。
// 使用者（人/助手）拿到「无候选」一句话，**分不出**是「模型没接线」还是「模型没证据」
// ⇒ 「没有任何 CLI 面能验证某模型在某台机器上真能答话」正是这么来的。
// 本结构只**记数**（不改任何筛选语义 —— 硬筛一字未动），报错面按它分家。
type askScreen struct {
	pinned   int // 过了 `--model`/`--node`/`--min-mem-gb` 收窄、进到能力筛的行数
	noLink   int // 其中：接不上能力面（`registry_id` 空 / 名册里查不到）
	unproven int // 其中：接了面，但没证过要的能力
}

// askPinned —— 本次调用是否**点名**了目标（`--model` / `--node`）。
// 只有点名档才做分家报错：未点名档的 `no_capability_candidate` 是既有口径
// （`fusion_test.go` 的正控钉着它），一字不动。
func askPinned(inv *invocation) bool {
	return strings.TrimSpace(inv.modelWant) != "" || len(inv.nodes) > 0
}

// askServed 「谁在应答」五格（缺口 GAP-20261019-01）——从**网关响应头**原样抄。
//
// 为什么要它：`model`/`host` 只是**路由选中**的那一条；真正吐字的那一枚在子端驻留表里，
// 两者可能不同（默认模型被另一个装载请求挤掉时正是如此，而正文看起来完全正常）。
// 取不到 ⇒ 五格空串（缺席 = 如实缺席，绝不拿路由值顶替）。
type askServed struct {
	Model, Host, Port, Pid, Pinned string
}

// askServedFromHeader 从网关响应头抄「谁在应答」五格（纯函数，便于单测；缺席 ⇒ 空串）。
func askServedFromHeader(h http.Header) askServed {
	return askServed{
		Model:  h.Get("X-Zerg-Served-Model"),
		Host:   h.Get("X-Zerg-Served-Host"),
		Port:   h.Get("X-Zerg-Served-Port"),
		Pid:    h.Get("X-Zerg-Served-Pid"),
		Pinned: h.Get("X-Zerg-Served-Pinned"),
	}
}

// askInfer 真问一次（经**网关**，不直连引擎、不持端口 —— §十八.1 铁律 Ⅰ）。
func askInfer(r askRoute, prompt string, inv *invocation) (string, askServed, error) {
	body := map[string]any{
		"model":    r.Model,
		"messages": []map[string]string{{"role": "user", "content": prompt}},
	}
	b, _ := json.Marshal(body)
	hc := &http.Client{Timeout: 120 * time.Second}
	req, err := http.NewRequest(http.MethodPost, statepath.GatewayBaseURL()+"/v1/chat/completions", bytes.NewReader(b))
	if err != nil {
		return "", askServed{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	// 令牌从真源取（env ZERG_TOKEN > ~/.zerg/token —— 全命令面唯一入口 credentials.go resolveToken），
	// 用本仓唯一真源 header X-Auth-Token（§九 M2 C10）—— 与 client.go/子端面同形，不新造口径。
	req.Header.Set("X-Auth-Token", resolveToken())
	resp, err := hc.Do(req)
	if err != nil {
		return "", askServed{}, err
	}
	defer resp.Body.Close()
	// ★ GAP-20261019-01：谁在应答（子端 → 网关 → 本命令，非流式由 CopyResponse 全量复制头）。
	served := askServedFromHeader(resp.Header)
	raw, _ := io.ReadAll(resp.Body)
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", served, fmt.Errorf("网关返回不是可解析的 chat 响应（HTTP %d）", resp.StatusCode)
	}
	if len(parsed.Choices) == 0 {
		return "", served, fmt.Errorf("网关返回里没有 choices（HTTP %d）", resp.StatusCode)
	}
	return parsed.Choices[0].Message.Content, served, nil
}

// ── ② `zerg plan` ──────────────────────────────────────────────────────────────

// planFields —— `--json` 面的全部字段。
var planFields = []string{"plan_id", "plan_digest", "action", "target_kind", "target_name",
	"nodes", "host", "status", "path", "layers_passed", "approval"}

// cmdPlan —— `zerg plan <族> <动作> <对象…> [--node 名]… [--expect 旧值] [--out 件] [--json 字段]`
//
// **零副作用**（§十八.3-2 判据⑤）：它只读现状 + 写**一件意图件**到落点目录，不触任何写面。
func cmdPlan(inv *invocation, stdout, stderr io.Writer) int {
	ip, ok := intentSpec(stderr)
	if !ok {
		return exitUsage
	}
	// 族 + 动作（前两个位置参数 —— 照 §十八.3-2 的用法串）
	args := []string{}
	for _, a := range inv.args {
		if strings.TrimSpace(a) != "" {
			args = append(args, a)
		}
	}
	if len(args) < 2 {
		inv.setErr("usage", "missing_action", "缺「族 动作」")
		fmt.Fprintf(stderr, "%s: 用法：zerg plan <族> <动作> <对象…> [--node 名]… [--expect 旧值] [--target-ref <编号>] [--out <件>]\n", progName)
		fmt.Fprintf(stderr, "可用的「族.动作」：%s\n", strings.Join(ip.Actions, " / "))
		fmt.Fprintf(stderr, "%s\n", nearSuggestHint)
		return exitUsage
	}
	family, action := args[0], args[1]
	targets := args[2:]
	actionID := family + "." + action
	if !contract.Has(ip.Actions, actionID) {
		inv.setErr("usage", "bad_action", fmt.Sprintf("%q 不在动作闭集里（plan schema 的四闭集之一）", actionID))
		fmt.Fprintf(stderr, "%s: 动作 %q **不在闭集**里 ⇒ 退码 2（§十八.3-3：不在闭集 ⇒ 2）\n", progName, actionID)
		fmt.Fprintf(stderr, "闭集真源：core/internal/contract/intent-plan.json 的 actions —— %s\n", strings.Join(ip.Actions, " / "))
		return exitUsage
	}
	// 目标闭集（`target.kind` 由族名推出；族名不在四值里 ⇒ 2）
	kind := family
	if !contract.Has(ip.TargetKinds, kind) {
		inv.setErr("usage", "bad_target_kind", fmt.Sprintf("族名 %q 不是合法 target.kind", kind))
		fmt.Fprintf(stderr, "%s: 族名 %q 不在 target.kind 闭集（%s）里 ⇒ 退码 2\n",
			progName, kind, strings.Join(ip.TargetKinds, " / "))
		return exitUsage
	}
	// 目标必须回指一个**既有编号**（§十七 `SD1`：目标只能承接，回指不上 ⇒ 2）——本版取
	// 证据/退点的编号闭集（`dev-targets.json` 的 D/E/F/G 四族），与提案件通道**同一张表**。
	ids, err := contract.DevTargets()
	if err != nil || len(ids) == 0 {
		inv.setErr("failed", "empty_target_ledger", "编号闭集读不出来")
		fmt.Fprintf(stderr, "%s: 编号闭集读不出来：%v ⇒ 不给结论\n", progName, err)
		return exitUsage
	}
	refWant := strings.TrimSpace(inv.flagVal("--target-ref"))
	if refWant == "" {
		refWant = strings.TrimSpace(inv.flagVal("--target"))
	}
	if refWant == "" && len(ids) > 0 {
		refWant = "待办:" + ids[0]
	}
	if !refExists(refWant, ids) {
		inv.setErr("usage", "unresolvable_ref", fmt.Sprintf("依据/退点 %q 回指不上既有编号", refWant))
		fmt.Fprintf(stderr, "%s: 依据回指 %q **回指不上**既有编号 ⇒ 退码 2（§十七 SD1「回指不上 ⇒ exit=2」）\n", progName, refWant)
		return exitUsage
	}

	name := ""
	if len(targets) > 0 {
		name = targets[0]
	}
	if name == "" {
		inv.setErr("usage", "missing_target", "缺对象名")
		fmt.Fprintf(stderr, "%s: `plan %s %s` 缺对象名（`--confirm` 要比的就是它）\n", progName, family, action)
		return exitUsage
	}
	// 前置（F4）：`--expect` 给旧值（可重复：一条前置一行）。
	pre := []planPrecondition{}
	for _, e := range inv.flagVals("--expect") {
		pre = append(pre, planPrecondition{Ref: actionID + " " + name, Expect: strings.TrimSpace(e)})
	}
	if len(pre) == 0 {
		pre = append(pre, planPrecondition{Ref: actionID + " " + name, Expect: ""})
	}
	nodes := dedupe(inv.nodes)
	doc := planDoc{
		Action:        actionID,
		Target:        planTarget{Kind: kind, Name: name},
		Scope:         planScope{Nodes: nodes, Layer: "node", Host: planHost()},
		Preconditions: pre,
		Expected:      planExpected{Before: pre[0].Expect, After: "written"},
		Rollback:      planRollback{Ref: "回滚方式见 dev rollback（本件只记退点回指）"},
		Evidence:      planEvidence{Source: "human", Ref: refWant, Producer: "命令面 zerg plan"},
		Approval:      &planApproval{Status: "none", DryRun: inv.dryRun},
		Status:        "proposed",
	}
	// ★ 自带 steps[]（L1-T4 收口）：与 `zerg plan check` 同一件形 ⇒ `--out` 的产出**直接可判**
	// （此前只有 action/target 一格、steps=0 ⇒ plan check 必红「一件计划至少要一步」）。
	// 写步按 check 的四条硬要求配：targets（≥1）· rollback（非空）· expect_rc（∈ 主表闭集）·
	// preconditions.snapshot 覆盖全部 targets。
	doc.Steps = planStepsOf(family, action, name, kind, doc.Rollback)
	// ★ 产侧收口（本单②）：快照里是**现算的真 sha256**（见 planStepSnapshots）。算不出的落点不写 ⇒
	// 该步判红（`plan check` 第 7 条「快照没覆盖落点」）；这里先把「哪一步为什么红」说在人面 ——
	// ✗ 让一件该红的计划静悄悄落盘、等执行侧才撞上。
	for _, w := range planStepSnapGaps(doc.Steps) {
		fmt.Fprintf(stderr, "%s: ⚠ %s ⇒ 该步快照留空，`%s plan check` 第 7 条会判红（先让落点存在再出计划）\n", progName, w, progName)
	}
	env := planEnvelope{
		Schema: contractSchema,
		Kind:   "Plan",
		Items:  []planDoc{doc},
		Meta: planEnvelopeMeta{Count: 1, Source: "local（本机 · 零副作用）", Changed: "false",
			Host: planHost(), CreatedAt: time.Now().Format(time.RFC3339)},
		Warnings:  []string{},
		Truncated: false,
	}
	digest := planDigestOf(env)
	env.Items[0].PlanDigest = digest
	env.Items[0].PlanID = planIDOf(digest)
	canon := planCanonical(env)

	// 落点：`--out <件>` 优先，否则 `$ZERG_PLAN_DIR`（缺省 ~/.zerg/plans/<plan_id>.json）
	out := strings.TrimSpace(inv.flagVal("--out"))
	// ★ 干跑档只许【打印】或写【显式命名】的计划件（`GAP-20260927-35` ② · dryrun.v1 真源口径：
	//   `dryrun-semantics.json` 的 `_零副作用定义`「只允许：打印，或写计划件」＋ `_一句话`「计划必须
	//   可读（打印到 stdout/stderr，或写一张**显式命名**的计划件）」，同册 plan 条目的备注逐字
	//   「`--dry-run` = `plan` 的退化形态（算·打印·**不落件**）」）⇒ `--dry-run` **未给 `--out`** 时
	//   不得落默认落点（`$ZERG_PLAN_DIR`，缺省 `~/.zerg/plans/`）：打印意图件、一个字节不写。
	dryNoOut := inv.dryRun && out == ""
	if out == "" && !dryNoOut {
		dir := planDir()
		if dir == "" {
			inv.setErr("failed", "no_plan_dir", "无法解析意图件落点（HOME 不可用且未给 --out）")
			fmt.Fprintf(stderr, "%s: 意图件落点解析不出来 ⇒ 不给结论\n", progName)
			return exitFail
		}
		out = filepath.Join(dir, env.Items[0].PlanID+".json")
	}
	// ★ 授权侧（`GAP-20260927-140` ① · 2026-10-08 拍）：意图件真写盘 ⇒ 默认档 fail-closed
	//   （缺 `--yes` 退 2、零写；`--dry-run` 档只打印、不落件 —— 见下）。
	if rc := writeGuardYes(inv, stderr); rc != exitOK {
		return rc
	}
	if dryNoOut {
		// 干跑未给 `--out` ⇒ 打印意图件（计划可读 · 一个字节不写）。
		if inv.jsonGiven {
			if rc := requireFields(inv, stderr); rc != exitOK {
				return rc
			}
			row := map[string]string{
				"plan_id": env.Items[0].PlanID, "plan_digest": digest,
				"action": actionID, "target_kind": kind, "target_name": name,
				"nodes": strings.Join(nodes, ","), "host": planHost(), "status": "proposed",
				"path": "", "layers_passed": "L1_schema,L2_reference,L3_dry_run",
				"approval": planApprovalCell(env.Items[0].Approval),
			}
			return selectJSON(stdout, stderr, inv, inv.path, planFields, row)
		}
		fmt.Fprint(stdout, string(canon))
		if !strings.HasSuffix(string(canon), "\n") {
			fmt.Fprintln(stdout)
		}
		fmt.Fprintf(stderr, "（--dry-run：只出计划件 · 零副作用 —— 未写盘；要落盘给 `--out <件>`）\n")
		return exitOK
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		inv.setErr("failed", "plan_dir_create_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 意图件目录建不出来：%v\n", progName, err)
		return exitFail
	}
	if err := os.WriteFile(out, append(canon, '\n'), 0o644); err != nil {
		inv.setErr("failed", "plan_write_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 意图件写不进去：%v\n", progName, err)
		return exitFail
	}
	row := map[string]string{
		"plan_id": env.Items[0].PlanID, "plan_digest": digest,
		"action": actionID, "target_kind": kind, "target_name": name,
		"nodes": strings.Join(nodes, ","), "host": planHost(), "status": "proposed",
		"path": out, "layers_passed": "L1_schema,L2_reference,L3_dry_run",
		"approval": planApprovalCell(env.Items[0].Approval),
	}
	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		return selectJSON(stdout, stderr, inv, inv.path, planFields, row)
	}
	fmt.Fprintf(stdout, "%s\n", env.Items[0].PlanID)
	fmt.Fprintf(stdout, "意图件落点: %s\n", out)
	fmt.Fprintf(stdout, "零副作用口径：本命令**只读现状 + 写这一件** —— 不触任何写面、不改任何目标状态（§十八.3-2 判据⑤）\n")
	fmt.Fprintf(stdout, "下一步：zerg apply %s --confirm=%s\n", out, name)
	return exitOK
}

// refExists 判一个 `前缀:编号` 回指得上既有编号（**精确相等**，不模糊）。
func refExists(ref string, ids []string) bool {
	_, tail, ok := strings.Cut(ref, ":")
	if !ok || strings.TrimSpace(tail) == "" {
		return false
	}
	return contract.Has(ids, strings.TrimSpace(tail))
}

// ── ③ `zerg apply` ─────────────────────────────────────────────────────────────

// applyFields —— `--json` 面的全部字段。
var applyFields = []string{"plan_id", "action", "target_name", "layers_passed", "failed_layer", "detail", "approval"}

// cmdApply —— `zerg apply <件> [--confirm=<目标>] [--json 字段]`
//
// **只吃那一份件**（不重新规划）· 四层按序判（L1 schema → L2 引用存在性 → L3 干跑 → L4 人在环）。
// 任一层不过 ⇒ **后续层不跑**（§十八.3-3 判据③），且逐层点名「跑到哪、卡在哪」。
func cmdApply(inv *invocation, stdout, stderr io.Writer) int {
	ip, ok := intentSpec(stderr)
	if !ok {
		return exitUsage
	}
	passed := []string{}
	fail := func(layer, kind, detail, msg string) int {
		inv.setErr(kind, detail, msg)
		fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
		fmt.Fprintf(stderr, "已过的层：%v · **卡在 %s** ⇒ 后续层不跑（§十八.3-3 判据③）\n", passed, layer)
		fmt.Fprintf(stderr, "error.kind=%s · detail=%s · retryable=false\n", kind, detail)
		if inv.jsonGiven {
			row := map[string]string{"layers_passed": strings.Join(passed, ","), "failed_layer": layer, "detail": detail}
			// K2 归一后仍是**正向**用法（与 `requireFields` 同一口径）：给了字段才出 JSON 面；
			// 没给 ⇒ 本函数已把字段清单写到 stderr，落到下面 `return exitUsage`（**码取自表**）。
			// ★ 别把它当「!requireFields」那 36 个负向调用点之一 —— 误替换会把「给了字段」当成「没给」。
			if rc := requireFields(inv, stderr); rc == exitOK {
				return selectJSON(stdout, stderr, inv, inv.path, applyFields, row)
			}
		}
		return exitUsage
	}

	path := ""
	if len(inv.args) > 0 {
		path = strings.TrimSpace(inv.args[0])
	}
	if path == "" {
		return fail("L1_schema", "usage", "missing_plan_file", "缺意图件路径（用法：zerg apply <件> --confirm=<目标>）")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		// 件读不到 ⇒ **不给结论**（2）—— 不是「件不合法」，是判据没有对象。
		return fail("L1_schema", "usage", "plan_unreadable", fmt.Sprintf("意图件读不出来：%v（件读不到 ⇒ 不给结论，不当成「件不合法」）", err))
	}

	// ── L1 schema：包封六键 + 四闭集 + 七语义件齐 + 摘要自洽 + **规范字节对拍**（改一字节即现形）
	var env planEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return fail("L1_schema", "usage", "plan_not_json", fmt.Sprintf("意图件不是合法 JSON：%v", err))
	}
	if env.Schema != ip.EnvelopeSchema || !contract.Has(ip.EnvelopeKinds, env.Kind) || len(env.Items) != 1 {
		return fail("L1_schema", "usage", "plan_envelope_bad",
			fmt.Sprintf("包封不合规（schema=%q kind=%q items=%d；要 schema=%q kind∈%v items=1）",
				env.Schema, env.Kind, len(env.Items), ip.EnvelopeSchema, ip.EnvelopeKinds))
	}
	d := env.Items[0]
	if !contract.Has(ip.TargetKinds, d.Target.Kind) {
		return fail("L1_schema", "usage", "plan_target_kind_bad", fmt.Sprintf("target.kind %q 不在闭集 %v", d.Target.Kind, ip.TargetKinds))
	}
	if !contract.Has(ip.Actions, d.Action) {
		return fail("L1_schema", "usage", "plan_action_bad", fmt.Sprintf("action %q 不在闭集 %v", d.Action, ip.Actions))
	}
	if !contract.Has(ip.Statuses, d.Status) {
		return fail("L1_schema", "usage", "plan_status_bad", fmt.Sprintf("status %q 不在闭集 %v", d.Status, ip.Statuses))
	}
	if d.Target.Name == "" {
		return fail("L1_schema", "usage", "plan_target_missing", "target.name 是空的（`--confirm` 要比的就是它）")
	}
	// 摘要自洽（§十八.3-3：`plan_digest` 不符 ⇒ 拒）
	if want := planDigestOf(env); want != d.PlanDigest {
		return fail("L1_schema", "usage", "plan_digest_mismatch",
			fmt.Sprintf("plan_digest 对不上（件里 %s · 复算 %s）—— 件被改过就拒", short(d.PlanDigest), short(want)))
	}
	// 规范字节对拍：**改一字节**（哪怕只多一个空格、换行）也现形 —— 件是「批的载体」，不许手改。
	if !bytes.Equal(bytes.TrimRight(raw, "\n"), planCanonical(env)) {
		return fail("L1_schema", "usage", "plan_not_canonical",
			"件不是产出时的规范字节（被手改过：哪怕一个空格/换行）⇒ 拒（§十八.3-3：件被改一字节 ⇒ 2）")
	}
	passed = append(passed, ip.Layers[0]) // L1_schema

	// ── L2 引用存在性：依据 / 退点必须**回指既有编号**（回指不上 ⇒ 2；不新立码）
	ids, derr := contract.DevTargets()
	if derr != nil || len(ids) == 0 {
		return fail("L2_reference", "failed", "empty_target_ledger", "编号闭集读不出来 ⇒ 不给结论")
	}
	if !refExists(d.Evidence.Ref, ids) {
		return fail("L2_reference", "usage", "plan_ref_unresolvable",
			fmt.Sprintf("依据 %q 回指不上既有编号（既有编号 %d 条）", d.Evidence.Ref, len(ids)))
	}
	if strings.TrimSpace(d.Rollback.Ref) == "" {
		return fail("L2_reference", "usage", "plan_rollback_missing", "缺退点（没退点的件不许施加）")
	}
	if strings.TrimSpace(d.Evidence.Source) == "" {
		return fail("L2_reference", "usage", "plan_evidence_missing", "缺依据来源（source 空）")
	}
	passed = append(passed, ip.Layers[1]) // L2_reference

	// ── L3 干跑：件必须是**干跑产出的**，且指纹（`RC12` 的 `plan_id`）自洽；顺带判「换机 / 旧值变」
	if d.Approval == nil || !d.Approval.DryRun {
		return fail("L3_dry_run", "usage", "plan_not_dry_run",
			fmt.Sprintf("这件不是干跑产出的（approval=%s · dry_run=false）—— `apply` 只吃干跑件（§十八.3-2：算与做分开）",
				planApprovalCell(d.Approval)))
	}
	if d.PlanID != planIDOf(d.PlanDigest) {
		return fail("L3_dry_run", "usage", "plan_id_mismatch",
			fmt.Sprintf("plan_id 与摘要不自洽（件里 %s · 复算 %s）—— 干跑集指纹对不上即拒（§十五 RC12）",
				d.PlanID, planIDOf(d.PlanDigest)))
	}
	if d.Scope.Host != planHost() {
		return fail("L3_dry_run", "usage", "plan_host_mismatch",
			fmt.Sprintf("**换机**了：件是在 %q 上算的，本机是 %q ⇒ 拒（旧值/作用域都要重算）",
				d.Scope.Host, planHost()))
	}
	// 旧值变（`--expect` 记在件里）：主控可达就现场对一次；不可达**不吞**、也不当「没变」。
	if before := d.Expected.Before; before != "" {
		c := newClient()
		var resp jsonObj
		if rc := fetchInv(nil, c, "/api/fleet/models", &resp, stderr); rc == exitOK {
			live := ""
			for _, it := range asList(resp["models"]) {
				if o := asObj(it); o != nil {
					if id, _ := o["id"].(string); id == d.Target.Name {
						live = cell(o["backend"])
					}
				}
			}
			if live != "" && live != before {
				return fail("L3_dry_run", "conflict", "plan_superseded",
					fmt.Sprintf("旧值变了（件里 before=%q · 现场 %q）⇒ 拒（status 该是 superseded）", before, live))
			}
		}
	}
	passed = append(passed, ip.Layers[2]) // L3_dry_run

	// ── L4 人在环：`--confirm` 必须**与件里的目标逐字相同**（§4.1 K7 一个口径）
	if !inv.confirmGiven || inv.confirm != d.Target.Name {
		return fail("L4_human", "usage", "confirm_required",
			fmt.Sprintf("L4 人在环：缺确认（`--confirm=<%s>`；给的是 %q）—— `--confirm` 的值必须与**件里的**目标逐字相同",
				d.Target.Name, inv.confirm))
	}
	passed = append(passed, ip.Layers[3]) // L4_human

	// ★ 2026-12-10（门131 破承诺 · BLK1）：`--dry-run` 必须**真读** `inv.dryRun`。
	//   口径：干跑 = 四层校验全过之后**只报计划、零执行**，退 0（"看"的那一档）；
	//   不带 --dry-run 仍按原档拒执（写面未开放 ⇒ 2）。
	//   原来是旗标**一个字都没读** ⇒ 摆设（门131 实测点名）。
	if inv.dryRun {
		fmt.Fprintf(stdout, "%s: 干跑 ✓ 四层全过（%v）· plan_id=%s · action=%s · target=%s ⇒ 不执行（--dry-run）\n",
			progName, passed, d.PlanID, d.Action, d.Target.Name)
		return exitOK
	}

	// 四层全过 —— 但**写面本版未开放**（§6.2 零写操作），照 `cmdGuarded` 同一档：不给结论。
	inv.setErr("usage", "not_opened",
		fmt.Sprintf("`apply %s` 四层全过 ✓，但写面在**本版未开放**（§6.2 零写操作）⇒ 不给结论", d.Target.Name))
	fmt.Fprintf(stderr, "%s: 四层全过 ✓（%v）；approval=%s；但 `apply` 在**本版未开放** —— 批 A 起全程零写操作（§6.2）⇒ 不给结论\n",
		progName, passed, planApprovalCell(d.Approval))
	fmt.Fprintf(stderr, "排期：等人批通道（M18 C4 ② 段）真通；现在只有 `plan`（算）与 `--dry-run`（看）\n")
	fmt.Fprintf(stderr, "error.kind=usage · detail=not_opened · retryable=false\n")
	if inv.jsonGiven {
		row := map[string]string{"plan_id": d.PlanID, "action": d.Action, "target_name": d.Target.Name,
			"layers_passed": strings.Join(passed, ","), "failed_layer": "", "detail": "not_opened",
			"approval": planApprovalCell(d.Approval)}
		// K2 归一后仍是**正向**用法（同上 `apply` 那一处）：给了字段才出 JSON 面；没给 ⇒ 落到
		// 下面 `return exitUsage`（**码取自表**）。
		if rc := requireFields(inv, stderr); rc == exitOK {
			return selectJSON(stdout, stderr, inv, inv.path, applyFields, row)
		}
	}
	return exitUsage
}

// ── 小工具 ────────────────────────────────────────────────────────────────────

func short(s string) string {
	if len(s) <= 12 {
		return s
	}
	return s[:12] + "…"
}

func atoiSafe(s string) int {
	n := 0
	for _, r := range strings.TrimSpace(s) {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + int(r-'0')
	}
	return n
}

func atofSafe(s string) float64 {
	f := 0.0
	seenDot := false
	div := 1.0
	for _, r := range strings.TrimSpace(s) {
		if r == '.' && !seenDot {
			seenDot = true
			continue
		}
		if r < '0' || r > '9' {
			return 0
		}
		if seenDot {
			div *= 10
			f += float64(r-'0') / div
		} else {
			f = f*10 + float64(r-'0')
		}
	}
	return f
}
