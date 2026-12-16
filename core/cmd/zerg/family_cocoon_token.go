package main

// family_cocoon_token.go — cocoon app token issue / verify（O36 应用令牌的 CLI 面）。
//
//	cocoon app token issue  <app_id> <version> <scope1,scope2>
//	cocoon app token verify <token> <app_id> <version> <action>   （越权 ⇒ 退 8）
//
// 真源：core/internal/cocoon/token.go（盘上只存 sha256(token)）。
// 参数走位置形（不用 --version/--action 这类旗标：--version 是全局布尔旗，且新旗标要过门73 登记）。

import (
	"fmt"
	"io"
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/cocoon"
)

// cmdCocoonAppTokenIssue — 发一枚令牌（明文只打这一次）。
func cmdCocoonAppTokenIssue(inv *invocation, stdout, stderr io.Writer) int {
	tail := cocoonAppTail(inv)
	if len(tail) < 3 {
		fmt.Fprintf(stderr, "%s: 用法: zerg cocoon app token issue <app_id> <version> <scope1,scope2>\n", progName)
		return exitUsage
	}
	if len(tail) != 3 {
		fmt.Fprintf(stderr, "%s: 参数多了（收到 %d 个）⇒ 退码 2\n", progName, len(tail))
		return exitUsage
	}
	appID, version := tail[0], tail[1]
	if !cocoon.ValidAppID(appID) {
		fmt.Fprintf(stderr, "%s: 应用 id 不合法：%q（只许 [a-z0-9-]）\n", progName, appID)
		return exitUsage
	}
	var scope []string
	for _, s := range strings.Split(tail[2], ",") {
		if s = strings.TrimSpace(s); s != "" {
			scope = append(scope, s)
		}
	}
	tok, err := cocoon.IssueToken(cocoonRoot(), appID, version, scope)
	if err != nil {
		inv.setErr("failed", "cocoon_token_issue", err.Error())
		fmt.Fprintf(stderr, "%s: 发令牌失败：%v\n", progName, err)
		return exitFail
	}
	fmt.Fprintf(stdout, "token: %s\n", tok)
	fmt.Fprintf(stdout, "app_id: %s · version: %s · scope: %s\n", appID, version, strings.Join(scope, ","))
	fmt.Fprintln(stdout, "（明文只显示这一次；盘上只存 sha256）")
	return exitOK
}

// cmdCocoonAppTokenVerify — 验令牌是否属于该 app/version 且有该 action 的权限。
func cmdCocoonAppTokenVerify(inv *invocation, stdout, stderr io.Writer) int {
	tail := cocoonAppTail(inv)
	if len(tail) != 4 {
		fmt.Fprintf(stderr, "%s: 用法: zerg cocoon app token verify <token> <app_id> <version> <action>\n", progName)
		return exitUsage
	}
	token, appID, version, action := tail[0], tail[1], tail[2], tail[3]
	err := cocoon.VerifyToken(cocoonRoot(), token, appID, version, action)
	if err == nil {
		fmt.Fprintf(stdout, "ok · app=%s version=%s action=%s\n", appID, version, action)
		return exitOK
	}
	if err == cocoon.ErrTokenForbidden {
		inv.setErr("blocked", "cocoon_token_forbidden", err.Error())
		fmt.Fprintf(stderr, "%s: 令牌被拒（越权或不存在）⇒ 退码 8\n", progName)
		return exitBlocked
	}
	inv.setErr("failed", "cocoon_token_verify", err.Error())
	fmt.Fprintf(stderr, "%s: 验令牌失败：%v\n", progName, err)
	return exitFail
}
