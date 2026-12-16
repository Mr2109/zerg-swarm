// family_ai.go —— `zerg ai chat`：茧内**唯一**的模型面命令（P2 · bridge-cli）。
//
// 形态（v3 §1.3 最小命令面 + Q-B 拍定）：
//
//	zerg ai chat <提示>                       一次一条连接，打完就退（一进程一命令）
//	zerg ai chat --batch <req.jsonl|->        一个进程跑 N 个请求（**只握手一次**）
//	zerg ai chat ... --stats                  打逐跳 p50/p95 表（2c 的读数来源）
//	zerg ai chat ... --timeout 90s            整趟预算（单发 / 批量都收得住）
//
// 为什么是这两档而不是"长连接常驻"（Q-B）：stub 是"一进程一命令"，复用连接要常驻守护进程，
// 那东西自带一套生命周期 / 升级 / 崩溃恢复 —— 为了省 5% 的握手成本不值。批量档才是
// "大量小调用"的正解：一个进程 N 个请求，天然只握手一次。
//
// 六条口径（都是判据，不是文风）：
//
//	① **端点与模型现读**：`ZERG_AI_SOCKET` ＞ `ZERG_AI_BASE`（传输）；模型 = 旗标 ＞ env ＞
//	   broker `/health` ＞ 内建缺省**并明告**。✗ 没有任何一处读静态表（见 ai_resolve.go）。
//	② **令牌只出占位符**：客户端从 `ZERG_AI_TOKEN_FILE` 读（内容恒为 `zerg-broker`）；
//	   没有令牌面 ⇒ 拒执（✗ 不兜底成"免认证"）。
//	③ **批量档失败不掩盖**：逐条报 `ok`，任一条失败 ⇒ 退码 1，且 stderr 点名第几条；
//	   已成功的那几条照旧打出来（✗ 整批回滚 —— 这层没有事务语义，假装有更坏）。
//	④ **`--stats` 的数字全部来自实测**：p50/p95 由本轮 N 条的 `Timing` 算，缺项报 `—`，
//	   ✗ 不拿名义值（5/30/120 s）冒充。
//	⑤ **逐条带 id**：批量档每一行输出（成功 / 失败 / 未跑）都带本条 id（件里给了 `id` 就用它，
//	   没给就用序号 1..N）；同一批里 id 撞车 ⇒ 用法错（退 2）—— 撞车的 id 等于没有 id。
//	   ★ id 只活在**命令层**（`aiChatItem`），✗ 不进 `cocoon.ChatRequest`：那会被逐字序列化
//	   进请求体，多一个键就打掉上游前缀缓存（`ai_client.go` 口径④）。
//	⑥ **超时收得住，且收在"不再发请求"上**：`--timeout` 是**整趟**预算（单发 = 这一条，
//	   批量 = 整批）。批量档预算到点后**剩下的条目一律不再发请求**，但照旧逐条出一行
//	   （`ok:false` ＋ 明确原因）—— 批量档 stdout 是 NDJSON 面，缺行比多行更难查；
//	   已发出去的那一条被 ctx 撤掉（`http.Client.Do` 返回、连接随 Transport 收）。
//
// 并发口径（硬约束，不是调参项）：批量档**串行**（并发恒 1）。传输层 `MaxIdleConns=1`，
// 并发只会在这条连接上排队，还多出"哪条先回"的不确定；而本档要的是**可数的握手次数**
// 与**逐条可定位的 id**，不是吞吐。⇒ 不设 `--concurrency`、✗ 不造并发负载。
//
// 退码闭集 0/1/2（与 cocoon 族同口径）：
//
//	0 成功（批量档 = 全部成功）· 1 请求失败 / 超时 / 端点不可用 · 2 用法错或配置非法
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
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
	"id", "ok", "content", "error", "model", "model_source", "endpoint", "endpoint_kind",
	"requests", "dialed", "reused",
	"ms", "first_byte_ms", "dial_ms", "p50_ms", "p95_ms",
}

// aiChatTimeoutFlag — `--timeout <时长>`（可选；空 ⇒ 客户端缺省）。
const aiChatTimeoutFlag = "--timeout"

// aiChatWallclockSlack — 本命令的 `--timeout` 与全局墙钟是**同一枚时长**（两枚钟赛跑）：
// 命令自己的预算到点后还要逐条打「未跑」/失败行再退 1，墙钟若同时到点就只剩 11（items:[]）。
// 给一段宽限让命令先收工（与 `cocoon exec` 的 slack 同一手法，见 wallclock.go:wallclockDeadline）。
const aiChatWallclockSlack = 2 * time.Second

// aiChatBatchMaxBytes — 批量件上限。上限存在的意义是"读不完的件不把进程拖死"（✗ 省内存）：
// 一个进程跑 N 条，N 是几十量级，8 MiB 足够宽。
const aiChatBatchMaxBytes = 8 << 20

// aiChatItem — 批量档的一条：**外部 id** ＋ 请求体。
//
// ★ 为什么不给 `cocoon.ChatRequest` 加一个 `ID` 字段：那个结构体是**线上字节**
// （`ai_client.go` 口径④：除 model/messages/stream 外不加字段）。id 是命令层的
// 定位面，跟上游无关 ⇒ 在这一层包起来，请求体一个字节都不变。
type aiChatItem struct {
	// ID — 本条的把位（件里给的 `id`，缺省 = 序号 1..N）。
	ID string
	// Req — 真发出去的请求体。
	Req cocoon.ChatRequest
}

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
		fmt.Fprintf(stderr, "用法：%s ai chat <提示> | --stdin-json <串> | --batch <req.jsonl|-> "+
			"[--model 名] [--timeout <时长>] [--stats] [--json <字段>]\n", progName)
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
		fmt.Fprintf(stderr, "用法：%s ai chat <提示> | --stdin-json <串> | --batch <req.jsonl|-> "+
			"[--model 名] [--timeout <时长>] [--stats] [--json <字段>]\n", progName)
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
		items, lerr := aiChatLoadBatch(batch)
		if lerr != nil {
			inv.setErr("usage", "ai_chat_bad_batch", lerr.Error())
			fmt.Fprintf(stderr, "%s: 批量件读不进来：%v\n", progName, lerr)
			return exitUsage
		}
		return aiChatRunBatch(ctx, inv, stdout, stderr, c, items, stats)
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
		msg := aiChatErrText(rerr, ctx)
		inv.setErr("failed", "ai_chat_failed", msg)
		fmt.Fprintf(stderr, "%s: 对话失败（%s）：%s\n", progName, c.Endpoint(), msg)
		// ★ 预算到点由**本条命令**先判：`--timeout` 同时是全局墙钟旗标（两枚钟赛跑），
		//   钉住结论 ⇒ 墙钟到点时交回这枚码（1），不覆盖成 11 —— 11 只会说「等不起」，
		//   而这枚码带着「为什么没等到」（见 wallclock.go 的 GAP-20261029-15 与 cmd 的 slack）。
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			wallclockPinVerdict(exitFail, "ai chat 请求超时（--timeout 到点 · "+msg+"）")
		}
		return exitFail
	}
	// 人面只出正文（`zerg ai chat "…" > out.txt` 要能用）；机器面走六键包封。
	if inv.jsonGiven {
		return listCmd(inv, stdout, stderr, aiChatFields, []map[string]string{aiChatRow(res, c, "1")})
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

// aiChatLoadBatch — 读批量件（`-` = stdin）。收两种输入形态：
//
//	NDJSON：每行一条请求（空行与 `#` 开头的注释行跳过）
//	JSON 数组：整件是一个 `[{…},…]`（人手工拼批量件时常见这形）
//
// 每条的形状由 `aiChatParseItem` 收（`{"messages":…}` / `{"prompt":…}` / 裸字符串），
// 外加一格可选 `id`。
func aiChatLoadBatch(path string) ([]aiChatItem, error) {
	raw, err := aiChatReadBatchSource(path)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(string(raw)) == "" {
		return nil, fmt.Errorf("批量件里没有任何请求（每行一条 JSON，或整件一个 JSON 数组）")
	}
	var items []aiChatItem
	if strings.HasPrefix(strings.TrimSpace(string(raw)), "[") {
		items, err = aiChatLoadBatchArray(raw)
	} else {
		items, err = aiChatLoadBatchLines(raw)
	}
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("批量件里没有任何请求（每行一条 JSON，或整件一个 JSON 数组）")
	}
	// ★ 缺省 id = **序号（1 起）**：逐条 id 是判据，不是可选装饰 —— 没有 id 的批，
	//   失败行只能靠 i 认，而两个进程的 i 会撞。
	for i := range items {
		if items[i].ID == "" {
			items[i].ID = strconv.Itoa(i + 1)
		}
	}
	// ★ 同批 id 撞车 ⇒ 退 2：撞车的 id 等于没有 id（"第几条失败"又回到数序号）。
	seen := make(map[string]int, len(items))
	for i, it := range items {
		if prev, ok := seen[it.ID]; ok {
			return nil, fmt.Errorf("id %q 重复（第 %d 条与第 %d 条）⇒ 逐条 id 必须能唯一定位", it.ID, prev, i+1)
		}
		seen[it.ID] = i + 1
	}
	return items, nil
}

// aiChatReadBatchSource — 批量件全文（`-` = stdin；超过上限即报错，不截断）。
func aiChatReadBatchSource(path string) ([]byte, error) {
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
	raw, err := io.ReadAll(io.LimitReader(rd, aiChatBatchMaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > aiChatBatchMaxBytes {
		return nil, fmt.Errorf("批量件超过 %d MiB 上限", aiChatBatchMaxBytes>>20)
	}
	return raw, nil
}

// aiChatLoadBatchLines — NDJSON 形态。报错点名**行号**（行号是给人照着改的）。
func aiChatLoadBatchLines(raw []byte) ([]aiChatItem, error) {
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	var out []aiChatItem
	n := 0
	for sc.Scan() {
		n++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		it, err := aiChatParseItem([]byte(line))
		if err != nil {
			return nil, fmt.Errorf("第 %d 行：%w", n, err)
		}
		out = append(out, it)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// aiChatLoadBatchArray — JSON 数组形态。报错点名**项号**。
func aiChatLoadBatchArray(raw []byte) ([]aiChatItem, error) {
	var elems []json.RawMessage
	if err := json.Unmarshal(raw, &elems); err != nil {
		return nil, fmt.Errorf("JSON 数组解不出：%w", err)
	}
	out := make([]aiChatItem, 0, len(elems))
	for i, e := range elems {
		it, err := aiChatParseItem(e)
		if err != nil {
			return nil, fmt.Errorf("第 %d 项：%w", i+1, err)
		}
		out = append(out, it)
	}
	return out, nil
}

// aiChatParseItem — 一行 / 数组里的一项 / 一串 JSON ⇒ 一条（id ＋ 请求体）。
//
// 收三种形状（都是为了让人手写得动）：
//
//	{"id":"a","messages":[{"role":"user","content":"…"}]}   完整形（id 可选）
//	{"prompt":"…"}                                          简写形（等价于一条 user 消息）
//	"…"                                                     裸字符串
func aiChatParseItem(raw []byte) (aiChatItem, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return aiChatItem{}, fmt.Errorf("空输入")
	}
	if strings.HasPrefix(trimmed, `"`) {
		var s string
		if err := json.Unmarshal([]byte(trimmed), &s); err != nil {
			return aiChatItem{}, fmt.Errorf("裸字符串解不出：%w", err)
		}
		return aiChatItem{Req: cocoon.ChatRequest{Messages: []cocoon.ChatMessage{{Role: "user", Content: s}}}}, nil
	}
	var probe struct {
		ID        string               `json:"id"`
		Prompt    string               `json:"prompt"`
		Messages  []cocoon.ChatMessage `json:"messages"`
		Model     string               `json:"model"`
		MaxTokens int                  `json:"max_tokens"`
	}
	if err := json.Unmarshal([]byte(trimmed), &probe); err != nil {
		return aiChatItem{}, fmt.Errorf("不是可解 JSON：%w", err)
	}
	if probe.Prompt != "" && len(probe.Messages) > 0 {
		return aiChatItem{}, fmt.Errorf("`prompt` 与 `messages` 只能给一个")
	}
	if probe.Prompt != "" {
		probe.Messages = []cocoon.ChatMessage{{Role: "user", Content: probe.Prompt}}
	}
	if len(probe.Messages) == 0 {
		return aiChatItem{}, fmt.Errorf("既没有 `messages` 也没有 `prompt`")
	}
	for _, m := range probe.Messages {
		if strings.TrimSpace(m.Role) == "" {
			return aiChatItem{}, fmt.Errorf("消息缺 role")
		}
	}
	return aiChatItem{
		ID:  strings.TrimSpace(probe.ID),
		Req: cocoon.ChatRequest{Model: probe.Model, Messages: probe.Messages, MaxTokens: probe.MaxTokens},
	}, nil
}

// aiChatParseRequest — 只要请求体的一档（`--stdin-json` / 单发用）：id 对单发无定位意义，丢掉。
func aiChatParseRequest(raw []byte) (cocoon.ChatRequest, error) {
	it, err := aiChatParseItem(raw)
	if err != nil {
		return cocoon.ChatRequest{}, err
	}
	return it.Req, nil
}

// aiChatRunBatch — 批量档：**一个进程、一条连接、串行**跑 N 条。
//
// 三条判据（与件头 ③⑤⑥ 一一对应）：
//
//	① 某条失败**不拖死整批**：记一行、继续下一条；
//	② 每一行（成功 / 失败 / 未跑）都带 id，NDJSON 与 `--json` 两面同 id；
//	③ 预算（`--timeout`）到点**不再发请求**，但剩余条目照样逐条出一行（"未跑"可分辨），
//	   最终退码非 0 —— ✗ 不许因为"剩下的没跑"就当成功。
func aiChatRunBatch(ctx context.Context, inv *invocation, stdout, stderr io.Writer, c *cocoon.AIClient, items []aiChatItem, stats bool) int {
	if ctx == nil {
		ctx = context.Background()
	}
	failed, skipped := 0, 0
	timings := make([]cocoon.Timing, 0, len(items))
	rows := make([]map[string]string, 0, len(items))
	for i, it := range items {
		req := it.Req
		if req.Model == "" {
			req.Model = c.Model
		}
		// ③ 预算到点 ⇒ 这一条**不发**（发了也只会拿到同一个 ctx 错，白占时间与日志）。
		if cerr := ctx.Err(); cerr != nil {
			skipped++
			reason := aiChatNotRunReason(cerr)
			fmt.Fprintf(stderr, "%s: 第 %d 条未跑（id %s）：%s\n", progName, i+1, it.ID, reason)
			rows = append(rows, aiChatFailRow(it, req, reason))
			if !inv.jsonGiven {
				aiChatWriteLine(stdout, map[string]any{"i": i + 1, "id": it.ID, "ok": false, "skipped": true, "error": reason})
			}
			continue
		}
		res, err := c.Chat(ctx, req)
		if err != nil {
			failed++
			reason := aiChatErrText(err, ctx)
			fmt.Fprintf(stderr, "%s: 第 %d 条失败（id %s）：%s\n", progName, i+1, it.ID, reason)
			rows = append(rows, aiChatFailRow(it, req, reason))
			if !inv.jsonGiven {
				// 一行 JSON 报错也要打：批量档的 stdout 是 NDJSON 面，缺行比多行更难查。
				aiChatWriteLine(stdout, map[string]any{"i": i + 1, "id": it.ID, "ok": false, "error": reason})
			}
			continue
		}
		timings = append(timings, res.Timing)
		rows = append(rows, aiChatRow(res, c, it.ID))
		if !inv.jsonGiven {
			aiChatWriteLine(stdout, map[string]any{
				"i": i + 1, "id": it.ID, "ok": true, "model": res.Model,
				"ms": round1(res.Timing.TotalMs), "reused": res.Reused,
				"content": res.Content,
			})
		}
	}
	st := c.Stats()
	if inv.jsonGiven {
		return listCmd(inv, stdout, stderr, aiChatFields, rows)
	}
	p50, p95 := aiChatPercentiles(timings)
	fmt.Fprintf(stderr, "%s: 批量完成 %d 条（失败 %d · 未跑 %d）· 端点 %s · 模型 %s（来源 %s）· 连接 建 %d / 复用 %d · p50 %.1f ms / p95 %.1f ms\n",
		progName, len(items), failed, skipped, c.Endpoint(), c.Model, c.ModelSource, st.Dialed, st.Reused, p50, p95)
	if stats {
		aiChatStatsTable(stderr, "batch", timings, st)
	}
	if failed > 0 || skipped > 0 {
		detail := fmt.Sprintf("%d/%d 条失败", failed, len(items))
		if skipped > 0 {
			detail = fmt.Sprintf("%d/%d 条失败 · %d 条未跑（预算到点）", failed, len(items), skipped)
		}
		inv.setErr("failed", "ai_chat_batch_partial", detail)
		// ★ 预算到点 ⇒ 钉住结论（退 1）：墙钟到点会覆盖成 11 并把 items:[] 抹平，
		//   而「哪几条没跑」正是这一档要给的读数（见 cmdtable 的 wallclockSlack）。
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			wallclockPinVerdict(exitFail, "ai chat 批量超时（"+detail+" · 已逐条给出未跑行）")
		}
		return exitFail
	}
	return exitOK
}

// aiChatWriteLine — 批量档 stdout 的一行 NDJSON（失败行也带 id：逐条可定位是判据）。
func aiChatWriteLine(w io.Writer, v map[string]any) {
	line, err := json.Marshal(v)
	if err != nil {
		return
	}
	fmt.Fprintln(w, string(line))
}

// aiChatErrText — 把"预算到点"从普通失败里分出来。
//
// ★ 判据：✗ 把超时混成"上游 5xx"。混了的话人会去查上游，而真因是 `--timeout` 给短了。
func aiChatErrText(err error, ctx context.Context) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) || (ctx != nil && errors.Is(ctx.Err(), context.DeadlineExceeded)) {
		return "超时（--timeout 到点）：" + err.Error()
	}
	if errors.Is(err, context.Canceled) {
		return "已取消：" + err.Error()
	}
	return err.Error()
}

// aiChatNotRunReason — 预算到点后"这一条没发出去"的原因（与"发了但失败"必须可分辨）。
func aiChatNotRunReason(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "未跑：--timeout 预算已到（" + err.Error() + "）"
	}
	return "未跑：" + err.Error()
}

// aiChatRow — 一行机器面（字段表见 aiChatFields；`p50_ms`/`p95_ms` 由汇总档另填）。
func aiChatRow(res cocoon.ChatResult, c *cocoon.AIClient, id string) map[string]string {
	st := c.Stats()
	row := map[string]string{
		"id":            id,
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

// aiChatFailRow — 失败 / 未跑的一行机器面（`ok:false` ＋ 原因；id 与成功行同源）。
func aiChatFailRow(it aiChatItem, req cocoon.ChatRequest, reason string) map[string]string {
	return map[string]string{
		"id":    it.ID,
		"ok":    "false",
		"error": reason,
		"model": req.Model,
	}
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
