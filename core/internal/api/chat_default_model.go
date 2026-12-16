package api

import (
	"context"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/chatdefault"
	"github.com/Mr2109/zerg-swarm/core/internal/cocoon"
	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// defaultChatModel 对话默认模型。
//
// Mr2109 2026-10-19 定：默认改用 Nemotron-3.5-Super-VL-120B-A12B（1M 上下文，
// 实测 17.77 t/s · GTT 峰值 77.96 GiB · 装载 22–30 s）；此前写死 Qwen3.8-Flash-Next。
//
// ★ 2026-10-27（P2 · 模型通道）：**不再从静态表读名字**。此前只有
// `ZERG_CHAT_DEFAULT_MODEL` 一枚 env，没有就是那句写死的名字 —— 换模型不改代码时，
// 对话面会用一个"上次有人手打过、现在没人知道对不对"的名字发请求，而**没有任何人看见**。
// 现在三级：env ＞ 现读网关 `/v1/models`（live）＞ **明告**降级内置缺省。
//
// 三级各自的可验口径：
//
//	① `ZERG_CHAT_DEFAULT_MODEL` / `ZERG_AI_MODEL` 有值 ⇒ 原样用（来源如实记，见
//	   `defaultChatModelSource`）。
//	② 都没有 ⇒ 现读网关模型表：恰好一个 ⇒ 用它（来源 `live:<url>/v1/models`）。
//	③ 读不到 / 报了多个（**不猜**）⇒ 回落内置缺省，**必打一条 log** 说清原因与可用旋钮。
//
// 为什么"报了多个不猜"：网关会把整个集群的模型都列出来，挑一个等于替运维拍板，
// 而拍错的表现是"对话回的话与加载的模型不符"—— 比报错难查十倍。
func defaultChatModel() string {
	model, _ := defaultChatModelResolved()
	return model
}

// defaultChatModelSource —— 这一格名字是谁给的（`env:…` / `live:…` / `builtin`）。
//
// ★ 必须能跟着名字一起报出去：否则"这个模型名对不对"在外部永远判不了
// （静态表时代最典型的误读就是"它写着 Nemotron，所以跑的一定是 Nemotron"）。
func defaultChatModelSource() string {
	_, source := defaultChatModelResolved()
	return source
}

// chatModelCache —— 一次进程内解析一次（`/v1/models` 不该被每条对话请求打一遍）。
type chatModelCache struct {
	once   sync.Once
	model  string
	source string
}

var defaultChatModelCache chatModelCache

// resetDefaultChatModelCache — 判据件用（env / 上游在同一个进程里换档 ⇒ 必须能重算）。
func resetDefaultChatModelCache() {
	defaultChatModelCache = chatModelCache{}
}

func defaultChatModelResolved() (model, source string) {
	// ① 文件：`<状态目录>/chat-default-model.json`（Mr2109 2026-11-23 定：运行时可改，唯一真源）
	//
	// 为什么排在最前：这是**人能改、且改完立刻生效**的那一格。env 要重启主控才换、
	// 网关 live 只反映"此刻挂着的"、内置兜底更是兜底 —— 三级都不能当"默认"本身。
	// 读侧按 mtime+size 失效 ⇒ 写文件后**下一条对话请求**即用新值，不用重启任何进程。
	if s, ok := chatdefault.Read(); ok {
		return s.Model, "file:" + chatdefault.Path()
	}
	if v := strings.TrimSpace(os.Getenv("ZERG_CHAT_DEFAULT_MODEL")); v != "" {
		return v, "env:ZERG_CHAT_DEFAULT_MODEL"
	}
	// 与虫茧/agent 侧同一口径（茧内 `ZERG_AI_MODEL` 就是它）—— 一台机上只该有一个"默认模型"。
	if v := strings.TrimSpace(os.Getenv(cocoon.EnvAIModel)); v != "" {
		return v, cocoon.AISourceEnvModel
	}
	defaultChatModelCache.once.Do(func() {
		gw := statepath.GatewayBaseURL()
		res, err := cocoon.ResolveAI(context.Background(), cocoon.AIResolveRequest{
			Upstream: gw,
			Timeout:  2 * time.Second,
		}, nil)
		if err != nil {
			// 多个模型（`ErrAIModelAmbiguous`）或形态问题 ⇒ **不猜**；明告后走内置缺省。
			log.Printf("⚠️ 对话缺省模型：上游 %s 解析不出唯一模型（%v）⇒ 回落内置 %s；"+
				"要固定请设 ZERG_CHAT_DEFAULT_MODEL 或 ZERG_AI_MODEL",
				gw, err, cocoon.BuiltinAIModel())
			defaultChatModelCache.model = cocoon.BuiltinAIModel()
			defaultChatModelCache.source = cocoon.AISourceBuiltin
			return
		}
		for _, line := range res.AdvisoryLines() {
			log.Printf("%s", line)
		}
		defaultChatModelCache.model = res.Model
		defaultChatModelCache.source = res.ModelSource
	})
	return defaultChatModelCache.model, defaultChatModelCache.source
}

// mainChatModel —— **主对话（脑）**的默认模型。
//
// ★ 2026-11-24 Mr2109 定（测试期）：**主对话与子对话默认同一个模型**（ornith-1.5-35b），
//
//	用来验证「同一模型下，主/子两侧的表现与派发链路」。此前 v0.4 曾定主对话独占 120B。
//
// 口径：`ZERG_CHAT_MAIN_MODEL` 显式给了就用它；没给 ⇒ **跟子对话默认同一个**
//
//	（不是写死一个名字，因为子对话默认本身可由 `zerg chat default` 改）。
//	这样「想分开」只需设一个 env，「想统一」什么都不用做 —— 默认值是最不容易出错的那个。
func mainChatModel() string {
	if v := strings.TrimSpace(os.Getenv("ZERG_CHAT_MAIN_MODEL")); v != "" {
		return v
	}
	return defaultChatModel()
}
