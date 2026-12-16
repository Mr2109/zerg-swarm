// fleet_lock.go —— 设备模型锁的写面：`POST /api/fleet/lock` 与 `GET /api/fleet/locks`
// （设计-设备模型锁定-v0.5 §4.3/§4.5）。
//
// 口径：
//
//	① 写前校验：机在名册 + 模型在该机注册表 host 行里；不满足 ⇒ 400/404 带原因；
//	② 锁表坏件 ⇒ **拒写**（读侧仍按「忽略锁」保路由可用）；
//	③ 写后审计一行（HeartbeatLogger，与 fleet 其它写面同形）；
//	④ 解锁 = locked:false（同一端点，幂等）。
package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/modellock"
)

type fleetLockRequest struct {
	Machine    string `json:"machine"`
	Model      string `json:"model"`
	Locked     bool   `json:"locked"`
	TTLSeconds int64  `json:"ttl_seconds,omitempty"`
}

// FleetLockHandler 处理 POST /api/fleet/lock。
func (h *Handlers) FleetLockHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErrorCode(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "仅支持 POST 方法")
		return
	}
	if h.Config == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "CONFIG_NOT_READY", "配置未就绪")
		return
	}
	var req fleetLockRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErrorCode(w, http.StatusBadRequest, "INVALID_BODY", "请求体 JSON 解析失败: "+err.Error())
		return
	}
	machine := strings.TrimSpace(req.Machine)
	if machine == "" {
		writeErrorCode(w, http.StatusBadRequest, "MISSING_MACHINE", "machine 字段不能为空")
		return
	}
	if _, ok := h.Config.Fleet[machine]; !ok {
		writeErrorCodeKeep(w, http.StatusNotFound, "MACHINE_NOT_FOUND", "机器 "+machine+" 不在名册里", machine)
		return
	}

	// GAP-20261207-03：换装窗口内禁加锁（设计 v0.4 第⑤条）—— 锁只能加在稳定态机上。
	if left, busy := switchingSince(machine); busy {
		writeErrorCodeKeep(w, http.StatusConflict, "MACHINE_SWITCHING",
			"机器 "+machine+" 正在换装，等它完成再加锁（剩余约 "+left.Round(time.Second).String()+"）", machine)
		return
	}

	path := modellock.Path()
	tab, err := modellock.Load(path)
	if err != nil {
		// 坏件：读侧忽略锁保可用；写侧必须拒绝，防把坏件覆盖成"看起来正常"。
		writeErrorCode(w, http.StatusConflict, "LOCK_TABLE_CORRUPT",
			"锁表坏件，拒绝写入；请先修复 "+path+"： "+err.Error())
		return
	}

	// 同机只留一行：先摘掉旧行，再按请求决定是否加新行。
	kept := make([]modellock.Lock, 0, len(tab.Locks))
	for _, l := range tab.Locks {
		if strings.EqualFold(strings.TrimSpace(l.Machine), machine) {
			continue
		}
		kept = append(kept, l)
	}
	tab.Locks = kept

	var lockedModel, until string
	if req.Locked {
		model := strings.TrimSpace(req.Model)
		if model == "" {
			writeErrorCode(w, http.StatusBadRequest, "MISSING_MODEL", "锁定需给 model")
			return
		}
		deployed := false
		for _, c := range h.Config.Models[model] {
			if strings.EqualFold(strings.TrimSpace(c.Host), machine) {
				deployed = true
				break
			}
		}
		if !deployed {
			writeErrorCodeKeep(w, http.StatusNotFound, "MODEL_NOT_DEPLOYED",
				"模型 "+model+" 在 "+machine+" 上没有注册（先让它成为该机候选再锁）", machine, model)
			return
		}
		actor := strings.TrimSpace(r.Header.Get("X-Zerg-Actor"))
		if actor == "" {
			actor = strings.TrimSpace(r.Header.Get("User-Agent"))
		}
		if actor == "" {
			actor = "unknown"
		}
		clientIP := r.RemoteAddr
		if hh, _, ok := strings.Cut(clientIP, ":"); ok {
			clientIP = hh
		}
		lock := modellock.Lock{
			Machine:   machine,
			Model:     model,
			CreatedAt: time.Now().Format(time.RFC3339),
			By:        "api",
			Actor:     actor,
			ClientIP:  clientIP,
		}
		if req.TTLSeconds > 0 {
			lock.TTLSeconds = req.TTLSeconds
			lock.ExpiresAt = time.Now().Add(time.Duration(req.TTLSeconds) * time.Second).Format(time.RFC3339)
			until = lock.ExpiresAt
		}
		tab.Locks = append(tab.Locks, lock)
		lockedModel = model
	}

	if err := modellock.Save(path, tab); err != nil {
		writeErrorCode(w, http.StatusInternalServerError, "LOCK_SAVE_FAILED", "锁表写入失败: "+err.Error())
		return
	}
	h.auditFleetLock(machine, lockedModel, req.Locked, until)
	resp := map[string]interface{}{
		"ok":           true,
		"machine":      machine,
		"model":        lockedModel,
		"locked":       req.Locked,
		"locked_until": until,
	}
	// ★ 判据16「孤岛有界」之「锁前只剩 1 台可跑 ⇒ 明确警告」（设计 v0.5 §8 / §12 L207/L266）。
	// 只**告知**不拦：锁是人的偏好，硬拦会把人挡在门外；点名剩余台数让人自己决定。
	if req.Locked && lockedModel != "" {
		if n := h.runnableMachinesForModel(lockedModel, tab); n >= 0 {
			resp["runnable_machines"] = n
			if n <= 1 {
				// ★ 判据16 可机检面：island=true 是布尔读数（机检判据），warn 只给人看。
				// 只标不拒：是否拒由人拍（设计 v0.5 §8/§12），本轮只做「可见」。
				resp["island"] = true
				resp["warn"] = fmt.Sprintf("模型 %s 锁定后仅剩 %d 台可跑 —— 该分区成单点（判据16 孤岛上限）", lockedModel, n)
			}
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// runnableMachinesForModel 算「锁表生效后，这个模型还剩几台机可跑」。
//
// 口径：候选 = Config.Models[model] 里的 host 集合；被锁给**别的模型**的机不计入；
// 被锁给**本模型**的机照常计入（锁给它自己不是排它）。
// 返回 -1 = 名册里查不到该模型（不猜、不出警告）。
func (h *Handlers) runnableMachinesForModel(model string, tab *modellock.Table) int {
	cands, ok := h.Config.Models[model]
	if !ok || len(cands) == 0 {
		return -1
	}
	lockedToOther := map[string]bool{}
	if tab != nil {
		for _, l := range tab.Locks {
			m := strings.TrimSpace(l.Machine)
			lm := strings.TrimSpace(l.Model)
			if m != "" && lm != "" && !strings.EqualFold(lm, model) {
				lockedToOther[strings.ToLower(m)] = true
			}
		}
	}
	n := 0
	seen := map[string]bool{}
	for _, c := range cands {
		host := strings.ToLower(strings.TrimSpace(c.Host))
		if host == "" || seen[host] || lockedToOther[host] {
			continue
		}
		seen[host] = true
		n++
	}
	return n
}

// FleetLocksHandler 处理 GET /api/fleet/locks（只读列表；坏件时 degraded=true 且空列表）。
func (h *Handlers) FleetLocksHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErrorCode(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "仅支持 GET 方法")
		return
	}
	tab, err := modellock.Load(modellock.Path())
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"ok":       true,
			"degraded": true,
			"reason":   err.Error(),
			"locks":    []modellock.Lock{},
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":    true,
		"locks": tab.Locks,
	})
}

func (h *Handlers) auditFleetLock(machine, model string, locked bool, until string) {
	logger := h.HeartbeatLogger
	if logger == nil {
		return
	}
	logger.Info("fleet-lock", "machine", machine, "model", model, "locked", locked, "locked_until", until)
}
