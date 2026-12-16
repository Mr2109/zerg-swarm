package main

// 命令表 · atlas 族（代码脉络 · 只读）

func cmdtable_atlas() []*command {
	return []*command{
		{
			path:    []string{"atlas", "map"},
			summary: "出代码图谱、调用图（只读：schema、根节点、提交、生成时间、节点、边与统计信息）",
			usage:   "zerg atlas map [--json <字段>]",
			fields:  []string{"schema", "root", "commit", "generated_at", "nodes", "edges", "stats"},
			args:    []string{"无需参数，直接输出完整图谱概览。"},
			arity:   "none",
			kind:    "AtlasMap",
			run:     cmdAtlasMap,
		},
		{
			path:    []string{"atlas", "dead"},
			kind:    "AtlasDead",
			summary: "找死码、没用到的代码（只读：三源驱动找候选 —— deadcode 可达性 · staticcheck U1000 · 登记面字面量，中间件落状态目录；本版只到 sources 阶段）",
			usage:   "zerg atlas dead [--stage <阶段>] [--profile <覆盖件>] [--base <修订>] [--cmd <命令>] [--json <字段>]",
			arity:   "none",
			args:    []string{"（不收位置参数：阶段走 --stage，默认 sources）"},
			fields:  []string{"schema", "stage", "stats", "items", "problems"},
			run:     cmdAtlasDead,
		},
		{
			path:    []string{"atlas", "show"},
			summary: "只读：按符号或 件:行 输出定义、引用、调用方与被调用方。",
			usage:   "zerg atlas show <符号|件:行> [--json <字段>]",
			fields:  []string{"def", "refs", "callers", "callees"},
			args:    []string{"<符号|件:行> 指定要查询的代码符号或位置。"},
			arity:   "any",
			kind:    "AtlasShow",
			run:     cmdAtlasShow,
		},
	}
}
