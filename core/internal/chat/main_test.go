package chat

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// main_test.go — 2026-10-17：本包测试会经两条链把事实写进**真机状态目录** `~/.zerg/state/`：
//
//	① 观测账 `chat_obs.jsonl`：agent/tool_decision.go:77 obsEndCall / :56 obsDeny → toolobs.Emit
//	   → 本包 obs.go:813 init() 注册的 sink → obs.go:800 ObsToolDecision → obs.go:435 obsWrite
//	   → obs.go:444 statepath.Dir() ⇒ 追加进真账（chat_tool_register_test.go:37/:49 只隔离了
//	   ExecContext.WorkDir、没设 ZERG_STATE_DIR；实测 129 条 tool_decision 里 120 条是 go test 产物）。
//	② 工具账 `tool_uses.json` ＋ 事件账 `tool_events/zerg-tool-events-<日>.jsonl`：
//	   chat_tool_extra.go:44 agent.RecordToolUse / :45 agent.AppendToolEvent（chat_tool_register_test.go:58 也走这条）。
//
// 后两本的路径在 `internal/agent` 包 **init 期**就定死（tool_uses.go:25 · tool_events.go:24 都是包级变量）
// ⇒ 进程内、测试体级改 env 已经太晚（所以 chat 里那些 t.Setenv 用例照样污染这两本）；
// 唯有用**重执行自身**的兜底，才能让 ZERG_STATE_DIR 在包 init 之前就摆好。
// 形制照同仓先例 internal/agent/tool_uses_test.go:117-139 func TestMain：
// 先尝试进程内改环境，再用带临时状态目录重执行自身兜底，跑完 RemoveAll。
func TestMain(m *testing.M) {
	// ★ 2026-11-24：**测试夹具统一在这里注册**。
	//   产品注册表已按实际部署改写（chat_compact.go 里 gemma-12B 那条死常量已换成 gemma-4-26B），
	//   但一批用例仍把 gemma-12B=8192 当"小窗口"夹具。原先是某一条用例顺手注册的
	//   ⇒ 单跑其它用例（-run 过滤）时注册不存在，ctx 掉到适配器镜像 131072，判据**假红**。
	//   放 TestMain：所有用例共同可见、与执行顺序无关，生产注册表不受影响。
	RegisterModelCtx("gemma-12B", 8192)
	// ★ 判据不许读本机真部署件（否则换台机器/换个 yaml 结果就变）：钉死到不存在的路径，
	//   引擎思考上限统一走「策略/镜像」确定口径，具体数值由各用例自己注入。
	os.Setenv("ZERG_AGENT_MODELS_YAML", "/nonexistent/agent_models.yaml")
	if os.Getenv("ZERG_TEST_STATE_ISOLATED") == "1" {
		os.Exit(m.Run())
	}
	// ★ 2026-11-26（实测事故）：**无条件隔离**。原条件是 `ZERG_STATE_DIR == ""` 才隔离，
	//   而本机 shell / 工具链常带着 ZERG_STATE_DIR=~/.zerg/state 跑 go test
	//   ⇒ 夹具会话（父会话/步会话/普通会话/别的任务）直接写进**真实会话库**
	//   ⇒ UI 里 100 条有 83 条是 0 消息「待开工」垃圾（按秒成批、每秒 5 条 = 一次测试跑）。
	//   这里改为：无论外部是否设了，都重执行自身并覆盖为临时目录。
	{
		d, err := os.MkdirTemp("", "zerg-chat-test-state-")
		if err == nil {
			// 兜底：带环境重执行自身，确保包初始化期就能看到隔离目录
			cmd := exec.Command(os.Args[0], os.Args[1:]...)
			// ★ 2026-12-09（GAP-20261209-20 · Mr2109 报「对话里堆满『待开工』空会话」）：
			//   原来只隔离了 ZERG_STATE_DIR，**没隔离对话库** —— chat.db 默认在
			//   `~/.zerg-chat/chat.db`（不在 state 目录下），于是本包测试照样往**生产库**
			//   里建夹具会话（父会话/步会话/别的任务/普通会话），每跑一次测试 +5 条 0 消息空壳。
			//   实测：2026-12-09 一天 40 条，全是 model=m-test 的测试产物。
			//   ⇒ 与 state 目录同源隔离：对话库也指到临时目录。
			cmd.Env = append(os.Environ(),
				"ZERG_STATE_DIR="+d,
				"ZERG_CHAT_DB_PATH="+filepath.Join(d, "chat.db"),
				"ZERG_TEST_STATE_ISOLATED=1")
			cmd.Stdout, cmd.Stderr, cmd.Stdin = os.Stdout, os.Stderr, os.Stdin
			err := cmd.Run()
			_ = os.RemoveAll(d)
			if cmd.ProcessState != nil {
				os.Exit(cmd.ProcessState.ExitCode())
			}
			if err != nil {
				os.Exit(1)
			}
			os.Exit(0)
		}
	}
	os.Exit(m.Run())
}
