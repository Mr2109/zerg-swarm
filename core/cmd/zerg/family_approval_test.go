// family_approval_test.go —— 批的签/验五格（L1-T3）：
//
//	① 正常签    TestApprovalSignVerifyRoundTrip   —— 签 ⇒ 信封落件 ⇒ 回写批块 ⇒ 验过
//	② 篡改一字节 TestApprovalVerifyPlanTamperedByte —— 件动一个字符 ⇒ plan_digest_mismatch
//	③ 过期      TestApprovalVerifyPlanExpired      —— 时钟推到 TTL 之后 ⇒ approval_expired
//	④ 名单外    TestApprovalVerifyPlanUnknownSigner —— 白名单换成别人 ⇒ approval_unknown_signer
//	⑤ 蛋侧拒执  TestApprovalSignRefusedInEggSession —— $ZERG_SUBAGENT_SESSION 非空 ⇒ rc=2 零落件
//
// 夹具口径：**真 ed25519 签/验**（密钥测试现生成），但 seed 是测试的、签名走注入的假 runner
// ⇒ 既不碰钥匙串、也不碰助手件，五格在任意机器上可跑（✗ 靠「机器上刚好装了助手」）。
package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// approvalTestPlan —— 一枚「干跑产出」形态的最小意图件（六键包封 + 七语义件 + 未批块）。
func approvalTestPlan(name string) planEnvelope {
	doc := planDoc{
		Action:        "dev.edit",
		Target:        planTarget{Kind: "file", Name: name},
		Scope:         planScope{Layer: "node", Host: "test-host"},
		Preconditions: []planPrecondition{{Ref: "dev edit " + name, Expect: "old"}},
		Expected:      planExpected{Before: "old", After: "written"},
		Rollback:      planRollback{Ref: "回滚方式见 dev rollback"},
		Evidence:      planEvidence{Source: "human", Ref: "待办:1", Producer: "夹具 · 无常驻状态"},
		Approval:      &planApproval{Status: "none", DryRun: true},
		Status:        "proposed",
	}
	env := planEnvelope{
		Schema:   contractSchema,
		Kind:     "Plan",
		Items:    []planDoc{doc},
		Meta:     planEnvelopeMeta{Count: 1, Source: "local", Changed: "false", Host: "test-host", CreatedAt: "2026-11-06T00:00:00Z"},
		Warnings: []string{},
	}
	dg := planDigestOf(env)
	env.Items[0].PlanDigest = dg
	env.Items[0].PlanID = planIDOf(dg)
	return env
}

type approvalFixture struct {
	planPath string
	priv     ed25519.PrivateKey
	fpr      string
}

// approvalSetup —— 环境隔离（状态目录/公钥件/名单）+ 假 runner + 一枚落盘的意图件。
func approvalSetup(t *testing.T) approvalFixture {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	t.Setenv("ZERG_SUBAGENT_SESSION", "")
	t.Setenv("ZERG_APPROVAL_FPRS", "") // 显式清空 ⇒ 名单回落「本机公钥那一枚」
	t.Setenv("ZERG_APPROVAL_SIG_DIR", "")
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatalf("测试取不到随机源：%v", err)
	}
	fpr := approvalFingerprint(pub)
	pubPath := filepath.Join(dir, "approval.pub")
	raw, err := json.MarshalIndent(approvalPubDoc{
		Alg: "ed25519", KeyID: fpr, Pub: base64.StdEncoding.EncodeToString(pub),
		Store: "keychain", CreatedAt: "2026-11-06T00:00:00Z",
	}, "", "  ")
	if err != nil {
		t.Fatalf("公钥件序列化失败：%v", err)
	}
	if err := os.WriteFile(pubPath, append(raw, '\n'), 0o644); err != nil {
		t.Fatalf("公钥件写不进：%v", err)
	}
	t.Setenv("ZERG_APPROVAL_PUB", pubPath)

	prevRunner, prevNow := approvalSignRunner, approvalNow
	t.Cleanup(func() { approvalSignRunner, approvalNow = prevRunner, prevNow })
	// 假 runner：对助手**同一串** payloadType 做真 ed25519 签（seed 只在测试里）。
	approvalSignRunner = func(payloadPath string) ([]byte, error) {
		body, err := os.ReadFile(payloadPath)
		if err != nil {
			return nil, err
		}
		return json.Marshal(approvalDSSE{
			PayloadType: approvalPayloadType,
			Payload:     base64.StdEncoding.EncodeToString(body),
			Signatures: []approvalDSSESig{{
				KeyID: fpr,
				Sig:   base64.StdEncoding.EncodeToString(ed25519.Sign(priv, approvalPAE(approvalPayloadType, body))),
			}},
		})
	}

	env := approvalTestPlan("core/x.go")
	planPath := filepath.Join(dir, env.Items[0].PlanID+".json")
	if err := os.WriteFile(planPath, append(planCanonical(env), '\n'), 0o644); err != nil {
		t.Fatalf("意图件写不进：%v", err)
	}
	return approvalFixture{planPath: planPath, fpr: fpr}
}

// approvalDetailOf —— 取具名 detail（错不带 detail ⇒ 直接判 FAIL：✗ 让裸字符串蒙过去）。
func approvalDetailOf(t *testing.T, err error) string {
	t.Helper()
	var ae *approvalErr
	if !errors.As(err, &ae) {
		t.Fatalf("错不是具名 approvalErr：%v", err)
	}
	if ae.Detail == "" {
		t.Fatalf("具名 detail 是空的（kind=%s · msg=%s）", ae.Kind, ae.Msg)
	}
	return ae.Detail
}

// ① 正常签：信封落件 · 件里批块回写 · 验过（同一份 re-read 的件）。
func TestApprovalSignVerifyRoundTrip(t *testing.T) {
	fx := approvalSetup(t)
	sigPath, err := approvalSignPlan(fx.planPath, "human:Mr2109")
	if err != nil {
		t.Fatalf("签失败：%v（rc=%d · detail=%s）", err, approvalRCOf(err), approvalDetailOf(t, err))
	}
	if approvalRCOf(nil) != exitOK {
		t.Fatalf("成档退码不是 0")
	}
	planID := strings.TrimSuffix(filepath.Base(fx.planPath), ".json")
	if want := filepath.Join(approvalStateDir(), "approvals", planID+".sig"); sigPath != want {
		t.Fatalf("信封落点 %q（要 %q）", sigPath, want)
	}
	if _, err := os.Stat(sigPath); err != nil {
		t.Fatalf("信封没落盘：%v", err)
	}
	if err := approvalVerifyPlan(fx.planPath, sigPath); err != nil {
		t.Fatalf("验不过（刚签完就不过 = 判据自相矛盾）：%v", err)
	}

	// 回写后的批块：七格齐 + 旧档兼容两格。
	env, _, err := approvalReadPlan(fx.planPath)
	if err != nil {
		t.Fatalf("回写后件读不出：%v", err)
	}
	blk := env.Items[0].Approval
	if blk == nil || blk.Status != "approved" {
		t.Fatalf("批块没回写成 approved：%+v", blk)
	}
	if blk.FPR != fx.fpr || blk.Scope != approvalScopeAll || blk.MaxRuns != 1 || blk.Runs != 0 {
		t.Fatalf("批块七格不对：%+v", blk)
	}
	if !blk.DryRun {
		t.Fatalf("批块弄丢了件原有的 dry_run=true（`apply` 的 L3 靠它）")
	}
	iss, err1 := time.Parse(time.RFC3339, blk.IssuedAt)
	exp, err2 := time.Parse(time.RFC3339, blk.ExpiresAt)
	if err1 != nil || err2 != nil {
		t.Fatalf("时刻不是 RFC3339：issued=%q expires=%q", blk.IssuedAt, blk.ExpiresAt)
	}
	if d := exp.Sub(iss); d != approvalTTL {
		t.Fatalf("寿命 %v（要 %v）", d, approvalTTL)
	}
	// 件仍是规范字节（`apply` 的规范对拍不会因为回写而红）。
	raw, _ := os.ReadFile(fx.planPath)
	if canon := planCanonical(env); string(raw) != string(canon)+"\n" {
		t.Fatalf("回写后不是规范字节（`apply` 的 L1 对拍会红）")
	}
	// 摘要口径证明：plan_sha256 剥了批块 ⇒ 回写不动它。
	if dg, err := approvalSubjectDigest(env); err != nil || strings.Contains(dg, " ") {
		t.Fatalf("plan_sha256 算不出：%v", err)
	}
	blkJSON, _ := json.Marshal(blk)
	t.Logf("回写后的 approval 块：%s", blkJSON)

	// PAE 形态对拍（DSSE v1 规范给定串；助手件 `pae()` 逐字同形 ⇒ 两边签名互通）。
	if got := string(approvalPAE("t", []byte("abc"))); got != "DSSEv1 1 t 3 abc" {
		t.Fatalf("PAE 形态不合 DSSE v1 规范：%q", got)
	}
}

// ② 篡改一字节（签后动件里一个字符）⇒ 摘要不符。
func TestApprovalVerifyPlanTamperedByte(t *testing.T) {
	fx := approvalSetup(t)
	sigPath, err := approvalSignPlan(fx.planPath, "human:Mr2109")
	if err != nil {
		t.Fatalf("签失败：%v", err)
	}
	raw, err := os.ReadFile(fx.planPath)
	if err != nil {
		t.Fatalf("件读不出：%v", err)
	}
	if !strings.Contains(string(raw), `"after":"written"`) {
		t.Fatalf("夹具断言：件里应有 expected.after=written（实际 %s）", raw)
	}
	tampered := strings.Replace(string(raw), `"after":"written"`, `"after":"writtan"`, 1) // 一字节
	if err := os.WriteFile(fx.planPath, []byte(tampered), 0o644); err != nil {
		t.Fatalf("篡改写不进：%v", err)
	}
	err = approvalVerifyPlan(fx.planPath, sigPath)
	if err == nil {
		t.Fatalf("改了一个字符还验过 ⇒ 判据失效")
	}
	if got := approvalDetailOf(t, err); got != "plan_digest_mismatch" {
		t.Fatalf("detail=%s（要 plan_digest_mismatch）· msg=%s", got, err)
	}
	if rc := approvalRCOf(err); rc != exitUsage {
		t.Fatalf("退码 %d（要 %d）", rc, exitUsage)
	}
}

// ③ 过期：时钟推到 TTL 之后 ⇒ approval_expired（件与批件一个字节都没动）。
func TestApprovalVerifyPlanExpired(t *testing.T) {
	fx := approvalSetup(t)
	sigPath, err := approvalSignPlan(fx.planPath, "human:Mr2109")
	if err != nil {
		t.Fatalf("签失败：%v", err)
	}
	base := approvalNow()
	approvalNow = func() time.Time { return base.Add(approvalTTL + time.Minute) }
	err = approvalVerifyPlan(fx.planPath, sigPath)
	if err == nil {
		t.Fatalf("过了 TTL 还验过 ⇒ 时效没判")
	}
	if got := approvalDetailOf(t, err); got != "approval_expired" {
		t.Fatalf("detail=%s（要 approval_expired）· msg=%s", got, err)
	}
	// 边界：恰好到点也算过期（判据是 now < exp 才算活着）。
	approvalNow = func() time.Time { return base.Add(approvalTTL) }
	if got := approvalDetailOf(t, approvalVerifyPlan(fx.planPath, sigPath)); got != "approval_expired" {
		t.Fatalf("恰在 expires_at 那一秒应判过期，得到 detail=%s", got)
	}
	approvalNow = func() time.Time { return base.Add(approvalTTL - time.Second) }
	if err := approvalVerifyPlan(fx.planPath, sigPath); err != nil {
		t.Fatalf("TTL 内一秒应仍有效：%v", err)
	}
}

// ④ fpr 不在名单：白名单换成别人 ⇒ approval_unknown_signer（签名本身仍是好的）。
func TestApprovalVerifyPlanUnknownSigner(t *testing.T) {
	fx := approvalSetup(t)
	sigPath, err := approvalSignPlan(fx.planPath, "human:Mr2109")
	if err != nil {
		t.Fatalf("签失败：%v", err)
	}
	t.Setenv("ZERG_APPROVAL_FPRS", strings.Repeat("0", 16))
	err = approvalVerifyPlan(fx.planPath, sigPath)
	if err == nil {
		t.Fatalf("名单外的人签的批还认 ⇒ 白名单失效")
	}
	if got := approvalDetailOf(t, err); got != "approval_unknown_signer" {
		t.Fatalf("detail=%s（要 approval_unknown_signer）· msg=%s", got, err)
	}
	// 空名单（显式给了 env 但没人）⇒ 谁都不认（fail-closed，✗ 回落本地公钥）。
	t.Setenv("ZERG_APPROVAL_FPRS", ",")
	if got := approvalDetailOf(t, approvalVerifyPlan(fx.planPath, sigPath)); got != "approval_unknown_signer" {
		t.Fatalf("空名单应谁都不认，得到 detail=%s", got)
	}
	// 名单里有他 ⇒ 又验得过（证明 ④ 判的是名单，不是签名）。
	t.Setenv("ZERG_APPROVAL_FPRS", "deadbeefdeadbeef,"+fx.fpr)
	if err := approvalVerifyPlan(fx.planPath, sigPath); err != nil {
		t.Fatalf("名单里补上本机 fpr 应验过：%v", err)
	}
}

// ⑤ 蛋侧拒执：`$ZERG_SUBAGENT_SESSION` 非空 ⇒ rc=2 · 零落件（信封与批块都不动）。
func TestApprovalSignRefusedInEggSession(t *testing.T) {
	fx := approvalSetup(t)
	before, err := os.ReadFile(fx.planPath)
	if err != nil {
		t.Fatalf("件读不出：%v", err)
	}
	t.Setenv("ZERG_SUBAGENT_SESSION", "t3")
	sigPath, err := approvalSignPlan(fx.planPath, "human:Mr2109")
	if err == nil {
		t.Fatalf("蛋会话里签成功了 ⇒ 自签那道墙没立起来")
	}
	if sigPath != "" {
		t.Fatalf("拒执却给了落点 %q（要空）", sigPath)
	}
	if rc := approvalRCOf(err); rc != exitUsage {
		t.Fatalf("退码 %d（要 %d · rc=2）", rc, exitUsage)
	}
	if got := approvalDetailOf(t, err); got != "egg_cannot_sign" {
		t.Fatalf("detail=%s（要 egg_cannot_sign）· msg=%s", got, err)
	}
	if _, err := os.Stat(filepath.Join(approvalSigDir(), strings.TrimSuffix(filepath.Base(fx.planPath), ".json")+".sig")); !os.IsNotExist(err) {
		t.Fatalf("拒执却落了信封（stat err=%v）", err)
	}
	after, err := os.ReadFile(fx.planPath)
	if err != nil {
		t.Fatalf("件读不出：%v", err)
	}
	if string(before) != string(after) {
		t.Fatalf("拒执却改了件（一个字节都不该动）")
	}
}
