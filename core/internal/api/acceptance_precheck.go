package api

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// acceptance_precheck.go —— 提交面·判据预检（★ 2026-12-15 治本 #2）。
//
// 为什么：模型/人常把判据写成 `go test ./internal/cocoon -run Approval`，而任务树根没有
// go.mod（本仓 go.mod 在 core/）⇒ 入队后跑到验收才 rc=1（go.mod not found），任务
// 永久 paused（approval-gate-v3 实测）。提交时静态检查能把这类「目录/包路径错」挡在门外。
//
// 只做保守检查：非空且以 `go ` 开头的 test/build/vet 命令里的 ./ 包路径必须真实存在
// （在解析出的模块根下）。其它写法（cd core && …、test -e …、自然语言…）不动。

// AcceptancePrecheck 返回非空 = 拒收原因（含改写建议）。
func AcceptancePrecheck(workdir string, accs []string) string {
	if strings.TrimSpace(workdir) == "" {
		workdir = "."
	}
	root := goCheckDir(workdir, "go ") // 解析模块根（有 go.mod 或唯一子目录）
	if !fileExists(filepath.Join(root, "go.mod")) {
		// 找不到 Go 模块根（如单测 cwd 是 core/internal/api）⇒ 不做预检（保守，零误杀）
		return ""
	}
	for _, raw := range accs {
		ck := strings.TrimSpace(raw)
		if ck == "" || !strings.HasPrefix(ck, "go ") {
			continue
		}
		fs := strings.Fields(ck)
		if len(fs) < 3 {
			continue
		}
		switch fs[1] {
		case "test", "build", "vet":
		default:
			continue
		}
		for _, f := range fs[2:] {
			if strings.HasPrefix(f, "-") || !strings.HasPrefix(f, "./") && f != "." {
				continue
			}
			clean := strings.TrimSuffix(f, "/...")
			p := filepath.Join(root, clean)
			if _, err := os.Stat(p); err == nil {
				continue
			}
			// 常见写法错：把仓根相对路径（./core/internal/x）当模块内路径，或反之
			hint := ""
			if alt := filepath.Join(workdir, "core", clean); fileExists(alt) {
				hint = "；本仓 Go 模块在 core/，请写 `cd core && go " + strings.Join(fs[1:], " ") + "`"
			} else if alt2 := filepath.Join(root, "..", clean); fileExists(alt2) {
				hint = "；包在仓根下，当前 cwd 不是模块根：" + root
			}
			return fmt.Sprintf("acceptance 判据包路径不存在：%q（在模块根 %s 下找不到）%s", f, root, hint)
		}
	}
	return ""
}
