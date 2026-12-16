package chat

// chat_tool_zergcmd_cwd_test.go —— 2026-12-12 三路实测：模型不给 cwd 时必须落在工作区。
//
// 病：`zergCmdCwd` 在没给 cwd 时返回空串 ⇒ 子进程继承主控 cwd（主仓 `/Users/ms01/00Zerg`）
// ⇒ 被「cwd 路径不在工作区」闸拒执。lane A/B/D 三路全卡在这：任务树已建好，trace 事件恒 0。

import (
	"testing"
)

func TestZergCmdCwdDefaultsToWorkDir(t *testing.T) {
	wd := t.TempDir()

	got, why := zergCmdCwd(map[string]any{}, wd)
	if why != "" {
		t.Fatalf("不给 cwd 不该拒执，实得 %q", why)
	}
	if got != wd {
		t.Fatalf("不给 cwd 必须默认落到工作区 %q，实得 %q", wd, got)
	}

	// 显式 "." 仍按工作区解析（相对路径口径不变）
	got2, why2 := zergCmdCwd(map[string]any{"cwd": "."}, wd)
	if why2 != "" || got2 != wd {
		t.Fatalf("cwd=\".\" 应解析成 %q，实得 %q / %q", wd, got2, why2)
	}
}

func TestZergCmdCwdNoWorkDirStaysEmpty(t *testing.T) {
	// 没有工作区（纯对话、无树）⇒ 保持旧行为：空串，交给上层默认
	got, why := zergCmdCwd(map[string]any{}, "")
	if why != "" || got != "" {
		t.Fatalf("无工作区时应保持空串，实得 %q / %q", got, why)
	}
}
