// cmdtable_search.go —— `zerg search` 族：全设备搜索（按名 / 按内容），只读、危险档 0。
package main

func cmdtable_search() []*command {
	return []*command{
		{
			path:     []string{"search", "files"},
			kind:     "SearchFiles",
			arity:    "any", // 基数真源在 posarity.go（posArityDecl）⇒ 命令表只声明 any
			summary:  "按**文件名/路径**找件（全设备 · 只读）：<片段> 或 glob（`*.gguf`）；根受可读根约束（仓根 + 状态目录 + <state>/readable-roots.txt）· `--timeout` 超预算 ⇒ rc=8 不给结论（✗ 不冒充「没有」）",
			usage:    "zerg search files <片段或 glob> [--path <根>] [--count | --files-only] [--order modified] [--limit <N>] [--offset <N>] [--timeout <秒>] [--json <字段>]",
			args:     []string{"模式（子串或 glob）"},
			fields:   []string{"kind", "root", "pattern", "scanned", "hits", "result"},
			endpoint: "",
			run:      cmdSearchFiles,
		},
		{
			path:     []string{"search", "content"},
			kind:     "SearchContent",
			arity:    "any", // 同上
			summary:  "按**内容**搜（任意文本件 · 不只代码类 · 只读）：优先 `rg`，无 rg 回落自带遍历；`--glob` 收窄；超预算 rc=8 不给结论",
			usage:    "zerg search content <正则> [--path <根>] [--glob <模式>] [--ctx <N>] [--count | --files-only] [--order modified] [--limit <N>] [--offset <N>] [--timeout <秒>] [--json <字段>]",
			args:     []string{"正则"},
			fields:   []string{"kind", "root", "pattern", "scanned", "hits", "result"},
			endpoint: "",
			run:      cmdSearchContent,
		},
	}
}
