package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Mr2109/zerg-swarm/core/internal/cocoon"
)

// cmdCocoonUpgradePlan 实现 cocoon upgrade-plan <app> 命令
func cmdCocoonUpgradePlan(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) != 1 {
		fmt.Fprintf(stderr, "%s: 用法: zerg cocoon upgrade-plan <app_id>\n", progName)
		return exitUsage
	}

	appID := inv.args[0]
	if !cocoonValidID(appID) {
		fmt.Fprintf(stderr, "%s: 应用 id 不合法：%q\n", progName, appID)
		return exitUsage
	}

	// 读取应用配置
	appPath := filepath.Join(cocoonRoot(), "apps", appID, "app.json")
	data, err := os.ReadFile(appPath)
	if err != nil {
		if os.IsNotExist(err) {
			fmt.Fprintf(stderr, "%s: 应用 %q 不存在（%s）\n", progName, appID, appPath)
			return exitFail
		}
		fmt.Fprintf(stderr, "%s: 读取应用配置失败：%v\n", progName, err)
		return exitFail
	}

	var app cocoon.App
	if err := json.Unmarshal(data, &app); err != nil {
		fmt.Fprintf(stderr, "%s: 解析应用配置失败：%v\n", progName, err)
		return exitFail
	}

	// 构建升级计划
	apps := []cocoon.App{app}
	plan, err := cocoon.BuildUpgradePlan(apps)
	if err != nil {
		fmt.Fprintf(stderr, "%s: 构建升级计划失败：%v\n", progName, err)
		return exitFail
	}

	// 验证计划
	if err := cocoon.ValidatePlan(plan); err != nil {
		fmt.Fprintf(stderr, "%s: 升级计划验证失败：%v\n", progName, err)
		return exitFail
	}

	// 输出计划
	output, err := json.MarshalIndent(plan, "", "  ")
	if err != nil {
		fmt.Fprintf(stderr, "%s: 序列化计划失败：%v\n", progName, err)
		return exitFail
	}

	fmt.Fprintln(stdout, string(output))
	return exitOK
}

