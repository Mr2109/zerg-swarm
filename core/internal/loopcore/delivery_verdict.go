package loopcore

import "strings"

// 交付判别 —— **多视角综合**，不靠单一读数下结论。
//
// 为什么要有（2026-11-12 实测）：四次施工任务全部 exit_kind=natural、wrote_ever=false、
// total_write_ok=0，模型二十多轮只读不写就交卷，还编了一句「系统按正文闸收回工具」。
// 单看任何一个视角都判不出来：
//
//	· 只看内核 ⇒ natural（"正常结束"，像是成功）
//	· 只看行为账 ⇒ early_exit_suspected=true（怀疑，但不构成判决）
//	· 只看引用闸 ⇒ 2 条无据（可以说成"措辞不严谨"）
//
// 三个视角**同时**指向"没落盘还硬交卷"，才判未交付。
//
// 视角口径（各自独立取数，互不代替）：
//
//	kernel   内核退出原因（natural/max_rounds/round_timeout/wall_clock/…）
//	behavior 本会话是否**真的写过盘**（wroteEver）+ 写成功次数（writeOK）
//	claims   收尾正文里**无据**的断言条数（引用闸口径）
type DeliveryVerdict struct {
	Verdict  string // delivered / undelivered / partial
	Reason   string // 机器可读：ok / no_write_no_evidence / interrupted / unsupported_claims
	Detail   string // 人读一行：三视角读数并列
	HitViews []string
}

// DeliveryVerdictOf —— 三视角合判。**任一路缺失就如实说缺，不补零**。
//
// 判法（刻意保守：只有"多视角同时指向"才判未交付）：
//  1. 非自然结束（max_rounds / round_timeout / wall_clock / loopguard_*）⇒ undelivered/interrupted
//  2. natural + 没写过盘 + 有无据断言 ⇒ undelivered/no_write_no_evidence
//  3. natural + 没写过盘 + 无无据断言 ⇒ partial（可能本就是只读任务：不判死，但要标）
//  4. 写过盘 + 有无据断言 ⇒ partial（交了，但有话没证据）
//  5. 写过盘 + 无无据断言 ⇒ delivered
//
// ★ 2026-12-10（Mr2109 开工 · 设计稿 v0.4 · D3）：任务类型声明。
//
//	read  = 只读任务（勘察/调研/诊断）：以"结论完整 + 有据"交付，不看写盘；
//	write = 写盘任务（缺省，保守）；
//	""    = 未声明 ⇒ 按 write 判（旧行为，不动）。
const (
	ExpectRead  = "read"
	ExpectWrite = "write"
)

// DeliveryVerdictOfExpect —— D3 的唯一入口：在 DeliveryVerdictOf 之上加"任务类型"一档。
//
// **刻意不改 DeliveryVerdictOf 的签名**：评审2 实测签名变更会破 3 个既有用例
// （`delivery_verdict_test.go:7/18`、`delivery_verdict_edge_test.go:18`），其中
// `TestDeliveryVerdictReadOnlyTaskNotKilled` 的期望会直接翻转 —— 那是「只读任务不判死」的守门用例，
// 不该为了让新档落地就改它。所以：老函数一字不动，新档只在这里加分。
//
// 规则（严格）：
//  1. expect=read ∧ 未写过盘 ∧ natural ∧ 无据断言=0 ⇒ delivered / ok_read_only
//  2. expect=read 但**真写过盘** ⇒ 交回原判（声明 read 不能用来逃写盘判据）
//  3. expect=read 但非自然结束 或 有无据断言 ⇒ 原判（不因声明放水）
//  4. 其它（含未声明）⇒ 原判
func DeliveryVerdictOfExpect(exitKind string, wroteEver bool, writeOK, unsupportedClaims int, expect string) DeliveryVerdict {
	v := DeliveryVerdictOf(exitKind, wroteEver, writeOK, unsupportedClaims)
	if !strings.EqualFold(strings.TrimSpace(expect), ExpectRead) || wroteEver {
		return v
	}
	if exitKind == "natural" && unsupportedClaims == 0 {
		v.Verdict, v.Reason = "delivered", "ok_read_only"
		v.HitViews = append(v.HitViews, "expect")
		v.Detail += " · expect=read（只读任务：以结论完整交付，不看写盘）"
	}
	return v
}

func DeliveryVerdictOf(exitKind string, wroteEver bool, writeOK, unsupportedClaims int) DeliveryVerdict {
	v := DeliveryVerdict{HitViews: []string{"kernel"}}
	var b strings.Builder
	b.WriteString("kernel=" + orDash(exitKind))
	if wroteEver {
		b.WriteString(" · behavior=写盘过")
	} else {
		b.WriteString(" · behavior=零写盘")
	}
	if writeOK > 0 {
		b.WriteString("(成功" + itoa(writeOK) + "次)")
	}
	b.WriteString(" · claims=无据" + itoa(unsupportedClaims) + "条")
	v.Detail = b.String()

	interrupted := exitKind != "" && exitKind != "natural"
	switch {
	case interrupted:
		v.Verdict, v.Reason = "undelivered", "interrupted"
		v.HitViews = append(v.HitViews, "kernel.exit")
	case !wroteEver && unsupportedClaims > 0:
		v.Verdict, v.Reason = "undelivered", "no_write_no_evidence"
		v.HitViews = append(v.HitViews, "behavior", "claims")
	case !wroteEver:
		v.Verdict, v.Reason = "partial", "no_write"
		v.HitViews = append(v.HitViews, "behavior")
	case unsupportedClaims > 0:
		v.Verdict, v.Reason = "partial", "unsupported_claims"
		v.HitViews = append(v.HitViews, "claims")
	default:
		v.Verdict, v.Reason = "delivered", "ok"
	}
	return v
}

// DeliveryVerdictOfViews —— 四视角合判（GAP-20261203-01 · 2026-12-04 加第四路）。
//
// 与三路版的差别只有一处：写面读数分两格 —— `toolWritesOK`（工具写成功次数，语义不变）
// 与 `repoWritesOK`（其中**落到仓内**的次数）。`requireRepoDelivery` 由**调用方声明**
// （题面/任务要求落件到仓）⇒ 仓内落件为 0 就判红，✗ 不许拿「写到别处的成功」顶数。
// 调用方没声明（只读型 / 交付物就是正文）⇒ 第四路不参与判决 ⇒ 行为与三路版逐字一致（零回归）。
func DeliveryVerdictOfViews(exitKind string, toolWritesOK, repoWritesOK, unsupportedClaims int, requireRepoDelivery bool) DeliveryVerdict {
	v := DeliveryVerdict{HitViews: []string{"kernel"}}
	var b strings.Builder
	b.WriteString("kernel=" + orDash(exitKind))
	b.WriteString(" · tool写=" + itoa(toolWritesOK))
	b.WriteString(" · repo落件=" + itoa(repoWritesOK))
	b.WriteString(" · claims=无据" + itoa(unsupportedClaims) + "条")
	v.Detail = b.String()

	interrupted := exitKind != "" && exitKind != "natural"
	switch {
	case interrupted:
		v.Verdict, v.Reason = "undelivered", "interrupted"
		v.HitViews = append(v.HitViews, "kernel.exit")
	case requireRepoDelivery && repoWritesOK == 0:
		v.Verdict, v.Reason = "undelivered", "no_repo_delivery"
		v.HitViews = append(v.HitViews, "behavior", "repo")
	case toolWritesOK == 0 && unsupportedClaims > 0:
		v.Verdict, v.Reason = "undelivered", "no_write_no_evidence"
		v.HitViews = append(v.HitViews, "behavior", "claims")
	case toolWritesOK == 0:
		v.Verdict, v.Reason = "partial", "no_write"
		v.HitViews = append(v.HitViews, "behavior")
	case unsupportedClaims > 0:
		v.Verdict, v.Reason = "partial", "unsupported_claims"
		v.HitViews = append(v.HitViews, "claims")
	default:
		v.Verdict, v.Reason = "delivered", "ok"
	}
	return v
}

// VerdictLine —— 一行式判词（给回执与日志用）。
func (v DeliveryVerdict) Line() string {
	return "交付判=" + v.Verdict + "(" + v.Reason + ") · " + v.Detail + " · 依据视角=" + strings.Join(v.HitViews, "+")
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// countUnsupportedClaims —— 从收尾正文里读「引用命中失败 N 条」。
// 不重跑裁决：这条文字是系统自己写的（output_claims.go 的固定措辞），读它即读真值。
func countUnsupportedClaims(content string) int {
	const key = "引用命中失败 "
	i := strings.Index(content, key)
	if i < 0 {
		return 0
	}
	rest := content[i+len(key):]
	n := 0
	seen := false
	for _, r := range rest {
		if r >= '0' && r <= '9' {
			n = n*10 + int(r-'0')
			seen = true
			continue
		}
		break
	}
	if !seen {
		return 0
	}
	return n
}
