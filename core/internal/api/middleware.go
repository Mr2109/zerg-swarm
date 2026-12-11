// package api 提供 HTTP API 处理器和中间件。
package api

import (
	"net/http"
)

// publicReadPaths 是**公开读面闭集**：只有列在这里的路径、且只 GET/HEAD 才免令牌。
//
// 准入判据（三条全满足才可入册）：
//  1. 内容是**给人看的清单**（模型名/后端/文件），不含凭据、不含运行态细节；
//  2. **只读**，且不改任何状态；
//  3. UI 首屏就要它 —— 要令牌就意味着"UI 得先持有令牌"，那是更坏的边界。
//
// ★ 新增一条必须同时满足上面三条，并在提交说明里写明理由；✗ 按"顺手放宽"往里加。
var publicReadPaths = map[string]bool{
	// 模型清单：UI 对话界面的模型胶囊首屏取数（GAP-20261211-09）。
	"/api/fleet/models": true,
}

// isPublicRead 判一条请求是否落在公开读面（只认 GET/HEAD，POST 一律仍需令牌）。
func isPublicRead(path, method string) bool {
	if method != http.MethodGet && method != http.MethodHead {
		return false
	}
	return publicReadPaths[path]
}

// AuthMiddleware 认证中间件：检查所有 /api/* 端点的 X-Auth-Token 头。
//
// 两路认值（★ 鉴权不放宽：两路都只是一次等值比较）：
//
//	① 共用令牌 cfg.Auth.Token —— 必过项，判据字面不变（存量调用方零感知，
//	   令牌档为空 ⇒ 提交面沿用旧口径）；
//	② 登记册令牌（可选，registries[0]）—— 人签发的令牌，按摘要常数时间比；
//	   命中即把**签发时冻结的档**挂到请求上下文，供提交面定档（运行期改不动）。
//
// ★ 令牌值**五不进**：本件不打印、不落库、不进 URL —— 日志只由签发/改档面
// 打 `🔑 token <短 id> class=<档>`。
//
// 例外面只有一处：`isPublicRead` 的公开读闭集（清单豁免，逐条写理由）。
func AuthMiddleware(token string, registries ...*TokenRegistry) func(http.Handler) http.Handler {
	var registry *TokenRegistry
	if len(registries) > 0 {
		registry = registries[0]
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// 只拦截 /api/* 路径
			if len(r.URL.Path) < 4 || r.URL.Path[:4] != "/api" {
				next.ServeHTTP(w, r)
				return
			}

			// 公开读闭集：免令牌（只 GET/HEAD，且逐条在册）
			if isPublicRead(r.URL.Path, r.Method) {
				next.ServeHTTP(w, r)
				return
			}

			// 检查 X-Auth-Token 头
			authToken := r.Header.Get("X-Auth-Token")
			if authToken == "" {
				// 多语言 L4（2026-09-11）：带分类码（message 不变——双写期）
				writeErrorCode(w, http.StatusUnauthorized, "AUTH_TOKEN_MISSING", "缺少认证令牌 (X-Auth-Token header required)")
				return
			}
			if authToken != token {
				// ② 登记册令牌：摘要在册 ⇒ 放行，并把**签发时冻结的档**带进上下文。
				if registry != nil {
					if rec, ok := registry.Lookup(authToken); ok {
						next.ServeHTTP(w, withTokenClass(r, rec.Class))
						return
					}
				}
				writeErrorCode(w, http.StatusForbidden, "AUTH_TOKEN_INVALID", "认证令牌无效")
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}
