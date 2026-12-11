// flow_review.go —— `zerg flow review`：把「喂料件 → 模型审 → 写审查件」串成一条（T6c）。
//
// 为什么需要这条命令（两路独立勘察得出同一结论）：
//
//	· edge-node（参与者视角）：链上唯一「✗ 没有命令能写它」的件就是 review.json；
//	· Mr2109（命令序列）：第 4→5→6 三步里，第 5 步只能人肉手填 —— 全链唯一的真缺口。
//
// 不补它，`require_review: true` 等于给自己上锁：声明了必须有审查件，却没有办法产出。
//
// 形状（先钉死后写）：
//
//	① 现算喂料件（复用 review-input 的构建函数，✗ 另写一份）
//	② 起**只读**会话，把「契约 + 喂料件全文」喂给模型
//	③ 解析：空正文 / 非 JSON / 字段缺失 / verdict 不在闭集 / reasons 空 / evidence_refs 指向不存在的节
//	   ⇒ 一律落 verdict=unparsed（✗ 落 approve，✗ 不写件）
//	④ 落 <状态目录>/plan-reviews/<PLAN>.<rev>.json，带 input_path / input_digest / reviewer_*
//
// 退码：0 = 落件成功（approve 与 reject 都算成功）· 1 = 模型没交出可用 JSON（已落 unparsed）· 2 = 前置/参数不满足
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const flowReviewUsage = "zerg flow review <计划件> [--model <名>] [--host <机>] [--out <审查件>] [--json <字段>] [--dry-run | --yes]"

// flowReviewContract —— 给模型的契约（edge-node 起草 · 本处逐字收编，删掉了它的说明性前后缀）。
// 三条纪律与 T6b 的闸口径一致：只认事实 / 证据不足给 need_more / 读不到给 unparsed。
const flowReviewContract = `【输出格式 · 硬性 · 优先级最高】

第①条（格式）：最终输出必须且只能是一段 JSON。首行第一个字符必须是 {，末行最后一个字符必须是 }。
除该段 JSON 外不得输出任何字符（✗ 前后缀、✗ 空行、✗ 解释）。
第②条（禁言）：禁止任何解释与推理过程，禁止「我认为/如下/综上/因此」，禁止 Markdown 围栏。
第③条（取值）：verdict 闭集只有 approve / reject / need_more；三项都不适用时写 unparsed。

最小可抄示例（照此形状填空，✗ 改键名）：
{
"verdict": "need_more",
"reasons": ["证据不足：喂料件未给出该项的现算摘要"],
"evidence_refs": ["§2 步 1"]
}

【判定纪律】
1. 只依据喂料件里写明的事实判定，✗ 凭印象、推测或外部知识；
2. 证据不足或关键信息缺失 ⇒ need_more（✗ 凭印象 approve）；
3. approve 也必须给 reasons，并让 evidence_refs 指向喂料件里真实存在的节号/步号；
4. evidence_refs 只许写喂料件里找得到的编号，找不到就不写。

【读不到时】喂料件为空/读不到/无法理解 ⇒ 只输出：
{"verdict":"unparsed","reasons":["未能读取或理解喂料件内容"]}

喂料件开始
`

// flowReviewReply —— 模型输出解析后的形状（与 plan_review.go 的 planReview 同字段名，便于直接落件）。
type flowReviewReply struct {
	Verdict      string   `json:"verdict"`
	Reasons      []string `json:"reasons"`
	EvidenceRefs []string `json:"evidence_refs"`
}

func cmdFlowReview(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) != 1 || strings.TrimSpace(inv.args[0]) == "" {
		fmt.Fprintf(stderr, "%s: 用法：%s\n", progName, flowReviewUsage)
		return exitUsage
	}
	planPath, err := filepath.Abs(strings.TrimSpace(inv.args[0]))
	if err != nil {
		return flowReviewErr(stderr, "计划件路径解析失败："+err.Error())
	}
	raw, err := os.ReadFile(planPath)
	if err != nil {
		return flowReviewErr(stderr, "计划件读不出来："+err.Error())
	}
	doc, err := planCheckLoad(raw)
	if err != nil {
		return flowReviewErr(stderr, "计划件不是合法意图件："+err.Error())
	}
	planID := strings.TrimSpace(doc.PlanID)
	if planID == "" {
		return flowReviewErr(stderr, "计划件缺 plan_id —— 审查件无从定身份")
	}
	rev := flowRevisionOf(doc)

	// `--model` 走解析器的专用位（main.go:2812 写 inv.modelWant），✗ 从 kv 或原始 argv 偷读。
	model := strings.TrimSpace(inv.modelWant)
	if model == "" {
		return flowReviewErr(stderr, "缺 --model：审查者必须是**指定模型**（✗ 让壳自己猜，那会让「谁审的」不可追）")
	}
	machine := strings.TrimSpace(inv.flagVal("--host"))
	if machine == "" {
		return flowReviewErr(stderr, "缺 --host：审查钉在哪台机（✗ 隐式换机）")
	}
	// ★ 2026-12-10（门131 破承诺 · BLK2）：改读**规范字段** `inv.dryRun`（原来走 raw 旗标扫描，
	//   行为虽正确但门131 的判据只认 `inv.dryRun` ⇒ 被误判成「旗标是摆设」）。行为一字不变。
	if inv.dryRun {
		fmt.Fprintln(stdout, "（干跑）将会：现算喂料件 → 起只读会话（"+model+"@"+machine+"）→ 落审查件 "+planReviewPath(planID, rev)+"；零副作用、未起模型调用")
		return exitOK
	}
	if !flowHasRawFlag(inv, "--yes") {
		return flowReviewErr(stderr, "缺 --yes：本命令会起一次真实模型调用（写面 · 要显式确认）")
	}

	// ① 喂料件（与 review-input 同一构建函数）。
	feed := flowBuildReviewInput(planPath, raw, doc, nil, planCheckFindings(doc, planCommandRoots()))
	feedPath := strings.TrimSpace(inv.flagVal("--out"))
	if feedPath == "" {
		feedPath = filepath.Join(os.TempDir(), "zerg-review-feed-"+planID+".md")
	}
	feedPath, _ = filepath.Abs(feedPath)
	if werr := os.WriteFile(feedPath, []byte(feed), 0o644); werr != nil {
		return flowReviewErr(stderr, "喂料件落盘失败："+werr.Error())
	}
	feedDigest := planSHA256Of([]byte(feed))

	// ② 会话 + 只读发送（走 CLI 自己的命令面 —— 「虫族 CLI 是万能地基」）。
	sid, rc := flowReviewNewSession(model, machine, planID, stderr)
	if rc != exitOK {
		return rc
	}
	reply, rc := flowReviewSend(sid, machine, feed, stderr)
	if rc != exitOK {
		return rc
	}

	// ③+④ 解析 → 校验 → 落件（失败一律落 unparsed，✗ 静默放过）。
	r, note := flowReviewParse(reply, feed)

	rv := planReview{
		PlanID: planID, Revision: rev,
		Verdict: r.Verdict, Reasons: r.Reasons, EvidenceRefs: r.EvidenceRefs,
		InputPath: feedPath, InputDigest: feedDigest,
		ReviewerSession: sid, ReviewerModel: model, ReviewerMachine: machine,
		ReviewedAt: time.Now().UTC().Format(time.RFC3339),
	}
	if strings.TrimSpace(note) != "" {
		rv.Reasons = append([]string{note}, rv.Reasons...)
	}
	body, _ := json.MarshalIndent(rv, "", "  ")
	p := planReviewPath(planID, rev)
	if merr := os.MkdirAll(filepath.Dir(p), 0o755); merr != nil {
		return flowReviewErr(stderr, "审查件目录建不了："+merr.Error())
	}
	if werr := os.WriteFile(p, append(body, '\n'), 0o644); werr != nil {
		return flowReviewErr(stderr, "审查件落盘失败："+werr.Error())
	}

	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		return emitSelected(stdout, stderr, inv, inv.path, inv.fields, []map[string]string{{
			"path": p, "plan_id": planID, "revision": rev, "verdict": rv.Verdict,
			"session": sid, "model": model, "machine": machine,
		}}, nil)
	}
	fmt.Fprintf(stdout, "✓ 审查件 ⇒ %s（verdict=%s · 会话 %s · %s）\n", p, rv.Verdict, sid, machine)
	if rv.Verdict == planReviewUnparsed {
		fmt.Fprintf(stderr, "✗ 模型没交出可用 JSON ⇒ 已落 unparsed（plan run 会拒跑）；理由见审查件\n")
		return exitFail
	}
	return exitOK
}

// flowReviewParse —— 从模型输出里取 JSON 并校验（一处口径，✗ 两处各判）。
// 返回（判词, 说明）；任何不合格都降级为 unparsed 并给出人面原因。
func flowReviewParse(reply, feed string) (flowReviewReply, string) {
	out := flowReviewReply{Verdict: planReviewUnparsed}
	trim := strings.TrimSpace(reply)
	if trim == "" {
		return out, "模型交白卷（输出为空）"
	}
	// 取**最后一个**含 verdict 的平衡对象：壳可能在 JSON 前后带进度行。
	js := flowReviewExtractJSON(trim)
	if js == "" {
		return out, "模型输出里找不到 JSON 对象"
	}
	var r flowReviewReply
	if err := json.Unmarshal([]byte(js), &r); err != nil {
		return out, "模型输出的 JSON 解析失败：" + err.Error()
	}
	known := false
	for _, v := range planReviewVerdicts {
		if r.Verdict == v {
			known = true
			break
		}
	}
	if !known {
		return out, fmt.Sprintf("verdict=%q 不在闭集（%s）", r.Verdict, strings.Join(planReviewVerdicts, "|"))
	}
	if r.Verdict != planReviewUnparsed {
		if len(r.Reasons) == 0 {
			return flowReviewReply{Verdict: planReviewUnparsed}, "verdict=" + r.Verdict + " 却没给理由"
		}
		for _, ref := range r.EvidenceRefs {
			if ref == "" {
				continue
			}
			if !flowRefFound(ref, feed) {
				// Mr2109 复核点名的最危险一态：证据引用指向不存在的节 —— 看着完整的假证。
				return flowReviewReply{Verdict: planReviewUnparsed},
					"evidence_refs 指向喂料件里不存在的节：" + ref + "（证据链断裂 ⇒ 整份作废）"
			}
		}
	}
	return r, ""
}

// flowRefFound —— 这条证据引用在喂料件里**找得到**吗。
//
// 实测两类写法都要认：模型写 `§1 版本与身份`，喂料件标题是 `## 1 版本与身份`；
// 也有只写 `§3` 的。判据是「指向真实存在的节/步」，✗ 要求逐字相同 ——
// 逐字相等会把合法引用判成假证（第一版就是这么把 approve 打成 unparsed 的）。
func flowRefFound(ref, feed string) bool {
	r := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(ref), "§"))
	if r == "" {
		return true
	}
	if strings.Contains(feed, ref) || strings.Contains(feed, r) {
		return true
	}
	// 只给编号（"3" / "3 过程账"）：认 `## 3` 与 `### 步 3` 两种标题形态。
	num := ""
	for _, c := range r {
		if c >= '0' && c <= '9' {
			num += string(c)
			continue
		}
		break
	}
	if num != "" {
		return strings.Contains(feed, "## "+num) || strings.Contains(feed, "### 步 "+num)
	}
	return false
}

// flowReviewExtractJSON —— 找最后一个 {…}（含 verdict 键）的平衡串。
func flowReviewExtractJSON(s string) string {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] != '}' {
			continue
		}
		depth := 0
		for j := i; j >= 0; j-- {
			switch s[j] {
			case '}':
				depth++
			case '{':
				depth--
				if depth == 0 {
					cand := s[j : i+1]
					if strings.Contains(cand, "\"verdict\"") {
						return cand
					}
					j = -1
				}
			}
		}
	}
	return ""
}

// flowReviewNewSession —— 起一个审查会话（`chat new`）。
func flowReviewNewSession(model, machine, planID string, stderr io.Writer) (string, int) {
	self, err := os.Executable()
	if err != nil {
		return "", flowReviewErr(stderr, "取不到自身可执行件："+err.Error())
	}
	out, cerr := exec.Command(self, "chat", "new", "--model", model, "--machine", machine,
		"--title", "审查："+planID, "--json", "session_id").Output()
	if cerr != nil {
		return "", flowReviewErr(stderr, "起审查会话失败："+cerr.Error()+" "+strings.TrimSpace(string(out)))
	}
	sid := flowReviewField(string(out), "session_id")
	if sid == "" {
		return "", flowReviewErr(stderr, "起审查会话没拿到 session_id："+strings.TrimSpace(string(out)))
	}
	return sid, exitOK
}

// flowReviewSend —— 把契约 + 喂料件喂进只读会话，返回模型输出。
func flowReviewSend(sid, machine, feed string, stderr io.Writer) (string, int) {
	self, err := os.Executable()
	if err != nil {
		return "", flowReviewErr(stderr, "取不到自身可执行件："+err.Error())
	}
	pf, err := os.CreateTemp("", "zerg-review-prompt-*.txt")
	if err != nil {
		return "", flowReviewErr(stderr, "提示件落盘失败："+err.Error())
	}
	defer os.Remove(pf.Name())
	if _, werr := pf.WriteString(flowReviewContract + "\n" + feed + "\n喂料件结束\n"); werr != nil {
		pf.Close()
		return "", flowReviewErr(stderr, "提示件写入失败："+werr.Error())
	}
	pf.Close()

	cmd := exec.Command(self, "chat", "send", "--session", sid, "--host", machine,
		"--read-only", "--timeout", "900s", "--prompt-file", pf.Name())
	out, cerr := cmd.Output()
	if cerr != nil {
		return "", flowReviewErr(stderr, "审查请求失败："+cerr.Error()+" "+strings.TrimSpace(string(out)))
	}
	// ★ 取**全文**：实测模型的思考流里会先写下 JSON 的开头（`{"verdict":"need_more","reasons":[`），
	//   运行期按「思考 → 正文」切分时那道边界正好切在 JSON 中间 ⇒ stdout 里的正文是从 reasons 中间开始的。
	//   只读 content 会让解析恒失败（真读数：reasoning 尾 90 字 = `…{"verdict":"need_more","reasons":[`，
	//   content 头 = `声明的步1…`，两段正好接上）。故拼接 reasoning + content。
	if full, ok := flowReviewFullText(self, sid); ok && strings.TrimSpace(full) != "" {
		return full, exitOK
	}
	return string(out), exitOK
}

// flowReviewFullText —— 取该会话**最后一条**消息的 reasoning + content（拼起来才是完整输出）。
func flowReviewFullText(self, sid string) (string, bool) {
	out, err := exec.Command(self, "chat", "show", "--session", sid,
		"--json", "content,reasoning", "--limit", "1").Output()
	if err != nil {
		return "", false
	}
	// 人面告警行走 stderr；stdout 是纯 JSON（首行可能带 ⚠ 前缀 ⇒ 从第一个 { 起截）。
	raw := string(out)
	if i := strings.Index(raw, "{"); i > 0 {
		raw = raw[i:]
	}
	var doc struct {
		Items []struct {
			Content   string `json:"content"`
			Reasoning string `json:"reasoning"`
		} `json:"items"`
	}
	if jerr := json.Unmarshal([]byte(raw), &doc); jerr != nil || len(doc.Items) == 0 {
		return "", false
	}
	it := doc.Items[len(doc.Items)-1]
	// ✗ 不许加任何分隔符：切点可能落在 JSON **字符串内部**，加一个换行就成了非法字符
	//   （实测：`invalid character '\n' in string literal`）。零分隔直接接回原文。
	return it.Reasoning + it.Content, true
}

// flowReviewField —— 从 `--json` 输出里取一个字符串字段（够用即止，✗ 引一个 JSON 库只为取一格）。
func flowReviewField(s, key string) string {
	needle := "\"" + key + "\":\""
	i := strings.Index(s, needle)
	if i < 0 {
		return ""
	}
	rest := s[i+len(needle):]
	if j := strings.IndexByte(rest, '"'); j >= 0 {
		return rest[:j]
	}
	return ""
}

// flowHasRawFlag —— 原始 argv 里有没有这枚**裸旗标**（同上：通用解析器只认各族的旗标表）。
func flowHasRawFlag(inv *invocation, name string) bool {
	for _, a := range inv.orig {
		if a == name {
			return true
		}
	}
	return false
}

func flowReviewErr(stderr io.Writer, msg string) int {
	fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
	return exitUsage
}
