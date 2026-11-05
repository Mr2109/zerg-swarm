package main

// cmdtable_job —— job 族：把「跑命令」从同步等待改成提交任务（治本：外层超时与本族无关）。
//
// 为什么需要它：对话执行一条命令有 120s 硬上限，而 `go test` 跑大包动辄 3–5 分钟
// ⇒ 同步形态下永远被腰斩、连一行输出都拿不到。改成本族后 start 立刻返回，结果靠 status/result 取。
func cmdtable_job() []*command {
	return []*command{
		{
			path:    []string{"job", "start"},
			summary: "提交一条命令到后台跑：立刻返回 job id（不阻塞）· 结果落 <状态目录>/jobs/<id>/{cmd.txt,out.log,rc.txt}",
			usage:   "zerg job start -- <命令…> [--label <标签>]",
			arity:   "any",
			args:    []string{"--label"},
			run:     cmdJobStart,
		},
		{
			path:    []string{"job", "status"},
			summary: "查 job 状态：运行中 / 已退出 rc=N / 进程已不在（不假绿）",
			usage:   "zerg job status --id <job id>",
			arity:   "none",
			args:    []string{"--id"},
			run:     cmdJobStatus,
		},
		{
			path:    []string{"job", "result"},
			summary: "取 job 结果：rc + 末 N 行输出 + 日志件路径",
			usage:   "zerg job result --id <job id> [--tail <N>]",
			arity:   "none",
			args:    []string{"--id", "--tail"},
			run:     cmdJobResult,
		},
	}
}
