package engine

import (
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"strings"
	"time"
)

// Probe 按引擎定义的 ready 规格判定「起来了且能服务」。
//
// 为什么不能只看端口通：历史上撞过「进程在、端口也应答、一生成就崩」（rocm prefill failed）。
// 所以 http 档判的是**状态码**，tcp 档只判**能否建连**（用于没有 HTTP 面的引擎），
// cmd 档交给引擎自己的探针命令（有的运行时只提供 CLI 自检）。
//
// 三态纪律：返回 nil = 就绪；返回 error = **明确不就绪**（带原因）。
// 不返回「判不了」——判不了的情形在这里一律当不就绪（宁可多等一轮，不要放一个坏进程出去）。
func Probe(spec *EngineSpec, c PlaceholderCtx, timeout time.Duration) error {
	if spec == nil {
		return fmt.Errorf("引擎定义为空")
	}
	if err := spec.Validate(); err != nil {
		return err
	}
	if timeout <= 0 {
		timeout = time.Duration(spec.Ready.TimeoutS) * time.Second
	}
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	deadline := time.Now().Add(timeout)

	var lastErr error
	for {
		lastErr = probeOnce(spec, c)
		if lastErr == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("引擎 %s 在 %s 内未就绪：%w", spec.ID, timeout, lastErr)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// probeOnce 单次探测（不重试）。
func probeOnce(spec *EngineSpec, c PlaceholderCtx) error {
	raw := strings.TrimSpace(spec.Ready.URL)
	if raw == "" {
		return fmt.Errorf("ready.url 为空")
	}
	target, err := c.ExpandString(raw)
	if err != nil {
		return fmt.Errorf("ready.url 展开失败：%w", err)
	}
	switch spec.Ready.Kind {
	case ReadyHTTP:
		return probeHTTP(target, spec.Ready.ExpectStatus)
	case ReadyTCP:
		return probeTCP(target)
	case ReadyCmd:
		// cmd 档：url 字段被当作命令模板用（同一个占位符真值表）。
		return probeExec(target)
	default:
		return fmt.Errorf("未知 ready.kind %q", spec.Ready.Kind)
	}
}

func probeHTTP(url string, expect int) error {
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return fmt.Errorf("GET %s 失败：%w", url, err)
	}
	defer resp.Body.Close()
	if expect > 0 && resp.StatusCode != expect {
		return fmt.Errorf("GET %s 返回 %d，期望 %d", url, resp.StatusCode, expect)
	}
	if expect == 0 && (resp.StatusCode < 200 || resp.StatusCode >= 300) {
		return fmt.Errorf("GET %s 返回 %d（期望 2xx）", url, resp.StatusCode)
	}
	return nil
}

func probeTCP(addr string) error {
	conn, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		return fmt.Errorf("连不上 %s：%w", addr, err)
	}
	_ = conn.Close()
	return nil
}

func probeExec(cmdline string) error {
	parts := strings.Fields(cmdline)
	if len(parts) == 0 {
		return fmt.Errorf("ready.kind=cmd 但命令为空")
	}
	out, err := exec.Command(parts[0], parts[1:]...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("探针命令 %q 失败：%w（输出：%s）", cmdline, err, strings.TrimSpace(string(out)))
	}
	return nil
}
