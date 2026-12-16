package api

import (
	"encoding/json"
	"fmt"
	"github.com/Mr2109/zerg-swarm/core/internal/agent"
	"github.com/Mr2109/zerg-swarm/core/internal/bridge"
	"github.com/Mr2109/zerg-swarm/core/internal/chat"
	"github.com/Mr2109/zerg-swarm/core/internal/config"
	"github.com/Mr2109/zerg-swarm/core/internal/contract"
	"github.com/Mr2109/zerg-swarm/core/internal/gateway"
	"github.com/Mr2109/zerg-swarm/core/internal/modellock"
	"github.com/Mr2109/zerg-swarm/core/internal/prioqueue"
	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
	"github.com/Mr2109/zerg-swarm/core/internal/store"
	"github.com/Mr2109/zerg-swarm/core/internal/store/zdb"
	"github.com/Mr2109/zerg-swarm/core/internal/subtask"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

// Handlers 封装所有 HTTP 处理器需要的依赖。
type Handlers struct {
	Config          *config.FleetConfig
	ConfigPath      string // B11: 配置文件路径（热加载用）
	Store           *store.Store
	HeartbeatLogger *slog.Logger     // v2.3 B1: 心跳专用日志，分离到 /tmp/zerg-heartbeat.log
	Gateway         *gateway.Gateway // v2.5.5 #9 补充5: 心跳健康清零熔断用
	Scheduler       *MasterScheduler // v2.5.5 T3: 主控总调度器（两级调度）
	// Bridge 链路桥（internal/bridge）—— 心跳存活 + 重连对账的**唯一**实例。
	// 病灶: 包落了 16 用例却无生产调用点 = 死码（store 只推 LastSeen，没人判「静默 30s ⇒ 离线」）。
	// ★ 判决不在此另写一份: 状态迁移/对账全在 bridge 包内，本文件只做 HTTP → 桥的转接。
	Bridge *bridge.Bridge
	// v2.5.7 对话→任务集成: 来源对话内容查询（派任务带上下文——main.go 对话模块就绪后注入）
	ChatStore *chat.ChatStore
	// DisableFleetPull —— 关掉「主控主动拉 /status」（测试用：默认 false = 开）。
	// 为什么需要开关：单测的名册里那台机可能是假地址，真拨号会把用例拖成 0.7s 超时且依赖网络。
	DisableFleetPull bool

	// 模型目录根覆盖（GET /api/models/registry 用）。空 = 标准解析
	// （ZERG_MODELS_DIR 优先，缺省 ~/.zerg/models）——测试注入 t.TempDir() 用。
	ModelsDir string

	// ── 机群日志面（GAP-20260927-202 ① · 段1 主控侧）───────────────────────
	// FleetLogs = 机群日志落盘库实例（测试/主控可注入）；nil ⇒ 首次用时经 fleetLogsLazy
	// 惰性打开默认库（statepath）；打开失败 ⇒ fail-closed 退 503。
	FleetLogs *FleetLogStore
	// fleetLogsLazy — 每实例惰性打开器（并发安全）。
	fleetLogsLazy fleetLogsLazy

	// ── 资源管理器观测面（《设计-资源管理器》批 4）──────────────────────────
	// ResourcePins 是 pin/unpin 的动作侧（转发到子端）。nil = 未接线（接口如实返回 503）。
	ResourcePins ResourcePinController
	// KvCacheBytesPerElem 是 KV cache 每元素字节（引擎 --cache-type-k/v；如 fp16=2）。
	// 0 = 未知（GGUF 不记录）→ 估算回退常量并标 estimated=true。测试/运维可注入真值。
	KvCacheBytesPerElem float64
	// EngineOverheadGb 是引擎运行时/临时缓冲固定开销（GiB）。0 = 未知 → 回退常量并标 estimated。
	EngineOverheadGb float64

	// ── 文件/目录浏览器（《设计-文件浏览器虫茧-20260913》阶段 1）──────────────
	// FileBrowserAudit 仅测试注入：open/reveal 审计的目录与轮转参数（nil = ~/.zerg/logs +
	// 1 MiB/留 5 份/清 30 天）。测试要"造小上限 + 伪时钟"验证轮转与过期清理，又不能碰 ~/.zerg。
	FileBrowserAudit *fileBrowserAuditParams
	// FileBrowserRun 仅测试注入："交给系统"动作的执行器（nil = 真跑 open/xdg-open）。
	// 为什么必须可注入：测试若真执行 open，会弹出访达窗口——那不是一个可重复的测试。
	FileBrowserRun func(action, abs string) error
}

// writeJSON 辅助函数：写入 JSON 响应。
func writeJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

// writeError 辅助函数：写入错误 JSON 响应（**兼容路径**——多语言 L4 后 API 一律用 writeErrorCode）。
// v2.5.6 错误码设计（2026-08-29）: 响应格式对齐网关——{"error":{"type":"<code>","message":"<msg>"}}
// 多语言 L4（2026-09-11）: api 包 88 处调用点已全部迁到 writeErrorCode（type=UPPER_SNAKE_CASE），
// 本函数仅保留给外部插件/未来接口兜底（客户端两种形态都能解析——ui parse_api_error）。
func writeError(w http.ResponseWriter, status int, message string) {
	// §九 M2 `R` 面：**先脱敏、再编码**（`obs_bridge.go` 是这条规矩的接电点——已红第 10 条
	// 的病灶就是「规则写了、没人接电」）。
	writeJSON(w, status, map[string]string{"error": redactedMessage(message)})
}

// writeErrorCode 带分类码的错误响应（错误码体系——对齐网关 {"error":{"type":code,"message":msg}}）
// 用法: writeErrorCode(w, http.StatusNotFound, "MODEL_NOT_FOUND", "模型不存在: xxx")
//
// 多语言 L4（2026-09-11）约定：
//   - code 用 UPPER_SNAKE_CASE（对齐 Google AIP-193 reason 与网关 type）
//   - **双写期：只加 code，不改 message**（旧客户端读 message/HTTP 状态照常工作）
//   - UI 侧按 code 渲染本地化文案（ui/src/api.rs parse_api_error + locales 的 apierr.* 键），
//     未收录的 code 原样回显服务端 message——因此新增 code 不必同步发 UI
func writeErrorCode(w http.ResponseWriter, status int, code, message string) {
	writeErrorCodeKeep(w, status, code, message)
}

// writeErrorCodeKeep 与 `writeErrorCode` **同一信封、同一脱敏管线**；唯一差别是 `keep` 里的串
// （**只许放调用方请求里带来的标识符**：主机名 / 模型名这类回显）不被用户折叠吃掉。
//
// 为什么需要它（GAP-20261101-02）：主机名与 OS 用户名同名时（本机实测 `Mr2109`），脱敏的
// 「裸用户名 → ${USER}」会把报错里的主机名折成 `${USER}` ⇒ 操作者看不出是哪台机。
// 契约与实现见 `obs_bridge.go: redactedMessageKeep`（含「✗ 不许放秘密」这条硬约束）。
func writeErrorCodeKeep(w http.ResponseWriter, status int, code, message string, keep ...string) {
	writeJSON(w, status, map[string]interface{}{
		"error": map[string]string{
			"type":    code,
			"message": redactedMessageKeep(message, keep...), // 先脱敏、再编码
		},
	})
}

// inferKind —— 按 description 正则推断任务性质（派发前回填用）。
// 命中「实现/修复/补齐」⇒ 实现；「调研/量化/报告」⇒ 核查；「待拍/须人拍」⇒ 待拍；缺省空。
// 闭集外（如「待拍」）由调用方决定是否落库——本函数只负责推断，不校验闭集。
func inferKind(desc string) string {
	if strings.Contains(desc, "实现") || strings.Contains(desc, "修复") || strings.Contains(desc, "补齐") {
		return "实现"
	}
	if strings.Contains(desc, "调研") || strings.Contains(desc, "量化") || strings.Contains(desc, "报告") {
		return "核查"
	}
	if strings.Contains(desc, "待拍") || strings.Contains(desc, "须人拍") {
		return "核查" // ✗ 返回「待拍」：不在 zdb.TaskKinds 闭集（实现/核查/负控/文档/废弃）⇒ 会被提交校验拒
	}
	return ""
}

// taskSubmitterSet —— 提交来源闭集（缺口 GAP-20261029-17）。
// ★ 与 `zdb.TaskSubmitters` 逐字同集；这里不 import zdb，只为不把 sqlite 驱动拖进 api 包 ——
// 两处要同改（zdb 侧另有 DB CHECK 兜底）。
var taskSubmitterSet = map[string]bool{"human": true, "chat": true, "agent": true, "unknown": true}

// resolveTaskSubmitter —— 「谁提交的」唯一判定口（缺口 GAP-20261029-17）。
//
// 判据按序、命中即停；**判不出就 unknown，✗ 不猜**：
//
//	① 调用方显式给了 submitter ⇒ 只收闭集，非法值回 `bad`（handler 转 400）。
//	   · `chat` 没给 ref ⇒ 用 parent_session_id 补（对话内工具只带会话 id 的既有形态）；
//	   · `chat` / `agent` 给了 ref ⇒ 原样落。
//	② 没显式给、但带了 parent_session_id ⇒ chat ＋ 该会话 id（UI「派任务」/ 对话内工具的既有真源）。
//	③ 其余 ⇒ unknown ＋ 空 ref（裸 HTTP、内部调度）。主控**不看进程树猜**「你是不是子代理」——
//	   子代理要留痕，就自己报 agent ＋ 代理 id。
func resolveTaskSubmitter(explicit, explicitRef, parentSessionID string) (submitter, ref *string, bad string) {
	explicit = strings.TrimSpace(explicit)
	explicitRef = strings.TrimSpace(explicitRef)
	parentSessionID = strings.TrimSpace(parentSessionID)
	if explicit != "" {
		if !taskSubmitterSet[explicit] {
			return nil, nil, explicit
		}
		if explicitRef == "" && explicit == "chat" {
			explicitRef = parentSessionID
		}
		s := explicit
		if explicitRef != "" {
			r := explicitRef
			return &s, &r, ""
		}
		return &s, nil, ""
	}
	if parentSessionID != "" {
		s, r := "chat", parentSessionID
		return &s, &r, ""
	}
	s := "unknown"
	return &s, nil, ""
}

// SubmitTaskHandler 提交任务到总调度器（v2.5.5 T3——外部任务接入/内部任务触发）
func (h *Handlers) SubmitTaskHandler(w http.ResponseWriter, r *http.Request) {
	if h.Scheduler == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "SCHEDULER_NOT_STARTED", "总调度器未启动")
		return
	}
	var req struct {
		// B 项③ 片（单子）最小 schema: slice_id / depends_on / owner / acceptance。
		// **只在声明了片字段时**才过挂板校验（未声明 ⇒ 与改动前逐字节等价——现有任务零回归）。
		SliceInput
		// ScopePaths —— 允许改哪些路径（任务可改范围声明）。
		// ★ 与 `SliceInput`（片 schema）正交：这是任务级字段，放在 anon 结构顶层。
		//   用 *[]string 而非 []string：键缺省 ⇒ nil（「没给」）；
		//   `"scope_paths":[]` ⇒ 非空切片（「给了空数组」）—— 两件事不合并，透传给 Task。
		ScopePaths  *[]string `json:"scope_paths,omitempty"`
		ID          string    `json:"id"`
		Description string    `json:"description"`
		Type        string    `json:"type"`     // internal/external
		Priority    int       `json:"priority"` // 优先级（默认 internal）
		// 任务性质（GAP-20261107-02）：闭集 实现/核查/负控/文档/废弃（真源 zdb.TaskKinds）。
		// ★ CLI 侧 `--kind` 从 GAP-20261107-02 起就在发这个键；此前本结构没有该字段，
		//   JSON 解码直接丢掉 ⇒ 库里 kind 恒空、人面恒印「未标」（实测 2026-11-08）。
		Kind string `json:"kind"`
		// GapID —— 缺口 id（P3 治本 · 2026-12-12）：CLI `--gap` 发这个键；收下即落任务账。
		GapID string `json:"gap_id,omitempty"`
		// ExpectedFiles —— 期望交付件（2026-12-13）：CLI `--deliver` 发这个键。
		//   不收就 400（DisallowUnknownFields），实测 CLI 已发、服务端没认 ⇒ 提交被拒。
		ExpectedFiles []string `json:"expected_files,omitempty"`
		// InitialStatus —— 建单时的初始状态（可空）。只收 "paused"：用于「判据待补 / 需人先看一眼」
		// 这类**明知跑不了**的任务——建成就挂着、不排队、不空转（2026-11-21：78 条无判据任务
		// 被派出去后必然失败再重试，队列空转就是这个来源）。其它值一律拒收，避免绕过队列语义。
		InitialStatus string `json:"initial_status,omitempty"`
		Model         string `json:"model"`
		Workdir       string `json:"workdir"`
		Flow          string `json:"flow"` // v2.5.6: "zerg"=程序定量驱动新流程（空=旧 CA 流程）
		// v2.5.7 对话→任务集成: 来源对话/消息（UI"派任务"带——任务详情可回溯来源）
		ParentSessionID string `json:"parent_session_id"`
		ParentMessageID string `json:"parent_message_id"`
		// 提交来源（缺口 GAP-20261029-17）：调用方**自报**谁提交的。
		//   CLI 直调 ⇒ 显式给 human；对话内工具 ⇒ chat ＋ 会话 id；
		//   子代理 ⇒ agent ＋ 代理 id；什么都不给 ⇒ 主控不猜（落 unknown）。
		Submitter    string `json:"submitter"`
		SubmitterRef string `json:"submitter_ref"`
		// 单卵时限（GAP-20260926-201 全通路）：CLI `--timeout` ⇒ 本字段 ⇒ 落进任务（下方透传）。
		// 单位 = **秒**（与子端 env `ZERG_EGG_MAX_S` 同口径）。
		EggMaxS string `json:"egg_max_s"`
		// ============ P1 优先权（queue-class）============
		// Class 只能**由茧下发**（= meta.ai_class 的冻结值），且只许持平或自降。
		// ★ 不写 = 落 cocoon（Q-F）；写了但没有 cocoon_id ⇒ 拒（否则任何人自称 interactive
		//   就等于自己给自己发优先权）。
		Class    string `json:"class"`
		CocoonID string `json:"cocoon_id"`
		// Steps 占位：另一路在加 Task.Steps，先声明本键（让严格解码不吃 steps —— 透传待合）。
		Steps     []TaskStep `json:"steps,omitempty"`
		SessionID string     `json:"session_id,omitempty"`
		Tier        string     `json:"tier,omitempty"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeErrorCode(w, http.StatusBadRequest, "INVALID_BODY", "请求体解析失败: "+err.Error())
		return
	}
	if req.Description == "" {
		writeErrorCode(w, http.StatusBadRequest, "MISSING_DESCRIPTION", "description 不能为空")
		return
	}
	// 外部请求 tier=P0 ⇒ 400（不静默降级）——内部任务由调度器自行决定 P0。
	if req.Type == "external" && req.Tier == "P0" {
		writeErrorCode(w, http.StatusBadRequest, "TIER_P0_FORBIDDEN", "外部请求不允许 tier=P0（由内部调度器决定）")
		return
	}
	// 复合任务体（Mr2109 2026-11-16 定）：一律带 steps[]。
	// 服务端对**未声明**的老调用补默认三步（do/check/done）并标 steps_defaulted，
	// 不静默、不 400（HTTP 面还有内部调用与用例）；**强制**落在 CLI 侧：
	// `zerg task submit` 不给 --step ⇒ 退 2（见 family_task.go）。
	if len(req.Steps) == 0 {
		// 兜底三步不再自带恒真判据；这里没有 acceptance 可继承 ⇒ 判据留空，由产物判定兜住。
		req.Steps = defaultStepsFor(&Task{ID: req.ID, Description: req.Description})
	}
	// ★ 2026-12-15 治本 #2（提交面判据预检）：acceptance / 步 check 里的 `go test ./X`
	//   若模块根下找不到 X ⇒ 入队前就 400 并给改写建议（防 go.mod not found 跑到验收才炸）。
	{
		var accForCheck []string
		if req.Acceptance != nil {
			accForCheck = append(accForCheck, *req.Acceptance...)
		}
		for _, st := range req.Steps {
			if st.Check != "" {
				accForCheck = append(accForCheck, st.Check)
			}
		}
		if msg := AcceptancePrecheck(req.Workdir, accForCheck); msg != "" {
			writeErrorCode(w, http.StatusBadRequest, "ACCEPTANCE_PRECHECK", msg)
			return
		}
	}
	// 任务性质（GAP-20261107-02）：缺省落「实现」；给了就必须在闭集内（✗ 不静默纠正拼写、
	// ✗ 不把非法值降级成空——空只代表 0005 之前的老行）。
	taskKind := strings.TrimSpace(req.Kind)
	if taskKind == "" {
		// 派发前按 description 正则回填（已有值不覆盖）；推断不出 ⇒ 落缺省「实现」。
		if inferred := inferKind(req.Description); inferred != "" {
			taskKind = inferred
		} else {
			taskKind = zdb.DefaultTaskKind
		}
	} else if !zdb.IsTaskKind(taskKind) {
		writeErrorCode(w, http.StatusBadRequest, "INVALID_KIND",
			"kind 只收 "+strings.Join(zdb.TaskKinds, "/")+"（收到 "+taskKind+"）")
		return
	}
	// 提交来源（缺口 GAP-20261029-17）：唯一判定口 —— 显式自报 > parent_session_id ⇒ chat > unknown。
	submitter, submitterRef, badSubmitter := resolveTaskSubmitter(req.Submitter, req.SubmitterRef, req.ParentSessionID)
	if badSubmitter != "" {
		writeErrorCode(w, http.StatusBadRequest, "INVALID_SUBMITTER",
			"submitter 只收 human/chat/agent/unknown（收到 "+badSubmitter+"）")
		return
	}
	description := req.Description
	// v2.5.7 对话→任务: 带来源会话时——附上对话最后用户请求（CA 任务描述有上下文——不然只知道"处理对话 xxx"不知道干啥）
	if req.ParentSessionID != "" && h.ChatStore != nil {
		if msgs, err := h.ChatStore.ListMessages(req.ParentSessionID); err == nil {
			for i := len(msgs) - 1; i >= 0; i-- {
				if msgs[i].Role == "user" && msgs[i].Content != "" {
					description = description + "\n\n[来源对话 " + req.ParentSessionID + "——用户最后请求]\n" + msgs[i].Content
					break
				}
			}
		}
	}
	taskType := req.Type
	if taskType == "" {
		taskType = "internal"
	}
	priority := TaskPriority(req.Priority)
	if priority == 0 {
		if taskType == "external" {
			priority = PriorityExternal
		} else {
			priority = PriorityInternal
		}
	}
	// P1 优先权：档位入口（fail-closed —— 没装配查询函数时，带 class 的提交一律拒，
	// ✗ 不许"装配没接上就随便给"）。
	taskClass, cerr := resolveTaskClassFor(TokenClassFromRequest(r), req.Class, req.CocoonID)
	if cerr != nil {
		writeErrorCode(w, http.StatusBadRequest, cerr.code, cerr.msg)
		return
	}
	id := req.ID
	if id == "" {
		id = fmt.Sprintf("task-%d", time.Now().UnixNano())
	}
	// 初始状态：默认 queued；只有显式 initial_status=paused 才挂着不排队（见字段注释）
	startStatus := "queued"
	if v := strings.TrimSpace(req.InitialStatus); v != "" {
		if v != "paused" {
			writeErrorCode(w, http.StatusBadRequest, "INVALID_INITIAL_STATUS",
				"initial_status 只收 paused（收到 "+v+"）—— 其它状态由调度器自己流转")
			return
		}
		startStatus = v
	}
	// ★ 2026-11-23（Mr2109 定）：**任务底层就是对话轮次 ⇒ 未指定模型时跟随"对话默认模型"**。
	//
	// 语义两条，缺一不可：
	//   ① 任务**显式指定**了模型（`--model` / `model:` 键）⇒ 原样用，绝不覆盖（指定优先）；
	//   ② 没指定 ⇒ 取对话默认（`<状态目录>/chat-default-model.json` > env > 网关 live > 内置），
	//      并把"这名字是谁给的"打进日志 —— 否则"任务用哪个模型跑的"在外部无法分辨。
	//
	// 为什么不再留空：空 model 到执行侧只能靠猜，而猜错的表现是"任务回答与预期模型不符"，比报错难查。
	taskModel := strings.TrimSpace(req.Model)
	if taskModel != "" {
		// ★ 2026-12-12（Mr2109 定：**任务队列不再指定模型**，用哪台设备就自动调那台默认模型）
		// 带了 --model 也忽略 —— 否则模型随任务走，又把「哪台能接」钉死。
		slog.Info("任务带了 --model ⇒ 忽略（模型随设备，不随任务）", "ignored", taskModel)
		taskModel = ""
	}
	if taskModel == "" {
		// ★ 2026-12-12（Mr2109 定：lane 队列**按设备派发**，不按模型派发）——
		// 这里**不**再塞「对话默认模型」：模型一旦钉死，只有驻留它的机器能接，
		// 其余设备空转、被派到就是 503（实测 pc01 空转 40 分钟、三路 lane 全军覆没）。
		// 留空 ⇒ 派发时 `pickIdleDeviceLocked` 先挑空闲设备，用它驻留的模型；
		// 也不会再「靠猜」——选中哪台、用哪个模型，派发日志逐字写出。
		slog.Info("任务未指定模型 ⇒ 留空，派发时按设备选（不塞对话默认）")
	}
	task := &Task{
		ID:              id,
		Description:     description,
		Priority:        priority,
		Type:            taskType,
		Status:          startStatus,
		GapID:           strings.TrimSpace(req.GapID), // P3：缺口 id（空 ⇒ 无关联，界面明写「无关联」）
		ExpectedFiles:   req.ExpectedFiles,            // ★ 期望交付件（收口核对：缺件 ⇒ 不算交付）
		Kind:            taskKind,                     // GAP-20261107-02：任务性质（缺省「实现」，老任务才为空）
		Model:           taskModel,
		Workdir:         req.Workdir,
		Flow:            req.Flow, // v2.5.6: "zerg"=程序定量驱动新流程
		ParentSessionID: req.ParentSessionID,
		ParentMessageID: req.ParentMessageID,
		Submitter:       submitter,    // GAP-20261029-17：是谁提交的（nil 只可能出现在旧件里）
		SubmitterRef:    submitterRef, // 具体引用（chat 会话 id / agent id）
		// ScopePaths —— 允许改哪些路径（透传）。nil=没给、[]=给了空数组，两件事不合并。
		ScopePaths: derefStrings(req.ScopePaths),
		EggMaxS:    req.EggMaxS,  // GAP-20260926-201：透传（✗ 不丢）
		Class:      taskClass,    // P1 优先权（空 = cocoon，由队列侧兜）
		CocoonID:   req.CocoonID, // 设备粘性键（空 = 不是茧发的任务）
		Steps:      req.Steps,
		SessionID:  req.SessionID,
		CreatedAt:  time.Now(),
	}
	// B 项③ 片（单子）: 片字段落进任务（未声明片字段 ⇒ 全是零值，等价于没这一行）
	req.SliceInput.ApplyTo(task)
	// ★ 2026-12-15（归零）：提交那一刻留快照 —— reset(keepStructure=false) 按它恢复提交态
	if snapB, jErr := json.Marshal(task); jErr == nil {
		task.SubmitSnapshot = snapB
	}
	if req.SliceInput.Declared() {
		// 声明了片字段 ⇒ **挂板校验**后入队（缺 slice_id / 缺 acceptance 声明 / depends_on 环 / 悬空依赖
		// ⇒ 400 + 机器可判错误码，**拒绝入队**）。校验与入队共用 SubmitSlice 这一个判定点。
		if err := h.Scheduler.SubmitSlice(task); err != nil {
			if serr, ok := err.(*SliceValidationError); ok {
				writeErrorCode(w, http.StatusBadRequest, serr.Code, serr.Message)
				return
			}
			writeErrorCode(w, http.StatusBadRequest, "SLICE_MOUNT_REJECTED", err.Error())
			return
		}
	} else {
		// 非片（现有全部任务走这条）: 原实现逐字不变——零回归
		h.Scheduler.Submit(task)
	}
	writeJSON(w, http.StatusAccepted, map[string]interface{}{
		"id":       task.ID,
		"status":   task.Status,
		"priority": task.Priority,
		"type":     task.Type,
	})
}

// ListTasksHandler 列出任务（总调度器视角——所有任务状态——含历史）
// v2.5.5 虫族UI: 返回 running + queue + history（UI 3 组显示）
func (h *Handlers) ListTasksHandler(w http.ResponseWriter, r *http.Request) {
	if h.Scheduler == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "SCHEDULER_NOT_STARTED", "总调度器未启动")
		return
	}
	h.Scheduler.mu.Lock()
	tasks := make([]*Task, 0, len(h.Scheduler.queue)+len(h.Scheduler.running)+len(h.Scheduler.history))
	// v2.5.5 去重（2026-08-21 发现——失败自动重跑任务同 ID 在 history+queue 重复——列表重复显示）
	seen := map[string]bool{}
	addTask := func(t *Task) {
		if t == nil || seen[t.ID] {
			return
		}
		seen[t.ID] = true
		tasks = append(tasks, t)
	}
	for _, t := range h.Scheduler.queue {
		addTask(t)
	}
	for _, t := range h.Scheduler.running {
		addTask(t)
	}
	for _, t := range h.Scheduler.history {
		addTask(t)
	}
	h.Scheduler.mu.Unlock()
	// ★ 2026-11-23（Mr2109：「UI 正在执行的任务，最先要看到推理机器名」）：
	//   这里以前用 `modelMachineMap` 把 **每条任务的 Machine 一律覆盖** 成「模型声明所在的机器」，
	//   于是真在两台机之间调度时，列表永远显示第一台（实测：任务钉 edge-node 真跑、列表写 Mr2109）。
	//   现在口径：① 运行中且有活租约 ⇒ 用**活的推理机**（唯一可信）；
	//            ② 否则只在 Machine 为空时用声明表推一台（不覆盖已有读数）。
	//   ★ 一律写进**副本**，不改调度器持有的真任务对象（以前这里是就地改，等于把展示值写成了数据）。
	out := make([]*Task, 0, len(tasks))
	reviewGroups := computeReviewGroups(tasks, readMergePendingIDs())
	machineOf := h.modelMachineMap()
	for _, t := range tasks {
		cp := *t
		// ★ 2026-12-13（实测：已终止件的 Status 在内存里仍是 queued/paused ⇒ 列表撒谎）：
		//   展示层统一按 UserTerminated 归正 —— 只改副本，不回写数据（数据层另有六处闸）。
		if cp.UserTerminated && cp.Status != StatusFailed {
			cp.Status = StatusFailed
		}
		// 派生桶位：让客户端把「已终止」与「跑失败」分开统计（✗ 混算）
		cp.Terminated = cp.UserTerminated
		// ★ 2026-12-15：人工审分组（后端唯一口径；UI 只按此字段渲染／计数）
		cp.ReviewGroup = reviewGroups[cp.ID]
		// 数据瑕疵只标注、不编造：历史终止件没写理由 ⇒ 明说"历史缺失"
		if cp.UserTerminated && strings.TrimSpace(cp.FailReason) == "" {
			cp.FailReason = "历史缺失（终止时未填理由）"
		}
		if live := h.Scheduler.InferMachineOf(t.ID); live != "" {
			cp.Machine = live
		} else if cp.Machine == "" {
			if m, ok := machineOf[cp.Model]; ok {
				cp.Machine = m
			} else {
				cp.Machine = "本机"
			}
		}
		out = append(out, &cp)
	}
	tasks = out
	// ★ 缺口 `GAP-20260926-18` 第一步：补状态真源三格（只读 · 不碰写路径）
	annotateTaskStateTruth(tasks)
	resp := map[string]interface{}{
		"tasks": tasks,
		"count": len(tasks),
	}
	// ★ 2026-12-12（P0 · B4 · GAP-20261212-06）：`?activity=1` 追加「此刻在哪个文件」。
	//   只对 running 任务现读 trace（其余不读，省 IO）；读失败落字段，不拖垮列表。
	if r.URL.Query().Get("activity") == "1" {
		resp["activity"] = CollectTaskActivity(tasks)
	}
	writeJSON(w, http.StatusOK, resp)
}

// TaskDetailHandler 任务详情（v2.5.5 虫族UI: 点击任务看全部数据——含跟踪）
// GET /api/tasks/{id}——基本信息 + 执行时间线（events.jsonl 解析）+ 产物
func (h *Handlers) TaskDetailHandler(w http.ResponseWriter, r *http.Request) {
	if h.Scheduler == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "SCHEDULER_NOT_STARTED", "总调度器未启动")
		return
	}
	taskID := chi.URLParam(r, "id")
	h.Scheduler.mu.Lock()
	var task *Task
	if t, ok := h.Scheduler.running[taskID]; ok {
		task = t
	} else if t, ok := h.Scheduler.history[taskID]; ok {
		task = t
	} else {
		// v2.5.5 修复（2026-08-22 skill 测试发现）: queued 任务在 queue heap——详情也要查
		for _, t := range h.Scheduler.queue {
			if t.ID == taskID {
				task = t
				break
			}
		}
	}
	h.Scheduler.mu.Unlock()
	if task == nil {
		writeErrorCode(w, http.StatusNotFound, "TASK_NOT_FOUND", "任务不存在: "+taskID)
		return
	}
	// 组装详情（基本信息 + 跟踪）
	detail := map[string]interface{}{
		"id":           task.ID,
		"description":  task.Description,
		"type":         task.Type,
		"priority":     task.Priority,
		"status":       task.Status,
		"model":        task.Model,
		"workdir":      task.Workdir,
		"created_at":   task.CreatedAt,
		"completed_at": task.CompletedAt,
		"issue_path":   task.IssuePath,
		// 提交来源（缺口 GAP-20261029-17）：旧件是 nil ⇒ JSON 出 null（未迁移，不猜）。
		"submitter":     task.Submitter,
		"submitter_ref": task.SubmitterRef,
	}
	// ★ 2026-12-16：详情补步清单真源 = task.Steps（与 /api/tasks、workbench、状态栏同源）。
	//   原来详情只有 conversations.steps（每步会话、重试会重复 step_n）⇒ UI 详情步数看着不一致。
	detail["steps"] = task.Steps
	stepsDone := 0
	for _, st := range task.Steps {
		if st.Done && !st.Degraded {
			stepsDone++
		}
	}
	detail["steps_done"] = stepsDone
	detail["steps_total"] = len(task.Steps)
	// v2.5.6 详情补设备（Mr2109 2026-08-27）；★ 2026-11-23 起「活的推理机」优先
	{
		live := ""
		if h.Scheduler != nil {
			live = h.Scheduler.InferMachineOf(task.ID)
		}
		machine := live
		if machine == "" {
			machine = task.Machine
		}
		if machine == "" {
			if m, ok := h.modelMachineMap()[task.Model]; ok {
				machine = m
			} else {
				machine = "本机"
			}
		}
		detail["machine"] = machine
		detail["infer_machine"] = live // 空 = 此刻没有在推理（UI 据此显示「—」而不是假的机器名）
	}
	// ★ 2026-11-23（task-1795069760561803000 · UI 对话树）：详情里直接带「父会话 + 各步会话」骨架，
	//   UI 不必再发第二条请求；消息本体仍由点开某一行后再懒加载（/api/chat/sessions/{sid}/messages）。
	if h.ChatStore != nil {
		if rows, err := h.ChatStore.ListTaskConversations(task.ID); err == nil {
			var parent any = nil
			steps := make([]any, 0, len(rows))
			for i, row := range rows {
				if i == 0 {
					parent = row
					continue
				}
				steps = append(steps, row)
			}
			detail["conversations"] = map[string]any{
				"parent": parent,
				"steps":  steps,
				"count":  len(rows),
			}
		} else {
			detail["conversations"] = map[string]any{"parent": nil, "steps": []any{}, "count": 0, "error": err.Error()}
		}
	}
	// 跟踪数据（events.jsonl 解析——轮次/工具/token）
	trace := parseTaskTrace(task.ID)
	detail["trace"] = trace
	// S8: 结晶模式阶段进度卡（plan.json+crystallization.jsonl——任务目录读）
	{
		taskDir := filepath.Join(statepath.TaskRoot(), sanitizeID(task.ID))
		if plan, err := subtask.LoadPlan(taskDir); err == nil && plan != nil {
			crystals, _ := subtask.LoadCrystals(taskDir)
			type StageView struct {
				ID      string   `json:"id"`
				Goal    string   `json:"goal"`
				Status  string   `json:"status"` // done/partial/blocked/running/pending
				Results []string `json:"results,omitempty"`
			}
			var stages []StageView
			for _, stepID := range plan.SortedStepIDs() {
				step := plan.StepByID(stepID)
				if step == nil {
					continue
				}
				sv := StageView{ID: step.ID, Goal: step.Goal, Status: "pending"}
				if c, ok := crystals[step.ID]; ok {
					sv.Status = string(c.ExitKind)
					sv.Results = c.Results
				}
				stages = append(stages, sv)
			}
			if stages != nil {
				detail["stages"] = stages
				detail["subtask_mode"] = true
			}
		}
	}
	// v2.5.5 虫族UI 任务详情增强（Mr2109 2026-08-20）: 执行报告 + 复查报告
	// 执行报告: workdir/internal-task-report.md（执行模型写的）
	// 复查报告: workdir/review-report.md 或复查任务工作区的报告
	// v2.5.5 修复（2026-08-22 skill 测试发现）: 不依赖 task.Workdir（可能空）——按任务 ID 读任务目录
	{
		// 执行报告（任务目录——CA 写任务目录/work——2026-08-21 修复）
		taskDir := filepath.Join(statepath.TaskRoot(), sanitizeID(task.ID))
		execReport := FindTaskReport(filepath.Join(taskDir, "work"))
		if execReport != "" {
			if content, err := os.ReadFile(execReport); err == nil {
				detail["exec_report"] = string(content)
			}
		}
		// 任务目录根的报告（复制保留——copyReportToTaskDir）
		if _, ok := detail["exec_report"].(string); !ok || detail["exec_report"] == "" {
			rootReport := filepath.Join(taskDir, "internal-task-report.md")
			if content, err := os.ReadFile(rootReport); err == nil {
				detail["exec_report"] = string(content)
			}
		}
		// git 回退（旧任务——worktree merge 后报告进 git）
		if _, ok := detail["exec_report"].(string); !ok || detail["exec_report"] == "" {
			if content := gitShowReport(task.ID, "internal-task-report.md"); content != "" {
				detail["exec_report"] = content
			}
		}
		// 复查报告（review-report.md——复查模型写的——约定文件名——写执行任务目录）
		reviewReport := filepath.Join(taskDir, "review-report.md")
		if content, err := os.ReadFile(reviewReport); err == nil {
			detail["review_report"] = string(content)
		}
		// 复查报告 git 回退（任务目录没有——git 历史找）
		if _, ok := detail["review_report"].(string); !ok || detail["review_report"] == "" {
			if content := gitShowReport(task.ID, "review-report.md"); content != "" {
				detail["review_report"] = content
			}
		}
	}
	writeJSON(w, http.StatusOK, detail)
}

// gitShowReport 从 git 历史找回任务报告（worktree merge 回 main——报告在 git 保留）
// v2.5.5 修复（2026-08-21 Mr2109发现——UI 报告缺失——英文报告写 git）
// 查 task-<ID> 分支/或 main 历史里的报告文件——内容验证（防共享旧报告误显示）
func gitShowReport(taskID, reportName string) string {
	repoDir := statepath.WorkspaceRoot()
	branch := worktreeBranchFor(taskID)
	// 尝试分支（task-<ID>——merge 前）
	cmd := exec.Command("git", "-C", repoDir, "show", branch+":"+reportName)
	if out, err := cmd.CombinedOutput(); err == nil && len(out) > 0 {
		return string(out)
	}
	// 回退: main 历史找（git log 找报告路径）——但验证内容（防同名共享报告误显示）
	cmd2 := exec.Command("git", "-C", repoDir, "log", "--all", "--format=%H", "--", reportName)
	if out, err := cmd2.CombinedOutput(); err == nil {
		commits := strings.Fields(string(out))
		for _, c := range commits {
			cmd3 := exec.Command("git", "-C", repoDir, "show", c+":"+reportName)
			if out3, err3 := cmd3.CombinedOutput(); err3 == nil && len(out3) > 0 {
				content := string(out3)
				// 内容验证: 报告必须含任务 ID 短码（唯一——防共享旧报告误显示）
				short := taskID
				if len(taskID) > 10 {
					short = taskID[len(taskID)-10:] // 任务 ID 后 10 位（唯一）
				}
				if strings.Contains(content, short) {
					return content
				}
			}
		}
	}
	return ""
}

// parseTaskTrace 解析任务跟踪（v2.5.5 虫族UI: /tmp/zerg-ca-logs/<任务ID>/events.jsonl → 轮次）
func parseTaskTrace(taskID string) map[string]interface{} {
	// 找任务日志目录（taskID 是纳秒时间戳——日志目录是日期格式——模糊匹配）
	logDir := findTaskLogDir(taskID)
	if logDir == "" {
		return map[string]interface{}{"rounds": []interface{}{}, "note": "无跟踪数据（日志未找到）"}
	}
	eventsPath := filepath.Join(logDir, "events.jsonl")
	data, err := os.ReadFile(eventsPath)
	if err != nil {
		return map[string]interface{}{"rounds": []interface{}{}, "note": "日志读取失败: " + err.Error()}
	}
	// 解析 events.jsonl（每行 JSON——轮次/模型/工具）
	rounds := []map[string]interface{}{}
	var curRound map[string]interface{}
	var curRoundStart string // 轮次开始时间（算耗时——用 loop_start 首轮/上轮 end 后续——2026-08-21 修复）
	var totalTokens int64
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var ev map[string]interface{}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			continue
		}
		action, _ := ev["Action"].(string)
		evType, _ := ev["Type"].(string)
		if action == "loop_start" {
			// 整个循环开始——第一轮的开始时间
			curRoundStart, _ = ev["Timestamp"].(string)
		}
		if action == "loop_iteration_end" {
			// 轮次结束——收集（带耗时）
			if curRound != nil {
				rounds = append(rounds, curRound)
			}
			curRound = map[string]interface{}{
				"round": len(rounds),
				"tools": []map[string]interface{}{},
			}
			// 每轮耗时（轮开始→轮结束——Timestamp RFC3339）
			if endTime, ok := ev["Timestamp"].(string); ok && curRoundStart != "" {
				curRound["duration"] = roundDuration(curRoundStart, endTime)
			}
			// 下一轮开始 = 本轮结束（轮间连续——2026-08-21 修复: 之前 model_call_ok 同毫秒不准）
			if endTime, ok := ev["Timestamp"].(string); ok {
				curRoundStart = endTime
			}
		}
		if curRound == nil {
			curRound = map[string]interface{}{"round": 0, "tools": []map[string]interface{}{}}
		}
		if evType == "model_call" && action == "model_call_ok" {
			prompt, _ := ev["Prompt"].(string)
			curRound["model"] = map[string]interface{}{
				"tokens": len(prompt) / 4, // 近似（真实 token 在 Args）
				"time":   ev["Timestamp"],
			}
			// v2.5.5 修复（2026-08-21 Mr2109发现）: events.jsonl 无 loop_iteration_start——用 model_call_ok 时间做轮开始
			// 每轮第一次模型调用 = 轮开始（后续 model_call 不覆盖——只记录首次）
			if curRoundStart == "" {
				if t, ok := ev["Timestamp"].(string); ok {
					curRoundStart = t
				}
			}
		}
		if evType == "tool_call" {
			toolName, _ := ev["ToolName"].(string)
			args, _ := ev["Args"].(map[string]interface{})
			tools, _ := curRound["tools"].([]map[string]interface{})
			curRound["tools"] = append(tools, map[string]interface{}{
				"name": toolName,
				"args": args,
			})
		}
	}
	if curRound != nil {
		rounds = append(rounds, curRound)
	}
	return map[string]interface{}{
		"rounds":       rounds,
		"total_tokens": totalTokens,
		"log_dir":      logDir,
	}
}

// roundDuration 计算轮次耗时（RFC3339 时间差——人性化）
func roundDuration(start, end string) string {
	parse := func(s string) (time.Time, bool) {
		// 尝试 RFC3339（含毫秒/纳秒）
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
			if t, err := time.Parse(layout, s); err == nil {
				return t, true
			}
		}
		return time.Time{}, false
	}
	st, ok1 := parse(start)
	et, ok2 := parse(end)
	if !ok1 || !ok2 {
		return ""
	}
	d := et.Sub(st)
	if d < 0 {
		return ""
	}
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	if d < time.Minute {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	return fmt.Sprintf("%.1fm", d.Minutes())
}

// findTaskLogDir 找任务日志目录（优先 audit.jsonl 精确匹配——回退模糊）
// v2.5.5 修复（2026-08-21 Mr2109发现——每轮时间不对）: 之前 strings.Contains(taskID, e.Name()) 永不匹配
// → 总是返回最新目录（错误日志——duration 算不出）——改读 audit.jsonl 精确关联
func findTaskLogDir(taskID string) string {
	base := statepath.CAEventLogRoot()
	entries, err := os.ReadDir(base)
	if err != nil {
		return ""
	}
	// 1. 精确匹配: 日志目录 audit.jsonl 含 task_id（CA 启动时写审计——ZERG_TASK_DIR 路径）
	// 2026-08-21 修复: 任务可能重跑多次（多日志目录）——返回最新匹配（不是第一个）
	// 且排除复查任务日志（audit task_id 是 review- 前缀——误匹配执行任务）
	best := ""
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		auditPath := filepath.Join(base, e.Name(), "audit.jsonl")
		if content, err := os.ReadFile(auditPath); err == nil {
			auditStr := string(content)
			// 2026-08-21 修复: 执行任务查询排除复查日志（audit 里 task_id 是 review-task-...）
			if !strings.Contains(taskID, "review") && strings.Contains(auditStr, "review-task-") {
				continue
			}
			if strings.Contains(auditStr, taskID) ||
				strings.Contains(auditStr, strings.TrimPrefix(taskID, "task-")) {
				best = filepath.Join(base, e.Name()) // 覆盖——最后匹配=最新
			}
		}
	}
	if best != "" {
		return best
	}
	// 2. 任务 ID 纳秒 → 时间戳 → 匹配目录名（2026-08-21 修复——旧格式无 audit 时）
	// 任务 ID 如 task-1787243319269431000——纳秒 → 目录名 2026-08-21T01-10-39
	if idx := strings.LastIndex(taskID, "-"); idx >= 0 {
		if ns, err := strconv.ParseInt(taskID[idx+1:], 10, 64); err == nil {
			t := time.Unix(0, ns).Local() // 本地时区（目录名是本地时间——2026-08-21 修复）
			// 目录名格式 2026-08-21T01-10-39（±2 分钟容差）
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				if dirTime, err := time.Parse("2006-01-02T15-04-05", e.Name()); err == nil {
					diff := dirTime.Sub(t)
					if diff > -2*time.Minute && diff < 2*time.Minute {
						return filepath.Join(base, e.Name())
					}
				}
			}
		}
	}
	// 3. 无匹配——返回最新目录（当前任务——兜底）
	if len(entries) > 0 {
		return filepath.Join(base, entries[len(entries)-1].Name())
	}
	return ""
}

// GitStatusHandler 仓库 git 总览（v2.5.5 虫族UI: 分支/worktree/未merge任务分支）
// GET /api/git/status
func (h *Handlers) GitStatusHandler(w http.ResponseWriter, r *http.Request) {
	repoDir := r.URL.Query().Get("repo")
	if repoDir == "" {
		repoDir = statepath.WorkspaceRoot()
	}
	// git branch --list（全分支）
	branchOut, _ := exec.Command("git", "-C", repoDir, "branch", "--list").Output()
	branches := []string{}
	for _, l := range strings.Split(string(branchOut), "\n") {
		l = strings.TrimSpace(strings.TrimPrefix(l, "*"))
		if l != "" {
			branches = append(branches, l)
		}
	}
	// git worktree list（worktree 状态）
	wtOut, _ := exec.Command("git", "-C", repoDir, "worktree", "list").Output()
	worktrees := []map[string]string{}
	for _, l := range strings.Split(string(wtOut), "\n") {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		parts := strings.Fields(l)
		if len(parts) >= 2 {
			worktrees = append(worktrees, map[string]string{
				"path":   parts[0],
				"branch": strings.Trim(strings.TrimPrefix(parts[1], "["), "]"),
			})
		}
	}
	// 未 merge 任务分支（task-* 不在 main）
	unmerged := []string{}
	for _, b := range branches {
		if strings.HasPrefix(b, "task-") {
			mergedOut, _ := exec.Command("git", "-C", repoDir, "branch", "--merged", "main", "--list", b).Output()
			if strings.TrimSpace(string(mergedOut)) == "" {
				unmerged = append(unmerged, b)
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"repo":      repoDir,
		"branches":  branches,
		"worktrees": worktrees,
		"unmerged":  unmerged,
	})
}

// TaskGitHandler 任务 git 详情（v2.5.5 虫族UI: 分支/commit 历史/diff 统计）
// GET /api/tasks/{id}/git
func (h *Handlers) TaskGitHandler(w http.ResponseWriter, r *http.Request) {
	taskID := chi.URLParam(r, "id")
	// 任务 worktree 路径（zerg-wt/task-<id>）
	wtDir := filepath.Join(statepath.WorkspaceRoot(), "zerg-wt", "task-"+sanitizeID(taskID))
	if _, err := os.Stat(wtDir); err != nil {
		writeErrorCode(w, http.StatusNotFound, "WORKTREE_NOT_FOUND", "任务 worktree 不存在: "+taskID)
		return
	}
	// git log（最近 20 commit）
	logOut, _ := exec.Command("git", "-C", wtDir, "log", "--oneline", "-20").Output()
	commits := []string{}
	for _, l := range strings.Split(string(logOut), "\n") {
		if strings.TrimSpace(l) != "" {
			commits = append(commits, strings.TrimSpace(l))
		}
	}
	// git diff --stat（未提交改动）
	statOut, _ := exec.Command("git", "-C", wtDir, "-c", "core.quotepath=false", "diff", "--stat").Output()
	// git status --short
	statusOut, _ := exec.Command("git", "-C", wtDir, "-c", "core.quotepath=false", "status", "--short").Output()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"task_id":   taskID,
		"worktree":  wtDir,
		"commits":   commits,
		"diff_stat": strings.TrimSpace(string(statOut)),
		"status":    strings.TrimSpace(string(statusOut)),
	})
}

// TaskDiffHandler 任务 diff 内容（v2.5.5 虫族UI: 查看变更）
// GET /api/tasks/{id}/diff
func (h *Handlers) TaskDiffHandler(w http.ResponseWriter, r *http.Request) {
	taskID := chi.URLParam(r, "id")
	wtDir := filepath.Join(statepath.WorkspaceRoot(), "zerg-wt", "task-"+sanitizeID(taskID))
	if _, err := os.Stat(wtDir); err != nil {
		writeErrorCode(w, http.StatusNotFound, "WORKTREE_NOT_FOUND", "任务 worktree 不存在: "+taskID)
		return
	}
	diffOut, err := exec.Command("git", "-C", wtDir, "-c", "core.quotepath=false", "diff").Output()
	if err != nil {
		writeErrorCode(w, http.StatusInternalServerError, "GIT_DIFF_FAILED", "git diff 失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"task_id": taskID,
		"diff":    string(diffOut),
	})
}

// ResourcesHandler 资源库（v2.5.5 虫族UI: 模型/工具/skill/MCP 清单）
// GET /api/resources/{type}（models|tools|skills|mcp）
func (h *Handlers) ResourcesHandler(w http.ResponseWriter, r *http.Request) {
	resType := chi.URLParam(r, "type")
	switch resType {
	case "models":
		// 模型清单（从 fleet/models API 聚合）
		models := h.aggregateModels()
		// v2.5.5 资源信任度（2026-08-21 Mr2109）: 模型状态（new/official 机器码 · 波F）
		for _, m := range models {
			if name, ok := m["name"].(string); ok {
				m["trust"] = resourceTrust.GetResourceStatus("models", name)
			}
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"type": "models", "items": models})
	case "tools":
		// 工具库——CA 层（agent.DefaultTools）+ 对话层（chat deferred 138）合并
		items := []map[string]interface{}{}
		seen := map[string]bool{}
		// P4-49 统一计数（agent.ToolUses——对话+CA 同一计数器）
		// 2026-09-23 波F（§九）：这里发的也是 **ASCII 机器码**（new/official），中文只在 UI 显示层。
		trustOf := func(name string) string {
			u := agent.ToolUses(name)
			if u >= 100 {
				return TrustOfficial
			}
			if u > 0 {
				return TrustNew
			}
			return TrustNew
		}
		// 2026-09-06 事件流: 当日事件按工具聚合(账本雏形——时间维度)
		evAgg := map[string]int{}
		for _, ev := range agent.ToolEventsToday() {
			evAgg[ev.Tool]++
		}
		for _, td := range agent.AllTools() {
			seen[td.Function.Name] = true
			items = append(items, map[string]interface{}{
				"name":       td.Function.Name,
				"scope":      "CA",
				"version":    agent.ToolVersion(td.Function.Name), // P4-49 工具版本（进化可追溯）
				"trust":      trustOf(td.Function.Name),
				"uses":       agent.ToolUses(td.Function.Name),
				"today_uses": evAgg[td.Function.Name], // 当日调用数(事件流源)
				"faults":     0,
				"since":      resourceTrust.GetResourceSince("tools", td.Function.Name),
				"desc":       firstLine(td.Function.Description), // 简介（一句话——Mr2109 2026-08-21）
			})
		}
		// P4-48 对话 deferred 工具（chat 层 138——ChatExtraToolDefs）
		for name, def := range chat.ChatExtraToolDefs() {
			if seen[name] {
				continue
			}
			seen[name] = true
			desc := ""
			if fn, ok := def["function"].(map[string]interface{}); ok {
				if d, ok2 := fn["description"].(string); ok2 {
					desc = firstLine(d)
				}
			}
			items = append(items, map[string]interface{}{
				"name":       name,
				"scope":      "对话",
				"version":    agent.ToolVersion(name), // P4-49 工具版本（进化可追溯）
				"trust":      trustOf(name),
				"uses":       agent.ToolUses(name),
				"today_uses": evAgg[name], // 2026-09-06 当日调用数（事件流源）
				"faults":     0,
				"since":      resourceTrust.GetResourceSince("tools", name),
				"desc":       desc,
			})
		}
		// 2026-09-11 一致性审计：补对话 L0 常驻工具
		// 原先只并「CA 工具 + 对话 deferred」→ doc_search / kb_search 这类
		// 「只在提示词 L0 定义表里」的工具在资源库（UI 资源库/版本/履历）里永远查不到。
		for _, d := range chat.HermesToolDefs() {
			if seen[d.Name] {
				continue
			}
			seen[d.Name] = true
			items = append(items, map[string]interface{}{
				"name":       d.Name,
				"scope":      "对话L0",
				"version":    agent.ToolVersion(d.Name),
				"trust":      trustOf(d.Name),
				"uses":       agent.ToolUses(d.Name),
				"today_uses": evAgg[d.Name],
				"faults":     0,
				"since":      resourceTrust.GetResourceSince("tools", d.Name),
				"desc":       firstLine(d.Desc),
			})
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"type": "tools", "items": items})
	case "skills":
		// 技能库 = **CA 实际能加载的那一个目录**（口径唯一）：与 cmd/zerg-agent 共用
		// statepath.SkillsDir()。原先这里另列了 skills/、agent/skills、~/.hermes/skills 等，
		// 结果是「列出来的加载不到、能加载的看不见」——资源库成了不可信的验收面。
		items := []map[string]interface{}{}
		skillDirs := []string{}
		if d := statepath.SkillsDir(); d != "" {
			skillDirs = append(skillDirs, d)
		}
		seen := map[string]bool{}
		for _, dir := range skillDirs {
			entries, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			for _, e := range entries {
				name := e.Name()
				if seen[name] {
					continue
				}
				if e.IsDir() {
					// skill 目录（含 SKILL.md）才算技能——松散 .md 不列（CA 加载器只认目录）
					skillPath := filepath.Join(dir, name, "SKILL.md")
					if _, err := os.Stat(skillPath); err == nil {
						item := map[string]interface{}{
							"name":   name,
							"trust":  resourceTrust.GetResourceStatus("skills", name),
							"uses":   resourceTrust.GetResourceUses("skills", name),
							"faults": resourceTrust.GetResourceFaults("skills", name),
							"since":  resourceTrust.GetResourceSince("skills", name),
						}
						// GAP-20261005-27 乙案：desc 有真源（SKILL.md frontmatter 的
						// `description:`，口径同 core/internal/agent/skill_manager.go 的
						// parseFrontmatter）⇒ **有且非空才发这一键**；无真源（无 frontmatter /
						// 无该行 / 空值）⇒ **缺键**（让 UI 自己留空，✗ 不发占位）。
						// version：核心仓对技能无版本概念（SKILL.md 只解析 name/description）
						// ⇒ ✗ 一律不补（✗ 禁伪造 v1.0.0 类）。
						if desc := skillDescription(skillPath); desc != "" {
							item["desc"] = desc
						}
						items = append(items, item)
						seen[name] = true
					}
				}
			}
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"type": "skills", "items": items})
	case "mcp":
		// MCP 库——扫描 MCP 配置（~/.hermes/mcp-servers + 项目 mcp/）
		items := []map[string]interface{}{}
		home, _ := os.UserHomeDir()
		mcpDirs := []string{filepath.Join(home, ".hermes", "mcp-servers"), "mcp", filepath.Join(statepath.TaskRoot(), "mcp")}
		seen := map[string]bool{}
		for _, dir := range mcpDirs {
			entries, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			for _, e := range entries {
				name := e.Name()
				if seen[name] {
					continue
				}
				items = append(items, map[string]interface{}{
					"name":   name,
					"trust":  resourceTrust.GetResourceStatus("mcp", name),
					"uses":   resourceTrust.GetResourceUses("mcp", name),
					"faults": resourceTrust.GetResourceFaults("mcp", name),
					"since":  resourceTrust.GetResourceSince("mcp", name),
				})
				seen[name] = true
			}
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"type": "mcp", "items": items})
	default:
		writeErrorCode(w, http.StatusBadRequest, "UNKNOWN_RESOURCE_TYPE", "未知资源类型: "+resType)
	}
}

// aggregateModels 聚合模型清单（从 store 模型注册表——模型名/状态）
func (h *Handlers) aggregateModels() []map[string]interface{} {
	models := []map[string]interface{}{}
	if h.Store == nil {
		return models
	}
	// store 模型注册表（GetAllModels——各机器模型名）
	all := h.Store.GetAllModels()
	// v2.5.5 模型按设备分类（Mr2109 2026-08-20）: 从 fleet 配置读模型所在设备
	machineOf := h.modelMachineMap()
	for _, name := range all {
		machine := "unknown"
		if m, ok := machineOf[name]; ok {
			machine = m
		}
		models = append(models, map[string]interface{}{
			"name":        name,
			"status":      "available",
			"machine":     machine,
			"description": h.modelDescription(name),
		})
	}
	return models
}

// modelDescription 模型简介（从 fleet 配置读描述——没有则基本信息）
func (h *Handlers) modelDescription(name string) string {
	if h.Config == nil {
		return ""
	}
	if candidates, ok := h.Config.Models[name]; ok && len(candidates) > 0 {
		c := candidates[0]
		// 从候选描述/参数拼简介
		desc := c.Description
		if desc == "" {
			desc = fmt.Sprintf("%s model (%s device — %.0f GB — context %d)", name, c.Host, c.MemGb, c.CtxWindow)
		}
		return desc
	}
	return name + " 模型（设备未配置）"
}

// modelMachineMap 模型 → 设备映射（从 fleet 配置读——模型候选机器）
func (h *Handlers) modelMachineMap() map[string]string {
	m := map[string]string{}
	if h.Config == nil {
		return m
	}
	for name, candidates := range h.Config.Models {
		if len(candidates) > 0 {
			m[name] = candidates[0].Host // 第一个候选的设备
		}
	}
	return m
}

// TaskRetryHandler 重跑任务（failed→queued——右键功能——2026-08-21 Mr2109）
// POST /api/tasks/{id}/retry
func (h *Handlers) TaskRetryHandler(w http.ResponseWriter, r *http.Request) {
	taskID := chi.URLParam(r, "id")
	if h.Scheduler == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "SCHEDULER_NOT_STARTED", "总调度器未启动")
		return
	}
	if err := h.Scheduler.RetryTask(taskID); err != nil {
		writeErrorCode(w, http.StatusBadRequest, "TASK_RETRY_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "task_id": taskID, "status": "queued"})
}

// TaskReopenHandler —— done 改判回 queued（GAP-20261118-04 的唯一出口）
// POST /api/tasks/{id}/reopen?why=<一句>
//
// 为什么单开：done 是吸收态（IsTerminal），retry/cancel 都不覆盖它；
// 而「结论被人推翻」是真实需求（实测要改一条已 done 的机器归属）。改判必须带 why（人签语义）。
func (h *Handlers) TaskReopenHandler(w http.ResponseWriter, r *http.Request) {
	taskID := chi.URLParam(r, "id")
	why := strings.TrimSpace(r.URL.Query().Get("why"))
	if why == "" {
		writeErrorCode(w, http.StatusBadRequest, "REOPEN_WHY_REQUIRED", "改判必须给 why=<理由>（人签语义：谁推翻、凭什么）")
		return
	}
	if h.Scheduler == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "SCHEDULER_NOT_STARTED", "总调度器未启动")
		return
	}
	if err := h.Scheduler.ReopenTask(taskID, why); err != nil {
		writeErrorCode(w, http.StatusBadRequest, "TASK_REOPEN_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "task_id": taskID, "status": StatusQueued, "why": why})
}

// TaskReviewHandler 人工裁定（manual_review 的唯一出口 · 缺口 建议池）
// POST /api/tasks/{id}/review?decision=accept|reject&note=<一句>
//
// 为什么必须有：manual_review 是死状态 —— done 拒（前态白名单不含）、cancel 拒、retry 拒
// ⇒ 人审完没地方落账，任务永远堆着。
func (h *Handlers) TaskReviewHandler(w http.ResponseWriter, r *http.Request) {
	taskID := chi.URLParam(r, "id")
	decision := r.URL.Query().Get("decision")
	note := r.URL.Query().Get("note")
	if h.Scheduler == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "SCHEDULER_NOT_STARTED", "总调度器未启动")
		return
	}
	outcome, err := h.Scheduler.ReviewTask(taskID, decision, note)
	if err != nil {
		writeErrorCode(w, http.StatusBadRequest, "TASK_REVIEW_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "task_id": taskID, "outcome": outcome})
}

// TaskCancelHandler 撤下任务（queued/paused→cancelled——任务退场正门——2026-10-03 Mr2109）
// POST /api/tasks/{id}/cancel?reason=<闭集>&note=<一句>
func (h *Handlers) TaskCancelHandler(w http.ResponseWriter, r *http.Request) {
	taskID := chi.URLParam(r, "id")
	reason := r.URL.Query().Get("reason")
	note := r.URL.Query().Get("note")
	if h.Scheduler == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "SCHEDULER_NOT_STARTED", "总调度器未启动")
		return
	}
	outcome, err := h.Scheduler.CancelTask(taskID, reason, note)
	if err != nil {
		writeErrorCode(w, http.StatusBadRequest, "TASK_CANCEL_FAILED", err.Error())
		return
	}
	// ★ 结局走成功体 JSON 字段（设计 §11.2 幂等三成因）——三种结局**都 200**，靠 outcome 区分:
	//   cancelled（真撤: queued/paused→cancelled）/ already_cancelled（关已关的·幂等重放 no-op）
	//   / already_terminal（已 done/failed: 只打标、status 一字未变）。
	// ★ 退码（HTTP 状态）只答「命令能否执行」——状态差异一律走本字段，故不再写死的 status:"cancelled"
	//   （旧写法对「已取消重放」「终态打标」两种结局都谎报 cancelled）。
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "task_id": taskID, "outcome": outcome})
}

// TaskPriorityHandler 改任务优先级（2026-11-21）
// POST /api/tasks/{id}/priority?set=NN
func (h *Handlers) TaskPriorityHandler(w http.ResponseWriter, r *http.Request) {
	taskID := chi.URLParam(r, "id")
	raw := strings.TrimSpace(r.URL.Query().Get("set"))
	if raw == "" {
		writeErrorCode(w, http.StatusBadRequest, "MISSING_SET", "缺少 set 参数（0–100 的整数）")
		return
	}
	p, err := strconv.Atoi(raw)
	if err != nil {
		writeErrorCode(w, http.StatusBadRequest, "BAD_SET", "set 不是整数："+raw)
		return
	}
	if h.Scheduler == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "SCHEDULER_NOT_STARTED", "总调度器未启动")
		return
	}
	if err := h.Scheduler.SetPriority(taskID, p); err != nil {
		writeErrorCode(w, http.StatusBadRequest, "TASK_PRIORITY_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "task_id": taskID, "priority": p})
}

// TaskMoveHandler 重排任务（置顶/置底/上移/下移——右键功能——2026-08-21 Mr2109）
// POST /api/tasks/{id}/move?action=top|bottom|up|down
func (h *Handlers) TaskMoveHandler(w http.ResponseWriter, r *http.Request) {
	taskID := chi.URLParam(r, "id")
	action := r.URL.Query().Get("action")
	if action == "" {
		writeErrorCode(w, http.StatusBadRequest, "MISSING_ACTION", "缺少 action 参数（top/bottom/up/down）")
		return
	}
	if h.Scheduler == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "SCHEDULER_NOT_STARTED", "总调度器未启动")
		return
	}
	if err := h.Scheduler.MoveTask(taskID, action); err != nil {
		writeErrorCode(w, http.StatusBadRequest, "TASK_MOVE_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "task_id": taskID, "action": action})
}

// TaskStepMutateHandler POST /api/tasks/{id}/step?action=add|check|edit&n=&do=&check=
// —— 步的结构变更走控制面（真相在主控内存，写经过它才不会下次落盘被覆盖）。
func (h *Handlers) TaskStepMutateHandler(w http.ResponseWriter, r *http.Request) {
	taskID := chi.URLParam(r, "id")
	action := strings.TrimSpace(r.URL.Query().Get("action"))
	if action != "add" && action != "check" && action != "edit" && action != "done" {
		writeErrorCode(w, http.StatusBadRequest, "BAD_ACTION", "action 只收 add|check|edit|done")
		return
	}
	if h.Scheduler == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "SCHEDULER_NOT_STARTED", "总调度器未启动")
		return
	}
	n := 0
	if v := strings.TrimSpace(r.URL.Query().Get("n")); v != "" {
		parsed, err := strconv.Atoi(v)
		if err != nil || parsed < 1 {
			writeErrorCode(w, http.StatusBadRequest, "BAD_N", "n 要正整数步号")
			return
		}
		n = parsed
	}
	st, err := h.Scheduler.MutateTaskStep(taskID, action,
		n, r.URL.Query().Get("do"), r.URL.Query().Get("check"), r.URL.Query().Get("evidence"))
	if err != nil {
		writeErrorCode(w, http.StatusBadRequest, "TASK_STEP_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok": true, "task_id": taskID, "action": action,
		"n": st.N, "do": st.Do, "check": st.Check,
	})
}

// TaskAcceptanceHandler POST /api/tasks/{id}/acceptance?index=N&cmd=...
// —— 改任务的一条验收判据（★ 2026-12-15 治本 #3；走控制面，带预检）。
func (h *Handlers) TaskAcceptanceHandler(w http.ResponseWriter, r *http.Request) {
	taskID := chi.URLParam(r, "id")
	rawIdx := strings.TrimSpace(r.URL.Query().Get("index"))
	if rawIdx == "" {
		writeErrorCode(w, http.StatusBadRequest, "MISSING_INDEX", "缺少 index 参数（0 起；=现有条数为追加）")
		return
	}
	idx, err := strconv.Atoi(rawIdx)
	if err != nil || idx < 0 {
		writeErrorCode(w, http.StatusBadRequest, "BAD_INDEX", "index 要非负整数："+rawIdx)
		return
	}
	cmd := r.URL.Query().Get("cmd")
	if strings.TrimSpace(cmd) == "" {
		writeErrorCode(w, http.StatusBadRequest, "MISSING_CMD", "缺少 cmd 参数")
		return
	}
	if h.Scheduler == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "SCHEDULER_NOT_STARTED", "总调度器未启动")
		return
	}
	got, err := h.Scheduler.SetTaskAcceptance(taskID, idx, cmd)
	if err != nil {
		writeErrorCode(w, http.StatusBadRequest, "TASK_ACCEPTANCE_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "task_id": taskID, "index": idx, "cmd": got})
}

// TaskResetHandler POST /api/tasks/{id}/reset[?keep_structure=1] —— 完全重新跑（初始化后回队）。
func (h *Handlers) TaskResetHandler(w http.ResponseWriter, r *http.Request) {
	taskID := chi.URLParam(r, "id")
	if h.Scheduler == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "SCHEDULER_NOT_STARTED", "总调度器未启动")
		return
	}
	keep := r.URL.Query().Get("keep_structure") == "1"
	keepProg := r.URL.Query().Get("keep_progress") == "1"
	if err := h.Scheduler.ResetTask(taskID, keep, keepProg); err != nil {
		writeErrorCode(w, http.StatusBadRequest, "TASK_RESET_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "task_id": taskID, "status": "queued", "keep_structure": keep, "keep_progress": keepProg})
}

// TaskPauseHandler 暂停/继续任务（右键功能——2026-08-21 Mr2109）
// POST /api/tasks/{id}/pause?pause=true|false
func (h *Handlers) TaskPauseHandler(w http.ResponseWriter, r *http.Request) {
	taskID := chi.URLParam(r, "id")
	pause := r.URL.Query().Get("pause") != "false" // 默认 true（暂停）
	if h.Scheduler == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "SCHEDULER_NOT_STARTED", "总调度器未启动")
		return
	}
	if err := h.Scheduler.PauseTask(taskID, pause); err != nil {
		writeErrorCode(w, http.StatusBadRequest, "TASK_PAUSE_FAILED", err.Error())
		return
	}
	status := "paused"
	if !pause {
		status = "queued"
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "task_id": taskID, "status": status})
}

// TaskDeleteHandler 删除排队任务（右键功能——2026-08-21 Mr2109）
// DELETE /api/tasks/{id}
func (h *Handlers) TaskDeleteHandler(w http.ResponseWriter, r *http.Request) {
	taskID := chi.URLParam(r, "id")
	if h.Scheduler == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "SCHEDULER_NOT_STARTED", "总调度器未启动")
		return
	}
	if err := h.Scheduler.DeleteTask(taskID); err != nil {
		writeErrorCode(w, http.StatusBadRequest, "TASK_DELETE_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "task_id": taskID, "deleted": true})
}

// firstLine 取首行（简介——一句话——2026-08-21 Mr2109）
func firstLine(s string) string {
	if i := strings.IndexAny(s, "\n."); i >= 0 {
		s = s[:i]
	}
	if len(s) > 60 {
		s = s[:60] + "…"
	}
	return s
}

// skillDescription 取技能 SKILL.md 的 frontmatter `description`（GAP-20261005-27 乙案的真源）。
//
// 解析口径与 core/internal/agent/skill_manager.go 的 parseFrontmatter **同源一致**
// （同一真源：`---\n` 起的 frontmatter、`description:` 行）；本处只取 description 一项
// （name 由目录名给）。**无 SKILL.md / 无 frontmatter / 无该行 / 值为空 ⇒ 返回 ""**
// ——调用方据此**不发 `desc` 键**（✗ 不造占位，让消费方自己留空）。
func skillDescription(skillPath string) string {
	data, err := os.ReadFile(skillPath)
	if err != nil {
		return ""
	}
	content := string(data)
	if !strings.HasPrefix(content, "---\n") {
		return ""
	}
	end := strings.Index(content, "\n---\n")
	if end == -1 {
		return ""
	}
	for _, line := range strings.Split(content[4:end], "\n") {
		if strings.HasPrefix(line, "description:") {
			return strings.TrimSpace(strings.TrimPrefix(line, "description:"))
		}
	}
	return ""
}

// LogsHandler2 日志 API（v2.5.5 虫族UI: 主控/任务/机器日志）
// GET /api/logs（主控日志 tail）+ GET /api/logs/task/{id} + GET /api/logs/agent/{machine}
// 2026-12-07（GAP-20261207-05）：裸 /api/logs 已在 main.go:523 注册到本 handler；
// kind 缺省（URLParam 无 "kind"）⇒ 走下方 kind == "" 分支 = "main"（主控日志 tail）。
func (h *Handlers) LogsHandler2(w http.ResponseWriter, r *http.Request) {
	kind := chi.URLParam(r, "kind")
	if kind == "" {
		kind = "main"
	}
	limit := 200
	if l := r.URL.Query().Get("limit"); l != "" {
		fmt.Sscanf(l, "%d", &limit)
	}
	switch kind {
	case "main":
		// 主控日志（/tmp/zerg-core.log tail）
		lines, _ := tailFile(filepath.Join(statepath.RuntimeLogDir(), "zerg-core.log"), limit)
		writeJSON(w, http.StatusOK, map[string]interface{}{"lines": lines})
	case "task":
		// 任务日志（/tmp/zerg-ca-logs/<最新>/events.jsonl）
		taskID := chi.URLParam(r, "id")
		lines, _ := tailFile(filepath.Join(statepath.CAEventLogRoot(), taskID, "events.jsonl"), limit)
		writeJSON(w, http.StatusOK, map[string]interface{}{"lines": lines})
	default:
		writeJSON(w, http.StatusOK, map[string]interface{}{"lines": []string{}, "note": "未知日志源: " + kind})
	}
}

// DocsHandler 文件读取 API（v2.5.5 虫族UI 起；2026-09-13 C9 第 4 步收口为**通用**能力）
//
// 三条入口：
//
//	· 带 root/path 查询参数   → 参数化读取（白名单根 + 类型闸门，实现见 fileroots.go）
//	· URL 里带路径（/api/docs/<rel>）→ 读**缺省 docs 根**的那个文件（宿主文件浏览器在用，§4.5 兼容）
//	· 什么都不带（GET /api/docs）→ 缺省根（docs）的**通用列目录**（与 ?root=docs 同一份实现）
//
// 2026-09-13（C9 第 4 步「拆」）：文档**专属**的那套（只收 .md、排除 issues/thunderbolt 的递归
// 列目录 + 五个写端点）随文档界面整块迁进文档茧（`zerg-cocoon/文档` 自带 Go 服务）。
// 缺省列目录改走 `docsParameterized` ⇒ `listFileRoot`（docs 根本来就是同一套过滤口径），
// 输出与迁移前**逐字节一致**（fileroots_test 的黄金用例仍然钉着它）。
func (h *Handlers) DocsHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Has("root") || r.URL.Query().Has("path") {
		h.docsParameterized(w, r)
		return
	}
	// v2.5.6 多段路径: {path} 单段 → catch-all 用 "*"（00-总览/xxx.md）
	docPath := chi.URLParam(r, "path")
	if docPath == "" {
		docPath = chi.URLParam(r, "*")
	}
	// v2.5.6 URL 解码（reqwest 自动编码中文——后端必须解回原始路径）
	if unescaped, err := url.PathUnescape(docPath); err == nil {
		docPath = unescaped
	}
	if docPath == "" {
		// 不带路径 ⇒ 缺省根列目录（通用实现；缺省 root=docs，见 docsParameterized）
		h.docsParameterized(w, r)
		return
	}
	// 内容（防路径穿越）
	docsDir := docsRootPath()
	if strings.Contains(docPath, "..") {
		writeErrorCode(w, http.StatusBadRequest, "INVALID_PATH", "非法路径")
		return
	}
	content, err := os.ReadFile(filepath.Join(docsDir, docPath))
	if err != nil {
		writeErrorCode(w, http.StatusNotFound, "DOC_NOT_FOUND", "文档不存在: "+docPath)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"path": docPath, "content": string(content)})
}

// tailFile 读文件尾部 N 行（日志 tail）——已定义于 control.go（复用）

// HeartbeatHandler 处理 POST /api/fleet/heartbeat
// 接收子端心跳，更新集群状态。
func (h *Handlers) HeartbeatHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErrorCode(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "仅支持 POST 方法")
		return
	}

	// 协议闸：心跳信封必须带 `schema`；主版本不兼容 ⇒ 拒在入口（✗ 不按缺省值错解析）。
	body, ok := readProtocolEnvelope(w, r, "fleet/heartbeat")
	if !ok {
		return
	}
	var req store.HeartbeatRequest
	if !decodeEnvelopeBody(w, body, &req) {
		return
	}

	// 验证必填字段
	if req.Machine == "" {
		writeErrorCode(w, http.StatusBadRequest, "MISSING_MACHINE", "machine 字段不能为空")
		return
	}

	// 处理心跳
	resp := h.Store.ReceiveHeartbeat(req)

	// v2.5.10 接线: 心跳除了落库，还要喂链路判定（bridge 只判可达性——不碰任务态）。
	// 为什么在这里: 这是全仓**唯一**收心跳的入口；旁路再写一份判定就会与 bridge 漂成两套。
	if h.Bridge != nil {
		if ev, recovered := h.Bridge.Heartbeat(req.Machine); recovered {
			h.HeartbeatLogger.Info("链路恢复",
				"machine", ev.Machine,
				"silent", ev.Silent.String(),
				"offline_for", ev.OfflineFor.String(),
			)
		}
	}

	// v2.5.5 #9 补充5: 心跳 healthy → 自动清零该机器熔断计数（防残留熔断——健康恢复即解除）
	// 根因: 熔断计数只在"转发成功"清零——若健康恢复但无转发——熔断残留 → 路由一直拒绝
	if req.Healthy && h.Gateway != nil {
		h.Gateway.ClearFailures(req.Machine)
	}

	// 记录心跳日志（v2.3 B1: 分离到 /tmp/zerg-heartbeat.log，避免撑满主日志）
	// 打印心跳摘要（解引用指针，避免显示 0x 地址）
	modelName := "<nil>"
	if req.Model != nil {
		modelName = *req.Model
	}
	h.HeartbeatLogger.Info("心跳",
		"machine", req.Machine,
		"model", modelName,
		"state", req.BackendState,
		"healthy", req.Healthy,
		"code_version", req.CodeVersion,
		"code_sha", req.CodeSHA,
	)

	writeJSON(w, http.StatusOK, resp)
}

// statusMachineView 是 GET /api/fleet/status 里单台机器的**响应投影**（GAP-20260925-34 剩面①）。
//
// 为什么用投影而不是改 store 本体：快照是**共享指针**（同一台机被多个请求同时读），
// 且 store.FleetSnapshot.GpuPct 是既有契约字段 —— 改它 = 动 store 本体 + 心跳契约（禁）。
//
// 投影口径（Mr2109 拍板 · 候选 (A)+(ii)）：平台属性判在「知道平台」的那一层 —— 主控用配置
// fleet: 段的 os（h.Config.Fleet[机器].OS，由 scripts/gates/check-nodes-roster.py 逐字守护）
// 判 macOS；macOS（含 Apple Silicon node-b）上 gpu_pct 无意义（ioreg「Device Utilization %」
// 恒在且恒 0）⇒ 剔除该键（✗ 不假造 0）。node-a（ubuntu）一字不动 ⇒ 路由判据 GpuPct<90 零影响。
//
// GpuPct 覆盖内嵌快照的同名字段（encoding/json：浅层同名字段胜出）——指针 + omitempty ⇒
// macOS 上整键不出现，其余平台原样透出真值。
type statusMachineView struct {
	*store.FleetSnapshot
	GpuPct *float64 `json:"gpu_pct,omitempty"`
	// Stale —— 06-05（2026-12-07）：快照已过期（超过 machineStaleTTL 没收到心跳）。
	// 为什么必须有：快照是**最后一次心跳的覆盖值**，子端不发了也不会清零 ⇒
	// `active_requests` 会一直挂着旧值（实测假 ready 持续 66 分钟）。
	// 口径：只在过期时出 `true`；未过期整键不出现（✗ 默认 false 会把"没判"说成"不算过期"）。
	Stale bool `json:"stale,omitempty"`
	// NeverReported —— Q9（2026-12-07 · Mr2109 报「mini-node-1 没显示在设备列表」）：
	// 名册里有、但**一次心跳都没上报过**的机。为什么必须有：设备列表原先只投影「上报过的机」
	// ⇒ 任何一台掉线/没起来都表现为「从列表里消失」，看着像被删了（mini-node-1 实测：活得好好的，
	// 只是它到主控的本地网络被挡，45,121 次心跳失败后整行不见）。
	NeverReported bool `json:"never_reported,omitempty"`
	// Pulled —— Q9 第二批：本行读数来自**主控主动拉**（该机心跳推不上来，但主控能连它）。
	Pulled bool `json:"pulled,omitempty"`
	// Link 链路态（online/offline/unknown）—— bridge 判的，与子端自报的 `healthy` **正交**。
	// ★ 无 omitempty: 读数面不许静默少格；未接线/没见过心跳 ⇒ `unknown`（缺 ≠ 离线）。
	Link string `json:"link"`
	// 设备模型锁（设计-设备模型锁定-v0.5 §4.4）：无锁 ⇒ 整键不出现。
	LockedModel string `json:"locked_model,omitempty"`
	LockedUntil string `json:"locked_until,omitempty"`
	// token 速率（单 4）：近 60s 均值；无样本 ⇒ 0（键恒在，UI 好判空）。
	// 2026-12-07：拆两路 —— 输入(预填)/输出(生成)各有真值；旧键保留（输出口径）兼容老调用。
	TokensPerSec       float64 `json:"tokens_per_sec"`
	InputTokensPerSec  float64 `json:"input_tokens_per_sec"`
	OutputTokensPerSec float64 `json:"output_tokens_per_sec"`
	// OutputTokensPerSecMeasured —— 实测侧（按引擎 predicted_ms 反推）；无样本 ⇒ 省略整键。
	// GAP-20261207-10：与 OutputTokensPerSec 并列，用来暴露「引擎自报虚高」。
	OutputTokensPerSecMeasured float64 `json:"output_tokens_per_sec_measured,omitempty"`
	// ★ 2026-12-09（Mr2109 定「速率＋累计计数都要」）：进程启动以来的累计 token（单调）。
	// 键**无 omitempty**：无样本时为 0（缺 ≠ 0），面板据此区分「没有」与「真是 0」。
	InputTokensTotal  int64 `json:"input_tokens_total"`
	OutputTokensTotal int64 `json:"output_tokens_total"`
}

// chatTurnsOnMachine —— 主控侧「正在跑的对话轮」按机计数（会话记录的 machine 字段为准）。
// 无 ChatStore / 取不到会话 ⇒ 不计入（宁少不编）。
func (h *Handlers) chatTurnsOnMachine(machine string) int {
	if h == nil || h.ChatStore == nil || machine == "" {
		return 0
	}
	n := 0
	for _, sid := range ChatTurnSessions() {
		sess, err := h.ChatStore.GetSession(sid)
		if err != nil || sess == nil {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(sess.Machine), machine) {
			n++
		}
	}
	return n
}

// machineIsMacOS 按主控配置的平台事实判定某台机是否 macOS（GAP-20260925-34 剩面①）。
// ★ fail-open：配置缺该机器 / os 为空 ⇒ false（如实显原值，✗ 禁静默变 n/a）。
func (h *Handlers) machineIsMacOS(machine string) bool {
	if h == nil || h.Config == nil {
		return false
	}
	node, ok := h.Config.Fleet[machine]
	if !ok {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(node.OS), "macos")
}

// machineStaleTTL —— 06-05：机器快照的有效期。
//
// 取值依据（✗ 拍脑袋）：子端心跳缺省 **5s/次**（`agent/internal/heartbeat/heartbeat.go:105`），
// 这里取 **12 次未到 = 60s** ⇒ 偶发丢一两次心跳不会误判过期，而实测那起「假 ready 66 分钟」
// 在 1 分钟内就会被标 stale。
const machineStaleTTL = 60 * time.Second

// machineStale —— 该快照是否已过期（超过 machineStaleTTL 没收到心跳）。
func machineStale(snap *store.FleetSnapshot, now time.Time) bool {
	// 判据只有一份：store.SnapshotStale（StaleMachines 用的也是它）。
	return store.SnapshotStale(snap, machineStaleTTL, now)
}

// projectStatusMachines 把带版本裁决的快照副本翻成响应投影：macOS 机的 gpu_pct 整键不出现。
func (h *Handlers) projectStatusMachines(snaps map[string]*store.FleetSnapshot) map[string]*statusMachineView {
	out := make(map[string]*statusMachineView, len(snaps))
	lockTab, _ := modellock.Load(modellock.Path()) // 坏件 ⇒ 不出锁字段（读侧已告警）
	for name, snap := range snaps {
		if snap == nil {
			continue
		}
		v := &statusMachineView{FleetSnapshot: snap, Link: string(bridge.LinkUnknown)}
		// ★ 2026-12-09（Mr2109 报「对话派活时在飞恒 0」）：对话轮在主控里跑，不经过子端
		//   handleInferRequest ⇒ 子端自报的 active_requests 看不到它。这里把主控侧在飞轮按机聚合，
		//   与自报值**取 max**（不是相加：同一请求若两条路都记了也只算一个）。
		if n := h.chatTurnsOnMachine(name); n > 0 && n > v.ActiveRequests {
			v.ActiveRequests = n
		}
		// 06-05：过期快照标 stale（不改其读数 —— 读数面如实，只是打上"这是旧值"）。
		if machineStale(snap, time.Now()) {
			v.Stale = true
		}
		if h.Gateway != nil {
			v.TokensPerSec = h.Gateway.TokensPerSec(name)
			if mr, mok := h.Gateway.TokensPerSecMeasured(name); mok {
				v.OutputTokensPerSecMeasured = mr
			}
			// 累计计数（与速率并列；无样本时保持 0，键恒在）。
			if inT, outT, tOK := h.Gateway.TokenTotals(name); tOK {
				v.InputTokensTotal, v.OutputTokensTotal = inT, outT
			}
			if inR, outR, inOK, outOK := h.Gateway.TokensPerSecSplit(name); inOK || outOK {
				if inOK {
					v.InputTokensPerSec = inR
				}
				if outOK {
					v.OutputTokensPerSec = outR
					v.TokensPerSec = outR
				}
			}
		}
		if lockTab != nil {
			if lm, until, ok := modellock.Lookup(lockTab, name); ok {
				v.LockedModel = lm
				v.LockedUntil = until
			}
		}
		if h.Bridge != nil {
			v.Link = string(h.Bridge.State(name))
		}
		// ★ 2026-11-23（GAP-20261118-02 · 实测推翻旧拍板的前提）：
		//   旧口径「macOS ⇒ gpu_pct 整键剔除」建立在「ioreg Device Utilization % 恒 0」之上。
		//   实测（Mr2109 推理期间每 2s 采样）：71% → 53% → 95%，生成结束回 0 ⇒ 该键真实可用。
		//   改为**只按数据判**：有读数（≥0）就照实透出；读不到（<0，子端报 -1）才不出键（CLI 示 n/a）。
		//   平台属性不再参与 —— ✗ 不假造 0，也不再一律藏掉真值。
		if gp := snap.GpuPct; gp >= 0 {
			v.GpuPct = &gp
		}
		out[name] = v
	}
	// ★ Q9（2026-12-07 · Mr2109 报「mini-node-1 没显示在设备列表」）：名册 ∪ 心跳 ——
	//   名册里有、但**一次心跳都没来**的机也要出现（标 never_reported + stale），✗ 整行消失。
	//   口径：只补名册里有的机（✗ 凭空造机）；读数一律留空（✗ 编 0 冒充「空闲」）。
	//   现场：mini-node-1 活得好好的（/status 200、8 个模型 ready），但它到主控的本地网络被挡，
	//   45,121 次心跳失败 ⇒ 原先整行不见，看着像被删了。
	if h.Config != nil {
		for name := range h.Config.Fleet {
			if name == "" {
				continue
			}
			if _, ok := out[name]; ok {
				continue
			}
			// 先试「拉」：心跳推不上来的机，主控多半能连（mini-node-1 现场：主控→mini-node-1:8101 通，
			// 反向心跳恒 EHOSTUNREACH）⇒ 拉到就出真实读数，拉不到才退 never_reported。
			if h.DisableFleetPull {
				out[name] = &statusMachineView{FleetSnapshot: &store.FleetSnapshot{Machine: name}, Link: string(bridge.LinkUnknown), Stale: true, NeverReported: true}
				continue
			}
			if snap := h.pullStationStatus(name, h.Config.Fleet[name]); snap != nil {
				out[name] = &statusMachineView{
					FleetSnapshot: snap,
					Link:          string(bridge.LinkUnknown),
					Stale:         true, // 没有心跳 ⇒ 读数虽新也不能当"实时"
					Pulled:        true,
				}
				continue
			}
			out[name] = &statusMachineView{
				FleetSnapshot: &store.FleetSnapshot{Machine: name},
				Link:          string(bridge.LinkUnknown),
				Stale:         true,
				NeverReported: true,
			}
		}
	}
	return out
}

// StatusHandler 处理 GET /api/fleet/status
// 返回集群当前状态概览。
func (h *Handlers) StatusHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErrorCode(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "仅支持 GET 方法")
		return
	}

	snapshots := h.Store.GetAllSnapshots()
	models := h.Store.GetAllModels()

	// 构建状态响应
	// 健康/不健康计数：**唯一实现处** = CountFleetHealth（fleet_health.go，§二十一 已红第 1 条 T-23）——
	// 混版（本机 code_version ≠ 主控版本号）一律计不健康：设计稿「混版必须被判为不健康」+
	// 「混版不许当健康」。旧字段 `healthy`（子端自报）一个字不动，旧消费者零改动。
	fh := CountFleetHealth(MasterCodeVersion(), snapshots)

	// 同源判定的基准键（GAP-20261013-09 · 候选 c）：主控自身二进制的**源提交**。
	// 与版本裁决同一趟算出来，并随响应报出（`master_origin_sha`）—— 「同源」这句判决必须可复核，
	// 否则消费方只能相信它。未注入 ⇒ 空串 ⇒ 全表 `same_origin=unknown`（fail-closed，见 MasterOriginSHA）。
	masterOrigin := MasterOriginSHA()

	totalMemAvailable := 0.0
	totalMemTotal := 0.0
	totalGPUUsed := 0.0
	totalActive := 0

	for _, snap := range snapshots {
		if snap == nil {
			continue
		}
		totalMemAvailable += snap.MemAvailableGb
		totalMemTotal += snap.MemTotalGb
		totalGPUUsed += snap.GpuUsedGb
		// 06-05：过期快照的 active_requests 是**旧值**（子端不发心跳就不会清零）⇒ 不计入实时总数。
		if machineStale(snap, time.Now()) {
			continue
		}
		totalActive += snap.ActiveRequests
	}

	response := map[string]interface{}{
		"total_machines":        len(snapshots),
		"healthy_count":         fh.Healthy,
		"unhealthy_count":       fh.Unhealthy,
		"version_unknown_count": fh.VersionUnknown,
		"mixed_version":         fh.Mixed(),
		"mixed_machines":        fh.MixedMachines,
		"master_code_version":   fh.MasterCodeVersion,
		// 同源判定的基准（GAP-20261013-09）：每行的 `same_origin` 就是拿它跟该行 `origin_sha` 比的。
		"master_origin_sha":      masterOrigin,
		"total_models":           len(models),
		"available_models":       models,
		"total_mem_available_gb": totalMemAvailable,
		"total_mem_total_gb":     totalMemTotal,
		"total_gpu_used_gb":      totalGPUUsed,
		"total_active_requests":  totalActive,
		"machines":               h.projectStatusMachines(AnnotateIdentityVerdicts(fh.MasterCodeVersion, masterOrigin, snapshots)),
	}

	writeJSON(w, http.StatusOK, response)
}

// ModelsHandler 处理 GET /api/fleet/models
// 返回路由表中已知的全部模型（来自 fleet.yaml，含多候选 host）。
func (h *Handlers) ModelsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErrorCode(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "仅支持 GET 方法")
		return
	}

	// 从配置路由表返回全部模型（多候选展开为多条）
	// registry_id（T-41 · `R2-P1`）：路由表 id ⇒ 能力快照（`/api/models/registry`）的 id，
	// 走显式真源 `contract.ModelIDMap()` 精确映射。未知 ⇒ 整键不出现（缺就缺，不猜）。
	idmap, _ := contract.ModelIDMap()
	var list []map[string]interface{}
	for name, candidates := range h.Config.Models {
		for _, c := range candidates {
			row := map[string]interface{}{
				"id":       name,
				"host":     c.Host,
				"backend":  c.Backend,
				"file":     c.File,
				"mem_gb":   c.MemGb,
				"modality": c.Modality,
			}
			if idmap != nil {
				if rid, ok := idmap.RegistryIDForFleet(name); ok {
					row["registry_id"] = rid
				}
			}
			list = append(list, row)
		}
	}

	response := map[string]interface{}{
		"models": list,
		"count":  len(list),
	}

	writeJSON(w, http.StatusOK, response)
}

// modelLoadUnknown —— 该机加载状态**判不了**时的取值（闭集第三个字面 · 与 `fleet_health.go` 的
// `VersionUnknown` / `OriginUnknown` **同一口径**：缺 ≠ 未加载）。
//
// ★ GAP-20261004-11（C13 · 按机聚合四格统一口径 · 2026-10-13 拍板）：「不可用机器不参与聚合 ·
// 缺数据返回 unknown」。该机**没有心跳快照**（机器不可用 / 没上报）时，旧写法报 `未加载` ——
// 那是**拿缺数据当结论**（卵面 `GAP-20260926-08` 已立过同一条铁律：「取不到不许塌成 未加载」）。
const modelLoadUnknown = "unknown"

// ModelDetailHandler 模型详情（Mr2109 2026-08-27——UI 右栏: 简介 + 适配器所有选项 + 启动状态）
// GET /api/models/{name}——fleet 配置全字段（=适配器选项）+ 本机加载状态
func (h *Handlers) ModelDetailHandler(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	if h.Config == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "CONFIG_NOT_LOADED", "配置未加载")
		return
	}
	cands, ok := h.Config.Models[name]
	if !ok || len(cands) == 0 {
		writeErrorCode(w, http.StatusNotFound, "MODEL_NOT_FOUND", "模型不存在: "+name)
		return
	}
	// ★ GAP-20261004-11（C13）**不可用机器不参与聚合**：候选机里先挑「有该机心跳快照」（＝有数据）
	// 的那一台；一处都没有 ⇒ 回落 `cands[0]`（形状与取值零变化，只把「按机聚合」落成一条判据）。
	// 旧写法先固定取 `cands[0]` 再判状态 ⇒ 首台不可用时，后面那台的真数据被无视。
	c := h.firstReportingCandidate(cands)
	// 3c（2026-09-16）：加载状态改读**该机器的心跳快照**（本机角色退役 ⇒ 不再有 LocalBack 可问；
	// 本机那一台 = 名为 node-local 的普通子端，其驻留与 node-a 一样经心跳上报）。
	// ★ GAP-20261004-11（C13）**缺数据返回 unknown**：三态 = 已加载 / 未加载 / modelLoadUnknown；
	// 只有**读到该机快照**才谈得上 已加载/未加载。旧键 `loaded`（bool）与其余字段一字不动 ⇒ 兼容口径不破。
	status := modelLoadUnknown
	loaded := false
	if h.Store != nil {
		if snap := h.Store.GetSnapshot(c.Host); snap != nil {
			status = "未加载" // 有数据且没在跑 —— 这才是真的「未加载」
			if snap.Model != nil && *snap.Model == name {
				loaded = true
			}
			for _, m := range snap.Models {
				if m == name {
					loaded = true
				}
			}
			if loaded {
				status = "已加载"
			}
		}
	}
	// 架构兜底（architecture 优先——arch 兼容旧 key）
	arch := c.Architecture
	if arch == "" {
		arch = c.Arch
	}
	thinking := false
	if c.Thinking != nil {
		thinking = *c.Thinking
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"name":         name,
		"family":       c.Family,
		"host":         c.Host,
		"backend":      c.Backend,
		"file":         c.File,
		"mem_gb":       c.MemGb,
		"ssd":          c.SSD,
		"ctx_window":   c.CtxWindow,
		"arch":         arch,
		"architecture": c.Architecture, // v2.5.6 2026-08-27 模型详情补全
		"thinking":     thinking,
		"mmproj":       c.Mmproj,
		"moe":          c.Moe,
		"template":     c.Template,
		"cmd":          c.Cmd,
		"env":          c.Env,
		"modality":     c.Modality,
		"tool_support": c.ToolSupport,
		"description":  c.Description,
		"added":        c.Added,
		"verified":     c.Verified,
		"status":       status,
		"loaded":       loaded,
		"can_start":    true,                   // 3c：有候选机即可启动（由主控转发到子端；原来仅限 host=="local"）
		"adapter_opts": h.AdapterOptions(name), // v2.5.6: 适配器调用选项（Temperature/APIFormat/ReasoningEffort 等——反射读适配器实例）
		"note":         "适配器选项=fleet.yaml 配置字段——启动/停止由主控转发到候选子端执行（3c：引擎一律由子端起）",

		// ═══ GAP-20261003-21（设计稿 §五 步4 · 加性出参）：对外面也出 verified 三态与自报机名 ═══
		// 旧 "verified": bool 一字不动（零破坏）；第三态 reported 与锚走加性新键。
		// 空串 = 旧读者按 verified 回落（本件只透传，不判、不推导——以谁为准属待拍口径）。
		"verified_state": c.VerifiedState,
		"verified_where": c.VerifiedWhere,
	})
}

// ModelStartHandler 手动启动模型（Mr2109 2026-08-27——UI 开关）
// POST /api/models/{name}/start——仅本机模型（LocalBack 直接加载）
func (h *Handlers) ModelStartHandler(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	if h.Config == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "CONFIG_NOT_LOADED", "配置未加载")
		return
	}
	cands, ok := h.Config.Models[name]
	if !ok || len(cands) == 0 {
		writeErrorCode(w, http.StatusNotFound, "MODEL_NOT_FOUND", "模型不存在: "+name)
		return
	}
	node, host, ok := h.firstCandidateNode(cands)
	if !ok {
		writeErrorCode(w, http.StatusServiceUnavailable, "NO_CANDIDATE_NODE", "该模型没有可用候选机")
		return
	}
	body, _ := json.Marshal(map[string]string{"schema": "zerg/v1", "model": name})
	status, respBody, err := forwardToNode(h.Config.Auth.Token, node, "/load", body)
	if err != nil {
		writeErrorCode(w, http.StatusBadGateway, "FORWARD_FAILED", "转发到 "+host+" 失败: "+err.Error())
		return
	}
	if status != http.StatusOK {
		writeJSON(w, status, json.RawMessage(respBody))
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"success": true, "name": name, "host": host, "status": "已提交加载（子端接管）"})
}

// firstReportingCandidate 取该模型**第一个有该机心跳快照**的候选（GAP-20261004-11 · C13）。
//
// 口径「不可用机器不参与聚合」：快照在 = 那台机在报（可用）；缺快照 = 不可用 / 没上报 ⇒ 跳过。
// 一处都没有 ⇒ 回落 `cands[0]`（保持既有形状与既有取值，✗ 不另造第四种答案）。
func (h *Handlers) firstReportingCandidate(cands []config.ModelCandidate) config.ModelCandidate {
	if h != nil && h.Store != nil {
		for _, c := range cands {
			if h.Store.GetSnapshot(c.Host) != nil {
				return c
			}
		}
	}
	return cands[0]
}

// firstCandidateNode 取该模型的第一个"在机群里有节点信息"的候选（3c：手动启动/停止改为转发到子端）。
func (h *Handlers) firstCandidateNode(cands []config.ModelCandidate) (config.FleetNode, string, bool) {
	for _, c := range cands {
		if node, ok := h.Config.Fleet[c.Host]; ok {
			return node, c.Host, true
		}
	}
	return config.FleetNode{}, "", false
}

// ModelStopHandler 手动停止模型（Mr2109 2026-08-27——UI 开关）
// POST /api/models/{name}/stop——停该模型（**幂等优先** · §九 M4 · §十二 P-031/P-013 ②）。
//
// 批 B · T-11 的两处修正（都是「幂等语义」的面，出处逐条写在下面）：
//
//	① **体形状**：原来发 `{"model": 名}`，而子端 `/unload` 只认 `{"models":[…]}` ⇒ 反序列化后
//	   `Models` 为空 → 走「全卸」分支（**卸掉该子端全部卵**）。这是调研-M4 §4.4 的**代码级发现**，
//	   本版改成 `{"models": [名]}`（定向卸载）。
//	② **已停目标不报错**：子端对未驻留项返回 `skipped + reasons[name]=not_resident`（不是错误）；
//	   主控**必须**把它报成成功（`changed:false` + 「已在此状态」），**不许**报 5xx/409。
//	   「已在该状态」不是错 —— 幂等重跑必须退 0（调研-M4 §5.2）。
//
// ★ 生效面：本改动是**源码级**；要真在跑的**主控**上生效须换件 + 重启主控（不可逆档）⇒
// 本批**只改源码 + 留判据**，重启待 Mr2109 拍（开工记录「待拍」清单）。
func (h *Handlers) ModelStopHandler(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	if h.Config == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "CONFIG_NOT_LOADED", "配置未加载")
		return
	}
	cands, ok := h.Config.Models[name]
	if !ok || len(cands) == 0 {
		writeErrorCode(w, http.StatusNotFound, "MODEL_NOT_FOUND", "模型不存在: "+name)
		return
	}
	node, host, ok := h.firstCandidateNode(cands)
	if !ok {
		writeErrorCode(w, http.StatusServiceUnavailable, "NO_CANDIDATE_NODE", "该模型没有可用候选机")
		return
	}
	// ① 定向卸载：`models` 是数组（子端只认这个名字 —— 发 `model` 会让它退化成「全卸」）。
	body, _ := json.Marshal(map[string]any{"schema": "zerg/v1", "models": []string{name}})
	status, respBody, err := forwardToNode(h.Config.Auth.Token, node, "/unload", body)
	if err != nil {
		writeErrorCode(w, http.StatusBadGateway, "FORWARD_FAILED", "转发到 "+host+" 失败: "+err.Error())
		return
	}
	// ② 幂等优先：未驻留（not_resident）⇒ 成功 + changed:false，**不**把「已在该状态」报成错。
	if status != http.StatusOK {
		if strings.Contains(string(respBody), "not_resident") || strings.Contains(string(respBody), "not loaded") {
			writeJSON(w, http.StatusOK, map[string]interface{}{
				"success": true, "changed": false, "name": name, "host": host,
				"status": "已在此状态（未装载）—— 幂等重跑不报错（§九 M4）",
			})
			return
		}
		writeJSON(w, status, json.RawMessage(respBody))
		return
	}
	changed := true
	var result struct {
		Stopped []string          `json:"stopped"`
		Skipped []string          `json:"skipped"`
		Reasons map[string]string `json:"reasons"`
	}
	if jerr := json.Unmarshal(respBody, &result); jerr == nil {
		if result.Reasons != nil && result.Reasons[name] == "not_resident" {
			changed = false
		}
		for _, s := range result.Skipped {
			if s == name {
				changed = false
			}
		}
	}
	state := "已提交卸载（子端接管）"
	if !changed {
		state = "已在此状态（未装载）—— 幂等重跑不改变状态（§九 M4 / §十二 P-031）"
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true, "changed": changed, "name": name, "host": host, "status": state,
	})
}

// AdapterOptions 模型适配器配置项（Mr2109 2026-08-27——UI 显示适配器所有选项）
// 反射读取适配器实例的导出字段（Temperature/APIFormat/ReasoningEffort 等调用配置）
func (h *Handlers) AdapterOptions(model string) map[string]interface{} {
	if h.Gateway == nil {
		return nil
	}
	return h.Gateway.AdapterOptions(model)
}

// AdapterSchemaHandler 适配器参数 schema（Mr2109 2026-08-27——UI 编辑控件渲染——各模型各自参数集）
// GET /api/models/{name}/adapter-opts
func (h *Handlers) AdapterSchemaHandler(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	if h.Gateway == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "GATEWAY_NOT_READY", "网关未就绪")
		return
	}
	schema := h.Gateway.AdapterSchema(name)
	if schema == nil {
		writeErrorCode(w, http.StatusNotFound, "MODEL_NO_ADAPTER", "模型 "+name+" 无适配器（走旧路由——不可编辑）")
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"model":  name,
		"schema": schema,
		"note":   "每个模型的适配器参数集各自不同——编辑后实时生效（不重启）——持久化重启恢复",
	})
}

// UpdateAdapterOptionsHandler 更新适配器配置（Mr2109 2026-08-27——实时生效）
// PUT /api/models/{name}/adapter-opts  body: {"temperature": 0.8, "reasoning_effort": "high"}
func (h *Handlers) UpdateAdapterOptionsHandler(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	if h.Gateway == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "GATEWAY_NOT_READY", "网关未就绪")
		return
	}
	var cfg map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeErrorCode(w, http.StatusBadRequest, "INVALID_PARAMS", "参数解析失败: "+err.Error())
		return
	}
	if len(cfg) == 0 {
		writeErrorCode(w, http.StatusBadRequest, "NO_PARAMS", "无参数提交")
		return
	}
	if err := h.Gateway.UpdateAdapterOptions(name, cfg); err != nil {
		writeErrorCode(w, http.StatusBadRequest, "ADAPTER_OPTIONS_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"model":   name,
		"updated": cfg,
		"message": "适配器配置已更新——实时生效（后续请求即用新参数）",
	})
}

// LogsHandler 处理 POST /api/fleet/logs —— 接收子端日志上报并**落 SQLite**
// （GAP-20260927-202 ① · 段1 主控侧；实现见 fleet_logs_http.go 的 fleetLogsReceive）。
func (h *Handlers) LogsHandler(w http.ResponseWriter, r *http.Request) {
	h.fleetLogsReceive(w, r)
}

// TasksHandler 处理 GET /api/fleet/tasks —— 返回任务列表（初始为空）。
func (h *Handlers) TasksHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErrorCode(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "仅支持 GET 方法")
		return
	}

	tasks := h.Store.GetTasks()
	// ★ 2026-11-22（UI 缺口 task-1795100955278893000）：`Store.GetTasks()` 只收**经 API 提交**的件；
	// 调度器从 `~/.zerg/state/zerg-tasks.json` 恢复并认领的件没有镜像进 Store ⇒ UI 只显示一路在跑
	// （实测 running 里两条，列表只有一条）。这里做**并集**：Store 已有的保留，再补调度器三张表里的。
	// ✗ 不替换 Store（子端取任务仍走原路），只让 UI 看到全量。
	if h.Scheduler != nil {
		h.Scheduler.mu.Lock()
		seen := make(map[string]bool, len(tasks))
		for _, t := range tasks {
			seen[t.ID] = true
		}
		add := func(t *Task) {
			if t == nil || seen[t.ID] {
				return
			}
			seen[t.ID] = true
			tasks = append(tasks, store.TaskRequest{
				ID: t.ID, Model: t.Model, Machine: t.Machine, Status: t.Status, CreatedAt: t.CreatedAt,
			})
		}
		for _, t := range h.Scheduler.queue {
			add(t)
		}
		for _, t := range h.Scheduler.running {
			add(t)
		}
		for _, t := range h.Scheduler.history {
			add(t)
		}
		h.Scheduler.mu.Unlock()
	}

	// ★ GAP（task ls 的 machine 列不随钉机更新 · 2026-11-23）：
	// 任务记录里的 Machine 是建任务时的占位（master_scheduler 写死 "local"），
	// 真实钉机只活在调度器内存租约表里（chatTaskMachineOf · 带 TTL）。
	// ⇒ 列出时叠加「未过期租约」那一台，让 machine 列跟着钉机走；
	//    租约过期 / 没有租约 ⇒ 保留记录值（宁可显示占位也不编一台机器）。
	overlayTaskMachines(tasks, h.Scheduler)

	response := map[string]interface{}{
		"tasks": tasks,
		"count": len(tasks),
	}

	writeJSON(w, http.StatusOK, response)
}

// ReloadConfigHandler 热加载配置（B11：加模型不用重启主控）。
// POST /api/config/reload — 重读 fleet.yaml，更新路由表；已加载模型不受影响。
func (h *Handlers) ReloadConfigHandler(w http.ResponseWriter, r *http.Request) {
	if h.ConfigPath == "" {
		writeErrorCode(w, http.StatusBadRequest, "CONFIG_PATH_MISSING", "config path 未配置")
		return
	}
	newCfg, err := config.LoadFleetConfig(h.ConfigPath)
	if err != nil {
		writeErrorCode(w, http.StatusInternalServerError, "CONFIG_LOAD_FAILED", "配置加载失败: "+err.Error())
		return
	}
	oldModelCount := len(h.Config.Models)
	h.Config = newCfg
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"status":      "ok",
		"models":      len(newCfg.Models),
		"added":       len(newCfg.Models) - oldModelCount,
		"fleet_nodes": len(newCfg.Fleet),
		// 效果指纹（§九 M7 `E4` / §九 M19 `RC10`）：让「日志那一行」与「这次响应」
		// 靠**稳定摘要**对上，不靠人眼比对时间戳。算法取 `audit.ArgsFingerprint`（一处算法）。
		"fingerprint": controlFingerprint("config_reload", map[string]any{
			"config_path": h.ConfigPath,
			"models":      len(newCfg.Models),
			"fleet_nodes": len(newCfg.Fleet),
		}),
	})
}

// TaskTerminateHandler 终止执行中任务（右键功能——2026-08-22 Mr2109）
// POST /api/tasks/{id}/terminate
func (h *Handlers) TaskTerminateHandler(w http.ResponseWriter, r *http.Request) {
	if h.Scheduler == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "SCHEDULER_NOT_STARTED", "总调度器未启动")
		return
	}
	taskID := chi.URLParam(r, "id")
	if err := h.Scheduler.TerminateTask(taskID); err != nil {
		writeErrorCode(w, http.StatusBadRequest, "TASK_TERMINATE_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"success": true, "message": "任务已终止"})
}

// TaskRequeueHandler 执行中任务重回队列（右键功能——2026-08-22 Mr2109）
// POST /api/tasks/{id}/requeue
func (h *Handlers) TaskRequeueHandler(w http.ResponseWriter, r *http.Request) {
	if h.Scheduler == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "SCHEDULER_NOT_STARTED", "总调度器未启动")
		return
	}
	taskID := chi.URLParam(r, "id")
	if err := h.Scheduler.RequeueTask(taskID); err != nil {
		writeErrorCode(w, http.StatusBadRequest, "TASK_REQUEUE_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"success": true, "message": "任务已重回队列"})
}

// ============ P1 优先权 · 档位入口（queue-class）============
//
// 口径（设计 §7.1 / Q-E）：应用**不可自升**，只能请求更低档；档位的真源是茧的
// `meta.ai_class`（`cocoon open` 时冻结）。所以：
//
//	① 不带 class ⇒ 落 cocoon（Q-F），不查任何东西（存量调用方零感知）；
//	② 带 class 但没有 cocoon_id ⇒ 拒（没有茧就没有冻结值可比，"自称高优"必须堵死）；
//	③ 查询函数没装配 ⇒ 拒（fail-closed：装配没接上时宁可拒，也不许静默放行）；
//	④ 有 cocoon_id ⇒ 查冻结值，按 prioqueue.AuthorizeRequest 判：持平/自降放行，升档拒。
//
// ★ 为什么判定不在 MasterScheduler.Submit 里：Submit 没有错误返回（void），
//   在那里拒只能"静默不入队"，违反本仓"不许静默"的纪律。HTTP 层是唯一能回 400 的地方。

// cocoonClassLookup —— 茧 id → 冻结档（`meta.ai_class`）。
//
// 由装配方注册（`cmd` 侧用茧状态根 + meta 读出来；见 README §五 的一行接法）。
// nil = 未装配 ⇒ 带 class 的提交一律拒（fail-closed）。
var cocoonClassLookup func(cocoonID string) (frozenClass string, ok bool)

// RegisterCocoonClassLookup —— 装配茧档位查询（进程启动时调一次；重复调以后者为准）。
func RegisterCocoonClassLookup(fn func(cocoonID string) (string, bool)) { cocoonClassLookup = fn }

// classEntryErr —— 机器面错因（code）+ 人面判词（msg）。
// （名字避开测试助手里既有的 apiErr。）
type classEntryErr struct {
	code string
	msg  string
}

func (e *classEntryErr) Error() string { return e.code + ": " + e.msg }

// resolveTaskClass —— 请求里的 (class, cocoon_id) → 任务档位（归一化字面量；空 = 未指定）。
// 共用令牌 / 未登记令牌走这里：沿用「class 只能由茧下发」的旧口径（零行为变化）。
func resolveTaskClass(class, cocoonID string) (string, *classEntryErr) {
	return resolveTaskClassFor("", class, cocoonID)
}

// resolveTaskClassFor —— 令牌档（签发时冻结）+ 请求 (class, cocoon_id) → 任务档位。
//
// ★ 令牌档非空（登记册令牌）时，令牌档既是**缺省档**也是**上限**：
// 不报 class ⇒ 按令牌档；报了就只许持平或自降，升档 ⇒ CLASS_UPGRADE_REJECTED。
// 这一路的「不许自升」仍由 prioqueue.AuthorizeRequest 判（与茧面同一处实现，
// ✗ 本件不另写一套比较）。
// ★ 令牌档为空（共用令牌）⇒ 退回旧口径，一字不改（存量调用方零感知）。
func resolveTaskClassFor(tokenClass, class, cocoonID string) (string, *classEntryErr) {
	class = strings.TrimSpace(class)
	cocoonID = strings.TrimSpace(cocoonID)
	tokenClass = strings.TrimSpace(tokenClass)

	if tokenClass != "" {
		ceiling := tokenClass
		if cocoonID != "" {
			// 茧档也是上限：两本账取**低**者（✗ 取高 —— 取高等于给令牌开后门）。
			if cocoonClassLookup == nil {
				return "", &classEntryErr{"CLASS_LOOKUP_UNWIRED",
					"档位入口未装配（RegisterCocoonClassLookup 未调用）：带 cocoon_id 的提交一律拒（fail-closed）"}
			}
			frozen, ok := cocoonClassLookup(cocoonID)
			if !ok {
				return "", &classEntryErr{"COCOON_NOT_FOUND", "查不到茧 " + cocoonID + " 的档位（meta 缺失 ⇒ 无从比对）"}
			}
			if prioqueue.ClassOrDefault(frozen).Weight() < prioqueue.ClassOrDefault(ceiling).Weight() {
				ceiling = prioqueue.ClassOrDefault(frozen).String()
			}
		}
		cls, err := prioqueue.AuthorizeRequest(ceiling, class)
		if err != nil {
			return "", &classEntryErr{"CLASS_UPGRADE_REJECTED", err.Error()}
		}
		return cls.String(), nil
	}

	if class == "" && cocoonID == "" {
		return "", nil // ① 存量调用方：由队列侧落 cocoon
	}
	if class == "" {
		return "", nil // 只报茧不报档：同样按缺省走
	}
	if cocoonID == "" {
		return "", &classEntryErr{"CLASS_REQUIRES_COCOON",
			"class 只能由茧下发：请带 cocoon_id（档位真源是茧的 meta.ai_class，✗ 不接受调用方自定）"}
	}
	if cocoonClassLookup == nil {
		return "", &classEntryErr{"CLASS_LOOKUP_UNWIRED",
			"档位入口未装配（RegisterCocoonClassLookup 未调用）：带 class 的提交一律拒（fail-closed）"}
	}
	frozen, ok := cocoonClassLookup(cocoonID)
	if !ok {
		return "", &classEntryErr{"COCOON_NOT_FOUND", "查不到茧 " + cocoonID + " 的档位（meta 缺失 ⇒ 无从比对）"}
	}
	cls, err := prioqueue.AuthorizeRequest(frozen, class)
	if err != nil {
		return "", &classEntryErr{"CLASS_UPGRADE_REJECTED", err.Error()}
	}
	return cls.String(), nil
}

// TaskDoneHandler —— POST /api/tasks/{id}/done（缺口 GAP-20261027-01）。
// 主控在跑时 CLI 写不了账（core_running·§2.6），结算必须在主控进程内完成，故有此路由。
func (h *Handlers) TaskDoneHandler(w http.ResponseWriter, r *http.Request) {
	taskID := chi.URLParam(r, "id")
	var body struct {
		Evidence string `json:"evidence"`
		Anchor   string `json:"anchor"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `{"error":"bad_json","detail":"body 要 {\"evidence\":\"cmd=… · rc=… · reading=…\"}"}`, http.StatusBadRequest)
		return
	}
	ev, err := ParseDoneEvidence(body.Evidence, taskID, "", "", body.Anchor)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprintf(w, `{"error":"evidence_not_anchored","detail":%q}`, err.Error())
		return
	}
	outcome, err := h.Scheduler.MarkTaskDone(taskID, ev)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprintf(w, `{"error":"task_done_refused","detail":%q}`, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"schema":"zerg/v1","kind":"TaskDone","task_id":%q,"outcome":%q}`, taskID, outcome)
}

// TaskReserveHandler —— POST /api/tasks/{id}/claim（2026-11-10 · task next --claim）。
// 只记「谁在何时认领」，✗ 不改 status。
func (h *Handlers) TaskReserveHandler(w http.ResponseWriter, r *http.Request) {
	taskID := chi.URLParam(r, "id")
	var body struct {
		By string `json:"by"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	who := body.By
	if who == "" {
		who = "cli"
	}
	outcome, err := h.Scheduler.MarkTaskReserved(taskID, who)
	switch {
	case err == nil && outcome == "reserved":
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"schema":"zerg/v1","kind":"TaskClaim","task_id":%q,"outcome":%q}`, taskID, outcome)
	case outcome == "already_reserved":
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"schema":"zerg/v1","kind":"TaskClaim","task_id":%q,"outcome":%q}`, taskID, outcome)
	case err != nil:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		fmt.Fprintf(w, `{"error":"task_refused","detail":%q}`, err.Error())
	default:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprintf(w, `{"error":"task_not_found","task_id":%q}`, taskID)
	}
}

// derefStrings 把「可空切片指针」还原成值：nil ⇒ nil（= 没给），非 nil ⇒ 原值（含空数组）。
func derefStrings(p *[]string) []string {
	if p == nil {
		return nil
	}
	return *p
}

// overlayTaskMachines —— 把「未过期的钉机租约」叠到任务列表的 machine 列上（GAP · 只读，不续期不落盘）。
// 抽成函数是为了可判：单测直接喂合成 tasks + 合成租约表，不必起 HTTP。
func overlayTaskMachines(tasks []store.TaskRequest, s *MasterScheduler) {
	if s == nil {
		return
	}
	for i := range tasks {
		if m := s.machineLeaseOf(tasks[i].ID); m != "" {
			tasks[i].Machine = m
		}
	}
}
