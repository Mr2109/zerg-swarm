// agent_report.go —— 子端断线重连上报面（POST /api/agents/{id}/report · v2.5.10 接线）。
//
// 病灶（为什么需要这条端点）: 断线期间主控手里只有「我派过它」这一条事实，
// 「子端到底起跑没有 / 跑完没有 / 还在排队」只有子端知道。没有上报面 ⇒ 恢复后只能
// 二选一: 重派（同一任务跑两遍）或干等（永远 queued）。两者都不可接受。
//
// 依据: internal/bridge/reconcile.go 的四类对齐（① 一致 ② 认领 ③ 降级 ④ 待裁）——
// 处置**只做纠偏**，✗ 不产生 failed、✗ 不自动重派。判决只在 bridge 包内实现一份，
// 本文件只做「HTTP → 桥」的转接（与 fleet_health.go 的单一实现处同一纪律）。
//
// 体形: {"schema":"zerg/v1","running":[任务号…],"pending":[任务号…]}
//   - `schema` 是信封的协议号（协商规则见 shared/protocol；缺它 ⇒ 400 拒执，不猜版本）。
//   - 空数组 = 真事实（「一条都没有」）；缺格 = 没报（nil）—— 两者不折叠。
package api

import (
	"net/http"
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/bridge"
	"github.com/go-chi/chi/v5"
)

// AgentReportRequest 子端上报体（机器名走路径参数 —— 体里再带一份就是第二个真源）。
type AgentReportRequest struct {
	Running []string `json:"running"`
	Pending []string `json:"pending"`
}

// AgentReportHandler POST /api/agents/{id}/report
//
// 幂等: 同一份事实重复上报 ⇒ 第二次 corrected=0（bridge.Reconcile 只改与事实不符的条目）。
func (h *Handlers) AgentReportHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErrorCode(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "仅支持 POST 方法")
		return
	}
	machine := strings.TrimSpace(chi.URLParam(r, "id"))
	if machine == "" {
		writeErrorCode(w, http.StatusBadRequest, "MISSING_MACHINE", "路径缺机器名（POST /api/agents/{id}/report）")
		return
	}
	// 未接线（如测试装配的裸 Handlers）⇒ fail-closed 报 503，✗ 静默成功骗子端「已对账」。
	if h.Bridge == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "BRIDGE_NOT_STARTED", "链路桥未启动（主控未装配 bridge）")
		return
	}

	// 协议闸：重连对账上报也是子端消息信封 —— 与心跳同一套协商规则（缺 schema / 主号不兼容 ⇒ 拒）。
	body, ok := readProtocolEnvelope(w, r, "agents/report")
	if !ok {
		return
	}
	var req AgentReportRequest
	if !decodeEnvelopeBody(w, body, &req) {
		return
	}

	al, err := h.Bridge.Reconnect(bridge.Report{
		Machine: machine,
		Running: req.Running,
		Pending: req.Pending,
	})
	if err != nil {
		writeErrorCode(w, http.StatusBadRequest, "REPORT_REJECTED", err.Error())
		return
	}

	// 回执把「这次拿什么事实纠了什么」逐格报出（运维与测试都靠它复核，✗ 只回 200 空体）。
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"machine":    al.Machine,
		"running":    al.Running,
		"pending":    al.Pending,
		"corrected":  al.Corrected,
		"adopted":    orEmpty(al.Adopted),
		"demoted":    orEmpty(al.Demoted),
		"orphaned":   orEmpty(al.Orphaned),
		"unexpected": orEmpty(al.Unexpected),
	})
}

// orEmpty 把 nil 切片翻成空数组: 回执要「没有」写成 []，不是 null —— 读数面不静默少格。
func orEmpty(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}
