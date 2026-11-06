// route_resident_probe.go —— 「心跳账没刷新」时按需回源（2026-11-06）。
//
// 病灶（真机实测）：`zerg model start example-35b-v2 --yes` 回 rc=0、`zerg agent engines Mr2109`
// 也读到 `state=ready / port=9400`（子端 /eggs 的实测驻留），但紧接着 `zerg chat send` 仍回 503：
//
//	`模型 example-35b-v2 在 Mr2109 上**实际没有**（models 声明有、但未驻留（冷启才有））`
//
// 根因：路由判据 `modelEvidenceOf` 只读**主控内存里的心跳快照**（store.Store.snapshots[machine].Resident），
// 而那是子端**每 5s 拍一次**推上来的（agent/internal/heartbeat/heartbeat.go 的 interval）；
// `POST /api/models/{name}/start` 只把请求转给子端 `/load` 就返回 200（handlers.go ModelStartHandler），
// **不写 store、不等心跳**。⇒ 从「子端已 ready」到「主控账里出现这枚驻留」之间有最多一个心跳周期的空窗，
// 落在这段空窗里的 chat send 一律 503（且命令面不重试 ⇒ 人看到的是「卡死」）。
//
// 处置（本文件）：判据不是 evResident 时，**按需回源**一次子端只读面 `GET /eggs`，它说这枚卵在服务
// 就以它为准（心跳账随后自然追上）。三条边界，缺一不可：
//
//	· 只在**判据不足**时回源（evResident / evUnknown 不出门 ⇒ 正常热路径零额外一跳）；
//	· 回源结果带 **TTL 缓存**（同一台机一秒内只打一次，连发请求不会被放大成打子端）；
//	· 子端说「没有」或探测失败 ⇒ **仍按心跳账判 fail-closed**（绝不用「探测不到」冒充「有驻留」）；
//	· env `ZERG_ROUTE_EVIDENCE_REFRESH=off` 一个字节都不回源（回旧行为）。
package gateway

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// routeResidentRefreshEnv —— 按需回源的进程级开关。缺省开；逐字 `off`/`0`/`false`/`no` 关。
const routeResidentRefreshEnv = "ZERG_ROUTE_EVIDENCE_REFRESH"

const (
	routeResidentProbeTTL     = 1500 * time.Millisecond // 同机回源缓存：一秒半内复用同一份 /eggs 读数
	routeResidentProbeTimeout = 2 * time.Second
)

// eggProbeEntry —— 一台机某一次 /eggs 的读数（model → state，只留 port > 0 的条目）。
type eggProbeEntry struct {
	at   time.Time
	eggs map[string]string
}

// routeResidentRefreshEnabled —— env 关掉即整段不生效（缺省开）。
func routeResidentRefreshEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(routeResidentRefreshEnv))) {
	case "off", "0", "false", "no", "disable", "disabled":
		return false
	}
	return true
}

// probeEggs —— 取该机的 /eggs 读数（带 TTL 缓存）。返 (model→state, 是否取到)。
//
// 缓存按 Gateway 实例持有（不是包级变量）：生产一个网关一份账，测试各造各的网关互不污染。
func (g *Gateway) probeEggs(host string) (map[string]string, bool) {
	g.eggProbeMu.Lock()
	if e, ok := g.eggProbeCache[host]; ok && time.Since(e.at) < routeResidentProbeTTL {
		g.eggProbeMu.Unlock()
		return e.eggs, true
	}
	g.eggProbeMu.Unlock()

	ip, port := g.fleetNode(host)
	if ip == "" || port == 0 {
		return nil, false
	}
	req, err := http.NewRequest(http.MethodGet, "http://"+ip+":"+strconv.Itoa(port)+"/eggs", nil)
	if err != nil {
		return nil, false
	}
	if g.authToken != "" {
		req.Header.Set("X-Auth-Token", g.authToken)
	}
	resp, err := (&http.Client{Timeout: routeResidentProbeTimeout}).Do(req)
	if err != nil {
		log.Printf("⚠️ 按需回源：%s /eggs 取不到（%v）⇒ 仍按心跳账判", host, err)
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		log.Printf("⚠️ 按需回源：%s /eggs 回 HTTP %d ⇒ 仍按心跳账判", host, resp.StatusCode)
		return nil, false
	}
	var body struct {
		Eggs []struct {
			Model string `json:"model"`
			State string `json:"state"`
			Port  int    `json:"port"`
		} `json:"eggs"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		log.Printf("⚠️ 按需回源：%s /eggs 体解不动（%v）⇒ 仍按心跳账判", host, err)
		return nil, false
	}
	eggs := make(map[string]string, len(body.Eggs))
	for _, e := range body.Eggs {
		if strings.TrimSpace(e.Model) == "" || e.Port == 0 || !residentStateServing(e.State) {
			continue // 没端口 / 不可服务的条目不算驻留（与心跳侧同一套判词）
		}
		eggs[strings.ToLower(strings.TrimSpace(e.Model))] = e.State
	}
	g.eggProbeMu.Lock()
	if g.eggProbeCache == nil {
		g.eggProbeCache = map[string]eggProbeEntry{}
	}
	g.eggProbeCache[host] = eggProbeEntry{at: time.Now(), eggs: eggs}
	g.eggProbeMu.Unlock()
	return eggs, true
}

// liveResidentState —— 按需回源一问：该机此刻**实测**是否有这枚模型在服务。
//
// 只回「子端自己说在服务」的那一种答案；取不到 / 没有 / 不可服务 ⇒ ok=false（调用方维持原判）。
func (g *Gateway) liveResidentState(model, host string) (string, bool) {
	if g == nil || !routeResidentRefreshEnabled() {
		return "", false
	}
	eggs, ok := g.probeEggs(host)
	if !ok {
		return "", false
	}
	st, hit := eggs[strings.ToLower(strings.TrimSpace(model))]
	if !hit {
		return "", false
	}
	return st, true
}
