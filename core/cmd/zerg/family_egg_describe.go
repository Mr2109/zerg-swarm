// family_egg_describe.go —— `zerg egg describe <蛋件>`：打印蛋内**技能书**。
//
// 设计依据：设计稿 §25（蛋即技能，契约的读者是 AI 助理）、§29（技能书分层：蛋内底本＋本机 overlay）、
// §36.3（对齐 MCP `io.modelcontextprotocol/skills` 的 `skills/list` 形状）。
//
// 口径：
//   - 只读**蛋内**底本（`extra.skill`，打包时从 SKILL.md 压入），不挂载、不执行；
//   - 输出形状对齐 `skills/list` 的单条：{uri, frontmatter, resources[{uri,digest,size}], skill}；
//   - 本机 overlay（~/.zerg/skills/<model_sha>/overlay.json）**本版不做**，留 `overlay` 键为 null 占位。
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

// eggDescribeView —— 给助理的那一份（`skills/list` 同形）。
type eggDescribeView struct {
	URI         string           `json:"uri"`
	Egg         string           `json:"egg"`
	Layout      any              `json:"layout,omitempty"`
	Name        string           `json:"name,omitempty"`
	Summary     string           `json:"summary,omitempty"`
	SHA256      string           `json:"sha256,omitempty"`
	Size        int              `json:"size,omitempty"`
	Markdown    string           `json:"markdown,omitempty"`
	Resources   []map[string]any `json:"resources,omitempty"`
	Overlay     any              `json:"overlay"`
	NoSkillBook bool             `json:"no_skill_book,omitempty"`
}

// cmdEggDescribe —— `zerg egg describe <蛋件路径> [--json]`
//
// ★ 正式命令，不是 `egg info` 的旗标附庸：技能书是**独立的一等概念**（读者是助理，不是人），
// 藏进 info 的开关里会让帮助面与命令树都表达不出它。
func cmdEggDescribe(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
	}
	if len(inv.args) != 1 {
		eggUsageErr(inv, stderr, "要且只要**一个**蛋件路径（例：`zerg egg describe /data/models/zerg-eggs/x.egg`）")
		return exitUsage
	}
	path := strings.TrimSpace(inv.args[0])
	jsonGiven := inv.jsonGiven
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		fmt.Fprintf(stderr, "%s: 不是可读的蛋件：%s（%v）\n", progName, path, err)
		return exitUsage
	}

	extra, err := eggReadTableExtra(path)
	if err != nil {
		fmt.Fprintf(stderr, "%s: 读蛋段表失败：%v\n", progName, err)
		return exitFail
	}
	view := eggDescribeView{URI: "skill://" + strings.TrimSuffix(stBase(path), ".egg"), Egg: path, Overlay: nil}
	if sk, ok := extra["skill"].(map[string]any); ok {
		if v, ok := sk["name"].(string); ok {
			view.Name = v
			view.URI = "skill://" + v
		}
		if v, ok := sk["summary"].(string); ok {
			view.Summary = v
		}
		if v, ok := sk["sha256"].(string); ok {
			view.SHA256 = v
		}
		if v, ok := sk["size"].(float64); ok {
			view.Size = int(v)
		}
		if v, ok := sk["markdown"].(string); ok {
			view.Markdown = v
		}
		view.Resources = []map[string]any{{
			"uri":    "skill://" + view.Name + "/SKILL.md",
			"digest": view.SHA256,
			"size":   view.Size,
		}}
	} else {
		view.NoSkillBook = true
	}

	if jsonGiven {
		b, _ := json.MarshalIndent(view, "", "  ")
		fmt.Fprintln(stdout, string(b))
		return exitOK
	}
	if view.NoSkillBook {
		fmt.Fprintf(stdout, "蛋：%s\n（无技能书：打包时源目录没有 SKILL.md / skill.json）\n", path)
		return exitOK
	}
	fmt.Fprintf(stdout, "蛋：%s\n  技能：%s\n  摘要：%s\n  sha256=%s · %d 字节\n", path, view.Name, view.Summary, view.SHA256, view.Size)
	if strings.TrimSpace(view.Markdown) != "" {
		fmt.Fprintf(stdout, "\n—— 技能书正文 ——\n%s\n", view.Markdown)
	}
	return exitOK
}

func stBase(p string) string {
	if i := strings.LastIndexAny(p, "/\\"); i >= 0 {
		return p[i+1:]
	}
	return p
}

// eggReadTableExtra —— 读蛋的尾段表并取出顶层 `extra`（v2/v3 通用；不解载荷、不挂载）。
func eggReadTableExtra(path string) (map[string]any, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	slot, err := zegV2PickSlot(f)
	if err != nil {
		return nil, err
	}
	if slot.TableLen <= 0 || slot.TableLen > zegV2TableMaxBytes {
		return nil, fmt.Errorf("段表长度异常：%d", slot.TableLen)
	}
	buf := make([]byte, slot.TableLen)
	if _, err := f.ReadAt(buf, slot.TableOff); err != nil {
		return nil, fmt.Errorf("读段表失败：%w", err)
	}
	var top map[string]any
	if err := json.Unmarshal(buf, &top); err != nil {
		return nil, fmt.Errorf("段表解析失败：%w", err)
	}
	if ex, ok := top["extra"].(map[string]any); ok {
		return ex, nil
	}
	return map[string]any{}, nil
}
