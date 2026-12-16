// token_class_api.go —— 令牌档位的**签发面**（POST /api/tokens · GET /api/tokens · PATCH /api/tokens/{id}）。
//
// 为什么要有这一面：class 只能在**签发时**定，若只把 Issue() 留在库里，运行时就
// 没有任何入口能造出带档的令牌（class 形同虚设）。这一面就是「人签」那一侧。
//
// 授权（★ 不放宽鉴权 · 只加一层「谁能签多高」）：
//
//	① 共用令牌（cfg.Auth.Token，人面）—— 可以签任意档；
//	② 登记册令牌 —— 只能签 / 改 **不高于自己** 的档（batch 令牌签不出 interactive），
//	   这条就是「运行期不可自升」在签发面上的同一句话。
//
// ★ 令牌值只在**签发响应体**里出现一次（交给用户保存）；日志只有
// `🔑 token <短 id> class=<档>`，不进 URL/argv/库（五不进）。
package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/Mr2109/zerg-swarm/core/internal/prioqueue"
)

// 签发/查册的档位面（进程级一份；main 装配时 RegisterTokenRegistry 注入）。
var tokenRegistryGlobal *TokenRegistry

// RegisterTokenRegistry —— 装配令牌登记册（签发面/降档面用；未装配 ⇒ 503 fail-closed）。
func RegisterTokenRegistry(reg *TokenRegistry) { tokenRegistryGlobal = reg }

// TokenRegistryWired —— 现读全局登记册（nil = 未装配）。
func TokenRegistryWired() *TokenRegistry { return tokenRegistryGlobal }

// tokenIssueRequest —— 签发入参（class 缺省 ⇒ batch）。
type tokenIssueRequest struct {
	Class    string `json:"class"`
	IssuedBy string `json:"issued_by"`
}

// canIssueClass —— 请求者能签到的最高档。共用令牌（人）⇒ 不限；登记册令牌 ⇒ 自档为上限。
func canIssueClass(requester, want string) bool {
	if strings.TrimSpace(requester) == "" {
		return true // 人面：cfg.Auth.Token
	}
	return prioqueue.ClassOrDefault(want).Weight() <= prioqueue.ClassOrDefault(requester).Weight()
}

// TokenIssueHandler —— POST /api/tokens：签一枚令牌并定档。
//
// 退码：201 签发成功（响应体带令牌值，仅此一次）· 400 档位不合法 · 403 越档签发 · 503 未装配。
func (h *Handlers) TokenIssueHandler(w http.ResponseWriter, r *http.Request) {
	reg := tokenRegistryGlobal
	if reg == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "TOKEN_REGISTRY_UNWIRED",
			"令牌登记册未装配：签发面 fail-closed（✗ 不签无档令牌）")
		return
	}
	var req tokenIssueRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErrorCode(w, http.StatusBadRequest, "INVALID_BODY", "请求体 JSON 解析失败: "+err.Error())
		return
	}
	cls, cerr := normalizeTokenClass(req.Class)
	if cerr != nil {
		writeErrorCode(w, http.StatusBadRequest, "TOKEN_CLASS_INVALID", cerr.Error())
		return
	}
	requester := TokenClassFromRequest(r)
	if !canIssueClass(requester, cls) {
		writeErrorCode(w, http.StatusForbidden, "TOKEN_CLASS_UPGRADE_REJECTED",
			"越档签发：请求者档 "+requester+"，要签 "+cls+"（运行期不可自升 —— 升档只能由人面签）")
		return
	}
	by := strings.TrimSpace(req.IssuedBy)
	if by == "" {
		if requester == "" {
			by = "api"
		} else {
			by = "token:" + requester
		}
	}
	value, rec, err := reg.Issue(cls, by)
	if err != nil {
		writeErrorCode(w, http.StatusInternalServerError, "TOKEN_ISSUE_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"id":        rec.ID,
		"class":     rec.Class,
		"token":     value, // ★ 只此一次；本函数不打印、不落审计明文
		"issued_at": rec.IssuedAt,
		"issued_by": rec.IssuedBy,
	})
}

// TokenListHandler —— GET /api/tokens：看册（★ 只有摘要/短 id/档位，没有令牌值）。
func (h *Handlers) TokenListHandler(w http.ResponseWriter, r *http.Request) {
	reg := tokenRegistryGlobal
	if reg == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "TOKEN_REGISTRY_UNWIRED", "令牌登记册未装配")
		return
	}
	recs := reg.Records()
	items := make([]map[string]any, 0, len(recs))
	for _, rec := range recs {
		items = append(items, map[string]any{
			"id":        rec.ID,
			"class":     rec.Class,
			"issued_at": rec.IssuedAt,
			"issued_by": rec.IssuedBy,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"tokens": items, "count": len(items)})
}

// TokenSetClassHandler —— PATCH /api/tokens/{id}：改档（**只许降档**，且必须显式给 class）。
//
// 退码：200 改成功 · 400 class 空/不认识/越档升级 · 403 越过请求者档 · 404 查无此 id · 503 未装配。
func (h *Handlers) TokenSetClassHandler(w http.ResponseWriter, r *http.Request) {
	reg := tokenRegistryGlobal
	if reg == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "TOKEN_REGISTRY_UNWIRED", "令牌登记册未装配")
		return
	}
	id := strings.TrimSpace(chi.URLParam(r, "id"))
	var req tokenIssueRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErrorCode(w, http.StatusBadRequest, "INVALID_BODY", "请求体 JSON 解析失败: "+err.Error())
		return
	}
	// ★ 降档要**显式** --class：空值既不是降档也不是保持，直接拒（✗ 静默 no-op）。
	if strings.TrimSpace(req.Class) == "" {
		writeErrorCode(w, http.StatusBadRequest, "TOKEN_CLASS_EXPLICIT", ErrTokenClassExplicit.Error())
		return
	}
	cur, ok := reg.LookupByID(id)
	if !ok {
		writeErrorCode(w, http.StatusNotFound, "TOKEN_NOT_FOUND", "查不到令牌短 id "+id)
		return
	}
	requester := TokenClassFromRequest(r)
	if !canIssueClass(requester, cur.Class) {
		writeErrorCode(w, http.StatusForbidden, "TOKEN_CLASS_FORBIDDEN",
			"越权改档：请求者档 "+requester+"，目标档 "+cur.Class)
		return
	}
	rec, err := reg.SetClass(id, req.Class)
	if err != nil {
		code := http.StatusBadRequest
		if errors.Is(err, prioqueue.ErrClassImmutable) {
			code = http.StatusConflict
		}
		writeErrorCode(w, code, "TOKEN_CLASS_UPGRADE_REJECTED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":      rec.ID,
		"class":   rec.Class,
		"changed": rec.Class != cur.Class,
	})
}
