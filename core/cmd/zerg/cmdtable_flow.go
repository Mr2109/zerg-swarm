package main

// 命令表 · flow 族（V1 只有 `flow append`）。
//
// 纪律同其它 cmdtable_*.go：本文件只放**命令表条目**，实现逻辑在 family_flow.go。
func cmdtable_flow() []*command {
	return []*command{
		{
			path:    []string{"flow", "append"},
			kind:    "FlowAppend",
			summary: "在父件末尾追加步，落成新的 revision 件（父件一个字节不动 · 机检十九条先过再落）",
			usage:   flowAppendUsage,
			arity:   "exact(1)",
			args:    []string{"计划件（父件）"},
			fields:  []string{"path", "revision", "parent", "parent_digest", "steps", "plan_id"},
			danger: &dangerSpec{
				dangerD2,
				"计划件路径",
				"写**一份新** revision 件（落点 = 父件同目录 `<名>.rN.json`；父件不动）",
				"flow v0.7 §T5",
				false,
				dangerScopeUnknown, // 落点取决于父件位置：可能在仓内、也可能在仓外
			},
			opened: true,
			run:    cmdFlowAppend,
		},
		{
			path:    []string{"flow", "review-input"},
			kind:    "FlowReviewInput",
			summary: "生成异体审查的喂料件：系统现算产物 sha256、照抄回执、原样附机检判词（只读 · 不含提案者自述）",
			usage:   flowReviewInputUsage,
			arity:   arityAny,
			args:    []string{"计划件"},
			fields:  []string{"path", "plan_id", "revision", "bytes", "sha256"},
			danger: &dangerSpec{
				dangerD2,
				"输出件路径",
				"写**一份喂料件**（`--out <件>` 落点；默认当前工作目录）",
				"flow v0.7 §T5",
				false,
				dangerScopeUnknown, // 落点取决于 --out：可能在仓内、也可能在仓外
			},
			opened: true,
			run:    cmdFlowReviewInput,
		},
		{
			path:    []string{"flow", "review"},
			kind:    "FlowReview",
			summary: "起只读会话审一份计划：现算喂料件 → 模型只输出 JSON → 落审查件（交白卷落 unparsed · fail-closed）",
			usage:   flowReviewUsage,
			arity:   arityAny,
			args:    []string{"计划件"},
			fields:  []string{"path", "plan_id", "revision", "verdict", "session", "model", "machine"},
			danger:  &dangerSpec{dangerD2, "计划件路径", "写**一份审查件**（<状态目录>/plan-reviews/<PLAN>.<rev>.json）+ 起一次真实模型调用", "T6c", false, dangerScopeUnknown},
			opened:  true,
			run:     cmdFlowReview,
		},
		{
			path:    []string{"flow", "run"},
			kind:    "FlowRun",
			summary: "一条命令走完整条流：审查件缺就现审 → 交回 plan run（机检/验签/陈旧/消费/执行全复用）",
			usage:   flowRunUsage,
			arity:   arityAny,
			args:    []string{"计划件"},
			fields:  []string{"plan_id", "plan_path", "sig_path", "mode", "status", "rc", "output"},
			danger:  &dangerSpec{dangerD2, "计划件路径", "起一次只读会话现审（写审查件）+ 按已签计划逐步执行（每步 `/bin/sh -c`）", "T6d", false, dangerScopeUnknown},
			opened:  true,
			run:     cmdFlowRun,
		},
	}
}
