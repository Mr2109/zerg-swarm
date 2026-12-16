package loopcore

import (
	"path/filepath"
	"strings"
)

// repo_delivery.go —— 交付判的**第四路「仓内落件」**（GAP-20261203-01 · 2026-12-04）
//
// 为什么要有：第三路（`behaviorobs.IsWriteTool` 白名单 + `isWriteSubcommandCall`）只数
// 「有没有一次写成功」，**完全不看落点** ⇒ 写到 scratch / 任务目录 / state 文件也算「写过盘」，
// 交付判给 `delivered(ok)`，而仓内零落件（`git status` 无改动）。实测 2026-12-03 双路：
// 两路各 25 分钟、45+ 次工具全只读、仓内无改动，交付判照样 delivered(ok)。
//
// 口径（Mr2109 定的收口口径：落件比差只认 unified diff）：交付分两格记 ——
//   · 工具写成功次数（总，第三路，语义不变）
//   · **仓内落件次数**（第四路：落点解析到仓根之内才算）
//
// 只认显式路径参数（`path` 字段 / `--path` / `-p`）；解析不出 ⇒ false（✗ 不猜）。
// 相对路径按「工作目录 = 仓根」算（与 `claims_numbers.go` 的 `文件:行` 同尺）。

// writePathOf —— 解析写类调用的落点并绝对化（相对路径按工作目录=仓根算）；解析不出 ⇒ 空串（不猜）。
func writePathOf(args map[string]any, root string) string {
	if args == nil {
		return ""
	}
	root = strings.TrimRight(strings.TrimSpace(root), "/")
	p := strings.TrimSpace(strField(args, "path"))
	if p == "" {
		p = strings.TrimSpace(pathFromArgv(args))
	}
	if p == "" {
		p = writeSubcommandPositionalPath(args)
	}
	if p == "" {
		return ""
	}
	if strings.HasPrefix(p, "/") {
		abs, err := filepath.Abs(p)
		if err != nil {
			return ""
		}
		return abs
	}
	if root == "" {
		return p
	}
	// `..` 必须被清算：仓外的位置参数不许因为字面前缀被算成仓内落件
	return filepath.Clean(root + "/" + p)
}

// pathInsideRepo —— 落点是否在仓根之内（绝对路径逐字符前缀，不猜）。
func pathInsideRepo(p, root string) bool {
	root = strings.TrimRight(strings.TrimSpace(root), "/")
	if p == "" || root == "" {
		return false
	}
	return p == root || strings.HasPrefix(p, root+"/")
}

// writeTargetsInsideRepo —— 这次写类调用的落点是否在仓内。
func writeTargetsInsideRepo(args map[string]any, root string) bool {
	return pathInsideRepo(writePathOf(args, root), root)
}

// writeSubcommandPositionalPath —— zerg 写面动作的目标件是**第一个位置参数**（不是命名旗标）：
// `zerg fs write <件> ...` / `zerg dev edit --proposal … --file <件>`（后者靠 --file）。
// 只认这两个写面动作 ⇒ 读面（code show 等）的位置参数不算落件（✗ 不猜）。
func writeSubcommandPositionalPath(args map[string]any) string {
	toks := zergArgvTokens(args)
	if len(toks) < 2 || toks[0] != "zerg" {
		return ""
	}
	act := toks[1]
	if act == "fs" && len(toks) > 2 && toks[2] == "write" && len(toks) > 3 {
		return toks[3]
	}
	if act == "dev" && len(toks) > 2 && toks[2] == "edit" {
		for i := 3; i < len(toks); i++ {
			if toks[i] == "--file" && i+1 < len(toks) {
				return toks[i+1]
			}
		}
	}
	return ""
}

// zergArgvTokens —— 把一次 zerg 调用还原成 token 序列：command 串、argv 数组、argv 的 **JSON 串**
// 三种形态都认（2026-12-05 活面实测：工具面把 argv 传成 JSON 字符串 ⇒ 旧的两分支落空，写类调用被当非写）。
func zergArgvTokens(args map[string]any) []string {
	var toks []string
	if s, ok := args["command"].(string); ok && strings.TrimSpace(s) != "" {
		toks = strings.Fields(s)
	} else if s, ok := args["argv"].(string); ok {
		for _, tk := range strings.Fields(s) {
			tk = strings.Trim(tk, "[]\",'")
			if tk != "" {
				toks = append(toks, tk)
			}
		}
	}
	switch argv := args["argv"].(type) {
	case []any:
		for _, v := range argv {
			if s, ok := v.(string); ok {
				toks = append(toks, s)
			}
		}
	case []string:
		toks = append(toks, argv...)
	}
	return toks
}

// strField —— args 里某个字符串字段（取不到 ⇒ 空串，不猜）。
func strField(args map[string]any, key string) string {
	if v, ok := args[key].(string); ok {
		return v
	}
	return ""
}

// pathFromArgv —— 从 command 串或 argv 数组里找路径参数（只认 `--path` / `-p` / `path`）。
func pathFromArgv(args map[string]any) string {
	var toks []string
	if s, ok := args["command"].(string); ok {
		toks = append(toks, strings.Fields(s)...)
	}
	switch argv := args["argv"].(type) {
	case []any:
		for _, v := range argv {
			if s, ok := v.(string); ok {
				toks = append(toks, s)
			}
		}
	case []string:
		toks = append(toks, argv...)
	}
	for i, t := range toks {
		if (t == "--path" || t == "-p" || t == "path") && i+1 < len(toks) {
			return toks[i+1]
		}
	}
	return ""
}

// deliveryClaimVerbs —— 「完成态落件自报」的动词闭集（只认已经落了件，✗ 不认计划/建议/引用）。
var deliveryClaimVerbs = []string{
	"已写入", "已落件", "已落", "已改动", "已改", "已新增", "已创建", "已追加", "已补进",
}

// claimsAssertRepoDelivery —— 收尾正文是否**自报**「本会话把某个仓内件落了件」（GAP-20261203-01 第二半）。
//
// 口径（同一句内两件事同时成立，缺一不算）：
//
//	① 完成态动词（闭集，见上）
//	② 一个可解析的路径，且该路径解析到仓根之内
//
// ⇒ 纯引用（`见 core/x.go:12`）没有完成态动词 ⇒ 不误杀；有动词没路径 ⇒ 不猜（false）。
// 第四路的触发因此是客观口径（动词闭集 + 落点解析），✗ 不是启发式。
func claimsAssertRepoDelivery(content, root string) bool {
	if strings.TrimSpace(content) == "" || strings.TrimSpace(root) == "" {
		return false
	}
	for _, sent := range strings.FieldsFunc(content, func(r rune) bool {
		return r == '\n' || r == '。' || r == '；' || r == ';'
	}) {
		if !hasDeliveryClaimVerb(sent) {
			continue
		}
		for _, tok := range strings.Fields(sent) {
			p := strings.Trim(tok, "`\"'()（）,，。:：")
			if p == "" || !strings.Contains(p, "/") {
				continue
			}
			if i := strings.Index(p, ":"); i > 0 { // 去掉 `:行` 尾巴（引用形态最常见）
				p = p[:i]
			}
			if writeTargetsInsideRepo(map[string]any{"path": p}, root) {
				return true
			}
		}
	}
	return false
}

// hasDeliveryClaimVerb —— 句内是否出现完成态落件动词（闭集逐条，不模糊匹配）。
func hasDeliveryClaimVerb(s string) bool {
	for _, v := range deliveryClaimVerbs {
		if strings.Contains(s, v) {
			return true
		}
	}
	return false
}
