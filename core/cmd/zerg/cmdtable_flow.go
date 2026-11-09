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
			opened:  true,
			run:     cmdFlowReviewInput,
		},
	}
}
