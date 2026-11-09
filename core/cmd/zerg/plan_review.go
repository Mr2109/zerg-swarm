// plan_review.go —— 隔离审查的**回执件**与**闸**（T6b）。
//
// 为什么件与闸要分开写：
//
//	· 件（review.json）由审查那一路产出，只陈述判词与理由；
//	· 闸（planReviewGate）由 plan run 调，只读、只判「能不能动手」。
//	件可以伪造，闸不能 —— 所以闸必须**现算**能算的东西（喂料件摘要），
//	✗ 采信件里任何自述（"我审过了"这种字段一律不设计）。
//
// 三条硬线：
//
//	① verdict 是**闭集**，且含「输出解析不了」这一态 —— 模型交白卷必须能被表达，
//	  否则它只能落进 approve（今天 Mr2109 两次 finish=length 交白卷，这就是真事）。
//	② 审查绑定**输入摘要**：review.input_digest = 当时喂料件的 sha256。闸现算现比，
//	  对不上 ⇒ 审查作废（✗ 拿旧审查过新计划）。
//	③ 闸位必须在 ④ 消费门**之前**：批是一次性凭证，先记账再拒跑等于把批烧掉。
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// 判词闭集。approve 之外一律不许动手 —— 包括 need_more（审完再说）。
const (
	planReviewApprove  = "approve"
	planReviewReject   = "reject"
	planReviewNeedMore = "need_more"
	planReviewUnparsed = "unparsed" // 交白卷 / 输出解析不了 / 超时无正文
)

// planReviewVerdicts —— 闭集（机检与闸共用一份，✗ 两处各写）。
var planReviewVerdicts = []string{planReviewApprove, planReviewReject, planReviewNeedMore, planReviewUnparsed}

type planReview struct {
	PlanID   string `json:"plan_id"`
	Revision string `json:"revision,omitempty"`
	Verdict  string `json:"verdict"`
	// Reasons —— 人读的理由（闸不解析语义，只判非空：approve 也必须给理由，
	// 否则「同意」二字无法追溯）。
	Reasons []string `json:"reasons"`
	// EvidenceRefs —— 引用的证据行（喂料件里的节号/步号/字段名）。
	EvidenceRefs []string `json:"evidence_refs,omitempty"`
	// InputPath / InputDigest —— 审查时喂料件在哪、sha256 是多少。闸现算现比。
	InputPath   string `json:"input_path"`
	InputDigest string `json:"input_digest"`
	// 审查者身份三格：会话/模型/机器。闸只做**会话不同**这一条（见 planReviewGate）。
	ReviewerSession string `json:"reviewer_session,omitempty"`
	ReviewerModel   string `json:"reviewer_model,omitempty"`
	ReviewerMachine string `json:"reviewer_machine,omitempty"`
	ReviewedAt      string `json:"reviewed_at,omitempty"`
}

// planReviewPath —— 审查件落点：<状态目录>/plan-reviews/<PLAN>.json（按 revision 分件）。
func planReviewPath(planID, revision string) string {
	if strings.TrimSpace(revision) == "" {
		revision = ""
	}
	name := planID
	if revision != "" {
		name = planID + "." + revision
	}
	return filepath.Join(stateDirOf(), "plan-reviews", name+".json")
}

// planReviewLoad —— 读审查件。**不存在 ⇒ (nil, nil)**（不报错：没审过是合法状态）。
func planReviewLoad(planID, revision string) (*planReview, error) {
	b, err := os.ReadFile(planReviewPath(planID, revision))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var r planReview
	if err := json.Unmarshal(b, &r); err != nil {
		// 件在盘上但读不懂 ⇒ 当成「解析不了」那一态，✗ 当成没审过（那会放行）。
		return &planReview{Verdict: planReviewUnparsed, PlanID: planID, Revision: revision,
			Reasons: []string{"审查件不是合法 JSON：" + err.Error()}}, nil
	}
	return &r, nil
}

// planReviewGate —— 闸：返回空串 = 放行；非空 = 拒跑理由（人面一句）。
//
// 判定次序（先硬后软）：
//
//	① 件不存在：requireReview=true ⇒ 拒（「必须审过才跑」）；false ⇒ 放行（老件行为不变）
//	② verdict 不在闭集 ⇒ 拒（✗ 猜它想说什么）
//	③ verdict ≠ approve ⇒ 拒（reject / need_more / unparsed 三种都拒，措辞分开）
//	④ input_digest 现算对不上 ⇒ 拒（审查作废：喂料件被改过 / 根本没绑）
func planReviewGate(planID, revision string, requireReview bool) (string, int) {
	r, err := planReviewLoad(planID, revision)
	if err != nil {
		return fmt.Sprintf("审查件读不出来：%v", err), exitUsage
	}
	if r == nil {
		if requireReview {
			return "本计划声明 require_review ⇒ 必须有审查件，盘上没有（✗ 没审就动手）", exitUsage
		}
		return "", exitOK
	}
	v := strings.TrimSpace(r.Verdict)
	known := false
	for _, ok := range planReviewVerdicts {
		if v == ok {
			known = true
			break
		}
	}
	if !known {
		return fmt.Sprintf("审查件 verdict=%q 不在闭集（%s）⇒ 拒跑", v, strings.Join(planReviewVerdicts, "|")), exitUsage
	}
	switch v {
	case planReviewReject:
		return "审查判 reject（理由：" + planReviewReasonsText(r) + "）⇒ 拒跑", exitUsage
	case planReviewNeedMore:
		return "审查判 need_more（理由：" + planReviewReasonsText(r) + "）⇒ 审完再跑", exitUsage
	case planReviewUnparsed:
		return "审查没有成稿（交白卷 / 输出解析不了）⇒ 拒跑（✗ 把白卷当成没意见）", exitUsage
	}
	// 走到这里是 approve：先核输入摘要。
	if len(r.Reasons) == 0 {
		return "审查判 approve 却没给理由 ⇒ 拒跑（同意也要能追溯）", exitUsage
	}
	p := strings.TrimSpace(r.InputPath)
	if p == "" {
		return "审查件没绑喂料件（input_path 空）⇒ 拒跑（无法证明它审的是这一版）", exitUsage
	}
	b, rerr := os.ReadFile(p)
	if rerr != nil {
		return fmt.Sprintf("审查件绑的喂料件读不出来（%s）：%v ⇒ 拒跑", p, rerr), exitUsage
	}
	got := planSHA256Of(b)
	if want := strings.ToLower(strings.TrimSpace(r.InputDigest)); want != "" && got != want {
		return fmt.Sprintf("喂料件已被改动（现算 %s… ⟷ 审查时 %s…）⇒ 审查作废", planLedgerSHA16(got), planLedgerSHA16(want)), exitUsage
	}
	if strings.TrimSpace(r.InputDigest) == "" {
		return "审查件没写 input_digest ⇒ 拒跑（无法证明喂料件没变）", exitUsage
	}
	return "", exitOK
}

func planReviewReasonsText(r *planReview) string {
	if r == nil || len(r.Reasons) == 0 {
		return "（未给理由）"
	}
	return strings.Join(r.Reasons, "；")
}
