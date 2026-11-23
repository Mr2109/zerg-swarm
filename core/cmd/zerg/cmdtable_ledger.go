package main

// 命令表 · ledger 族（待签账 CLI）

func cmdtable_ledger() []*command {
	return []*command{
		{
			path:    []string{"ledger", "add"},
			summary: "给待签账加一条（四段必填：need/how/blocks/due；缺 flag 退 2）",
			usage:   "zerg ledger add --need <句> --how <句> --blocks <句> --due <日期> [--id <id>] [--json <字段>]",
			arity:   "none",
			kind:    "LedgerAdd",
			args:    []string{"（不收位置参数：need/how/blocks/due 全部走旗标）"},
			fields:  []string{"id", "need", "how", "blocks", "due", "state", "signed_by", "at"},
			run:     cmdLedgerAdd,
		},
		{
			path:    []string{"ledger", "list"},
			summary: "列待签账（默认按 Due 升序；--overdue 只列过期项；过期项标逾期）",
			usage:   "zerg ledger list [--overdue] [--json <字段>]",
			arity:   "none",
			kind:    "LedgerList",
			args:    []string{"（不收位置参数：--overdue 只列过期）"},
			fields:  []string{"id", "need", "how", "blocks", "due", "state", "signed_by", "at", "overdue"},
			run:     cmdLedgerList,
		},
	}
}
