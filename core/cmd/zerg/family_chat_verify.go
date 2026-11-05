// family_chat_verify.go —— `zerg chat verify <session> [--limit N]`（缺口 GAP-20261030-03 · P2）。
//
// 它回答**一个问题**：会话里那些「rc=0 · sha … · 已写 N 件」的回执，是不是**内核真发的**？
//
// 判法：逐条取 `[EXEC x-<8hex>]` 块，看紧跟其后的 `[SIG …]` 行 —— 三态（✗ 没有第四态）：
//
//	ok        签名对得上（内核发的，字段没被改）
//	bad       签名对不上 / rc 与签名自相矛盾 / 算法不认 / 字段残缺
//	unsigned  没有 `[SIG …]` 行（旧历史 · 或模型自己编的那一段）
//
// ★★ 两条口径（本命令的全部性格都在这里）：
//
//	① **未签名 ≠ ok**：`unsigned` 单独出现就退 1 —— 旧历史因此天然「不能当已取证」。
//	   这正是今晚的病根：假回执**格式与真回执一模一样**，肉眼分不出；签名面把「分不出」变成
//	   「一眼看出没签」。「只读不写」：本命令不落库、不回填、不改任何消息。
//	② **密钥缺失 ⇒ 8**（`blocked`）：验签要本机密钥（`~/.zerg/exec-receipt.key`）。读不到时
//	   **✗ 不降级成空密钥**（那等于任何人都能签）、也 ✗ 不把「验不了」说成「过了」。
//
// 退码：0 = 本页每条回执都 ok（或本会话压根没有回执）· 1 = 出现 bad 或 unsigned ·
// 8 = 密钥缺失/坏 · 12 = 打不到主控 · 4 = 未认证（走 `chatCall` 的统一分档）。
package main

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/chat"
)

// chatVerifyFields —— `--json` 可取字段（本命令 `row` 的键名与这里必须逐字一致：
// `marshalObjectRegistered` 对「在册但本行缺键」是整键略去 ⇒ 表里写了、row 没填就静默少一格）。
var chatVerifyFields = []string{"state", "exec_id", "rc", "signed_at", "message_id", "role", "detail"}

// chatVerifyLimitDefault —— 缺省只验**最后** 20 条回执（一段会话可能几十条工具回执；
// 验签是穷举面，全量由 `--limit` 显式要求）。
const chatVerifyLimitDefault = 20

func cmdChatVerify(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr)
	}
	pos := ""
	if len(inv.args) > 0 {
		pos = inv.args[0]
	}
	sid, rc := chatSessionFromInv(inv, stderr, pos)
	if rc != exitOK {
		return rc
	}
	limit := chatVerifyLimitDefault
	if inv.hasFlag("--limit") {
		n, err := strconv.Atoi(strings.TrimSpace(inv.flagVal("--limit")))
		if err != nil || n <= 0 {
			return chatReportErr(inv, stderr, "usage", "bad_limit",
				fmt.Sprintf("`--limit %s` 不是正整数", inv.flagVal("--limit")), exitCodeOf("usage"))
		}
		limit = n
	}
	// ★ ① 密钥**先**取：缺失即 8。放在打主控之前 —— 没有密钥就没有「验签」这件事，
	//   先拉一趟会话再报「没密钥」只会让人误以为读面出了问题。
	key, err := chat.LoadExecSigKey()
	if err != nil {
		return chatReportErr(inv, stderr, "blocked", "sig_key_missing",
			fmt.Sprintf("回执签名密钥不可用 ⇒ 验不了签，退码 8（✗ 不拿空密钥凑、✗ 不把「没密钥」当「过了」）：%v\n下一步：设 %s=<32 字节 hex 的密钥件> 再跑 `%s chat verify %s`（口径 `%s chat verify --help`）", err, chat.ExecSigKeyEnv, progName, sid, progName),
			exitCodeOf("blocked"))
	}
	var resp jsonObj
	if rc := chatCall(inv, newClient(), http.MethodGet, "/api/chat/sessions/"+sid, "", &resp, stderr); rc != exitOK {
		return rc
	}
	msgs := asList(resp["messages"])
	var blocks []chat.ExecReceipt
	for _, it := range msgs {
		o := asObj(it)
		if o == nil {
			continue
		}
		// 回执可能出现的位置：`role=tool` 的工具消息（ZERG_LOOP_PERSIST=1 时落库），
		// 以及**助手正文里转抄的那一份**（实测本机 DB：`[EXEC …` 全在 assistant 消息里 ——
		// 模型把回执抄进回答）。两处都要验：被编造的恰恰是「回答里那一段」。
		blocks = append(blocks, chat.ExtractExecReceipts(cell(o["content"]), cell(o["id"]), cell(o["role"]))...)
	}
	total := len(blocks)
	if len(blocks) > limit {
		blocks = blocks[total-limit:]
	}
	rows := make([]map[string]string, 0, len(blocks))
	nOK, nBad, nUnsigned := 0, 0, 0
	for _, r := range blocks {
		state, detail := chat.VerifyExecReceipt(r, key)
		switch state {
		case chat.ExecReceiptOK:
			nOK++
		case chat.ExecReceiptBad:
			nBad++
		default:
			nUnsigned++
		}
		rows = append(rows, map[string]string{
			"state":      state,
			"exec_id":    r.ExecID,
			"rc":         firstNonEmpty(r.RCPrefix, r.SigRC),
			"signed_at":  r.SigSignedAt,
			"message_id": r.MessageID,
			"role":       r.Role,
			"detail":     detail,
		})
	}
	// 判词（机器面看退码，人面看这一行）。
	verdict := "ok"
	switch {
	case nBad > 0:
		verdict = "failed"
	case nUnsigned > 0:
		verdict = "unverified"
	}
	inv.metaAddJSON("total", strconv.Itoa(total))
	inv.metaAddJSON("checked", strconv.Itoa(len(rows)))
	if inv.jsonGiven {
		if rc := selectJSONList(stdout, stderr, inv, inv.path, inv.fields, rows); rc != exitOK {
			return rc
		}
	} else if len(rows) == 0 {
		fmt.Fprintf(stdout, "（本会话没有工具回执：0 条 —— 无回执可验，✗ 这不是「全部通过」的意思）\n")
	} else {
		display := []string{"state", "exec_id", "rc", "signed_at", "message_id", "detail"}
		table := make([][]string, 0, len(rows))
		for _, r := range rows {
			table = append(table, []string{r["state"], r["exec_id"], cvDash(r["rc"]),
				cvDash(r["signed_at"]), r["message_id"], cvDash(r["detail"])})
		}
		renderRows(stdout, stderr, inv.tty && !inv.plain, display, table)
	}
	fmt.Fprintf(stderr, "%s: 会话 %s · 回执 %d 条（本页验 %d 条）⇒ ok %d · bad %d · unsigned %d · verdict=%s\n",
		progName, sid, total, len(rows), nOK, nBad, nUnsigned, verdict)
	if nBad > 0 {
		fmt.Fprintf(stderr, "%s: ✗ 有 %d 条回执**签名对不上** —— 这些不是内核发的（或发出后被改过），别拿它当证据\n",
			progName, nBad)
		return exitCodeOf("failed")
	}
	if nUnsigned > 0 {
		fmt.Fprintf(stderr, "%s: ⚠ 有 %d 条回执**没有签名** —— 旧历史或模型自编的都长这样，**不能当已取证**（GAP-20261030-03）\n",
			progName, nUnsigned)
		return exitCodeOf("failed")
	}
	return exitOK
}

// cvDash —— 可选格（rc / signed_at / detail）为空时打 `-`。
//
// ✗ 不用 `orDash`：那个帮手是**必填位参数**的占位文案（「位置参数里要写明 id/名」），
// 把 unsigned 回执的「没有签名时间」打成那句，会让人以为命令用错了。
func cvDash(v string) string {
	if strings.TrimSpace(v) == "" {
		return "-"
	}
	return v
}

// firstNonEmpty —— 取第一个非空（`rc=` 行优先于签名行里的 rc：前者是「模型看到的那个值」）。
func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
