// family_ai.go —— `zerg ai chat`：茧内**唯一**的模型面命令（P2 · bridge-cli）。
//
// 形态（v3 §1.3 最小命令面 + Q-B 拍定）：
//
//	zerg ai chat <提示>                       一次一条连接，打完就退（一进程一命令）
//	zerg ai chat --batch <req.jsonl|->        一个进程跑 N 个请求（**只握手一次**）
//	zerg ai chat ... --stats                  打逐跳 p50/p95 表（2c 的读数来源）
//
// 为什么是这两档而不是"长连接常驻"（Q-B）：stub 是"一进程一命令"，复用连接要常驻守护进程，
// 那东西自带一套生命周期 / 升级 / 崩溃恢复 —— 为了省 5% 的握手成本不值。批量档才是
// "大量小调用"的正解：一个进程 N 个请求，天然只握手一次。
//
// 四条口径（都是判据，不是文风）：
//
//	① **端点与模型现读**：`ZERG_AI_SOCKET` ＞ `ZERG_AI_BASE`（传输）；模型 = 旗标 ＞ env ＞
//	   broker `/health` ＞ 内建缺省**并明告**。✗ 没有任何一处读静态表（见 ai_resolve.go）。
//	② **令牌只出占位符**：客户端从 `ZERG_AI_TOKEN_FILE` 读（内容恒为 `zerg-broker`）；
//	   没有令牌面 ⇒ 拒执（✗ 不兜底成"免认证"）。
//	③ **批量档失败不掩盖**：逐条报 `ok`，任一条失败 ⇒ 退码 1，且 stderr 点名第几条；
//	   已成功的那几条照旧打出来（✗ 整批回滚 —— 这层没有事务语义，假装有更坏）。
//	④ **`--stats` 的数字全部来自实测**：p50/p95 由本轮 N 条的 `Timing` 算，缺项报 `—`，
//	   ✗ 不拿名义值（5/30/120 s）冒充。
//
// 退码闭集 0/1/2（与 cocoon 族同口径）：
//
//	0 成功（批量档 = 全部成功）· 1 请求失败 / 端点不可用 · 2 用法错或配置非法
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/cocoon"
)

// aiChatFields — `--json` 可取的全部字段。
var aiChatFields = []string{
	"ok", "content", "model", "model_source", "endpoint", "endpoint_kind",
	"requests", "dialed", "reused",
	"ms", "first_byte_ms", "dial_ms", "p50_ms", "p95_ms",
}

// aiChatTimeoutFlag — `--timeout <时长>`（可选；空 ⇒ 客户端缺省）。
const aiChatTimeoutFlag = "--timeout"

// cmdAIChat — `zerg ai chat` 的入口（参数解析 + 分档）。
//
// ★ 顺序是有判据的：**先把用法错判完，再碰端点/环境**。
//
//	反过来（先建客户端）会让"输入三选一都不给"在**没有茧环境**时退 2、在**有茧环境**时也退 2，
//	但两句原因不同 —— 外部（矩阵 / 探针）就分不清"用法错"与"环境没配"。
//	用法错应当是**环境无关**的：这也是 must-fail 矩阵能给它一条稳定 case 的前提。
func cmdAIChat(inv *invocation, stdout, stderr io.Writer) int {
	batch := strings.TrimSpace(inv.flagVal("--batch"))
	stdinJSON := strings.TrimSpace(inv.flagVal("--stdin-json"))
	stats := inv.hasFlag("--stats")
	prompt := strings.TrimSpace(strings.Join(inv.args, " "))

	given := 0
	for _, ok := range []bool{batch != "", stdinJSON != "", prompt != ""} {
		if ok {
			given++
		}
	}
	if given != 1 {
		inv.setErr("usage", "ai_chat_needs_input", "输入三选一：<提示> / --stdin-json / --batch")
		fmt.Fprintf(stderr, "%s: 输入必须三选一（提示 / --stdin-json / --batch），实得 %d 个\n", progName, given)
		fmt.Fprintf(stderr, "用法：%s ai chat <提示> | --batch <req.jsonl|-> [--stats] [--json <字段>]\n", progName)
		return exitUsage
	}

	ctx := context.Background()
	if v := strings.TrimSpace(inv.flagVal(aiChatTimeoutFlag)); v != "" {
		d, derr := time.ParseDuration(v)
		if derr != nil || d <= 0 {
			inv.setErr("usage", "ai_chat_bad_timeout", "--timeout 要一个正的时长（如 90s）")
			fmt.Fprintf(stderr, "%s: --timeout %q 不是合法时长（要正的时长，如 90s）\n", progName, v)
			return exitUsage
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, d)
		defer cancel()
	}

	c, cerr := cocoon.NewAIClientFromEnv()
	if cerr != nil {
		// ★ 端点/令牌面缺失是**配置**问题（退码 2），不是"请求失败"（1）：
		//   给人一个"重试也没用"的正确信号。
		inv.setErr("usage", "ai_chat_no_endpoint", cerr.Error())
		fmt.Fprintf(stderr, "%s: AI 面不可用：%v\n", progName, cerr)
		fmt.Fprintf(stderr, "  茧内应带 ZERG_AI_SOCKET（推荐）或 ZERG_AI_BASE ＋ ZERG_AI_TOKEN_FILE；"+
			"宿主侧先 `%s cocoon broker start`\n", progName)
		fmt.Fprintf(stderr, "用法：%s ai chat <提示> | --batch <req.jsonl|-> [--stats] [--json <字段>]\n", progName)
		return exitUsage
	}
	if v := strings.TrimSpace(inv.modelWant); v != "" {
		c.Model, c.ModelSource = v, cocoon.AISourceOption
	}

	model, source, aerr := aiChatResolveModel(ctx, c, stderr)
	if aerr != nil {
		inv.setErr("failed", "ai_chat_model_unresolved", aerr.Error())
		fmt.Fprintf(stderr, "%s: 模型 id 解析不出来：%v\n", progName, aerr)
		return exitFail
	}
	c.Model, c.ModelSource = model, source

	if batch != "" {
		reqs, lerr := aiChatLoadBatch(batch)
		if lerr != nil {
			inv.setErr("usage", "ai_chat_bad_batch", lerr.Error())
			fmt.Fprintf(stderr, "%s: 批量件读不进来：%v\n", progName, lerr)
			return exitUsage
		}
		return aiChatRunBatch(inv, stdout, stderr, c, reqs, stats)
	}

	var req cocoon.ChatRequest
	if stdinJSON != "" {
		r, perr := aiChatParseRequest([]byte(stdinJSON))
		if perr != nil {
			inv.setErr("usage", "ai_chat_bad_json", perr.Error())
			fmt.Fprintf(stderr, "%s: --stdin-json 解析失败：%v\n", progName, perr)
			return exitUsage
		}
		req = r
	} else {
		req = cocoon.ChatRequest{Messages: []cocoon.ChatMessage{{Role: "user", Content: prompt}}}
	}
	if req.Model == "" {
		req.Model = c.Model
	}
	res, rerr := c.Chat(ctx, req)
	if rerr != nil {
		inv.setErr("failed", "ai_chat_failed", rerr.Error())
		fmt.Fprintf(stderr, "%s: 对话失败（%s）：%v\n", progName, c.Endpoint(), rerr)
		return exitFail
	}
	// 人面只出正文（`zerg ai chat "…" > out.txt` 要能用）；机器面走六键包封。
	if inv.jsonGiven {
		return listCmd(inv, stdout, stderr, aiChatFields, []map[string]string{aiChatRow(res, c)})
	}
	fmt.Fprint(stdout, res.Content)
	if !strings.HasSuffix(res.Content, "\n") {
		fmt.Fprintln(stdout)
	}
	if stats {
		aiChatStatsTable(stderr, "single", []cocoon.Timing{res.Timing}, c.Stats())
	}
	return exitOK
}

// aiChatResolveModel — 模型 id 的现读顺序：旗标 ＞ env（已在 client 里）＞ broker `/health` ＞ 内建并明告。
//
// ★ 为什么 `/health` 排在 env 之后而不是之前：env 是**这一趟的显式意图**（人在茧里敲的），
//
//	`/health` 是"这一面现在在服务什么"。前者优先才符合"我让你用什么就用什么"。
//
// ★ 内建缺省这一档**必打明告**（`aiWarnPrefix` 同一句），并且说明怎么固定 ——
//
//	"默默用一个可能过时的模型名"正是本单要消灭的那一格。
func aiChatResolveModel(ctx context.Context, c *cocoon.AIClient, stderr io.Writer) (string, string, error) {
	if strings.TrimSpace(c.Model) != "" {
		return c.Model, c.ModelSource, nil
	}
	if h, err := c.Health(ctx); err == nil && strings.TrimSpace(h.Model) != "" {
		return h.Model, "health:" + h.ModelSource, nil
	} else if err != nil {
		fmt.Fprintf(stderr, "%s: 读 broker /health 失败（%v）⇒ 继续按内建缺省解析\n", progName, err)
	}
	fmt.Fprintf(stderr, "%s: 警告：AI 解析降级 —— 没有 --model、没有 %s、broker /health 也读不到模型 ⇒ "+
		"用内建缺省 %s（要固定请设 %s 或 --model）\n", progName, cocoon.EnvAIModel, cocoon.BuiltinAIModel(), cocoon.EnvAIModel)
	return cocoon.BuiltinAIModel(), cocoon.AISourceBuiltin, nil
}

// aiChatLoadBatch — 读批量件（`-` = stdin）。每行一条请求（NDJSON）。
func aiChatLoadBatch(path string) ([]cocoon.ChatRequest, error) {
	var rd io.Reader
	if path == "-" {
		rd = os.Stdin
	} else {
		fh, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer fh.Close()
		rd = fh
	}
	sc := bufio.NewScanner(rd)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	var out []cocoon.ChatRequest
	n := 0
	for sc.Scan() {
		n++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		req, err := aiChatParseRequest([]byte(line))
		if err != nil {
			return nil, fmt.Errorf("第 %d 行：%w", n, err)
		}
		out = append(out, req)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("批量件里没有任何请求行（每行一条 JSON）")
	}
	return out, nil
}

// aiChatParseRequest — 一行 / 一串 JSON ⇒ 一条请求。
//
// 收三种形状（都是为了让人手写得动）：
//
//	{"messages":[{"role":"user","content":"…"}]}   完整形
//	{"prompt":"…"}                                 简写形（等价于一条 user 消息）
//	"…"                                            裸字符串
func aiChatParseRequest(raw []byte) (cocoon.ChatRequest, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return cocoon.ChatRequest{}, fmt.Errorf("空输入")
	}
	if strings.HasPrefix(trimmed, `"`) {
		var s string
		if err := json.Unmarshal([]byte(trimmed), &s); err != nil {
			return cocoon.ChatRequest{}, fmt.Errorf("裸字符串解不出：%w", err)
		}
		return cocoon.ChatRequest{Messages: []cocoon.ChatMessage{{Role: "user", Content: s}}}, nil
	}
	var probe struct {
		Prompt    string               `json:"prompt"`
		Messages  []cocoon.ChatMessage `json:"messages"`
		Model     string               `json:"model"`
		MaxTokens int                  `json:"max_tokens"`
	}
	if err := json.Unmarshal([]byte(trimmed), &probe); err != nil {
		return cocoon.ChatRequest{}, fmt.Errorf("不是可解 JSON：%w", err)
	}
	if probe.Prompt != "" && len(probe.Messages) > 0 {
		return cocoon.ChatRequest{}, fmt.Errorf("`prompt` 与 `messages` 只能给一个")
	}
	if probe.Prompt != "" {
		probe.Messages = []cocoon.ChatMessage{{Role: "user", Content: probe.Prompt}}
	}
	if len(probe.Messages) == 0 {
		return cocoon.ChatRequest{}, fmt.Errorf("既没有 `messages` 也没有 `prompt`")
	}
	for _, m := range probe.Messages {
		if strings.TrimSpace(m.Role) == "" {
			return cocoon.ChatRequest{}, fmt.Errorf("消息缺 role")
		}
	}
	return cocoon.ChatRequest{Model: probe.Model, Messages: probe.Messages, MaxTokens: probe.MaxTokens}, nil
}

// aiChatRunBatch — 批量档：**一个进程、一条连接**跑 N 条。
func aiChatRunBatch(inv *invocation, stdout, stderr io.Writer, c *cocoon.AIClient, reqs []cocoon.ChatRequest, stats bool) int {
	ctx := context.Background()
	failed := 0
	timings := make([]cocoon.Timing, 0, len(reqs))
	rows := make([]map[string]string, 0, len(reqs))
	for i, req := range reqs {
		if req.Model == "" {
			req.Model = c.Model
		}
		res, err := c.Chat(ctx, req)
		if err != nil {
			failed++
			fmt.Fprintf(stderr, "%s: 第 %d 条失败：%v\n", progName, i+1, err)
			rows = append(rows, map[string]string{"ok": "false", "model": req.Model, "requests": strconv.Itoa(i + 1)})
			if !inv.jsonGiven {
				// 一行 JSON 报错也要打：批量档的 stdout 是 NDJSON 面，缺行比多行更难查。
				line, _ := json.Marshal(map[string]any{"i": i + 1, "ok": false, "error": err.Error()})
				fmt.Fprintln(stdout, string(line))
			}
			continue
		}
		timings = append(timings, res.Timing)
		rows = append(rows, aiChatRow(res, c))
		if !inv.jsonGiven {
			line, _ := json.Marshal(map[string]any{
				"i": i + 1, "ok": true, "model": res.Model,
				"ms": round1(res.Timing.TotalMs), "reused": res.Reused,
				"content": res.Content,
			})
			fmt.Fprintln(stdout, string(line))
		}
	}
	st := c.Stats()
	if inv.jsonGiven {
		return listCmd(inv, stdout, stderr, aiChatFields, rows)
	}
	p50, p95 := aiChatPercentiles(timings)
	fmt.Fprintf(stderr, "%s: 批量完成 %d 条（失败 %d）· 端点 %s · 模型 %s（来源 %s）· 连接 建 %d / 复用 %d · p50 %.1f ms / p95 %.1f ms\n",
		progName, len(reqs), failed, c.Endpoint(), c.Model, c.ModelSource, st.Dialed, st.Reused, p50, p95)
	if stats {
		aiChatStatsTable(stderr, "batch", timings, st)
	}
	if failed > 0 {
		inv.setErr("failed", "ai_chat_batch_partial", fmt.Sprintf("%d/%d 条失败", failed, len(reqs)))
		return exitFail
	}
	return exitOK
}

// aiChatRow — 一行机器面（字段表见 aiChatFields；`p50_ms`/`p95_ms` 由汇总档另填）。
func aiChatRow(res cocoon.ChatResult, c *cocoon.AIClient) map[string]string {
	st := c.Stats()
	row := map[string]string{
		"ok":            "true",
		"content":       res.Content,
		"model":         res.Model,
		"model_source":  c.ModelSource,
		"endpoint":      c.Endpoint(),
		"endpoint_kind": c.EndpointKind(),
		"requests":      strconv.Itoa(st.Requests),
		"dialed":        strconv.Itoa(st.Dialed),
		"reused":        strconv.Itoa(st.Reused),
		"ms":            round1(res.Timing.TotalMs),
		"first_byte_ms": round1(res.Timing.FirstByteMs),
		"dial_ms":       round1(res.Timing.DialMs),
	}
	return row
}

// aiChatPercentiles — 最近秩百分位（N 小时比插值更诚实；批量档 N 常是 20）。
func aiChatPercentiles(ts []cocoon.Timing) (p50, p95 float64) {
	if len(ts) == 0 {
		return 0, 0
	}
	vals := make([]float64, 0, len(ts))
	for _, t := range ts {
		vals = append(vals, t.TotalMs)
	}
	sort.Float64s(vals)
	pick := func(q float64) float64 {
		idx := int(q * float64(len(vals)))
		if idx >= len(vals) {
			idx = len(vals) - 1
		}
		if idx < 0 {
			idx = 0
		}
		return vals[idx]
	}
	return pick(0.50), pick(0.95)
}

// aiChatStatsTable — 逐跳 p50/p95 表（2c 的读数来源；缺项报 `—`，✗ 不补 0）。
func aiChatStatsTable(w io.Writer, mode string, ts []cocoon.Timing, st cocoon.AIClientStats) {
	if len(ts) == 0 {
		fmt.Fprintf(w, "（%s：没有成功的请求可统计）\n", mode)
		return
	}
	type hop struct {
		name string
		get  func(cocoon.Timing) float64
	}
	hops := []hop{
		{"本端·建连 dial", func(t cocoon.Timing) float64 { return t.DialMs }},
		{"本端·首字节 ttfb", func(t cocoon.Timing) float64 { return t.FirstByteMs }},
		{"本端·总计 total", func(t cocoon.Timing) float64 { return t.TotalMs }},
		{"broker·拨上游", func(t cocoon.Timing) float64 { return t.BrokerUpstreamMs }},
		{"broker·读回包", func(t cocoon.Timing) float64 { return t.BrokerReadMs }},
	}
	fmt.Fprintf(w, "%s: 逐跳 p50/p95（n=%d · 建连 %d / 复用 %d）\n", mode, len(ts), st.Dialed, st.Reused)
	fmt.Fprintf(w, "  %-18s %10s %10s\n", "跳", "p50(ms)", "p95(ms)")
	for _, h := range hops {
		var vals []float64
		zero := 0
		for _, t := range ts {
			v := h.get(t)
			if v <= 0 {
				zero++
				continue
			}
			vals = append(vals, v)
		}
		if len(vals) == 0 {
			fmt.Fprintf(w, "  %-18s %10s %10s\n", h.name, "—", "—")
			continue
		}
		sort.Float64s(vals)
		pick := func(q float64) float64 {
			idx := int(q * float64(len(vals)))
			if idx >= len(vals) {
				idx = len(vals) - 1
			}
			return vals[idx]
		}
		fmt.Fprintf(w, "  %-18s %10.1f %10.1f\n", h.name, pick(0.5), pick(0.95))
		_ = zero
	}
}

func round1(f float64) string { return strconv.FormatFloat(float64(int64(f*10+0.5))/10, 'f', 1, 64) }
