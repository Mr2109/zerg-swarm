// route_autoload_test.go —— pin 目标机上那枚卵是「冷」时按需孵一次（P80 · 2026-11-09）。
//
// 真机那一格：`zerg chat send --host Mr2109` 回 503「模型 … 在 Mr2109 上实际没有（models 声明有、
// 但未驻留）… 机群里 edge-node 有驻留，可改钉那台」—— 卵只是冷了，没人去孵它。
//
// 四格：
//
//	① 正控：node-a 的卵 cold 且别处（node-b）热着 ⇒ **孵本机一次**，照原 pin 落到 node-a（✗ 503）
//	② 负控：机器上根本没有这枚卵（不是托管卵）⇒ 不孵（load 0 次）· 维持 fail-closed
//	③ 负控：`ZERG_ROUTE_AUTOLOAD=off` ⇒ 一个字节都不孵 · 维持 fail-closed（回旧行为）
//	④ 负控：/load 回 200 但复核仍未 ready ⇒ 不冒充成功 · 维持 fail-closed（✗ 假绿）
//
// 全部离线：子端用 httptest 假装（GET /eggs + POST /load），心跳用 store.ReceiveHeartbeat 直接灌。
package gateway

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/config"
	"github.com/Mr2109/zerg-swarm/core/internal/routepin"
	"github.com/Mr2109/zerg-swarm/core/internal/store"
)

// autoloadFixture —— node-a 声明有 m（resident 空 = evDeclared）· node-b 有驻留（热）。
// isEgg=false ⇒ 子端 /eggs 里没有 m（不是托管卵）；flipOnLoad=true ⇒ POST /load 之后变 ready。
func autoloadFixture(t *testing.T, isEgg, flipOnLoad bool) (g *Gateway, loads *int32) {
	t.Helper()
	t.Setenv(routepin.EnvPath, t.TempDir()+"/route_pins.json")
	// ★ 2026-11-28（GAP：环境依赖型假红）：把两个开关**钉在缺省值**上。
	//   病征：本机 launchd 里有 `ZERG_ROUTE_AUTOLOAD=off`（早先为防自动孵驱逐钉住模型而设），
	//   所有从 launchd 继承的子进程（go test、git hook）都带这个 off ⇒ `routeAutoLoadAllowed()`
	//   首行即 false ⇒ `autoHatchOnPin` 不发 /load ⇒ loads=0 ⇒ 两个用例恒红，且 **0.00s**
	//   （没走到轮询），看起来像"实现回归"，实为环境泄漏。
	//   ⇒ 夹具必须自己钉住环境：依赖外部默认值的测试，机器一改环境就红，那是测试的漏洞。
	//   反向用例（③ SwitchOff）在它自己体内再 t.Setenv(..., "off") 覆盖，顺序无影响。
	t.Setenv(routeAutoLoadEnv, "")
	t.Setenv(routeResidentRefreshEnv, "")

	var mu sync.Mutex
	state := "cold"
	l := int32(0)
	// ★ P0-14：网关现在对「ready」做端口探活 ⇒ 夹具必须提供一个**真在听**的引擎端口，
	//   否则测的是「端到端探活」而不是「装配流程」，会把装配用例判成假红。
	engLn, lnErr := net.Listen("tcp", "127.0.0.1:0")
	if lnErr != nil {
		t.Fatalf("夹具起引擎端口失败: %v", lnErr)
	}
	t.Cleanup(func() { _ = engLn.Close() })
	go func() {
		for {
			c, err := engLn.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	engPort := engLn.Addr().(*net.TCPAddr).Port
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/eggs":
			eggs := []map[string]any{}
			if isEgg {
				mu.Lock()
				cur := state
				mu.Unlock()
				// ★ 只在 ready 时才带 port：别处（路由/驻留判定）把「有 port」当「在跑」，
				//   冷状态还带 port 会让「该孵」的用例直接走成「已驻留」。
				egg := map[string]any{"model": "m", "state": cur}
				if cur == "ready" {
					egg["port"] = engPort
				}
				eggs = append(eggs, egg)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"eggs": eggs})
		case r.Method == http.MethodPost && r.URL.Path == "/load":
			// ★ 信封闸（与真机同形）：缺 `schema` ⇒ 400 · protocol_missing。
			//   这一格是 2026-11-09 真机踩到的：网关发 /load 没带 schema，子端一律 400，
			//   冷卵自动孵**静默失灵**。测试替身必须同样严，否则这个回归再也测不出来。
			var env struct {
				Schema string `json:"schema"`
				Model  string `json:"model"`
			}
			_ = json.NewDecoder(r.Body).Decode(&env)
			if env.Schema != "zerg/v1" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"schema":"zerg/v1","ok":false,"reason":"protocol_missing"}`))
				return
			}
			if !isEgg {
				// 名录里没有这枚模型 ⇒ 子端**快速拒**（真机同形：`/load` 对不认识的模型回错）
				http.NotFound(w, r)
				return
			}
			atomic.AddInt32(&l, 1)
			if flipOnLoad {
				mu.Lock()
				state = "ready"
				mu.Unlock()
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	_, portStr, err := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatalf("夹具：httptest URL 解析失败：%v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("夹具：端口解不动：%v", err)
	}

	st := store.NewStore()
	st.ReceiveHeartbeat(store.HeartbeatRequest{Machine: "node-a", Healthy: true, Models: []string{"m"}})
	st.ReceiveHeartbeat(beatResident("node-b", "m", "/models/m.gguf"))

	return &Gateway{
		config: &config.FleetConfig{
			Models: map[string][]config.ModelCandidate{
				"m": {
					{Host: "node-a", Backend: "llama-server", File: "/models/m.gguf", MemGb: 20},
					{Host: "node-b", Backend: "llama-server", File: "/models/m.gguf", MemGb: 20},
				},
			},
			Fleet: map[string]config.FleetNode{
				"node-a": {Host: "127.0.0.1", Port: port},
				"node-b": {Host: "<worker-ip>", Port: 8100},
			},
		},
		roundRobin: map[string]int{},
		failCounts: map[string]int{},
		failSince:  map[string]time.Time{},
		store:      st,
	}, &l
}

// ① 正控：卵是冷的、别处热着 ⇒ 孵本机一次，照原 pin 走。
func TestRouteAutoLoad_PinnedColdEgg_HatchesAndKeepsPin(t *testing.T) {
	g, loads := autoloadFixture(t, true, true)
	route, err := g.routeToPinned("m", "node-a", "test", "", nil)
	if err != nil {
		t.Fatalf("孵起来就该照 pin 走，却回错：%v", err)
	}
	if route == nil || route.Host != "node-a" {
		t.Fatalf("应当落到 pin 的 node-a，实际 %+v", route)
	}
	if n := atomic.LoadInt32(loads); n != 1 {
		t.Fatalf("应当恰好孵 1 次，实际 %d 次", n)
	}
}

// ② 负控：机器上根本没有这枚模型（子端 /load 快速拒）⇒ 维持 fail-closed，✗ 不许当成「冷」硬等。
func TestRouteAutoLoad_NotAnEgg_NoHatch_FailClosed(t *testing.T) {
	g, loads := autoloadFixture(t, false, true)
	_, err := g.routeToPinned("m", "node-a", "test", "", nil)
	if err == nil {
		t.Fatalf("不是卵 ⇒ 必须维持 fail-closed，实际放行了")
	}
	var pinErr *PinModelUnavailableError
	if !errors.As(err, &pinErr) {
		t.Fatalf("错误类型不对：%T %v", err, err)
	}
	if n := atomic.LoadInt32(loads); n != 0 {
		t.Fatalf("子端拒了 ⇒ 装载次数应为 0，实际 %d 次", n)
	}
}

// ③ 负控：开关关掉 ⇒ 回旧行为（不孵、fail-closed）。
func TestRouteAutoLoad_SwitchOff_FailClosed(t *testing.T) {
	g, loads := autoloadFixture(t, true, true)
	t.Setenv(routeAutoLoadEnv, "off")
	_, err := g.routeToPinned("m", "node-a", "test", "", nil)
	if err == nil {
		t.Fatalf("开关关掉 ⇒ 必须维持 fail-closed，实际放行了")
	}
	if n := atomic.LoadInt32(loads); n != 0 {
		t.Fatalf("开关关掉 ⇒ 一个字节都不许孵，实际 %d 次", n)
	}
}

// ④ 负控：/load 回 200 但复核一直没 ready ⇒ 不冒充成功（等满上限就放弃）。
func TestRouteAutoLoad_HatchNotReady_FailClosed(t *testing.T) {
	g, loads := autoloadFixture(t, true, false)
	old := routeAutoLoadWait
	routeAutoLoadWait = 2 * time.Second
	t.Cleanup(func() { routeAutoLoadWait = old })
	_, err := g.routeToPinned("m", "node-a", "test", "", nil)
	if err == nil {
		t.Fatalf("/load 回 200 但没 ready ⇒ 不许冒充成功，实际放行了")
	}
	if n := atomic.LoadInt32(loads); n != 1 {
		t.Fatalf("应当试装载 1 次（然后放弃），实际 %d 次", n)
	}
}
