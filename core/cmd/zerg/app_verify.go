// app_verify.go — `zerg cocoon app verify <id>`：读 apps/<id>/events.jsonl 校验哈希链。
//
// 任务 task-1797253184041336000 判据③：
//   - 读 <state>/cocoons/apps/<app_id>/events.jsonl；
//   - 调 cocoon.VerifyEvents 校验链；
//   - 不一致退 8（ErrEventsCorrupt）；一致退 0。
package main

import (
	"errors"
	"fmt"
	"path/filepath"

	"zerg/core/internal/cocoon"
)

// cmdCocoonAppVerify — 校验一个应用的事件流哈希链。
func cmdCocoonAppVerify(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("用法: zerg cocoon app verify <app_id>")
	}
	appID := args[0]

	// 解析事件流路径：走 cocoon 包的状态根约定。
	// TODO: 这里用占位符，实际应由 cocoon 包提供 AppEventsPath(appID) 或类似接口。
	// 暂时拼路径：<state>/cocoons/apps/<appID>/events.jsonl
	stateRoot := cocoonStateRoot()
	appDir := filepath.Join(stateRoot, "apps", appID)
	eventsPath := cocoon.EventsPath(appDir)

	// 校验链。
	n, err := cocoon.VerifyEvents(eventsPath)
	if err != nil {
		if errors.Is(err, cocoon.ErrEventsCorrupt) {
			return fmt.Errorf("应用 %q 事件流校验失败：%v", appID, err)
		}
		return err
	}

	fmt.Printf("应用 %q：事件流校验通过（%d 条）\n", appID, n)
	return nil
}

