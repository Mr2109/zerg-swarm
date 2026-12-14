// app_verify.go — `zerg cocoon app verify <id>`：读 apps/<id>/events.jsonl 校验哈希链。
//
// 判据：调 cocoon.VerifyEvents 校验链；不一致（ErrEventsCorrupt）退 8；一致退 0。
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Mr2109/zerg-swarm/core/internal/cocoon"
)

// cmdCocoonAppVerify — 校验一个应用的事件流哈希链（只读）。
func cmdCocoonAppVerify(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) != 1 {
		fmt.Fprintf(stderr, "%s: 用法: zerg cocoon app verify <app_id>（退码 %d）\n", progName, exitUsage)
		return exitUsage
	}
	appID := inv.args[0]
	if !cocoonValidID(appID) {
		fmt.Fprintf(stderr, "%s: 应用 id 不合法：%q（退码 %d）\n", progName, appID, exitUsage)
		return exitUsage
	}
	eventsPath := cocoon.EventsPath(filepath.Join(cocoonRoot(), "apps", appID))
	if _, err := os.Stat(eventsPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			fmt.Fprintf(stdout, "应用 %q：还没有事件流（%s）\n", appID, eventsPath)
			return exitOK
		}
		inv.setErr("failed", "cocoon_unreadable", err.Error())
		fmt.Fprintf(stderr, "%s: 读不了事件流 %s：%v ⇒ 退码 %d\n", progName, eventsPath, err, exitFail)
		return exitFail
	}
	n, err := cocoon.VerifyEvents(eventsPath)
	if err != nil {
		if errors.Is(err, cocoon.ErrEventsCorrupt) {
			inv.setErr("blocked", "cocoon_unreadable", err.Error())
			fmt.Fprintf(stderr, "%s: 应用 %q 事件流校验失败（哈希链断或被篡改）：%v ⇒ 退码 %d\n",
				progName, appID, err, exitBlocked)
			return exitBlocked
		}
		inv.setErr("failed", "cocoon_unreadable", err.Error())
		fmt.Fprintf(stderr, "%s: 校验事件流失败：%v ⇒ 退码 %d\n", progName, err, exitFail)
		return exitFail
	}
	fmt.Fprintf(stdout, "应用 %q：事件流校验通过（%d 条）\n", appID, n)
	return exitOK
}
