package api

// ============ v2.5.5 T3 主控总调度器——骨架 ============
// 两级调度（Mr2109原理）:
//   主控总调度: 管所有内部任务 + 接入的外部任务（全局决策/派发）
//   CA 子调度: 管分派任务的执行（agent 侧已有 scheduler）
// 借鉴: Kubernetes 优先级/抢占、LowPriority LLM顾问+策略法律、Zabbix 优先级堆

import (
	"container/heap"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Mr2109/zerg-swarm/core/internal/bridge"
	"github.com/Mr2109/zerg-swarm/core/internal/chat"
	"github.com/Mr2109/zerg-swarm/core/internal/config"
	"github.com/Mr2109/zerg-swarm/core/internal/loopcore"
	"github.com/Mr2109/zerg-swarm/core/internal/prioqueue"
	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// TaskPriority 任务优先级（外部高——内部低）
type TaskPriority int

const (
	PriorityInternal TaskPriority = 10 // 内部任务（进化——低优先级）
	PriorityExternal TaskPriority = 50 // 外部任务（服务——高优先级）
)

// 任务态字面量（**代码面全集——七态**）。
// 2026-10-03 GAP-20261003-04 刀1（T-03）: ① 补登 waiting_retry（旧注释只列五态、过期）；
// ② 新增终态 cancelled。终态由**派生谓词** IsTerminal 判（done|failed|cancelled）——不新增合并态。
// 注: 持久化四分区的白名单与命令树登记面是另两面；三面交叉口径见设计 §O-23。
const (
	StatusQueued       = "queued"        // 排队中（可取消）
	StatusRunning      = "running"       // 运行中（不可取消——先 terminate）
	StatusPaused       = "paused"        // 已暂停（可取消）
	StatusDone         = "done"          // 终态: 已完成
	StatusFailed       = "failed"        // 终态: 失败
	StatusWaitingRetry = "waiting_retry" // 等环境恢复（可恢复——非终态）
	StatusCancelled    = "cancelled"     // 终态: 已撤（本刀新增）
	StatusRetry        = "retry"         // 失败待续（可续跑——非终态）
	StatusManualReview = "manual_review" // 人工审（需人动——非终态）
)

// closedReasonSet 结案理由闭集（§11.5 定稿: 小闭集必填——superseded/obsolete/duplicate/abandoned + other 兜底）。
// ★ 单一常量枚举（§11.5③）；落盘存字符串值不存序号（§11.5①）；读取端遇未知值原样保留、绝不 panic（§11.5②）。
var closedReasonSet = []string{"superseded", "obsolete", "duplicate", "abandoned", "other"}

// isClosedReason 判定结案理由是否在闭集内（CancelTask 的 ①校验 用它）。
func isClosedReason(reason string) bool {
	for _, r := range closedReasonSet {
		if r == reason {
			return true
		}
	}
	return false
}

// 撤下/结案**结局闭集**（2026-10-03 GAP-20261003-04 刀1 · 设计 §11.2 幂等三成因）。
//
// ★ 铁律（§11.2 · §4.4）: **退码只回答「命令能不能执行」，不回答「业务属于哪种状态」** ——
// 三种结局（真取消 / 已取消幂等重放 / 已是终态只打标）都返 nil（退码 0），靠本返回值区分。
// 逐字对齐 §11.2 stdout 结构化字段: cancelled=true / already_cancelled=true / already_terminal=true。
const (
	CancelOutcomeCancelled        = "cancelled"         // 真取消: queued/paused → cancelled（§11.2 cancelled=true）
	CancelOutcomeAlreadyCancelled = "already_cancelled" // 已 cancelled 幂等重放 no-op（§11.2 already_cancelled=true）
	CancelOutcomeAlreadyTerminal  = "already_terminal"  // 已 done/failed 只打标、status 未变（§11.2 already_terminal=true + 原终态）
)

// closedByLocal 结案主体（单机单用户 ⇒ 恒为同一主体——§11.5「closed_by 可省或留 nullable 位」）。
const closedByLocal = "local"

// Task 总调度任务
// DoneReading —— 「命令 · 退码 · 一行读数」三格（与命令面 `task done --evidence` 同形）。
// 复用缺口销案那套（`gapTwoStateParse`）的语义：一格都不许空；rc 是**实测**退码，不是期望值。
type DoneReading struct {
	Cmd     string `json:"cmd"`
	RC      int    `json:"rc"`
	Reading string `json:"reading"`
}

// DoneEvidence —— 「凭什么说做完了」（缺口 GAP-20261027-01 · 设计-task-done写入面-20261104 §2.5）。
//
// ★ 与 closed_* **分层**：`closed_reason` 的闭集（superseded/obsolete/duplicate/abandoned/other）
// 全是**撤下**的理由 —— 拿它表达「做完」正是病根（cancelled 143 条里 90 条的 closed_note
// 逐字写「已完成·证据见判定表」）。done 只落这一格。
//
// ★ kind 本版固定 `manual`：手报的完成**不进**自动化完成率的分母（不许刷绿 · §2.3）。
type DoneEvidence struct {
	Kind            string       `json:"kind"`
	At              string       `json:"at"` // RFC3339 · UTC
	Machine         string       `json:"machine"`
	ExpectedRC      int          `json:"expected_rc"`
	Anchor          string       `json:"anchor"`                     // strong（含判据命令形片段）| weak（含 id / slice_id）
	AnchorRequested string       `json:"anchor_requested,omitempty"` // 请求时申报的锚等级（""=未请求/默认强）；落账须原样保留，✗ 不许静默升级成 strong
	Before          *DoneReading `json:"before"`                     // 本版恒 null（§2.4 允许）
	After           DoneReading  `json:"after"`
}

type Task struct {
	ID          string       `json:"id"`          // 任务 ID（唯一）
	Description string       `json:"description"` // 任务描述
	Priority    TaskPriority `json:"priority"`    // 优先级（外部高/内部低）
	Type        string       `json:"type"`        // internal/external
	Status      string       `json:"status"`      // queued/running/paused/done/failed/waiting_retry/cancelled（终态 done/failed/cancelled——见 IsTerminal）
	// 任务性质（GAP-20261107-02）：闭集 实现/核查/负控/文档/废弃。
	// 空 ⇒ 0005 之前的老任务（人面印「未标」，✗ 不冒充真值）；新提交缺省落「实现」。
	Kind       string `json:"kind"`
	FailReason string `json:"fail_reason,omitempty"` // 失败原因（确定性验证/执行失败——UI 显示）
	// 状态真源面（缺口 `GAP-20260926-18` 第一步 · 只读投影 · 2026-10-23 拍板）：
	//   issue_status  = 台账件（真源）里的态，映射到状态机的 10 值；空 = 台账里没有这条
	//   artifact_present = 方案 A：任务目录里有执行产物（报告/计划/结晶/work 非空）
	//   status_conflict  = 两条矛盾之一成立：① queued 但产物已在盘 ② 内存态 ⟷ 台账态不一致
	// ★ omitempty 只用于三格中的布尔/字符串：`artifact_present` **不带 omitempty** ——
	//   「没有产物」本身是要显示的信息，省掉会让 `--json` 少一列（读数面不许静默少格）。
	IssueStatus     string `json:"issue_status,omitempty"`
	ArtifactPresent bool   `json:"artifact_present"`
	StatusConflict  bool   `json:"status_conflict,omitempty"`
	ConflictReason  string `json:"conflict_reason,omitempty"`
	// worktree_path = 任务工作树目录（内部任务 · 建在 <repo>/../zerg-wt/<branch>）；空 = 未建（外部任务/未建树）
	WorktreePath string `json:"worktree_path"`
	// worktree_exists = worktree_path 指向的目录是否存在（false = 树没建/已释放）
	WorktreeExists bool `json:"worktree_exists"`

	// worktree_error = 最近一次建树失败的原文（空 = 没失败过；给回执面看，✗ 只落日志）
	WorktreeError string `json:"worktree_error,omitempty"`
	// SessionID —— 该任务的执行会话（非空 ⇒ 派发走对话执行器，不走进程）
	SessionID string `json:"session_id,omitempty"`
	// Attempt —— 已重派次数（幂等键之一：task_id + attempt）
	Attempt int `json:"attempt,omitempty"`

	// Notes —— 任务级经验（失败/教训，一条一条）；派发时拼进任务书，供后续轮次参考
	Notes []string `json:"notes,omitempty"`
	// UserTerminated —— 用户显式终止（✗ 别归队：那不是主控重启掐断，是人不让跑了）
	UserTerminated bool `json:"user_terminated,omitempty"`
	// Terminated —— **展示派生字段**（✗ 不落盘、✗ 不参与判决）：user_terminated 的显示名。
	//   2026-12-13 Mr2109 定：统计必须把「已终止」与「跑失败」分桶，
	//   否则 21 条人工撤单会被读成"系统不稳"。
	Terminated bool `json:"terminated,omitempty"`
	// ★ 2026-12-15：人工审分组（后端唯一口径算，UI 只显示）—— manual_review / merge_pending / idea_waiting_code；空 → 不进人工审
	ReviewGroup string `json:"review_group,omitempty"`
	// ScopePaths —— 允许改哪些路径（任务可改范围声明）。
	// nil = 没写（与「给了空数组」是两件事）；[]string 解码天然分两态：
	// 键缺省 ⇒ nil，`"scope_paths":[]` ⇒ 非空切片 ⇒ 读数面不合并。
	ScopePaths []string `json:"scope_paths"`

	// ★ 2026-12-15 Mr2109 定：归零（reset keepStructure=false）要「回到刚提交那一刻」。
	//   submit 时把这整条任务 JSON 存成快照；归零时按它恢复提交态（原始 steps/判据/notes 空/无 attempt）。
	SubmitSnapshot json.RawMessage `json:"submit_snapshot,omitempty"`

	// ============ 正交标记面（2026-10-03 GAP-20261003-04 刀1 · T-06 · 设计 §O-9/§11.1）============
	// 「态」与「结案标记」两层: 四条同生同灭——非空即已结案 · 清空即重开 · 覆盖式（非 write-once）。
	// 对 done/failed/cancelled 打标【不动 status】；对 queued/paused 先由 CancelTask 改态为 cancelled 再打标。
	// 单机单用户 ⇒ closed_by 恒 closedByLocal（§11.5「可省或留 nullable 位」）。
	ClosedAt     *time.Time `json:"closed_at,omitempty"`     // 结案时间（RFC3339 · UTC · 带 Z）
	ClosedBy     string     `json:"closed_by,omitempty"`     // 结案主体（单机单用户——恒 local）
	ClosedReason string     `json:"closed_reason,omitempty"` // 结案理由（闭集: superseded/obsolete/duplicate/abandoned/other）
	ClosedNote   string     `json:"closed_note,omitempty"`   // 结案备注（自由文本——可空）
	// DoneEvidence 「凭什么说做完了」（缺口 GAP-20261027-01 · 设计-task-done写入面 §2.5）。
	// ★ 与 closed_* **分层**：closed_reason 闭集是「撤下」语义，混用正是病根 —— done 只落这一格。
	DoneEvidence *DoneEvidence `json:"done_evidence,omitempty"`
	RefTaskID    string        `json:"ref_task_id,omitempty"` // 关联任务（复查任务 → 执行任务）
	// v2.5.7 对话→任务集成: 来源对话/消息关联（UI"派任务"——记录任务从哪个对话发起）
	ParentSessionID string `json:"parent_session_id,omitempty"`
	ParentMessageID string `json:"parent_message_id,omitempty"`
	// 提交来源溯源（缺口 GAP-20261029-17）：human / chat / agent / unknown。
	//   submitter     = 谁提交的（CLI 直调 human · 对话内 chat · 子代理 agent · 判不出 unknown）
	//   submitter_ref = 具体引用（chat 会话 id / agent id；human 可空）
	// ★ 用 *string 而非 string：旧件（本字段落地之前落盘的任务）**不回填** ⇒ JSON 里是 null，
	//   不是 ""。空串会把「未迁移」伪装成「来源未知」，那是两件事。
	// ★ 无 omitempty：两格恒在 —— 读数面不许静默少格（同 artifact_present 的口径）。
	Submitter    *string `json:"submitter"`
	SubmitterRef *string `json:"submitter_ref"`
	RefWorktree  string  `json:"ref_worktree,omitempty"` // 关联 worktree（复查用）
	ReplanCount  int     `json:"replan_count,omitempty"` // 重做次数（阶段3 Replan 循环——上限 3）
	// PendingMerge —— 2026-11-26（摘除自动合回）：done 且有工作树 ⇒ true（「待合流」）。
	//   合流唯一入口 = CLI `zerg worktree merge`（人签）。任务完成 ≠ 已合入。
	PendingMerge bool   `json:"pending_merge,omitempty"`
	RetryCount   int    `json:"retry_count,omitempty"` // 自动重跑次数（失败自动重跑——上限 3——Mr2109 2026-08-20）
	Model        string `json:"model"`                 // 派发用模型
	Workdir      string `json:"workdir"`               // 工作区
	// EggMaxS 单卵时限（秒 · GAP-20260926-201 全通路）：CLI `--timeout` ⇒ `/api/tasks` 体 ⇒
	// 落进任务（主控**透传** · ✗ 不丢）。空 = 未设（回落子端 env `ZERG_EGG_MAX_S`）。
	EggMaxS       string    `json:"egg_max_s,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`          // GAP-20261201-01：末次修改时间（= 末次 state 状态变更，镜像 DB updated_at）
	CompletedAt   time.Time `json:"completed_at"`        // v2.5.5 虫族UI: 完成时间（耗时计算）
	Checkpoint    string    `json:"checkpoint"`          // 检查点（打断恢复用——.zerg/logs/<ID>/checkpoint.json）
	IssuePath     string    `json:"issue_path"`          // v2.5.5 P1-3: 任务单路径（idle_detector 建的任务区 *.md——落点见 statepath.IssuesDir()；完成时更新状态）
	Flow          string    `json:"flow,omitempty"`      // v2.5.6: 执行流程（"zerg"=程序定量驱动新流程——空=旧 CA 流程）
	Machine       string    `json:"machine,omitempty"`   // v2.5.6: 执行设备（模型所在机器——handlers 按 modelMachineMap 推算——UI 详情显示）
	SkillKey      string    `json:"skill_key,omitempty"` // v2.5.6: skill 归属 key（内部任务=def.ID——独属 skill；空=外部任务按类型共享）
	ExtraEnv      []string  `json:"extra_env,omitempty"` // S6: 任务级 env 透传（rework 续作——ZERG_TASK_DIR/ZERG_REVIEW_NOTE）
	Tier          string    `json:"tier,omitempty"`
	PreemptReason string    `json:"preempt_reason,omitempty"`
	AgingBumps    int       `json:"aging_bumps,omitempty"`
	PreemptCount  int       `json:"preempt_count,omitempty"`
	// ★ 2026-12-16 按设计稿 v1.7 §54 归位：让路信号在 Task 上（原来错挂 MasterScheduler·oracle 用）
	YieldRequested *atomic.Bool `json:"-"`
	// ============ B 项③ 片（单子）最小 schema（2026-09-18）============
	// 术语（设计-任务模块骨架 v1.0 §0.2）: 任务(mission_id) → 片/单子(slice_id) → 步。
	// 片 = 单子（同一实体）；本组字段**只在声明了片字段的任务上**生效——全 omitempty
	// ⇒ 现有任务序列化形态逐字节不变（零回归）。校验/环检测/悬空依赖见 slice_schema.go。
	SliceID string `json:"slice_id,omitempty"` // 片真源 id（空 ⇒ 挂板校验拒绝）
	// GapID —— 缺口 id（GAP-…）。★ 2026-12-12（P3 治本）：任务与缺口账的**结构化**关联，
	//   不靠提交信息里顺手写一句（实测最近 200 提交只有 10% 提到缺口 id ⇒ 文本关联画不出图）。
	GapID string `json:"gap_id,omitempty"`
	// ExpectedFiles —— 提交面 `--deliver` 声明的期望交付件（收口核对：光加一行声明不算干活）
	ExpectedFiles []string  `json:"expected_files,omitempty"`
	DependsOn     []string  `json:"depends_on,omitempty"` // 该片依赖的其它片 id（有环 / 悬空 ⇒ 拒绝入队）
	Owner         string    `json:"owner,omitempty"`      // 片归属者（本轮不参与判定——只随片记录）
	Acceptance    *[]string `json:"acceptance,omitempty"` // 验收判据（**必须显式声明**: nil=没写（拒）；&[]=显式空（允许））
	// ---- B 项 B5（2026-09-18）: 黑板三字段 —— Lead / 分工方案 / 等确认闸（出处与命名口径见 slice_schema.go 头部）----
	Lead         *string       `json:"lead,omitempty"`          // Lead（负责的模型）: 声明了就必须非空白（空白 ⇒ 拒）
	Members      []SliceMember `json:"members,omitempty"`       // 分工方案: 每个成员干什么（非空 ⇒ 必须过「等确认闸」）
	PlanApproved *bool         `json:"plan_approved,omitempty"` // 等确认闸: nil=没写（=未确认 ⇒ 拒）；&false 显式未确认 ⇒ 拒；&true ⇒ 放
	// ============ R7 缺口 GAP-20260929-26: 领取 / 心跳（claim / heartbeat）============
	// 「谁、何时、从队里把这条取走跑」的现读面: 派发（dispatchDecideLocked）即写入。
	// 空 = 尚未被领取（旧件零值 ⇒ 序列化形态不变）。心跳在 runTask 起跑时刷新，
	// 供 ReclaimDeadLetters 判「进程已丢 + 心跳超时」的死信。
	ClaimedAt   *time.Time `json:"claimed_at,omitempty"`   // 领取时刻（派发即写）
	ClaimedBy   string     `json:"claimed_by,omitempty"`   // 领取者（本机主控单槽 ⇒ "local"）
	HeartbeatAt *time.Time `json:"heartbeat_at,omitempty"` // 最近心跳（起跑/存活期刷新）
	// ReservedBy / ReservedAt —— 人/壳领取的记账格（2026-11-10 · task next --claim）。
	// 与上面 Claimed* 的分工：Claimed* 是调度器派发即写（语义＝正在执行），
	// 本对是「我要做、但还没开始」的占位（语义＝已认领）⇒ 两者混用会让审计读不准。
	// ✗ 不改 status（七态是主控状态机，running 另有「不可取消 / 走 terminate」语义）。
	// omitempty ⇒ 旧件零值序列化形态不变。
	ReservedBy string     `json:"reserved_by,omitempty"`
	ReservedAt *time.Time `json:"reserved_at,omitempty"`
	// WaitingSince 进入 waiting_retry 的时刻（30 分钟等待窗的**唯一**计时源）。
	// ★ 不许拿 CompletedAt 顶替: 修后 CompletedAt 只在终态写、回队/挂起即清零，
	//   拿它计时就会「一清零 ⇒ 立刻判超 30 分钟 ⇒ 整批弃件」。旧件无本字段 ⇒ 回退读 CompletedAt（见 sinceWaiting）。
	WaitingSince *time.Time `json:"waiting_since,omitempty"`
	// DeviceDownSince —— 判「设备不可达 ⇒ 挂起等待」的时刻（模式 A：等 10 分钟，不通就换机）。
	//   与 WaitingSince 分开：WaitingSince 是退避起点，这个是"等设备"的专用计时。
	DeviceDownSince *time.Time `json:"device_down_since,omitempty"`
	// ResumedAt —— 人工恢复（resume）时刻。暂停/挂起期间的时间**不算无进展**（模式 B 的宽限）。
	ResumedAt *time.Time `json:"resumed_at,omitempty"`
	// ============ P1 优先权（queue-class / queue-device-affinity）============
	// Class —— 交互档（interactive / cocoon / batch）。空 = cocoon（Q-F：默认 batch 会让老茧
	// 被当成"变慢了"的 bug，中间档才可理解）。★ 运行时**不可自升**：只有 `cocoon open` 能定档
	// （meta.ai_class 冻结），任务侧这一格是**宿主抄下来的**，不是调用方随口给的。
	Class string `json:"class,omitempty"`
	// CocoonID —— 出这个任务的茧（设备粘性的键：同茧粘同一设备，保住 per-device 前缀缓存）。
	// 空 = 不是茧发的（普通任务，不参与粘性；不意味着惩罚）。
	CocoonID string `json:"cocoon_id,omitempty"`

	// StepDriven（按步驱动 · P1 结构层）：这些字段空 = 未启用（零回归）；默认不接线。
	// ★ 全部 omitempty —— 仅当设计稿 §9 落点落位后才由后续片填。
	CheckSnapshot   []string `json:"check_snapshot,omitempty"`   // 每步 check 基线快照（D4：每步比对）
	DegradedSteps   int      `json:"degraded_steps,omitempty"`   // 累计降级步数（末步 degraded ⇒ tail_degraded）
	StopStep        int      `json:"stop_step,omitempty"`        // 未全 done 时停在第 N 步（=0 未停）
	StepSessions    []string `json:"step_sessions,omitempty"`    // 每步执行会话 ID（非进程派发）
	MachineOverride string   `json:"machine_override,omitempty"` // 换机逃生（同机 2 次 schedule 失败）
	// ReportNoEvidence —— 本次收口渲染出「无证据报告（锚点<3）」⇒ 账上不算交付。
	// ★ 2026-12-15 治本·第4条（片8 事故）：渲染说「不算交付」→ waiting_retry；
	//   0.1 秒后 5153「交付件在盘且非空 ⇒ 结账 done」又把它翻成 done（自相矛盾）。
	ReportNoEvidence bool `json:"report_no_evidence,omitempty"`
	TailDegraded     bool `json:"tail_degraded,omitempty"` // 末步 degraded（UI 显式标「未真完成」）
	// Structure —— 评估回合的判定（★ 2026-11-19 Mr2109 定：普通/复合由对话决定）
	Structure string `json:"structure,omitempty"` // simple | composite
	// ForceComposite —— 评估判 simple 但连续零产出 ⇒ 下一轮评估强制给复合步（★ 阶梯第④档）
	ForceComposite bool `json:"-"`
	// StructureRev —— 结构版本（步增删改/升级/细分都 +1）。UI 靠它判断要不要重拉对话树。
	StructureRev int `json:"structure_rev,omitempty"`
	// InterruptedByShutdown —— 本轮是被主控重启掐断的（⇒ 归队，不判失败）
	InterruptedByShutdown bool `json:"-"`

	// Steps —— 复合任务步清单（do/check/done 前缀，语义见 core/cmd/zerg/task_steps.go）
	Steps []TaskStep `json:"steps,omitempty"`
	// PredecessorIDs —— 前置任务 id 清单（GAP-20261120-01）：派发任一前置不是 done
	// ⇒ 整件放回队列不认领（靠判定不靠优先级碰运气）。空 = 无前置，零回归。
	// ★ omitempty：老件无此格，落盘后 JSON 不冒一列（读数面口径一致）。
	PredecessorIDs []string  `json:"predecessor_ids,omitempty"`
	Deliverable    []string  `json:"deliverable,omitempty"` // ★ 4-2 交付物
	Apps           []string  `json:"apps,omitempty"`        // ★ 4-2 交付归属应用 id
	cmd            *exec.Cmd // 运行中的 CA 进程（打断发信号用——非导出）
}

// TaskStep 复合任务的一步（do/check/done 前缀见 core/cmd/zerg/task_steps.go）。
type TaskStep struct {
	// ★ 2026-11-18：形状统一。CLI 侧（task_step_cmd.go）按 n/do/check/done/evidence 读写，
	// 而服务端原先是 kind/text/done —— 两边字段名不同，CLI 写的 n/do/check 在服务端解码时
	// 被当未知字段丢掉、再编码成空 kind/text，于是 `task steps` 显示三步空壳、`task step done --n 1`
	// 报「步号 N=1 不存在」。现在服务端认 n/do/check，并保留 kind/text 兼容老件。
	N         int    `json:"n"`                    // 步号（1 起；老件缺省 0 ⇒ 读入时归一化补号）
	Kind      string `json:"kind,omitempty"`       // 步类型前缀（do/check/done）
	Do        string `json:"do,omitempty"`         // 这一步做什么
	Check     string `json:"check,omitempty"`      // 怎么验（命令原样）
	Text      string `json:"text,omitempty"`       // 兼容老件：老 steps 只有 text
	Done      bool   `json:"done"`                 // 是否已完成
	Evidence  string `json:"evidence,omitempty"`   // 结账证据三格
	Degraded  bool   `json:"degraded,omitempty"`   // 本步是否降级（partial）
	FailCount int    `json:"fail_count,omitempty"` // 累计失败次数（FailKind=exec && !Fatal）
	FailKind  string `json:"fail_kind,omitempty"`  // 失败分类（exec/manual_review/schedule）
	Fatal     bool   `json:"fatal,omitempty"`      // 致命失败 => 直接 manual_review
	// ★ 2026-12-13：标明「这步是人写的」—— 评估（applyPlan）不许覆盖它。
	//   默认壳步是系统生成的，仍允许重写；人给的步/判据必须原样保留。
	Explicit    bool       `json:"explicit,omitempty"`
	HeartbeatAt *time.Time `json:"heartbeat_at,omitempty"` // 步内心跳（最后成功时刻）
	SideEffect  bool       `json:"side_effect,omitempty"`  // 副作用步（幂等，不可重跑）
	// Partial —— 上次撞墙时已产出的正文（★ 2026-11-19 Mr2109 定：接着已完成内容续跑）
	Partial string `json:"partial,omitempty"`
	// Depth —— 细分层级（0=原始步，1=子步，2=孙步；上限 refineMaxDepth）
	Depth       int    `json:"depth,omitempty"`
	ArtifactSHA string `json:"artifact_sha,omitempty"` // 本步产物哈希（D3 基线）
	// ★ 2026-12-16 治本⑥：步级工作树锚点 —— BaseSHA = 本步起点 HEAD（失败回滚基线），
	//   CommitSHA = 本步提交后的 HEAD（成功步成果；续跑时把树回滚到最后一个已完成步的 CommitSHA）。
	BaseSHA   string `json:"base_sha,omitempty"`
	CommitSHA string `json:"commit_sha,omitempty"`
	// Doc 本步交付物是文档/md（不看 git diff）；由 StepPlan.output_kind 继承而来。
	Doc bool `json:"doc,omitempty"`
	// OutputKind 原样保存任务书/评估回合给的性质：code / doc。空 = 未声明，按 do 文本兜底。
	OutputKind string `json:"output_kind,omitempty"`
}

// Label —— 取人读的那一句（新件看 do，老件回落 text）。
func (s TaskStep) Label() string {
	if strings.TrimSpace(s.Do) != "" {
		return s.Do
	}
	return s.Text
}

// normalize —— 老件补步号；调用方在**读入任务后**逐条跑一遍（见 normalizeTaskSteps）。
func (s *TaskStep) normalize(n int) {
	if s.N <= 0 {
		s.N = n
	}
	if strings.TrimSpace(s.Do) == "" {
		s.Do = s.Text
	}
	if strings.TrimSpace(s.Kind) == "" {
		switch n {
		case 1:
			s.Kind = "do"
		case 2:
			s.Kind = "check"
		case 3:
			s.Kind = "done"
		default:
			s.Kind = "do"
		}
	}
}

// ensureDefaultStepsLocked —— 无 steps 的任务补默认三步并**落盘**（D20）。
//
// 返回值 = 调用前是否已有 steps（调用方用它判「首轮是否先拆解」，C4a-2 判据）。
// 为什么不只在内存：`task steps` 读的是盘上账，只在内存补 ⇒ CLI 仍答「没有步清单」，
// 重启后步进度也对不上（实测日志写“系统补默认三步”，命令行却说没有）。
func (s *MasterScheduler) ensureDefaultStepsLocked(task *Task) bool {
	hadSteps := len(task.Steps) > 0
	if !hadSteps {
		task.Steps = defaultStepsFor(task)
		log.Printf("🧩 scheduler: task %s 无 steps ⇒ 系统补默认三步（复合任务兜底）", task.ID)
	}
	normalizeTaskSteps(task)
	if !hadSteps {
		if err := saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting); err != nil {
			log.Printf("⚠️ scheduler: task %s 兜底步落盘失败: %v", task.ID, err)
		} else {
			log.Printf("💾 scheduler: task %s 兜底三步已落盘（%d 步）", task.ID, len(task.Steps))
		}
	}
	return hadSteps
}

// defaultStepsFor —— 无 steps 的任务补默认三步（★ 2026-11-18：写成**真步**）。
//
// 为什么单独成函数：原先两处（提交面 handlers.go / 派发面这里）各自手写三段匿名 struct，
// 且只填 kind/text ⇒ CLI 侧读到 n=0、do 空。现在统一走这里，带 N、do、check 三格，
// 并有 TestDefaultStepsFor 钉住形状（N 连续、do 非空、check 可照抄）。
func defaultStepsFor(task *Task) []TaskStep {
	// 兜底三步不许带列举类恒真判据（zerg task diff/steps/show 无改动也 rc=0）。
	// 第 2 步用任务书第一条验收命令；没有就留空，由产物判定兜住。
	var acc string
	if task.Acceptance != nil {
		for _, c := range *task.Acceptance {
			if strings.TrimSpace(c) != "" {
				acc = strings.TrimSpace(c)
				break
			}
		}
	}
	return []TaskStep{
		{N: 1, Kind: "do", Do: "完成：" + task.Description, Text: "完成：" + task.Description},
		{N: 2, Kind: "check", Do: "验证：按验收判据逐条核对", Check: acc, Text: "验证：按验收判据逐条核对"},
		{N: 3, Kind: "done", Do: "收口：报告 文件:行 + 读数", Text: "收口：报告 文件:行 + 读数"},
	}
}

// normalizeTaskSteps —— 读入后归一化（幂等；✗ 不动 done/evidence）。
func normalizeTaskSteps(t *Task) {
	for i := range t.Steps {
		t.Steps[i].normalize(i + 1)
	}
}

// TaskQueue 优先级队列（container/heap）
type TaskQueue []*Task

func (q TaskQueue) Len() int { return len(q) }
func (q TaskQueue) Less(i, j int) bool {
	// 高优先先出；同 priority 按**入队先后**（FIFO）——旧实现只比 Priority，
	// 同档件的相对顺序由堆的内部结构决定（等价于随机），而这正是"同档 starvation"
	// 与"读数不可复现"的来源之一。★ 这里只放**与时间无关**的比较式，
	// 因为 Less 必须给出稳定全序（heap.Remove 依赖它）；带 now 的老化在 prioqueue.Pick 里算。
	if q[i].Priority != q[j].Priority {
		return q[i].Priority > q[j].Priority
	}
	if !q[i].CreatedAt.Equal(q[j].CreatedAt) {
		if q[i].CreatedAt.IsZero() != q[j].CreatedAt.IsZero() {
			return q[i].CreatedAt.IsZero() // 零值=无从判定 ⇒ 当最老，老件不吃亏
		}
		return q[i].CreatedAt.Before(q[j].CreatedAt)
	}
	return q[i].ID < q[j].ID
}
func (q TaskQueue) Swap(i, j int)       { q[i], q[j] = q[j], q[i] }
func (q *TaskQueue) Push(x interface{}) { *q = append(*q, x.(*Task)) }
func (q *TaskQueue) Pop() interface{} {
	old := *q
	n := len(old)
	item := old[n-1]
	*q = old[:n-1]
	return item
}

// MasterScheduler 主控总调度器
type MasterScheduler struct {
	mu             tracedMutex      // 带持锁人账本（traced_mutex.go）；签名同 sync.Mutex，调用点零改动
	queue          TaskQueue        // 优先级队列（外部高——内部低）
	running        map[string]*Task // 运行中任务
	history        map[string]*Task // v2.5.5 虫族UI: 已完成/失败任务历史（UI 列表显示——不丢）
	waiting        map[string]*Task // v2.5.6 故障自愈: 环境故障挂起任务（waiting_retry——机器恢复自动重派）
	maxConcurrent  int              // 最大并发（**有效值** —— paused 时为 0；见 applySchedLocked）
	configuredMax  int              // 用户设定的并发上限（持久化真源 —— pause 不改它）
	dispatchPaused bool             // 暂停派活（一等开关 · 持久化 —— 与 maxConcurrent=0 等价但记住原值）
	onceRemaining  int              // `sched once --count` 剩余条数（0=未设 · 持久化）
	// onceOnly —— `sched once --only a,b,c` 的本批名单：非名单任务一律不派（空=不限）
	onceOnly map[string]bool
	// MoveToTopOnce —— `task move --to top` 一次性内存标记（GAP-20261118-01）：
	//   让 prioPickLocked 本轮把对应件高于一切优先级/时间排序先取；认领离队即删除、
	//   回归常规排序。只活一次，与 Task 自带优先级互不干扰，也不落盘。
	moveToTopOnce  map[string]bool
	agentCmd       string                     // CA 启动命令（zerg-agent 路径）
	agentEnv       []string                   // CA 环境变量（网关地址/token）
	fleetCfgSource func() *config.FleetConfig // 设备模型锁（v0.5）：任务执行机 = 注册表 ∩ 名册 ∩ 锁；nil ⇒ 静态表
	taskDirForCall string                     // v2.5.6: 当前 zerg 流程任务目录（write_file 工具写文件用）
	pingMu         sync.Mutex                 // v2.5.6 故障自愈: 模型探活缓存锁
	// GAP-20261205-05：常驻协程此前**没有停止口**，测试 t.Cleanup 先恢复全局 tasksFile，
	// 协程仍按旧路径写盘 ⇒ TempDir 非空 ⇒ os.RemoveAll 失败 ⇒ 随机红。
	stopCh    chan struct{}         // Close() 关闭 ⇒ 两个 ticker 循环退出
	closeOnce sync.Once             // Close 幂等
	bgWg      sync.WaitGroup        // 常驻协程 join（Close 里等）
	pingCache map[string]pingResult // v2.5.6 模型探活结果缓存（10s——排队任务不重复 ping）
	store     StoreReader           // v2.5.6 ping 三级漏斗: 快照读取（第1级——快照优先——0ms）
	started   bool                  // 2026-09-13 并发修复: 是否已显式 Start（构造期不执行任务——防重复启动后台循环）
	// ============ P1 优先权（queue-class / queue-aging / queue-device-affinity）============
	picker   *prioqueue.Picker // class 三档 + 老化 30s + 保留位 4 的决策器（判据全在 prioqueue 包）
	sticky   prioqueue.Sticky  // 茧 id → 设备（设备粘性；单设备时为空表，零开销）
	deviceID string            // 本队列服务的设备 id（ZERG_SCHED_DEVICE）；空 = 单设备 ⇒ 粘性不生效
	// queue-aging / queue-reserve 的进程级旋钮（启动时解析一次；运行期不再读 env，
	// 否则同一个进程里两次派发可能用的是两套数）。
	// ★ 2026-11-26（25-06）：持久化路径**随实例快照**——后台 goroutine 只写自己这份，
	// 不再读包级 tasksFile（否则测试夹具改全局时，别的用例遗留的 runTask 会把真实任务写进夹具文件）。
	persistPath string
	queueKnobs  prioqueue.QueueKnobs
	sliceCapN   int // 同 slice 最多同时在跑几件（0 = 不限）；超出的留在队列（不前插）
	// bridge 链路桥（v2.5.10 接线）: 只判可达性，**不碰任务态** ——
	// 离线不产生 failed、不重派（见 internal/bridge/reconcile.go 的四类对齐）。
	// nil ⇒ 未接线（sweepBridge 空转，零开销）。
	bridge *bridge.Bridge
	// v2.5.5 T3: 对话库（建会话用）——启动时经 SetChatStore 注入；nil ⇒ 惰性 OpenChatStore。
	chatStore *chat.ChatStore
	// judgeLedger —— 判据账（P0·J1 根依赖）：write 侧只调度器持有唯一实例；CLI/HTTP 只读。
	// nil ⇒ 未装配（RecordVerdict 不生效）。只写侧（MasterScheduler 持有唯一实例）；CLI/HTTP 经 ReadVerdicts 只读。
	JudgeLedger *JudgeLedger

	// v2.5.x T6a: 会话并发控制 —— 零值按 2 处理（见 chatSlotFree）。
	chatInflight      int
	chatMaxConcurrent int
	// chatRunner —— 会话执行体（T3g）：非 nil 时 runChatTask 走它（带消息落库），
	// nil 时回落 chatInfer 直连路径。签名与 ChatHandlers.RunTurnCore 一致。
	chatMachineTurn int // 双机轮转计数
	// ★ 2026-11-19（Mr2109 定：双机双路本意）：机器占用账 taskID → 钉的机器。
	// 病：只按轮次 %N 轮转、不查占用 ⇒ 并发 2 时两路可能撞同一台**单槽引擎**
	// （实测 …781000 被钉到已被占的 Mr2109，会话 0 条消息白等 30 分钟）。
	// 治：挑机时先找**空闲**的那台；全忙才退化为最闲的一台。
	machineMu         sync.Mutex
	chatTaskMachineOf map[string]machineLease
	// C4a-2：第五格回带「首轮是否已写盘」（FirstRoundWroteFile），供「先拆解再动手」闸判断。
	chatRunner func(ctx context.Context, sessionID, model, prompt string) (string, bool, string, bool, error)
	// v2.5.x T3e: 推理端（对话执行体的 Infer）。main 装配时经 SetChatInfer 注入一次；nil ⇒ runChatTask 直接置 failed。
	chatInfer loopcore.Infer
}

// StoreReader 快照读取接口（注入——解耦——测试可 mock）
// 第1级快照优先: 机器 healthy + 已加载目标模型 → 直接通过（不发请求）
type StoreReader interface {
	// MachineSnapshot 查机器快照（nil=无快照）
	MachineSnapshot(machine string) *FleetSnapshotLite
}

// FleetSnapshotLite 快照精简视图（ping 判定用——不依赖 store 包）
type FleetSnapshotLite struct {
	Healthy bool
	Model   string // 当前加载模型（文件名形式或逻辑名）
	Models  []string
}

// NewMasterScheduler 创建主控总调度器
// v2.5.6: store 参数可选（nil=无快照读取——ping 退化两级：响应头探测+完整推理）
func NewMasterScheduler(agentCmd string, maxConcurrent int, store ...StoreReader) *MasterScheduler {
	s := &MasterScheduler{
		queue:         TaskQueue{},
		running:       make(map[string]*Task),
		history:       make(map[string]*Task), // v2.5.5 虫族UI: 任务历史
		waiting:       make(map[string]*Task), // v2.5.6 故障自愈: 环境故障挂起任务
		maxConcurrent: maxConcurrent,
		configuredMax: maxConcurrent,
		agentCmd:      agentCmd,
		picker:        prioqueue.New(prioqueue.DefaultConfig()),
		sticky:        prioqueue.Sticky{},
		// ★ 判据账必须装配，否则 ZERG_JUDGE=on 时闸块整段被跳过（nil ⇒ 不阻断），
		// 灰度就会「看着开着、实际一条判决都不写」—— 实测 2026-11-20 首轮灰度即此。
		JudgeLedger: newJudgeLedger(""),
		stopCh:      make(chan struct{}),
	}
	if len(store) > 0 {
		s.store = store[0]
	}
	// queue-aging / queue-reserve：两枚 env 旋钮，缺省 30 s / 4，**0 = 关**。
	// 非法值不静默改数：回落缺省并逐条打进日志（否则运维以为关掉了，其实还开着）。
	s.queueKnobs = prioqueue.ParseQueueKnobs(os.Getenv)
	s.persistPath = tasksWritePath() // 构造期快照：此后本实例的落盘只认这一条路径
	s.picker = prioqueue.New(s.queueKnobs.Config())
	s.sliceCapN = s.queueKnobs.ReserveN
	for _, w := range s.queueKnobs.Warnings {
		log.Printf("⚠️ [prioqueue] %s", w)
	}
	log.Printf("🧮 scheduler: %s", s.queueKnobs.String())
	// P1 优先权：设备 id 由 env 给（多硬件部署才有意义）；单设备缺省为空 ⇒ 粘性恒不生效。
	s.deviceID = strings.TrimSpace(os.Getenv("ZERG_SCHED_DEVICE"))
	// 配置不变量自检：老化封顶+粘性加分 < 最小档差（判据①的算术地基）。
	// 这里只**播报**不打闸——闸在 prioqueue 的单测里（改坏数值会红）。
	if err := s.picker.Config().Check(); err != nil {
		log.Printf("⚠️ [prioqueue] 配置不变量不成立：%v", err)
	}
	heap.Init(&s.queue)
	// v2.5.5 P1-5 补: 恢复历史任务（重启后保留——UI 显示所有任务）
	// 2026-09-13 并发修复: 构造期只恢复状态（history/queue/waiting）——不派发、不启动后台 goroutine。
	// 之前构造期就 dispatchLocked 排队任务（tasks_persist.go）并 startRecoveryLoop → 实例在返回给调用方
	// 之前已有 goroutine 在改自己的 queue/running/history（无所有权交接、无停止手段），调用方把返回值
	// 当作“刚构造好的静止对象”访问这些字段即为数据竞争。何时开始执行改由调用方显式 Start() 决定。
	s.loadPersistedHistory()
	// ★ 2026-11-21：加载完**立刻去重**。
	//   入队侧已经改成 pushQueueLocked（同 id 先摘旧行），但历史文件里已经攒下的重复副本
	//   不会被"下一次入队"顺手清掉 —— 实测重启后仍是 160 行 / 56 个 id，槽位与 queued 计数照旧失真。
	//   加载去重保留**状态最靠后**的那份（终态 > 在跑 > 暂停 > 排队），并把 notes 合并。
	s.dedupeQueueLocked()
	return s
}

// dedupeQueueLocked —— 队列按 id 去重（加载期与需要时调用；调用方持 s.mu 或在构造期单线程）。
func (s *MasterScheduler) dedupeQueueLocked() {
	if len(s.queue) < 2 {
		return
	}
	rank := func(st string) int {
		switch st {
		case StatusDone:
			return 9
		case StatusCancelled:
			return 8
		case StatusFailed:
			return 7
		case StatusManualReview:
			return 6
		case StatusRunning:
			return 5
		case StatusPaused:
			return 4
		case StatusWaitingRetry:
			return 3
		case StatusRetry:
			return 2
		}
		return 1
	}
	best := make(map[string]*Task, len(s.queue))
	order := make([]string, 0, len(s.queue))
	for _, x := range s.queue {
		if x == nil || x.ID == "" {
			continue
		}
		cur, seen := best[x.ID]
		if !seen {
			best[x.ID] = x
			order = append(order, x.ID)
			continue
		}
		// 合并 notes（两份都可能有系统追加的说明）
		merged := append([]string(nil), cur.Notes...)
		for _, n := range x.Notes {
			dup := false
			for _, e := range merged {
				if e == n {
					dup = true
					break
				}
			}
			if !dup {
				merged = append(merged, n)
			}
		}
		if rank(x.Status) > rank(cur.Status) {
			x.Notes = merged
			best[x.ID] = x
		} else {
			cur.Notes = merged
		}
	}
	if len(order) == len(s.queue) {
		return
	}
	dropped := len(s.queue) - len(order)
	s.queue = s.queue[:0]
	for _, id := range order {
		s.queue = append(s.queue, best[id])
	}
	heap.Init(&s.queue)
	log.Printf("🧹 scheduler: 队列去重 —— 丢掉 %d 行重复副本，现 %d 条", dropped, len(s.queue))
}

// Start 显式启动调度器（所有权交接——调用方装配完成后调用一次）
// 2026-09-13 并发修复: 构造期不再执行任务/起后台循环，改由本方法一次性接手:
//  1. 派发恢复出来的排队任务（重启续跑——之前是构造期自动做）
//  2. 启动故障自愈恢复循环（周期扫 waiting_retry——机器恢复自动重派）
//
// 幂等: 重复调用只生效一次（防恢复循环重复起 goroutine）。
func (s *MasterScheduler) Start() {
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return
	}
	s.started = true
	// R7 GAP-20260927-210 ②: 载入持久化的并发上限/暂停位（首跑无件 ⇒ 保持构造参数给的默认）。
	s.loadSchedConfigLocked()
	// 启动清幽灵：上个实例遗留的 running 必然已死（本机进程不跨重启）
	// ⇒ 全部收回队列重派，否则它会白占 maxConcurrent 槽位约 10 分钟（等心跳超时）。
	if len(s.running) > 0 {
		n := 0
		for id, t := range s.running {
			delete(s.running, id)
			// ★ 治本⑥补充：硬中断回收时先把「第一个未完成步」的半成品按 BaseSHA 回滚（防脏树污染续跑）
			rollbackInterruptedStep(t)
			t.applyStatus(StatusQueued, time.Now())
			t.Attempt = 0
			s.pushQueueLocked(t)
			n++
		}
		log.Printf("🧹 scheduler: start — 回收幽灵 running %d 条（上个实例遗留）", n)
		if err := saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting); err != nil {
			log.Printf("⚠️ scheduler: start — 回收幽灵 running 后持久化失败: %v", err)
		}
	}
	go s.mu.watch("sched.mu")
	// 启动即对账：盘上有任务目录、账上却没有 ⇒ 收回队列（Mr2109：任务不能消失）。
	// ★ Start() 顶部已 Lock（非重入），这里**再加锁就是自锁死** —— 实测整机 API 起不来。
	if n := s.reconcileTaskDirsLocked(); n > 0 {
		log.Printf("🩹 scheduler: 启动对账收回 %d 条丢件", n)
		_ = saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting)
	}
	// ★ 对话-卫生-2516：启动清空壳会话（零消息且创建超过 6h）——
	// `chat new` 一建就落库，列表会被空壳灌满（实测曾 195/249）。异步做，不占启动锁。
	go func() {
		st, err := chat.OpenChatStore()
		if err != nil || st == nil {
			return
		}
		if n, perr := st.PruneEmptySessions(6 * 3600); perr == nil && n > 0 {
			log.Printf("🧹 scheduler: 启动清空壳会话 %d 个（零消息 · 超过 6h）", n)
		}
	}()
	restored := s.queue.Len()
	s.dispatchLocked()
	// ★ 2026-11-16：运行期守护 —— 任务 goroutine 无声死掉时槽位不释放（实测卡 2.5 小时、队列不动）。
	// 每 60s 扫一遍 running：心跳超过 6 分钟没更新的 ⇒ 判定已死，按 waiting_retry 收回重派。
	s.bgWg.Add(1)
	go func() {
		defer s.bgWg.Done()
		tk := time.NewTicker(60 * time.Second)
		defer tk.Stop()
		tick := 0
		for {
			select {
			case <-s.stopCh:
				return
			case <-tk.C:
			}
			s.reclaimStaleRunning()
			// ★ 停滞提示（2026-12-13）：非终态卡超时/重派≥3 ⇒ 发一条（每条只发一次）。
			if n := s.emitStallNoticesOnce(time.Now()); n > 0 {
				log.Printf("📮 scheduler: 任务停滞提示 %d 条（已入 outbox）", n)
			}
			// 每 5 分钟对账一次（盘面↔账面）——兜住任何未知路径的丢件。
			tick++
			if tick%5 == 0 {
				s.mu.Lock()
				if n := s.reconcileTaskDirsLocked(); n > 0 {
					log.Printf("🩹 scheduler: 周期对账收回 %d 条丢件", n)
					_ = saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting)
					s.dispatchLocked()
				}
				s.mu.Unlock()
			}
		}
	}()
	s.mu.Unlock()
	if restored > 0 {
		log.Printf("▶️ scheduler: start — resuming %d restored queued task(s)", restored)
	}
	s.startRecoveryLoop()
	s.startAutoLoop()
}

// Close 停掉常驻协程并等在途循环退出（治本 GAP-20261205-05）。
// 调用方：测试 t.Cleanup（`t.Cleanup(s.Close)`）—— 有了它，清理先停协程再删目录，
// 才不会出现"协程拿旧路径继续写盘 ⇒ TempDir 非空"的随机红。
// 幂等：重复调用不 panic（closeOnce），也不重复等。
func (s *MasterScheduler) Close() {
	if s == nil || s.stopCh == nil {
		return
	}
	s.closeOnce.Do(func() { close(s.stopCh) })
	s.bgWg.Wait()
}

// startRecoveryLoop 启动恢复调度器（v2.5.6 故障自愈——Mr2109 2026-08-28）
// 周期性扫描 waiting 任务——双条件判定（熔断冷却过 + 机器 healthy）——满足回队列重派
// 先例: main.go 本机心跳 goroutine（30s ticker）——同模式
func (s *MasterScheduler) startRecoveryLoop() {
	s.bgWg.Add(1)
	go func() {
		defer s.bgWg.Done()
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-s.stopCh:
				return
			case <-ticker.C:
			}
			// v2.5.10 接线: 链路 sweep 复用本循环（30s 与判定窗口同量级）—— ✗ 不新造 ticker。
			// 只判链路: Sweep 不返回任务、sweepBridge 也不碰任何任务态（离线 ≠ failed）。
			s.sweepBridge()
			s.recoverWaitingLocked()
			// ★ 缺口③（2026-12-14）：paused 的「设备不可达挂起」件在设备真可达时自动回队。
			s.healPausedDeviceDownLocked()
			// R7 GAP-20260929-26 ③: 死信回收 —— 先给存活进程刷心跳，再收「进程已丢 + 心跳超时」的件。
			s.heartbeatSweep()
			s.ReclaimDeadLetters()
		}
	}()
}

// AttachBridge 注入链路桥（main 装配时调一次；nil ⇒ sweepBridge 空转）。
// 为什么不在构造期传: NewMasterScheduler 的签名被大量测试/调用方使用 —— 加参数会逼全仓改;
// 且 bridge 与调度器**同寿命不同职责**，用显式接线把「谁拥有它」写清楚。
func (s *MasterScheduler) AttachBridge(b *bridge.Bridge) {
	s.mu.Lock()
	s.bridge = b
	s.mu.Unlock()
}

// SetChatStore 注入对话库（main 装配时调一次；nil 时 runChatTask 走惰性 OpenChatStore）。
// 与 bridge 同模式：显式接线把「谁拥有它」写清楚，避免构造期强开库（开库有 DDL）。
func (s *MasterScheduler) SetChatStore(store *chat.ChatStore) {
	s.mu.Lock()
	s.chatStore = store
	s.mu.Unlock()
}

// SetChatMaxConcurrent 设对话任务并发上限（0 ⇒ 保持原零值语义=2）。
// 2026-12-06（Mr2109）：四台设备要 4 路循环，而 chatSlotFree 的零值默认 2 会把并发硬砍到 2。
func (s *MasterScheduler) SetChatMaxConcurrent(n int) {
	s.mu.Lock()
	s.chatMaxConcurrent = n
	s.mu.Unlock()
}

// SetFleetConfig 注入 fleet 配置源（main 装配时调一次；nil ⇒ 任务执行机退回静态 chatTaskMachines）。
// 传函数而不是值：配置热换件后调度器读到的是最新表，不用重启。
func (s *MasterScheduler) SetFleetConfig(src func() *config.FleetConfig) {
	s.mu.Lock()
	s.fleetCfgSource = src
	s.mu.Unlock()
}

// SetChatInfer 注入推理端（main 装配时调一次；nil ⇒ runChatTask 直接置 failed）。
// SetChatRunner 注入会话执行体（main 装配时调一次）。
func (s *MasterScheduler) SetChatRunner(fn func(ctx context.Context, sessionID, model, prompt string) (string, bool, string, bool, error)) {
	s.mu.Lock()
	s.chatRunner = fn
	s.mu.Unlock()
}

func (s *MasterScheduler) SetChatInfer(inf loopcore.Infer) {
	s.mu.Lock()
	s.chatInfer = inf
	s.mu.Unlock()
}

// sweepBridge 判一轮链路离线（返回迁移事件；主要供测试消抖，生产只由 30s 循环调）。
//
// ★ 边界（硬线）: 本函数**只读链路** —— 不调 applyStatus、不碰 queue/running/waiting。
// 「心跳超时 ⇒ 任务仍 queued」正是靠这条边界成立的（离线不是失败）。
func (s *MasterScheduler) sweepBridge() []bridge.Event {
	s.mu.Lock()
	b := s.bridge
	s.mu.Unlock()
	if b == nil {
		return nil
	}
	events := b.Sweep()
	for _, ev := range events {
		log.Printf("🔌 scheduler: bridge link %s → %s（静默 %s）—— 只改链路，任务态一字不动",
			ev.Machine, ev.Kind, ev.Silent.Round(time.Second))
	}
	return events
}

// recoverWaitingLocked 扫描 waiting 任务——恢复条件满足则回队列重派
// 调用方无需持锁（内部自己加锁）
// v2.5.6 修复（Mr2109 2026-08-28）: ping 网络请求移出锁外——之前持锁调 pingModel
// （最坏 30s/任务）→ 恢复扫描时整个调度器卡死——先快照任务列表——释放锁——再逐个 ping
func (s *MasterScheduler) recoverWaitingLocked() {
	// 快照等待列表（锁内只做快照——不做网络调用）
	s.mu.Lock()
	if len(s.waiting) == 0 {
		s.mu.Unlock()
		return
	}
	now := time.Now()
	var expired []*Task    // 超上限——降级 failed
	var candidates []*Task // 待 ping 探测
	for _, task := range s.waiting {
		if now.Sub(sinceWaiting(task, now)) > maxWaitRetry {
			expired = append(expired, task)
		} else {
			candidates = append(candidates, task)
		}
	}
	s.mu.Unlock()

	// 锁外 ping 探测（网络请求——不阻塞调度器）
	var recovered []*Task
	for _, task := range candidates {
		// 恢复条件①: 网关可用（ping 通=模型可推理——环境恢复）
		if ok, _ := s.pingModel(task.Model); ok {
			recovered = append(recovered, task)
		}
	}

	// 回锁——处理结果（★ 快照是锁外拍的：只处理「此刻仍在等待分区」的件，见本函数注释）
	s.mu.Lock()
	s.applyWaitingRecoveryLocked(expired, recovered)
	s.mu.Unlock()
}

// applyWaitingRecoveryLocked 恢复循环第二阶段（调用方持锁）: 处理锁外 ping 得到的快照结果。
//
// ★ 2026-10-22 GAP-20261022-02: `expired`/`recovered` 是**锁外** ping 期间拍的快照，而
// ping 会阻塞数秒——这期间用户完全可能对该件下 cancel（撤销面现已收 waiting_retry）。
// 照旧无条件处理会出两种坏结局:
//   - recovered 一侧: 对已撤件 applyStatus(queued) + heap.Push ⇒ **已撤件复活回队列**
//     并被重新派发（正是「取消后又在队」这一族）；
//   - expired 一侧: 把 cancelled 覆写成 failed ⇒ 丢掉「退场」语义（T-05「绝不覆写终态」）。
//
// 故两个循环都只处理「此刻仍在 s.waiting」的件；不在 = 快照过期 ⇒ 无动作（不覆写、不回队）。
func (s *MasterScheduler) applyWaitingRecoveryLocked(expired, recovered []*Task) {
	for _, task := range expired {
		if _, stillWaiting := s.waiting[task.ID]; !stillWaiting {
			continue // 快照过期: 期间已被撤销/结案/摘出 —— 不得覆写其终态
		}
		task.applyStatus(StatusFailed, time.Now())
		task.FailReason = "环境故障持续超过 30 分钟——自动放弃（需人工介入）: " + task.FailReason
		delete(s.waiting, task.ID)
		s.history[task.ID] = task
		log.Printf("❌ scheduler: task %s environment-failure timeout — abandoned (>30min, manual intervention needed)", task.ID)
	}
	for _, task := range recovered {
		if _, stillWaiting := s.waiting[task.ID]; !stillWaiting {
			continue // 快照过期: 期间已被撤销 —— 不得回队（回队 = 复活并重新派发）
		}
		delete(s.waiting, task.ID)
		task.applyStatus(StatusQueued, time.Now())
		s.pushQueueLocked(task)
		log.Printf("♻️ scheduler: task %s environment recovered — re-queued (awaiting re-dispatch)", task.ID)
	}
	// 有恢复——持久化 + 派发
	if len(s.queue) > 0 {
		if err := saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting); err != nil {
			log.Printf("⚠️ 任务落盘失败: %v\n", err)
		}
		s.dispatchLocked()
	}
}

// maxWaitRetry 环境故障最大等待时间（30 分钟——超限降级 failed）
const maxWaitRetry = 30 * time.Minute

// isBackendExit — 2026-09-09(诊断 R3): agent exit 3 = ReasonModelError(模型/后端类失败)
// 与代码注释约定一致: -json 模式退出码语义(模型失败 exit 3 → 主控 err → 自动重跑)
func isBackendExit(err error) bool {
	if err == nil {
		return false
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode() == 3
	}
	return false
}

// Submit 提交任务（外部/内部都走这——优先级排队）
func (s *MasterScheduler) Submit(task *Task) {
	s.mu.Lock()
	// ---- B 项③ 挂板校验（2026-09-18）: **只对声明了片字段的任务生效** ----
	// 未声明片字段（= 现有全部任务）⇒ 闸函数第一行返回 nil ⇒ 下面的路径与改动前逐字节一致（零回归）。
	// 拒绝时**不入队**；且**不在锁内做落盘 I/O**（观测事件在解锁后打——与 recoverWaitingLocked 同规）。
	if serr := validateSliceMountLocked(task, s.sliceBoardLocked()); serr != nil {
		s.mu.Unlock()
		emitSliceMount(task, serr)
		return // 拒绝入队: 缺 slice_id / 缺 acceptance 声明 / lead 空白 / 分工方案缺项 / 等确认闸未过 / depends_on 环 / 悬空依赖
	}
	// 是不是片（过了闸 ⇒ 声明了且 slice_id 非空）——决定发不发那条放行观测事件
	isSlice := task != nil && task.SliceID != ""
	// v2.5.5 虫族UI: 任务创建时间（UI 显示执行时长用——之前是零值）
	if task.CreatedAt.IsZero() {
		task.CreatedAt = time.Now()
	}
	// GAP-20261201-01：updated_at 镜像 DB InsertTask 落库口径（updated_at = created_at）——
	//   任务入队即有「末次修改时间」，永不出现 0001-01-01 零值（恢复件 / 旧件统一回落 created_at）。
	if task.UpdatedAt.IsZero() {
		task.UpdatedAt = task.CreatedAt
	}
	// v2.5.5 打断/恢复: 外部任务提交——打断内部任务（内部让路——外部立即执行）
	// 内部任务挂起（SIGUSR1 存 checkpoint 退出）→ 重新入队（外部完恢复续接）
	if task.Priority >= PriorityExternal {
		s.pauseInternalsLocked()
	}
	s.pushQueueLocked(task)
	log.Printf("🔄 scheduler: task %s queued (%s — priority %d)", task.ID, task.Type, task.Priority)
	// v2.5.5 持久化完整版: 任务提交即落盘（queued 任务重启恢复——不再丢——2026-08-20）
	if err := saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history); err != nil {
		log.Printf("⚠️ 任务落盘失败: %v\n", err)
	}
	s.dispatchLocked()
	s.mu.Unlock()
	// ---- B 项③ 观测: 片放行入队（**锁外**——落盘 I/O 不进锁；非片任务零事件、零开销）----
	if isSlice {
		emitSliceMount(task, nil)
	}
}

// SubmitSlice 挂板提交（片专用入口；返回**可行动错误**——非 HTTP 调用方用它）。
//
// 与 Submit 的关系: 两者**共用同一道闸**（validateSliceMountLocked），判定只有一处实现。
// 本方法把同一判定提前到「调用方看得见」的位置（拿到 *SliceValidationError，而不是「静默没入队」），
// 供 HTTP 侧回 400 + 机器可判错误码；Submit 内那道闸仍是最后防线（兜住其它入队调用方）。
//
// 未声明片字段的任务 ⇒ 与直接调 Submit 等价（SubmitSlice 对它们不加任何判定）。
func (s *MasterScheduler) SubmitSlice(task *Task) error {
	s.mu.Lock()
	serr := validateSliceMountLocked(task, s.sliceBoardLocked())
	s.mu.Unlock()
	if serr != nil {
		emitSliceMount(task, serr) // 拒绝放行 —— 每次挂板尝试恰好一条事件
		return serr
	}
	// GAP-20261205-12：悬空依赖在提交时就拒收（否则它在运行期会永久阻塞、且无人知道为什么）。
	s.mu.Lock()
	bad := s.danglingDepsLocked(task)
	s.mu.Unlock()
	if len(bad) > 0 {
		return fmt.Errorf("悬空依赖：%s（既不是任务 id 也不是片号 ⇒ 该任务会永久卡在『前置未就绪』）",
			strings.Join(bad, " · "))
	}
	s.Submit(task) // 放行（放行事件由 Submit 打——同一次尝试只有一条）
	return nil
}

// validateSliceMountLocked 挂板闸（**调用方持锁**；唯一实现点，Submit / SubmitSlice 都走它）。
// 未声明片字段 ⇒ 第一行就返回 nil（不进任何图计算、不落任何事件）——这就是「现有任务零回归」的机制。
func validateSliceMountLocked(task *Task, board SliceBoard) *SliceValidationError {
	in := SliceInputFromTask(task)
	if !in.Declared() {
		return nil
	}
	return ValidateSliceMount(in, board)
}

// sliceBoardLocked 挂板视图（**调用方持锁**）: 板上已挂片的 slice_id → depends_on。
// 组成 = queue + running + waiting + history 四处里声明过 slice_id 的片。
// 为什么含 history: 本轮只判「依赖的片是否**存在**」与「依赖图是否**无环**」，
// 不判完成度（完成度属状态机——本轮 ✗ 不实现）。去掉 history 会让「依赖的片已跑完」变成悬空误拒。
func (s *MasterScheduler) sliceBoardLocked() SliceBoard {
	board := make(SliceBoard)
	add := func(t *Task) {
		if t != nil && t.SliceID != "" {
			board[t.SliceID] = append([]string(nil), t.DependsOn...)
		}
	}
	for _, t := range s.queue {
		add(t)
	}
	for _, t := range s.running {
		add(t)
	}
	for _, t := range s.waiting {
		add(t)
	}
	for _, t := range s.history {
		add(t)
	}
	return board
}

// SliceBoard 挂板视图（外部只读查询——持锁取副本，调用方可安全遍历）。
func (s *MasterScheduler) SliceBoard() SliceBoard {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sliceBoardLocked()
}

// pauseInternalsLocked 打断所有运行中的内部任务（外部任务优先——Mr2109原理）
// 调用方必须持有 s.mu——内部任务发 SIGUSR1（CA 存 checkpoint 退出）——重新入队（外部完恢复）
func (s *MasterScheduler) pauseInternalsLocked() {
	for id, task := range s.running {
		if task.Priority < PriorityExternal {
			// 内部任务被外部打断——标记暂停 + 发信号（CA 收信号存 checkpoint 退出）
			log.Printf("⏸️ scheduler: internal task %s suspended (external tasks first — forced SIGKILL — 2026-08-22 single-slot double-run fix)", id)
			if task.cmd != nil && task.cmd.Process != nil {
				// v2.5.5 修复（2026-08-22 Mr2109发现——单槽双跑）: SIGUSR1 优雅暂停 CA 可能不响应——
				// 旧进程还占槽+新任务又派发=两个同时跑——改 SIGKILL 强制（旧进程立即死——单槽保住）
				_ = task.cmd.Process.Kill()
			}
			// 挂起任务重新入队（外部完——恢复时重派——重新执行）
			task.applyStatus(StatusQueued, time.Now())
			s.pushQueueLocked(task)
			delete(s.running, id)
		}
	}
}

// dispatchDecideProbe 测试探针（nil = 生产零开销）: dispatchDecideLocked 每次**进入**时触发。
// 供 T-04/F-2「save 失败 ⇒ dispatch 未被调用」的成对读数直接观测派发决策函数是否被进入（禁放宽断言）。
var dispatchDecideProbe func()

// saveTasksForCancel 测试缝（默认 = 真原子写 saveTasksLocked）: CancelTask 的**唯一持久点**经它落盘，
// 供 T-04/F-2 注入 save 失败（mock saveTasksLocked 返 error）。生产路径等价于直接调 saveTasksLocked。
var saveTasksForCancel = saveTasksLocked

// dispatchLocked 派发循环（队列非空 + 并发未满 → 派发）。
// 调用方必须持有 s.mu。
// 2026-10-03 GAP-20261003-04 刀1（设计 §11.4 六步）: 拆成「锁内纯内存决策 + 锁外真拉起」两半——
// spawn 是慢 IO，必须在锁外（CERT LCK09-J: 持锁不做阻塞 IO）。
func (s *MasterScheduler) dispatchLocked() {
	pending := s.dispatchDecideLocked()
	// ★ 2026-11-16：派发后**立即落盘**。原来只在结账时存，进程一重启，
	// 已领走但没结账的任务盘上就没有了（实测丢 9 条的直接原因之一）。
	if len(pending) > 0 {
		if err := saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting); err != nil {
			log.Printf("🚨 scheduler: 派发后落盘失败（重启会丢件）: %v", err)
		}
	}
	for _, task := range pending {
		s.bgWg.Add(1)
		go func() { defer s.bgWg.Done(); s.runTask(task) }()
	}
}

// dispatchDecideLocked 派发的**纯内存决策**（调用方持锁）: 弹出可派发任务 → 标 running →
// 记入 running 容器 → 返回待拉起清单。**不 spawn**（§11.4 步骤⑤: 只占位）。
// 已 cancelled 的件（若因任何路径余留在 queue）跳过不派发（旧有防线，保留——2026-09-04）。
// taskNeedsHumanDecision —— 任务书里是否显式要求「人拍板」。
//
// 口径：只看 description（任务书的正文），命中闭集里的词就算。**不做模糊推断**：
// 写「须人拍 / 需人拍板 / 待拍 / 等人拍」才拦；普通「拍」字（如「拍板后开工」写在备注里）不算。
// 为什么在派发口拦而不是在 submit 口拦：submit 时人可能还没写清（任务书后补），
// 而派发是「机器真动手」那一刻，是最后也最可靠的一道。
func taskNeedsHumanDecision(t *Task) bool {
	if t == nil {
		return false
	}
	if t.Status == StatusManualReview {
		return false // 已在待审态，别重复搬
	}
	d := t.Description
	for _, kw := range []string{"须人拍", "需人拍板", "等人拍", "待拍板", "待拍。"} {
		if strings.Contains(d, kw) {
			return true
		}
	}
	return false
}

func (s *MasterScheduler) dispatchDecideLocked() []*Task {
	if dispatchDecideProbe != nil {
		dispatchDecideProbe()
	}
	// ★ 片3 接线：刷新排队任务 aging（每满 10 分钟升一档 · 封顶 P1）
	s.refreshAgingLocked(time.Now())
	// ★ 片3 接线：分级让路 —— 按策略表给在跑任务置 YieldRequested
	s.applyPreemptPolicyLocked()
	// ★ 2026-12-13（实测致命）：孤岛上限原来 `return nil` —— **整轮一件都不派**。
	//   于是队列里剩余件一旦变老（>600s），系统就永久停止派发：**任何积压都变成死锁**
	//   （实测 13:53 重启后 5 件排队 25 分钟零派发，真实任务全卡住）。
	//   改成**只告警 + 限流**：真正的闸是 F-2 速率闸（6/h · 8/h · 4/30min），孤岛上限退回"提示"。
	//   清孤岛仍要人判（可能是长任务而非真孤岛），所以只提示不自动清。
	if n := s.islandCountLocked(time.Now()); n >= IslandLimit {
		log.Printf("🛑 scheduler: 孤岛已达上限 %d/%d（排队最久 > %ds）⇒ 本轮照派，但仅按速率闸限流（清孤岛需人工）",
			n, IslandLimit, islandWaitWarnSec)
	}
	var pending []*Task
	// ★ 守恒账（2026-11-16）：弹出数必须 = 派发数 + 放回数 + 入账移除数。
	// 不相等 ⇒ 有件在派发路径上凭空消失（就是实测丢 9 条的形态），立刻报警。
	popped, pushedBack, removed := 0, 0, 0
	// ★ 2026-11-21 事故修复：前置未就绪的件**本轮先扣下**，等本轮挑完再放回。
	//   原来这里 `heap.Push + continue` ⇒ prioPickLocked 每次又把同一件挑出来（它的评分仍是最高），
	//   于是死循环：实测一条等 240h 的 cocoon 件把「前置未就绪」刷了 **109,683 行**，
	//   调度循环不放锁、8580 起不来，主控整个不可用。
	//   扣下再放回 ⇒ 同轮不会再被挑中，其它件能派；循环结束原样还回队列（不丢件）。
	deferred := make([]*Task, 0, 4)
	now := time.Now()
	for len(s.queue) > 0 && len(s.running) < s.maxConcurrent {
		task, reason := s.prioPickLocked(now)
		if task == nil {
			// ★ 缺口（2026-11-20 实测）：挑不动时原来直接 break、零日志 ⇒
			//   「队列满、槽位空、任务不动」在日志里完全无声。回一声，点名原因。
			if reason != "" {
				log.Printf("⏸️ scheduler: 本轮挑不出任务（%s）· 队列 %d · 在跑 %d/%d",
					reason, len(s.queue), len(s.running), s.maxConcurrent)
			}
			break
		}
		popped++
		// ★ 2026-12-13（实测：terminate 报成功，任务却仍留在 queued 并被再次派发）：
		//   派发前的最后一道闸 —— 账上已标 UserTerminated 的件，**无论它怎么回到队列都不再派**，
		//   直接入 history 留痕。terminate 里的「摘队」是尽力而为，这里是兜底。
		if task.UserTerminated {
			s.history[task.ID] = task
			removed++
			log.Printf("🧹 scheduler: task %s 已终止（UserTerminated）⇒ 从队列摘除，不再派发", task.ID)
			continue
		}
		if task.Status == StatusCancelled {
			// ★ 2026-11-16：取消件**必须入账**（history），不许弹出即丢 ——
			// 原来这里裸 continue，件从队列消失且 history 无记录 = 无痕丢件。
			s.history[task.ID] = task
			removed++
			continue
		}
		// 名单过滤已在 restrictQueueToOnceOnlyLocked 里完成；这里只做兜底断言。
		if len(s.onceOnly) > 0 && !s.onceOnly[task.ID] {
			s.pushQueueLocked(task)
			break
		}
		// v2.5.x T6b: 会话槽位闸门——选到会话任务但槽位满 ⇒ **放回队列**再退。
		// ★ 2026-11-16 实测事故：原来这里 `continue`，而 prioPickLocked 已经把件**弹出**了，
		// 于是「槽位满」= 静默丢件：队列 67→61、history 一条没增、done 不动（丢 9 条，无痕）。
		// 现在放回并 break（槽位已满，本轮再挑也是白挑）。
		if !s.chatTaskAdmissible(task) {
			s.pushQueueLocked(task)
			pushedBack++
			log.Printf("⏳ scheduler: task %s 会话槽位已满 ⇒ 放回队列（不丢件）", task.ID)
			break
		}
		// ★ 须人拍 / 待拍（缺口 `GAP-20261118-xx`）：任务书里显式要求人拍板的件**不许自动派发**。
		//   实测 `task-1790623992465285000` 自述「须人拍」，系统照常派发并自动判 done，
		//   结论还是「前提不成立」——等于把人签的活当机器活干掉了。
		//   命中 ⇒ 置 manual_review（有出口：`task review <id> --accept|--reject --note`），
		//   移出 queue、入 history（守恒账的 removed 一格），且**不派发**。
		if taskNeedsHumanDecision(task) {
			task.applyStatus(StatusManualReview, now)
			task.FailReason = "须人拍：任务书标注需人拍板 ⇒ 不自动派发，已置 manual_review（出口 task review --accept|--reject）"
			s.history[task.ID] = task
			removed++
			log.Printf("✋ scheduler: task %s 标注须人拍 ⇒ 不派发，置 manual_review", task.ID)
			continue
		}
		// P1 优先权：把这次派发记入容量账（保留位的两本债靠它）。
		// 前置未就绪（依赖未 done）⇒ 放回队列，本轮不认领（靠判定不靠优先级碰运气）。
		if s.depsBlocked(task) {
			// 扣下，本轮不再参与挑选（见函数开头 deferred 的注释：continue+Push 会死循环）
			deferred = append(deferred, task)
			pushedBack++
			if bad := s.danglingDepsLocked(task); len(bad) > 0 {
				log.Printf("⚠ scheduler: task %s 的依赖是**悬空**的（%s）—— 既非任务 id 也非片号，该任务会永久扣下", task.ID, strings.Join(bad, " · "))
			} else {
				log.Printf("⏳ scheduler: task %s 前置未就绪（依赖未 done）⇒ 本轮扣下，挑完再放回", task.ID)
			}
			continue
		}
		cls := prioqueue.ClassOrDefault(task.Class)
		cls = prioqueue.ClassOrDefault(task.Class)
		s.picker.NoteDispatched(cls, 0)
		if reason != prioqueue.ReasonScore {
			// 保留位放行要留痕：不然"为什么它先走了"只能靠猜。
			// ★ 三个份额 + 三本债都印：只印 low/batch 时，"cocoon 那本账不存在"在看板上是隐形的
			//   ——复核就是靠这处盲区漏掉了"batch 把 cocoon 挤到 0 件"（400 轮实测）。
			low, cocoon, batch := s.picker.Shares3()
			dLow, dCocoon, dBatch := s.picker.Debts3()
			log.Printf("⏳ scheduler: task %s 走保留位放行（reason=%s · class=%s · 份额 low=%.2f cocoon=%.2f batch=%.2f · 债 low=%v cocoon=%v batch=%v · %s）",
				task.ID, reason, cls, low, cocoon, batch, dLow, dCocoon, dBatch, s.picker.CapLine())
		}
		// 设备粘性回写：粘性键 = 茧 id（同茧后续任务优先落回同一设备）。
		if s.deviceID != "" && task.CocoonID != "" {
			s.sticky.Bind(task.CocoonID, s.deviceID, now)
		}
		// v2.5.x T6b: 对话任务占一个会话槽位（计数与 chatSlotFree 同用 s.mu）。
		if task.SessionID != "" {
			s.chatInflight++
		}
		// ★ 件锁闸（治本 §15.2）：要碰的件被别的在跑任务占着 ⇒ 本轮不派，原样放回队列。
		//   不判失败、不降级 —— 只是**排队**，等持有者收口（日志写明等哪一件、谁持有）。
		if holder, f := s.fileLockConflictLocked(task); f != "" {
			log.Printf("🔒 scheduler: task %s 本轮不派 —— 等件锁 %s（持有者 %s）", task.ID, f, holder)
			deferred = append(deferred, task)
			pushedBack++
			continue
		}
		// ★ 2026-12-14（Mr2109 拍）：**拆掉 F-2 派发速率闸**。现在按**设备**派单（空闲设备用它
		//   自己驻留的模型），不再有「一单换一次模型 ⇒ 反复冷启」的顾虑 ⇒ 速率闸完全无用，
		//   且今天两次把 4 路并发位空着不派（重试也吃额度）。派发约束只留：并发位（maxConcurrent）+ 件锁。
		task.Status = StatusRunning
		// R7 GAP-20260929-26 ①: 领取面 —— 派发即盖「谁/何时取走 + 心跳起算」。
		claimAt := now
		task.ClaimedAt = &claimAt
		task.ClaimedBy = "local"
		task.HeartbeatAt = &claimAt
		s.running[task.ID] = task
		log.Printf("🔄 scheduler: dispatching task %s (%s)", task.ID, task.Description)
		pending = append(pending, task)
	}
	if popped != len(pending)+pushedBack+removed {
		log.Printf("🚨 scheduler: 派发守恒破缺 —— 弹 %d ≠ 派 %d + 放回 %d + 入账移除 %d（有件凭空消失，必须修）",
			popped, len(pending), pushedBack, removed)
	}
	// 前置未就绪的件原样还回队列（守恒账：弹出 = 派发 + 放回 + 入账移除）
	for _, t := range deferred {
		s.pushQueueLocked(t)
	}
	return pending
}

// prioPickLocked —— 从队列里挑下一件（**调用方持锁**）。返回 (任务, 决策原因)。
//
// 为什么不再用 heap.Pop：class/老化/保留位都不是"静态键"（老化随 now 变，保留位随账变），
// 塞进 Less 就会让堆的不变量随时间失效。这里保留堆做**容器**（push/remove 仍是 O(log n)），
// 每次派发按当前时刻把队列投影成候选清单交给 prioqueue.Pick 决策，再 heap.Remove 拿走它。
//
// 复杂度：O(n) 选 + O(log n) 删。队列规模是几十到几百（不是百万级），这个代价换
// 「判据可单测、读数可复现」是划算的；真要上万件再换成调度树。
// onceOnlyAllGoneLocked —— 名单里的 id 是否**全部已结案**（调用方持 s.mu）。
//
// ★ 2026-11-21 事故修复：原实现只查 s.queue。而名单里的件被派出去之后就进了 s.running、
//
//	不在队列里了 ⇒ 两条任务一被领，「全部不在队列」立刻为真 ⇒ 名单被自动清空
//	⇒ 调度器开始自由派发**名单外**的任务。实测：`sched once 2 <A> <B>` 之后跑起来的是
//	A + 一个从没点名过的 C，正是「手动指定却跑了别的」的根因。
//
// 正确口径：只有**结案**（done / cancelled / failed / manual_review）才算 gone；
// 还在 queue / running / waiting / history 里挂着非终态的，都算「本批还活着」。
func (s *MasterScheduler) onceOnlyAllGoneLocked() bool {
	if len(s.onceOnly) == 0 {
		return false
	}
	alive := func(id string) bool {
		for _, t := range s.queue {
			if t.ID == id {
				return true
			}
		}
		if _, ok := s.running[id]; ok {
			return true
		}
		if _, ok := s.waiting[id]; ok {
			return true
		}
		if t, ok := s.history[id]; ok {
			switch t.Status {
			case StatusDone, StatusCancelled, StatusFailed, StatusManualReview:
				return false // 真结案
			}
			return true // 搬进 history 但非终态（paused 等）⇒ 还算本批
		}
		return false // 哪里都找不到 ⇒ 真没了
	}
	for id := range s.onceOnly {
		if alive(id) {
			return false
		}
	}
	return true
}

func (s *MasterScheduler) prioPickLocked(now time.Time) (*Task, string) {
	if len(s.queue) == 0 {
		return nil, ""
	}
	if s.picker == nil {
		// 兜底（手工构造的 MasterScheduler）：退回旧口径，绝不让派发停摆。
		return heap.Pop(&s.queue).(*Task), prioqueue.ReasonScore
	}
	// 同 slice 保留位：先把在跑件数按片算出来，再把超限的片**整批挡在本轮候选之外**。
	// ★ 挡的是"进候选"，不是"改状态"：被挡的件原地留在队列里（Status 一字不动），
	//   等该片有件跑完再自然参与竞争 —— 不前插、也不丢件。
	busy := make(map[string]int, len(s.running))
	for _, t := range s.running {
		if t.SliceID != "" {
			busy[t.SliceID]++
		}
	}
	items := make([]prioqueue.Item, len(s.queue))
	idxOf := make([]int, len(s.queue))
	for i, t := range s.queue { // ★ 下标经 idxOf 回指：筛掉几件也不会串位
		items[i] = prioqueue.Item{
			Key:      t.ID,
			Class:    prioqueue.ClassOrDefault(t.Class),
			Enqueued: t.CreatedAt,
			Sticky:   t.CocoonID,
			Slice:    t.SliceID,
			Priority: int(t.Priority),
		}
		idxOf[i] = i
	}
	keep, blocked := prioqueue.EligibleBySlice(items, busy, s.sliceCapN)
	// ★ 名单模式：只在**候选集合**里剔除名单外的件（不弹堆、不丢件、不卡整轮）。
	// 原实现"挑到非名单件就 break"会让顶部非名单件把整轮派发卡死（实测 7 条名单任务一条都起不来）。
	if len(s.onceOnly) > 0 {
		filtered := keep[:0]
		for _, idx := range keep {
			if s.onceOnly[s.queue[idx].ID] {
				filtered = append(filtered, idx)
			}
		}
		if len(filtered) == 0 {
			// ★ D19：名单成员**一条都不在队列** ⇒ 这张名单已失效。
			// 实测代价：13:17 停到 19:00，队列 165 条静默不动、日志零输出（原因还被写成 score）。
			if s.onceOnlyAllGoneLocked() {
				log.Printf("🧹 scheduler: once 名单 %d 条全部已不在队列 ⇒ 自动清空（否则派发永久空转）", len(s.onceOnly))
				s.onceOnly = nil
				if err := s.saveSchedConfigLocked(); err != nil {
					log.Printf("⚠️ 调度器配置落盘失败: %v", err)
				}
				// 名单已清 ⇒ 本轮按「无名单」继续挑（下面直接落到打分选择）
			} else {
				return nil, prioqueue.ReasonOnceOnlyEmpty
			}
		} else {
			keep = filtered
		}
	}
	// ★ R2b：退避闸门 —— 未到退避时刻的 retry 件这轮不选（留队列、不改状态）。
	if len(keep) > 0 {
		due := make([]int, 0, len(keep))
		skipped := 0
		for _, idx := range keep {
			t := s.queue[idx]
			// ★ 2026-12-13（模式 A）：设备不可达的件**等满 10 分钟**才换机，期间不派；
			//   原来是 1 分钟就重派 ⇒ 设备还没回来就换机，白丢同模型上下文。
			if t.DeviceDownSince != nil {
				if time.Since(*t.DeviceDownSince) < 10*time.Minute {
					skipped++
					continue
				}
				t.DeviceDownSince = nil
				t.WaitingSince = nil
				log.Printf("🔁 scheduler: task %s 设备等待满 10 分钟仍未回 ⇒ 换机重派（保留步键/Partial/交接单）", t.ID)
			}
			if t.Status == StatusRetry && t.WaitingSince != nil {
				d := time.Minute // attempt=1 ⇒ 1 分钟
				if t.Attempt == 2 {
					d = 5 * time.Minute // attempt=2 ⇒ 5 分钟
				} else if t.Attempt > 1 {
					d = 15 * time.Minute // 其余 ⇒ 15 分钟
				}
				if time.Since(*t.WaitingSince) < d {
					skipped++
					continue
				}
			}
			due = append(due, idx)
		}
		keep = due
		if skipped > 0 {
			log.Printf("🧮 scheduler: 退避闸门挡下 %d 件未到退避时刻的 retry 件（本轮不选）", skipped)
		}
	}
	if len(keep) == 0 {
		// 全被片上限挡住 ⇒ 本轮不派（**不是错误**：等跑完自然松开；件状态不动）。
		log.Printf("🧮 scheduler: 本轮无可派件 —— %d 件同 slice 已满上限 N=%d（排队不前插）", blocked, s.sliceCapN)
		return nil, ""
	}
	// ★ GAP-20261118-01: `--to top` 一次性内存标记（moveToTopOnce）。本轮把标记件
	//   高于一切优先级/时间排序先取；认领离队即删除标记、回归常规排序，只生效一次。
	//   标记存于 MasterScheduler 内存态、json:"-" 不落盘，不碰四张表。
	if len(s.moveToTopOnce) > 0 {
		filtered := make([]int, 0, len(keep))
		for _, idx := range keep {
			if s.moveToTopOnce[s.queue[idx].ID] {
				filtered = append(filtered, idx)
			}
		}
		if len(filtered) > 0 {
			log.Printf("⏫ scheduler: `--to top` 一次性标记命中 %d 件，本轮优先取", len(filtered))
			keep = filtered
		}
		s.moveToTopOnce = nil
	}
	cands := make([]prioqueue.Item, len(keep))
	for k, i := range keep {
		cands[k] = items[i]
	}
	d, ok := s.picker.Decide(cands, s.deviceID, now, s.sticky)
	if !ok {
		return nil, ""
	}
	// 解释面：一条日志说清"为何这个先跑"（三项分 + 排名 + 被片上限挡下几件）。
	// ★ 与决策同一趟算出（d 就是 Pick 返回的那个 Decision），✗ 不另算一遍。
	log.Printf("🧮 scheduler: %s · 候选 %d 件（同 slice 上限 N=%d 挡下 %d 件）",
		d.Explain(), len(keep), s.sliceCapN, blocked)
	task := s.queue[idxOf[keep[d.Index]]]
	heap.Remove(&s.queue, idxOf[keep[d.Index]])
	return task, d.Reason
}

// chatSlotFree 报告是否还有空闲会话槽位（调用方须持 s.mu）。
// v2.5.x T6a: 只加字段与判定，✗ 不改 prioPickLocked 选任务逻辑。
// 并发上限默认 2：chatMaxConcurrent 为 0（零值）时按 2 处理。
func (s *MasterScheduler) chatSlotFree() bool {
	maxConc := s.chatMaxConcurrent
	if maxConc == 0 {
		maxConc = 2
	}
	return s.chatInflight < maxConc
}

// depsBlocked 报告任务前置依赖是否未就绪（调用方持锁）。
//
// ★ GAP-20261205-12（2026-12-05 实测）：`task submit --depends-on <片>` 的官方口径是**片号**
// （提交侧按片表 taskSubmitBoard / 调度侧 sliceBoardLocked 校验），而本函数原先只按任务 id
// 逐字比对 ⇒ 片号永远匹配不到任务 id ⇒ 依赖永远判「未就绪」，件被永久扣下（实证：
// task-1795020760894866000 依赖片 chat-empty-clean-v2，该片任务早已 done，仍被扣）。
// 口径：先按任务 id 解（命中即用任务现态）；未命中再按片号解（片内任一任务 done ⇒ 该片完成）；
// 两者都解不到 ⇒ 悬空依赖，照旧阻塞。片内只有 cancelled/queued/running 而无 done ⇒ 仍阻塞。
func (s *MasterScheduler) depsBlocked(t *Task) bool {
	if len(t.DependsOn) == 0 {
		return false
	}
	statusOfTask := func(id string) string {
		for _, x := range s.queue {
			if x.ID == id {
				return x.Status
			}
		}
		for _, m := range []map[string]*Task{s.running, s.waiting, s.history} {
			if x, ok := m[id]; ok {
				return x.Status
			}
		}
		return ""
	}
	// statusOfSlice —— 片号解：返回该片内是否有 done（found=片在账上）。
	statusOfSlice := func(slice string) (done bool, found bool) {
		visit := func(x *Task) {
			if x == nil || x.SliceID != slice {
				return
			}
			found = true
			if x.Status == StatusDone {
				done = true
			}
		}
		for _, x := range s.queue {
			visit(x)
		}
		for _, m := range []map[string]*Task{s.running, s.waiting, s.history} {
			for _, x := range m {
				visit(x)
			}
		}
		return done, found
	}
	for _, dep := range t.DependsOn {
		if st := statusOfTask(dep); st != "" {
			if st != StatusDone {
				return true
			}
			continue
		}
		if done, found := statusOfSlice(dep); found {
			if !done {
				return true
			}
			continue
		}
		return true // 悬空依赖（既非任务 id 也非片号）
	}
	return false
}

// danglingDepsLocked —— 列出「既不是任务 id、也不是账上片号」的依赖（调用方持锁）。
//
// GAP-20261205-12（2026-12-08）：`depsBlocked` 遇到这种依赖直接 `return true`（永久阻塞、无告警），
// 实测队列会就此卡死而人只能翻代码。这里只做**只读判定**：不改返回语义、不加字段、不拍阈值。
func (s *MasterScheduler) danglingDepsLocked(t *Task) []string {
	if len(t.DependsOn) == 0 {
		return nil
	}
	knownTask := func(id string) bool {
		for _, x := range s.queue {
			if x.ID == id {
				return true
			}
		}
		for _, m := range []map[string]*Task{s.running, s.waiting, s.history} {
			if _, ok := m[id]; ok {
				return true
			}
		}
		return false
	}
	knownSlice := func(slice string) bool {
		for _, x := range s.queue {
			if x.SliceID == slice {
				return true
			}
		}
		for _, m := range []map[string]*Task{s.running, s.waiting, s.history} {
			for _, x := range m {
				if x.SliceID == slice {
					return true
				}
			}
		}
		return false
	}
	var bad []string
	for _, dep := range t.DependsOn {
		if !knownTask(dep) && !knownSlice(dep) {
			bad = append(bad, dep)
		}
	}
	return bad
}

// chatTaskAdmissible 报告某条任务这一轮能否被派发（会话任务还要有槽位）。
func (s *MasterScheduler) chatTaskAdmissible(t *Task) bool {
	if t.SessionID == "" {
		return true
	}
	return s.chatSlotFree()
}

// decrementChatInflightLocked 回收一个会话槽位计数（runChatTask 的 defer 调它）。
// ★ 与 runChatTask 同一锁：调用方须已持 s.mu。
func (s *MasterScheduler) decrementChatInflightLocked() {
	s.chatInflight--
	if s.chatInflight < 0 {
		s.chatInflight = 0
	}
}

// PriorityShares —— 优先权读数（低档占全部容量的份额 / batch 占低档池的份额）。
// 给 status/排查面用：份额掉到 1/N 以下说明保留位正在持续放行（可能负载形态就是那样）。
func (s *MasterScheduler) PriorityShares() (low, batch float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.picker == nil {
		return 0, 0
	}
	return s.picker.Shares()
}

// PriorityShares3 —— 三档份额读数（low / cocoon / batch）。
//
// ★ 为什么要多一列：只有两列时 "cocoon 0 件" 在读数面上完全不可见（复核实测：
// batch 每派一件把两本债同步打满，cocoon 400 轮一件未派，而 shares 仍显示健康）。
func (s *MasterScheduler) PriorityShares3() (low, cocoon, batch float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.picker == nil {
		return 0, 0, 0
	}
	low, batch = s.picker.Shares()
	return low, s.picker.ShareCocoon(), batch
}

// PriorityDebtCaps —— 正债上限 + 累计截断量 + 最近一次截断记录（读数面）。
//
// ★ 为什么要露出"截断"：上限生效时债被剪掉，账面上债务会突然变小。只看 Debts3 的人
// 会以为"欠账消失了"；真正发生的是"历史透支被剪掉"。这一处是那句"债没被静默丢"的外部证据。
func (s *MasterScheduler) PriorityDebtCaps() (capLow, capCocoon, capBatch, clipLow, clipCocoon, clipBatch time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.picker == nil {
		return 0, 0, 0, 0, 0, 0
	}
	capLow, capCocoon, capBatch = s.picker.DebtCaps3()
	clipLow, clipCocoon, clipBatch = s.picker.Truncated()
	return
}

// caLogEnv — 派发 CA 任务时注入的日志根 env（v2.5.5 P1-2 修复: 日志写固定位置防 worktree merge 后丢失）。
//
// 2026-09-18 硬编码治理批 D: 原先直接写死字面量 "ZERG_LOG_DIR=/tmp/zerg-ca-logs"，
// 与「读取侧」口径不一致——handlers.findTaskLogDir 走 statepath.CAEventLogRoot()
// （覆盖顺序 ZERG_CA_LOG_DIR → <ZERG_TMP_DIR|/tmp>/zerg-ca-logs）。
// 于是设了 ZERG_CA_LOG_DIR（publish/docs/CONFIGURATION 记载的官方开关）时:
// 读在新根、写还在旧根 ⇒ CA 日志（UI 轮次/耗时/取证）读不到。
// 改由 statepath.CAEventLogRoot() 派生 ⇒ 写读同源；默认值仍等价（tmpBase 默认字面 "/tmp"）。
// 变量名必须仍是 ZERG_LOG_DIR: CA 子进程（core/cmd/zerg-agent/main.go）只认这个字面量，
// 不认 ZERG_CA_LOG_DIR，改错一侧等于丢日志（生产链路——不得改）。
func caLogEnv() string { return "ZERG_LOG_DIR=" + statepath.CAEventLogRoot() }

// runTask 执行任务（spawn zerg-agent——CA 子调度接管执行）
// v2.5.5 打断/恢复: 记录 cmd 进程——PauseRunning 可发信号打断（SIGUSR1——CA 存 checkpoint 退出）
// v2.5.5 T2 worktree: 内部任务用 git worktree 隔离开发（独立目录——merge 回 main——任务 git 底座）
// v2.5.6 新流程: task.Flow=="zerg" → 程序定量驱动（状态机——内部调模型——不 spawn CA）
func (s *MasterScheduler) runTask(task *Task) {
	// R7 GAP-20260929-26 ①: 领到即刷心跳（claim/heartbeat 现读面）。
	s.touchHeartbeat(task.ID)
	// v2.5.6 新流程（程序定量驱动 Agent——不 spawn CA——状态机驱动）
	if task.Flow == "zerg" {
		s.runZergFlow(task)
		return
	}
	// Mr2109 2026-11-16 定：任务体 = 虫族对话 ⇒ **一律**走对话执行器（不再按 session_id 是否为空分流）。
	// 无 session_id 时 runChatTask 自己建会话；进程分支只留给 Flow=="zerg"（上文已拦）。
	// 回退开关：ZERG_TASK_EXEC=process ⇒ 退回老的进程分支（出问题时的逃生门）。
	if os.Getenv("ZERG_TASK_EXEC") != "process" {
		s.runChatTask(task)
		return
	}
	// 2026-11-20：建树判据改为「任务声明了 scope_paths（非 nil 且非空）」——不看 Type=="internal"。
	// 只读类任务（scope_paths 为 nil）不建树，行为与今日一致。
	worktreeDir := ""
	if shouldBuildWorktree(task) {
		// Workdir 由派发方强制指向仓根（worktreeRepoRoot）：请求方填的 Workdir 只当提示，
		// 绝不当树根；task.Workdir 的其它用途（报告/产物路径，见下）仍读原值，勿动。
		repoDir := worktreeRepoRoot()
		if repoDir != "" {
			// v2.5.5 修复（2026-08-24）: 分支名去重——任务 ID 已含 task- 前缀——不再加
			branch := worktreeBranchFor(task.ID)
			wt, err := createWorktree(repoDir, branch)
			if err != nil {
				// D9/D16（Mr2109 定）：建树失败 ⇒ 标 failed 收口，**不删分支、不重建、不回落主干**。
				// 旧逻辑「强删同名分支重试一次」实测真的触发过（探针5：分支已存在 ⇒ 强删重建），
				// 而上游 worktrunk 明确记着这类回滚删过用户自己的分支——不该存在。
				s.failOnWorktreeBuildLocked(task, filepath.Join(repoDir, "zerg-wt", branch), err)
				return
			}
			worktreeDir = wt
			_ = recordTreeBuild(worktreeDir, task.ID, branch, task.ScopePaths, true)
			log.Printf("🌿 scheduler: task %s worktree created: %s", task.ID, wt)
		} else {
			// 派发方无仓根可用（ZERG_REPO 未设且 cwd 非 git 仓）：记日志，用原 workdir 继续
			log.Printf("⚠️ scheduler: task %s has scope_paths but no repo root for worktree; continuing in original dir", task.ID)
		}
	}

	// v2.5.5 任务目录唯一化（2026-08-20 设计——Mr2109）: 任务目录 /tmp/zerg-tasks/<任务ID>/
	// 任务所有产出（代码/临时脚本/报告/日志）集中此目录——隔离+归档
	// 注: 不用 /var（Mac 普通用户无权限）——用 /tmp/zerg-tasks（可写——与 zerg-* 约定一致）
	taskDir := filepath.Join(statepath.TaskRoot(), sanitizeID(task.ID))
	if err := os.MkdirAll(taskDir, 0o755); err != nil {
		log.Printf("⚠️ scheduler: task %s directory create failed: %v", task.ID, err)
	}
	os.MkdirAll(filepath.Join(taskDir, "work"), 0o755)
	os.MkdirAll(filepath.Join(taskDir, "logs"), 0o755)
	// 审计文件（任务元数据）
	audit := map[string]interface{}{
		"task_id":  task.ID,
		"type":     task.Type,
		"model":    task.Model,
		"priority": task.Priority,
		"created":  task.CreatedAt,
		"desc":     task.Description,
	}
	if ab, err := json.Marshal(audit); err == nil {
		os.WriteFile(filepath.Join(taskDir, "audit.jsonl"), append(ab, '\n'), 0o644)
	}
	log.Printf("📁 scheduler: task %s directory created: %s", task.ID, taskDir)

	// 构建 CA 命令: zerg-agent -model <模型> -task "<描述>" -workdir <工作区>
	// v2.5.5 修复（2026-08-21 Mr2109发现——735000 假成功）: 必须带 -json——jsonOut 模式退出码语义生效
	// 模型失败（ReasonModelError）退出码 3 → 主控 err → 自动重跑（不带 -json 时 CLI 分支退出 0——假成功）
	args := []string{"-json"}
	if task.Model != "" {
		args = append(args, "-model", task.Model)
	}
	// v2.5.5 任务目录唯一化（2026-08-20 设计——Mr2109）: workdir 指向任务目录/work
	// CA 在任务目录干活——报告/产物写任务目录内——天然隔离（不共享覆盖——治报告错位）
	workdir := filepath.Join(taskDir, "work")
	// 兼容: 任务需要原 workdir（内部任务 worktree 已建——用 worktree）
	if worktreeDir != "" {
		workdir = worktreeDir // worktree 隔离（git 任务）
	}
	if workdir != "" {
		args = append(args, "-workdir", workdir)
	}
	// v2.5.5 任务目录唯一化（2026-08-20 设计）: 任务描述附加报告路径提示（CA 写任务目录——不写共享）
	// 任务目录 = /tmp/zerg-tasks/<任务ID>/——报告写此目录（隔离——防覆盖）
	reportHint := fmt.Sprintf("\n\n【报告要求（硬性）】: 报告写到任务目录: %s/internal-task-report.md（绝对路径——用 write 工具写这个路径——不要写共享路径 /tmp/internal-task-report.md——这是硬性要求——不写=任务失败）", taskDir)
	taskDesc := task.Description + reportHint
	args = append(args, "-task", taskDesc)

	// 子任务结晶模式: ZERG_SUBTASK=1 → CA 带 -subtask flag（设计-子任务结晶模式-20260905 S5——修: 必须在 exec.Command 前 append）
	if os.Getenv("ZERG_SUBTASK") == "1" {
		args = append(args, "-subtask")
	}
	// ★ P0-12（2026-11-21）：执行体必须挂**可取消上下文** ——
	//   否则 terminate / 超时只能靠事后 SIGKILL 一个 pid，杀不掉它派生的子进程，
	//   也拦不住「已决定终止但 exc 已完成、正在写盘」的窗口。
	//   CommandContext 在 ctx 取消时由 os/exec 自动 Kill（含子进程组）。
	procCtx, procCancel := context.WithCancel(context.Background())
	taskProcCancel.Store(task.ID, procCancel)
	defer func() {
		procCancel()
		taskProcCancel.Delete(task.ID)
	}()
	cmd := exec.CommandContext(procCtx, s.agentCmd, args...)
	// 记下「可取消」这件事本身，供 TerminateTask 与事件面取证
	log.Printf("🧷 scheduler: task %s 执行体已挂可取消上下文（pid 待起）", task.ID)
	// v2.5.5 P1-2 修复: 日志写固定位置（默认 /tmp/zerg-ca-logs/）——防 worktree merge 后日志丢失
	// 默认写 workdir/.zerg/logs（worktree 内）——merge 删 worktree——跟踪数据断
	baseEnv := s.agentEnv
	if len(baseEnv) == 0 {
		// Q-186（Mr2109 2026-12-06 拍）：不再整份继承宿主环境——ZERG_* 只放路径类白名单，
		// 其余（ROUTE_PINS/SUBTASK/TASK_DIR/SESSION*/PIN*）一律丢，防子代理被宿主态带跑。
		baseEnv = filterAgentEnv(os.Environ())
	}
	// Hermes 协议转正（2026-09-08——C3 实测: 原生 tools 字段畸形 arguments→空参数归零——
	// 外部 CA 任务一律 Hermes 化(XML 模板工具——不带 tools 字段)——Mr2109确认——与内核转正同线）
	baseEnv = append(baseEnv, "ZERG_HERMES_TOOLS=1")
	if os.Getenv("ZERG_SUBTASK") != "1" {
		log.Printf("ℹ️ scheduler: ZERG_SUBTASK=%q (not 1 — task %s skips crystallization mode — Hermes-style is default on)", os.Getenv("ZERG_SUBTASK"), task.ID)
	}
	// 2026-09-05 对照验证: ZERG_LOOPCORE 显式转发给 CA（core 进程 env 或 s.agentEnv 任一配置即生效）
	if os.Getenv("ZERG_LOOPCORE") != "" {
		baseEnv = append(baseEnv, "ZERG_LOOPCORE="+os.Getenv("ZERG_LOOPCORE"))
	}
	// S6: 任务级 env 透传（rework 续作断点数据）
	baseEnv = append(baseEnv, task.ExtraEnv...)
	// 2026-09-18 硬编码治理批 D: 原写死 "ZERG_LOG_DIR=/tmp/zerg-ca-logs" → 走 statepath.CAEventLogRoot()
	cmd.Env = append(baseEnv, caLogEnv())
	// v2.5.5 任务目录唯一化（2026-08-20 设计）: 注入任务目录——CA 写报告到任务目录（不共享）
	cmd.Env = append(cmd.Env, "ZERG_TASK_DIR="+taskDir)

	// 记录进程（打断用）
	s.mu.Lock()
	task.cmd = cmd
	s.mu.Unlock()

	out, err := cmd.CombinedOutput()
	s.mu.Lock()
	defer s.mu.Unlock()
	task.cmd = nil
	delete(s.running, task.ID)
	// 2026-10-21 任务状态机修（CompletedAt 污染 / 双份写）:
	//   原实现此处**无条件** `task.CompletedAt = time.Now()` 且**无条件** `s.history[task.ID] = task`，
	//   且都在「成功/失败分支之前」⇒ ① 失败回队（queued）与挂起（waiting_retry）带着完成时间落盘；
	//   ② 同一件同时躺在 history 与 queue，落盘两份同 ID（存量 252 原始条 / 175 去重）。
	//   现在: 完成时间与 history 都只属于**真终态**（各分支走 applyStatus；入档见下方 IsTerminal 守卫）。
	//   历史上限抽成 trimHistoryLocked()，只在该件确认为终态后调用。
	now := time.Now() // 本次收尾的唯一时间源（各分支不再各取一次 time.Now）

	// 资源信任度（2026-08-21 Mr2109）: 任务完成→模型使用计数（成功）/失败→故障计数
	if task.Model != "" {
		if err != nil {
			resourceTrust.FaultResource("models", task.Model)
		} else {
			resourceTrust.UseResource("models", task.Model)
		}
	}

	if err != nil {
		// 退码三档判定（Mr2109）: 0 → 正常结账；3 = exitPartial（只跑子集且子集全绿）→ 不判失败、不增 retry_count、待续；其它 → 现有失败路径
		// exitPartial 定义见 core/cmd/zerg/main.go:39（main 包，本包引用字面 3）
		var partialErr *exec.ExitError
		if !errors.As(err, &partialErr) || partialErr.ExitCode() != 3 {
			task.applyStatus(StatusFailed, now)
			log.Printf("🔄 scheduler: task %s failed: %v\n%s", task.ID, err, tail(string(out), 500))
			task.RetryCount++
		} else {
			// exitPartial（exit 3）：只跑子集且子集全绿 —— 不判失败、不增 retry_count、待续
			task.applyStatus(StatusWaitingRetry, now)
			task.FailReason = "partial run (only ran subset, subset all green) — waiting for continuation (retry_count untouched)"
			s.waiting[task.ID] = task
			if err := saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting); err != nil {
				log.Printf("⚠️ 任务落盘失败: %v\n", err)
			}
			log.Printf("⏳ scheduler: task %s partial(exit 3) ⇒ 待续，retry_count 不增", task.ID)
			s.dispatchLocked()
			return
		}
		// 2026-09-09(诊断 R3): 模型/后端类失败(exit 3=ReasonModelError——熔断/超时/实例挂死)
		// 进 waiting_retry(环境恢复自动重派 30s 扫描)——不秒级热重试烧次数——治"卡 queued/秒 failed"连锁
		if isBackendExit(err) && task.RetryCount <= 3 {
			task.applyStatus(StatusWaitingRetry, now)
			task.FailReason = fmt.Sprintf("model/backend unavailable (attempt %d — %v) — waiting for environment recovery to auto-retry", task.RetryCount, err)
			s.waiting[task.ID] = task
			if err := saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting); err != nil {
				log.Printf("⚠️ 任务落盘失败: %v\n", err)
			}
			log.Printf("⏳ scheduler: task %s backend unavailable — moved to wait queue (auto re-dispatch on recovery — attempt %d/3)", task.ID, task.RetryCount)
			s.dispatchLocked()
			return
		}
		// v2.5.5 失败自动重跑（Mr2109 2026-08-20）: 失败任务自动重排队（同 ID——不新建记录）
		// 瞬时故障（熔断/网络——大概率恢复）——重跑 3 次仍失败才放执行完成标 failed
		if task.RetryCount <= 3 {
			task.applyStatus(StatusQueued, now)
			// v2.5.5 修复（2026-08-24 Mr2109）: 同一个任务不换模型——重跑保持原模型
			// 之前换模型（nextModelForRetry）导致: 每次换模型→node-a 加载切换窗口→请求失败→熔断累计→node-a 误熔断
			// 失败根因是系统（加载切换/超时）不是模型——换模型反而引入新失败点——保持原模型重跑（同配置同后端——恢复概率高）
			task.FailReason = fmt.Sprintf("auto-retry %d after failure (same model %s — same ID)", task.RetryCount, task.Model)
			s.pushQueueLocked(task)
			log.Printf("🔁 scheduler: task %s auto-retry after failure (attempt %d/3 — same model %s — same ID)", task.ID, task.RetryCount, task.Model)
		} else {
			task.FailReason = fmt.Sprintf("still failing after 3 retries: %v", err)
			log.Printf("❌ scheduler: task %s still failing after 3 retries — releasing as finished (investigate)", task.ID)
		}
	} else {
		task.applyStatus(StatusDone, now)
		log.Printf("🔄 scheduler: task %s done", task.ID)
		// ★ 2026-11-26（Mr2109 拍板·摘除自动复查）：`type=review` 分支随功能删除。
		//   执行任务完成后直接走确定性验证 → 收口；不再派生复查任务、不再等复查裁决。
		// v2.5.5 任务git全生命周期（阶段1——设计-20260820）: 确定性验证执行结果
		// 机器检查（git diff/报告/产物）——不过直接 failed（不浪费复查——治假完成）
		reportPath := FindTaskReport(workdir)
		verifyDir := worktreeDir
		if verifyDir == "" {
			verifyDir = workdir // 外部任务（无 worktree）用工作目录
		}
		// 2026-09-05 TaskContract: 有契约的任务按契约逐条核验（机器判据——治本）——无契约走旧启发式
		var vres *VerifyResult
		if contract := ParseContract(task.Description); contract != nil {
			vres = contract.Verify(worktreeDir, workdir)
			log.Printf("📋 scheduler: task %s contract validation (%d files/%d commands/%d diff)",
				task.ID, len(contract.MustWriteFiles), len(contract.MustPassCmds), len(contract.MustDiffPaths))
		} else {
			vres = VerifyTaskOutput(verifyDir, reportPath, task.Description)
		}
		if !vres.Pass {
			task.applyStatus(StatusFailed, now)
			task.FailReason = "确定性验证不过: " + strings.Join(vres.Failures, "; ")
			log.Printf("❌ scheduler: task %s failed deterministic validation (fake-completion blocked): %s", task.ID, strings.Join(vres.Failures, "; "))
			// v2.5.5 失败自动重跑（Mr2109 2026-08-20）: 验证不过也自动重跑（可能瞬时模型问题——重跑恢复）
			task.RetryCount++
			if task.RetryCount <= 3 {
				task.applyStatus(StatusQueued, now)
				task.FailReason = fmt.Sprintf("auto-retry %d after validation failure (last: %s)", task.RetryCount, strings.Join(vres.Failures, "; "))
				s.pushQueueLocked(task)
				log.Printf("🔁 scheduler: task %s auto-retry after validation failure (attempt %d/3 — same ID)", task.ID, task.RetryCount)
			} else {
				task.FailReason = fmt.Sprintf("still failing validation after 3 retries: %s", strings.Join(vres.Failures, "; "))
				log.Printf("❌ scheduler: task %s still failing validation after 3 retries — releasing as finished (investigate)", task.ID)
			}
		} else {
			log.Printf("✅ scheduler: task %s deterministic validation passed (%d checks)", task.ID, len(vres.Checks))
			// ★ 2026-11-26（摘除自动复查）：确定性验证通过即收口为 done。
			//   合流不再自动发生——done + 有树 ⇒ pending_merge，由人签 `zerg worktree merge`。
			task.applyStatus(StatusDone, time.Now())
			s.history[task.ID] = task
		}
	}
	// v2.5.5 P1-5 补: 任务状态落盘（重启后保留——UI 早上能看到所有任务）
	// 只有真终态才进 history（回队/挂起件只活在 queue/waiting 里——见 persistedTasks 的分区不变式）
	if task.IsTerminal() {
		s.history[task.ID] = task
		s.trimHistoryLocked()
	}
	if err := saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history); err != nil {
		log.Printf("⚠️ 任务落盘失败: %v\n", err)
	}
	// v2.5.5 P1-3: 更新任务单状态（任务单文件——idle_detector 建的任务区 *.md）
	if task.IssuePath != "" {
		updateIssueStatus(task.IssuePath, task.Status)
	}
	// v2.5.5 T2: worktree 完成后 merge 回 main + 清理（任务 git 底座）
	// v2.5.5 阶段2改: 执行完成不 merge——复查通过才 merge（复查任务 handleReviewDoneLocked 里做）
	// 但: 确定性验证不过/执行失败的任务——worktree 直接清理（不 merge——防脏分支堆积）
	if worktreeDir != "" && (task.Status == "failed" || task.FailReason != "") {
		// ★ GAP-20261211-01（2026-12-11）：强清前**先归档**树内全部改动（含未跟踪交付件）。
		//   原先这里直接 `remove --force` ⇒ 失败 lane 的交付件随树一起消失（codeopt-wave1/ 空目录就是这么来的）。
		archiveWorktreeBeforeRemoval(worktreeDir, task.ID)
		// 失败任务——worktree 强清（无复查——不 merge）
		_ = exec.Command("git", "-c", "core.quotepath=false", "worktree", "remove", "--force", worktreeDir).Run()
		_ = exec.Command("git", "-c", "core.quotepath=false", "branch", "-D", "task-"+sanitizeID(task.ID)).Run()
		log.Printf("🗑️ scheduler: task %s failed — worktree cleanup (no merge)", task.ID)
	}
	// 完成后继续派发（队列里还有任务）
	s.dispatchLocked()
}

// archiveWorktreeBeforeRemoval —— 失败任务强清前，把树内**全部改动（含未跟踪件）**落成补丁留档。
// 缺口 GAP-20261211-01：没有这一步，`git worktree remove --force` 会把 lane 干出来的交付件一起删掉。
// 归档位置：`<状态目录>/lane-archive/<taskID>/<时刻>.patch`（配 README 写重放命令）。
func archiveWorktreeBeforeRemoval(worktreeDir, taskID string) {
	if worktreeDir == "" {
		return
	}
	if _, err := os.Stat(worktreeDir); err != nil {
		return
	}
	dir := filepath.Join(os.Getenv("HOME"), ".zerg", "state", "lane-archive", sanitizeID(taskID))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Printf("⚠️ scheduler: 归档目录建不出来（%v）—— 交付件仍会随树删掉", err)
		return
	}
	ts := time.Now().Format("20060102-150405")
	// 未跟踪件也要进补丁 ⇒ 先 add -A（只动该树自己的索引，不碰主树）
	_ = exec.Command("git", "-c", "core.quotepath=false", "-C", worktreeDir, "add", "-A").Run()
	out, err := exec.Command("git", "-c", "core.quotepath=false", "-C", worktreeDir, "diff", "--cached", "--binary").Output()
	if err != nil || len(out) == 0 {
		return
	}
	patch := filepath.Join(dir, ts+".patch")
	if err := os.WriteFile(patch, out, 0o644); err != nil {
		log.Printf("⚠️ scheduler: 归档补丁写不出来（%v）", err)
		return
	}
	_ = os.WriteFile(filepath.Join(dir, "README.md"), []byte(fmt.Sprintf(
		"# lane 交付件归档 · %s\n\n失败任务 `%s` 的 worktree 已被强清；本目录保留强清前的全量改动（含未跟踪件）。\n\n## 重放\n\n```bash\ncd <主仓根>\ngit apply --binary %s\n```\n",
		ts, taskID, ts+".patch")), 0o644)
	log.Printf("📦 scheduler: task %s 失败前已归档交付件 %s（%d B）", taskID, patch, len(out))
}

// updateIssueStatus 更新任务单文件状态（v2.5.5 P1-3: 总调度器完成/失败时同步任务单）
// 任务单格式: "- 状态: open" → "- 状态: done/failed"
func updateIssueStatus(issuePath, status string) {
	content, err := os.ReadFile(issuePath)
	if err != nil {
		log.Printf("⚠️ scheduler: issue update failed (read): %v", err)
		return
	}
	newContent := regexp.MustCompile(`- 状态: \w+`).ReplaceAllString(string(content), "- 状态: "+status)
	if newContent != string(content) {
		if err := os.WriteFile(issuePath, []byte(newContent), 0o644); err != nil {
			log.Printf("⚠️ scheduler: issue update failed (write): %v", err)
			return
		}
		log.Printf("📝 scheduler: issue %s status → %s", filepath.Base(issuePath), status)
	}
}

// sanitizeID 任务 ID 清洗（git 分支名合法）
func sanitizeID(id string) string {
	re := regexp.MustCompile(`[^a-zA-Z0-9_-]`)
	return re.ReplaceAllString(id, "-")
}

// worktreeBranchFor —— worktree 分支名的**唯一算法**（§二十一 已红第 8 条 · 批 C 的 T-30）。
//
// 病灶（照已红第 8 条）：建树那一侧用 `sanitizeID(task.ID)`（得到 `internal-health-check-1787…`），
// 而合并那一侧用 `"task-"+sanitizeID(task.ID)`（得到 `task-internal-health-check-1787…`）——
// **两个算法** ⇒ `git merge <branch>` 找不到分支 ⇒ 合并失败，而任务产物**留在孤儿分支上**
// （`git log --all --grep='任务产物（worktree 自动提交）'` 一堆条、`main` 一条都没有）。
//
// 口径：分支名只从这一处出。建树（`runTask` 与它的重试）、合并（`mergeWorktree`）、
// 就地读报告（`gitShowReport`）、残留清理（`cleanupOneStaleWorktree`）**全走它**。
// 另：`mergeWorktree` 现在连这个名字都不再收 —— 它从 worktree 目录名取（目录名就是分支名，
// 见 `createWorktree` 的 `zerg-wt/<branch>` 布局），调用方**再也**传不进第二个名字。
func worktreeBranchFor(taskID string) string {
	return worktreeBranchName(worktreeKindTask, taskID)
}

// 工作树种类（★ 前缀只在这一处拼，✗ 不许任务侧/会话侧各写一份 —— 实测两边各漂过一次）。
const (
	worktreeKindTask = "task"
	worktreeKindChat = "chat"
)

// worktreeBranchName —— 统一分支命名：`kind` 决定前缀，`id` 已带同前缀就不再叠加。
//
//	task-<任务id>   （任务 id 本身常带 `task-` 前缀 ⇒ 不叠加，否则建成 task-task-…）
//	chat-<会话id>   （会话号形如 chat_20261125_… ⇒ 下划线换连字符；已带 chat- 也不再叠加）
func worktreeBranchName(kind, id string) string {
	sid := sanitizeID(id)
	switch kind {
	case worktreeKindChat:
		b := strings.ReplaceAll(sid, "_", "-")
		if strings.HasPrefix(b, "chat-") {
			return b
		}
		return "chat-" + b
	default:
		if strings.HasPrefix(sid, "task-") {
			return sid
		}
		return "task-" + sid
	}
}

// mergeRequest —— 合并请求（§二十一 已红第 8 条判据③「合并请求带 `base_sha`」的落点）。
//
//   - `BaseSHA` = **发起合并时 `main` 的 commit sha**（乐观锁：`main` 在合并前后不一致 ⇒ 拒合，
//     免得把别人的改动顺手卷进来 —— 同 §九 M3 `C3` 的 `--expect=<旧值>` 语义）；
//   - `HeadSHA` = 分支尖端的 sha（真正要并进来的那一条）；
//   - `REQID`   = `MR-<base8>-<head8>`（日志与回执里带它，事后能对上「哪一次合并、基于哪一版」）。
type mergeRequest struct {
	Branch  string
	BaseSHA string
	HeadSHA string
	REQID   string
}

// newMergeRequest 组一条合并请求（分支名从 worktree 目录名取 —— 唯一算法，见 worktreeBranchFor）。
func newMergeRequest(repoDir, wtDir string) (mergeRequest, error) {
	mr := mergeRequest{Branch: filepath.Base(wtDir)}
	var err error
	if mr.BaseSHA, err = gitOut(repoDir, "rev-parse", "main"); err != nil {
		return mr, fmt.Errorf("merge request: 取 main 的 base_sha 失败：%w", err)
	}
	if mr.HeadSHA, err = gitOut(repoDir, "rev-parse", mr.Branch); err != nil {
		return mr, fmt.Errorf("merge request: 分支 %q 不存在（建树侧与合并侧的分支名必须同一个算法）：%w", mr.Branch, err)
	}
	b, h := mr.BaseSHA, mr.HeadSHA
	if len(b) > 8 {
		b = b[:8]
	}
	if len(h) > 8 {
		h = h[:8]
	}
	mr.REQID = "MR-" + b + "-" + h
	return mr, nil
}

// guardBaseSHA —— 乐观锁：合并前再核一次 `main` 还是不是发起时那一版。
// 不是 ⇒ 拒合（**不 merge、不删分支**）：产物仍在分支上，人可以重发起。
func guardBaseSHA(repoDir, want string) error {
	cur, err := gitOut(repoDir, "rev-parse", "main")
	if err != nil {
		return fmt.Errorf("guard base_sha: 读 main 失败：%w", err)
	}
	if cur != want {
		return fmt.Errorf("guard base_sha: main 已被并发改动（base_sha=%s · now=%s）⇒ 拒合（重发起一次）", want, cur)
	}
	return nil
}

// gitOut 跑一条 git 命令并返回**去空白**的 stdout（失败带原文）。
func gitOut(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "core.quotepath=false"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %v\n%s", strings.Join(args, " "), err, tail(string(out), 300))
	}
	return strings.TrimSpace(string(out)), nil
}

// repoRootForWorktree —— 从一个 worktree 目录**反推主仓根**（§二十一 已红第 8 条的第二个成因 · T-30）。
//
// ★ 为什么必须有它：老代码算的是 `filepath.Dir(filepath.Dir(wtDir))`，注释写「zerg-wt/<branch> → repo」——
// 但 `createWorktree` 把树建在 `Dir(repo)/zerg-wt/<branch>`，于是 `Dir(Dir(wtDir))` 得到的是 **repo 的父目录**，
// 不是 repo。`git -C <repo 的父目录> checkout main` 当场失败 ⇒ **合并从来没成功过**，产物全留在分支上
// （判据②实测：全仓 28 条「任务产物（worktree 自动提交）」· 进 `main` 0 条 —— 分支名那半 + 这一半，两个病叠在一起）。
//
// 口径：不问路径长什么样，**问 git 自己** —— `rev-parse --git-common-dir` 在 worktree 里返回主仓的 `.git`，
// 它的父目录就是主仓根；再用 `--show-toplevel` 复核一次（不一致 ⇒ 报错，fail-closed 不猜）。
func repoRootForWorktree(wtDir string) (string, error) {
	common, err := gitOut(wtDir, "rev-parse", "--git-common-dir")
	if err != nil {
		return "", fmt.Errorf("repoRootForWorktree: 取 git-common-dir 失败（%s 是 worktree 吗）：%w", wtDir, err)
	}
	if !filepath.IsAbs(common) {
		common = filepath.Join(wtDir, common)
	}
	repo := filepath.Clean(filepath.Dir(filepath.Clean(common)))
	top, err := gitOut(repo, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", fmt.Errorf("repoRootForWorktree: 反推出的主仓根 %q 不是 git 顶层：%w", repo, err)
	}
	if filepath.Clean(top) != repo {
		return "", fmt.Errorf("repoRootForWorktree: 反推不一致（--show-toplevel=%q · 反推=%q）⇒ 不猜、不合", top, repo)
	}
	return repo, nil
}

// shouldBuildWorktree —— 任务是否该建 git worktree 的判据（2026-11-20 定）。
//
//   - 任务声明了 scope_paths（非 nil 且非空）⇒ 建树（改码任务：在隔离的 worktree 里改，merge 回 main）。
//   - scope_paths 为 nil ⇒ 不建树（只读类任务，行为与今日一致）。
//   - scope_paths = []（显式空）⇒ 不建树（同 nil，二者都「没声明可改范围」）。
//
// taskChatCancel —— 任务执行体的取消句柄。
//
// 90 号病灶：terminate 只改任务账（status failed + 出 running），**没有给正在跑的那一轮推理发任何中止信号**
// ⇒ 实测 19:52 terminate，19:57 该会话还在出第 70 条消息（继续吃引擎、继续写盘）。
var taskChatCancel sync.Map

// taskLiveSessions —— taskID → 该任务**名下所有可能还在跑**的会话 id（含每步新建的会话）。
//
// 为什么要这张表：`taskChatCancel` 只掐得到**客户端 ctx**（发起请求的那一侧）。
// 对话轮真正在**服务端** goroutine 里跑，按 session_id 登记在 `chatTurnCancels` 里，
// 客户端断开并不会让它停 ⇒ 实测 terminate 之后同一 session 还在出第 70 条消息，
// 任务转 paused 之后仍在建新会话（16:06–16:07 一分钟 5 个）。
// 所以要按**会话**去掐服务端那一轮：terminate / 转 paused / 重排 时逐个 cancel。
var taskLiveSessions sync.Map // taskID -> *sync.Map(sessionID -> struct{})

// registerTaskSession 登记一个「属于该任务的会话」（每步新建会话后调用）。
func registerTaskSession(taskID, sid string) {
	if taskID == "" || sid == "" {
		return
	}
	v, _ := taskLiveSessions.LoadOrStore(taskID, &sync.Map{})
	v.(*sync.Map).Store(sid, struct{}{})
}

// forgetTaskSessions 任务彻底结束后清账（防表泄漏）。
func forgetTaskSessions(taskID string) {
	taskLiveSessions.Delete(taskID)
}

// abortTaskSessions 掐断该任务名下所有会话的**服务端在飞轮**，返回掐了几条。
//
// 只掐登记过服务端 cancel 的会话（chatTurnCancels 有值）；没在跑的会话 cancel 不存在 ⇒ 跳过。
func abortTaskSessions(taskID string) int {
	if taskID == "" {
		return 0
	}
	v, ok := taskLiveSessions.Load(taskID)
	if !ok {
		return 0
	}
	n := 0
	v.(*sync.Map).Range(func(k, _ any) bool {
		sid, _ := k.(string)
		if sid == "" {
			return true
		}
		if c, ok2 := chatTurnCancels.Load(sid); ok2 {
			if cf, ok3 := c.(context.CancelFunc); ok3 && cf != nil {
				cf()
				n++
			}
		}
		return true
	})
	if n > 0 {
		log.Printf("🛑 scheduler: task %s 已中止 %d 个在飞会话（服务端 cancel）", taskID, n)
	}
	return n
}

// hasDoneEvidence —— 结账证据是否**非空**（三格全空 = 没有证据）。
func hasDoneEvidence(t *Task) bool {
	if t == nil || t.DoneEvidence == nil {
		return false
	}
	e := t.DoneEvidence
	return strings.TrimSpace(e.After.Cmd) != "" &&
		strings.TrimSpace(e.After.Reading) != "" &&
		strings.TrimSpace(e.Anchor) != ""
}

// evidenceFromJudgePass —— 用判官 pass 判决**代为**结账证据。
//
// 为什么允许代为：simple 任务那一轮跑的就是验收判据本身，判官账里有 verdict=pass 与明细；
// 但结账面过去没人写 done_evidence ⇒ 账上 done、证据空。这里把它补成可查的三格。
// 只认「本次 attempt 的 pass 判决」，拿不到就返回 nil（调用方据此退回 waiting_retry）。
func evidenceFromJudgePass(task *Task) *DoneEvidence {
	if task == nil {
		return nil
	}
	detail := ""
	if len(task.Notes) > 0 {
		detail = strings.TrimSpace(task.Notes[len(task.Notes)-1])
	}
	cmd := "judge:settle_gate"
	reading := "判官 pass：" + task.ID
	if detail != "" {
		reading += "（" + detail + "）"
	}
	return &DoneEvidence{
		Kind:       "judge",
		At:         time.Now().UTC().Format(time.RFC3339),
		Machine:    "local",
		ExpectedRC: 0,
		Anchor:     cmd + " · " + task.ID,
		After:      DoneReading{Cmd: cmd, RC: 0, Reading: reading},
	}
}

// failOnWorktreeBuildLocked —— 建树失败的唯一出口（D9/D16 · Mr2109 定）。
//
// 纪律：**不删分支、不重建、不回落主干**——旧逻辑「强删同名分支重试一次」实测真触发过
// （探针5：分支已存在 ⇒ 强删重建），而上游 worktrunk 记着这类回滚删过用户自己的分支。
// 失败即收口：标 failed + 写 FailReason + 进 history + 落盘，树元数据记 failed。
func (s *MasterScheduler) failOnWorktreeBuildLocked(task *Task, wtDir string, cause error) {
	_ = recordTreeBuild(wtDir, task.ID, worktreeBranchFor(task.ID), task.ScopePaths, false)
	log.Printf("❌ scheduler: task %s worktree create failed（不删分支/不重建/不回落主干）: %v", task.ID, cause)
	task.applyStatus(StatusFailed, time.Now())
	task.FailReason = "建树失败（不删分支/不重建/不回落主干）: " + cause.Error()
	delete(s.running, task.ID)
	if s.history == nil {
		s.history = map[string]*Task{}
	}
	s.history[task.ID] = task
	s.trimHistoryLocked()
	if perr := saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history); perr != nil {
		log.Printf("⚠️ 任务落盘失败: %v", perr)
	}
}

func shouldBuildWorktree(task *Task) bool {
	return len(task.ScopePaths) > 0
}

// worktreeRepoRoot —— worktree 仓根（派发方强制指向：ZERG_REPO 优先，回落 cwd 的 git 顶层）。
// ★ 为什么必须有它：建树的树根一律由派发方定（task.Workdir 由请求方填，只当提示——绝不当树根）。
// 口径：ZERG_REPO 显式给 ⇒ 用它；否则 git -C cwd rev-parse --show-toplevel；仍失败 ⇒ 返回空串
// （调用方记日志、用原 workdir 继续——不猜一个「干净」的 repo）。纯函数，无副作用。
func worktreeRepoRoot() string {
	if r := strings.TrimSpace(os.Getenv("ZERG_REPO")); r != "" {
		return filepath.Clean(r)
	}
	if top, err := gitOut(".", "rev-parse", "--show-toplevel"); err == nil && top != "" {
		return filepath.Clean(top)
	}
	// ★ 2026-11-25（实证事故）：主控常从**非仓目录**启动（实测 cwd=<volume-path>），
	//   而 ZERG_REPO 又没设 ⇒ 这里返空 ⇒ 对话懒建树**静默**返回 "" ⇒ 写盘回落主树（今晚 4 路互相覆盖）。
	//   兜底：从**可执行件**所在目录上溯找 `.git`（与 CLI 侧取根同法），✗ 不猜一个「干净」的 repo。
	if exe, err := os.Executable(); err == nil {
		if root := findGitRootUpward(filepath.Dir(exe)); root != "" {
			return root
		}
	}
	return ""
}

// findGitRootUpward —— 从 start 逐级上溯，找到含 `.git` 的目录就返回它（找不到返空串）。
// 纯函数（只读文件系统），供 worktreeRepoRoot 的兜底用。
func findGitRootUpward(start string) string {
	dir := filepath.Clean(start)
	for {
		if st, err := os.Stat(filepath.Join(dir, ".git")); err == nil && (st.IsDir() || st.Mode().IsRegular()) {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// worktreePathFor 计算任务工作树目录（<repo>/../zerg-wt/<branch>）——纯函数，无副作用
// createWorktree 与只读观测面（worktree_path/worktree_exists）共用同一真源，✗ 不允许各自拼路径
func worktreePathFor(repoDir, branch string) string {
	return filepath.Join(filepath.Dir(repoDir), "zerg-wt", branch)
}

// createWorktree 建 git worktree（repo 同级——独立目录 + 分支）
// v2.5.5 T2——任务 git 底座——内部任务隔离开发
// 工作树数量闸（片10）：20 起告警、30 起拒绝 —— 树越多，编译越慢、磁盘与内存越吃紧。
//
// ★ 2026-11-28 Mr2109 拍：8 → 30。理由：三路并行调研/开工是常态（每路一棵树），
//
//	8 棵一满就全部退 worktree_required ⇒ 对话路连新文件都写不了（实测三路各撞 20~32 轮）。
//	磁盘实测 AHZ 余 19 TiB，30 棵 × 250M ≈ 7.5G，不是瓶颈；真正的代价是并行编译抢 CPU。
//	清树仍靠 mtime 淘汰，✗ 不要因为上限抬高就不清。
const (
	worktreeWarnN = 20
	// ★ 2026-12-12 实测：43 棵 > 上限 30 ⇒ 对话路每次落件都吃 `worktree_required`（lane 连 3 条用例都写不进）。
	//   根因不是「没有 --worktree 机制」（懒创建本就有），而是**容量闸先于回收**：孤儿树/旧会话树把槽位占满。
	//   两道一起改：① 上限 30 → 60（磁盘实测 / 7%，30 棵≈7.5G，60 棵≈15G，不是瓶颈）；
	//              ② 达上限先 `git worktree prune` 回收孤儿，再复判（见 createWorktree）。
	worktreeMaxN = 60
)

// countWorktrees —— 数 <repo>/../zerg-wt 下的树目录（不看是否有效；失效的也算占用，等 gc 收）。
func countWorktrees(repoDir string) int {
	ents, err := os.ReadDir(filepath.Join(filepath.Dir(repoDir), "zerg-wt"))
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range ents {
		if e.IsDir() {
			n++
		}
	}
	return n
}

// pruneWorktrees —— `git worktree prune`：只摘「gitdir 已不存在」的登记。
//
// ★ 2026-12-12：只做**登记回收**，不删任何工作区目录、不动有未提交改动的树。
// 失败只记日志（回收是尽力而为；不回收时由上限闸照旧拒建）。
func pruneWorktrees(repoDir string) {
	out, err := exec.Command("git", "-C", repoDir, "worktree", "prune").CombinedOutput()
	if err != nil {
		log.Printf("worktree prune 失败（%v）：%s", err, strings.TrimSpace(string(out)))
		return
	}
	if s := strings.TrimSpace(string(out)); s != "" {
		log.Printf("worktree prune 回收：%s", s)
	}
}

// worktreeCapErr —— 数量闸判定（纯函数，便于单测）：达到硬上限返回错误，告警线只记日志。
func worktreeCapErr(n int) error {
	if n >= worktreeMaxN {
		return fmt.Errorf("工作树已达硬上限 %d 棵（现存 %d）—— 先清树（孤儿树 rc≠0 时会留，用 tree gc 或人工清）再建", worktreeMaxN, n)
	}
	return nil
}

func createWorktree(repoDir, branch string) (string, error) {
	// ★ 2026-12-12：达到上限时**先回收**再判 —— `prune` 只摘「gitdir 已不存在」的登记，
	//   **不动任何工作区目录内容**（有未提交改动的树不会被清掉）。
	if countWorktrees(repoDir) >= worktreeMaxN {
		pruneWorktrees(repoDir)
	}
	if n := countWorktrees(repoDir); true {
		if err := worktreeCapErr(n); err != nil {
			return "", err
		}
		if n >= worktreeWarnN {
			log.Printf("⚠️ scheduler: 工作树 %d 棵（告警线 %d / 上限 %d）—— 清理后再多派任务", n, worktreeWarnN, worktreeMaxN)
		}
	}
	wtDir := worktreePathFor(repoDir, branch)
	// ★ 2026-12-15（GAP-20261215-05）：起树基线钉在当前 main；分支已存在且它的 merge-base ≠ 当前 main
	//   （旧基线 / 建在已 revert 的坏合并上）⇒ 改名备份后按当前 main 重建（不手删分支）。
	base := ""
	if b, berr := exec.Command("git", "-C", repoDir, "rev-parse", "--verify", "refs/heads/main").Output(); berr == nil {
		base = strings.TrimSpace(string(b))
	}
	if base != "" {
		if tip, terr := exec.Command("git", "-C", repoDir, "rev-parse", "--verify", "refs/heads/"+branch).Output(); terr == nil {
			mb, merr := exec.Command("git", "-C", repoDir, "merge-base", "refs/heads/main", "refs/heads/"+branch).Output()
			if merr == nil && strings.TrimSpace(string(mb)) != base {
				bak := fmt.Sprintf("%s-stale-%d", branch, time.Now().Unix())
				if bo, berr2 := exec.Command("git", "-C", repoDir, "branch", "-m", branch, bak).CombinedOutput(); berr2 != nil {
					return "", fmt.Errorf("旧基线分支改名失败: %v\n%s", berr2, tail(string(bo), 200))
				}
				log.Printf("⚠️ scheduler: 分支 %s 基线旧（merge-base≠main tip=%s）⇒ 已改名备份 %s，按当前 main 重建", branch, strings.TrimSpace(string(tip))[:8], bak)
			}
		}
	}
	cmd := exec.Command("git", "-C", repoDir, "-c", "core.quotepath=false", "worktree", "add", wtDir, "-b", branch)
	if base != "" {
		cmd = exec.Command("git", "-C", repoDir, "-c", "core.quotepath=false", "worktree", "add", wtDir, "-b", branch, base)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("worktree add failed: %v\n%s", err, tail(string(out), 300))
	}
	// ★ 试点 F：树内补兄弟仓软链（path 依赖写的是仓根视角，树里算会指丢）
	if n := linkSiblingPathDeps(repoDir, wtDir); n > 0 {
		log.Printf("🔗 scheduler: 树 %s 已补 %d 条兄弟仓软链", filepath.Base(wtDir), n)
	}
	return wtDir, nil
}

// mergeWorktree 合并 worktree 分支回 main + 清理
// v2.5.5 T2——任务完成 merge 回 main——删 worktree + 分支
// v2.5.5 P1-1: merge 前检查报告文件（内部任务——没报告=假完成——不 merge）
// mergeWorktree 合并 worktree 分支回 main + 清理
// v2.5.5 T2——任务完成 merge 回 main——删 worktree + 分支
// v2.5.5 P1-1: merge 前检查报告文件（内部任务——没报告=假完成——不 merge）
//
// ★ 2026-09-20 批 C · T-30 改（§二十一 已红第 8 条「两套分支名算法 ⇒ 产物落孤儿分支」）——
// 三条纪律，每条都对着这条已红的一个成因：
//
//	① **不收分支名**（签名由 `(wtDir, branch)` 变成 `(wtDir)`）：分支名从 `filepath.Base(wtDir)` 取。
//	   `createWorktree` 把树建在 `zerg-wt/<branch>` ⇒ **目录名就是分支名**，这是构造上的单一真源；
//	   调用方**再也**传不进第二个名字（建树用 `sanitizeID(id)`、合并用 `"task-"+sanitizeID(id)`
//	   那一对就是这样漂起来的 —— 漂的代价是一批产物落在没人看的孤儿分支上）。
//	② **合并请求带 `base_sha`**：进 main 之前核一次「main 还是不是发起时那一版」，不是 ⇒ **拒合**
//	   （不 merge、不删分支；产物留在分支上可重发起，比悄悄并进去干净）。
//	③ **先证明产物真进了 main，再删分支**：`git merge-base --is-ancestor <branch> main` 不过 ⇒
//	   返回错误并**不删分支**（孤儿分支的成因从来不是「合并不上」，是「合并不上还照删」）。
//
// mergeScopeViolations —— 合回前的**越界检查**（片8）：树内的改动必须落在该任务声明的 scope_paths 里。
//
// 为什么要有：树隔离只保证「不和主干抢文件」，不保证「只改该改的」。
// 一个跑歪的任务在树里可以改任何文件，合回时**一次性全部搬进主干** ⇒ 越界改动无拦。
// 口径：changed = `git diff --name-only base..branch`；scope 取自树元数据 .zerg-tree.json。
// 元数据缺失（老树/手工树）⇒ 不拦（不误杀），返回 nil。
func mergeScopeViolations(wtDir, repoDir, base, branch string) []string {
	metaPath := filepath.Join(wtDir, ".zerg-tree.json")
	b, err := os.ReadFile(metaPath)
	if err != nil {
		return nil
	}
	var meta struct {
		ScopePaths []string `json:"scope_paths"`
	}
	if json.Unmarshal(b, &meta) != nil || len(meta.ScopePaths) == 0 {
		return nil
	}
	out, err := gitOut(repoDir, "diff", "--name-only", base+".."+branch)
	if err != nil {
		return nil
	}
	var bad []string
	for _, f := range strings.Split(out, "\n") {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		ok := false
		for _, sp := range meta.ScopePaths {
			sp = strings.Trim(strings.TrimSpace(sp), "/")
			if sp == "" {
				continue
			}
			if f == sp || strings.HasPrefix(f, sp+"/") {
				ok = true
				break
			}
		}
		if !ok {
			bad = append(bad, f)
		}
	}
	return bad
}

// PauseRunning 挂起运行中任务（外部高优来——打断内部）——v2.5.5 已并入 Submit（pauseInternalsLocked）
// 保留兼容（外部显式调用）
func (s *MasterScheduler) PauseRunning(exceptID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pauseInternalsLocked()
}

// TerminateTask 终止执行中任务（右键功能——2026-08-22 Mr2109——kill CA 进程——任务标 failed）
//
// ★ T-09 登记↔实现分叉（2026-10-03 现读，两面逐字对读）:
//
//	登记面 `zerg help dangerous` 对 `task terminate` 逐字写「任务状态置 **terminated**」
//	  （core/cmd/zerg/main.go:1653）；而**实现**（本函数）写 `t.Status = "failed"`。两态名不一致。
//
// ★ 本刀**只回报、不改**: 对齐须改 main.go——那是【禁改三件】之一；且让实现真写 terminated
//
//	会多出一个代码面七态、持久化四分区、UI 27 处按态分支都不认的态（恢复/复活面直接踩空）。
//	设计 §O-23① 已把此处另立一笔账（不混进本笔）。故此处保持 failed 不动。
//
// findInQueueLocked —— 在排队/等待里按 id 找任务（找不到返回 nil）。调用方持锁。
func (s *MasterScheduler) findInQueueLocked(taskID string) *Task {
	for _, t := range s.queue {
		if t != nil && t.ID == taskID {
			return t
		}
	}
	if t, ok := s.waiting[taskID]; ok {
		return t
	}
	return nil
}

// removeFromQueueLocked —— 从优先队列里摘掉指定 id（有则重建堆）。返回是否摘到。
func (s *MasterScheduler) removeFromQueueLocked(taskID string) bool {
	out := make(TaskQueue, 0, len(s.queue))
	found := false
	for _, t := range s.queue {
		if t != nil && t.ID == taskID {
			found = true
			continue
		}
		out = append(out, t)
	}
	if !found {
		return false
	}
	s.queue = out
	heap.Init(&s.queue)
	return true
}

// taskDeliveredOnDisk —— 交付件在盘且非空（硬事实，比锚点数更接近"交付了没有"）。
//
//	① 声明了 ExpectedFiles：每件都必须存在且非空
//	② 没声明：任务目录下的 report.md 存在且 >200 字节
//
// stepsAllTerminal —— 每一步都得有结局（只认 done；degraded 不算）。
//
// 病（2026-12-14 实测 impl-b5efb3bd）：步2 判据 `test -s reports/impl-…md` **失败**（done=false），
// 任务却因"交付件在盘"被结账 done —— 而那一格查的是状态目录里的 report.md，不是判据要的产物。
// 结果：done + 工作树零改动 + 无实施记录 = **假完成**（比不干更糟：它还占了账）。
// 口径：任一步既没 done 也没 degraded ⇒ 一律不许结账 done。
//
// ★ 2026-12-14 二次修正（Mr2109 判 336000 cocoon-upgrade-plan）：上一条把 Degraded 也当终态
//
//	⇒ 步「无进展 ⇒ 降级结账」被判 all terminal ⇒ 4978 的「交付件在盘 ⇒ done」把 waiting_retry
//	翻成 done，与「含降级步（无进展结账）⇒ 不算交付」自相矛盾。实测 336000 只交了 plan.go、
//	缺 plan_test.go 与 CLI，却收 done。口径收紧：**降级步不算终态，含降级步一律不得 done**。
func stepsAllTerminal(steps []TaskStep) bool {
	if len(steps) == 0 {
		return true
	}
	for _, st := range steps {
		if !st.Done || st.Degraded {
			return false
		}
	}
	return true
}

func taskDeliveredOnDisk(task *Task) bool {
	if task == nil {
		return false
	}
	root := strings.TrimSpace(task.WorktreePath)
	if root == "" || !dirExists(root) {
		return false
	}
	if len(task.ExpectedFiles) > 0 {
		for _, f := range task.ExpectedFiles {
			p := filepath.Join(root, f)
			fi, err := os.Stat(p)
			if err != nil || fi.IsDir() || fi.Size() == 0 {
				return false
			}
			// ★ 2026-12-13（实测漏洞：handoff-inject 只加了测试文件，step_loop.go 一行没改，
			//   却被判"交付件在盘 ⇒ done"）：件在盘还不够，**必须有本任务自己的提交动过它**。
			//   基线用与主干的 merge-base，避免把别人的提交算进来。
			base := gitMergeBase(root)
			if base != "" {
				if !gitFileTouchedSince(root, base, f) {
					return false
				}
			}
		}
		return true
	}
	p := filepath.Join(statepath.Dir(), "zerg-tasks", task.ID, "report.md")
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir() && fi.Size() > 200
}

// anyDegradedStep —— 有没有降级步（无进展结账 · Evidence 带 rc=-1 或 Degraded 标记）。
func anyDegradedStep(task *Task) bool {
	if task == nil {
		return false
	}
	for _, st := range task.Steps {
		if st.Degraded || strings.Contains(st.Evidence, "rc=-1") {
			return true
		}
	}
	return false
}

// ── 件锁（治本 §15.2：件即资源，锁即依赖）───────────────────────────────
//
// ★ 2026-12-13 Mr2109 拍板：同件同时只许一个任务改。
//   取代「人写 --depends-on」—— 改同一件必然要拿锁，不存在"忘写"这回事。
//   只锁**已存在**的件：新增件（两个任务各自新建不同文件）不算冲突。
//   锁表**每轮从 s.running 现算**，不做 acquire/release 记账 ⇒ 没有"忘记释放"的漏洞。

// taskScopeFilesAt —— 该任务要触碰的件（相对仓根），只保留**已存在**的那些。
func taskScopeFilesAt(root string, t *Task) []string {
	if t == nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, f := range append(append([]string{}, t.ExpectedFiles...), t.ScopePaths...) {
		f = strings.TrimSpace(f)
		if f == "" || seen[f] || strings.ContainsAny(f, "*?[") {
			continue
		}
		seen[f] = true
		if _, err := os.Stat(filepath.Join(root, f)); err != nil {
			continue // 新增件 ⇒ 不占锁
		}
		out = append(out, f)
	}
	return out
}

// fileLockConflictLocked —— 本任务要碰的件里，有没有被**别的在跑任务**占着。返回(持有者, 件)。
func (s *MasterScheduler) fileLockConflictLocked(task *Task) (string, string) {
	root := statepath.WorkspaceRoot()
	mine := taskScopeFilesAt(root, task)
	if len(mine) == 0 {
		return "", ""
	}
	for id, other := range s.running {
		if id == task.ID || other == nil {
			continue
		}
		theirs := map[string]bool{}
		for _, f := range taskScopeFilesAt(root, other) {
			theirs[f] = true
		}
		for _, f := range mine {
			if theirs[f] {
				return id, f
			}
		}
	}
	return "", ""
}

func dirExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

// gitMergeBase —— 取该树与主干的 merge-base（拿不到返回空串；调用方据此跳过提交核对）。
func gitMergeBase(root string) string {
	out, err := exec.Command("git", "-C", root, "merge-base", "HEAD", "main").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// gitFileTouchedSince —— base..HEAD 之间有没有提交动过该件（只看这件自己的历史）。
func gitFileTouchedSince(root, base, file string) bool {
	out, err := exec.Command("git", "-C", root, "log", "--oneline", base+"..HEAD", "--", file).Output()
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(out)) != ""
}

func (s *MasterScheduler) TerminateTask(taskID string) error {
	s.mu.Lock()
	t, ok := s.running[taskID]
	// ★ GAP-20261213-02（2026-12-13 实测 T9）：原来只认 running ⇒
	//   ①排队/等待里的同 id 件撤不掉（报 "not running"）；
	//   ②即使撤掉 running 那份，**队列里的副本照样被派发**（terminate 报成功、4 秒后又在跑）。
	//   口径：terminate 必须同批落终态 —— 把 running / queue / waiting 三处的同 id 全部摘掉。
	if !ok {
		// 不在 running：找排队/等待中的那份
		queued := s.findInQueueLocked(taskID)
		if queued == nil {
			s.mu.Unlock()
			return fmt.Errorf("task %s 不在运行/排队中（可能已是终态）", taskID)
		}
		t = queued
	}
	t.applyStatus(StatusFailed, time.Now())
	t.FailReason = "用户手动终止（右键）"
	t.UserTerminated = true // ★ 90：别让执行体的收口把它当「重启掐断」再塞回队列
	// v2.5.6 修复（2026-08-28 实证）: 终止后必须删除 running + 派发下一个——
	// 之前只标 failed 不删 running → 调度器认为并发满 → 排队任务永不派发（任务队列卡死）
	delete(s.running, taskID)
	// ★ GAP-20261213-02：队列与等待里的副本一并摘掉（否则会重新派发）
	if s.removeFromQueueLocked(taskID) {
		log.Printf("🧹 scheduler: task %s 已从排队中摘除（terminate 同批落终态）", taskID)
	}
	if _, ok := s.waiting[taskID]; ok {
		delete(s.waiting, taskID)
		log.Printf("🧹 scheduler: task %s 已从等待中摘除", taskID)
	}
	s.history[taskID] = t
	if err := saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting); err != nil {
		log.Printf("⚠️ 任务落盘失败: %v\n", err)
	}
	s.dispatchLocked()
	s.mu.Unlock()
	// ★ 90：先中止执行体（对话路是本进程里的 goroutine，没有子进程可杀）
	if c, ok := taskChatCancel.Load(taskID); ok {
		if cf, ok2 := c.(context.CancelFunc); ok2 {
			cf()
			log.Printf("🛑 scheduler: task %s 已中止执行体（context cancel）", taskID)
		}
	}
	// ★ 2026-11-21：客户端 ctx 之外，还要掐**服务端**在飞轮（按会话 cancel），
	//   否则 terminate 完会话照跑、还可能继续新建会话。
	abortTaskSessions(taskID)
	forgetTaskSessions(taskID)
	// ★ P0-12：先走上下文取消（能带走子进程），再兜底 SIGKILL 具体 pid
	s.abortTaskProcess(taskID)
	// 杀 CA 进程（SIGKILL——强制终止——2026-08-22 Mr2109）
	s.killTaskProcess(taskID)
	log.Printf("🛑 task %s stopped by user\n", taskID)
	return nil
}

// taskProcCancel —— taskID → 执行体的 context.CancelFunc（P0-12）。
// 与 taskChatCancel（客户端对话轮）分开：一个杀进程，一个掐服务端轮。
var taskProcCancel sync.Map

// abortTaskProcess —— 取消某任务的执行体上下文（os/exec 会随之 Kill）。
func (s *MasterScheduler) abortTaskProcess(taskID string) bool {
	if c, ok := taskProcCancel.Load(taskID); ok {
		if cf, ok2 := c.(context.CancelFunc); ok2 {
			cf()
			log.Printf("🛑 scheduler: task %s 执行体上下文已取消（CommandContext）", taskID)
			return true
		}
	}
	return false
}

// killTaskProcess 杀任务 CA 进程（SIGKILL——强制终止）
func (s *MasterScheduler) killTaskProcess(taskID string) {
	s.mu.Lock()
	t, ok := s.running[taskID]
	s.mu.Unlock()
	if ok && t.cmd != nil && t.cmd.Process != nil {
		_ = t.cmd.Process.Kill()
	}
}

// RequeueTask 重回队列（running→queued——右键功能——2026-08-22 Mr2109）
// 终止当前执行 → 任务重新排队（等下次执行——同 ID）
func (s *MasterScheduler) RequeueTask(taskID string) error {
	s.mu.Lock()
	t, ok := s.running[taskID]
	if !ok {
		s.mu.Unlock()
		return fmt.Errorf("task %s is not running (only running tasks can be re-queued)", taskID)
	}
	t.applyStatus(StatusQueued, time.Now())
	t.FailReason = ""
	s.queue = append(s.queue, t)
	delete(s.running, taskID)
	// 2026-10-03 GAP-20261003-04 刀1（T-10 · §O-7③）: 补一次 saveTasksLocked——
	// 同件 TerminateTask 调了它而本函数漏调。「迁移」与「落盘」是两个可被漏调的独立步骤:
	// 只改内存不落盘 ⇒ 重启后盘上仍是 running ⇒ 恢复分区把它标 failed，续作丢失。
	if err := saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting); err != nil {
		log.Printf("⚠️ 任务落盘失败: %v\n", err)
	}
	s.mu.Unlock()
	// 杀旧 CA 进程（停止当前执行——任务重回队列等下次）
	s.killTaskProcess(taskID)
	log.Printf("🔁 task %s re-queued (user action)\n", taskID)
	return nil
}

// CancelTask 取消/结案任务（2026-10-03 GAP-20261003-04 刀1 · T-04/T-05/T-06）。
//
// 两层语义（设计 §4.1 · §O-8 · §O-9）:
//   - 「已取消」（状态迁移）: status ∈ {queued,paused} → cancelled，**且**打 closed_* 标记；
//   - 「已销」（只打标）    : status ∈ {done,failed}        → **不动 status**，只打 closed_* 标记；
//   - 已 cancelled（重复关）: 幂等 no-op，静默成功（§11.2「关已关的 ⇒ 静默成功」）。
//
// 六步顺序（设计 §11.4，**只有一个持久点**）——锁内 ①校验 ②改态 ③迁容器 ④saveTasksLocked
// ⑤dispatch 只占位不 spawn；解锁后 ⑥真拉起。★ save 失败必须致命: 不带「内存已改、盘未落」继续派发。
//
// 守卫（T-05）: cancelled 只从 queued/paused 进；running 拒绝（在飞——先 terminate）；
// waiting_retry 拒绝（等机器恢复）；done/failed 拒绝**覆写 status**（走正交面打标——§4.1
// 「不是不给销案，而是不能覆写」；覆写会永久丢掉「到底成没成」）。
//
// 返回: outcome ∈ 三值闭集（CancelOutcomeCancelled / AlreadyCancelled / AlreadyTerminal——§11.2）；
// 真失败返 error 且 outcome 为空（找不到 / running / waiting_retry / 理由不在闭集 / 落盘失败）。
// ★ 退码只答「命令能否执行」: 三种成功结局**都返 nil**，状态差异走 outcome 返回值（§11.2 铁律）。
// ReviewTask —— 人工裁定的**唯一出口**（缺口 建议池）。
//
// 病根：manual_review 是死状态 —— done 拒（前态白名单只要 queued/paused/waiting_retry）、
// cancel 拒（status manual_review cannot be cancelled）、retry 拒（not re-runnable）
// ⇒ 人审完没地方落账，任务永远堆在 manual_review。
//
// 裁定两档：
//
//	accept ⇒ 落 done，证据 kind=manual（人签：谁、何时、附注）——人签不可代签，所以 kind 不冒充 judge
//	reject ⇒ 落 cancelled（closed_reason=obsolete），备注进 closed_note
//
// dropCopiesLocked —— 把同一任务的所有副本从各容器里摘掉（调用方接着只放一份进 history）。
//
// 为什么必须：人工审件常在 queue 与 history 各有一份；只改其中一份再保存，
// 保存侧的合并会把**另一份**的值盖回来 —— 实测 accept 后 status=done 而 done_evidence 变 null。
func (s *MasterScheduler) dropCopiesLocked(taskID string) {
	delete(s.running, taskID)
	delete(s.waiting, taskID)
	if len(s.queue) == 0 {
		return
	}
	kept := make(TaskQueue, 0, len(s.queue))
	for _, x := range s.queue {
		if x == nil || x.ID == taskID {
			continue
		}
		kept = append(kept, x)
	}
	s.queue = kept
}

// spawnImplFromDecisionLocked —— 「人工拍板通过」⇒ 派生实现任务（调用方必须持 s.mu）。
//
// 病（2026-12-14 实测）：`decide-*` 件被 `task review --accept` 后只是状态变 done，
// **没有人去做**，用户的原话是「我点接受后 就 done 了，再然后了？没动作了？」。
// 治法：接受即派生 `impl-<cid>` 任务（同 `idea-collect` 对 holds 的那条路，判据一致）。
func (s *MasterScheduler) spawnImplFromDecisionLocked(d *Task, now time.Time) {
	if d == nil {
		return
	}
	// 两类入口都算「拍板通过」：
	//   decide-<cid>  = 昨天的待拍件（人拍板）
	//   idea-<cid>    = 意见转化报告（Mr2109 2026-12-14 定：只要报告要动代码，接受即派生代码任务）
	var cid string
	switch {
	case strings.HasPrefix(d.SliceID, "decide-"):
		cid = strings.TrimPrefix(d.SliceID, "decide-")
	case strings.HasPrefix(d.SliceID, "idea-"):
		cid = strings.TrimPrefix(d.SliceID, "idea-")
	default:
		return
	}
	cid = strings.TrimSuffix(cid, "b") // `…-194b` 这类补件号
	implSlice := "impl-" + cid
	for _, x := range s.queue {
		if x != nil && x.SliceID == implSlice {
			return
		}
	}
	for _, x := range s.history {
		if x != nil && x.SliceID == implSlice {
			return
		}
	}
	id := fmt.Sprintf("task-%d", time.Now().UnixNano())
	desc := fmt.Sprintf("落实意见 %s（人工已拍板「接受」）：按报告《idea-%s.md》的落点**直接实施改动**，"+
		"不要重做调研。实施完写 reports/impl-%s.md（改了什么 / 怎么验的 / 遗留什么）。", cid, cid, cid)
	t := &Task{
		ID:          id,
		Description: desc,
		SliceID:     implSlice,
		Status:      StatusQueued,
		Priority:    PriorityExternal,
		CreatedAt:   now,
		UpdatedAt:   now,
		Steps: []TaskStep{
			{N: 1, Kind: "do", Do: "按报告实施改动", Check: "cd core && go build ./...", Explicit: true},
			{N: 2, Kind: "do", Do: "写实施记录 reports/impl-" + cid + ".md", Check: "test -s reports/impl-" + cid + ".md", Explicit: true},
		},
	}
	s.pushQueueLocked(t)
	_ = saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting)
	log.Printf("🧩 scheduler: 拍板接受 %s ⇒ 派生实现任务 %s（slice=%s）", d.ID, id, implSlice)
	s.dispatchLocked()
}

func (s *MasterScheduler) ReviewTask(taskID, decision, note string) (string, error) {
	decision = strings.TrimSpace(strings.ToLower(decision))
	if decision != "accept" && decision != "reject" {
		return "", fmt.Errorf("decision 只收 accept|reject（实得 %q）", decision)
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	var t *Task
	if x := s.history[taskID]; x != nil {
		t = x
	} else if x := s.running[taskID]; x != nil {
		t = x
	} else {
		for _, x := range s.queue {
			if x != nil && x.ID == taskID {
				t = x
				break
			}
		}
	}
	if t == nil {
		return "", fmt.Errorf("task %s not found", taskID)
	}
	// ★ 2026-12-14（Mr2109 定：未合并/未派生代码的 done 件也停在人工审）：
	//   UI 已把这类件放进「人工审」，后端若仍只收 manual_review/paused，人一点就报
	//   「任务现态 done 不是人工审」—— 规则和出口必须同源，这里放开 done（限 idea-/decide-）。
	reviewable := t.Status == StatusManualReview || t.Status == StatusPaused ||
		(t.Status == StatusDone &&
			(strings.HasPrefix(t.SliceID, "idea-") || strings.HasPrefix(t.SliceID, "decide-")))
	if !reviewable {
		return "", fmt.Errorf("任务现态 %q 不是人工审（只收 manual_review / paused / idea·decide 的 done）", t.Status)
	}

	now := time.Now()
	outcome := ""
	if decision == "accept" {
		t.applyStatus(StatusDone, now)
		t.CompletedAt = now
		// ★ 2026-12-14（Mr2109：「点了接受就 done 了，然后呢？」）：拍板通过只是**决定**，
		//   活还得有人干 ⇒ 立刻派生一条实现任务（幂等：slice=`impl-<cid>` 已存在就不重复建）。
		s.spawnImplFromDecisionLocked(t, now)
		reading := "人工裁定：通过"
		if strings.TrimSpace(note) != "" {
			reading += " · " + strings.TrimSpace(note)
		} else {
			reading += " · " + taskID
		}
		t.DoneEvidence = &DoneEvidence{
			Kind:       "manual",
			At:         now.UTC().Format(time.RFC3339),
			Machine:    "local",
			ExpectedRC: 0,
			Anchor:     "manual-review · " + taskID,
			After:      DoneReading{Cmd: "zerg task review --accept", RC: 0, Reading: reading},
		}
		s.dropCopiesLocked(taskID)
		s.history[taskID] = t
		outcome = "accepted"
		log.Printf("✔️ scheduler: task %s 人工裁定通过（manual_review → done）", taskID)
	} else {
		t.applyStatus(StatusCancelled, now)
		ca := now
		t.ClosedAt = &ca
		t.ClosedBy = closedByLocal
		t.ClosedReason = "obsolete"
		t.ClosedNote = strings.TrimSpace(note)
		s.dropCopiesLocked(taskID)
		s.history[taskID] = t
		outcome = "rejected"
		log.Printf("✖️ scheduler: task %s 人工裁定否决（manual_review → cancelled）", taskID)
	}
	s.trimHistoryLocked()
	if err := saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting); err != nil {
		return outcome, fmt.Errorf("裁定已生效但落盘失败: %w", err)
	}
	s.dispatchLocked()
	return outcome, nil
}

func (s *MasterScheduler) CancelTask(taskID, reason, note string) (outcome string, err error) {
	// ① 校验: 结案理由必须在闭集内（§11.5——闭集必填，落盘存字符串值）。
	if !isClosedReason(reason) {
		return "", fmt.Errorf("cancel task %s: 结案理由 %q 不在闭集 %v 内", taskID, reason, closedReasonSet)
	}
	s.mu.Lock()

	// ---- ① 校验 + 定位（在 queue 里找——paused 件也留在 queue，只改 status）----
	for i, t := range s.queue {
		if t.ID != taskID {
			continue
		}
		// ★ 2026-12-12（GAP-20261212-04）：`retry`（失败待续）与 `waiting_retry`（等环境）是**两个**
		//   不同状态；原先只放 waiting_retry ⇒ 落 retry 的件既不能 cancel 也不能 pause（两个 400）。
		//   retry 同样是「停着等重派」，撤销它=退场，与 queued/paused 同语义（cancelled ≠ 完成）。
		if t.Status != StatusQueued && t.Status != StatusPaused && t.Status != StatusRetry {
			st := t.Status
			s.mu.Unlock()
			return "", fmt.Errorf("task %s status %s cannot be cancelled (cancellable statuses: queued, paused, retry, waiting_retry)", taskID, st)
		}
		// ② 改态
		t.applyStatus(StatusCancelled, time.Now())
		// ③ 迁容器: 从 queue 摘出 → 落 history（血证 §2.6——只改态不摘容器 ⇒ 并发满 ⇒ 队列卡死）
		s.queue = append(s.queue[:i], s.queue[i+1:]...)
		heap.Init(&s.queue)
		t.markClosed(reason, note)
		s.history[taskID] = t
		// ④ **唯一持久点**（commit point）
		if err := saveTasksForCancel(s.queue, s.running, s.history, s.waiting); err != nil {
			s.mu.Unlock()
			return "", fmt.Errorf("取消任务 %s 落盘失败（**未派发下一个**——本次取消未提交）: %w", taskID, err)
		}
		// ⑤ 只占位不 spawn（锁内纯内存决策）
		pending := s.dispatchDecideLocked()
		s.mu.Unlock()
		// ⑥ 解锁后真拉起（慢 IO 在锁外）
		for _, next := range pending {
			s.bgWg.Add(1)
			go func() { defer s.bgWg.Done(); s.runTask(next) }()
		}
		log.Printf("🚫 scheduler: task %s cancelled (reason=%s)\n", taskID, reason)
		return CancelOutcomeCancelled, nil
	}

	// ---- 不在 queue: 依次排掉 running / waiting，再看 history ----
	if _, ok := s.running[taskID]; ok {
		s.mu.Unlock()
		return "", fmt.Errorf("task %s is running (running tasks cannot be cancelled — terminate first)", taskID)
	}
	if t, ok := s.waiting[taskID]; ok {
		// 2026-10-22 GAP-20261022-02 —— waiting_retry 原先**两个门都不收**
		// （cancel 回「waiting for environment recovery … cannot be cancelled」、terminate 回
		// 「is not running (only running tasks can be stopped)」）⇒ 用户从命令面根本关不掉它，
		// 只能等 30 分钟超时降级 failed 或手改状态文件。
		// 现口径: waiting_retry 是**停着的**（未派发、未占并发槽），撤销它就是「退场」，
		// 与 queued/paused 同一个语义（cancelled ≠ 完成，plan §O-8）⇒ 就地结案。
		// ★ 必须**同时**从 s.waiting 摘掉 —— 留着就会被恢复循环捞回去重新派发（复活）。
		if t.Status != StatusWaitingRetry {
			st := t.Status
			s.mu.Unlock()
			return "", fmt.Errorf("task %s status %s in the waiting partition cannot be cancelled (cancellable statuses: queued, paused, waiting_retry)", taskID, st)
		}
		t.applyStatus(StatusCancelled, time.Now())
		t.markClosed(reason, note)
		delete(s.waiting, taskID)
		s.history[taskID] = t
		if err := saveTasksForCancel(s.queue, s.running, s.history, s.waiting); err != nil {
			s.mu.Unlock()
			return "", fmt.Errorf("取消任务 %s 落盘失败（本次取消未提交）: %w", taskID, err)
		}
		s.mu.Unlock()
		log.Printf("🚫 scheduler: task %s cancelled (reason=%s · 原 waiting_retry，已摘出等待分区)\n", taskID, reason)
		return CancelOutcomeCancelled, nil
	}
	t, ok := s.history[taskID]
	if !ok {
		s.mu.Unlock()
		return "", fmt.Errorf("task %s not found", taskID)
	}
	switch t.Status {
	case StatusQueued, StatusPaused, StatusWaitingRetry, StatusRetry:
		// 2026-10-22 GAP-20261022-01/02 —— 「可恢复态却落在 history」的孤儿件。
		//
		// 制造者: tasks_persist.go::parkUnrecovered（属可恢复集却落在非对应分区 ⇒ 保守留 history、
		// 不派发、**不跨分区重路由**），而 loadPersistedHistory 只从 queue 回队 ⇒ 这些件
		// **永不派发**、投影恒报 queued。撤销面原先只从 queue 认 queued/paused，于是它们一路
		// 落进本 switch 的 default，报出「status queued cannot be cancelled (only queued/paused
		// tasks can be cancelled)」——文案与状态自相矛盾，且件**永远撤不掉**。
		//
		// 处置: 按 status 就地结案（件已在 history，不动容器），写 closed_* 正交标记。
		// ★ 绝不回填 queue —— 回填等于让一件从未派发的孤儿复活并重新派发（§2.5 白名单不动）。
		t.applyStatus(StatusCancelled, time.Now())
		t.markClosed(reason, note)
		if err := saveTasksForCancel(s.queue, s.running, s.history, s.waiting); err != nil {
			s.mu.Unlock()
			return "", fmt.Errorf("取消任务 %s 落盘失败（本次取消未提交）: %w", taskID, err)
		}
		s.mu.Unlock()
		log.Printf("🚫 scheduler: task %s cancelled (reason=%s · history 里的可恢复态孤儿件: 未派发、未回队)\n", taskID, reason)
		return CancelOutcomeCancelled, nil
	case StatusCancelled:
		// 幂等: 关已关的 ⇒ 静默成功、无副作用（§11.2 · F-6）
		s.mu.Unlock()
		return CancelOutcomeAlreadyCancelled, nil
	case StatusDone, StatusFailed:
		// 「已销」: 只打正交标记，**不覆写 status**（§O-8/§O-9——覆写会永久丢掉「到底成没成」）
		t.markClosed(reason, note)
		if err := saveTasksForCancel(s.queue, s.running, s.history, s.waiting); err != nil {
			s.mu.Unlock()
			return "", fmt.Errorf("销案任务 %s 落盘失败: %w", taskID, err)
		}
		st := t.Status
		s.mu.Unlock()
		log.Printf("🗂️ scheduler: task %s closure marked (status=%s unchanged — 已销)\n", taskID, st)
		return CancelOutcomeAlreadyTerminal, nil
	default:
		st := t.Status
		s.mu.Unlock()
		return "", fmt.Errorf("task %s status %s cannot be cancelled (cancellable statuses: queued, paused, waiting_retry)", taskID, st)
	}
}

// RunningCount 运行中任务数（空闲检测用——外部任务队列长度）
func (s *MasterScheduler) RunningCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.running)
}

// QueueLen 队列长度
func (s *MasterScheduler) QueueLen() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.queue)
}

// ============ R7 · 调度器控制面: 暂停派活 / 并发旋钮 / 状态 / 死信回收 ============
// 缺口 GAP-20260927-210（P0 · 暂停派活一等入口 + maxConcurrent 持久化）与
// GAP-20260929-26（P1 · claim/心跳面 + 并发旋钮 + 死信回队）的**服务端落地**。
// 口径（三条硬线）:
//  ① 「暂停派活」与「终止在跑」是**两件事** —— 暂停只把**有效并发**置 0（不再起新的），
//     已在跑的进程一动不动；要停在跑的走既有 TerminateTask。
//  ② 并发上限（configuredMax）与暂停位（dispatchPaused）**都持久化**到统一状态目录的
//     zerg-sched.json —— 重启后 `zerg sched show` 读到的还是上次设的值（不靠人记）。
//  ③ 有效并发 = paused ? 0 : configuredMax —— 单一派生点 applySchedLocked，别处不重算。

// schedStateFileName 调度器配置持久化文件名（统一状态目录下）。
const schedStateFileName = "zerg-sched.json"

// schedConfigFile 测试隔离（照 tasksFile 体例）: 非空 ⇒ 用它；空 ⇒ 走 statepath 状态目录。
var schedConfigFile = ""

// schedConfigPath 调度器配置读写路径。
func schedConfigPath() string {
	if p := strings.TrimSpace(schedConfigFile); p != "" {
		return p
	}
	return statepath.File(schedStateFileName)
}

// persistedSched 调度器配置落盘结构（只存「用户设定」的两个旋钮 —— 不含运行态计数）。
type persistedSched struct {
	SavedAt        time.Time `json:"saved_at"`
	MaxConcurrent  int       `json:"max_concurrent"`  // 用户设定的并发上限
	DispatchPaused bool      `json:"dispatch_paused"` // 是否暂停派活
	// OnceRemaining —— `sched once --count N` 的剩余条数（★ 2026-11-19 Mr2109 定）
	// 0 = 未设。跨重启保留：重启不该白送人一次「跑满 N 条」的承诺。
	OnceRemaining int `json:"once_remaining,omitempty"`
	// OnceOnly —— 本批名单（sched once --only）：重启也记得「只跑这几条」
	OnceOnly []string `json:"once_only,omitempty"`
}

// applySchedLocked 由 configuredMax/dispatchPaused 派生**有效** maxConcurrent（调用方持锁）。
func (s *MasterScheduler) applySchedLocked() {
	if s.dispatchPaused {
		s.maxConcurrent = 0
		return
	}
	s.maxConcurrent = s.configuredMax
}

// saveSchedConfigLocked 原子写调度器配置（调用方持锁）—— 同 tasks_persist.go 的落盘纪律
// （同目录临时件 → fsync → rename → fsync 目录；失败返回 error，不静默吞）。
func (s *MasterScheduler) saveSchedConfigLocked() error {
	var only []string
	for id := range s.onceOnly {
		only = append(only, id)
	}
	sort.Strings(only)
	data := persistedSched{SavedAt: time.Now(), MaxConcurrent: s.configuredMax, DispatchPaused: s.dispatchPaused,
		OnceRemaining: s.onceRemaining, OnceOnly: only}
	buf, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("调度器配置序列化失败: %w", err)
	}
	dst := schedConfigPath()
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("调度器配置目录不可用（%s）: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".sched-*.tmp")
	if err != nil {
		return fmt.Errorf("调度器配置临时件创建失败（%s）: %w", dir, err)
	}
	tmpName := tmp.Name()
	fail := func(step string, e error) error {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return fmt.Errorf("调度器配置%s失败（%s）: %w", step, tmpName, e)
	}
	if _, err := tmp.Write(buf); err != nil {
		return fail("写入临时件", err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		return fail("设置权限", err)
	}
	if err := tmp.Sync(); err != nil {
		return fail("fsync", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("调度器配置关闭临时件失败（%s）: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, dst); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("调度器配置原子替换失败（%s → %s）: %w", tmpName, dst, err)
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

// loadSchedConfigLocked 读调度器配置并应用（调用方持锁 —— 由 Start 调一次）。
// 件不存在（首跑）⇒ 保持构造参数给的默认（与改动前逐字同行为）；件损坏/非法值 ⇒ 响亮报 + 用默认。
func (s *MasterScheduler) loadSchedConfigLocked() {
	readPath := schedConfigPath()
	buf, err := os.ReadFile(readPath)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("⚠️ 调度器配置读盘失败（%s）: %v —— 用构造参数的默认并发 %d", readPath, err, s.configuredMax)
		}
		s.applySchedLocked()
		return
	}
	var data persistedSched
	if err := json.Unmarshal(buf, &data); err != nil {
		log.Printf("❌ 调度器配置件损坏（%s · %d 字节）: %v —— 用构造参数的默认并发 %d", readPath, len(buf), err, s.configuredMax)
		s.applySchedLocked()
		return
	}
	if data.MaxConcurrent < 0 {
		log.Printf("⚠️ 调度器配置并发为负（%d）—— 忽略、用默认 %d", data.MaxConcurrent, s.configuredMax)
		s.applySchedLocked()
		return
	}
	s.configuredMax = data.MaxConcurrent
	s.dispatchPaused = data.DispatchPaused
	s.onceRemaining = data.OnceRemaining
	if len(data.OnceOnly) > 0 {
		s.onceOnly = map[string]bool{}
		for _, id := range data.OnceOnly {
			s.onceOnly[id] = true
		}
	}
	s.applySchedLocked()
	pausedWord := "运行中"
	if s.dispatchPaused {
		pausedWord = "已暂停"
	}
	log.Printf("⚙️ 调度器配置已加载（%s）: 并发上限 %d · 派活%s · 有效并发 %d", readPath, s.configuredMax, pausedWord, s.maxConcurrent)
}

// SetOnce 设「跑满 N 条自动暂停」（N=0 取消）。★ 2026-11-19 Mr2109 定。
//
// 为什么在服务端计数、而不是让脚本自己数：脚本一断（重启/被杀）承诺就丢了；
// 计数落盘 ⇒ 主控重启后仍然记得"还欠几条就暂停"。
func (s *MasterScheduler) SetOnce(n int, only []string) error {
	if n < 0 {
		return fmt.Errorf("count 要非负整数（0=取消），给的是 %d", n)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onceRemaining = n
	s.onceOnly = nil
	if len(only) > 0 {
		s.onceOnly = map[string]bool{}
		for _, id := range only {
			if id = strings.TrimSpace(id); id != "" {
				s.onceOnly[id] = true
			}
		}
		if n == 0 {
			s.onceRemaining = len(s.onceOnly) // 只给名单没给条数 ⇒ 按名单条数
		}
	}
	if err := s.saveSchedConfigLocked(); err != nil {
		return err
	}
	log.Printf("🎯 scheduler: sched once 已设 —— 再收口 %d 条即自动暂停", n)
	return nil
}

// pushQueueLocked —— **入队唯一入口**：同 id 已在队列 ⇒ 先摘掉旧行，再压入。
//
// 病灶（2026-11-21 实测）：全仓 41 处 `heap.Push(&s.queue, …)` 各自直接压、不查重。
// 任务被「重派 / 放回 / 暂停后恢复」多次后，同一个 id 在队列里会出现 2–4 份
// （实测 `queue` 167 行只对应 58 个 id）⇒ 派发计数、并发槽位、`sched show` 的 queued
// 全部失真，还出现过「报 2/2 实际只跑 1 条」、同一任务被重复派发。
// 从今往后入队只走这里；直接 heap.Push 视为缺陷。
func (s *MasterScheduler) pushQueueLocked(t *Task) {
	if t == nil {
		return
	}
	// ★ 2026-12-13（实测：兜底闸从队列摘掉后，另一条路又把它推回来 ⇒ 仍是 queued）：
	//   回队是**唯一入口**，就在这里拦住已终止件 —— 摘队/回队/派发三处都堵上才算真终止。
	if t.UserTerminated {
		s.history[t.ID] = t
		log.Printf("🧹 scheduler: task %s 已终止（UserTerminated）⇒ 拒绝回队", t.ID)
		return
	}
	if len(s.queue) > 0 {
		kept := make([]*Task, 0, len(s.queue))
		for _, x := range s.queue {
			if x.ID != t.ID {
				kept = append(kept, x)
			}
		}
		if len(kept) != len(s.queue) {
			s.queue = kept
			heap.Init(&s.queue)
		}
	}
	heap.Push(&s.queue, t)
}

// consumeOnceLocked 每条任务收口时调用（调用方持锁）：数到位就自动暂停派活。
// 只数「真结账」的收口（done / manual_review / cancelled）；waiting_retry/retry/queued 不算。
func (s *MasterScheduler) consumeOnceLocked(taskID, st string) {
	if s.onceRemaining <= 0 {
		return
	}
	switch st {
	case StatusDone, StatusManualReview, StatusCancelled, "paused":
		// ★ paused（转人工）也算一条收口：否则本批 3 条里有 2 条转人工时 once 永远到不了 0，
		//   调度器会继续吃队列（实测今天这批就是 3 条只结 2 条）。
	default:
		return
	}
	// 出本批名单（settle 即离开本批）
	if len(s.onceOnly) > 0 {
		delete(s.onceOnly, taskID)
	}
	s.onceRemaining--
	if s.onceRemaining == 0 {
		s.dispatchPaused = true
		s.applySchedLocked()
		log.Printf("⏸️ scheduler: sched once 已满额 ⇒ 自动暂停派活")
	} else {
		log.Printf("🎯 scheduler: sched once 还剩 %d 条", s.onceRemaining)
	}
	if err := s.saveSchedConfigLocked(); err != nil {
		log.Printf("⚠️ scheduler: sched once 计数落盘失败: %v", err)
	}
}

// SchedClaim 一条在跑任务的领取面（claim/heartbeat 现读行）。
type SchedClaim struct {
	ID          string `json:"id"`
	Status      string `json:"status"`
	Model       string `json:"model"`
	ClaimedAt   string `json:"claimed_at"`
	ClaimedBy   string `json:"claimed_by"`
	HeartbeatAt string `json:"heartbeat_at"`
}

// SchedState 调度器状态快照（只读面 —— GAP-20260927-210 ② · GAP-20260929-26 ①）。
type SchedState struct {
	MaxConcurrent  int            `json:"max_concurrent"`           // 用户设定的并发上限
	OnceRemaining  int            `json:"once_remaining"`           // `sched once` 剩余条数（0=未设）
	EffectiveMax   int            `json:"effective_max"`            // 有效并发（paused ⇒ 0）
	DispatchPaused bool           `json:"dispatch_paused"`          // 是否已暂停派活
	Running        int            `json:"running"`                  // 在跑条数
	Queued         int            `json:"queued"`                   // 队列条数（含 paused —— 与 task ls 口径对齐）
	Paused         int            `json:"paused"`                   // 队列中 paused 条数（Queued 的子集）
	WaitingRetry   int            `json:"waiting_retry"`            // 等环境恢复条数
	Claimed        []SchedClaim   `json:"claimed"`                  // 在跑条目的领取面
	QueueByModel   map[string]int `json:"queue_by_model,omitempty"` // 队列按模型计数（排除 paused）
	// IslandWarn —— 判据16「孤岛上限」的**告警**面（2026-12-08 Mr2109 拍：阈值 600s · 只告警不阻断）。
	// 每条形如 `<模型>: 最老等待 <N>s > 600s`；空 = 无孤岛超限。✗ 不改派单行为。
	IslandWarn []string `json:"island_warn,omitempty"`
	// OldestWaitByModel 该模型分区里最老一条已等待秒数（排除 paused；判据16 孤岛有界要用）。
	// ★ 2026-12-07（判据16）：数据源是 Task.CreatedAt —— 实测它只在首次入队写一次、
	//   pause/retry 都不重置（Q13 取证），所以不会被重试刷新而失真。
	//   0 = 该模型没有排队（键不出现）；缺键 ≠ 0 秒，调用方别把两者混用。
	OldestWaitByModel map[string]int `json:"oldest_wait_by_model,omitempty"`
}

// SchedState 取调度器状态快照（只读 · 加锁一拍）。
func (s *MasterScheduler) SchedState() SchedState {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := SchedState{
		MaxConcurrent:     s.configuredMax,
		OnceRemaining:     s.onceRemaining,
		EffectiveMax:      s.maxConcurrent,
		DispatchPaused:    s.dispatchPaused,
		Running:           len(s.running),
		Queued:            len(s.queue),
		WaitingRetry:      len(s.waiting),
		Claimed:           []SchedClaim{},
		QueueByModel:      map[string]int{},
		OldestWaitByModel: map[string]int{},
	}
	for id, t := range s.running {
		c := SchedClaim{ID: id, Status: t.Status, Model: t.Model, ClaimedBy: t.ClaimedBy}
		if t.ClaimedAt != nil {
			c.ClaimedAt = t.ClaimedAt.UTC().Format(time.RFC3339)
		}
		if t.HeartbeatAt != nil {
			c.HeartbeatAt = t.HeartbeatAt.UTC().Format(time.RFC3339)
		}
		st.Claimed = append(st.Claimed, c)
	}
	oldest := map[string]time.Time{} // 每个模型最早入队时刻（判据16）
	for _, t := range s.queue {
		if t.Status == "paused" {
			st.Paused++
			continue
		}
		if t.Model != "" {
			st.QueueByModel[t.Model]++
			// CreatedAt 零值 = 老件无时间戳 ⇒ 不参与最老计算（不拿 0 冒充「等了很久」）
			// ★ 2026-12-08（对抗复核反例）：`CreatedAt` 只在**首次入队**写一次，
			//   retry / 重新入队**不重置** ⇒ 老任务一重新排队就报「最老等待 700s」（假孤岛）。
			//   取 `max(CreatedAt, UpdatedAt)`：`UpdatedAt` = 末次状态变化 ⇒ 排队中即「本次入队时刻」。
			at := t.CreatedAt
			if t.UpdatedAt.After(at) {
				at = t.UpdatedAt
			}
			if !at.IsZero() {
				if cur, ok := oldest[t.Model]; !ok || at.Before(cur) {
					oldest[t.Model] = at
				}
			}
		}
	}
	// ★ 判据16「孤岛上限」（2026-12-08 拍板：阈值 600s · **只告警不阻断**）：
	//   某模型分区里最老一条已等待超阈值 ⇒ 记一条告警（进状态面 + 服务端日志各一行），
	//   ✗ 不动派单、✗ 不改任务状态。口径：`OldestWaitByModel` 算出来就必须有人消费，
	//   否则它就是死读数（本族今天已经踩过一次：`d.failed` 算了没人用）。
	var warnModels []string
	for m, at := range oldest {
		if sec := int(time.Since(at).Seconds()); sec > 0 {
			st.OldestWaitByModel[m] = sec
			if sec > islandWaitWarnSec {
				warnModels = append(warnModels, fmt.Sprintf("%s: 最老等待 %ds > %ds", m, sec, islandWaitWarnSec))
			}
		}
	}
	if len(warnModels) > 0 {
		sort.Strings(warnModels)
		st.IslandWarn = warnModels
		log.Printf("[孤岛上限] %s（判据16 · 只告警不阻断）", strings.Join(warnModels, " · "))
	}
	sort.Slice(st.Claimed, func(i, j int) bool { return st.Claimed[i].ID < st.Claimed[j].ID })
	return st
}

// islandWaitWarnSec —— 判据16「孤岛上限」告警阈值（秒）。2026-12-08 Mr2109 拍：**只告警不阻断**。
const islandWaitWarnSec = 600

// IslandLimit —— 判据16「孤岛上限」的**硬线**（2026-12-08 Mr2109 拍：N=3）。
//
// 口径：排队已等 > islandWaitWarnSec 的件算「孤岛」（发起者可能已走、位子却占着）。
// 累计到 IslandLimit ⇒ **本轮停止派新活**（不是杀孤岛，只是不再往里塞），
// 这样正常件永远有位子、故障被显性化。✗ 不要把它做成「自动清理」——清理要人判。
const IslandLimit = 3

// islandCountLocked —— 当前孤岛件数（调用方持锁；paused 不计）。
func (s *MasterScheduler) islandCountLocked(now time.Time) int {
	n := 0
	for _, t := range s.queue {
		if t.Status == "paused" {
			continue
		}
		at := t.CreatedAt
		if t.UpdatedAt.After(at) {
			at = t.UpdatedAt
		}
		if at.IsZero() {
			continue
		}
		if now.Sub(at) > islandWaitWarnSec*time.Second {
			n++
		}
	}
	return n
}

// PauseDispatch 暂停派活（一等入口 —— 缺口 GAP-20260927-210 ①）。
// 只把**有效并发**置 0（不再起新的）；在跑的进程一动不动（要停在跑的 ⇒ TerminateTask）。
// 持久化: 写 configuredMax/dispatchPaused ⇒ 重启后仍是暂停态。
func (s *MasterScheduler) PauseDispatch() error {
	s.mu.Lock()
	s.dispatchPaused = true
	s.applySchedLocked()
	if err := s.saveSchedConfigLocked(); err != nil {
		s.mu.Unlock()
		return err
	}
	s.mu.Unlock()
	log.Printf("⏸️ scheduler: dispatch paused (configured max=%d — running tasks untouched)", s.configuredMax)
	return nil
}

// ResumeDispatch 恢复派活（回到用户设定的并发上限并立即派发积压）。
func (s *MasterScheduler) ResumeDispatch() error {
	s.mu.Lock()
	s.dispatchPaused = false
	s.applySchedLocked()
	if err := s.saveSchedConfigLocked(); err != nil {
		s.mu.Unlock()
		return err
	}
	s.dispatchLocked()
	s.mu.Unlock()
	log.Printf("▶️ scheduler: dispatch resumed (effective max=%d)", s.maxConcurrent)
	return nil
}

// SetMaxConcurrent 设并发上限（显式旋钮 —— 缺口 GAP-20260929-26 ②；非负整数）。
// 不解除暂停（只改记住的上限）；未暂停时立即按新上限派发。
func (s *MasterScheduler) SetMaxConcurrent(n int) error {
	if n < 0 {
		return fmt.Errorf("并发上限要非负整数（给的是 %d）", n)
	}
	s.mu.Lock()
	s.configuredMax = n
	s.applySchedLocked()
	if err := s.saveSchedConfigLocked(); err != nil {
		s.mu.Unlock()
		return err
	}
	if !s.dispatchPaused {
		s.dispatchLocked()
	}
	s.mu.Unlock()
	log.Printf("⚙️ scheduler: max concurrency set to %d (paused=%t)", n, s.dispatchPaused)
	return nil
}

// deadLetterTimeout 心跳超时（超过它无刷新且进程已丢 ⇒ 判死信 —— 缺口 GAP-20260929-26 ③）。
const deadLetterTimeout = 10 * time.Minute

// touchHeartbeat 刷新一条在跑任务的心跳（runTask 起跑调）。
func (s *MasterScheduler) touchHeartbeat(taskID string) {
	s.mu.Lock()
	if t, ok := s.running[taskID]; ok {
		now := time.Now()
		t.HeartbeatAt = &now
		if t.ClaimedAt == nil {
			t.ClaimedAt = &now
		}
		if t.ClaimedBy == "" {
			t.ClaimedBy = "local"
		}
	}
	s.mu.Unlock()
}

// heartbeatSweep 给「进程仍活着」的在跑任务刷心跳（自加锁）。
// 依据 = CA 进程存活（cmd.Process 非空且 ProcessState 未置 ⇒ 未回收）。flow=zerg 是进程内
// 状态机（无外部进程可探）⇒ 不计入死信判定（保守：不据心跳收它）。返回刷新的条数。
func (s *MasterScheduler) heartbeatSweep() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	alive := 0
	for _, t := range s.running {
		if t.Flow == "zerg" {
			continue
		}
		if t.cmd != nil && t.cmd.Process != nil && t.cmd.ProcessState == nil {
			hb := now
			t.HeartbeatAt = &hb
			alive++
		}
	}
	return alive
}

// ReclaimDeadLetters 死信回收（缺口 GAP-20260929-26 ③）—— 扫在跑任务里
// 「非 zerg-flow · 进程已丢 · 心跳距上次刷新超过 deadLetterTimeout」的件:
// 尝试 ≤3 次 ⇒ 回队重派；超过 ⇒ 标 failed 落因。返回被处理的 id 清单（空 = 无死信）。
// 调用方无需持锁。★ 存活进程的心跳由 heartbeatSweep 持续刷新 ⇒ 长任务不会被误收。
func (s *MasterScheduler) ReclaimDeadLetters() []string {
	return s.reclaimDeadLettersAfter(deadLetterTimeout)
}

func (s *MasterScheduler) reclaimDeadLettersAfter(timeout time.Duration) []string {
	s.mu.Lock()
	now := time.Now()
	var dead []*Task
	for _, t := range s.running {
		if t.Flow == "zerg" {
			continue // 进程内状态机 —— 无外部进程、不据心跳收（保守）
		}
		if t.cmd != nil && t.cmd.Process != nil && t.cmd.ProcessState == nil {
			continue // 进程仍活 ⇒ 不是死信
		}
		hb := t.HeartbeatAt
		if hb == nil {
			hb = t.ClaimedAt
		}
		if hb == nil {
			continue // 无心跳面（旧件）—— 不据此判死
		}
		if now.Sub(*hb) > timeout {
			dead = append(dead, t)
		}
	}
	if len(dead) == 0 {
		s.mu.Unlock()
		return nil
	}
	ids := make([]string, 0, len(dead))
	for _, t := range dead {
		if t.cmd != nil && t.cmd.Process != nil {
			_ = t.cmd.Process.Kill() // 进程句柄还在（已退出未回收）—— 补一刀，防僵尸
		}
		delete(s.running, t.ID)
		t.ClaimedAt = nil
		t.ClaimedBy = ""
		t.HeartbeatAt = nil
		t.cmd = nil
		t.RetryCount++
		if t.RetryCount > 3 {
			t.FailReason = fmt.Sprintf("死信：心跳超时 %s 无刷新且进程已丢（已重派 %d 次）—— 标 failed 待查", timeout, t.RetryCount)
			t.applyStatus(StatusFailed, now)
			s.history[t.ID] = t
			log.Printf("☠️ scheduler: task %s dead-letter → failed (%s no heartbeat, process gone, retries %d)", t.ID, timeout, t.RetryCount)
		} else {
			t.applyStatus(StatusQueued, now)
			t.FailReason = fmt.Sprintf("死信回收：心跳超时 %s 且进程已丢 —— 回队重派（attempt %d/3）", timeout, t.RetryCount)
			s.pushQueueLocked(t)
			log.Printf("♻️ scheduler: task %s dead-letter reclaim → re-queued (%s no heartbeat, attempt %d/3)", t.ID, timeout, t.RetryCount)
		}
		ids = append(ids, t.ID)
	}
	if err := saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting); err != nil {
		log.Printf("⚠️ 任务落盘失败: %v\n", err)
	}
	s.dispatchLocked()
	s.mu.Unlock()
	return ids
}

// ---- HTTP 处理器（本件与 handlers.go 同包；R7 排他锁不许碰 handlers.go，
//      故 sched 面处理器定义在此；路由登记由父代理串行落 core/cmd/zerg-core/main.go）----

// SchedStateHandler GET /api/sched —— 调度器状态（只读）。
func (h *Handlers) SchedStateHandler(w http.ResponseWriter, r *http.Request) {
	if h.Scheduler == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "SCHEDULER_NOT_STARTED", "总调度器未启动")
		return
	}
	writeJSON(w, http.StatusOK, h.Scheduler.SchedState())
}

// SchedPauseHandler POST /api/sched/pause —— 暂停派活。
func (h *Handlers) SchedPauseHandler(w http.ResponseWriter, r *http.Request) {
	if h.Scheduler == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "SCHEDULER_NOT_STARTED", "总调度器未启动")
		return
	}
	if err := h.Scheduler.PauseDispatch(); err != nil {
		writeErrorCode(w, http.StatusBadRequest, "SCHED_PAUSE_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, h.Scheduler.SchedState())
}

// SchedResumeHandler POST /api/sched/resume —— 恢复派活。
func (h *Handlers) SchedResumeHandler(w http.ResponseWriter, r *http.Request) {
	if h.Scheduler == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "SCHEDULER_NOT_STARTED", "总调度器未启动")
		return
	}
	if err := h.Scheduler.ResumeDispatch(); err != nil {
		writeErrorCode(w, http.StatusBadRequest, "SCHED_RESUME_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, h.Scheduler.SchedState())
}

// SchedSetHandler POST /api/sched/set?max=<N> —— 设并发上限。
func (h *Handlers) SchedSetHandler(w http.ResponseWriter, r *http.Request) {
	maxStr := strings.TrimSpace(r.URL.Query().Get("max"))
	n, err := strconv.Atoi(maxStr)
	if maxStr == "" || err != nil || n < 0 {
		writeErrorCode(w, http.StatusBadRequest, "BAD_MAX", "max 要非负整数（query: ?max=<N>）")
		return
	}
	if h.Scheduler == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "SCHEDULER_NOT_STARTED", "总调度器未启动")
		return
	}
	if err := h.Scheduler.SetMaxConcurrent(n); err != nil {
		writeErrorCode(w, http.StatusBadRequest, "SCHED_SET_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, h.Scheduler.SchedState())
}

// SchedOnceHandler POST /api/sched/once?count=<N> —— 跑满 N 条自动暂停（N=0 取消）。
func (h *Handlers) SchedOnceHandler(w http.ResponseWriter, r *http.Request) {
	countStr := strings.TrimSpace(r.URL.Query().Get("count"))
	n, err := strconv.Atoi(countStr)
	if countStr == "" || err != nil || n < 0 {
		writeErrorCode(w, http.StatusBadRequest, "BAD_COUNT", "count 要非负整数（query: ?count=<N>）")
		return
	}
	if h.Scheduler == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "SCHEDULER_NOT_STARTED", "总调度器未启动")
		return
	}
	var only []string
	if v := strings.TrimSpace(r.URL.Query().Get("only")); v != "" {
		only = strings.Split(v, ",")
	}
	if err := h.Scheduler.SetOnce(n, only); err != nil {
		writeErrorCode(w, http.StatusBadRequest, "SCHED_ONCE_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, h.Scheduler.SchedState())
}

// PauseTask 暂停/继续排队任务（queued→paused / paused→queued——2026-08-21 Mr2109右键功能）
func (s *MasterScheduler) PauseTask(taskID string, pause bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.queue {
		if t.ID == taskID {
			// ★ 2026-12-12（GAP-20261212-04）：`retry`（失败待续）也可暂停 —— 它与 queued 一样
			//   停着等重派，原先只认 queued ⇒ 落 retry 的件暂停回「status retry cannot be paused」。
			if pause && (t.Status == "queued" || t.Status == "retry") {
				t.Status = "paused"
				log.Printf("⏸️ scheduler: task %s paused", taskID)
				return nil
			}
			if !pause && t.Status == "paused" {
				// ★ 已终止件不许被 resume 拉回队列（与 applyStatus 闸同一口径）
				if t.UserTerminated {
					t.Status = "failed"
					log.Printf("🧹 scheduler: task %s 已终止 ⇒ 拒绝 resume", taskID)
					return nil
				}
				t.Status = "queued"
				now := time.Now()
				t.ResumedAt = &now // 续跑宽限：暂停期间不算无进展
				log.Printf("▶️ scheduler: task %s resumed（续跑宽限已置）", taskID)
				// 2026-09-09: 恢复即派发(同 RetryTask 修复——防恢复后空等)
				s.dispatchLocked()
				return nil
			}
			return fmt.Errorf("task %s status %s cannot be %s", taskID, t.Status, map[bool]string{true: "paused", false: "resumed"}[pause])
		}
	}
	// ★ 2026-12-12（GAP-20261212-04 附带）：件不在队列时给能指路的拒词 ——
	//   history 里的 retry/waiting_retry 孤儿件「暂停」没有意义（它本来就不排队），
	//   用户真正想要的是「撤掉它」，而那条正门是 cancel（现支持 retry）。
	if t, ok := s.history[taskID]; ok {
		// ★ 模式 B（2026-12-13 Mr2109）：失败/挂起转人工的件**必须能再启用并接得上**。
		//   原来这里只劝 cancel ⇒ 人工审完没法继续。口径：paused/retry/waiting_retry 的 history 件
		//   恢复 = 放回队列（步键/Partial/交接单都在，续跑自动跳过已完成步）。
		if !pause && (t.Status == "paused" || t.Status == "retry" || t.Status == "waiting_retry") {
			delete(s.history, taskID)
			now := time.Now()
			t.ResumedAt = &now
			t.DeviceDownSince = nil
			t.WaitingSince = nil
			t.applyStatus(StatusQueued, now)
			s.pushQueueLocked(t)
			log.Printf("▶️ scheduler: task %s 从 history(%s) 恢复入队（续跑：已完成步由步键跳过）", taskID, t.Status)
			s.dispatchLocked()
			return nil
		}
		return fmt.Errorf("task %s 不在队列（history · status=%s）⇒ 暂停/恢复无对象；要退场请用 `zerg task cancel %s --reason obsolete --confirm=%s --yes`", taskID, t.Status, taskID, taskID)
	}
	return fmt.Errorf("task %s is not in the queue", taskID)
}

// ReopenTask —— done（终态）改判回 queued（GAP-20261118-04）。
//
// 为什么不复用 RetryTask：RetryTask 只认 failed/retry/paused/waiting_retry（非终态回队），
// 而 done 是**吸收态**（IsTerminal）。改判不是「重试」，是「人把结论推翻了」⇒ 单开一条口子，
// 且必须带 why（人签语义：谁推翻、凭什么），why 落 FailReason 供审计。
func (s *MasterScheduler) ReopenTask(taskID, why string) error {
	why = strings.TrimSpace(why)
	if why == "" {
		return fmt.Errorf("改判必须给理由（why 为空 ⇒ 拒执）")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.history {
		if t.ID != taskID {
			continue
		}
		if t.Status != StatusDone {
			return fmt.Errorf("只有 done 能改判（现 status=%s）", t.Status)
		}
		t.applyStatus(StatusQueued, time.Now())
		t.Attempt = 0
		t.RetryCount = 0
		t.FailReason = "人工改判（done→queued）：" + why
		delete(s.history, taskID)
		s.pushQueueLocked(t)
		_ = saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting)
		log.Printf("↩ scheduler: task %s 改判回队（why=%s）", taskID, why)
		s.dispatchLocked()
		return nil
	}
	return fmt.Errorf("history 里没有任务 %s", taskID)
}

// RetryTask 重跑任务（failed→queued——同 ID——RetryCount 重置——2026-08-21 Mr2109右键功能）
func (s *MasterScheduler) RetryTask(taskID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.history {
		// ★ 2026-11-18：`retry` 与 `failed` 都是「非终态、可重跑」。
		// 原实现只认 failed ⇒ 50 条 retry（待续）永远回不了队，`task retry` 一律 TASK_RETRY_FAILED
		// （GAP-20261118-06 实测）。两者语义差别只是「有没有试过」，都要能回来。
		// ★ 2026-11-19：`paused`（续跑 3 次仍未完 ⇒ 转人工）也是**非终态**，必须能回队。
		// 实测：两条任务转人工后 `task retry`/`task resume` 全拒（一个只认 failed/retry，
		// 一个只在 queue 里找）⇒ 任务困在 history，没有口子能救。
		if t.ID == taskID && (t.Status == "failed" || t.Status == "retry" || t.Status == "paused" || t.Status == "waiting_retry") {
			// ★ 2026-12-14（实测）：加了「已终止件不许回队」三道闸之后，人工撤单的件
			//   在 UI 右键"重跑"会**毫无反应**（applyStatus/pushQueueLocked 双闸拦死）。
			//   显式重跑是用户改主意 ⇒ 在这里清掉终止标记，语义才闭环。
			t.UserTerminated = false
			t.applyStatus(StatusQueued, time.Now())
			t.RetryCount = 0
			t.FailReason = ""
			// 重新排队 ⇒ 给它一轮新的重试预算（否则 attempt 已到 3 的任务一进去就转人工）
			t.Attempt = 0
			s.pushQueueLocked(t)
			// ★ 2026-11-17：**改完必须落盘**。原来只推堆不存，进程一重启这批重试全丢
			// （实测 49 条重试成功但 state 文件 mtime 一直没变）。
			// 从 history 摘掉（否则同一件同时在 queue 与 history，列表会出现两条）
			delete(s.history, taskID)
			_ = saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting)
			log.Printf("🔁 scheduler: task %s manually re-run (context menu — same ID)", taskID)
			// 2026-09-09 修复（write v1.0.1 验收实证——卡 queued 10 分钟根因）:
			// 只推堆不派发 → 无后续事件则永不执行——补派发
			s.dispatchLocked()
			return nil
		}
	}
	return fmt.Errorf("task %s not found or not re-runnable", taskID)
}

// ResetTask —— **完全重新跑**（★ 2026-11-19 Mr2109 定）：把任务初始化成「从没跑过」，再进队列。
//
// 与 retry / resume 的分界：
//
//	· retry/resume = 续跑，步进度与证据全保留；
//	· reset = 全新，清步进度、清结构判定（让评估回合重判普通/复合与步数）、换新会话、
//	  工作目录改名备份（不删，可复盘；也避免旧产物让新判据误通过）。
//
// keepStructure=true 时只清进度、不重拆（步清单本身是对的，只是要重做）。
func (s *MasterScheduler) ResetTask(taskID string, keepStructure bool, keepProgress bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var task *Task
	if t, ok := s.running[taskID]; ok {
		task = t
	}
	if task == nil {
		for _, t := range s.queue {
			if t.ID == taskID {
				task = t
				break
			}
		}
	}
	if task == nil {
		if t, ok := s.waiting[taskID]; ok {
			task = t
		}
	}
	if task == nil {
		if t, ok := s.history[taskID]; ok {
			task = t
		}
	}
	if task == nil {
		return fmt.Errorf("账里没有任务 %s", taskID)
	}
	// ★ 治本⑥（Mr2109 2026-12-16 定）：保留进度续跑 —— 只从第一个未完成步续，不推倒重来。
	if keepProgress {
		return s.resumeTaskKeepProgressLocked(task)
	}
	// ① 步进度全清
	for i := range task.Steps {
		task.Steps[i].Done = false
		task.Steps[i].Evidence = ""
		task.Steps[i].Partial = ""
		task.Steps[i].Degraded = false
		task.Steps[i].ArtifactSHA = ""
		task.Steps[i].FailCount = 0
		task.Steps[i].FailKind = ""
	}
	// ② ★ 2026-12-16 治本①（Mr2109 定 · 规格与进度分离）：reset 只清**进度**，
	//   不再从 SubmitSnapshot 恢复「刚提交那一刻」的 steps/acceptance/description
	//   —— 今晚实测：reset 会把后来 step edit / acceptance set 敲的硬规格、硬判据全部抹回
	//   原始泛泛步骤/弱验收（片2/4/7/8 每 reset 一次就要重敲一遍）。现行口径：
	//   · 规格（Steps/Acceptance/Description/Structure/Model…）= 当前版本，reset 不动；
	//   · 进度（Done/Evidence/Partial/Degraded/ArtifactSHA/FailCount/FailKind/Attempt/
	//     RetryCount/StopStep/Session/StepSessions/步键）= 清（见上循环与下段）。
	//   要回到提交快照请走显式命令（不是 reset）。
	task.StructureRev++
	// 步键（幂等键）清掉：进度清零后重跑该步不得被旧键 done/pending 挡住（B 同源）。
	if sr := stepKeyRoot(taskID); sr != "" {
		_ = os.RemoveAll(filepath.Join(sr, ".stepkeys"))
	}
	// ★ 2026-12-16 治本（片3 实测：reset 后重派报「第 1 步任务账没记但跑账本有 ⇒ 跳过」，
	//   可工作树早已归零到 main、0 提交 ⇒ 假跳过导致后续步判据缺测试 rc=1）。
	//   reset 把旧跑账本改名归档（审计只追加，不删）⇒ 新一轮只认新账。
	if rp := taskRunLedgerPath(taskID); rp != "" {
		if _, rerr := os.Stat(rp); rerr == nil {
			_ = os.Rename(rp, rp+".reset-"+time.Now().Format("20060102-150405"))
		}
	}
	// ③ 任务级计数与会话
	task.Attempt = 0
	task.RetryCount = 0
	task.StopStep = 0
	task.FailReason = ""
	task.SessionID = ""
	// ★ 2026-12-14（助手实测）：**重置必须清掉 UserTerminated / 等待计时 / 会话账** ——
	//   原来不清 ⇒ terminate 后 reset 的件一派发就撞「执行体已被用户终止（不归队）」⇒ 秒败。
	task.UserTerminated = false
	task.WaitingSince = nil
	task.DeviceDownSince = nil
	task.StepSessions = nil
	// ★ 2026-12-15（实测 rollback-v2 / approval-gate-v3）：reset 后重派，心跳在跳但 trace 文件还是
	//   旧的（停在上次跑）⇒ 工具静默 5916s ⇒ 立刻被判 stall 落 paused。reset 把 trace 时刻追到现在。
	if tp := TaskTracePath(task.ID); tp != "" {
		nowT := time.Now()
		if _, serr := os.Stat(tp); serr == nil {
			_ = os.Chtimes(tp, nowT, nowT)
		}
	}
	// ★ 2026-12-16 治本①：reset 不再清 notes（评估告警/硬规格历史属规格面信息，清掉又要重敲）。
	task.Notes = append(task.Notes, "已重置（进度清零；规格保留当前版本）")
	log.Printf("♻️ scheduler: task %s reset（规格保留 · 进度清）", taskID)
	delete(s.history, taskID)
	delete(s.waiting, taskID)
	// ★ 2026-12-15（实测：reset 后任务一边在 QUE 排队、一边 RUN 里还留着旧副本占槽 ⇒ 4/4 永不派发）
	//   reset 也要摘 running 副本；旧 goroutine 回写时因状态不匹配不再算数。
	delete(s.running, taskID)
	// ★ 2026-12-15：reset 同时归档该任务的旧步骤会话（否则 UI 仍列着旧的「第 1 步」会话，看着不像重置过）
	if s.chatStore != nil {
		if n, aerr := s.chatStore.ArchiveSessionsByTask(taskID); aerr != nil {
			log.Printf("⚠️ scheduler: task %s reset 归档旧会话失败：%v", taskID, aerr)
		} else if n > 0 {
			log.Printf("🧹 scheduler: task %s reset 归档旧步骤会话 %d 条", taskID, n)
		}
	}
	task.applyStatus(StatusQueued, time.Now())
	s.pushQueueLocked(task)
	// ④ 工作目录改名备份（不删）
	if wt := strings.TrimSpace(task.WorktreePath); wt != "" {
		if werr := ResetTaskWorktree(wt); werr != nil {
			log.Printf("⚠️ scheduler: task %s 重置任务树失败：%v", taskID, werr)
		} else {
			log.Printf("🧹 scheduler: task %s 任务树已归零到 main（完全重跑）", taskID)
		}
	}
	if dir := filepath.Join(taskWorkRoot(), taskID); dir != "" {
		if _, err := os.Stat(dir); err == nil {
			bak := dir + ".reset-" + time.Now().Format("20060102-150405")
			if err := os.Rename(dir, bak); err == nil {
				log.Printf("📦 scheduler: task %s 工作目录已备份 → %s", taskID, filepath.Base(bak))
			}
		}
	}
	_ = saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting)
	log.Printf("🆕 scheduler: task %s 已完全重置（keepStructure=%v）⇒ 回队", taskID, keepStructure)
	s.dispatchLocked()
	return nil
}

// resumeTaskKeepProgressLocked —— 治本⑥：保留进度续跑（caller 持 s.mu）。
//
//	· 保留前 K 个已完成步（Done && !Degraded）的 Done/证据/ArtifactSHA/CommitSHA/步键；
//	· 第 K+1 步起清进度并删掉对应步键（改过 do/check 的步 FP 指纹已作废旧账，会自动重跑）；
//	· 任务工作树不归零：HEAD 对齐到最后完成步的 CommitSHA（K=0 ⇒ main），清未跟踪件；
//	· 不归档已完成步的会话、不改名工作目录。
//
// keepProgressDoneCount —— 续跑时保留的前缀步数：首个「未完成或降级」步之前有几步。
func keepProgressDoneCount(task *Task) int {
	if task == nil {
		return 0
	}
	k := 0
	for i := range task.Steps {
		if task.Steps[i].Done && !task.Steps[i].Degraded {
			k++
			continue
		}
		break
	}
	return k
}

// rollbackInterruptedStep —— 启动回收期（硬中断/崩溃/断电/kill -9 后 Start() 清幽灵 running）：
// 把「第一个未完成步」的未提交半成品按该步 BaseSHA 回滚（治本⑥补充 · Mr2109 2026-12-16 定）。
//
//	· 已完成且未降级的步跳过；只处理第一个未完成（Done=false）或降级（Degraded）的步；
//	· BaseSHA 为空（老任务/没跑过该步）⇒ 直接跳过（绝不回落 main，以免抹掉已完成步成果）；
//	· 回滚后清该步 CommitSHA，并写日志 + notes（不动 Done/证据/步键）。
func rollbackInterruptedStep(task *Task) {
	if task == nil {
		return
	}
	wt := strings.TrimSpace(task.WorktreePath)
	if wt == "" {
		return
	}
	for i := range task.Steps {
		st := &task.Steps[i]
		if st.Done && !st.Degraded {
			continue
		}
		base := strings.TrimSpace(st.BaseSHA)
		if base == "" {
			return
		}
		if err := RollbackTaskWorktree(wt, base); err != nil {
			log.Printf("⚠️ scheduler: task %s 启动回收：回滚第 %d 步半成品失败：%v", task.ID, st.N, err)
			return
		}
		st.CommitSHA = ""
		show := base
		if len(show) > 12 {
			show = show[:12]
		}
		log.Printf("↩️ scheduler: task %s 启动回收：按 BaseSHA %s 回滚第 %d 步半成品（硬中断续跑防污染）", task.ID, show, st.N)
		task.Notes = append(task.Notes, fmt.Sprintf("启动回收：已按 BaseSHA 回滚第 %d 步未提交半成品", st.N))
		return
	}
}

func (s *MasterScheduler) resumeTaskKeepProgressLocked(task *Task) error {
	taskID := task.ID
	k := keepProgressDoneCount(task)
	if sr := stepKeyRoot(taskID); sr != "" {
		for i := k; i < len(task.Steps); i++ {
			key := fmt.Sprintf("%s#%d", taskID, task.Steps[i].N)
			_ = os.Remove(stepKeyPath(sr, key))
		}
	}
	for i := k; i < len(task.Steps); i++ {
		task.Steps[i].Done = false
		task.Steps[i].Evidence = ""
		task.Steps[i].Partial = ""
		task.Steps[i].Degraded = false
		task.Steps[i].ArtifactSHA = ""
		task.Steps[i].FailCount = 0
		task.Steps[i].FailKind = ""
		task.Steps[i].CommitSHA = ""
	}
	task.StructureRev++
	task.Attempt = 0
	task.RetryCount = 0
	task.StopStep = 0
	task.FailReason = ""
	task.SessionID = ""
	task.UserTerminated = false
	task.WaitingSince = nil
	task.DeviceDownSince = nil
	task.StepSessions = nil
	if tp := TaskTracePath(task.ID); tp != "" {
		nowT := time.Now()
		if _, serr := os.Stat(tp); serr == nil {
			_ = os.Chtimes(tp, nowT, nowT)
		}
	}
	base := ""
	if k > 0 {
		base = strings.TrimSpace(task.Steps[k-1].CommitSHA)
	}
	if wt := strings.TrimSpace(task.WorktreePath); wt != "" {
		if werr := RollbackTaskWorktree(wt, base); werr != nil {
			log.Printf("⚠️ scheduler: task %s 续跑回滚任务树失败：%v", taskID, werr)
		} else {
			show := base
			if show == "" {
				show = "main"
			} else if len(show) > 12 {
				show = show[:12]
			}
			log.Printf("♻️ scheduler: task %s 续跑：保留 1..%d 步 · 任务树对齐 %s（从第 %d 步起）", taskID, k, show, k+1)
		}
	}
	task.Notes = append(task.Notes, fmt.Sprintf("已续跑（保留前 %d 步；从第 %d 步起；工作树对齐到最后完成步）", k, k+1))
	delete(s.history, taskID)
	delete(s.waiting, taskID)
	delete(s.running, taskID)
	task.applyStatus(StatusQueued, time.Now())
	s.pushQueueLocked(task)
	_ = saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting)
	log.Printf("♻️ scheduler: task %s 已保留进度回队（保留 %d 步）", taskID, k)
	s.dispatchLocked()
	return nil
}

// SetPriority 改任务优先级（2026-11-21 · 缺口「task 族无改优先级动作」）。
//
// 病：priority 只能 submit 时填一次，填错只能 cancel 重提（白丢历史、留 cancelled 孤件）。
// 口径：0–100；只对**在队**（含 paused）与**在跑**有效 —— 已终态（done/cancelled/failed）
// 改优先级没有意义，直接拒（判词说清），而不是静默成功。
// 落盘：与队列重排同一条路（saveTasksLocked），✗ 不造第二条写路径。
func (s *MasterScheduler) SetPriority(taskID string, p int) error {
	if p < 0 || p > 100 {
		return fmt.Errorf("优先级 %d 超界（只收 0–100）", p)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, t := range s.queue {
		if t.ID == taskID {
			t.Priority = TaskPriority(p)
			heap.Fix(&s.queue, i)
			if err := saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting); err != nil {
				return fmt.Errorf("优先级落盘失败: %w", err)
			}
			log.Printf("🎚️ scheduler: task %s priority → %d（在队）", taskID, p)
			return nil
		}
	}
	if t, ok := s.running[taskID]; ok {
		t.Priority = TaskPriority(p)
		if err := saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting); err != nil {
			return fmt.Errorf("优先级落盘失败: %w", err)
		}
		log.Printf("🎚️ scheduler: task %s priority → %d（在跑 · 生效于下次重排）", taskID, p)
		return nil
	}
	if t, ok := s.history[taskID]; ok {
		return fmt.Errorf("任务已终态（%s）⇒ 改优先级没有意义（要重跑先 task retry）", t.Status)
	}
	return fmt.Errorf("任务 %s 不在队列/在跑集合里（先 task show 核 id）", taskID)
}

// MoveTask 重排任务（置顶/置底/上移/下移——队列内——2026-08-21 Mr2109右键功能）
// action: top/bottom/up/down
func (s *MasterScheduler) MoveTask(taskID, action string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i, t := range s.queue {
		if t.ID == taskID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("task %s is not queued (only queued tasks can be reordered)", taskID)
	}
	q := s.queue
	switch action {
	case "next":
		// ★ 2026-11-19（Mr2109 实测暴露）：`top` 只是交换数组位置，而**派单按 Priority 打分**
		// ⇒ 对派发毫无作用（实测置顶后照样派了 priority=99 的另一条）。
		// `next` = 把优先级抬到「队列+在跑」的最高值之上 ⇒ 真能被选中。
		maxP := 0
		for _, t := range s.queue {
			if int(t.Priority) > maxP {
				maxP = int(t.Priority)
			}
		}
		for _, t := range s.running {
			if int(t.Priority) > maxP {
				maxP = int(t.Priority)
			}
		}
		q[idx].Priority = TaskPriority(maxP + 1)
		heap.Fix(&s.queue, idx)
		if err := saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting); err != nil {
			return fmt.Errorf("优先级落盘失败: %w", err)
		}
		log.Printf("⏫ scheduler: task %s priority → %d（action=next，真排到最前）", taskID, maxP+1)
	case "top":
		// ★ GAP-20261118-01：只交换数组位置不改 Priority ⇒ 对派发无效。
		//   现在额外打一次性内存标记：prioPickLocked 本轮把该件高于一切优先级/时间排序先取，
		//   认领离队即清标记、回归常规排序（只生效一次）。标记 json:"-" 不落盘。
		q[0], q[idx] = q[idx], q[0]
		heap.Fix(&s.queue, 0)
		heap.Fix(&s.queue, idx)
		// 惰性初始化：map 是零值 nil，直接赋值会 panic（assignment to entry in nil map）
		if s.moveToTopOnce == nil {
			s.moveToTopOnce = make(map[string]bool)
		}
		s.moveToTopOnce[q[idx].ID] = true
		log.Printf("⏫ scheduler: task %s `--to top` 打一次性标记，本轮优先认领", taskID)
	case "bottom":
		q[len(q)-1], q[idx] = q[idx], q[len(q)-1]
		heap.Fix(&s.queue, len(q)-1)
		heap.Fix(&s.queue, idx)
	case "up":
		if idx > 0 {
			q[idx-1], q[idx] = q[idx], q[idx-1]
			heap.Fix(&s.queue, idx-1)
			heap.Fix(&s.queue, idx)
		}
	case "down":
		if idx < len(q)-1 {
			q[idx+1], q[idx] = q[idx], q[idx+1]
			heap.Fix(&s.queue, idx+1)
			heap.Fix(&s.queue, idx)
		}
	default:
		return fmt.Errorf("unknown action: %s", action)
	}
	log.Printf("↕️ scheduler: task %s reordered (%s)", taskID, action)
	return nil
}

// MutateTaskStep —— 步的结构变更（add/check/edit）走**控制面**（★ 2026-11-19 修）。
//
// 病：CLI 直接改盘上任务件，而主控内存握着旧副本 ⇒ 下一次 saveTasksLocked 把盘上覆盖回去
// （实测 7 步被判据齐全的任务，被覆盖回 5 步且判据全空）。真相在主控内存，写就必须经过它。
//
// 语义：edit 改 do ⇒ 该步 done/evidence 清空（目标变了，旧证据不再对应）；三者都 +structure_rev。
// SetTaskAcceptance —— 改任务的一条验收判据（★ 2026-12-15 治本 #3）。
// index 越界/判据预检不过 ⇒ 拒。走控制面（主控内存是真相），写完落盘。
func (s *MasterScheduler) SetTaskAcceptance(taskID string, index int, cmd string) (string, error) {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return "", fmt.Errorf("判据命令不能为空")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var task *Task
	if t, ok := s.running[taskID]; ok {
		task = t
	}
	if task == nil {
		for _, t := range s.queue {
			if t.ID == taskID {
				task = t
				break
			}
		}
	}
	if task == nil {
		if t, ok := s.waiting[taskID]; ok {
			task = t
		}
	}
	if task == nil {
		if t, ok := s.history[taskID]; ok {
			task = t
		}
	}
	if task == nil {
		return "", fmt.Errorf("账里没有任务 %s", taskID)
	}
	if msg := AcceptancePrecheck(task.Workdir, []string{cmd}); msg != "" {
		return "", fmt.Errorf("%s", msg)
	}
	old := []string{}
	if task.Acceptance != nil {
		old = append(old, *task.Acceptance...)
	}
	if index < 0 || index > len(old) {
		return "", fmt.Errorf("index %d 越界（共 %d 条；写 index=%d 为追加）", index, len(old), len(old))
	}
	if index == len(old) {
		old = append(old, cmd)
	} else {
		old[index] = cmd
	}
	task.Acceptance = &old
	_ = saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting)
	return cmd, nil
}

func (s *MasterScheduler) MutateTaskStep(taskID, action string, n int, do, check, evidence string) (*TaskStep, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var task *Task
	if t, ok := s.running[taskID]; ok {
		task = t
	}
	if task == nil {
		for _, t := range s.queue {
			if t.ID == taskID {
				task = t
				break
			}
		}
	}
	if task == nil {
		if t, ok := s.waiting[taskID]; ok {
			task = t
		}
	}
	if task == nil {
		if t, ok := s.history[taskID]; ok {
			task = t
		}
	}
	if task == nil {
		return nil, fmt.Errorf("账里没有任务 %s", taskID)
	}
	// ★ 新提交的任务，内存里的步号可能还是 0（服务端只在**读盘**时归一化）；
	// 不补这一步 ⇒ `task step check` 会报「没有第 N 步」（实测本批 UI-队列分组任务）。
	for i := range task.Steps {
		if task.Steps[i].N == 0 {
			task.Steps[i].N = i + 1
		}
		if task.Steps[i].Do == "" && task.Steps[i].Text != "" {
			task.Steps[i].Do = task.Steps[i].Text
		}
	}
	switch action {
	case "add":
		if strings.TrimSpace(do) == "" {
			return nil, fmt.Errorf("add 要 --do")
		}
		st := TaskStep{N: len(task.Steps) + 1, Kind: "do", Do: do, Text: do, Check: check}
		task.Steps = append(task.Steps, st)
		task.StructureRev++
		_ = saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting)
		return &task.Steps[len(task.Steps)-1], nil
	case "done":
		// 步完成必须走控制面（G19）：只写盘的话主控内存不认，重启还会被内存覆盖。
		idx := -1
		for i := range task.Steps {
			if task.Steps[i].N == n {
				idx = i
				break
			}
		}
		if idx < 0 {
			return nil, fmt.Errorf("任务 %s 没有第 %d 步", taskID, n)
		}
		task.Steps[idx].Done = true
		if strings.TrimSpace(evidence) != "" {
			task.Steps[idx].Evidence = evidence
		}
		task.Steps[idx].Degraded = false
		task.StructureRev++
		_ = saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting)
		return &task.Steps[idx], nil
	case "check", "edit":
		idx := -1
		for i := range task.Steps {
			if task.Steps[i].N == n {
				idx = i
				break
			}
		}
		if idx < 0 {
			return nil, fmt.Errorf("任务 %s 没有第 %d 步", taskID, n)
		}
		if action == "check" {
			if strings.TrimSpace(check) == "" {
				return nil, fmt.Errorf("check 要 --check-cmd")
			}
			task.Steps[idx].Check = check
		} else {
			// GAP-20261206-05（Mr2109 2026-12-06）：edit 同时收 --check-cmd——
			// 只改判据（do 为空）时**不动 done/证据**；只改 do 时照旧清进度。
			if strings.TrimSpace(do) == "" && strings.TrimSpace(check) == "" {
				return nil, fmt.Errorf("edit 要 --do 或 --check-cmd")
			}
			if strings.TrimSpace(do) != "" {
				task.Steps[idx].Do = do
				task.Steps[idx].Text = do
				task.Steps[idx].Done = false
				task.Steps[idx].Evidence = ""
				task.Steps[idx].Degraded = false
				task.Steps[idx].ArtifactSHA = ""
				task.Steps[idx].Partial = ""
			}
			if strings.TrimSpace(check) != "" {
				task.Steps[idx].Check = check
			}
		}
		task.StructureRev++
		_ = saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting)
		return &task.Steps[idx], nil
	default:
		return nil, fmt.Errorf("未知动作 %q（add|check|edit）", action)
	}
}

// DeleteTask 删除排队任务（queued 移除——done/failed 保留记录——2026-08-21 Mr2109右键功能）
func (s *MasterScheduler) DeleteTask(taskID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, t := range s.queue {
		if t.ID == taskID {
			s.queue = append(s.queue[:i], s.queue[i+1:]...)
			heap.Init(&s.queue)
			log.Printf("🗑️ scheduler: task %s deleted (context menu)", taskID)
			return nil
		}
	}
	// ② 终结态历史（2026-12-07 · Mr2109 拍：开 D3 清账）——先归档、再从历史删；非终结态拒删。
	ht, ok := s.history[taskID]
	if !ok {
		return fmt.Errorf("task %s 不在队列也不在历史里", taskID)
	}
	switch ht.Status {
	case StatusDone, StatusFailed, StatusCancelled:
	default:
		return fmt.Errorf("task %s 状态 %s 不是终结态（只允许删 done/failed/cancelled）", taskID, ht.Status)
	}
	if err := archiveDeletedTask(ht); err != nil {
		return fmt.Errorf("归档失败（未删除）：%w", err)
	}
	delete(s.history, taskID)
	// ★ 2026-12-14（实测假删）：账删了、盘上 `<state>/zerg-tasks/<id>/` 还在 ⇒ 启动/周期对账
	//   按目录把件"收回"，删除等于没删（一次 rm 13 条，重启回来 4 条 running）。
	//   真删 = 落墓碑 + 删目录；墓碑让对账器**不再收回**（即使目录因权限没删掉）。
	appendTaskTombstone(taskID)
	// 目录名以**对账器的口径**为准（`taskWorkRoot()/<id>`）；`taskDirForTask` 会过 sanitizeID，
	// 实测 `task-…` 被改写后路径不存在 ⇒ RemoveAll 静默成功但目录还在（2026-12-14 二次实测）。
	for _, dir := range []string{filepath.Join(taskWorkRoot(), taskID), taskDirForTask(ht)} {
		if dir == "" {
			continue
		}
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		if err := os.RemoveAll(dir); err != nil {
			log.Printf("⚠️ scheduler: 删除任务目录失败 %s: %v（已落墓碑，不会再被收回）", dir, err)
		} else {
			log.Printf("🗑️ scheduler: 已删除任务目录 %s", dir)
		}
	}
	// ★ 2026-12-07（05-05 同类 · 25-06 根因）：这里原用包级 `saveTasksLocked`，
	//   它每次现读包级 `tasksFile` —— 测试夹具一改全局，删除任务的落盘就会写到**别处**
	//   （-shuffle 下随机红）。改为实例构造期快照的 `s.persistPath`，与后台 goroutine 同口径。
	persistPath := s.persistPath
	if persistPath == "" {
		// 字面量构造（测试/CLI 种子）没有快照 ⇒ 回退当前包级路径（与旧行为一致）。
		persistPath = tasksWritePath()
	}
	if err := saveTasksLockedAt(persistPath, s.queue, s.running, s.history, s.waiting); err != nil {
		return fmt.Errorf("删除后落盘失败：%w", err)
	}
	log.Printf("🗑️ scheduler: task %s deleted（终结态 · 已归档）", taskID)
	return nil
}

// archiveDeletedTask —— 删前归档到 <状态目录>/task-archive-<日期>.jsonl（一条一行）。
// 为什么要归档：D3 不可逆，留副本才能事后追「这活当初怎么结的」。
func archiveDeletedTask(t *Task) error {
	if t == nil {
		return fmt.Errorf("空任务")
	}
	dir := statepath.Dir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f := filepath.Join(dir, "task-archive-"+time.Now().Format("20060102")+".jsonl")
	b, err := json.Marshal(t)
	if err != nil {
		return err
	}
	fh, err := os.OpenFile(f, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer fh.Close()
	if _, err := fh.Write(append(b, '\n')); err != nil {
		return err
	}
	return fh.Sync()
}

// copyReportToTaskDir 复制 worktree 报告到任务目录（merge 后报告保留——2026-08-21 Mr2109发现修复）
// worktree 删除后报告丢——详情读不到——复制 internal-task-report.md/review-report.md 到任务目录
func copyReportToTaskDir(taskID, wtDir string) {
	if wtDir == "" {
		return
	}
	taskDir := filepath.Join(statepath.TaskRoot(), sanitizeID(taskID))
	os.MkdirAll(taskDir, 0o755)
	// 复制常见报告文件（worktree 里 → 任务目录）
	for _, name := range []string{"internal-task-report.md", "review-report.md", "report.md", "result.md"} {
		src := filepath.Join(wtDir, name)
		if _, err := os.Stat(src); err == nil {
			dst := filepath.Join(taskDir, name)
			data, _ := os.ReadFile(src)
			os.WriteFile(dst, data, 0o644)
		}
	}
}

// tail 取输出末尾（日志用）
func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}

// String 便于打印
func (t *Task) String() string {
	return fmt.Sprintf("%s[%s/%s]", t.ID, t.Type, t.Status)
}

// IsTerminal 派生谓词 **is_terminal = done|failed|cancelled**（2026-10-03 GAP-20261003-04 刀1 · T-03）。
// ★ 纯派生——不落盘、不作字段、不新增合并态（设计 §4.1「要退场总览用派生谓词，不新增合并态」）。
// ★ 设计 §O-9 曾提「可升级为 … || closed_at != nil」——本仓不采纳此升级: 结案标记只对终态件
//
//	（done/failed/cancelled）打（CancelTask 守卫），故 closed_at 非空 ⟹ status 已终态，
//	升级式恒等价于本条，加了反多一处可漂的分支。
func (t *Task) IsTerminal() bool {
	switch t.Status {
	case StatusDone, StatusFailed, StatusCancelled:
		return true
	}
	return false
}

// applyStatus 改态**唯一入口**（2026-10-21 任务状态机修）——只保证一件事: 「状态」与「时间字段」永远自洽。
//
// 不变式（落盘面另由 normalizeTaskTime 兜底）:
//   - 终态 done/failed ⇒ CompletedAt = now、WaitingSince = nil；
//   - 终态 cancelled  ⇒ 不写 CompletedAt（已撤 ≠ 已完成 · 拍板 2026-10-21）、WaitingSince = nil；
//   - waiting_retry             ⇒ CompletedAt 清零、WaitingSince = now；
//   - 其余 queued/paused/running/reviewing ⇒ 两个时刻都清零。
//
// ★ 病根: runTask / finishTask 原先在「成功/失败分支**之前**」无条件写 CompletedAt ⇒
// 失败回队（queued）与挂起（waiting_retry）也带着完成时间落盘（存量 87 件 queued 带 completed_at）。
func (t *Task) applyStatus(status string, now time.Time) {
	// ★ 2026-12-13（实测：摘队/派发/回队三处都堵了，仍有**第四条路**把状态写回 queued/paused）：
	//   `applyStatus` 是改态的**唯一出口**，就在这里拦 —— 已终止件只许停在 failed，
	//   任何其它状态一律忽略（不是报错：调用方可能是正常 settle，不该因此失败）。
	if t.UserTerminated && status != StatusFailed {
		return
	}
	t.Status = status
	// GAP-20261201-01：改态唯一入口统一刷新「末次修改时间」镜像 DB SetState（events.go:86 每次改态刷 updated_at）。
	//   与 CreatedAt/CompletedAt 同模式，且不引入新计数/熔断（原不变式文档已锁死，不踩）。
	t.UpdatedAt = now
	// ★ 2026-11-21：状态机**唯一出口**统一发事件（白名单式 —— 除 queued/running 外一律发）。
	//
	// 为什么不是「只在终态发」：实测漏过两次 ——
	//   ① 超时落 `waiting_retry`（非终态）⇒ 卡住的任务静默；
	//   ② `interrupted` 映射成 `paused`（`chat_task_map.go:20-21`）⇒ 被中断与「人主动停」同态，一概不发就漏。
	//   `manual_review` 更是「需人动」，更不能静默。
	// 宁可多发一条（消费方按 status/reason 过滤），也不静默丢 —— 只有 queued/running 属于过程态、发了就是刷屏。
	if status != StatusQueued && status != StatusRunning {
		emitTaskEvent(t, status, now)
	}
	if t.IsTerminal() {
		if status == StatusCancelled {
			// ★ 拍板（2026-10-21）: cancelled 是「退场」不是「完成」—— completed_at 一个字都不写；
			//   残留值一并清零（否则「cancelled 必无 completed_at」这条读不出来；T5 只对 done/failed 有意义）。
			t.CompletedAt = time.Time{}
		} else {
			t.CompletedAt = now
		}
		t.WaitingSince = nil
		return
	}
	t.CompletedAt = time.Time{}
	if status == StatusWaitingRetry {
		t.WaitingSince = &now
		return
	}
	t.WaitingSince = nil
}

// sinceWaiting 挂起起始时刻。旧件没有 WaitingSince ⇒ 回退用当时的 CompletedAt
// （旧实现正是把挂起时刻写在 completed_at 上）；再没有 ⇒ now（本次不判超时——宁可多等、不放件）。
func sinceWaiting(t *Task, now time.Time) time.Time {
	if t.WaitingSince != nil {
		return *t.WaitingSince
	}
	if !t.CompletedAt.IsZero() {
		return t.CompletedAt
	}
	return now
}

// trimHistoryLocked 历史上限（防无限增长——保留最近 100 个）。调用方持锁。
// 只在**终态件入档之后**调用——排序键 CompletedAt 现有不变式保证「终态必有时刻、非终态必无」。
func (s *MasterScheduler) trimHistoryLocked() {
	const maxHistory = 100
	if len(s.history) <= maxHistory {
		return
	}
	oldest := ""
	var oldestTime time.Time
	for id, t := range s.history {
		if oldest == "" || t.CompletedAt.Before(oldestTime) {
			oldest = id
			oldestTime = t.CompletedAt
		}
	}
	if oldest != "" {
		delete(s.history, oldest)
	}
}

// IsClosed 是否已结案（正交面）: closed_at 非空即已结案（T-06「非空即已结案」）。
func (t *Task) IsClosed() bool { return t.ClosedAt != nil }

// markClosed 打正交标记（**四条同生**——T-06）: 结案时间（UTC）/ 主体 / 理由 / 备注一并写入。
// 「覆盖式非 write-once」（§11.1）: 重复调用即覆盖为最新一次结案。
func (t *Task) markClosed(reason, note string) {
	now := time.Now().UTC()
	t.ClosedAt = &now
	t.ClosedBy = closedByLocal
	t.ClosedReason = reason
	t.ClosedNote = note
}

// clearClosed 清正交标记（**四条同灭**——T-06「清空即重开」）。
func (t *Task) clearClosed() {
	t.ClosedAt = nil
	t.ClosedBy = ""
	t.ClosedReason = ""
	t.ClosedNote = ""
}

// CleanupStaleWorktrees 启动清理残留任务 worktree（P1-5 治本）
// 扫描 git worktree list——所有 task-* 分支的 worktree（不在当前运行任务列表中的=残留）
// 有报告 → merge 回 main（保留产物）；无报告 → 强制清理（任务已死）
// 返回清理数量
func CleanupStaleWorktrees(repoDir string) int {
	cmd := exec.Command("git", "-C", repoDir, "-c", "core.quotepath=false", "worktree", "list", "--porcelain")
	out, err := cmd.CombinedOutput()
	if err != nil {
		log.Printf("  worktree list failed: %v\n", err)
		return 0
	}
	lines := strings.Split(string(out), "\n")
	cleaned := 0
	curWorktree := ""
	curBranch := ""
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			if curWorktree != "" && strings.Contains(curBranch, "task-") {
				if cleanupOneStaleWorktree(repoDir, curWorktree, curBranch) {
					cleaned++
				}
			}
			curWorktree = ""
			curBranch = ""
			continue
		}
		if strings.HasPrefix(line, "worktree ") {
			curWorktree = strings.TrimPrefix(line, "worktree ")
		} else if strings.HasPrefix(line, "branch ") {
			curBranch = strings.TrimPrefix(line, "branch refs/heads/")
		}
	}
	if curWorktree != "" && strings.Contains(curBranch, "task-") {
		if cleanupOneStaleWorktree(repoDir, curWorktree, curBranch) {
			cleaned++
		}
	}
	return cleaned
}

// cleanupOneStaleWorktree 清理单个残留 worktree（有报告 merge——无报告强清）
func cleanupOneStaleWorktree(repoDir, wtDir, branch string) bool {
	reportExists := false
	if entries, err := os.ReadDir(wtDir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := strings.ToLower(e.Name())
			if name == "internal-task-report.md" || name == "internal-health-report.md" ||
				name == "report.md" || name == "result.md" ||
				(strings.HasSuffix(name, ".md") && strings.Contains(name, "report")) {
				reportExists = true
				break
			}
		}
	}
	if reportExists {
		// ★ 2026-11-26（摘除自动合回）：残留清理**不再"先合再删"**——合流只认人签。
		//   这里只做残件清理：删树删分支（本就是 stale 路径的语义）。
		log.Printf("  stale %s 清理（不合回——合流由人签 zerg worktree merge）\n", branch)
		exec.Command("git", "-C", repoDir, "-c", "core.quotepath=false", "worktree", "remove", "--force", wtDir).Run()
		exec.Command("git", "-C", repoDir, "-c", "core.quotepath=false", "branch", "-D", branch).Run()
		return true
	}
	// ★ 片4（D9/D16）：无报告**不再强清**——那会把用户/别路正在用的树连分支一起删掉
	// （上游工具的血泪：旧回滚删过用户自己的分支）。改为标 orphan，等人/巡检处置。
	_ = markTreeOrphan(wtDir, "no_report")
	log.Printf("  stale %s 无报告 ⇒ 标 orphan（不删树、不删分支，等巡检/人工）\n", branch)
	return false
}

// pruneOrphans —— 回收 orphan 树：三面交叉（元数据 state=orphan + 心跳超宽限 + 目录真在），
// 删除走 rename 到 <.trash> 再延时清（✗ 不 rm -rf：误删事故太多）。
//
// dryRun=true 只报告不动物。返回 (命中数, 明细)。
func pruneOrphans(repoDir string, dryRun bool) (int, []string) {
	root := filepath.Join(filepath.Dir(repoDir), "zerg-wt")
	entries, err := os.ReadDir(root)
	if err != nil {
		return 0, nil
	}
	const grace = 7 * 24 * time.Hour
	now := time.Now()
	n := 0
	var out []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(root, e.Name())
		state, hb := readTreeMetaState(dir)
		if state != "orphan" {
			continue
		}
		age := now.Sub(hb)
		if hb.IsZero() || age < grace {
			out = append(out, e.Name()+": 未过宽限期（"+age.Round(time.Hour).String()+" / 7d）")
			continue
		}
		n++
		if dryRun {
			out = append(out, e.Name()+": 可回收（orphan · "+age.Round(time.Hour).String()+"）")
			continue
		}
		trash := filepath.Join(filepath.Dir(repoDir), ".trash")
		_ = os.MkdirAll(trash, 0o755)
		dst := filepath.Join(trash, e.Name()+"-"+now.Format("20060102-150405"))
		if rerr := os.Rename(dir, dst); rerr != nil {
			out = append(out, e.Name()+": rename 进 .trash 失败（"+rerr.Error()+"）")
			continue
		}
		_ = exec.Command("git", "-C", repoDir, "-c", "core.quotepath=false", "worktree", "prune", "-v").Run()
		out = append(out, e.Name()+": 已移入 .trash → "+filepath.Base(dst))
	}
	return n, out
}

// settleChatStatusLocked —— 收口一条对话任务的终态（调用方持 s.mu）。
// partial/waiting_retry 不算完结：attempt+1 后重新入队；3 次仍不完 ⇒ paused 转人工。
// defaultChatTaskModel —— 任务没写 model 时的默认执行模型（2026-11-16 Mr2109 定：任务体=对话）。
const defaultChatTaskModel = "example-35b-v2"

// pickChatMachineFor 挑一台执行机：**先找没活在跑的那台**，再退化为轮转/最闲。
//
// ★ 为什么不能只按轮次转：引擎是单槽的（llama-server 默认 -np 1），两路撞同一台
// ⇒ 第二路请求堵在引擎队列里，连轮次都建不起来（会话 0 条消息），白等到墙钟。
// pickChatMachineFor 见下方 pickChatMachineForModel（热机优先的唯一实现）。

// machineLease —— 任务→机器的**短时租约**（不是终身绑定）。
//
// ★ 2026-11-23（Mr2109 定，原话：「不是终身绑定，我们是基于 kv 短时绑定」）：
//   - 一次运行**期间**不换机（引擎冷热、临时文件、上下文都在这台上）；
//   - 租约带 TTL（`chatMachineLeaseTTL`），**每次派发续期**；空闲超时即失效 ⇒ 下次按热机/空闲重挑；
//   - 终态（done/failed/cancelled）立刻释放，不占坑。
type machineLease struct {
	Machine  string
	ExpireAt time.Time
}

// chatMachineLeaseTTL —— 租约时长。取 20 分钟：大于单轮墙钟（5m）与小步节奏，
// 小于「一条任务被搁置」的时间尺度 —— 搁置后就该重新择优，而不是永远钉死一台。
//
// 可配：`ZERG_CHAT_MACHINE_LEASE_S`（缺省 1200s，夹 [60, 7200]）—— 不用重编就能调。
var chatMachineLeaseTTL = chatMachineLeaseTTLFromEnv(os.Getenv)

// EnvChatMachineLease 租约时长的环境变量名。
const EnvChatMachineLease = "ZERG_CHAT_MACHINE_LEASE_S"

func chatMachineLeaseTTLFromEnv(getenv func(string) string) time.Duration {
	const def = 20 * time.Minute
	if getenv == nil {
		return def
	}
	v := strings.TrimSpace(getenv(EnvChatMachineLease))
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		log.Printf("⚠️ %s=%q 非法（要正整数秒）⇒ 用缺省 %s", EnvChatMachineLease, v, def)
		return def
	}
	d := time.Duration(n) * time.Second
	if d < 60*time.Second {
		d = 60 * time.Second
	}
	if d > 7200*time.Second {
		d = 7200 * time.Second
	}
	return d
}

// pickChatMachineForTask —— 带**短时租约**的挑机：租约未过期 ⇒ 沿用（并续期）；
// 过期/无租约 ⇒ 按「空闲优先」重挑并起租。
//
// ★ 注意口径（Mr2109 2026-11-23 澄清）：这里的机器只决定**推理端点**（`X-Zerg-Machine`）；
//
//	工具执行与写盘恒定在主控本机（仓、`~/.zerg/state` 都在这边）⇒ 不需要「改码任务只跑本机」这类限制。
//
// machineWarm —— 这台机**此刻真驻留**了该模型吗（按调度器可见的机器快照）。
//
// ★ 2026-11-23（Mr2109 定「谁加载了这个模型就接那台」）：挑机以前只看「轮转+空闲」，
//
//	完全不看哪台真跑着这个模型 ⇒ 实测两条任务都被钉到 Mr2109，而 Mr2109 上 llama-server 一个都没有
//	（GPU 利用率 0%、94xx 端口空），全程没有一次真推理。判据只能是**驻留快照**，不是声明清单。
func (s *MasterScheduler) machineWarm(machine, model string) bool {
	if s.store == nil || machine == "" || model == "" {
		return false
	}
	snap := s.store.MachineSnapshot(machine)
	if snap == nil || !snap.Healthy {
		return false
	}
	// Model = 当前加载（= 真驻留）；Models 只是声明，声明有 ≠ 能服务。
	return strings.EqualFold(strings.TrimSpace(snap.Model), strings.TrimSpace(model))
}

// deviceDefaultModel —— 每台设备的默认模型（`<状态目录>/device-default-model.json`）。
//
// 2026-12-12（Mr2109 定：「每台设备可设置默认模型」）：派单先按设备挑，再用这台设备
// **自己声明的默认模型**；未声明的设备才退到「名册里登记的模型」。
// 件不存在/坏 ⇒ 返回空串（调用方走原路，✗ 不猜）。
func deviceDefaultModel(machine string) string {
	if machine == "" {
		return ""
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(home, ".zerg", "state", "device-default-model.json"))
	if err != nil {
		return ""
	}
	var m map[string]string
	if json.Unmarshal(b, &m) != nil {
		return ""
	}
	return strings.TrimSpace(m[machine])
}

// pickIdleDeviceLocked —— **按设备派发**：先挑一台空闲设备，再用它驻留的模型。
//
// 返回值 ok=false ⇒ 调用方回落默认模型（不改既有语义，纯增量）。
func (s *MasterScheduler) pickIdleDeviceLocked(taskID string) (machine, model string, ok bool) {
	s.machineMu.Lock()
	defer s.machineMu.Unlock()
	if s.fleetCfgSource == nil {
		return "", "", false
	}
	cfg := s.fleetCfgSource()
	if cfg == nil {
		return "", "", false
	}
	now := time.Now()
	busy := map[string]int{}
	for id, rt := range s.running {
		if id == taskID || rt.Machine == "" {
			continue
		}
		busy[rt.Machine]++
	}
	if s.chatTaskMachineOf == nil {
		s.chatTaskMachineOf = map[string]machineLease{}
	}
	// ★ 候选集 = **名册里的全部设备**（不是静态双机表 `chatTaskMachines`）。
	//   实测（2026-12-12 23:05）：静态表只有 [Mr2109 edge-node] ⇒ pc01/pc02 永远不在「按设备派发」
	//   的视野里，pc01 空转 40 分钟与此直接相关。名册拿不到才退回静态表。
	machines := make([]string, 0, len(cfg.Fleet))
	for h := range cfg.Fleet {
		machines = append(machines, h)
	}
	if len(machines) == 0 {
		machines = append(machines, chatTaskMachines...)
	}
	sort.Strings(machines)
	for _, m := range machines {
		if busy[m] > 0 {
			continue
		}
		// ★ 2026-12-13（GAP-20261212-10）：心跳 healthy ≠ 引擎能接活（实测 B2 派到 pc01 后
		//   立刻被 503 打掉）。派单前做一次**新鲜**探活（2s 超时 · 15s 缓存）；不通过 ⇒ 跳过并点名。
		if node, okNode := cfg.Fleet[m]; okNode {
			if okProbe, why := probeStationReady(m, node.Host, node.Port, deviceDefaultModel(m)); !okProbe {
				log.Printf("🧭 按设备派发：%s 跳过 —— %s", m, why)
				continue
			}
		}
		// ★ F-4（2026-12-13）：熔断期内的设备不接新活（探活看不出"一接活就 503"）。
		if okB, whyB := breakerAllow(m); !okB {
			log.Printf("🧭 按设备派发：%s 跳过 —— %s", m, whyB)
			continue
		}
		// ★ 每台设备**可设默认模型**（2026-12-12 Mr2109 定）：设了就用它，
		//   没设才退到「名册里该机登记的模型」。
		// ★ 设备设了默认模型 ⇒ **直接按设备派**（2026-12-12 Mr2109 定）。
		//   不再要求「快照里现载模型 == 该模型」：实测 store 快照的 Model 常为空
		//   （同一时刻 /api/fleet/status 却有值），拿它当门槛会永远不命中。
		//   设备默认模型就是「这台机器该服务的模型」，由人指定、写在
		//   `<状态目录>/device-default-model.json`。
		if want := deviceDefaultModel(m); want != "" {
			s.chatTaskMachineOf[taskID] = machineLease{Machine: m, ExpireAt: now.Add(chatMachineLeaseTTL)}
			log.Printf("🔥 scheduler: task %s 钉 %s（按设备派发：空闲 + 该机默认模型 %s）", taskID, m, want)
			return m, want, true
		}
		models := modelsOnHost(cfg, m)
		sort.Strings(models)
		var snapModel string
		if snap := s.store.MachineSnapshot(m); snap != nil {
			if !snap.Healthy {
				continue
			}
			snapModel = strings.TrimSpace(snap.Model)
		}
		// 嵌入模型机不接任务（实测 mini-node-1 现载 qwen3-embedding-4b）
		if snapModel == "" || strings.Contains(strings.ToLower(snapModel), "embedding") {
			continue
		}
		hit := false
		for _, mdl := range models {
			if !s.machineWarm(m, mdl) {
				continue
			}
			s.chatTaskMachineOf[taskID] = machineLease{Machine: m, ExpireAt: now.Add(chatMachineLeaseTTL)}
			log.Printf("🔥 scheduler: task %s 钉 %s（按设备派发：空闲 + 驻留 %s）", taskID, m, mdl)
			return m, mdl, true
		}
		if !hit {
			log.Printf("🧭 按设备派发：%s 空闲但未命中（现载 %q · 名册 %v）", m, snapModel, models)
		}
	}
	// 兜底也要可解释：哪台空、各自现载什么、名册里登记什么 —— 一行写清，✗ 不静默回落。
	log.Printf("🧭 按设备派发未命中：候选=%v 占用=%v", machines, busy)
	return "", "", false
}

// pickChatMachineForModel —— 带「热机优先」的挑机：① 驻留了该模型且空闲 ② 任意空闲
// ③ 驻留但忙（仍要派人）④ 最闲。租约未过期则沿用（一次运行不换机）。
func (s *MasterScheduler) pickChatMachineForModel(taskID, model string) string {
	return s.pickChatMachineForModelPref(taskID, model, "")
}

// pickChatMachineForModelPref —— 同上 + soft-pin（Mr2109 2026-12-16 拍「粘性优先，不可用或忙才换机并记日志」）。
// pref = 任务上次用的机（持久在 task.Machine）；若它仍在候选集、已驻留该模型且空闲 ⇒ 优先沿用（保该机 KV 缓存）；
// 否则走原挑机逻辑并记一条「换机」日志。租约内沿用仍最优先（一次运行期间绝不换机）。
func (s *MasterScheduler) pickChatMachineForModelPref(taskID, model, pref string) string {
	s.machineMu.Lock()
	defer s.machineMu.Unlock()
	if s.chatTaskMachineOf == nil {
		s.chatTaskMachineOf = map[string]machineLease{}
	}
	now := time.Now()
	if l, ok := s.chatTaskMachineOf[taskID]; ok && now.Before(l.ExpireAt) && l.Machine != "" {
		l.ExpireAt = now.Add(chatMachineLeaseTTL)
		s.chatTaskMachineOf[taskID] = l
		log.Printf("📌 scheduler: task %s 租约内沿用 %s（剩 %s，已续期）", taskID, l.Machine, time.Until(l.ExpireAt).Round(time.Second))
		return l.Machine
	}
	machines := chatTaskMachines
	if s.fleetCfgSource != nil {
		if cfg := s.fleetCfgSource(); cfg != nil && model != "" {
			if ms := machinesForModel(cfg, model); len(ms) > 0 {
				machines = ms
			} else {
				log.Printf("⚠️ scheduler: 模型 %s 无可用执行机（锁/名册全剔）⇒ 按静态表兜底", model)
			}
		}
	}
	n := len(machines)
	if n == 0 {
		return ""
	}
	busy := map[string]int{}
	for _, l := range s.chatTaskMachineOf {
		if now.Before(l.ExpireAt) && l.Machine != "" {
			busy[l.Machine]++
		}
	}
	// 2026-12-06（Mr2109 实测：四台只有两路在算）：租约只在步切换刷新、步间会过期 ⇒
	// 只看租约会把「同一台真在跑」的并发算丢 ⇒ 每次挑到第一台热机（Mr2109），pc02 空转。
	// 以运行账补一遍真实占用（在跑任务的 machine 才是真相）。
	for id, rt := range s.running {
		if id == taskID || rt.Machine == "" {
			continue
		}
		busy[rt.Machine]++
	}
	switchWhy := ""
	if strings.TrimSpace(pref) != "" {
		inCand := false
		for _, m := range machines {
			if m == pref {
				inCand = true
				break
			}
		}
		switch {
		case !inCand:
			switchWhy = "上次机不在本轮候选（无此模型/已剔除）"
		case busy[pref] > 0:
			switchWhy = fmt.Sprintf("上次机忙（占用 %d）", busy[pref])
		case !s.machineWarm(pref, model):
			switchWhy = "上次机未驻留 " + model
		default:
			s.chatTaskMachineOf[taskID] = machineLease{Machine: pref, ExpireAt: now.Add(chatMachineLeaseTTL)}
			log.Printf("📌 scheduler: task %s soft-pin 沿用上次机 %s（已驻留 %s 且空闲 ⇒ 保 KV 缓存）", taskID, pref, model)
			return pref
		}
		log.Printf("🔄 scheduler: task %s soft-pin 换机 %s→…（%s）", taskID, pref, switchWhy)
	}
	take := func(m, why string) string {
		s.chatTaskMachineOf[taskID] = machineLease{Machine: m, ExpireAt: now.Add(chatMachineLeaseTTL)}
		if why != "" {
			log.Printf("🔥 scheduler: task %s 钉 %s（%s）", taskID, m, why)
		}
		if pref != "" && m != pref {
			log.Printf("🔄 scheduler: task %s 换机 %s→%s（%s）", taskID, pref, m, switchWhy)
		}
		return m
	}
	// ① 驻留 + 空闲：多机同分时**按字母序取并留日志**（Q-213：可解释偏好面，替代隐式轮转）
	var warmIdle []string
	for i := 0; i < n; i++ {
		m := machines[(s.chatMachineTurn+i)%n]
		if busy[m] == 0 && s.machineWarm(m, model) {
			warmIdle = append(warmIdle, m)
		}
	}
	if len(warmIdle) > 0 {
		sort.Strings(warmIdle)
		if len(warmIdle) > 1 {
			log.Printf("🎯 scheduler: task %s 多机同分（%s）⇒ 按字母序取 %s", taskID, strings.Join(warmIdle, ","), warmIdle[0])
		}
		s.chatMachineTurn = (s.chatMachineTurn + 1) % n
		return take(warmIdle[0], "该机已驻留 "+model+" 且空闲")
	}
	// ② 任意空闲
	for i := 0; i < n; i++ {
		m := machines[(s.chatMachineTurn+i)%n]
		if busy[m] == 0 {
			s.chatMachineTurn = (s.chatMachineTurn + i + 1) % n
			if !s.machineWarm(m, model) {
				log.Printf("🧊 scheduler: task %s 钉 %s（空闲，但该机未驻留 %s ⇒ 需冷启）", taskID, m, model)
			}
			return take(m, "")
		}
	}
	// ③ 驻留但忙 ⇒ 选**最闲**的驻留机（原先取第一台 ⇒ 全压 Mr2109、pc02 空转）
	bestWarm, bestWarmN := "", 1<<30
	for i := 0; i < n; i++ {
		m := machines[(s.chatMachineTurn+i)%n]
		if !s.machineWarm(m, model) {
			continue
		}
		if busy[m] < bestWarmN {
			bestWarm, bestWarmN = m, busy[m]
		}
	}
	if bestWarm != "" {
		return take(bestWarm, "已驻留但忙 ⇒ 取最闲驻留机")
	}
	// ④ 全忙 ⇒ 最闲
	best, bestN := machines[s.chatMachineTurn%n], 1<<30
	for i := 0; i < n; i++ {
		m := machines[(s.chatMachineTurn+i)%n]
		if busy[m] < bestN {
			best, bestN = m, busy[m]
		}
	}
	s.chatMachineTurn = (s.chatMachineTurn + 1) % n
	log.Printf("⚠️ scheduler: 所有执行机都已被占（%v）⇒ task %s 仍钉 %s（最闲）", busy, taskID, best)
	return take(best, "")
}

func (s *MasterScheduler) pickChatMachineFor(taskID string) string {
	return s.pickChatMachineForModel(taskID, "")
}

// pickChatMachineForTask —— 兼容旧调用（无模型信息 ⇒ 等价于纯空闲挑选）。
func (s *MasterScheduler) pickChatMachineForTask(taskID, prev string) string {
	return s.pickChatMachineForModel(taskID, "")
}

// InferMachineOf —— 这条任务**此刻真在推理**的机器（活租约；无租约/已过期 ⇒ ""）。
//
// ★ 2026-11-23（Mr2109 定）：UI 要能一眼看到「正在推理的机器」。唯一可信来源是调度器的活租约
//
//	（= 这一轮真发出去的那台），不是模型声明表（声明表只有第一台，会把显示写死成错的）。
func (s *MasterScheduler) InferMachineOf(taskID string) string {
	s.machineMu.Lock()
	defer s.machineMu.Unlock()
	l, ok := s.chatTaskMachineOf[taskID]
	if !ok || l.Machine == "" || !time.Now().Before(l.ExpireAt) {
		return ""
	}
	return l.Machine
}

// releaseChatMachine 任务收口时释放占用（幂等：没占用就什么都不做）。
func (s *MasterScheduler) releaseChatMachine(taskID string) {
	s.machineMu.Lock()
	defer s.machineMu.Unlock()
	delete(s.chatTaskMachineOf, taskID)
}

// renewChatMachineLease —— 非终态收口时续租到满额（「这一轮还在跑」）。
// 没有租约就什么都不做（不是所有任务都走过挑机）。
func (s *MasterScheduler) renewChatMachineLease(taskID string) {
	s.machineMu.Lock()
	defer s.machineMu.Unlock()
	l, ok := s.chatTaskMachineOf[taskID]
	if !ok || l.Machine == "" {
		return
	}
	l.ExpireAt = time.Now().Add(chatMachineLeaseTTL)
	s.chatTaskMachineOf[taskID] = l
}

// chatTaskMachines —— 任务执行机轮转表（Mr2109 2026-11-16 定：双机并行调度）。
// 两台机都要驻留同一模型（example-35b-v2）；按轮次轮流钉机，避免全压 edge-node 单槽。
var chatTaskMachines = []string{"edge-node", "Mr2109"}

const chatTaskReportName = "report.md"

// taskWorkRoot —— 任务工作根。必须落在**写盘允许根**内（实测 /tmp 被闸拦：
// 「目标路径不在允许根内（允许根仅仓库与 ~/.zerg/state）」⇒ 模型写不出报告 ⇒ 永远 partial）。
// 2026-11-16 改为 ~/.zerg/state/zerg-tasks（允许根内，模型与系统都能写）。
func taskWorkRoot() string {
	// ★ 2026-12-08（实测缺口）：本函数此前**不读** `ZERG_TASK_ROOT`，而测试隔离助手
	// `isolateTaskRoot` 正是靠设它来隔离 ⇒ 隔离一直没生效，测试任务目录写进真机
	// `~/.zerg/state/zerg-tasks`（与真任务互相污染）。同仓 `statepath.TaskRoot()` 读这个变量，
	// 两处口径本该同源。★ 只补读取：缺省路径**一字不动**（✗ 借机改生产落点）。
	if d := strings.TrimSpace(os.Getenv("ZERG_TASK_ROOT")); d != "" {
		return d
	}
	// 2026-11-21：曾试图改成 statepath.Dir()（想让换卷时任务目录跟着走），
	// **已回退** —— 实测它会把 TestStepNoArtifactButCheckPasses 打红（产物判定路径随之变化），
	// 语义没吃透前不动生产路径。卷收敛那条（队列 1705000）等设计稿，不在夜里硬改。
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(os.TempDir(), "zerg-tasks")
	}
	return filepath.Join(home, ".zerg", "state", "zerg-tasks")
}

// taskAliveAt —— 任务「最后一次证明自己活着」的时刻（★ 2026-11-18 P3）。
//
// 取任务级心跳与**各步心跳**的最大值：按步驱动时一步可能跑十几分钟，
// 只看任务级心跳会把「正在跑第 N 步」误判成死件回收，回收后重派又让半截步重跑。
func taskAliveAt(t *Task) *time.Time {
	hb := t.HeartbeatAt
	for _, st := range t.Steps {
		if st.HeartbeatAt != nil && (hb == nil || st.HeartbeatAt.After(*hb)) {
			hb = st.HeartbeatAt
		}
	}
	return hb
}

// reclaimStaleRunning —— 回收心跳超时仍留在 running 的任务（goroutine 已死、槽位没还）。
func (s *MasterScheduler) reclaimStaleRunning() {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	reclaimed := 0
	for id, t := range s.running {
		hb := taskAliveAt(t)
		if hb == nil {
			hb = t.ClaimedAt
		}
		// ★ 2026-12-12（GAP-20261212-07）：**心跳活着但工具停摆**也算死。
		//   实测 3 条 running 的 trace 静默 13~25 分钟、心跳照跳（重派/步心跳在刷）⇒ 只判心跳永远抓不到。
		//   判据：trace 文件 mtime 距今 > ZERG_TASK_STALL_S（默认 900s）。
		//   处置：落 **paused**（不 waiting_retry —— 静默重派只会再造一轮僵尸），等人 resume。
		if hb != nil && now.Sub(*hb) < 6*time.Minute {
			if stale, ok := taskTraceStaleFor(t, now); ok && stale > taskStallTTL() {
				log.Printf("🧹 scheduler: task %s 心跳在跳但**工具静默 %d 秒**（trace 停在 %s）⇒ 判 stall，落 paused 等人核",
					id, int(stale.Seconds()), now.Add(-stale).Format("15:04:05"))
				s.settleChatStatusLocked(t, "paused")
				reclaimed++
			}
			continue
		}
		log.Printf("🧹 scheduler: task %s 心跳停在 %s（超 6 分钟）⇒ 判定已死，收回重派", id, hb.Format("15:04:05"))
		s.settleChatStatusLocked(t, "waiting_retry")
		reclaimed++
	}
	if reclaimed > 0 {
		_ = saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting)
		s.dispatchLocked()
	}
}

func (s *MasterScheduler) settleChatStatusLocked(task *Task, st string) {
	// ★ 建议-02：任务路收口落池 —— 壳侧采集只覆盖「人用 CLI 跑对话」，
	// 任务执行体是服务端起的会话，没有那层壳 ⇒ 建议一条都没进池。这里补上（异步，不占锁）。
	defer func(t *Task) { go func() { _, _ = sinkTaskIdeas(t) }() }(task)
	// 释放执行机占用（占用感知挑机的另一半）
	//
	// ★ 2026-11-23（Mr2109 定：**短时租约绑定**，不是终身绑定）：
	//   租约只覆盖「一次运行」。运行一收口（paused/failed/round_timeout/done…）就该释放，
	//   否则 paused 的任务会把机器按 20 分钟租约白占着（实测：两路任务全被挤到 Mr2109，
	//   edge-node 明明驻留着模型也没接活）。⇒ 这里**无条件释放**；运行期间的「不换机」由
	//   租约在 run 内不过期来保证（run 中不会走到 settle）。
	s.releaseChatMachine(task.ID)
	// ★ 2026-11-19（Mr2109 定：重启后它归队）：进程被掐断（重启/关机/kill）不是任务的错。
	// 判据是**本进程是否还在服役**这一事实，不是模型行为 ⇒ 直接放回队列，Attempt 不加、不判死。
	if task.InterruptedByShutdown && !task.UserTerminated {
		delete(s.running, task.ID)
		task.InterruptedByShutdown = false
		task.applyStatus(StatusQueued, time.Now())
		s.pushQueueLocked(task)
		log.Printf("♻️ scheduler: task %s 因主控重启被掐断 ⇒ 归队（不判失败）", task.ID)
		_ = saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting)
		s.dispatchLocked()
		return
	}
	// ★ 2026-11-16：**所有出口都要再派发一次**。重派分支原来只 heap.Push 就 return，
	// 队列要等下一条外部事件（提交/取消）才动 —— 实测 19:08 重派后整整 1 小时零派发。
	defer s.dispatchLocked()
	// ★ 先出 running 容器：不管落哪个终态都必须释放槽位，
	// 否则 maxConcurrent 被永久占住（实测：完成 2 分钟后仍不派发下一条）。
	delete(s.running, task.ID)
	// ★ 2026-11-18（P4 收口闸）：步没走完就**不许 done**。
	// 只在按步驱动开启（ZERG_STEP_DRIVEN=on）且不是空壳三步时生效 ⇒ 存量任务行为不变。
	if st == StatusDone {
		// ★ GAP-20261201-02：验收判据**无条件执行**（不再只在 ZERG_JUDGE 灰度开时）。
		// 任务声明了 acceptance 就必须真跑判据（acceptGate 归一『…存在』句式后 test 校验）；
		// 过不了就没收 done（改 waiting_retry 重派），验收通过即写 done_evidence（证据面不再全 null，
		// §2.5 kind=manual 不进自动化完成率分母）。无 acceptance 的任务保持存量行为（不拦）。
		if task.Acceptance != nil && len(*task.Acceptance) > 0 {
			if pass, why := acceptGate(task); pass {
				task.DoneEvidence = &DoneEvidence{
					Kind:   "manual",
					At:     time.Now().UTC().Format(time.RFC3339),
					Anchor: "acceptance-gate",
					After:  DoneReading{Cmd: "acceptance: " + strings.Join(*task.Acceptance, " · "), RC: 0, Reading: why},
				}
				log.Printf("✅ scheduler: task %s 验收 %d 条全绿（%s）⇒ 收 done", task.ID, len(*task.Acceptance), truncateRunes(why, 60))
			} else {
				task.Notes = append(task.Notes, "验收未过 ⇒ 不收 done："+why)
				log.Printf("⚠️ scheduler: task %s 验收未过（%s）⇒ 改 waiting_retry", task.ID, why)
				st = "waiting_retry"
			}
		}
		// ★ J4（2026-11-20）：判官闸 —— 灰度 ZERG_JUDGE=on 且账本已装配时，
		// 本任务没有 pass 判决就不收 done。默认 off ⇒ 存量行为逐字不变。
		if os.Getenv("ZERG_JUDGE") == "on" && s.JudgeLedger != nil {
			// 独立评估（JudgeEvaluate 只读、重跑判据），调度器只负责把它记进账、并据此放行。
			verdict, why := JudgeEvaluate(task)
			aid := fmt.Sprintf("%s#%d", task.ID, task.Attempt+1)
			_, _ = s.JudgeLedger.RecordVerdict(
				Judge{ID: "settle_gate", Name: "收口闸", Scope: "done-evidence", Evidence: "judge"},
				Assertion{Kind: "task", TargetID: task.ID, ID: aid},
				Verdict{AssertionID: aid, Verdict: verdict, Detail: why},
			)
			passed := false
			if rows, err := s.JudgeLedger.ReadVerdicts(); err == nil {
				for _, r := range rows {
					if r.Assertion.TargetID == task.ID && r.Verdict.Verdict == JudgeVerdictPass {
						passed = true
						break
					}
				}
			}
			if !passed {
				task.Notes = append(task.Notes, "判官：本任务无 pass 判决 ⇒ 不收 done")
				log.Printf("⚖️ scheduler: task %s 无判官 pass 判决 ⇒ 改 waiting_retry", task.ID)
				st = "waiting_retry"
			} else if !hasDoneEvidence(task) {
				// ★ 94：判官 pass 但结账证据空 ⇒ 用判决补三格（它本来就跑了判据）。
				// 实测 task-1795175904153461000：status=done 而 done_evidence 为空，
				// 账上完成了却拿不出「凭什么」。
				task.DoneEvidence = evidenceFromJudgePass(task)
				log.Printf("🧾 scheduler: task %s 由判官 pass 判决补结账证据（%s）", task.ID, task.DoneEvidence.After.Cmd)
			}
			// ★ 94 第二半：证据仍为空 ⇒ 不收 done（只有判官在开时才这么严——关时不动存量行为）。
			if st == StatusDone && !hasDoneEvidence(task) {
				task.Notes = append(task.Notes, "判官已 pass 但结账证据仍为空 ⇒ 不收 done")
				log.Printf("⚖️ scheduler: task %s 结账证据为空 ⇒ 改 waiting_retry", task.ID)
				st = "waiting_retry"
			}
		}
		if blocked, stop := stepGateBlocksDone(task); blocked {
			log.Printf("⛔ scheduler: task %s 步未走完（%d/%d）⇒ 不收 done，改 waiting_retry（停在第 %d 步）",
				task.ID, countStepsDone(task.Steps), len(task.Steps), stop)
			task.StopStep = stop
			task.Notes = append(task.Notes, fmt.Sprintf("停在第 %d 步：步未完成，任务不收 done", stop))
			st = "waiting_retry"
		}
	}
	// ★ 2026-11-16：failed（非 cancelled/done）不算终态——置 StatusRetry、attempt+1 后重入队。
	if st == "failed" {
		task.Attempt++
		// 任务级经验：记录本次失败（摘要取自 task.FailReason），供后续轮次参考
		if summary := strings.TrimSpace(task.FailReason); summary != "" {
			if n := len([]rune(summary)); n > 80 {
				summary = string([]rune(summary)[:80])
			}
			task.Notes = append(task.Notes, fmt.Sprintf("第 %d 次失败：%s", task.Attempt, summary))
		}
		if task.Attempt >= 3 {
			log.Printf("🖐 scheduler: task %s 连续 %d 次失败 ⇒ 转人工审", task.ID, task.Attempt)
			task.applyStatus(StatusManualReview, time.Now())
			abortTaskSessions(task.ID)
			forgetTaskSessions(task.ID)
			// ★ 必须入账：列表只读 queue/running/history 三处，
			// 只改状态不入容器 ⇒ 这件在界面上又「消失」了（今天已经踩过一次）。
			s.history[task.ID] = task
			_ = saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting)
			return
		}
		task.applyStatus(StatusRetry, time.Now())
		ws := time.Now()
		task.WaitingSince = &ws
		s.pushQueueLocked(task)
		return
	}
	if st == "waiting_retry" {
		// ★ 2026-12-13（实测：三条交付件齐、判据全过、报告已渲染的任务仍被判 partial 回队，
		//   队列因此永不为空 ⇒ 补位机制一次都没跑起来）：**交付件在盘且非空** 是硬事实，
		//   它比"锚点数""报告是否系统渲染"都更接近"交付了没有"。满足即结账，别回队。
		// ★ 2026-12-15（系统缺口）：补 **acceptance 闸** —— 声明了验收判据的件，acceptGate 不过
		//   一律不许「交付件在盘」翻成 done（实测 apps-request-v2：判据是自然语言、单测根本没写、
		//   request.go 也没有，却被翻成 done）。
		accOK := true
		if task.Acceptance != nil && len(*task.Acceptance) > 0 {
			accOK, _ = acceptGate(task)
		}
		if taskDeliveredOnDisk(task) && !task.UserTerminated && !task.ReportNoEvidence && stepsAllTerminal(task.Steps) && accOK {
			// ★ 2026-12-13（实测：terminate 后执行体仍跑完，收口把 failed 覆盖成 done）：
			//   用户已显式终止的件**不许**再被"交付件在盘"翻案。
			delete(s.running, task.ID)
			s.removeFromQueueLocked(task.ID)
			task.applyStatus(StatusDone, time.Now())
			task.Notes = append(task.Notes, "交付件在盘且非空 ⇒ 按交付结账（原判 "+st+" 已覆盖）")
			s.history[task.ID] = task
			_ = saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting)
			log.Printf("✅ scheduler: task %s 交付件在盘且非空 ⇒ 结账 done（原判 %s·不回队）", task.ID, st)
			return
		}
		task.Attempt++
		if task.Attempt < 3 {
			delete(s.running, task.ID)
			task.applyStatus(StatusQueued, time.Now())
			s.pushQueueLocked(task)
			log.Printf("♻️ scheduler: task %s partial ⇒ 重派第 %d 次", task.ID, task.Attempt)
			return
		}
		log.Printf("⏸️ scheduler: task %s 续跑 3 次仍未完 ⇒ 转人工（paused）", task.ID)
		task.applyStatus("paused", time.Now())
		// ★ 2026-11-21：转 paused 也要掐在飞轮 —— 「状态停了、会话还在写」是最危险的一种
		abortTaskSessions(task.ID)
		forgetTaskSessions(task.ID)
		s.history[task.ID] = task // ★ 不落 history ⇒ 对账当丢件收回、反复重跑
		return
	}
	task.applyStatus(st, time.Now())
	// ★ 2026-11-17（真因）：这里原先只改状态、**不入 history**，而函数开头已 delete(running, id)
	// ⇒ 终态任务从四处容器全都消失；周期对账看见盘上目录在、账上无 ⇒ 当丢件收回重派，
	// 于是「做完 → 消失 → 重跑」无限循环（今日实测 task-1790359791009656000 即此形状）。
	switch st {
	case StatusDone, StatusCancelled, "paused", StatusManualReview:
		task.CompletedAt = time.Now()
		s.history[task.ID] = task
	}
	// ★ 片 simple绕树③（实测 task-1795179315008303000）：done 了、树还在、没人管。
	// 纪律：done 且树存在 ⇒ 必须处置——能合回就合回（no-ff），合不回就**记孤儿账并挪名**，
	// ✗ 不许留一棵没人认领的树。异步做（git 操作慢，不能占着 s.mu）。
	// ★ 2026-11-26（摘除自动合回）：done 且树存在不再自动处置（不合并、不判孤儿、不删树）。
	//   树原样保留 ⇒ 标记 pending_merge，由人签 `zerg worktree merge` 合流。
	if st == StatusDone && task.WorktreePath != "" {
		task.PendingMerge = true
	}
	// ★ 2026-11-21：终态收口时注销会话账（防表泄漏；paused 已在上面掐过）
	if st == StatusDone || st == StatusFailed || st == StatusCancelled {
		forgetTaskSessions(task.ID)
	}
	// ★ sched once：数到位就自动暂停（只数真结账的收口）
	s.consumeOnceLocked(task.ID, st)
}

// appendTaskRun 一次任务收口只增不改地追加一行 JSON 到 <state>/zerg-runs.jsonl（与
// zerg-tasks.json 同目录）。追加用 O_APPEND|O_CREATE，一行一条 JSON。写失败只打日志，
// 绝不影响任务收口（收口优先级高于记账）。
// stepDrivenEnabled —— 按步驱动开关（D12：默认 off，灰度用）。
// 读法对齐 default_pin.go:92 的既有范式（TrimSpace + 小写字面量比对）。
func stepDrivenEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("ZERG_STEP_DRIVEN"))) {
	case "on", "1", "true", "yes":
		return true
	}
	return false
}

// stepsShellLike —— 空壳步（每步 Do 与 Check 都空）。
// 存量任务多是这种兜底三步 ⇒ 按步驱动对其必须回落原路径，否则整批被打成 waiting_retry。
func stepsShellLike(steps []TaskStep) bool {
	for _, s := range steps {
		if strings.TrimSpace(s.Do) != "" || strings.TrimSpace(s.Check) != "" {
			return false
		}
	}
	return true
}

// stepGateBlocksDone —— 收口闸判据：开步驱动 + 非空壳 + 有步未 done ⇒ 拦。
// 返回 (是否拦, 停在第几步)。
func stepGateBlocksDone(task *Task) (bool, int) {
	if !stepDrivenEnabled() || len(task.Steps) == 0 || stepsShellLike(task.Steps) {
		return false, 0
	}
	if countStepsDone(task.Steps) >= len(task.Steps) {
		return false, 0
	}
	for i, s := range task.Steps {
		if !s.Done {
			return true, i + 1
		}
	}
	return false, 0
}

// stepFailMax —— 各步 FailCount 的最大值（哪一步最顽固）。
func stepFailMax(steps []TaskStep) int {
	max := 0
	for _, s := range steps {
		if s.FailCount > max {
			max = s.FailCount
		}
	}
	return max
}

// stepFailKindAt —— 停步那一步的失败分类（没停步 ⇒ 首个非空分类，都没有 ⇒ 空）。
func stepFailKindAt(task *Task) string {
	if task.StopStep > 0 && task.StopStep <= len(task.Steps) {
		return task.Steps[task.StopStep-1].FailKind
	}
	for _, s := range task.Steps {
		if s.FailKind != "" {
			return s.FailKind
		}
	}
	return ""
}

// countStepReruns —— 有过失败记录的步数（近似「重跑次数」；一次失败=一次重跑）。
func countStepReruns(steps []TaskStep) int {
	n := 0
	for _, s := range steps {
		n += s.FailCount
	}
	return n
}

// invalidateStaleDownstream —— D3：重跑某步后产物变了 ⇒ 清空其后所有步的 done（线性链，不引 DAG）。
//
// 为什么不能无条件清：Argo 的默认语义是保留下游（重跑成本低）；但产物一变，下游就是 stale。
// 折中：**哈希不变则保留，变了才作废**（Dagster 的 version/stale 语义）。
func invalidateStaleDownstream(task *Task, n int) (cleared int) {
	for i := range task.Steps {
		if task.Steps[i].N <= n {
			continue
		}
		if task.Steps[i].Done || task.Steps[i].Degraded {
			task.Steps[i].Done = false
			task.Steps[i].Degraded = false
			cleared++
		}
	}
	return cleared
}

// countStepsDone —— 数已结账的步（供执行事实账读「复合任务有没有按步走」）。
func countStepsDone(steps []TaskStep) int {
	n := 0
	for _, s := range steps {
		if s.Done {
			n++
		}
	}
	return n
}

func appendTaskRun(task *Task, status string, exitKind string, delivered bool, firstRoundWrote bool, durSec int64) {
	record := struct {
		TaskID          string `json:"task_id"`
		SliceID         string `json:"slice_id"`
		Attempt         int    `json:"attempt"`
		Status          string `json:"status"`
		ExitKind        string `json:"exit_kind"`
		Delivered       bool   `json:"delivered"`
		FirstRoundWrote bool   `json:"first_round_wrote"`
		StepsTotal      int    `json:"steps_total"` // ★ 2026-11-18：步账读数（复合任务到底按不按步走）
		StepsDone       int    `json:"steps_done"`
		// ★ P6：步账六格 —— 降级/停步/失败分布/重跑次数，全部来自真实字段，不留假数
		DegradedSteps int       `json:"degraded_steps"`
		StopStep      int       `json:"stop_step"`
		StepFailMax   int       `json:"step_fail_max"`
		FailKind      string    `json:"fail_kind,omitempty"`
		RerunCount    int       `json:"rerun_count"`
		TailDegraded  bool      `json:"tail_degraded"`
		DurationS     int64     `json:"duration_s"`
		TS            time.Time `json:"ts"`
	}{
		TaskID:          task.ID,
		SliceID:         task.SliceID,
		Attempt:         task.Attempt,
		Status:          status,
		ExitKind:        exitKind,
		Delivered:       delivered,
		FirstRoundWrote: firstRoundWrote,
		StepsTotal:      len(task.Steps),
		StepsDone:       countStepsDone(task.Steps),
		DegradedSteps:   task.DegradedSteps,
		StopStep:        task.StopStep,
		StepFailMax:     stepFailMax(task.Steps),
		FailKind:        stepFailKindAt(task),
		RerunCount:      countStepReruns(task.Steps),
		TailDegraded:    task.TailDegraded,
		DurationS:       durSec,
		TS:              time.Now().UTC(),
	}
	raw, err := json.Marshal(record)
	if err != nil {
		log.Printf("⚠️ scheduler: appendTaskRun marshal 失败: %v", err)
		return
	}
	// ★ 2026-11-17 修正：tasksWritePath() 返回的是 ".../zerg-tasks.json" 全路径，直接 + ".jsonl"
	// 会叠成 zerg-tasks.json.jsonl（实测 12 条都写进了这个错名件）。改成同目录下的固定名。
	path := filepath.Join(filepath.Dir(tasksWritePath()), "zerg-runs.jsonl")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		log.Printf("⚠️ scheduler: appendTaskRun 打开 %s 失败: %v", path, err)
		return
	}
	defer f.Close()
	if _, err := f.Write(append(raw, '\n')); err != nil {
		log.Printf("⚠️ scheduler: appendTaskRun 追加失败: %v", err)
	}
}

// chatTaskDurSec 任务开始（claimed）到现在的秒数；未领取写 -1（供 appendTaskRun 用）。
func chatTaskDurSec(task *Task) int64 {
	if task.ClaimedAt == nil {
		return -1
	}
	return int64(time.Since(*task.ClaimedAt).Seconds())
}

// runChatTask — 复合任务：会话是执行体（T3 填实：建会话 → 落 id → 置 running）。
// ★ 只做到「建会话 + 落 id + 置 running」；✗ 发消息、✗ 读 SSE（下片）。
func (s *MasterScheduler) runChatTask(task *Task) {
	s.mu.Lock()
	locked := true
	// ★ 治本（2026-11-16）：收口放 defer + recover —— 引擎中途被卸载时推理永久阻塞，
	// 原来收口写在体内 ⇒ 走不到 ⇒ 槽位不还 ⇒ 队列停摆（实测 2.5 小时）。
	// 任何路径（正常/超时/panic）退出都必须结账。
	settled := false
	defer func() {
		if r := recover(); r != nil {
			log.Printf("💥 scheduler: task %s goroutine panic: %v", task.ID, r)
		}
		if settled {
			return
		}
		// ★ 自己拿的锁必须自己还：解锁 defer 已在本 defer 之前跑过（后进先出），
		// 这里再 Lock 而不 Unlock ⇒ 锁永久被占（实测 5 个 goroutine 等 19 分钟、队列停摆）。
		acquired := false
		if !locked {
			s.mu.Lock()
			locked = true
			acquired = true
		}
		log.Printf("🛟 scheduler: task %s 未正常收口 ⇒ 兜底按 round_timeout 结账并释放槽位", task.ID)
		s.settleChatStatusLocked(task, "round_timeout")
		_ = saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting)
		if acquired {
			s.mu.Unlock()
			locked = false
		}
	}()
	// 双机并行：**占用感知**挑机（空闲优先，全忙取最闲）；★ 短时租约内沿用（只决定推理端点）
	// ★ 2026-12-13（修顺序）：**先按设备选机，再定模型**。
	//   旧写法先 `pickChatMachineForModel(task.Model)` —— 空 model 时机器池退化成静态双机表
	//   `[Mr2109 edge-node]` ⇒ pc01/pc02 永远拿不到活（实测 23:53 四路全挤在 Mr2109/edge-node，两台 GPU 100%、
	//   另外两台 0%）。现在：空 model ⇒ 先挑空闲设备（pickIdleDeviceLocked）并直接用它。
	var pick string
	if strings.TrimSpace(task.Model) == "" {
		if m, mdl, ok := s.pickIdleDeviceLocked(task.ID); ok {
			pick = m
			task.Model = mdl
			log.Printf("🧭 scheduler: task %s 按设备派发 %s（该机默认模型 %s）", task.ID, m, mdl)
		}
	}
	if pick == "" {
		pick = s.pickChatMachineForModelPref(task.ID, task.Model, task.Machine)
	}
	// 已选机后再对齐一次模型（防配置里默认模型变了而没重编）
	// ★ 2026-12-16：网络模型（provider id，如 deepseek-flash）不随设备 —— 跳过这一覆盖
	//   （provider 模型走网关直连 api.deepseek.com，本机没它的蛋；覆盖成设备默认=把它变成本地模型）。
	provModel := false
	if s.fleetCfgSource != nil {
		if cfg := s.fleetCfgSource(); cfg != nil {
			m := strings.TrimSpace(task.Model)
			for _, pc := range cfg.Providers {
				if strings.EqualFold(strings.TrimSpace(pc.ID), m) && m != "" {
					provModel = true
					break
				}
			}
		}
	}
	if provModel {
		log.Printf("🌐 scheduler: task %s 网络模型（provider）%s ⇒ 不随设备覆盖，保持原模型", task.ID, task.Model)
	} else if dm := deviceDefaultModel(pick); dm != "" && !strings.EqualFold(dm, strings.TrimSpace(task.Model)) {
		log.Printf("🧭 scheduler: task %s 模型随设备 ⇒ %s（%s 的默认模型）", task.ID, dm, pick)
		task.Model = dm
	}
	if pick != "" && task.Machine != pick {
		task.Machine = pick // 记账用（随下一次 saveTasksLocked 持久化）
	}
	// ★ 2026-11-16：**长调用期间必须放锁** —— 原来整轮持锁 ⇒ /api/sched/* 全部超时
	// （实测 sched set 打 60s 死）；这里用 locked 标记在长调用前后成对放/取。
	defer func() {
		s.decrementChatInflightLocked()
		if locked {
			s.mu.Unlock()
		}
	}()
	// ② 有 session_id 直接用；没有就调用 chat store 建一个（模型取 task.Model、
	//   父会话取 task.ParentSessionID、标题取 task.Description）。
	// ★ 2026-11-18：按步驱动时**不建任务级会话** —— 步循环每步自建会话，
	// 任务级那个从建出来到收尾没人用，结果是每次任务多一个空会话（实测 246 个，UI 里同一任务成对出现）。
	willStepDrive := stepDrivenEnabled() && len(task.Steps) > 0 && !stepsShellLike(task.Steps)
	// ★ 片1b 修正：建树要按**任务**建，不能塞在「建会话」分支里 ——
	// 步驱动任务（willStepDrive）不建会话 ⇒ 原位置永远走不到（实测探针 2 分钟跑完、树数 0）。
	if shouldBuildWorktree(task) {
		if repo := worktreeRepoRoot(); repo != "" {
			branch := worktreeBranchFor(task.ID)
			if wt, werr := createWorktree(repo, branch); werr != nil {
				log.Printf("❌ scheduler: task %s 建树失败（不回落主干、不删分支）: %v", task.ID, werr)
				_ = recordTreeBuild(repo, task.ID, branch, task.ScopePaths, false)
			} else {
				task.WorktreePath = wt
				_ = recordTreeBuild(wt, task.ID, branch, task.ScopePaths, true)
				log.Printf("🌿 scheduler: task %s 建树成功：%s", task.ID, wt)
			}
		}
	}
	if task.SessionID == "" && !willStepDrive {
		store := s.chatStore
		if store == nil {
			store, _ = chat.OpenChatStore()
		}
		if store != nil {
			se, err := store.CreateSession(task.Model, "agent", task.ParentSessionID, task.Description)
			if err != nil {
				log.Printf("⚠️ scheduler: task %s create session failed: %v", task.ID, err)
			} else {
				task.SessionID = se.ID
				// ★ 2026-11-23（UI 对话树）：父会话同样挂到任务名下（step_n 留 0 = 父）
				if err := store.SetSessionParentTask(se.ID, task.ID); err != nil {
					log.Printf("⚠️ scheduler: task %s 父会话挂任务失败：%v", task.ID, err)
				}
				// ★ 片1b：会话建好后把「会话 → 树」登记上（树在 runChatTask 入口已按任务建好）。
				if task.WorktreePath != "" {
					SetChatSessionWorkdir(task.SessionID, task.WorktreePath)
					log.Printf("🌿 scheduler: task %s 会话 %s 在树内执行：%s", task.ID, task.SessionID, task.WorktreePath)
				}
			}
		} else {
			log.Printf("⚠️ scheduler: task %s chat store unavailable — running without session", task.ID)
		}
	}
	// ③ 会话是执行体——置 running（派发已标 running，此处确保态为 running 并落盘）。
	// ★ 2026-11-16：老任务没有 model ⇒ 网关回落配置默认 qwable-v1.q5_k_m（路由表里不存在）
	// ⇒ 每次 502 秒失败。空 model 一律补默认模型，并在日志点名。
	if strings.TrimSpace(task.Model) == "" {
		// ★ 2026-12-12（Mr2109 定：lane 队列**按设备派发**，不按模型派发）——
		// 老路径「先定模型再找机器」导致：模型只在一台驻留时，派到别的设备就 503、
		// 那台设备空转（实测 pc01 空转 40 分钟）。改成先挑空闲设备，用它驻留的模型。
		if m, mdl, ok := s.pickIdleDeviceLocked(task.ID); ok {
			task.Model = mdl
			log.Printf("🧭 scheduler: task %s 空 model ⇒ 按设备派发 %s（驻留 %s）", task.ID, m, mdl)
		} else {
			task.Model = defaultChatTaskModel
			log.Printf("🔧 scheduler: task %s 空 model ⇒ 用默认 %s", task.ID, defaultChatTaskModel)
		}
	}
	task.applyStatus(StatusRunning, time.Now())
	// ★ 复合任务兜底（Mr2109 2026-11-16 定：所有任务一律复合任务体）：
	// submit 面已补默认三步，但队列里存量老任务 steps 为空 ⇒ 派发时同样补齐，
	// 保证「每条跑起来的任务都带 steps」，不靠提示词、不靠模型自觉。
	// ★ 2026-11-18：兜底后 len(Steps) 恒非 0，C4a-2 的「没有步」判据必须看**兜底前**。
	hadSteps := s.ensureDefaultStepsLocked(task)
	// ★ 无步拒派（2026-11-22 · Mr2109 定）：存量老任务没有步清单时 `ensureDefaultStepsLocked`
	// 会补三步**空壳**（Do/Check 全空）。空壳判据无从机检 ⇒ 跑一轮"看着做了、验收不了"、原样回队列，
	// 形成「每次都能跑、永远不结账」的空转件（799 条队列实测里就有一条）。
	// ⇒ 兜底前无步、兜底后仍是空壳：**停在这里**，派人话原因，不再浪费一轮。
	if noUsableSteps(hadSteps, task.Steps) {
		task.FailReason = "缺步清单：兜底三步是空壳（Do/Check 全空）⇒ 拒派。补齐办法：`zerg task step add <id> --do <做什么> --check-cmd <可机检命令>`，再 `zerg task retry <id>`"
		task.applyStatus(StatusPaused, time.Now())
		_ = saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting)
		log.Printf("⛔ scheduler: task %s 无步清单（兜底为空壳）⇒ 拒派 · 转 paused", task.ID)
		return
	}
	// prompt 含步骤：有步骤时附「按步执行」清单（回执点名每步）。
	prompt := task.Description
	if len(task.Steps) > 0 {
		prompt += "\n\n按步执行（每步做完在回执里点名）：\n"
		for _, st := range task.Steps {
			prompt += "- [第" + strconv.Itoa(st.N) + "步/" + st.Kind + "] " + st.Label() + "\n"
		}
	}
	// 交付硬要求：没落盘 = partial（实测 1479 字正文仍判 partial）⇒ 显式点名要写报告文件。
	reportPath := filepath.Join(taskWorkRoot(), task.ID, chatTaskReportName)
	// ★ 续跑（Mr2109 2026-11-19 定）：上次跑出来的报告还在 ⇒ 带着它继续，不重头。
	if prev, perr := os.ReadFile(reportPath); perr == nil && strings.TrimSpace(string(prev)) != "" {
		prompt += "\n## 上次已经产出的内容（**接着做，补完即可，不要重头重写**）\n"
		prompt += truncateRunes(string(prev), 6000) + "\n"
	}
	prompt += "\n硬要求：把结论写成 " + reportPath + "（用 fs write 工具，绝对路径），"
	prompt += "写完再收口；只给口头结论不算交付。\n"
	// 任务级经验：本任务此前失败/教训，供后续轮次参考（空则不追加）
	if len(task.Notes) > 0 {
		prompt += "\n## 本任务此前的教训\n"
		for _, n := range task.Notes {
			prompt += "- " + n + "\n"
		}
	}
	// ★ 预检索**不在这里做**：它要扫仓（AHZ 慢盘，实测能把持锁段卡死 2.5 小时，
	// 连 /api/sched/* 一起超时）。放到放锁之后、带 2s 预算执行（见下方 prefetchWithBudget）。
	// ★ 2026-11-16：长任务必须自带心跳 —— 内核墙钟 30m，而死信回收 10m 就判「心跳超时且进程已丢」
	// ⇒ 任务每 10 分钟被重新派发一次，永远跑不完（实测同一条 11:18 与 11:28 各起一次）。
	stopHB := make(chan struct{})
	defer close(stopHB)
	go func(id string) {
		tk := time.NewTicker(60 * time.Second)
		defer tk.Stop()
		for {
			select {
			case <-stopHB:
				return
			case <-tk.C:
				// ★ 2026-11-16：**不要**在这里再加锁 —— touchHeartbeat 内部已 Lock，
				// 这把锁不可重入，外面再 Lock 等于自杀：心跳协程第一次 tick（60s）就把 s.mu 永久占死，
				// 全队列停摆、任务永远不结账（实测三次卡死全是这一处）。
				s.touchHeartbeat(id)
			}
		}
	}(task.ID)
	// T3g：优先走会话执行体（消息落库 + 与 chat 链路同一条内核路径）。
	// A 方案：上层 ctx 必须 ≥ 内核墙钟（1800s），否则 120s 就把整轮砍了。
	ctx, cancel := context.WithTimeout(context.Background(), 1860*time.Second)
	defer cancel()
	// ★ 90：登记可取消句柄 —— TerminateTask 据此**真的**掐断这一轮（不只是改账）
	taskChatCancel.Store(task.ID, cancel)
	defer taskChatCancel.Delete(task.ID)
	if run := s.chatRunner; run != nil {
		log.Printf("▶️ scheduler: chatTask start %s sid=%s model=%q promptLen=%d", task.ID, task.SessionID, task.Model, len(prompt))
		s.mu.Unlock()
		locked = false
		// 预检索在**放锁后**做，且只给 2 秒：慢盘/大仓扫不完就放弃（宁可不 inject，不卡任务）。
		acc := []string{}
		if task.Acceptance != nil {
			acc = *task.Acceptance
		}
		prompt += prefetchWithBudget(task.SliceID, task.Steps, acc, 2*time.Second)
		ctx = chat.WithMachine(ctx, pick)
		log.Printf("🖥️ scheduler: task %s 钉机 %s（双机轮转 #%d）", task.ID, pick, s.chatMachineTurn)
		// ★ 2026-11-18（P5）：按步驱动开时走逐步循环；否则原样单次 run（D12 回退）。
		var kind, content string
		var delivered, firstRoundWrote bool
		var rerr error
		// ★ 2026-11-19：步驱动开时，先跑「只读评估回合」——普通/复合、几步，由对话判定。
		useSteps := stepDrivenEnabled() && len(task.Steps) > 0 && !stepsShellLike(task.Steps)
		// 已有结构判定（本次或上次评估过）⇒ 不重复付一次评估回合
		// 评估前快照：评估判 simple 时 applyPlan 会清空 task.Steps（见下方兜回）。
		origSteps := append([]TaskStep(nil), task.Steps...)
		if stepDrivenEnabled() && strings.TrimSpace(task.Structure) == "" {
			if plan, perr := s.assessTask(ctx, task); perr != nil {
				log.Printf("⚠️ scheduler: task %s 评估回合失败：%v ⇒ 按现有步执行", task.ID, perr)
				task.Notes = append(task.Notes, "评估回合失败："+perr.Error())
			} else {
				useSteps = applyPlan(task, plan)
				if plan.Why != "" {
					task.Notes = append(task.Notes, "评估："+plan.Kind+"（"+truncateRunes(plan.Why, 400)+"）")
				}
			}
		}
		// ★ 2026-12-13（P-6 只有复合任务 + F-1 报告靠账渲染）：任务**自带步**时，评估回合
		//   不许把它降级成 simple —— 降级后既没有步账（runs 空 ⇒ 报告渲染无事实可依），
		//   也让"一步步做"的核心失效。评估只许细分/改写步，不许退回单轮。
		if hadSteps && len(task.Steps) > 0 && !useSteps {
			log.Printf("🧭 scheduler: task %s 评估判 simple，但任务自带 %d 步 ⇒ 仍按步执行（只有复合任务）", task.ID, len(task.Steps))
			useSteps = true
		}
		// ★ 2026-12-13 实测：评估判 simple 时 `applyPlan` **会清空 task.Steps**（inherit=false），
		//   于是"任务自带步"被吃掉 —— 账上 steps 明明有，跑到执行却为零。
		//   这里用评估前的快照兜回：自带步的任务不许被判成单轮。
		if hadSteps && len(task.Steps) == 0 && len(origSteps) > 0 {
			task.Steps = origSteps
			useSteps = true
			log.Printf("🧭 scheduler: task %s 评估清空了自带 %d 步 ⇒ 已按快照恢复（只有复合任务）", task.ID, len(origSteps))
		}
		if useSteps {
			kind, delivered, content, firstRoundWrote, rerr = s.runTaskSteps(ctx, task, run)
			// 末步汇总闸（D10）：说要 done，但 report.md 不存在或为空 ⇒ 不算交付
			if rerr == nil && kind == "natural" && !writeStepReportIfNeeded(task) {
				log.Printf("❌ scheduler: task %s 步全过但 report.md 缺失/为空 ⇒ 判 partial", task.ID)
				kind, delivered = "partial", false
			}
		} else {
			kind, delivered, content, firstRoundWrote, rerr = run(WithTaskID(ctx, task.ID), task.SessionID, task.Model, prompt)
			// ★ 阶梯第④档：评估判 simple，却零产出（超时/部分）⇒ 说明"一次能交付"判错，
			//   下一轮评估强制给复合步，而不是继续用同一句话重跑。
			if strings.TrimSpace(content) == "" && task.Structure == "simple" &&
				(kind == "round_timeout" || kind == "partial" || kind == "") {
				task.ForceComposite = true
				task.Structure = ""
				task.Notes = append(task.Notes, "评估判 simple 但连续零产出 ⇒ 升级为复合（下次强制给步）")
				log.Printf("⬆️ scheduler: task %s 升级为复合（simple 连续零产出）", task.ID)
			}
		}
		s.mu.Lock()
		locked = true
		// ★ 主控正在退出（ctx 被 cancel）⇒ 本轮不是任务的错，标记归队（见 settleChatStatusLocked）。
		// ★ 2026-12-16 治本：31 分钟任务轮次超时（ctx DeadlineExceeded）不是「主控退出」——
		//   原来一律当 shutdown 归队 ⇒ 不记 attempt、立刻重派新会话 ⇒ 无限 31m 循环（片3/片7 实测 30min 打转）。
		if ctx.Err() != nil {
			if task.UserTerminated {
				log.Printf("🛑 scheduler: task %s 执行体已被用户终止（不归队）", task.ID)
			} else if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				if strings.TrimSpace(kind) == "" {
					kind = "round_timeout"
				}
				log.Printf("⏰ scheduler: task %s 本轮任务时限 31m 到点 ⇒ round_timeout（不算主控退出）", task.ID)
			} else {
				task.InterruptedByShutdown = true
				log.Printf("♻️ scheduler: task %s 因主控退出被掐断 ⇒ 本轮归队", task.ID)
			}
		}
		if rerr != nil {
			log.Printf("⚠️ scheduler: task %s chat runner error: %v", task.ID, rerr)
			// 超时/中断没带出 exitKind ⇒ 归 round_timeout（映射到 waiting_retry），✗ 不许当 failed。
			if strings.TrimSpace(kind) == "" {
				kind = "round_timeout"
			}
			// ★ F-4（2026-12-13）：设备熔断记账 —— 只有「设备的锅」（5xx/连不上/超时）才计数。
			if opened, why := breakerFail(task.Machine, rerr.Error()); opened {
				log.Printf("🔌 scheduler: 设备 %s **熔断**（连续 %d 次设备侧失败 · 最近 %s）⇒ 摘除 %s，期间不再派单",
					task.Machine, breakerThreshold, why, breakerCooldown)
			}
		} else {
			breakerOK(task.Machine) // 成功一次清零（不惩罚偶发抖动）
		}
		// C4a-2：首轮就写盘、且任务没有 steps（等于没先拆解）⇒ 本轮作废，按待续退回队列重派。
		// 判据只用事实（firstRoundWrote 来自内核第 1 轮写类成功；steps 来自任务件），不猜语气。
		skipDeliver := false
		if firstRoundWrote && !hadSteps {
			log.Printf("🧩 scheduler: task %s 首轮直接写盘且 steps 为空 ⇒ 作废重派（先拆解再动手）", task.ID)
			skipDeliver = true
			content = ""
		}
		// ★ 2026-12-13（F-1 · S1.3）：报告由**系统渲染**，模型正文只落 model-note.md。
		//   渲染拒绝（缺 nonce / 锚点<3 / 未做项空）⇒ 不产 report.md，delivered 保持 false
		//   —— 「我已落盘 3381 字节」这类回执从此不可能被当成交付。
		tdir := filepath.Join(taskWorkRoot(), task.ID)
		_ = os.MkdirAll(tdir, 0o755)
		modelNote := ""
		if strings.TrimSpace(content) != "" {
			modelNote = content
			np := filepath.Join(tdir, "model-note.md")
			if werr := os.WriteFile(np, []byte(content), 0o644); werr != nil {
				log.Printf("⚠️ scheduler: task %s model-note 落盘失败: %v", task.ID, werr)
			}
		}
		rin := buildReportInput(task, modelNote, "")
		// ★ 2026-12-13 实测：收口代码在**放锁后**跑，手里的 task 可能已不含步清单（Steps 空）
		//   ⇒ 渲染器判「零步账」直接拒绝。这里按 id 回查一次账，补回步清单。
		if len(rin.Rows) == 0 && len(task.Steps) == 0 {
			// ★ 这里**已持 s.mu**（5054 行重新加锁）⇒ 只许直接读 map/切片，✗ 再调会重复 Lock 死锁
			//   （2026-12-13 实测：调 taskStepsByID 触发「死锁：同一 goroutine 重复 Lock」panic）。
			for _, qt := range s.queue {
				if qt != nil && qt.ID == task.ID && len(qt.Steps) > 0 {
					task.Steps = append([]TaskStep(nil), qt.Steps...)
					rin = buildReportInput(task, modelNote, "")
					log.Printf("🧾 scheduler: task %s 收口补回步清单 %d 步（用于报告渲染）", task.ID, len(task.Steps))
					break
				}
			}
		}
		// 模型可能直接用写盘工具写了 report.md（否则不能自证）⇒ 先挪走，✗ 不许它冒充渲染产物。
		if _, err := os.Stat(filepath.Join(tdir, chatTaskReportName)); err == nil {
			_ = os.Rename(filepath.Join(tdir, chatTaskReportName), filepath.Join(tdir, "model-report.md"))
			log.Printf("🔀 scheduler: task %s 模型自写的 report.md 已挪到 model-report.md（✗ 不算交付）", task.ID)
		}
		body, noEv, rerr := RenderReportLenient(rin)
		if rerr != nil {
			log.Printf("❌ scheduler: task %s 报告渲染拒绝：%v ⇒ 不算交付（report.md 不落盘）", task.ID, rerr)
		} else if werr := os.WriteFile(filepath.Join(tdir, chatTaskReportName), body, 0o644); werr != nil {
			log.Printf("⚠️ scheduler: task %s report.md 落盘失败: %v", task.ID, werr)
		} else if noEv {
			// ★ A 案（Mr2109 拍板）：降级/失败任务**能看报告**，但账上不认交付。
			task.ReportNoEvidence = true // 治本·第4条：无证据 ⇒ 后面「交付件在盘」不许翻案成 done
			log.Printf("⚠️ scheduler: task %s 已渲染「无证据报告」（锚点<3）⇒ 可看，但**不算交付**", task.ID)
		} else {
			delivered = true
			task.ReportNoEvidence = false
			log.Printf("📄 scheduler: task %s 系统渲染报告 %s（%d 字节 · 锚点由账产出）", task.ID, chatTaskReportName, len(body))
		}
		// ★ 2026-12-13（实测：交付了还在队列里转圈）：步全过 + 期望件齐 + 自然收尾 ⇒ 就是交付了。
		//   锚点<3 只影响**报告上的标注**，不该把状态拉回 waiting_retry —— 那会把已完成的活重新派出去，
		//   实测三条真交付（handoff-gen/selftest/gap-pc02）就这样被反复重派，队列永远清不空。
		if !delivered && noEv && kind == "natural" && stepsAllPassed(task) && len(missingDeliverables(task)) == 0 && !acceptanceWeak(task) {
			delivered = true
			task.Notes = append(task.Notes, "报告锚点<3（仅在报告上标注），但步全过且期望件齐 ⇒ 按交付结账")
			log.Printf("✅ scheduler: task %s 步全过 + 期望件齐 ⇒ 按交付结账（锚点<3 仅标注，不重派）", task.ID)
		}
		// ★ 2026-12-13（实测：handoff-inject 只加了测试文件、功能没写、用例 FAIL，却因"降级结账"
		//   被算成交付）：**有降级步（无进展 rc=-1）就一律不算交付** —— 判据根本没跑过。
		// ★ 2026-12-15 治本③（Mr2109 定）：含降级步但**任务验收判据已全过** ⇒ 按验收结账（收 done），
		//   不再因早先的降级步反复重派→paused（cocoon-test-approval/rollback 的 paused 闭环）。
		//   验收不过的仍 fail-closed 不算交付。
		if anyDegradedStep(task) {
			acceptOK := false
			if task.Acceptance != nil && len(*task.Acceptance) > 0 {
				if ok, _ := acceptGate(task); ok {
					acceptOK = true
				}
			}
			if !acceptOK {
				delivered = false
				task.Notes = append(task.Notes, "含降级步（无进展结账）⇒ 不算交付")
				log.Printf("🚫 scheduler: task %s 含降级步 ⇒ 不算交付（只留报告可看）", task.ID)
			} else {
				task.Notes = append(task.Notes, "含降级步，但验收判据已全过 ⇒ 按验收结账")
				log.Printf("✅ scheduler: task %s 含降级步但验收全过 ⇒ 收 done", task.ID)
			}
		}
		st, merr := chatExitToTaskStatus(kind, delivered, false)
		if merr != nil {
			st = "failed"
		}
		if skipDeliver {
			st = StatusRetry // 规则被绕过：不判 done，也不判 failed —— 退回队列重派
		}
		// ★ 2026-12-13（实测瑕疵）：渲染那一刻终态还没算出来 ⇒ 报告里写的是 running。
		//   状态定了之后**回填**一次（同源渲染，只换 Status），✗ 让报告写错终态。
		if rin.Status != st {
			rin.Status = st
			if body2, _, rerr2 := RenderReportLenient(rin); rerr2 == nil {
				if werr := os.WriteFile(filepath.Join(tdir, chatTaskReportName), body2, 0o644); werr == nil {
					log.Printf("🧾 scheduler: task %s 报告终态回填 ⇒ %s", task.ID, st)
				}
			}
		}
		// ★ F-19（2026-12-13）：收口即写一条消息件 —— Hermes 侧扫 `outbox/` 投递到虫族微信。
		//   幂等键 = task_id+终态（F-20 前半）；失败/降级也发（降级报告 delivered=false 会照实标）。
		writeOutboxEntry(task, st, delivered, noEv, reportAnchors(rin), rin.NotDone,
			filepath.Join(tdir, chatTaskReportName))
		s.settleChatStatusLocked(task, st)
		settled = true
		_ = saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting)
		appendTaskRun(task, st, kind, delivered, firstRoundWrote, chatTaskDurSec(task))
		return
	}
	inf := s.chatInfer
	if inf == nil {
		// 走统一收口：必须出 running 容器，否则任务永久挂在 running（用例已抓到）。
		s.settleChatStatusLocked(task, "failed")
		_ = saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting)
		return
	}
	msgs := []map[string]any{{"role": "user", "content": prompt}}
	// A 方案（Mr2109 2026-11-16 定）：重任务单轮给足时间 —— 墙钟 30m / 单轮 5m，
	// 配合 settleChatStatusLocked 的续跑重派形成「跑→部分→接着跑」。
	cfg := loopcore.Config{MaxRounds: 0, WallClock: 1800 * time.Second, RoundTimeout: 300 * time.Second}
	s.mu.Unlock()
	locked = false
	kres := loopcore.Run(ctx, cfg, task.Model, "你是虫族执行体，完成给定任务。", msgs, loopcore.Deps{Infer: inf})
	s.mu.Lock()
	locked = true
	lcKind := string(kres.ExitKind)
	if strings.TrimSpace(lcKind) == "" && ctx.Err() != nil {
		lcKind = "round_timeout" // 同上：超时不留空 kind，避免落 failed
	}
	st, err := chatExitToTaskStatus(lcKind, kres.DeliveryVerdict == "delivered", false)
	if err != nil {
		st = "failed"
	}
	s.settleChatStatusLocked(task, st)
	appendTaskRun(task, st, lcKind, kres.DeliveryVerdict == "delivered", kres.FirstRoundWroteFile, chatTaskDurSec(task))
	settled = true
	_ = saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting)
}

// noUsableSteps —— 派发前的「步清单可用」判据（纯函数，便于单测）。
//
// hadSteps=false 表示**兜底前**就没有步。此时若兜底出来的三步全是空壳（Do/Check 都空），
// 这枚任务跑起来没有任何可机检的东西 ⇒ 应当拒派，而不是空转一轮再回队列。
func noUsableSteps(hadSteps bool, steps []TaskStep) bool {
	if hadSteps {
		return false // 原生就有步：尊重它，哪怕写得粗
	}
	return len(steps) == 0 || stepsShellLike(steps)
}

// machineLeaseOf —— 读该任务当前未过期的钉机（读面：只查不续期、不落盘、不挑机）。
// 没有租约 / 已过期 / 机器名为空 ⇒ 返回空串（调用方保留记录原值，✗ 编一台假的）。
func (s *MasterScheduler) machineLeaseOf(taskID string) string {
	if s == nil || taskID == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	l, ok := s.chatTaskMachineOf[taskID]
	if !ok || l.Machine == "" || !time.Now().Before(l.ExpireAt) {
		return ""
	}
	return l.Machine
}

// taskStallTTL —— 工具活动静默多久算 stall（默认 15 分钟；`ZERG_TASK_STALL_S` 可调，测试与快验用）。
func taskStallTTL() time.Duration {
	if v := strings.TrimSpace(os.Getenv("ZERG_TASK_STALL_S")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return time.Duration(n) * time.Second
		}
	}
	return 15 * time.Minute
}

// taskTraceStaleFor —— 该任务的 trace 静默了多久（`ok=false` = 没有 trace 文件 ⇒ 判不了，✗ 当 stall）。
//
// 口径：只认「有 trace 且 mtime 旧」⇒ 工具确实停了；没有 trace 的任务（老任务/纯文本任务）不在此判，
// 交给心跳那条老判据，避免把「从没跑过工具」误杀。
func taskTraceStaleFor(t *Task, now time.Time) (time.Duration, bool) {
	if t == nil || strings.TrimSpace(t.ID) == "" {
		return 0, false
	}
	st, err := os.Stat(TaskTracePath(t.ID))
	if err != nil {
		return 0, false
	}
	// ★ 2026-12-16 治本（片3 实测：排队等件锁 43 分钟后 14:22:12 派发，14:22:44 被
	//   「工具静默 2614s · trace 停在 13:39:10」误判 stall 落 paused）：
	//   排队/重启/续跑之前的静默不算本轮账 —— 基线取 max(trace mtime, ClaimedAt/本轮派发时刻)。
	base := st.ModTime()
	if t.ClaimedAt != nil && t.ClaimedAt.After(base) {
		base = *t.ClaimedAt
	}
	if base.After(now) {
		base = now
	}
	return now.Sub(base), true
}
