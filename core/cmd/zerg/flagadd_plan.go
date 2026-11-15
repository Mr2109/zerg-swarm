package main

// flagAddEdit 描述「给某命令加一个取值旗标」要改的一处。
// 只生成 Old/New 文本，不落盘、不读仓；是否已存在由下一片判断。
type flagAddEdit struct {
	File string // 相对仓根路径
	Kind string // "usage" / "args" / "valuename" / "parsecase"
	Old  string // 改前片段（可空 = 追加）
	New  string // 改后片段
}

// flagAddPlan 给出「给某命令加一个取值旗标」要改的 4 处（不落盘、不读仓）。
// cmdPath 例："work run"；flag 例："--zz-probe"；tableFile 例："core/cmd/zerg/cmdtable_work.go"。
func flagAddPlan(cmdPath, flag, tableFile string) []flagAddEdit {
	// ① usage：末尾追加 " [<flag> <值>]"
	usage := " [" + flag + " <值>]"
	// ② args：末尾追加 ", "<flag>""
	args := ", \"" + flag + "\""
	// ③ valuename：main.go 里 valueFlagName 的 switch，追加到既有 case 的末尾
	valuename := ", \"" + flag + "\""
	// ④ parsecase：main.go 里 case "--pkg", "--run": 追加
	parsecase := ", \"" + flag + "\""

	return []flagAddEdit{
		{File: tableFile, Kind: "usage", Old: "", New: usage},
		{File: tableFile, Kind: "args", Old: "", New: args},
		{File: "core/cmd/zerg/main.go", Kind: "valuename", Old: "", New: valuename},
		{File: "core/cmd/zerg/main.go", Kind: "parsecase", Old: "", New: parsecase},
	}
}
