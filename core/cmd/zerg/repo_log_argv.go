package main

import "strings"

// repo_log_argv.go —— 判断「本次 argv 是不是 `zerg repo log …`」（GAP-20261126-09 收尾时的登记需要）。
//
// 为什么需要它：`repo log` 的 --since/--until/--author/--grep/--all/--merges/--first-parent
// 是**逐字交 git** 的透传旗标（family_repo_log.go 的 foreignFlag 允许表真收）。门73 要求
// 「用法串写了 ⇒ 解析面必须登记」，而给全局臂会让别的命令（如 `gap verify --all`）从 rc=2
// 放成 rc=8（实测过）。折中：只在**这条命令**上登记，判据 = argv 里前两个非旗标 token。
func isRepoLogArgv(argv []string) bool {
	var pos []string
	for _, a := range argv {
		if strings.HasPrefix(a, "-") {
			continue
		}
		pos = append(pos, a)
		if len(pos) == 2 {
			break
		}
	}
	return len(pos) == 2 && pos[0] == "repo" && pos[1] == "log"
}
