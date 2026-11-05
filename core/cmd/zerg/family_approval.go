// family_approval.go —— 计划批的 **in-toto 陈述 + DSSE 信封**（L1-T3）：签一处、验一处。
//
// 两个口径口子（命令面接入留给收口批 · 本件✗ 不进命令树）：
//
//	approvalSignPlan(planPath, by) (sigPath, err)   签一份计划 ⇒ 落 <状态目录>/approvals/<plan_id>.sig ⇒ 回写批块
//	approvalVerifyPlan(planPath, sigPath) error     复算摘要 ⇒ 验 DSSE ⇒ 校白名单/时效/次数
//
// 硬纪律（照 L1-T2 的三条，逐条可在本件里 grep 出来）：
//
//	· **本件不取 seed、不签名**：`crypto/ed25519` 只用 `Verify` / `SignatureSize` / `PublicKeySize`
//	  三面 —— 全件**不含签名原语调用**、**不建私钥**、**不碰 system keychain 命令**
//	  （字面量一枚不写 ⇒ 三条都能用一次 grep 自证：签名原语 / 私钥构造 / 取密口 全为 0 命中）。
//	  签名只在长寿助手 `zerg-approve` 里发生 —— 调用点 = `approvalSignRunner`（默认走子进程，
//	  单测注入假 runner ⇒ 无钥匙串也能跑五格）。
//	· 助手只吃「一件待签件」（`--payload <件>`）⇒ 陈述先落 0600 临时件、签完即删。
//	· 蛋不能自签：`$ZERG_SUBAGENT_SESSION` 非空 ⇒ 直退 2（带具名 detail `egg_cannot_sign`）。
//
// ★ 摘要口径（一处，别在别处再抄一份）：`plan_sha256` = 整份包封求 sha256，**但把批块剥掉**
// （`Items[0].Approval = nil`）。为什么剥：批块是**批的产物** —— 回写它必改整份字节 ⇒ 不剥就
// 「签完即自证不符」，永远对不上。剥了之后：件里其它任一字节被动（哪怕一个字符）⇒ 摘要变 ⇒ 拒。
// 与 `planDigestOf`（件自带的 `plan_digest`，同样剥批块 · 另清 `plan_id`/`plan_digest` 两格）
// **不是同一枚摘要**，两者用途不同，别混。
package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// DSSE 的 `payloadType` 与助手件 `core/cmd/zerg-approve/main.go` 逐字同一串
// （它参与 PAE ⇒ 两边差一个字符，签名就全废）。
const (
	approvalPayloadType   = "application/vnd.zerg.approval+json"
	approvalStatementType = "https://in-toto.io/Statement/v1"
	approvalPredicateType = "https://zerg.dev/attestation/plan-approval/v1"
	approvalScopeAll      = "all"
	approvalMaxRuns       = 1
)

// approvalTTL —— 批的寿命（本版 24h 定长；旋钮留给夹具）。
var approvalTTL = 24 * time.Hour

// approvalNow —— 时钟（单测注入：过期那一格不靠 sleep，也不改盘上的时刻）。
var approvalNow = func() time.Time { return time.Now() }

// ---- 错：具名 detail + 退码同档（kind ⇒ rc 的映射与全仓 error.kind 口径一致）----------

// approvalErr —— 签/验特有的错：`Detail` 是给机器看的那一格
// （plan_digest_mismatch / approval_expired / approval_unknown_signer / approval_bad_sig …）。
type approvalErr struct {
	Kind   string // usage | blocked | failed（与 inv.setErr 的 kind 同一套字）
	Detail string // 具名 detail（✗ 不用裸字符串现拼）
	Msg    string // 给人看的一句话
	RC     int
}

func (e *approvalErr) Error() string { return e.Msg }

func approvalErrOf(kind, detail, msg string) *approvalErr {
	rc := exitFail
	switch kind {
	case "usage":
		rc = exitUsage // 2：判据不过 / 不给结论（与 `apply` 的层不过同档）
	case "blocked":
		rc = exitBlocked // 8：缺的是能力（助手不在 / 签不动）
	}
	return &approvalErr{Kind: kind, Detail: detail, Msg: msg, RC: rc}
}

// approvalRCOf —— 把签/验的错翻成退码：成 ⇒ 0 · 具名错 ⇒ 表中那一档 · 其它 ⇒ 1。
func approvalRCOf(err error) int {
	if err == nil {
		return exitOK
	}
	if ae, ok := err.(*approvalErr); ok {
		return ae.RC
	}
	return exitFail
}

// ---- 状态目录 / 批件落点 --------------------------------------------------------------

// approvalStateDir —— 状态目录（与全仓同口：`ZERG_STATE_DIR` > `~/.zerg/state`）。
func approvalStateDir() string {
	if v := strings.TrimSpace(os.Getenv("ZERG_STATE_DIR")); v != "" {
		return v
	}
	if h, err := os.UserHomeDir(); err == nil {
		return filepath.Join(h, ".zerg", "state")
	}
	return ""
}

// approvalSigDir —— 批件目录（`<状态目录>/approvals`；`ZERG_APPROVAL_SIG_DIR` 只为夹具隔离）。
func approvalSigDir() string {
	if v := strings.TrimSpace(os.Getenv("ZERG_APPROVAL_SIG_DIR")); v != "" {
		return v
	}
	if d := approvalStateDir(); d != "" {
		return filepath.Join(d, "approvals")
	}
	return ""
}

// approvalSigPathOf —— 一枚计划一枚批件（按 `plan_id` 命名 ⇒ 与件同名、可对拍）。
func approvalSigPathOf(planID string) string {
	d := approvalSigDir()
	if d == "" {
		return ""
	}
	return filepath.Join(d, planID+".sig")
}

// approvalWriteAtomic —— 先临时件后 rename（✗ 不留半截件：批件与意图件都走它）。
func approvalWriteAtomic(path string, raw []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, mode); err != nil {
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// ---- DSSE 面（字段名与助手件逐字同一套 · ✗ 改名）--------------------------------------

type approvalDSSESig struct {
	KeyID string `json:"keyid"`
	Sig   string `json:"sig"`
}

type approvalDSSE struct {
	PayloadType string            `json:"payloadType"`
	Payload     string            `json:"payload"`
	Signatures  []approvalDSSESig `json:"signatures"`
}

// approvalPAE —— DSSE 的 Pre-Authentication Encoding：
// `DSSEv1 SP len(type) SP type SP len(body) SP body`（逐字照规范；✗ 对 payload 裸签）。
func approvalPAE(typ string, body []byte) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "DSSEv1 %d %s %d ", len(typ), typ, len(body))
	b.Write(body)
	return b.Bytes()
}

// ---- in-toto 陈述 --------------------------------------------------------------------

// approvalStatementDoc —— in-toto Statement v1（本版只用 subject + predicate 两段）。
type approvalStatementDoc struct {
	Type          string            `json:"_type"`
	Subject       []approvalSubject `json:"subject"`
	PredicateType string            `json:"predicateType"`
	Predicate     approvalPredicate `json:"predicate"`
}

type approvalSubject struct {
	Name   string            `json:"name"`
	Digest map[string]string `json:"digest"`
}

// approvalPredicate —— 批的内容：谁批（approver/fpr）· 批到哪（scope/targets）·
// 什么时候批的、管到什么时候（issued_at/expires_at）· 最多用几次（max_runs）。
type approvalPredicate struct {
	Approver  string   `json:"approver"`
	FPR       string   `json:"fpr"`
	Scope     string   `json:"scope"`
	Targets   []string `json:"targets"`
	IssuedAt  string   `json:"issued_at"`
	ExpiresAt string   `json:"expires_at"`
	MaxRuns   int      `json:"max_runs"`
}

// approvalReadPlan —— 读一枚意图件（解析 + items 恰 1 枚；✗ 不趁机校闭集 —— 那是 `apply` 的事）。
func approvalReadPlan(planPath string) (planEnvelope, []byte, error) {
	var env planEnvelope
	raw, err := os.ReadFile(planPath)
	if err != nil {
		return env, nil, approvalErrOf("usage", "plan_unreadable",
			fmt.Sprintf("意图件读不出来：%v（读不到 ⇒ 不给结论）", err))
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return env, nil, approvalErrOf("usage", "plan_not_json", fmt.Sprintf("意图件不是合法 JSON：%v", err))
	}
	if len(env.Items) != 1 {
		return env, nil, approvalErrOf("usage", "plan_envelope_bad",
			fmt.Sprintf("包封 items=%d（要恒 1 枚）⇒ 不知道该给哪一枚批", len(env.Items)))
	}
	return env, raw, nil
}

// approvalDocOfRaw —— 一件的**统一读法**（L1-T4 件形统一）：顶层 `steps[]` **优先**（与
// `zerg plan check` 同一口径），M6 包封 `items[0]` 退为兼容读 —— ✗ 不得抢在 steps[] 前面
// （同一件两形并存时，以 check 认的那一形为准，否则签的和判的不是同一件）。
//
// 返回的包封对两种形都归一：顶层件形按 `planDoc` 收好、再合成一枚只含该 doc 的包封 ⇒
// 下游（摘要 / 陈述 / 回写）只有一条路。
func approvalDocOfRaw(raw []byte) (planEnvelope, bool, error) {
	var probe struct {
		Schema string            `json:"schema"`
		Kind   string            `json:"kind"`
		PlanID string            `json:"plan_id"`
		Steps  []planStep        `json:"steps"`
		Items  []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil {
		return planEnvelope{}, false, approvalErrOf("usage", "plan_not_json", fmt.Sprintf("意图件不是合法 JSON：%v", err))
	}
	if len(probe.Steps) > 0 {
		var doc planDoc
		if err := json.Unmarshal(raw, &doc); err != nil {
			return planEnvelope{}, false, approvalErrOf("usage", "plan_not_json", fmt.Sprintf("顶层 steps[] 件形解析不了：%v", err))
		}
		schema := strings.TrimSpace(probe.Schema)
		if schema == "" {
			schema = contractSchema
		}
		kind := strings.TrimSpace(probe.Kind)
		if kind == "" {
			kind = "Plan"
		}
		return planEnvelope{Schema: schema, Kind: kind, Items: []planDoc{doc},
			Meta:     planEnvelopeMeta{Count: 1, Source: "local（本机 · 零副作用）"},
			Warnings: []string{}, Truncated: false}, true, nil
	}
	if len(probe.Items) != 1 {
		return planEnvelope{}, false, approvalErrOf("usage", "plan_envelope_bad",
			fmt.Sprintf("件里既无顶层 steps[]，包封 items=%d（要恒 1 枚）⇒ 不知道该给哪一枚批", len(probe.Items)))
	}
	var env planEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return planEnvelope{}, false, approvalErrOf("usage", "plan_not_json", fmt.Sprintf("意图件不是合法 JSON：%v", err))
	}
	return env, false, nil
}

// approvalLoadAny —— 读盘 + 归一（签/验共用这一条）。
func approvalLoadAny(planPath string) (planEnvelope, []byte, bool, error) {
	raw, err := os.ReadFile(planPath)
	if err != nil {
		return planEnvelope{}, nil, false, approvalErrOf("usage", "plan_unreadable",
			fmt.Sprintf("意图件读不出来：%v（读不到 ⇒ 不给结论）", err))
	}
	env, flat, err := approvalDocOfRaw(raw)
	if err != nil {
		return planEnvelope{}, nil, false, err
	}
	return env, raw, flat, nil
}

// approvalSubjectDigest —— 被签对象（`plan_sha256`）：整份包封求 sha256，**剥掉批块**。
// 见件头「摘要口径」：批块是批的产物，它不参与被签对象，否则回写即自证不符。
func approvalSubjectDigest(env planEnvelope) (string, error) {
	if len(env.Items) != 1 {
		return "", approvalErrOf("usage", "plan_envelope_bad",
			fmt.Sprintf("包封 items=%d（要恒 1 枚）⇒ 算不出 plan_sha256", len(env.Items)))
	}
	cp := env
	items := make([]planDoc, len(env.Items))
	copy(items, env.Items)
	cp.Items = items
	cp.Items[0].Approval = nil // ★ 只剥这一格（PlanID/PlanDigest 留在里面 ⇒ 改它们也现形）
	sum := sha256.Sum256(planCanonical(cp))
	return hex.EncodeToString(sum[:]), nil
}

// approvalStatementBytes —— 组一份 in-toto 陈述（规范 JSON：结构体序 ⇒ 字节确定）。
func approvalStatementBytes(env planEnvelope, subjectName, approver, fpr, issuedAt, expiresAt string) ([]byte, error) {
	dg, err := approvalSubjectDigest(env)
	if err != nil {
		return nil, err
	}
	d := env.Items[0]
	// 被签对象里的「动哪些落点」：**以 steps[] 为准**（与 plan check 同一件形）；
	// 老件（无 steps）才退回 action/target 那一格。
	targets := []string{}
	seen := map[string]bool{}
	for _, st := range d.Steps {
		for _, t := range st.Targets {
			t = strings.TrimSpace(t)
			if t != "" && !seen[t] {
				seen[t] = true
				targets = append(targets, t)
			}
		}
	}
	if len(targets) == 0 && d.Target.Name != "" {
		targets = append(targets, d.Target.Kind+":"+d.Target.Name)
	}
	return json.Marshal(approvalStatementDoc{
		Type:          approvalStatementType,
		Subject:       []approvalSubject{{Name: subjectName, Digest: map[string]string{"sha256": dg}}},
		PredicateType: approvalPredicateType,
		Predicate: approvalPredicate{
			Approver: approver, FPR: fpr, Scope: approvalScopeAll, Targets: targets,
			IssuedAt: issuedAt, ExpiresAt: expiresAt, MaxRuns: approvalMaxRuns,
		},
	})
}

// ---- 助手调用点（接口 + 可注入；默认调 `zerg-approve`）--------------------------------

// approvalSignFunc —— 「把这一份待签件签成一枚 DSSE 信封」的全部契约：
// 入参是盘上一件（助手只吃件），出参是信封的 JSON 字节。本包**没有**第二种签名通路。
type approvalSignFunc func(payloadPath string) ([]byte, error)

// approvalSignRunner —— 唯一的签名调用点（单测替换成假 runner ⇒ 不碰钥匙串）。
var approvalSignRunner approvalSignFunc = approvalSignViaHelper

// approvalSignViaHelper —— 默认实现：转调长寿助手 `zerg-approve sign --payload <件>`。
// 助手不在 ⇒ 8（缺的是签发能力，不是用法）；助手跑起来但失败 ⇒ 8（同样不给结论）。
func approvalSignViaHelper(payloadPath string) ([]byte, error) {
	helper, ok := approvalHelperPath()
	if !ok {
		return nil, approvalErrOf("blocked", "helper_missing",
			fmt.Sprintf("签名助手不在 %s ⇒ 不签（seed 只在助手里，主 CLI 不取）；装法：cd core && go build -o %s ./cmd/zerg-approve", helper, helper))
	}
	var errb bytes.Buffer
	cmd := exec.Command(helper, "sign", "--payload", payloadPath)
	cmd.Stderr = &errb
	out, err := cmd.Output()
	if err != nil {
		return nil, approvalErrOf("blocked", "helper_failed",
			fmt.Sprintf("助手 %s 签不动（%v · %s）⇒ 不落半张信封", helper, err, strings.TrimSpace(errb.String())))
	}
	return out, nil
}

// ---- 白名单 --------------------------------------------------------------------------

// approvalAllowFPRs —— 认哪些指纹：`ZERG_APPROVAL_FPRS`（逗号/空白分隔）> `<状态目录>/approvers`
// （一行一枚 · `#` 注释）> 本机公钥件那一枚。**显式给了 env 就只按 env**（空 ⇒ 谁都不认，fail-closed）。
func approvalAllowFPRs() []string {
	if v := strings.TrimSpace(os.Getenv("ZERG_APPROVAL_FPRS")); v != "" {
		out := []string{}
		for _, f := range strings.FieldsFunc(v, func(r rune) bool {
			return r == ',' || r == ' ' || r == '\t' || r == '\n'
		}) {
			if f = strings.ToLower(strings.TrimSpace(f)); f != "" {
				out = append(out, f)
			}
		}
		return out
	}
	if d := approvalStateDir(); d != "" {
		if raw, err := os.ReadFile(filepath.Join(d, "approvers")); err == nil {
			out := []string{}
			for _, ln := range strings.Split(string(raw), "\n") {
				ln = strings.TrimSpace(ln)
				if ln == "" || strings.HasPrefix(ln, "#") {
					continue
				}
				out = append(out, strings.ToLower(ln))
			}
			if len(out) > 0 {
				return out
			}
		}
	}
	if _, pub, err := approvalLoadPub(); err == nil {
		return []string{strings.ToLower(approvalFingerprint(pub))}
	}
	return nil
}

func approvalFPRListed(list []string, fpr string) bool {
	fpr = strings.ToLower(strings.TrimSpace(fpr))
	if fpr == "" {
		return false
	}
	for _, one := range list {
		if one == fpr {
			return true
		}
	}
	return false
}

// ---- 验（签后自验与消费侧验是**同一条**路：✗ 两套判据）--------------------------------

// approvalVerifyEnvelope —— 验一枚 DSSE 信封 + 其中陈述，返回批块快照（不落盘、不改件）。
//
// 判序（先信后读：签名不过就不看陈述内容）：形 → payloadType → 白名单 fpr → 公钥 →
// 签名 → 陈述解析 → plan_sha256 → scope/fpr 自洽 → expires_at → max_runs/runs。
func approvalVerifyEnvelope(env planEnvelope, sigRaw []byte, now time.Time) (planApproval, error) {
	var ap planApproval
	var ds approvalDSSE
	if err := json.Unmarshal(sigRaw, &ds); err != nil {
		return ap, approvalErrOf("usage", "approval_sig_unreadable", fmt.Sprintf("批件不是合法 DSSE 信封 JSON：%v", err))
	}
	if ds.PayloadType != approvalPayloadType {
		return ap, approvalErrOf("usage", "approval_bad_sig",
			fmt.Sprintf("信封 payloadType=%q（要 %q）—— 换类型拿同一枚签名不成立", ds.PayloadType, approvalPayloadType))
	}
	if len(ds.Signatures) == 0 {
		return ap, approvalErrOf("usage", "approval_bad_sig", "信封里没有签名（signatures 空）")
	}
	sig0 := ds.Signatures[0]
	keyid := strings.ToLower(strings.TrimSpace(sig0.KeyID))

	allow := approvalAllowFPRs()
	if !approvalFPRListed(allow, keyid) {
		return ap, approvalErrOf("usage", "approval_unknown_signer",
			fmt.Sprintf("批者 %q **不在白名单**（%v）⇒ 不认这一枚批", keyid, allow))
	}
	pubDoc, pub, err := approvalLoadPub()
	if err != nil {
		return ap, approvalErrOf("usage", "approval_unknown_signer",
			fmt.Sprintf("读不到公钥（%v）⇒ 验不了 %q 的批", err, keyid))
	}
	if !strings.EqualFold(pubDoc.KeyID, keyid) {
		return ap, approvalErrOf("usage", "approval_unknown_signer",
			fmt.Sprintf("信封 keyid=%s 与本机公钥 %s 不是同一枚 ⇒ 验不了（白的只认本地公钥那一枚，除非给了名单）", keyid, pubDoc.KeyID))
	}
	payload, err := base64.StdEncoding.DecodeString(strings.TrimSpace(ds.Payload))
	if err != nil {
		return ap, approvalErrOf("usage", "approval_bad_sig", fmt.Sprintf("信封 payload 不是合法 base64：%v", err))
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(sig0.Sig))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return ap, approvalErrOf("usage", "approval_bad_sig",
			fmt.Sprintf("信封签名不是合法 base64 或长度不对（%d 字节，要 %d）", len(sig), ed25519.SignatureSize))
	}
	if !ed25519.Verify(pub, approvalPAE(ds.PayloadType, payload), sig) {
		return ap, approvalErrOf("usage", "approval_bad_sig",
			"签名验不过（payload / payloadType 或签名本身被改）⇒ 不认这枚批")
	}

	// ── 签名过了，才读陈述内容 ──
	var st approvalStatementDoc
	if err := json.Unmarshal(payload, &st); err != nil {
		return ap, approvalErrOf("usage", "approval_bad_sig", fmt.Sprintf("陈述不是合法 in-toto JSON：%v", err))
	}
	want, err := approvalSubjectDigest(env)
	if err != nil {
		return ap, err
	}
	got := ""
	if len(st.Subject) > 0 {
		got = st.Subject[0].Digest["sha256"]
	}
	if !strings.EqualFold(got, want) {
		return ap, approvalErrOf("usage", "plan_digest_mismatch",
			fmt.Sprintf("批的陈述说 plan_sha256=%s，件复算 %s ⇒ **件被改过**（签后动一个字节即现形）", short(got), short(want)))
	}
	if st.Predicate.Scope != approvalScopeAll {
		return ap, approvalErrOf("usage", "approval_scope_bad",
			fmt.Sprintf("批的 scope=%q（本版只认 %q）⇒ 批的边界不明，不施加", st.Predicate.Scope, approvalScopeAll))
	}
	if !strings.EqualFold(st.Predicate.FPR, keyid) {
		return ap, approvalErrOf("usage", "approval_bad_sig",
			fmt.Sprintf("陈述里的 fpr=%q 与签名者 %q 不符 ⇒ 陈述与信封不自洽", st.Predicate.FPR, keyid))
	}
	exp, err := time.Parse(time.RFC3339, strings.TrimSpace(st.Predicate.ExpiresAt))
	if err != nil {
		return ap, approvalErrOf("usage", "approval_bad_sig",
			fmt.Sprintf("陈述的 expires_at=%q 不是 RFC3339：%v", st.Predicate.ExpiresAt, err))
	}
	if !now.Before(exp) {
		return ap, approvalErrOf("usage", "approval_expired",
			fmt.Sprintf("批已过期（expires_at=%s · 现在 %s）⇒ 要重批一次（✗ 不能续期：续期即等于新批）",
				st.Predicate.ExpiresAt, now.UTC().Format(time.RFC3339)))
	}
	if st.Predicate.MaxRuns <= 0 {
		return ap, approvalErrOf("usage", "approval_bad_sig",
			fmt.Sprintf("陈述的 max_runs=%d（要正数）", st.Predicate.MaxRuns))
	}
	runs := 0
	if env.Items[0].Approval != nil {
		runs = env.Items[0].Approval.Runs
	}
	if runs >= st.Predicate.MaxRuns {
		return ap, approvalErrOf("usage", "approval_consumed",
			fmt.Sprintf("批已被用完（runs=%d · max_runs=%d）⇒ 再要动就得重批", runs, st.Predicate.MaxRuns))
	}
	sum := sha256.Sum256(payload)
	return planApproval{
		Status:          "approved",
		StatementSHA256: hex.EncodeToString(sum[:]),
		FPR:             keyid,
		Scope:           st.Predicate.Scope,
		IssuedAt:        st.Predicate.IssuedAt,
		ExpiresAt:       st.Predicate.ExpiresAt,
		MaxRuns:         st.Predicate.MaxRuns,
		Runs:            runs,
	}, nil
}

// approvalVerifyPlan —— 消费侧的验收：件 + 批件两件都在盘上，验过则 nil。
//
// 与「回写后的件」对拍三处（✗ 不信件里 status 字面量）：批块在不在、`statement_sha256` 对不对、
// `fpr` 是不是同一个签名者。
func approvalVerifyPlan(planPath, sigPath string) error {
	env, _, _, err := approvalLoadAny(planPath)
	if err != nil {
		return err
	}
	sigRaw, err := os.ReadFile(sigPath)
	if err != nil {
		return approvalErrOf("usage", "approval_sig_unreadable",
			fmt.Sprintf("批件 %s 读不出来：%v ⇒ 当作「没批」", sigPath, err))
	}
	ap, err := approvalVerifyEnvelope(env, sigRaw, approvalNow())
	if err != nil {
		return err
	}
	blk := env.Items[0].Approval
	if blk == nil || !strings.EqualFold(blk.Status, "approved") {
		return approvalErrOf("usage", "approval_not_approved",
			"信封在，但件里没有 approved 批块（`"+planApprovalCell(blk)+"`）⇒ 批没回写到件 ⇒ 不施加")
	}
	if blk.StatementSHA256 != "" && !strings.EqualFold(blk.StatementSHA256, ap.StatementSHA256) {
		return approvalErrOf("usage", "plan_digest_mismatch",
			fmt.Sprintf("件里的 statement_sha256=%s 与批件里那一份陈述复算 %s 不符 ⇒ 两件不是一对",
				short(blk.StatementSHA256), short(ap.StatementSHA256)))
	}
	if blk.FPR != "" && !strings.EqualFold(blk.FPR, ap.FPR) {
		return approvalErrOf("usage", "approval_unknown_signer",
			fmt.Sprintf("件里记的批者 %s 与批件签名者 %s 不是同一枚 ⇒ 不认", blk.FPR, ap.FPR))
	}
	if blk.MaxRuns != 0 && blk.MaxRuns != ap.MaxRuns {
		return approvalErrOf("usage", "approval_bad_sig",
			fmt.Sprintf("件里 max_runs=%d 与陈述的 %d 不符 ⇒ 件被改过", blk.MaxRuns, ap.MaxRuns))
	}
	return nil
}

// ---- 签（本件不取 seed：陈述交助手，信封收回来）--------------------------------------

// approvalSignPlan —— 签一枚计划：读件 → 组陈述 → 交助手签 → 信封落 `<状态目录>/approvals/<plan_id>.sig`
// → 回写件里的批块（status=approved）。
//
// 三处 fail-closed：
//
//	① 蛋侧：`$ZERG_SUBAGENT_SESSION` 非空 ⇒ rc=2（`egg_cannot_sign`）—— 自签 = 自己批自己，那道墙就白立了；
//	② 签出来的信封**先自验**（同一条 `approvalVerifyEnvelope`）：自己验不过 ⇒ 一个字节都不落；
//	③ 回写件失败 ⇒ 错照报（信封已在盘上，`sigPath` 一并带回，调用方看得见「落了哪一件」）。
//
// `by` = 批者（缺 ⇒ `human`）；落进陈述的 `predicate.approver` 与批块的 `by`。
func approvalSignPlan(planPath, by string) (string, error) {
	if s := strings.TrimSpace(os.Getenv("ZERG_SUBAGENT_SESSION")); s != "" {
		return "", approvalErrOf("usage", "egg_cannot_sign",
			fmt.Sprintf("`ZERG_SUBAGENT_SESSION=%s` 非空 ⇒ **蛋不能自签**（自签 = 自己批自己）：批要人/主控侧出，本命令在蛋会话里直退 2", s))
	}
	env, raw, flat, err := approvalLoadAny(planPath)
	if err != nil {
		return "", err
	}
	planID := strings.TrimSpace(env.Items[0].PlanID)
	if planID == "" {
		return "", approvalErrOf("usage", "plan_id_missing",
			"意图件缺 `plan_id`（要先 `zerg plan … --yes` 产出，批件按它命名）")
	}
	pubDoc, _, err := approvalLoadPub()
	if err != nil {
		return "", approvalErrOf("usage", "no_signer",
			fmt.Sprintf("没有可用签名者（%v）⇒ 不签；先 `zerg signer keygen --yes`", err))
	}
	approver := strings.TrimSpace(by)
	if approver == "" {
		approver = "human"
	}
	now := approvalNow()
	issued := now.UTC().Format(time.RFC3339)
	expires := now.Add(approvalTTL).UTC().Format(time.RFC3339)
	stBytes, err := approvalStatementBytes(env, filepath.Base(planPath), approver, pubDoc.KeyID, issued, expires)
	if err != nil {
		return "", err
	}

	// 助手只吃「一件待签件」⇒ 陈述落 0600 临时件（用后即删；✗ 在仓里/状态目录留陈述残件）。
	tmpDir, err := os.MkdirTemp("", "zerg-approval-stmt-")
	if err != nil {
		return "", approvalErrOf("failed", "temp_dir_failed", fmt.Sprintf("建不了临时目录：%v", err))
	}
	defer os.RemoveAll(tmpDir)
	stPath := filepath.Join(tmpDir, "statement.json")
	if err := os.WriteFile(stPath, stBytes, 0o600); err != nil {
		return "", approvalErrOf("failed", "statement_unwritable", fmt.Sprintf("陈述临时件写不进：%v", err))
	}

	sigRaw, err := approvalSignRunner(stPath)
	if err != nil {
		return "", err
	}
	// ② 签完立即自验（同一条判据）：验不过 ⇒ 不落件。
	ap, err := approvalVerifyEnvelope(env, sigRaw, now)
	if err != nil {
		return "", err
	}

	sigPath := approvalSigPathOf(planID)
	if sigPath == "" {
		return "", approvalErrOf("failed", "no_state_dir", "状态目录解析不出来（HOME 不可用）⇒ 批件没处落")
	}
	if err := approvalWriteAtomic(sigPath, append(bytes.TrimRight(sigRaw, "\n"), '\n'), 0o644); err != nil {
		return "", approvalErrOf("failed", "sig_write_failed", fmt.Sprintf("批件 %s 写不进：%v", sigPath, err))
	}

	// 回写批块（七格 + 旧档兼容两格）。`dry_run` 沿用件里原值 —— `apply` 的 L3 靠它判「干跑产出」。
	d := env.Items[0]
	prevDry := d.Approval != nil && d.Approval.DryRun
	d.Approval = &planApproval{
		Status:          "approved",
		StatementSHA256: ap.StatementSHA256,
		FPR:             ap.FPR,
		Scope:           approvalScopeAll,
		IssuedAt:        ap.IssuedAt,
		ExpiresAt:       ap.ExpiresAt,
		MaxRuns:         ap.MaxRuns,
		Runs:            ap.Runs,
		DryRun:          prevDry,
		By:              approver,
	}
	env.Items[0] = d
	// ★ 回写后 `plan_digest` 仍自洽（L1-T4 已收口）：`planDigestOf` 剥批块再算 —— 与
	// 本件 `approvalSubjectDigest` 同一口径 ⇒ 批块写进件不影响件自带的 `plan_digest`，
	// `apply` 的 L1「摘要复算 + 规范字节对拍」两面都过。
	var out []byte
	if flat {
		// 顶层 steps[] 件形：只把 `approval` 这一格写回去（✗ 不重排/不补别的键 —— 这形不是本命令产的，
		// 改别人的件要最小面）。被签摘要按 **归一口径** 算（`approvalDocOfRaw` 合成的包封），
		// 与盘上字节排布无关 ⇒ 回写前后复算同一枚。
		var m map[string]json.RawMessage
		if err := json.Unmarshal(raw, &m); err != nil {
			return sigPath, approvalErrOf("failed", "plan_write_back_failed",
				fmt.Sprintf("批块回写不进 %s：顶层件形解析不了（%v）", planPath, err))
		}
		blk, err := json.Marshal(d.Approval)
		if err != nil {
			return sigPath, approvalErrOf("failed", "plan_write_back_failed",
				fmt.Sprintf("批块序列化不了：%v", err))
		}
		m["approval"] = blk
		out, err = json.MarshalIndent(m, "", "  ")
		if err != nil {
			return sigPath, approvalErrOf("failed", "plan_write_back_failed",
				fmt.Sprintf("件重排不了：%v", err))
		}
		out = append(out, '\n')
	} else {
		out = append(planCanonical(env), '\n')
	}
	if err := approvalWriteAtomic(planPath, out, 0o644); err != nil {
		return sigPath, approvalErrOf("failed", "plan_write_back_failed",
			fmt.Sprintf("批块回写不进 %s：%v（信封已在 %s —— 两件要一致，先修件）", planPath, err, sigPath))
	}
	return sigPath, nil
}

// ---- 命令面（`approve plan` / `approve verify-plan` · L1-T4 收口）------------------------
//
// 三态与同族 D2 写面同形：`--dry-run` 只出计划（零副作用，rc=0）· 缺 `--yes` ⇒ 2 ·
// `--yes` 真签（信封落 `<状态目录>/approvals/<plan_id>.sig` ＋ 批块回写件）。
// 角色闸在 CLI 层**先判一次**（`$ZERG_SUBAGENT_SESSION` 非空 ⇒ 2）：蛋不能自签 ——
// 与 `approvalSignPlan` 内的同一条是双保险（命令面 ✗ 依赖「实现里已经判了」那一层）。

// approvalReportErr —— 把签/验的具名错落成 `error.*` ＋ 退码（表在 `approvalErrOf`）。
func approvalReportErr(inv *invocation, stderr io.Writer, err error) int {
	ae, ok := err.(*approvalErr)
	if !ok {
		inv.setErr("failed", "approval_failed", err.Error())
		fmt.Fprintf(stderr, "%s: %v\n", progName, err)
		return exitFail
	}
	inv.setErr(ae.Kind, ae.Detail, ae.Msg)
	fmt.Fprintf(stderr, "%s: %s\n", progName, ae.Msg)
	fmt.Fprintf(stderr, "error.kind=%s · detail=%s\n", ae.Kind, ae.Detail)
	return ae.RC
}

// approvalPlanArgOf —— 取唯一一枚位置参数（意图件）并解成绝对路径（✗ 不猜、不多收）。
func approvalPlanArgOf(inv *invocation, stderr io.Writer) (string, int) {
	verb := strings.Join(inv.path, " ")
	if len(inv.args) > 1 {
		inv.setErr("usage", "too_many_args", "只收一枚意图件")
		fmt.Fprintf(stderr, "%s: `%s` 只收一枚意图件，多给了 %d 枚\n", progName, verb, len(inv.args)-1)
		return "", exitUsage
	}
	if len(inv.args) != 1 || strings.TrimSpace(inv.args[0]) == "" {
		inv.setErr("usage", "missing_plan_file", "缺意图件")
		fmt.Fprintf(stderr, "%s: `%s` 要一枚意图件（先 `%s plan … --yes` 产出）\n", progName, verb, progName)
		return "", exitUsage
	}
	abs, err := filepath.Abs(strings.TrimSpace(inv.args[0]))
	if err != nil {
		inv.setErr("usage", "bad_plan_path", err.Error())
		fmt.Fprintf(stderr, "%s: 解不了意图件路径 %q：%v\n", progName, inv.args[0], err)
		return "", exitUsage
	}
	return abs, exitOK
}

// cmdApprovePlan —— `zerg approve plan <意图件> [--by <人名>] [--json <字段>] [--dry-run | --yes]`。
func cmdApprovePlan(inv *invocation, stdout, stderr io.Writer) int {
	if s := strings.TrimSpace(os.Getenv("ZERG_SUBAGENT_SESSION")); s != "" {
		msg := fmt.Sprintf("`ZERG_SUBAGENT_SESSION=%s` 非空 ⇒ **蛋不能自签**（自签 = 自己批自己）：批要人/主控侧出，本命令在蛋会话里直退 2", s)
		inv.setErr("usage", "egg_cannot_sign", msg)
		fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
		return exitUsage
	}
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	abs, rc := approvalPlanArgOf(inv, stderr)
	if rc != exitOK {
		return rc
	}
	env, _, _, err := approvalLoadAny(abs)
	if err != nil {
		return approvalReportErr(inv, stderr, err)
	}
	d := env.Items[0]
	by := strings.TrimSpace(inv.flagVal("--by"))
	if by == "" {
		by = "human"
	}
	sigPath := approvalSigPathOf(strings.TrimSpace(d.PlanID))
	if inv.dryRun {
		if inv.jsonGiven {
			if rc := requireFields(inv, stderr); rc != exitOK {
				return rc
			}
			return selectJSON(stdout, stderr, inv, inv.path, inv.fields, map[string]string{
				"plan_id": d.PlanID, "plan_path": abs, "plan_digest": d.PlanDigest,
				"sig_path": sigPath, "by": by, "status": "dry_run",
			})
		}
		fmt.Fprintf(stdout, "计划     : 签意图件 %s\n", abs)
		fmt.Fprintf(stdout, "plan_id  : %s\n", d.PlanID)
		fmt.Fprintf(stdout, "步数     : %d（steps[] · 与 `plan check` 同一件形）\n", len(d.Steps))
		fmt.Fprintf(stdout, "摘要     : %s（plan_digest · 批块不进摘要）\n", d.PlanDigest)
		fmt.Fprintf(stdout, "批者     : %s\n", by)
		fmt.Fprintf(stdout, "批件落点 : %s\n", sigPath)
		if doc, _, err := approvalLoadPub(); err == nil {
			fmt.Fprintf(stdout, "签名者   : %s\n", doc.KeyID)
		} else {
			fmt.Fprintf(stdout, "签名者   : （缺：%v ⇒ 真签会退 2；先 `%s signer keygen --yes`）\n", err, progName)
		}
		fmt.Fprintf(stdout, "授权判据 : 真写要 `--yes`；蛋会话（ZERG_SUBAGENT_SESSION 非空）一律拒\n")
		return exitOK
	}
	if rc := writeGuardYes(inv, stderr); rc != exitOK {
		return rc
	}
	sigPath, err = approvalSignPlan(abs, by)
	if err != nil {
		return approvalReportErr(inv, stderr, err)
	}
	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		return selectJSON(stdout, stderr, inv, inv.path, inv.fields, map[string]string{
			"plan_id": d.PlanID, "plan_path": abs, "plan_digest": d.PlanDigest,
			"sig_path": sigPath, "by": by, "status": "approved",
		})
	}
	fmt.Fprintf(stdout, "已签     : %s\n", abs)
	fmt.Fprintf(stdout, "plan_id  : %s\n", d.PlanID)
	fmt.Fprintf(stdout, "批件     : %s\n", sigPath)
	fmt.Fprintf(stdout, "批块     : 已回写件（status=approved · by=%s）\n", by)
	fmt.Fprintf(stdout, "下一步   : `%s approve verify-plan %s` 复验（或直接 `%s apply`）\n", progName, abs, progName)
	return exitOK
}

// cmdApproveVerifyPlan —— `zerg approve verify-plan <意图件> [--sig <批件>] [--json <字段>]`。
//
// 只读面（零写入）：复验「件 ↔ 批件」是一对（摘要 / 白名单 / 时效 / 次数），验过 rc=0。
// 缺 `--sig` ⇒ 默认批件 `<状态目录>/approvals/<plan_id>.sig`（与产侧同名）。
func cmdApproveVerifyPlan(inv *invocation, stdout, stderr io.Writer) int {
	abs, rc := approvalPlanArgOf(inv, stderr)
	if rc != exitOK {
		return rc
	}
	env, _, _, err := approvalLoadAny(abs)
	if err != nil {
		return approvalReportErr(inv, stderr, err)
	}
	planID := strings.TrimSpace(env.Items[0].PlanID)
	sigPath := strings.TrimSpace(inv.flagVal("--sig"))
	if sigPath == "" {
		if planID == "" {
			return approvalReportErr(inv, stderr, approvalErrOf("usage", "plan_id_missing",
				"意图件缺 `plan_id` ⇒ 认不出默认批件；给 `--sig <批件>`"))
		}
		sigPath = approvalSigPathOf(planID)
	} else if p, e := filepath.Abs(sigPath); e == nil {
		sigPath = p
	}
	if err := approvalVerifyPlan(abs, sigPath); err != nil {
		return approvalReportErr(inv, stderr, err)
	}
	blk := env.Items[0].Approval
	status, by, fpr, stmt, exp := "", "", "", "", ""
	maxRuns, runs := 0, 0
	if blk != nil {
		status, by, fpr, stmt, exp = blk.Status, blk.By, blk.FPR, blk.StatementSHA256, blk.ExpiresAt
		maxRuns, runs = blk.MaxRuns, blk.Runs
	}
	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		return selectJSON(stdout, stderr, inv, inv.path, inv.fields, map[string]string{
			"plan_id": planID, "plan_path": abs, "sig_path": sigPath, "status": status,
			"by": by, "fpr": fpr, "statement_sha256": stmt, "expires_at": exp,
			"max_runs": fmt.Sprintf("%d", maxRuns), "runs": fmt.Sprintf("%d", runs),
		})
	}
	fmt.Fprintf(stdout, "验过     : %s\n", abs)
	fmt.Fprintf(stdout, "步数     : %d（steps[] · 与 `plan check` 同一件形）\n", len(env.Items[0].Steps))
	fmt.Fprintf(stdout, "批件     : %s\n", sigPath)
	fmt.Fprintf(stdout, "批块     : status=%s · by=%s · %d/%d\n", status, by, runs, maxRuns)
	fmt.Fprintf(stdout, "签名者   : %s\n", fpr)
	if exp != "" {
		fmt.Fprintf(stdout, "失效时刻 : %s\n", exp)
	}
	return exitOK
}
