// auth_token.go —— 共享令牌「未配置」时的鉴权口径（唯一真源；server.go 与 events_endpoint.go 共用）。
//
// 2026-11-05 拍定：配置面 fail-closed。此前两处都写 `"" == ""`，子端令牌没配、请求也不带
// `X-Auth-Token` 时两边相等 ⇒ **无头请求放行** —— 一个没配口令的进程等于对网络开口。
// 现在：本端令牌未配置 ⇒ **一律 401**（有无请求头、头里是什么，都不构成「已配置」）。
// 判词只讲怎么配，✗ 不回显任何值（请求头里的值也不回显、不落日志）。
package server

import (
	"log"
	"net/http"
	"strings"
)

// authTokenMissingMessage 未配置共享令牌时的判词（唯一真源：HTTP 响应与启动告警同字）。
const authTokenMissingMessage = "未配置共享令牌，拒绝所有请求；请配置 ~/.zerg/token 或 TOKEN-CHAIN"

// tokenUnconfigured 本端共享令牌是否未配置。
// 空白串按未配置算：`printf '%s'` 写成多行/带换行不算配好了。
func (s *Server) tokenUnconfigured() bool {
	return s.agent == nil || strings.TrimSpace(s.agent.token) == ""
}

// warnIfTokenUnconfigured 启动期告警（NewServer 调一次；main 侧的空令牌硬失败之外的兜底）。
// ✗ 不打印令牌值/长度/前缀 —— 判词只指向配置位置。
func warnIfTokenUnconfigured(a *Agent) {
	if a == nil || strings.TrimSpace(a.token) == "" {
		log.Printf("[server] 启动告警：%s", authTokenMissingMessage)
	}
}

// denyMissingToken 统一的拒绝出口（普通端点与 SSE 走同一条判词）。
// 401 先于协议/方法校验：没令牌时说「版本不对」是误导。
func (s *Server) denyMissingToken(w http.ResponseWriter, r *http.Request) {
	log.Printf("[server] 鉴权拒绝（未配置共享令牌 ⇒ fail-closed）: %s", r.URL.Path)
	writeJSON(w, http.StatusUnauthorized, map[string]interface{}{
		"error":   "unauthorized",
		"reason":  "token_unconfigured",
		"message": authTokenMissingMessage,
	})
}
