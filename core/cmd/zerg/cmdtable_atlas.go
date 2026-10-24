package main

// 命令表 · atlas 族（代码脉络 · 只读）

func cmdtable_atlas() []*command {
	return []*command{
		{
			path:    []string{"atlas", "map"},
			summary: "只读：输出代码图谱的 schema、根节点、提交、生成时间、节点、边与统计信息。",
			usage:   "zerg atlas map [--json <字段>]",
			fields:  []string{"schema", "root", "commit", "generated_at", "nodes", "edges", "stats"},
			args:    []string{"无需参数，直接输出完整图谱概览。"},
			arity:   "none",
			kind:    "AtlasMap",
			run:     cmdAtlasMap,
		},
		{
			path:    []string{"atlas", "show"},
			summary: "只读：按符号或 件:行 输出定义、引用、调用方与被调用方。",
			usage:   "zerg atlas show <符号|件:行> [--json <字段>]",
			fields:  []string{"def", "refs", "callers", "callees"},
			args:    []string{"<符号|件:行> 指定要查询的代码符号或位置。"},
			arity:   "exact(1)",
			kind:    "AtlasShow",
			run:     cmdAtlasShow,
		},
	}
}
