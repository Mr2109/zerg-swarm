package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/shared/protocol"
)

// egg_warmup.go — 缺口 ⑤：冷卵自动孵（2026-09-19 Mr2109 批「开工」）。
//
// 现象：卵空闲 `idle_unload_s`（DS4 卵=600s）卸载后，主控路由不会把它孵回来 ⇒ 请求直接吃
// 子端 `503 {"error":"model not available"}` ⇒ `model_fail_count` 累加 ⇒ 熔断。
//
// 设计（第一版"转发前预探测"被既有 trace 用例当场证伪 —— 它对每次转发都多打一跳，
// 见 Zerg-内部文档/项目文档/v2.5.10/修复报告-子端五条-20260919.md 的 ⑨ 实测定论）：
//   **只在目标机真的回了 5xx「model not available」之后**才孵，然后**原地重发一次**。
// 零侵入热路径：正常 2xx 响应一个字节都不多读。

// ---- 重发标记（context 携带；只重发一次 ⇒ 不掩盖真故障）----

type eggRetryKey struct{}

func withEggRetry(ctx context.Context) context.Context {
	return context.WithValue(ctx, eggRetryKey{}, true)
}

func eggRetryDone(ctx context.Context) bool {
	v, _ := ctx.Value(eggRetryKey{}).(bool)
	return v
}

const (
	eggLoadTimeout = 180 * time.Second // 孵蛋等待（DS4 实测装载 6.3s，留足余量）
	eggPeekLimit   = 4 << 10           // 只读这么多去认错（响应体不能全读——要还原给下游）
)

// eggErrorClient 孵蛋专用客户端（不共用长连接：孵化期间连接会被占住）
func eggErrorClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:   timeout,
		Transport: &http.Transport{DisableKeepAlives: true},
	}
}

// peekModelNotAvailable 判断这个 5xx 响应是不是"模型没装载"（读体后**原样还原**，下游照常能读）。
func peekModelNotAvailable(resp *http.Response) bool {
	if resp == nil || resp.Body == nil {
		return false
	}
	if resp.StatusCode != http.StatusServiceUnavailable && resp.StatusCode != http.StatusBadGateway {
		return false
	}
	head, err := io.ReadAll(io.LimitReader(resp.Body, eggPeekLimit))
	if err != nil && len(head) == 0 {
		return false
	}
	// 还原：已读部分 + 剩余部分拼回去
	rest := resp.Body
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(strings.NewReader(string(head)), rest), rest}
	if len(head) == 0 {
		return false
	}
	low := strings.ToLower(string(head))
	return strings.Contains(low, "model not available") ||
		strings.Contains(low, "not loaded") ||
		strings.Contains(low, "no such model") ||
		strings.Contains(string(head), "模型不可用") ||
		strings.Contains(string(head), "未装载")
}

// eggStateOn 查询目标机 /eggs，返回该模型的状态；该机没把它当卵 ⇒ ("", false)。
func (g *Gateway) eggStateOn(model string, host string) (string, bool) {
	ip, port := g.fleetNode(host)
	if ip == "" {
		return "", false
	}
	req, err := http.NewRequest(http.MethodGet, fmt.Sprintf("http://%s:%d/eggs", ip, port), nil)
	if err != nil {
		return "", false
	}
	if g.authToken != "" {
		req.Header.Set("X-Auth-Token", g.authToken)
	}
	resp, err := eggErrorClient(3 * time.Second).Do(req)
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", false
	}
	var body struct {
		Eggs []struct {
			Model string `json:"model"`
			State string `json:"state"`
			// ★ 2026-11-21（P0-14）：子端回据里**本来就有端口**，网关原先没解析 ⇒
			//   「账本说 ready」永远无法被端口探活证伪，edge-node 那种「pid 在、端口拒连」的幽灵引擎
			//   一路被当成 ready 复用（agent load 幂等空转、egg run 复用幽灵 pid）。
			Port int `json:"port"`
		} `json:"eggs"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return "", false
	}
	for _, e := range body.Eggs {
		if e.Model == model {
			return e.State, true
		}
	}
	return "", false
}

// eggStatePortOn —— 同 eggStateOn，但把引擎端口一并带出（P0-14 探活需要）。
func (g *Gateway) eggStatePortOn(model, host string) (state string, enginePort int, ok bool) {
	ip, agentPort := g.fleetNode(host)
	if ip == "" {
		return "", 0, false
	}
	req, err := http.NewRequest(http.MethodGet, fmt.Sprintf("http://%s:%d/eggs", ip, agentPort), nil)
	if err != nil {
		return "", 0, false
	}
	if g.authToken != "" {
		req.Header.Set("X-Auth-Token", g.authToken)
	}
	resp, err := eggErrorClient(3 * time.Second).Do(req)
	if err != nil {
		return "", 0, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", 0, false
	}
	var body struct {
		Eggs []struct {
			Model string `json:"model"`
			State string `json:"state"`
			Port  int    `json:"port"`
		} `json:"eggs"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return "", 0, false
	}
	for _, e := range body.Eggs {
		if e.Model == model {
			return e.State, e.Port, true
		}
	}
	return "", 0, false
}

// enginePortAlive —— 端口真在听吗（300ms 短拨号）。
//
// P0-14：`/eggs` 的 state 来自**子端账本**，它只证明「登记过」。
// edge-node 实测：pid 还在、`/eggs` 回 ready，可引擎端口拒连（幽灵引擎）⇒
// `agent load` 幂等空转、`egg run` 复用幽灵 pid、`egg doctor` 还判「一致」。
// 判活必须**自己拨一次**，不能信登记态。
func enginePortAlive(ip string, port int) bool {
	if ip == "" || port <= 0 {
		return false
	}
	c, err := net.DialTimeout("tcp", net.JoinHostPort(ip, strconv.Itoa(port)), 300*time.Millisecond)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

// eggReadyByProbe —— 「ready 且端口真在听」才算可用。
// 账本说 ready 但端口不通 ⇒ 按**真死**处理（返回 false，调用方走装载路径）。
func (g *Gateway) eggReadyByProbe(model, host string) bool {
	st, _, ok := g.eggStatePortOn(model, host)
	if !ok || st != "ready" {
		return false
	}
	// ★★ 2026-11-29（GAP-20261129-08 第二处 · 与 DEV-3334 同口径）：**信子端 state，不拨远端端口**。
	//
	// 病：原来这里从**主控侧**拨 `机器IP:引擎端口`，而引擎只绑 `127.0.0.1`
	//   （pc01 实测 `rustingstrata LISTEN 127.0.0.1:9000`）⇒ 健康的引擎必然拨不通
	//   ⇒ 被判「真死」⇒ route_pin 每次回落装载路径（幂等空转、蛋 run 假失败）。
	//
	// 为什么现在可以不再拨：子端 `/eggs` 的 state 本身已经是**双证**结论 ——
	//   `agent/internal/server/eggs_endpoint.go` 的 `applyEggPortLiveness`
	//   （2026-11-09 `473b33455` 引入：pid 活着 **且** 本机 127.0.0.1 探通）。
	//   子端在本机拨回环是通的，主控跨机拨绑定回环的端口永远不通 ⇒
	//   这层拨号不但多余，还是「幽灵引擎已解决之后仍误判」的根。
	//
	// 防幽灵引擎的能力没有丢：它在**子端**（那才是唯一能拨通 127.0.0.1 的地方）。
	return true
}

// routeAutoLoadEnv —— pin 目标机上那枚模型是「冷」时，是否**按需孵一次**再照原 pin 走。
// 缺省开；逐字 `off`/`0`/`false`/`no` 关（关 = 回旧行为：声明有未驻留且别处有热机 ⇒ fail-closed）。
// ★ 2026-11-09 Mr2109 P80：真机那一格是「Mr2109 的卵冷了、edge-node 那枚热着」⇒ 旧行为一律 503
// 「可改钉那台」，人看到的就是「每次做任务都得先手工 egg run」。孵不动才维持 fail-closed。
const routeAutoLoadEnv = "ZERG_ROUTE_AUTOLOAD"

// routeAutoLoadWaitEnv —— 冷启等待上限（秒）。见 routeAutoLoadWaitFromEnv。
const routeAutoLoadWaitEnv = "ZERG_ROUTE_AUTOLOAD_WAIT_S"

// routeAutoLoadWait —— 按需装载后等 ready 的上限（测试可改小；生产 = eggLoadTimeout）。
// ★ 2026-11-23（Mr2109 定「热机优先、冷机兜底」）：冷启一个 20G 权重在慢盘上可以远超 180s，
//
//	而这条等待一旦超时就回落成 fail-closed —— 人看到的是「模型声明有、但未驻留 ⇒ 不直打」，
//	实际是「冷启太慢被判失败」。改为可配：`ZERG_ROUTE_AUTOLOAD_WAIT_S`（缺省 600s，夹 [60,3600]）。
var routeAutoLoadWait = routeAutoLoadWaitFromEnv(os.Getenv)

func routeAutoLoadWaitFromEnv(getenv func(string) string) time.Duration {
	const def = 600 * time.Second
	if getenv == nil {
		return def
	}
	v := strings.TrimSpace(getenv(routeAutoLoadWaitEnv))
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		log.Printf("⚠️ %s=%q 非法（要正整数秒）⇒ 用缺省 %s", routeAutoLoadWaitEnv, v, def)
		return def
	}
	d := time.Duration(n) * time.Second
	if d < 60*time.Second {
		d = 60 * time.Second
	}
	if d > 3600*time.Second {
		d = 3600 * time.Second
	}
	return d
}

func routeAutoLoadAllowed() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(routeAutoLoadEnv))) {
	case "off", "0", "false", "no":
		return false
	}
	return true
}

// autoHatchOnPin —— pin 目标机上那枚模型没在跑时，按需把它装起来（P80）。
//
// ★ 2026-11-09 真机踩到的坑（第一版写错）：**不能拿 `/eggs` 判「这台机有没有这枚卵」** ——
// 它是**活引擎清单**，引擎一停就回 `"eggs":[]`（实测 Mr2109 kill 之后正是这样）⇒ 第一版
// `eggStateOn` 判 isEgg=false，开关根本没触发，503 照旧。
// 现在口径：`/load` 才是装载入口（子端按自己的名录校验，不认识的模型快速拒），
// 「是不是卵」交给 `/load` 答；这里只负责**叫它装 + 有界等 ready**：
//
//	· /eggs 已 ready ⇒ 直接 true（省一次写）；
//	· 否则 POST /load ⇒ 轮询 /eggs 到 ready（上限 180s，与 eggLoadTimeout 同口径）；
//	· 任何一步失败/超时 ⇒ false（调用方维持原 fail-closed，✗ 不冒充成功）。
func (g *Gateway) autoHatchOnPin(model, host string) bool {
	if !routeAutoLoadAllowed() {
		return false
	}
	// ★ 回源开关（`ZERG_ROUTE_EVIDENCE_REFRESH=off`）关掉时**不拿 /eggs 当"已经 ready"的证据** ——
	//   否则这条捷径会把那个开关整个绕过去（两条既有用例正是这么被掀翻的：
	//   route_resident_refresh_test.go 的 ① 与 ③ 断言「refresh 关 ⇒ 仍 fail-closed」）。
	//   关掉时直接走装载路径（写），装载后的 ready 复核仍要读 /eggs（不然判不了成败）。
	if routeResidentRefreshEnabled() {
		// ★ P0-14（2026-11-21 接线）：不只看账本 state —— 必须「ready 且引擎端口真在听」。
		//   账本说 ready 但端口拒连 = 幽灵引擎，按**未就绪**处理（继续往下走装载）。
		//   夹具同步改：`route_autoload_test.go` 的假子端起一个真监听端口并把它写进 /eggs。
		if g.eggReadyByProbe(model, host) {
			return true
		}
	}
	if !g.postLoadOn(model, host) {
		log.Printf("⚠️ route_pin: %s 在 %s 上按需装载被拒/失败 —— 维持 fail-closed", model, host)
		return false
	}
	deadline := time.Now().Add(routeAutoLoadWait)
	for time.Now().Before(deadline) {
		// 装载后复核：同样要过端口探活，否则「登记成功但引擎没起」（edge-node 幽灵 pid 那一类）
		// 会被当成功返回，调用方随后拿到 502。
		if g.eggReadyByProbe(model, host) {
			log.Printf("🥚 route_pin: %s 在 %s 上按需装载完成（ready）", model, host)
			return true
		}
		time.Sleep(time.Second)
	}
	log.Printf("⚠️ route_pin: %s 在 %s 上按需装载超时（%s）—— 维持 fail-closed", model, host, eggLoadTimeout)
	return false
}

// postLoadOn —— 向子端发一次装载请求（`/load` · 与 `zerg egg run` 同一条路径）。
func (g *Gateway) postLoadOn(model, host string) bool {
	ip, port := g.fleetNode(host)
	if ip == "" || port == 0 {
		return false
	}
	req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("http://%s:%d/load", ip, port),
		strings.NewReader(fmt.Sprintf(`{"schema":%q,"model":%q}`, protocol.Schema, model)))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	if g.authToken != "" {
		req.Header.Set("X-Auth-Token", g.authToken)
	}
	resp, err := eggErrorClient(eggLoadTimeout).Do(req)
	if err != nil {
		log.Printf("⚠️ route_pin: /load for %s on %s failed: %v", model, host, err)
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		log.Printf("⚠️ route_pin: /load for %s on %s returned %d", model, host, resp.StatusCode)
		return false
	}
	return true
}

// hatchEgg 向目标机发一次孵蛋（幂等：已装载时子端不会重起引擎），成功且复核 ready 才返回 true。
func (g *Gateway) hatchEgg(model, host string) bool {
	state, isEgg := g.eggStateOn(model, host)
	if !isEgg {
		log.Printf("⚠️ %s on %s reported 5xx but is not a managed egg — not hatching", model, host)
		return false
	}
	if state == "ready" {
		// 已是 ready 却回 5xx ⇒ 不是"冷"的问题，别硬孵（保持原失败语义，不掩盖真故障）
		log.Printf("⚠️ %s on %s is already %q yet returned 5xx — not hatching", model, host, state)
		return false
	}
	log.Printf("🥚 egg %s on %s is %q — hatching, then one retry", model, host, state)
	ip, port := g.fleetNode(host)
	req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("http://%s:%d/load", ip, port),
		strings.NewReader(fmt.Sprintf(`{"schema":%q,"model":%q}`, protocol.Schema, model)))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	if g.authToken != "" {
		req.Header.Set("X-Auth-Token", g.authToken)
	}
	resp, err := eggErrorClient(eggLoadTimeout).Do(req)
	if err != nil {
		log.Printf("⚠️ hatch request failed for %s on %s: %v — continuing (原失败语义不变)", model, host, err)
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		log.Printf("⚠️ hatch for %s on %s returned %d — continuing", model, host, resp.StatusCode)
		return false
	}
	// 复核（不看响应码下结论 = 假绿）
	if st, ok := g.eggStateOn(model, host); ok && st == "ready" {
		log.Printf("🥚 egg %s on %s hatched → ready", model, host)
		return true
	}
	log.Printf("⚠️ hatch for %s on %s returned 200 但复核未 ready — continuing", model, host)
	return false
}
