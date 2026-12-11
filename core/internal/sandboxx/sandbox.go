package sandboxx

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Options 控制一次沙箱执行。
type Options struct {
	Root    string        // 仓根（git 仓库根目录）
	CID     string        // 意见 id，用于沙箱目录名
	Timeout time.Duration // 缺省 300s
	Allow   []string      // 额外允许的命令首词（缺省空）
}

// Result 一次沙箱执行的结果。
type Result struct {
	ExitCode int    // 退出码
	Stdout   string // stdout 落日志，此处回写合并尾部
	Stderr   string // 日志为 stdout/stderr 合并写入，此处回写合并尾部
	TimedOut bool   // 是否超时
	Violated bool   // 是否命中白名单拒绝 / 越界
	LogPath  string // 日志落点
}

// 白名单正则：首词 go。
var (
	whitelistGo = regexp.MustCompile(`^go$`)

	// 越界检测（尽力而为）：提交/推送、外联、写沙箱外路径。
	reGitPush = regexp.MustCompile(`\bgit\s+(commit|push)\b`)
	reNet     = regexp.MustCompile(`\b(curl|wget|nc)\b`)
	reRedir   = regexp.MustCompile(`>\s*(\S+)`)
)

const defaultTimeout = 300 * time.Second

// sandboxRoot 沙箱根：优先 ~/.zerg/state，其次系统临时目录。
func sandboxRoot() (string, error) {
	state := os.Getenv("HOME") + "/.zerg/state"
	if fi, err := os.Stat(state); err == nil && fi.IsDir() {
		return state, nil
	}
	if tmpl := os.TempDir(); tmpl != "" {
		return tmpl, nil
	}
	return "", fmt.Errorf("sandbox：无法确定临时目录（HOME 下无 .zerg/state 且 TMPDIR 为空）")
}

// pickFreePort 取一个空闲 TCP 端口：监听后关闭，再探测该端口无人监听。
func pickFreePort() (int, error) {
	for i := 0; i < 3; i++ {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			time.Sleep(50 * time.Millisecond)
			continue
		}
		port := ln.Addr().(*net.TCPAddr).Port
		ln.Close()

		conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 200*time.Millisecond)
		if err != nil {
			return port, nil // 连不上 ⇒ 无人监听 ⇒ 空闲
		}
		conn.Close()
		time.Sleep(20 * time.Millisecond) // 还能连上 ⇒ 被占用，重试
	}
	return 0, fmt.Errorf("sandbox：重试 3 次未取到空闲端口")
}

// resolveCID 归一化 CID，空则生成；只保留安全字符，避免目录穿越。
func resolveCID(c string) string {
	c = strings.TrimSpace(c)
	if c == "" {
		c = "sandbox-" + strconv.FormatInt(time.Now().UnixNano()%1000000, 10)
	}
	return regexp.MustCompile(`[^A-Za-z0-9._-]+`).ReplaceAllString(c, "_")
}

// buildDir 构造沙箱目录（git worktree 落点）。
func buildDir(opts Options) (string, error) {
	root, err := sandboxRoot()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "sandbox", resolveCID(opts.CID)), nil
}

// checkWorktree 确认仓根是一个可用的 git 仓库。
func checkWorktree(root string) error {
	if root == "" {
		return fmt.Errorf("sandbox：Options.Root 为空")
	}
	if _, err := os.Stat(root); err != nil {
		return fmt.Errorf("sandbox：无法访问仓根 %s：%v", root, err)
	}
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		return fmt.Errorf("sandbox：仓根 %s 不是 git 仓库（缺 .git）：%v", root, err)
	}
	return nil
}

// allowed 判断命令串是否命中白名单：
//   - 首词 go 且第二词是 test 或 build
//   - 首词 zerg 且第二词 work 且第三词 run 且含 --test
//   - 命中 opts.Allow 里的首词
func allowed(command string, allow []string) bool {
	toks := strings.Fields(command)
	if len(toks) == 0 {
		return false
	}
	first := toks[0]

	if whitelistGo.MatchString(first) && len(toks) >= 2 {
		if toks[1] == "test" || toks[1] == "build" {
			return true
		}
	}
	if first == "zerg" && len(toks) >= 3 && toks[1] == "work" && toks[2] == "run" {
		if strings.Contains(command, "--test") {
			return true
		}
	}
	for _, a := range allow {
		if a == first {
			return true
		}
	}
	return false
}

// violatedByPattern 越界检测（尽力而为）：
//   - 命令串出现 git commit / git push / curl / wget / nc
//   - 写入 Root 下非沙箱路径（绝对路径重定向落在仓内）
func violatedByPattern(command, root, sandboxDir string) bool {
	if reGitPush.MatchString(command) || reNet.MatchString(command) {
		return true
	}

	dir := filepath.Clean(root)
	sb := filepath.Clean(sandboxDir)

	for _, m := range reRedir.FindAllStringSubmatch(command, -1) {
		target := filepath.Clean(m[1])
		if target == "" || target == "-" {
			continue
		}
		// 相对路径默认相对沙箱工作目录，视为安全。
		if !filepath.IsAbs(target) {
			continue
		}
		// 写到沙箱目录内 ⇒ 安全。
		if rel, err := filepath.Rel(sb, target); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			continue
		}
		rel, err := filepath.Rel(dir, target)
		if err != nil {
			continue
		}
		if rel == "." || (!strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && rel != "..") {
			return true // 写到根目录或仓内子目录 ⇒ 越界
		}
	}
	return false
}

// logf 轻量日志输出（失败不阻塞执行）。
func logf(format string, args ...interface{}) {
	fmt.Fprintf(os.Stderr, "[sandbox] "+format+"\n", args...)
}

// readTail 读文件末尾 n 行（用于回写 Stdout/Stderr）。
func readTail(path string, n int) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	lines := strings.Split(string(data), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// Run 在 git worktree 沙箱中执行命令，受白名单与越界检测约束。
func Run(opts Options, command string) (Result, error) {
	var res Result
	if opts.Timeout == 0 {
		opts.Timeout = defaultTimeout
	}

	if err := checkWorktree(opts.Root); err != nil {
		return res, err
	}

	dir, err := buildDir(opts)
	if err != nil {
		return res, err
	}
	os.RemoveAll(dir) // worktree add 要求目标不存在

	// 白名单预检：未命中直接拒绝，不入 execute。
	if !allowed(command, opts.Allow) {
		res.Violated = true
		return res, fmt.Errorf("sandbox：命令未命中白名单，已拒绝执行：%s", command)
	}

	// 越界检测（尽力而为）。
	if violatedByPattern(command, opts.Root, dir) {
		res.Violated = true
		return res, fmt.Errorf("sandbox：命令触发越界检测，已拒绝执行：%s", command)
	}

	// ★ 2026-11-24 修：同 CID 复用会留下「已注册但目录已删」的陈旧 worktree ⇒ add 必失败。
	//   先 prune 清注册，再 add。
	_ = exec.Command("git", "-C", opts.Root, "worktree", "prune").Run()

	// 建立 git worktree。
	addCmd := exec.Command("git", "-C", opts.Root, "worktree", "add", "--detach", dir, "HEAD")
	addCmd.Env = os.Environ()
	if out, err := addCmd.CombinedOutput(); err != nil {
		return res, fmt.Errorf("sandbox：git worktree add 失败：%v\n%s", err, strings.TrimSpace(string(out)))
	}
	// 清理：末尾必跑，失败记 error 不静默。
	defer func() {
		if out, rerr := exec.Command("git", "-C", opts.Root, "worktree", "remove", "--force", dir).CombinedOutput(); rerr != nil {
			logf("worktree remove 失败：%v\n%s", rerr, strings.TrimSpace(string(out)))
		}
		os.RemoveAll(dir)
	}()

	// 端口隔离。
	port, err := pickFreePort()
	if err != nil {
		return res, fmt.Errorf("sandbox：取空闲端口失败：%v", err)
	}

	// 环境隔离：子进程 env。
	env := os.Environ()
	env = append(env, "ZERG_STATE_DIR="+filepath.Join(dir, "state"))
	env = append(env, "ZERG_PORT="+strconv.Itoa(port))

	ctx, cancel := context.WithTimeout(context.Background(), opts.Timeout)
	defer cancel()

	// ★ 2026-11-24 修：日志必须落在沙箱目录之外 —— 沙箱末尾 RemoveAll 会把证据一起删掉。
	logDir := filepath.Join(filepath.Dir(dir), "logs")
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		return res, fmt.Errorf("sandbox：创建日志目录失败：%v", err)
	}
	logPath := filepath.Join(logDir, resolveCID(opts.CID)+"-"+strconv.FormatInt(time.Now().UnixNano(), 10)+".log")
	logF, err := os.Create(logPath)
	if err != nil {
		return res, fmt.Errorf("sandbox：创建日志失败：%v", err)
	}
	defer logF.Close()

	// 执行：bash -lc，Dir=沙箱目录。
	cmd := exec.CommandContext(ctx, "bash", "-lc", command)
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdout = logF
	cmd.Stderr = logF

	if execErr := cmd.Run(); execErr != nil {
		if ctx.Err() == context.DeadlineExceeded {
			res.TimedOut = true
		}
		var exitErr *exec.ExitError
		if errors.As(execErr, &exitErr) {
			res.ExitCode = exitErr.ExitCode()
		}
	}

	res.LogPath = logPath
	res.Stdout = readTail(logPath, 8000)
	res.Stderr = res.Stdout
	return res, nil
}
