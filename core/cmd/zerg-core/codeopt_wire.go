package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/chat"
	"github.com/Mr2109/zerg-swarm/core/internal/codeopt"
)

// codeoptStateDir 取状态目录（与 GET /api/codeopt/status 同一口径）。
func codeoptStateDir() string {
	if v := os.Getenv("ZERG_STATE_DIR"); v != "" {
		return v
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".zerg", "state")
}

// codeoptRepoRoot 取仓根：ZERG_CODOPT_REPO 优先；否则由可执行件上溯（bin/zerg-core → 仓根）；再不行取 cwd。
func codeoptRepoRoot() string {
	if v := os.Getenv("ZERG_CODOPT_REPO"); v != "" {
		return v
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(filepath.Dir(exe))
		if _, err := os.Stat(filepath.Join(dir, "core", "go.mod")); err == nil {
			return dir
		}
	}
	wd, _ := os.Getwd()
	return wd
}

// masterURL 取主控自报地址（本机回环）。
//
// ★ 不能用 statepath.GatewayBaseURL()——那是**网关推理端口**（实测 8082），
//
//	不是主控 API 端口（8580）；用错端口拿到的是 404。
func masterURL() string {
	if v := os.Getenv("ZERG_MASTER_URL"); v != "" {
		return v
	}
	return "http://127.0.0.1:8580"
}

// ---- 设备优先取模（Mr2109 2026-12-11 定：不按模型挑，按空闲设备挑，设备上是什么模型就用什么）----

type fleetStatusResp struct {
	Machines map[string]struct {
		Active       int     `json:"active_requests"`
		GPU          float64 `json:"gpu_util"`
		Online       *bool   `json:"online"`
		Model        string  `json:"model"`         // 该机**当前加载**的模型
		Backend      string  `json:"backend"`       // llama-server / strata / …
		BackendState string  `json:"backend_state"` // idle_armed = 已加载且空闲
	} `json:"machines"`
}

type fleetLocksResp struct {
	Locks []struct {
		Machine string `json:"machine"`
		Model   string `json:"model"`
	} `json:"locks"`
}

// isNonChatModel 按名字排掉非对话模型（实测 mini-node-1 上 qwen3-embedding-4b 被选中后请求直接失败）。
func isNonChatModel(id string) bool {
	l := strings.ToLower(id)
	for _, k := range []string{"embedding", "embed-", "rerank", "whisper", "tts", "asr", "clip", "audio", "voice"} {
		if strings.Contains(l, k) {
			return true
		}
	}
	return false
}

// chatBackends 是**能对话**的后端闭集（实测 fleet 里出现的：llama-server / rustingstrata /
// ds4-server / strata-inkling）。`cmd-only` 这类是音频/工具模型，钉过去必 502。
// allowedMachines 是**我们自己的**机器白名单（Mr2109 2026-12-11 定：只有 pc01/pc02/Mr2109/edge-node）。
// 机群名册里还有 mini-node-1/mini-node-2 等别家机器 —— 扫描器不许占它们。
// 覆盖：ZERG_CODOPT_MACHINES="pc01,pc02,Mr2109,edge-node"
func allowedMachines() map[string]bool {
	def := []string{"pc01", "pc02", "Mr2109", "edge-node"}
	if v := strings.TrimSpace(os.Getenv("ZERG_CODOPT_MACHINES")); v != "" {
		def = strings.Split(v, ",")
	}
	out := map[string]bool{}
	for _, n := range def {
		if n = strings.TrimSpace(n); n != "" {
			out[n] = true
		}
	}
	return out
}

var chatBackends = map[string]bool{
	"llama-server":   true,
	"rustingstrata":  true,
	"ds4-server":     true,
	"strata-inkling": true,
}

type fleetModelsResp struct {
	Models []struct {
		ID      string `json:"id"`
		Host    string `json:"host"`
		Backend string `json:"backend"`
	} `json:"models"`
}

// getJSON 带 3 次重试：主控刚重启时 HTTP 端口可能还没起，立刻自调用会 connection refused。
func getJSON(url, token string, out any) error {
	var last error
	for i := 0; i < 3; i++ {
		if last = getJSONOnce(url, token, out); last == nil {
			return nil
		}
		time.Sleep(2 * time.Second)
	}
	return last
}

func getJSONOnce(url, token string, out any) error {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Auth-Token", token)
	c := &http.Client{Timeout: 5 * time.Second}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s ⇒ HTTP %d", url, resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// pickIdleDevice 选一台**空闲**设备，返回 (机器名, 该机上的模型名)。
//
// 判空闲：active_requests == 0；并列时按 gpu_util 升序。
// 只在该机**确实有模型**时才选（否则钉过去也是 502）。
// 可人工钉死：ZERG_CODOPT_MACHINE / ZERG_CODOPT_MODEL。
func pickIdleDevice(token string) (string, string) {
	base := masterURL()

	if m := os.Getenv("ZERG_CODOPT_MACHINE"); m != "" {
		if !allowedMachines()[m] {
			log.Printf("[codeopt] ZERG_CODOPT_MACHINE=%s 不在自有机器白名单内，忽略", m)
		} else {
			if mod := os.Getenv("ZERG_CODOPT_MODEL"); mod != "" {
				return m, mod
			}
			var fm fleetModelsResp
			if err := getJSON(base+"/api/fleet/models", token, &fm); err == nil {
				for _, x := range fm.Models {
					if x.Host == m {
						return m, x.ID
					}
				}
			}
			return "", ""
		}
	}

	var st fleetStatusResp
	if err := getJSON(base+"/api/fleet/status", token, &st); err != nil {
		log.Printf("[codeopt] 取设备状态失败: %v", err)
		return "", ""
	}
	var fm fleetModelsResp
	if err := getJSON(base+"/api/fleet/models", token, &fm); err == nil {
		_ = fm // 兜底用；主路径用 status 里每台机自报的 model
	}
	fallback := map[string]string{}
	for _, x := range fm.Models {
		if x.Host == "" || x.ID == "" || !chatBackends[x.Backend] || isNonChatModel(x.ID) {
			continue
		}
		if fallback[x.Host] == "" {
			fallback[x.Host] = x.ID
		}
	}

	allow := allowedMachines()

	locked := map[string]bool{}
	var lk fleetLocksResp
	if err := getJSON(base+"/api/fleet/locks", token, &lk); err == nil {
		for _, l := range lk.Locks {
			if l.Machine != "" {
				locked[l.Machine] = true
			}
		}
	}

	type cand struct {
		name  string
		model string
		gpu   float64
	}
	var cands []cand
	for name, m := range st.Machines {
		if !allow[name] {
			continue // 不是我们自己的机器
		}
		if m.Active != 0 {
			continue // 有请求在跑 ≠ 空闲
		}
		if m.Online != nil && !*m.Online {
			continue
		}
		if locked[name] {
			continue // 被锁给别的活
		}
		// ★ 必须「已加载」：backend_state 空/ down = 后端没起，钉过去必 502（实测 mini-node-2/gemma-4-12B）
		if m.BackendState == "" || m.BackendState == "down" {
			continue
		}
		// 模型用该机**当前加载的那个**（Mr2109 定：设备上是什么模型就用什么）
		model := m.Model
		if model == "" {
			model = fallback[name]
		}
		if model == "" || isNonChatModel(model) {
			continue
		}
		cands = append(cands, cand{name, model, m.GPU})
	}
	if len(cands) == 0 {
		return "", ""
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].gpu != cands[j].gpu {
			return cands[i].gpu < cands[j].gpu
		}
		return cands[i].name < cands[j].name
	})
	return cands[0].name, cands[0].model
}

// atlasUnits 用 `zerg atlas map --json` 取仓内文件清单（1220 件 · 已排除生成物/依赖树）。
//
// 为什么不自建 walk：那份"哪些文件算数"的口径仓里已经有了，另造一份必然漂。
func atlasUnits(codeRoot string) ([]string, error) {
	repoRoot := filepath.Dir(codeRoot)
	bin := filepath.Join(repoRoot, "bin", "zerg")
	cmd := exec.Command(bin, "atlas", "map", "--json")
	cmd.Dir = repoRoot
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("atlas map: %w", err)
	}
	var g struct {
		Nodes []struct {
			Kind string `json:"kind"`
			File string `json:"file"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(out, &g); err != nil {
		return nil, fmt.Errorf("atlas map 解析: %w", err)
	}
	seen := map[string]bool{}
	var files []string
	for _, n := range g.Nodes {
		if n.Kind != "file" || n.File == "" {
			continue
		}
		if !strings.HasSuffix(n.File, ".go") || strings.HasSuffix(n.File, "_test.go") {
			continue
		}
		// ★ 排除入口件（2026-12-11 · 缺口 GAP-20261211-15）：`main.go` 的符号是 `main`，
		//   而 C11 覆盖闸要求函数有测试覆盖 —— 入口件在 Go 里天然不可单测 ⇒ 选进来必然
		//   coverage_zero，落码闭环永远出不了货。选题面就不该给入口件。
		if filepath.Base(n.File) == "main.go" {
			continue
		}
		if seen[n.File] {
			continue
		}
		seen[n.File] = true
		files = append(files, n.File)
	}
	return files, nil
}

// startCodeoptScanner 按 env ZERG_CODOPT=1 启动代码优化扫描器。
//
// ★ 缺省关：不设 env 时一个文件不建、一个协程不起。
// ★ 取模按**设备**：每次调用现挑一台空闲机，用该机上的模型，并用 chat.WithMachine 钉住它
//
//	—— ✗ 不写死模型名（写死会挑到没驻留的模型，实测 502「冷启失败」）。
func startCodeoptScanner(infer *chat.ChatInfer, authToken string) {
	if os.Getenv("ZERG_CODOPT") != "1" {
		return
	}
	if infer == nil {
		log.Printf("[codeopt] ZERG_CODOPT=1 但 chat 推理未就绪（chat 模块未起）⇒ 不启动")
		return
	}
	stateDir := codeoptStateDir()
	repoRoot := codeoptRepoRoot()

	// ★ atlas 的 file 路径是**相对 core/**（实测节点 pkg=…/core/cmd/…、file=cmd/…），
	// 所以扫描根的 RepoRoot 必须是 <仓根>/core —— 否则 readUnit 全部读不到（静默失败）。
	codeRoot := filepath.Join(repoRoot, "core")

	cfg := codeopt.ScanConfig{
		RepoRoot:        codeRoot,
		StateDir:        stateDir,
		TickInterval:    5 * time.Minute,
		MaxRetries:      3,
		MaxFilesPerTick: 1,
		ListUnits:       atlasUnits,
		ModelCallFn: func(ctx context.Context, prompt string) (string, error) {
			machine, model := pickIdleDevice(authToken)
			if machine == "" || model == "" {
				return "", fmt.Errorf("没有空闲设备可用（全部在飞 / 无模型）—— 本轮不扫，等下个 tick")
			}
			log.Printf("[codeopt] 本轮用机 %s · 模型 %s", machine, model)

			// 单次调用硬超时：没有它一次慢推理会把扫描器永久占在 scanning 态。
			// ★ 2026-12-11 实测：3m 与冷启等待上限（`routeAutoLoadWait` = 10m）**不匹配** ——
			//   撞上冷启时模型还在加载就被判 upstream_timeout，扫描器永远 failed。
			//   ⇒ 与冷启上限对齐取 10m（有硬超时兜底，不会永久占用）。
			cctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
			defer cancel()
			// 钉机：网关按 X-Zerg-Machine 把本次请求钉到该子端。
			cctx = chat.WithMachine(cctx, machine)

			res, err := infer.Infer(cctx, model,
				"你是 Go 代码审查器：只审给定文件，只输出 JSON 数组，不输出任何其他文字。",
				[]map[string]any{{"role": "user", "content": prompt}})
			if err != nil {
				return "", err
			}
			return res.Content, nil
		},
	}

	go func() {
		log.Printf("[codeopt] 扫描器启动 · 取模=按空闲设备 · 周期=%s · 仓=%s · 状态=%s",
			cfg.TickInterval, codeRoot, stateDir)
		// 等主控 HTTP 端口就绪再扫：扫描器要从 /api/fleet/* 取设备，启动瞬间自调用必然 connection refused。
		time.Sleep(30 * time.Second)
		if err := codeopt.ScanLoop(context.Background(), cfg); err != nil {
			log.Printf("[codeopt] 扫描器退出: %v", err)
		}
	}()
}
