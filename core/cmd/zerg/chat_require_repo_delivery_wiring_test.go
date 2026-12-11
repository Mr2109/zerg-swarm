package main

import (
	"os"
	"strings"
	"testing"
)

// `chat ask --require-repo-delivery`（第四路「声明触发」）· 接线判据（2026-12-05 拍板）· 两态（修前 RED）
//
// 第四路原来只有一条触发路径：模型**自报**完成态落件（动词闭集 + 可解析进仓的路径）。
// 声明触发必须有客观入口：调用方显式说要落件 ⇒ 本轮零落件就是未交付。
// 判据锁四段不缺一环：命令表 usage → 布尔档解析 → 请求体字段 → 服务端置内核位。
// ✗ 不靠启发式（不猜模型"看起来像在交付"）。

func TestChatRequireRepoDeliveryWiring(t *testing.T) {
	read := func(path string) string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("读不到 %s（源码对拍）：%v", path, err)
		}
		return string(b)
	}

	usage := read("cmdtable_chat.go")
	if !strings.Contains(usage, "--require-repo-delivery") {
		t.Errorf("命令表 usage 缺 `--require-repo-delivery`（`chat ask --help` 读不到 ⇒ 机器面不可用）")
	}

	mainSrc := read("main.go")
	if !strings.Contains(mainSrc, `"--require-repo-delivery"`) {
		t.Errorf("main.go 布尔档清单缺 `--require-repo-delivery`（解析层不认 ⇒ 传了就当垃圾参数）")
	}
	if !strings.Contains(mainSrc, `case a == "--require-repo-delivery":`) {
		t.Errorf("解析面缺单列 case（门73 取数面按 `case a == \"--x\"` 逐条现读 ⇒ 合并串会被判「解析面不认」）")
	}

	fam := read("family_chat.go")
	if !strings.Contains(fam, `body["require_repo_delivery"] = true`) {
		t.Errorf("请求体没写字段 ⇒ 声明到不了服务端（只有 CLI 自己知道）")
	}

	api := read("../../internal/api/chat_handlers.go")
	if !strings.Contains(api, `json:"require_repo_delivery"`) {
		t.Errorf("服务端请求结构不认该字段 ⇒ 声明被静默丢掉")
	}
	if !strings.Contains(api, "RequireRepoDelivery: req.RequireRepoDelivery") {
		t.Errorf("内核位没被置上 ⇒ 声明链断在最后一环（判词仍只靠自报）")
	}
}
