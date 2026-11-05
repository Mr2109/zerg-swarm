// approval_key.go —— 审批密钥的**主 CLI 侧**（L1-T2 ③）：本件只碰公钥，私钥（32B seed）
// **一个字节都不读**。
//
// 三个动作（族名 `signer`）：
//
//	zerg signer keygen       生成 ed25519 seed（crypto/rand）⇒ 入钥匙串；公钥落 `~/.zerg/approval.pub`
//	zerg signer show-signer  读公钥件出 FPR（缺件 ⇒ rc=2，✗ 不拿「没有」当「没事」）
//	zerg signer sign         转调长寿助手 `zerg-approve`（本进程不取 seed、不签名）
//
// 硬纪律（三条，逐条可在本件里 grep 出来）：
//
//	· 本件**没有** `find-generic-password -w`（取 secret 值那一档）—— 唯一的取 seed 口在助手件
//	  `core/cmd/zerg-approve/main.go`（`seedFromKeychain` / `seedFromFile`）；本件只用
//	  `add-generic-password`（写）与**不带 `-w`** 的 `find-generic-password`（写入后核对项在不在）；
//	· 本件**没有** `ed25519.Sign` —— 签名只在助手件里发生；
//	· 全件唯一的 `ed25519.NewKeyFromSeed` 在 `keygen` 里、只吃**刚生成**的 32 字节（推公钥用），
//	  ✗ 不构成「读回 seed」的通路（没有一行从钥匙串/盘上取 seed 再喂它）。
//
// 为什么 seed 进钥匙串、而主 CLI 只持公钥：主 CLI 每版重编（`go build` 每次 ad-hoc 重签 ⇒
// 二进制身份变）⇒ 放在主 CLI 里的私钥「只许某二进制读」的 ACL 每版重弹、且主 CLI 的攻击面
// 远大于助手件。⇒ 私钥钉在长寿助手里，主 CLI 只持公钥：签名要**显式**过一枚独立件。
//
// 平台事实（本机实测）：macOS 没有 `kSecAttrKeyTypeEd25519`（Secure Enclave 只给 P-256）⇒
// ed25519 的 32B seed 只能以 `kSecClassGenericPassword` 存（服务 `zerg-approval` · 账户 `seed`）。
// ACL 只能授到「某个二进制」，而取用走 `/usr/bin/security` ⇒ 受信应用那一格授 `/usr/bin/security`
// （✗ 不是本助手件的 cdhash —— 那样每次重编都要重弹一次人工授权，正是「长寿助手」要避免的事）。
// 残留（照实说，✗ 不含糊）：**同一登录用户**下任何进程只要肯 `exec security`，就能取到 seed ——
// 钥匙串给的是「加密落盘 + 统一解锁闸 + 统一审计面」，**不是**硬件隔离。要真隔离得上 Secure
// Enclave（只有 P-256）：那会改签名算法与验证面，超出本单。
package main

import (
	"crypto/ed25519"
	"crypto/rand"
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

// ---- 命令表（三格）----
//
// 由 `cmdtable_approve()` 并进命令树（main.go 的装配行一字不动）—— 本族与 `approve`（人签批准件）
// 同属「提者 ≠ 批者」那一层，装配点复用同一处。
func cmdtable_signer() []*command {
	return []*command{
		{
			path:    []string{"signer", "keygen"},
			kind:    "SignerKeygen",
			summary: "生成审批签名者：ed25519 seed 入钥匙串（受信于 /usr/bin/security 与签名进程），公钥落 ~/.zerg/approval.pub（✗ 不打印 seed）· `--force` 才换钥",
			usage:   "zerg signer keygen [--by <人名>] [--force] [--json <字段>] [--dry-run | --yes]",
			fields:  []string{"fpr", "store", "pub_path", "helper"},
			arity:   "none",
			opened:  true,
			run:     cmdSigner,
		},
		{
			path:    []string{"signer", "show-signer"},
			kind:    "SignerShow",
			summary: "看签名者：读公钥件出 FPR（公钥件缺 / 与重算不符 ⇒ rc=2）· 顺带说清私钥在哪、签名进程在不在",
			usage:   "zerg signer show-signer [--json <字段>]",
			fields:  []string{"fpr", "store", "pub_path", "helper", "helper_present"},
			arity:   "none",
			run:     cmdSigner,
		},
		{
			path:    []string{"signer", "sign"},
			kind:    "SignerSign",
			summary: "签一枚 DSSE 信封（转调签名进程 zerg-approve：主 CLI 不取 seed、不签名；签名进程不在 ⇒ rc=8 BLOCKED）",
			usage:   "zerg signer sign <件>",
			arity:   "any",
			args:    []string{"待签件（仓内/仓外路径都收）"},
			opened:  true,
			run:     cmdSigner,
		},
	}
}

// cmdSigner —— `zerg signer <动作>` 的分派口。
func cmdSigner(inv *invocation, stdout, stderr io.Writer) int {
	action := ""
	if len(inv.path) > 1 {
		action = inv.path[1]
	}
	switch action {
	case "keygen":
		return cmdSignerKeygen(inv, stdout, stderr)
	case "show-signer":
		return cmdSignerShowSigner(inv, stdout, stderr)
	case "sign":
		return cmdSignerSign(inv, stdout, stderr)
	}
	inv.setErr("usage", "unknown_action", "未知动作")
	fmt.Fprintf(stderr, "%s: 未知 `signer` 动作 %q（可用：keygen · show-signer · sign）\n", progName, action)
	return exitUsage
}

// ---- 取值口（env 旋钮只为夹具隔离；生产路径不设）----

func approvalServiceName() string {
	if v := strings.TrimSpace(os.Getenv("ZERG_APPROVAL_SERVICE")); v != "" {
		return v
	}
	return "zerg-approval"
}

func approvalPubPath() string {
	if v := strings.TrimSpace(os.Getenv("ZERG_APPROVAL_PUB")); v != "" {
		return v
	}
	if h, err := os.UserHomeDir(); err == nil {
		return filepath.Join(h, ".zerg", "approval.pub")
	}
	return filepath.Join(os.TempDir(), "zerg-approval.pub")
}

func approvalSeedPath() string {
	if v := strings.TrimSpace(os.Getenv("ZERG_APPROVAL_SEED")); v != "" {
		return v
	}
	if h, err := os.UserHomeDir(); err == nil {
		return filepath.Join(h, ".zerg", "approval.seed")
	}
	return filepath.Join(os.TempDir(), "zerg-approval.seed")
}

// approvalHelperPath —— 长寿助手的位置：`ZERG_APPROVE_HELPER` > `~/.zerg/bin/zerg-approve` >
// 与 `zerg` 同目录的 `zerg-approve`。第二个返回值 = 盘上**真有**这一件（✗ 不把「应该在哪」当成「在」）。
func approvalHelperPath() (string, bool) {
	if p := strings.TrimSpace(os.Getenv("ZERG_APPROVE_HELPER")); p != "" {
		_, err := os.Stat(p)
		return p, err == nil
	}
	home := ""
	if h, err := os.UserHomeDir(); err == nil {
		home = h
	}
	if home != "" {
		p := filepath.Join(home, ".zerg", "bin", "zerg-approve")
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, true
		}
	}
	if exe, err := os.Executable(); err == nil {
		if r, err := filepath.EvalSymlinks(exe); err == nil {
			exe = r
		}
		p := filepath.Join(filepath.Dir(exe), "zerg-approve")
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, true
		}
	}
	if home != "" {
		return filepath.Join(home, ".zerg", "bin", "zerg-approve"), false
	}
	return "zerg-approve", false
}

// approvalPubDoc —— 公钥件的形态（与助手件 `approvalPubFile` 同一套键，✗ 改名）。
type approvalPubDoc struct {
	Alg       string `json:"alg"`
	KeyID     string `json:"key_id"`
	Pub       string `json:"pub"`
	Store     string `json:"store"`
	CreatedAt string `json:"created_at"`
}

// approvalFingerprint —— keyid = sha256(公钥)[:8] 的十六进制（16 枚字符）。
func approvalFingerprint(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)
	return hex.EncodeToString(sum[:8])
}

// approvalLoadPub —— 读公钥件、解出公钥、**重算** keyid（件里写错的 key_id ⇒ 拒，✗ 信字面量）。
func approvalLoadPub() (approvalPubDoc, ed25519.PublicKey, error) {
	var doc approvalPubDoc
	raw, err := os.ReadFile(approvalPubPath())
	if err != nil {
		return doc, nil, err
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return doc, nil, fmt.Errorf("公钥件 %s 解析不了：%w", approvalPubPath(), err)
	}
	pubRaw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(doc.Pub))
	if err != nil {
		return doc, nil, fmt.Errorf("公钥件 %s 的 pub 不是合法 base64：%w", approvalPubPath(), err)
	}
	if len(pubRaw) != ed25519.PublicKeySize {
		return doc, nil, fmt.Errorf("公钥件 %s 的公钥长度 %d（要 %d）", approvalPubPath(), len(pubRaw), ed25519.PublicKeySize)
	}
	pub := ed25519.PublicKey(pubRaw)
	if want := approvalFingerprint(pub); doc.KeyID != "" && doc.KeyID != want {
		return doc, pub, fmt.Errorf("公钥件 %s 的 key_id=%s 与重算值 %s 不符 ⇒ 拒用", approvalPubPath(), doc.KeyID, want)
	}
	doc.KeyID = approvalFingerprint(pub)
	return doc, pub, nil
}

// ---- keygen ----

// cmdSignerKeygen —— 首生成 / 换钥（`--force`）。
//
// 两档语义（照同族 `approve keygen` 的 D3 三态）：
//
//	`--dry-run` ⇒ 只出计划（零副作用，rc=0）· 缺 `--yes` ⇒ rc=2（fail-closed，✗ 不静默落钥）。
func cmdSignerKeygen(inv *invocation, stdout, stderr io.Writer) int {
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	by := strings.TrimSpace(inv.flagVal("--by"))
	_, statErr := os.Stat(approvalPubPath())
	exists := statErr == nil
	force := inv.force
	helper, helperOK := approvalHelperPath()
	what := "首次生成"
	if exists {
		what = "换钥"
	}
	where := "钥匙串服务 " + approvalServiceName()
	if inv.dryRun {
		fmt.Fprintf(stdout, "计划     : %s ed25519 签名者（seed 32B ⇒ %s）\n", what, where)
		fmt.Fprintf(stdout, "落点     : 公钥 %s（0644 · 只含公钥）\n", approvalPubPath())
		fmt.Fprintf(stdout, "助手     : %s（在: %v）\n", helper, helperOK)
		if by != "" {
			fmt.Fprintf(stdout, "经办     : %s\n", by)
		}
		fmt.Fprintf(stdout, "授权判据 : 真写要 `--yes`；已有签名者还要 `--force`（换钥 = 旧签名全废）\n")
		return exitOK
	}
	if exists && !force {
		inv.setErr("usage", "signer_exists", "已有签名者")
		fmt.Fprintf(stderr, "%s: 已有一枚签名者（公钥件 %s）⇒ 换钥要显式 `--force`（旧签名全废 · 不可逆）\n", progName, approvalPubPath())
		fmt.Fprintf(stderr, "  先看：`%s signer show-signer`\n", progName)
		return exitUsage
	}
	if rc := writeGuardYes(inv, stderr); rc != exitOK {
		return rc
	}
	seed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(seed); err != nil {
		inv.setErr("failed", "rand_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 取不到随机源：%v（✗ 不生成弱钥）\n", progName, err)
		return exitFail
	}
	priv := ed25519.NewKeyFromSeed(seed)
	pub := priv.Public().(ed25519.PublicKey)
	fpr := approvalFingerprint(pub)
	seedHex := hex.EncodeToString(seed)

	usedStore := "keychain"
	if err := approvalStoreKeychain(seedHex, helper, helperOK); err != nil {
		// 钥匙串写不进（无登录钥匙串 / 被策略禁）⇒ 降级到 0600 的 seed 件，但**大声说清**：
		// 降级档是「非硬件隔离」（同一用户进程可直接读），✗ 静默降档。
		inv.setErr("blocked", "keychain_unavailable", err.Error())
		fmt.Fprintf(stderr, "%s: ⚠ 钥匙串写不进（%v）⇒ 降级到 seed 件（0600 · **非硬件隔离**）\n", progName, err)
		if err := approvalStoreSeedFile(seedHex); err != nil {
			inv.setErr("failed", "seed_file_unwritable", err.Error())
			fmt.Fprintf(stderr, "%s: seed 件写不进：%v ⇒ 不生成（✗ 不落半份钥）\n", progName, err)
			return exitFail
		}
		usedStore = "file"
	}
	doc := approvalPubDoc{
		Alg:       "ed25519",
		KeyID:     fpr,
		Pub:       base64.StdEncoding.EncodeToString(pub),
		Store:     usedStore,
		CreatedAt: time.Now().Format(time.RFC3339),
	}
	if err := approvalWritePub(doc); err != nil {
		inv.setErr("failed", "pub_write_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 公钥件写不进 %s：%v（私钥已在%s —— 两面对不上，先修公钥件）\n",
			progName, approvalPubPath(), err, map[string]string{"keychain": "钥匙串", "file": "seed 件"}[usedStore])
		return exitFail
	}
	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		return selectJSON(stdout, stderr, inv, inv.path, inv.fields, map[string]string{
			"fpr":      fpr,
			"store":    usedStore,
			"pub_path": approvalPubPath(),
			"helper":   helper,
		})
	}
	fmt.Fprintf(stdout, "签名者 FPR   : %s（alg ed25519 · seed 32B）\n", fpr)
	fmt.Fprintf(stdout, "私钥存放     : %s\n", map[string]string{
		"keychain": "钥匙串（服务 " + approvalServiceName() + " · 账户 seed）—— 受信于 /usr/bin/security",
		"file":     "降级件 " + approvalSeedPath() + "（0600）—— **非硬件隔离**",
	}[usedStore])
	fmt.Fprintf(stdout, "公钥件       : %s（0644 · 只含公钥）\n", approvalPubPath())
	fmt.Fprintf(stdout, "助手         : %s（在: %v）\n", helper, helperOK)
	if !helperOK {
		fmt.Fprintf(stdout, "装助手       : cd core && go build -o %s ./cmd/zerg-approve\n", helper)
	}
	if by != "" {
		fmt.Fprintf(stdout, "经办         : %s\n", by)
	}
	fmt.Fprintf(stdout, "下一步       : `%s signer show-signer`（核指纹）\n", progName)
	return exitOK
}

// approvalStoreKeychain —— 把 32B seed 的十六进制写进钥匙串（`-U` 覆盖同名项）。
//
// 三处受信应用（`-T`）：`/usr/bin/security` 是**必须**的（取用走它）· 助手件（将来若改成直接
// 调 Security.framework 也用得上）· 助手不在盘上就只授 `/usr/bin/security`。
//
// 残留（照实说）：`-X` 的十六进制在**本进程 argv** 里停留毫秒级（macOS 只许同一用户读 argv）；
// `security` 没有 stdin 入参档，这是非交互写钥匙串的唯一形态（`-w` 不带值才会转成交互提示）。
func approvalStoreKeychain(seedHex, helper string, helperOK bool) error {
	args := []string{"add-generic-password", "-a", "seed", "-s", approvalServiceName(), "-X", seedHex, "-U", "-T", "/usr/bin/security"}
	if helperOK && helper != "" && helper != "/usr/bin/security" {
		args = append(args, "-T", helper)
	}
	if out, err := exec.Command("security", args...).CombinedOutput(); err != nil {
		return fmt.Errorf("%v（%s）", err, strings.TrimSpace(string(out)))
	}
	// 自证：**不带 -w** 查一遍属性（命中即存在；✗ 不打印值）。
	chk := exec.Command("security", "find-generic-password", "-s", approvalServiceName(), "-a", "seed")
	if out, err := chk.CombinedOutput(); err != nil || !strings.Contains(string(out), "svce") {
		return fmt.Errorf("写入后回读不到该项（%v · %s）", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// approvalStoreSeedFile —— 降级档：0600 落 seed 件（先写临时件再 rename，✗ 不半截）。
func approvalStoreSeedFile(seedHex string) error {
	p := approvalSeedPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, []byte(seedHex+"\n"), 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, p)
}

// approvalWritePub —— 公钥件（0644 · 只含公钥）：先临时件、fsync 前不换名。
func approvalWritePub(doc approvalPubDoc) error {
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	p := approvalPubPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// ---- show-signer ----

func cmdSignerShowSigner(inv *invocation, stdout, stderr io.Writer) int {
	doc, pub, err := approvalLoadPub()
	if err != nil {
		inv.setErr("usage", "no_signer", "没有签名者")
		fmt.Fprintf(stderr, "%s: 读不到签名者的公钥（%v）⇒ 不给 FPR（退码 2）\n", progName, err)
		fmt.Fprintf(stderr, "  下一步：`%s signer keygen --yes`（生成签名者；seed 入钥匙串）\n", progName)
		return exitUsage
	}
	helper, helperOK := approvalHelperPath()
	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		present := "false"
		if helperOK {
			present = "true"
		}
		return selectJSON(stdout, stderr, inv, inv.path, inv.fields, map[string]string{
			"fpr":            doc.KeyID,
			"store":          doc.Store,
			"pub_path":       approvalPubPath(),
			"helper":         helper,
			"helper_present": present,
		})
	}
	fmt.Fprintf(stdout, "签名者 FPR   : %s（alg %s）\n", approvalFingerprint(pub), doc.Alg)
	fmt.Fprintf(stdout, "公钥         : %s\n", doc.Pub)
	fmt.Fprintf(stdout, "公钥件       : %s\n", approvalPubPath())
	if doc.Store == "file" {
		fmt.Fprintf(stdout, "私钥存放     : 降级件 %s（0600）—— **非硬件隔离**\n", approvalSeedPath())
	} else {
		fmt.Fprintf(stdout, "私钥存放     : 钥匙串（服务 %s · 账户 seed）—— 只有助手经 /usr/bin/security 取\n", approvalServiceName())
	}
	fmt.Fprintf(stdout, "助手         : %s（在: %v）\n", helper, helperOK)
	if doc.CreatedAt != "" {
		fmt.Fprintf(stdout, "生成时间     : %s\n", doc.CreatedAt)
	}
	return exitOK
}

// ---- sign（转调助手；本进程不取 seed、不签名）----

func cmdSignerSign(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) < 1 || strings.TrimSpace(inv.args[0]) == "" {
		inv.setErr("usage", "missing_payload", "缺待签件")
		fmt.Fprintf(stderr, "%s: `signer sign <件>` 要一枚待签件（要对哪一份件签；先 `%s %s <件> --dry-run`）\n", progName, progName, "signer sign")
		return exitUsage
	}
	payload := strings.TrimSpace(inv.args[0])
	abs, err := filepath.Abs(payload)
	if err != nil {
		inv.setErr("usage", "bad_payload", err.Error())
		fmt.Fprintf(stderr, "%s: 解不了件路径 %q：%v\n", progName, payload, err)
		return exitUsage
	}
	if st, err := os.Stat(abs); err != nil || st.IsDir() {
		inv.setErr("usage", "payload_missing", "待签件读不到")
		fmt.Fprintf(stderr, "%s: 待签件 %s 读不到（%v）⇒ 不签\n", progName, abs, err)
		return exitUsage
	}
	// 先核公钥件：主 CLI 只持公钥 —— 没有公钥件 = 签出来的信封没人验得了，先拒。
	if _, _, err := approvalLoadPub(); err != nil {
		inv.setErr("usage", "no_signer", "没有签名者")
		fmt.Fprintf(stderr, "%s: 没有可用签名者（%v）⇒ 不签；先 `%s signer keygen --yes`\n", progName, err, progName)
		return exitUsage
	}
	helper, ok := approvalHelperPath()
	if !ok {
		inv.setErr("blocked", "helper_missing", "签名助手不在")
		fmt.Fprintf(stderr, "%s: 签名助手不在 %s ⇒ 不签（退码 8 · BLOCKED：缺的是签发能力，不是用法）\n", progName, helper)
		fmt.Fprintf(stderr, "  主 CLI **不持私钥**（seed 只在钥匙串里），签名只能在助手件里发生 —— 这是本设计要的那道墙，✗ 不是缺件。\n")
		fmt.Fprintf(stderr, "  装助手：cd core && go build -o %s ./cmd/zerg-approve\n", helper)
		return exitBlocked
	}
	cmd := exec.Command(helper, "sign", "--payload", abs)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode()
		}
		inv.setErr("blocked", "helper_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 助手 %s 跑不起来：%v\n", progName, helper, err)
		return exitBlocked
	}
	return exitOK
}
