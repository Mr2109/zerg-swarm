package main

import (
	"fmt"
	"io"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// family_job —— job 族实现（治本：把「跑命令」从同步等待改成提交任务）。
// 为什么需要：对话执行命令有 120s 硬上限，长验证命令永远被腰斩且拿不到输出。

func cmdJobStart(inv *invocation, stdout, stderr io.Writer) int {
	args := inv.args
	for len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	if len(args) == 0 {
		inv.setErr("usage", "job_missing_command", "缺命令：zerg job start -- <cmd> [args...]")
		return exitUsage
	}

	now := time.Now()
	jobID := fmt.Sprintf("job-%s-%s",
		now.Format("20060102-150405"),
		randomSuffix(4),
	)

	jobDir := filepath.Join(stateDirOf(), "jobs", jobID)
	if err := os.MkdirAll(jobDir, 0755); err != nil {
		inv.setErr("failed", "job_dir_create_failed", fmt.Sprintf("建 jobs 目录失败: %v", err))
		return exitFail
	}

	// ★ 2026-11-04（门73 面④）：`--label` 真读并落盘（证据件 label.txt），不是只写在 usage 里。
	if label := inv.flagVal("--label"); label != "" {
		_ = os.WriteFile(filepath.Join(jobDir, "label.txt"), []byte(label+"\n"), 0644)
	}
	cmdPath := filepath.Join(jobDir, "cmd.txt")
	if err := os.WriteFile(cmdPath, []byte(strings.Join(args, " ")+"\n"), 0644); err != nil {
		inv.setErr("failed", "job_cmd_write_failed", fmt.Sprintf("写 cmd.txt 失败: %v", err))
		return exitFail
	}

	logPath := filepath.Join(jobDir, "out.log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		inv.setErr("failed", "job_log_open_failed", fmt.Sprintf("打开 out.log 失败: %v", err))
		return exitFail
	}

	// 子进程 stdout/stderr 直写 out.log；shell 退出码写入 rc.txt。
	shellCmd := fmt.Sprintf("%s; echo $? > %s",
		strings.Join(shellQuote(args), " "),
		shellQuote([]string{filepath.Join(jobDir, "rc.txt")}),
	)
	cmd := exec.Command("sh", "-c", shellCmd)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := cmd.Start(); err != nil {
		logFile.Close()
		inv.setErr("failed", "job_spawn_failed", fmt.Sprintf("起子进程失败: %v", err))
		return exitFail
	}

	pidPath := filepath.Join(jobDir, "pid.txt")
	if err := os.WriteFile(pidPath, []byte(fmt.Sprintf("%d\n", cmd.Process.Pid)), 0644); err != nil {
		logFile.Close()
		inv.setErr("failed", "job_pid_write_failed", fmt.Sprintf("写 pid.txt 失败: %v", err))
		return exitFail
	}
	logFile.Close()

	fmt.Fprintf(stdout, "job 已提交 %s（日志 %s）\n", jobID, logPath)
	return exitOK
}

// ---------- 2) cmdJobStatus ----------

func cmdJobStatus(inv *invocation, stdout, stderr io.Writer) int {
	// ★ 2026-11-04（门73 面④）：`--id` 是名表内的取值旗标 ⇒ 必须真读（位置参数留作兜底）。
	jobID := inv.flagVal("--id")
	if jobID == "" {
		jobID = jobFirstArg(inv.args)
	}
	if jobID == "" {
		inv.setErr("usage", "job_missing_id", "用法：zerg job status <job id>")
		return exitUsage
	}
	jobDir := filepath.Join(stateDirOf(), "jobs", jobID)
	rcPath := filepath.Join(jobDir, "rc.txt")

	if _, err := os.Stat(rcPath); err == nil {
		data, _ := os.ReadFile(rcPath)
		fmt.Fprintf(stdout, "已退出 rc=%s\n", strings.TrimSpace(string(data)))
		return exitOK
	}

	pidStr := readFirstLine(filepath.Join(jobDir, "pid.txt"))
	if pidStr == "" {
		inv.setErr("failed", "job_unknown_no_pid", "未知（pid.txt 缺失）")
		return exitFail
	}
	pid, err := strconv.Atoi(strings.TrimSpace(pidStr))
	if err != nil {
		inv.setErr("failed", "job_unknown_bad_pid", "未知（pid.txt 内容无效）")
		return exitFail
	}

	if err := syscall.Kill(pid, 0); err == nil {
		fmt.Fprintln(stdout, "运行中")
		return exitOK
	}

	// 缺 rc.txt 且 pid 不在：不假绿。
	inv.setErr("failed", "job_unknown_gone", "未知（进程已不在）")
	return exitFail
}

// ---------- 3) cmdJobResult ----------

func cmdJobResult(inv *invocation, stdout, stderr io.Writer) int {
	// ★ 2026-11-04（门73 面④）：`--id` 是名表内的取值旗标 ⇒ 必须真读（位置参数留作兜底）。
	jobID := inv.flagVal("--id")
	if jobID == "" {
		jobID = jobFirstArg(inv.args)
	}
	if jobID == "" {
		inv.setErr("usage", "job_missing_id", "用法：zerg job result <job id> [--tail N]")
		return exitUsage
	}
	jobDir := filepath.Join(stateDirOf(), "jobs", jobID)
	rcPath := filepath.Join(jobDir, "rc.txt")
	logPath := filepath.Join(jobDir, "out.log")

	if _, err := os.Stat(rcPath); err != nil {
		inv.setErr("failed", "job_result_not_finished", "还没跑完（无 rc.txt）")
		return exitFail
	}

	rcData, _ := os.ReadFile(rcPath)
	fmt.Fprintf(stdout, "rc=%s\n", strings.TrimSpace(string(rcData)))

	tail := 20
	if v := inv.flagVal("--tail"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			tail = n
		}
	}

	data, err := os.ReadFile(logPath)
	if err != nil {
		if !os.IsNotExist(err) {
			inv.setErr("failed", "job_result_read_failed", fmt.Sprintf("读 out.log 失败: %v", err))
			return exitFail
		}
	} else {
		lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
		if len(lines) > tail {
			lines = lines[len(lines)-tail:]
		}
		if len(lines) > 0 {
			fmt.Fprintln(stdout, "----- out.log -----")
			fmt.Fprintln(stdout, strings.Join(lines, "\n"))
		}
	}
	return exitOK
}

// randomSuffix —— n 位十六进制后缀（job id 去重；不需要密码学强度）。
func randomSuffix(n int) string {
	const hexs = "0123456789abcdef"
	b := make([]byte, n)
	for i := range b {
		b[i] = hexs[rand.Intn(len(hexs))]
	}
	return string(b)
}

// jobFirstArg —— 取第一个位置参数（跳过 "--"）。
func jobFirstArg(a []string) string {
	for _, v := range a {
		if v == "--" {
			continue
		}
		if v != "" {
			return v
		}
	}
	return ""
}

// shellQuote —— 把一串 argv 包成 shell 可用的单引号形式（内部 ' → '\”）。
func shellQuote(args []string) []string {
	out := make([]string, 0, len(args))
	for _, a := range args {
		q := "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		out = append(out, q)
	}
	return out
}

// readFirstLine —— 读一件的第一行（读不到 ⇒ 空串）。
func readFirstLine(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	line := string(b)
	if i := strings.IndexByte(line, '\n'); i >= 0 {
		line = line[:i]
	}
	return strings.TrimSpace(line)
}
