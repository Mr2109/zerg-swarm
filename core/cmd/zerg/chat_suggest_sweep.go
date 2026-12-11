// chat_suggest_sweep.go —— T61 壳侧采集（2026-11-06）：正文里的 `建议N：…` ⇒ 候选池。
//
// 设计出处（唯一真源）：`<状态目录>/建议闭环-设计-20261106.md` §3 ②「壳侧兜底（覆盖率主路）」：
//
//	assistant 消息**落库之后**在 chat 服务里挂 post-turn 钩子，正则逐行抽 `建议N：…`；没有号 ⇒ 建行
//	`want=raw`、`why` 空；**写不进 ⇒ 一行进错误件，绝不阻断对话回合**（对话是主业务，采集是旁路）。
//
// 本件落点（壳侧 · 与设计稿的「chat 服务」一字之差，回执点名）：壳进程在 `chat send` / `chat ask` /
// REPL 拿到服务端 `done`（＝消息已落库那一份正文 `done.content`）之后**同进程**跑一遍 ——
// 不新开 goroutine、不改任何既有输出：正文与 rc 逐字不变，失败只落
// `<状态目录>/chat-suggest-errors/<会话>.jsonl`。
//
// 池行口径（照 T59 池件，不加新键以外的语义）：
//
//	source=egg · status=pending · ttl_days=7 · seen=1 · created_at=RFC3339Nano
//	raw    = 原句（该行原文，未改写）
//	want   = 去掉「建议N：」后的正文
//	origin = `<session_id>#<message_id>`（新键 · 老行无此键 ⇒ 读作空）
//	trusted= true 仅当「蛋显式 `gap idea add` 的同 fp 行」被本钩子合并时（新键 · 老行读作 false）
//	fp     = `gapSuggestionFP(want, "")`（T59 指纹口径；壳侧无锚 ⇒ anchor 为空）
//
// 合并纪律（同 `gap idea add` 的幂等键 = `(source, fp)`）：同 `source=egg` 同 `fp` ⇒ **不新增行**，
// 只把 `seen` +1、`trusted=true`、`origin` 为空时补链（✗ 不改蛋写的 `want/why/anchor`）。
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	// chatSuggestErrDir —— 旁路失败件目录（设计稿 §3「失败面」；本件把设计稿的 `suggestion-sweep-errors.jsonl`
	// 按**会话**分件 —— 定位到哪一轮更好查，且单件不会被很多轮写成几 MB）。
	chatSuggestErrDir = "chat-suggest-errors"
	// chatSuggestSource —— 壳侧采集的池行来源（`source` 四值闭集里的 `egg`）。
	chatSuggestSource = "egg"
)

var (
	// ★ IDEA-0B（2026-12-10 · Mr2109 拍「记意见只能是缺陷和优化」）：
	//   **采集只认「障碍：」**。为什么不是「建议N」：那是宪法强填的格式（每轮必给 3 条），
	//   产出的 87% 是"建议增加日志/建议补测试"这类没有落点的套话 —— 池里 1355 条绝大多数是它。
	//   上游已断源（宪法改「遇到障碍才记」+ PromptRev），这里是**下游兜底**：
	//   即便有旧提示词的会话再吐「建议N」，也不再进主池，只落旁路件计数（可审计、可回滚）。
	chatObstacleLineRe = regexp.MustCompile(`^障碍[ \t　]*[：:][ \t　]*(.+)$`)
	// chatSuggestLineRe —— **旁路识别用**（不再进主池）：`建议1：…` / `建议 1：…`（全角数字 １-９ 也收）。
	chatSuggestLineRe = regexp.MustCompile(`^建议[ \t　]*[1-9１-９][ \t　]*[：:、.．][ \t　]*(.+)$`)
	// chatSuggestOrdBulletRe —— 列表形态：行首序号 + `建议`：`1. 建议1：…` / `2、建议：…`。
	chatSuggestOrdBulletRe = regexp.MustCompile(`^[1-9１-９][ \t　]*[.．、)][ \t　]*建议[ \t　]*([1-9１-９][ \t　]*)?[：:、.．][ \t　]*(.+)$`)
	// chatSuggestLookRe / chatSuggestLookOrdRe —— 「像建议但解析不了」的嗅探（只为落错误件，不落池）：
	// `建议2 …`（缺分隔符）/ `建议：…`（缺号）/ `建议0：…`（号不在 1-9）。普通行文「建议你先跑测试」
	// 的第二字是汉字 ⇒ 不命中，不会给每一轮都记一条噪声。
	chatSuggestLookRe    = regexp.MustCompile(`^建议[ \t　]*([0-9０-９]+|[：:])`)
	chatSuggestLookOrdRe = regexp.MustCompile(`^[0-9０-９]+[ \t　]*[.．、)]?[ \t　]*建议`)
)

// chatSuggestItem —— 一行抽出来的候选（`Raw` = 原句 · `Want` = 去前缀正文 · `FP` = T59 指纹）。
type chatSuggestItem struct {
	Raw  string
	Want string
	FP   string
	// v0.7 主张面（提交者自报；缺省空）
	Anchor string
	Impact string
	Repro  string
}

// chatSuggestTrimLine —— 行首列表记号 / 引用号 / 加粗记号不是正文，先削掉（最多两层：`- **建议1：…`）。
func chatSuggestTrimLine(line string) string {
	t := strings.TrimSpace(line)
	for i := 0; i < 2; i++ {
		for _, p := range []string{"- ", "* ", "+ ", "• ", "· ", "> ", "**", "__"} {
			if strings.HasPrefix(t, p) {
				t = strings.TrimSpace(strings.TrimPrefix(t, p))
			}
		}
	}
	return t
}

// chatSuggestParse —— 逐行抽 `建议N：…`。返回 (抽到的候选, 「像建议但解析不了」的原句)。
//
// 只认**行首**形态：正文中间的「…建议1：…」（叙述里的引用）不算一条 —— 宁可漏收也不误收，
// 误收会直接污染分诊队列（设计稿 §4「误并会静默吃掉一条真建议」的同一取舍）。
func chatSuggestParse(content string) (items []chatSuggestItem, bad []string, bypass []string) {
	body := strings.ReplaceAll(content, "\r\n", "\n")
	for _, raw := range strings.Split(body, "\n") {
		t := chatSuggestTrimLine(raw)
		if t == "" {
			continue
		}
		want := ""
		if m := chatObstacleLineRe.FindStringSubmatch(t); m != nil {
			want = m[1] // ★ 主形态（IDEA-0B）：`障碍：<现象>…`
		} else if m := chatSuggestLineRe.FindStringSubmatch(t); m != nil {
			bypass = append(bypass, t) // ★ 建议N ⇒ 旁路（不进主池）
			continue
		} else if m := chatSuggestOrdBulletRe.FindStringSubmatch(t); m != nil {
			bypass = append(bypass, t)
			continue
		} else if chatSuggestLookRe.MatchString(t) || chatSuggestLookOrdRe.MatchString(t) {
			bad = append(bad, t)
			continue
		} else {
			continue
		}
		want = strings.TrimSpace(strings.TrimLeft(want, "*_"))
		if want == "" {
			bad = append(bad, t)
			continue
		}
		sym, anc, imp, rep := chatSuggestClauseParse(want)
		// v0.7：现象取自尾段前那句；无尾段 ⇒ sym == want（老格式 FP 逐字不变）。
		items = append(items, chatSuggestItem{Raw: t, Want: sym, FP: gapSuggestionFP(sym, ""), Anchor: anc, Impact: imp, Repro: rep})
	}
	return items, bad, bypass
}

// chatSuggestImpactClosed —— 影响面六值闭集（与 `gapImpactClosed` 同源 `family_gap.go:171`）。
var chatSuggestImpactClosed = gapImpactClosed

// chatSuggestClauseParse —— 解析 `建议N：<现象>〔锚=<件:行>｜面=<六值>｜复现=<命令>〕` 的尾段。
// 返回 (现象, 锚, 面, 复现)。无尾段 / 尾段未闭合 ⇒ 三格全空、现象原文照回（**绝不丢行**）。
// `面` 不在六值闭集 ⇒ 该格留空（整行仍收）。
func chatSuggestClauseParse(s string) (symptom, anchor, impact, repro string) {
	s = strings.TrimSpace(s)
	i := strings.Index(s, "〔")
	if i < 0 {
		return s, "", "", ""
	}
	j := strings.LastIndex(s, "〕")
	if j < i {
		return s, "", "", "" // 未闭合 ⇒ 视为无尾段
	}
	symptom = strings.TrimSpace(s[:i])
	body := s[i+len("〔") : j]
	body = strings.ReplaceAll(body, "｜", "|")
	for _, seg := range strings.Split(body, "|") {
		seg = strings.TrimSpace(seg)
		k, v, ok := strings.Cut(seg, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		switch k {
		case "锚":
			anchor = v
		case "面":
			if gapIn(chatSuggestImpactClosed, v) {
				impact = v
			}
		case "复现":
			repro = v
		}
	}
	if symptom == "" {
		symptom = strings.TrimSpace(s) // 尾段前没内容 ⇒ 退回整行，别产出空条目
	}
	return symptom, anchor, impact, repro
}

// chatSuggestApply —— 一次锁内把这一轮的候选写进池（幂等键与 `gap idea add` 同口径：`(source, fp)`）。
func chatSuggestApply(sid, msgID string, items []chatSuggestItem) error {
	origin := sid + "#" + msgID
	day := time.Now().Format("20060102")
	_, err := gapPoolApply(func(fresh gapPool) (mainL, archL, newL []string, err error) {
		lines := append([]string{}, fresh.Lines...)
		// 同 fp 的老行下标（只认 `source=egg` 的行 —— 别的来源同句是**另一条**，照 add 的幂等键）。
		at := map[string]int{}
		for i, c := range fresh.Cands {
			if c.Source != chatSuggestSource {
				continue
			}
			if _, ok := at[c.FP]; !ok {
				at[c.FP] = i
			}
		}
		known := append([]gapCandidate{}, fresh.Cands...) // 取号基线（含本批已排的新行）
		planned := []gapCandidate{}
		plannedAt := map[string]int{}
		touched := false
		for _, it := range items {
			if fi, ok := at[it.FP]; ok {
				fc := fresh.Cands[fi]
				seen := gapSeenNext(fc)
				fc.Seen, fc.Trusted = &seen, true // 蛋显式 add 过的同句被壳侧再次看到 ⇒ 可信
				if fc.Origin == "" {
					fc.Origin = origin // 只补链：已有的 origin 不动
				}
				b, merr := json.Marshal(fc)
				if merr != nil {
					return nil, nil, nil, merr
				}
				lines[fi] = string(b)
				fresh.Cands[fi] = fc // 同批再撞同一 fp ⇒ 只再加一次 seen
				touched = true
				continue
			}
			if pi, ok := plannedAt[it.FP]; ok {
				if planned[pi].Seen != nil {
					n := *planned[pi].Seen + 1
					planned[pi].Seen = &n
				}
				continue
			}
			one := 1
			cand := gapCandidate{
				Source: chatSuggestSource, Raw: it.Raw, Want: it.Want,
				CreatedAt: gapNow(), TTLDays: gapPoolTTLDays, Status: "pending",
				FP: it.FP, Origin: origin, Seen: &one,
				// v0.7 主张面：提交者自报的锚/面/复现 —— 只是主张，✗ 不是核证证据。
				ClaimedAnchor: it.Anchor, ClaimedImpact: it.Impact, ClaimedRepro: it.Repro,
				ClaimedBy: "egg",
			}
			cand.CID = gapPoolNextCID(known, day) // 号不复用：基线含本批已排的行
			known = append(known, cand)
			plannedAt[it.FP] = len(planned)
			planned = append(planned, cand)
		}
		newL = make([]string, 0, len(planned))
		for _, c := range planned {
			b, merr := json.Marshal(c)
			if merr != nil {
				return nil, nil, nil, merr
			}
			newL = append(newL, string(b))
		}
		if touched {
			return lines, nil, newL, nil
		}
		return nil, nil, newL, nil
	})
	return err
}

// chatSuggestSafeName —— 会话 id 当件名：只留 `[A-Za-z0-9._-]`（✗ 不让 id 里的斜杠/点段跑到别的目录）。
func chatSuggestSafeName(sid string) string {
	var b strings.Builder
	for _, r := range sid {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}

// chatSuggestErrAppend —— 旁路失败**只落一行**：`<状态目录>/chat-suggest-errors/<会话>.jsonl`。
//
// 连错误件都写不进 ⇒ 静默放弃：本函数的全部语义是「不阻断回合」，在旁路里再抛错等于把对话拖下水。
func chatSuggestErrAppend(sid, msgID, reason string) {
	dir := filepath.Join(stateDirOf(), chatSuggestErrDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	name := chatSuggestSafeName(sid)
	if name == "" {
		name = "unknown"
	}
	f, err := os.OpenFile(filepath.Join(dir, name+".jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	b, merr := json.Marshal(map[string]string{
		"ts": gapNow(), "session": sid, "message_id": msgID, "reason": reason,
	})
	if merr != nil {
		return
	}
	_, _ = f.WriteString(string(b) + "\n")
}

// chatSuggestBypassAppend —— 「建议N」旁路件：`<状态目录>/chat-suggest-bypass-<YYYY-MM-DD>.jsonl`。
//
// 为什么"隔离"而不是"丢弃"（Mr2109「面对缺失默认补齐保留」）：
// 断源之后若发现某类真意见被误伤，旁路件是唯一可回捞的凭据；
// 同时它天然给出一个日计数 —— 上游提示词是否真断了，看这个件是否还在长。
func chatSuggestBypassAppend(sid, msgID string, lines []string) error {
	dir := filepath.Dir(gapPoolPath())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(dir, "chat-suggest-bypass-"+gapNow()[:10]+".jsonl")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	ts := gapNow()
	for _, l := range lines {
		rec := map[string]string{"sid": sid, "msg_id": msgID, "at": ts, "raw": l}
		b, err := json.Marshal(rec)
		if err != nil {
			continue
		}
		if _, err := f.Write(append(b, '\n')); err != nil {
			return err
		}
	}
	return nil
}

// chatSuggestSweep —— 壳侧采集的唯一入口（**无返回值 · 无 panic 面**）：解析 ⇒ 入池；任一步失败 ⇒ 错误件一行。
//
// 何时不算失败（静默跳过，不记错误件）：正文空 / 没有 message_id（＝服务端没回落库 id，无从挂 origin）。
// 何时算失败：① 有「像建议却解析不了」的行；② 池件取锁 / 写盘 / 读回对拍失败。
func chatSuggestSweep(sid, msgID, content string) {
	sid, msgID = strings.TrimSpace(sid), strings.TrimSpace(msgID)
	if sid == "" || msgID == "" || strings.TrimSpace(content) == "" {
		return
	}
	items, bad, bypass := chatSuggestParse(content)
	if len(bypass) > 0 {
		// ★ IDEA-0B：旁路隔离件（**不进主池**）—— 按日一件，追加写；只计数不判定。
		if err := chatSuggestBypassAppend(sid, msgID, bypass); err != nil {
			chatSuggestErrAppend(sid, msgID, "旁路件写不进："+err.Error())
		}
	}
	if len(bad) > 0 {
		chatSuggestErrAppend(sid, msgID,
			fmt.Sprintf("有 %d 行像建议但解析不了（首例：%s）", len(bad), firstLine(bad[0])))
	}
	if len(items) == 0 {
		return
	}
	if err := chatSuggestApply(sid, msgID, items); err != nil {
		chatSuggestErrAppend(sid, msgID, "池件写不进："+err.Error())
	}
}
