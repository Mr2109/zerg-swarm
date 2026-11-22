// family_chat_default.go —— `zerg chat default`：看/改**对话默认模型**（Mr2109 2026-11-23 定）。
//
// 口径（写死，见 core/internal/chatdefault）：
//   - 全系统只有一个对话默认模型，落 `<状态目录>/chat-default-model.json`；
//   - 改完**立刻生效**（读侧按 mtime+size 失效重读），不需要重启主控；
//   - 机器级默认（agent 的 default_pin / 注册表 default: true）已删除 —— 不再有"本机默认/edge-node 默认"。
//
// 优先级（对话建会话时 req.Model 为空才用到这里）：
//
//	请求显式 --model  >  本文件  >  env ZERG_CHAT_DEFAULT_MODEL / ZERG_AI_MODEL  >  网关 /v1/models（唯一才用）  >  内置兜底
//
// 本命令只动"本文件"这一格：无参 = 看（并如实报来源）；给模型名 = 写（D2，需 --yes）；--clear = 清掉。
package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/chatdefault"
)

// chatDefaultFields —— `--json` 可取字段。
var chatDefaultFields = []string{"model", "source", "path", "updated_at", "updated_by", "note"}

func cmdChatDefault(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr)
	}
	if inv.jsonGiven {
		if rc := validateSelected(inv, stderr, inv.path, inv.fields); rc != exitOK {
			return rc
		}
	}
	model := strings.TrimSpace(chatArgAt(inv, 0))
	clear := inv.hasFlag("--clear")
	if clear && model != "" {
		return chatReportErr(inv, stderr, "usage", "arg_conflict",
			fmt.Sprintf("`chat default` 同时给了模型名 %q 和 --clear（二选一：要么设、要么清）", model),
			exitCodeOf("usage"))
	}

	row := map[string]string{
		"model":      "",
		"source":     "",
		"path":       chatdefault.Path(),
		"updated_at": "",
		"updated_by": "",
		"note":       "",
	}

	switch {
	case clear:
		if !inv.yes {
			return chatReportErr(inv, stderr, "usage", "missing_yes",
				"`chat default --clear` 是写面（D2）⇒ 要 --yes 才清", exitCodeOf("usage"))
		}
		if err := chatdefault.Clear(); err != nil {
			fmt.Fprintf(stderr, "%s: 清除对话默认模型失败：%v\n", progName, err)
			return exitFail
		}
		row["source"] = "cleared"
	case model != "":
		if !inv.yes {
			return chatReportErr(inv, stderr, "usage", "missing_yes",
				fmt.Sprintf("`chat default %s` 是写面（D2）⇒ 要 --yes 才写（写完立刻生效，不用重启主控）", model),
				exitCodeOf("usage"))
		}
		by := strings.TrimSpace(os.Getenv("USER"))
		if by == "" {
			by = "cli"
		}
		if err := chatdefault.Write(model, by, ""); err != nil {
			fmt.Fprintf(stderr, "%s: 写对话默认模型失败：%v\n", progName, err)
			return exitFail
		}
		row["model"], row["source"] = model, "file"
		if s, ok := chatdefault.Read(); ok {
			row["updated_at"], row["updated_by"], row["note"] = s.UpdatedAt, s.UpdatedBy, s.Note
		}
	default:
		if s, ok := chatdefault.Read(); ok {
			row["model"], row["source"] = s.Model, "file"
			row["updated_at"], row["updated_by"], row["note"] = s.UpdatedAt, s.UpdatedBy, s.Note
		} else if v := strings.TrimSpace(os.Getenv("ZERG_CHAT_DEFAULT_MODEL")); v != "" {
			row["model"], row["source"] = v, "env:ZERG_CHAT_DEFAULT_MODEL"
		} else {
			row["source"] = "unset"
		}
	}

	if inv.jsonGiven {
		return selectJSON(stdout, stderr, inv, inv.path, chatDefaultFields, row)
	}
	if row["model"] == "" {
		fmt.Fprintf(stdout, "对话默认模型：未设（建会话不带 --model 时按 网关 live > 内置 解析）\n落点：%s\n", row["path"])
		if row["source"] == "cleared" {
			fmt.Fprintf(stdout, "已清除 %s —— 后续对话回落到 env / 网关 live / 内置\n", row["path"])
		}
		return exitOK
	}
	fmt.Fprintf(stdout, "对话默认模型：%s\n来源：%s\n落点：%s\n", row["model"], row["source"], row["path"])
	if row["updated_at"] != "" {
		fmt.Fprintf(stdout, "最后改动：%s · 由 %s\n", row["updated_at"], row["updated_by"])
	}
	if row["source"] != "file" {
		fmt.Fprintf(stdout, "提示：这不是文件里的值 —— 要固定请 `%s chat default <模型名> --yes`\n", progName)
	}
	return exitOK
}
