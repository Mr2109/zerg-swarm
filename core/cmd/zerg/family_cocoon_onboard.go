package main

// family_cocoon_onboard.go — `cocoon onboard <dir>`：读 <dir>/cocoon.toml → 登记成应用
// （<cocoonRoot>/apps/<app_id>/app.json，真源见 core/internal/cocoon/app.go）。
//
//	cocoon onboard <dir> [--dry-run]
//
// 为什么这么写（2026-12-15 · 066000 退回重写）：上一版只校验 toml 存在、打印三条不存在的命令
// （app register / app write）⇒ 空壳。这版真 LoadSpec 解析、真 SaveApp 落 app.json，幂等（已登记不覆盖）。

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/cocoon"
)

func cmdCocoonOnboard(inv *invocation, stdout, stderr io.Writer) int {
	tail := cocoonAppTail(inv)
	var pos []string
	dryRun := false
	for _, a := range tail {
		switch {
		case a == "--dry-run":
			dryRun = true
		case strings.HasPrefix(a, "-"):
			fmt.Fprintf(stderr, "✗ 未知参数: %s\n", a)
			return exitUsage
		default:
			pos = append(pos, a)
		}
	}
	if len(pos) != 1 {
		fmt.Fprintf(stderr, "%s: 用法: zerg cocoon onboard <dir> [--dry-run]\n", progName)
		return exitUsage
	}
	dir := pos[0]
	spec, err := cocoon.LoadSpec(filepath.Join(dir, "cocoon.toml"))
	if err != nil {
		inv.setErr("failed", "cocoon_onboard_spec", err.Error())
		fmt.Fprintf(stderr, "%s: 读 cocoon.toml 失败：%v\n", progName, err)
		return exitFail
	}
	name := strings.TrimSpace(spec.Cocoon.Name)
	base := filepath.Base(strings.TrimRight(dir, "/"))
	if name == "" {
		name = base
	}
	// app_id 先取目录名（英文/稳定），不合法再退 name 化简。
	appID := onboardSanitize(base)
	if !cocoon.ValidAppID(appID) {
		appID = onboardSanitize(name)
	}
	if !cocoon.ValidAppID(appID) {
		fmt.Fprintf(stderr, "%s: 推导出的 app_id 不合法：%q（只许 [a-z0-9-]）⇒ 退码 2\n", progName, appID)
		return exitUsage
	}

	root := cocoonRoot()
	if old, err := cocoon.LoadApp(root, appID); err == nil && old != nil {
		fmt.Fprintf(stdout, "应用 %s 已登记（不覆盖）· app.json: %s\n", appID, cocoon.AppPath(root, appID))
		return exitOK
	}

	app := &cocoon.App{
		AppID:        appID,
		Title:        name,
		Repo:         dir,
		Branch:       "",
		KeepVersions: 3,
	}
	if dryRun || inv.dryRun {
		fmt.Fprintf(stdout, "（dry-run）将登记 app: %s <<< %s（title=%q keep_versions=3）\n", appID, cocoon.AppPath(root, appID), name)
		return exitOK
	}
	if err := cocoon.SaveApp(root, app); err != nil {
		inv.setErr("failed", "cocoon_onboard_save", err.Error())
		fmt.Fprintf(stderr, "%s: 写 app.json 失败：%v\n", progName, err)
		return exitFail
	}
	fmt.Fprintf(stdout, "已登记应用: %s\n", appID)
	fmt.Fprintf(stdout, "app.json: %s\n", cocoon.AppPath(root, appID))
	fmt.Fprintf(stdout, "下一步: zerg cocoon app show %s\n", appID)
	return exitOK
}

// onboarding 用的 id 化简：小写 → 非 [a-z0-9-] 换 - → 收重复 - → 去首尾 -。
func onboardSanitize(name string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(name) {
		ok := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		if ok {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}
