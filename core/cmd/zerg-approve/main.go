// Command zerg-approve —— **长寿签名助手**（L1-T2 ②）：ed25519 私钥（32B seed）的取用与签名
// 只发生在这**一枚**件里；主 CLI（`zerg signer …`）只持公钥，一个字节的 seed 都不读。
//
// 为什么单开一件、不并进主 CLI：macOS 的钥匙串项 ACL 认**二进制身份**（路径 + 签名身份），
// 而主 CLI 每版都重编 —— `go build` 每次 ad-hoc 重签 ⇒ 二进制身份变 ⇒ 授权弹窗每版重弹。
// 本件刻意做到**单文件 + 只用标准库**：只在密码学面（DSSE 形态 / 取用方式）变化时才重编
// ⇒ 「受信应用」那一格是**一次性**的，不会因为主 CLI 升级而失效。
//
// 平台事实（本机实测，别再试）：macOS 没有 `kSecAttrKeyTypeEd25519` —— Secure Enclave 只给
// P-256（`kSecAttrKeyTypeECSECPrimeRandom` + `kSecAttrTokenIDSecureEnclave`）⇒ ed25519 的
// 32B seed 只能以 `kSecClassGenericPassword` 存（服务名 `zerg-approval` · 账户 `seed` ·
// 值为 32 字节原始 seed 的大写十六进制）。
//
// 子命令（✗ 没有一个会打印 seed）：
//
//	zerg-approve sign --payload <件> [--keyid <指纹>]
//	    读 seed ⇒ ed25519.NewKeyFromSeed ⇒ 对 DSSE PAE 签名 ⇒ 信封 JSON 到 stdout（诊断走 stderr）
//	zerg-approve fpr
//	    公钥指纹：先读公钥件（`~/.zerg/approval.pub`），缺则从钥匙串现算（✗ 不打印 seed）
//
// 环境旋钮（只为夹具隔离，生产路径不用）：
//
//	ZERG_APPROVAL_SERVICE   钥匙串服务名（缺省 `zerg-approval`）
//	ZERG_APPROVAL_PUB       公钥件（缺省 `~/.zerg/approval.pub`）
//	ZERG_APPROVAL_SEED      仅降级档：seed 件（缺省 `~/.zerg/approval.seed` · 0600）
//
// 退码：0 成 · 2 用法错/取不到 seed（fail-closed，✗ 不签半张）· 1 其它。
package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	// approvalService / approvalAccount —— 钥匙串项的两个键（与主 CLI `keygen` 同一处，✗ 两边各写一份值）。
	approvalService = "zerg-approval"
	approvalAccount = "seed"
	// payloadType —— DSSE 信封的类型串（PAE 里逐字参与签名 ⇒ 改它 = 旧签名全废）。
	payloadType = "application/vnd.zerg.approval+json"

	exitOK    = 0
	exitFail  = 1
	exitUsage = 2
)

// approvalPubFile —— 公钥件的形态（`~/.zerg/approval.pub`）。
//
// 主 CLI 的 `keygen` 写、`show-signer` 读；本件只读（签名要往信封里填 keyid）。
type approvalPubFile struct {
	Alg       string `json:"alg"`
	KeyID     string `json:"key_id"`
	Pub       string `json:"pub"`
	Store     string `json:"store"`
	CreatedAt string `json:"created_at"`
}

// envelope / envelopeSig —— DSSE 信封（`payloadType` / `payload` / `signatures[]`，规范字段名）。
type envelope struct {
	PayloadType string        `json:"payloadType"`
	Payload     string        `json:"payload"`
	Signatures  []envelopeSig `json:"signatures"`
}

type envelopeSig struct {
	KeyID string `json:"keyid"`
	Sig   string `json:"sig"`
}

func main() {
	if len(os.Args) < 2 {
		usage(os.Stderr)
		os.Exit(exitUsage)
	}
	switch os.Args[1] {
	case "sign":
		os.Exit(runSign(os.Args[2:]))
	case "fpr":
		os.Exit(runFpr())
	case "-h", "--help", "help":
		usage(os.Stdout)
		os.Exit(exitOK)
	default:
		fmt.Fprintf(os.Stderr, "zerg-approve: 未知动作 %q（可用：sign · fpr）\n", os.Args[1])
		usage(os.Stderr)
		os.Exit(exitUsage)
	}
}

func usage(w *os.File) {
	fmt.Fprintf(w, "zerg-approve —— 审批密钥的长寿签名助手（seed 只在钥匙串里；主 CLI 只持公钥）\n\n")
	fmt.Fprintf(w, "用法：\n")
	fmt.Fprintf(w, "  zerg-approve sign --payload <件> [--keyid <指纹>]   签一份 DSSE 信封到 stdout\n")
	fmt.Fprintf(w, "  zerg-approve fpr                                   打印公钥指纹（keyid）\n")
	fmt.Fprintf(w, "  zerg-approve --help\n\n")
	fmt.Fprintf(w, "说明：\n")
	fmt.Fprintf(w, "  · seed 取用：钥匙串服务 `%s` / 账户 `%s`（`security find-generic-password -w`）；\n", serviceName(), approvalAccount)
	fmt.Fprintf(w, "  · 降级档（钥匙串不可用）：`%s`（0600）—— **非硬件隔离**；\n", seedPath())
	fmt.Fprintf(w, "  · 信封：payloadType=`%s` · 签名 = ed25519 对 DSSE PAE 的签名（base64）。\n", payloadType)
}

// ---- 取值口（env 旋钮只在夹具里用）----

func envOr(name, def string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return def
}

func homeOr() string {
	if h, err := os.UserHomeDir(); err == nil && strings.TrimSpace(h) != "" {
		return h
	}
	return os.TempDir()
}

func serviceName() string { return envOr("ZERG_APPROVAL_SERVICE", approvalService) }

func pubPath() string {
	return envOr("ZERG_APPROVAL_PUB", filepath.Join(homeOr(), ".zerg", "approval.pub"))
}

func seedPath() string {
	return envOr("ZERG_APPROVAL_SEED", filepath.Join(homeOr(), ".zerg", "approval.seed"))
}

// ---- 公钥面 ----

// fingerprint —— keyid = sha256(公钥)[:8] 的十六进制（16 枚字符 · 与仓内既有 key_id 形态同长）。
func fingerprint(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)
	return hex.EncodeToString(sum[:8])
}

// loadPubFile —— 读公钥件并**重算** keyid（件里的 keyid 与公钥不符 ⇒ 拒，✗ 不拿件里的字面量当事实）。
func loadPubFile() (approvalPubFile, ed25519.PublicKey, error) {
	var pf approvalPubFile
	raw, err := os.ReadFile(pubPath())
	if err != nil {
		return pf, nil, err
	}
	if err := json.Unmarshal(raw, &pf); err != nil {
		return pf, nil, fmt.Errorf("公钥件 %s 解析不了：%w", pubPath(), err)
	}
	pubRaw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(pf.Pub))
	if err != nil {
		return pf, nil, fmt.Errorf("公钥件 %s 的 pub 不是合法 base64：%w", pubPath(), err)
	}
	if len(pubRaw) != ed25519.PublicKeySize {
		return pf, nil, fmt.Errorf("公钥件 %s 长度 %d（要 %d）", pubPath(), len(pubRaw), ed25519.PublicKeySize)
	}
	pub := ed25519.PublicKey(pubRaw)
	if want := fingerprint(pub); pf.KeyID != "" && pf.KeyID != want {
		return pf, pub, fmt.Errorf("公钥件 %s 的 key_id=%s 与重算值 %s 不符 ⇒ 拒用", pubPath(), pf.KeyID, want)
	}
	pf.KeyID = fingerprint(pub)
	return pf, pub, nil
}

// ---- seed 面（本件是全仓**唯一**读私钥的地方）----

// seedFromKeychain —— 经 `security` 取 32B seed 的十六进制。
//
// 为什么走 `security` 而不是 Security.framework：本件要**纯标准库 + 无 cgo**（长寿件，重编越少
// 越好）；而 `-T /usr/bin/security` 让取用身份固定为系统那枚 `security`，不随本件重编而变。
func seedFromKeychain() ([]byte, error) {
	out, err := exec.Command("security", "find-generic-password",
		"-s", serviceName(), "-a", approvalAccount, "-w").Output()
	if err != nil {
		return nil, fmt.Errorf("钥匙串读不到（服务 %s · 账户 %s）：%w", serviceName(), approvalAccount, err)
	}
	return decodeSeedHex(strings.TrimSpace(string(out)))
}

// seedFromFile —— 降级档：0600 的 seed 件（主人不装钥匙串时用；**非硬件隔离**，见主 CLI 报话）。
func seedFromFile() ([]byte, error) {
	raw, err := os.ReadFile(seedPath())
	if err != nil {
		return nil, err
	}
	return decodeSeedHex(strings.TrimSpace(string(raw)))
}

func decodeSeedHex(s string) ([]byte, error) {
	b, err := hex.DecodeString(strings.TrimSpace(s))
	if err != nil {
		return nil, fmt.Errorf("seed 不是合法十六进制：%w", err)
	}
	if len(b) != ed25519.SeedSize {
		return nil, fmt.Errorf("seed 长度 %d 字节（要 %d）", len(b), ed25519.SeedSize)
	}
	return b, nil
}

// readSeed —— 先钥匙串、后降级件；两路都失败时把两条原因**都**带回去（✗ 不静默降级）。
func readSeed() (seed []byte, src string, err error) {
	kcErr := error(nil)
	if seed, kcErr = seedFromKeychain(); kcErr == nil {
		return seed, "keychain", nil
	}
	if seed, ferr := seedFromFile(); ferr == nil {
		return seed, "file:" + seedPath(), nil
	}
	return nil, "", fmt.Errorf("%v；降级件 %s 也读不到", kcErr, seedPath())
}

// ---- DSSE ----

// pae —— DSSE 的 Pre-Authentication Encoding：`DSSEv1 SP len(type) SP type SP len(body) SP body`。
//
// 逐字照规范（`len` 是**字节数**的十进制，SP 是单个空格）：签名对这段字节签，✗ 不对 payload 裸签
// —— 裸签会让「换个 payloadType 拿同一枚签名」成为可能。
func pae(typ string, body []byte) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "DSSEv1 %d %s %d ", len(typ), typ, len(body))
	b.Write(body)
	return b.Bytes()
}

// ---- 子命令 ----

func runSign(args []string) int {
	var payload, keyid string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--payload" || a == "-p":
			if i+1 >= len(args) {
				return usageErr("--payload 后面缺件路径")
			}
			i++
			payload = args[i]
		case strings.HasPrefix(a, "--payload="):
			payload = strings.TrimPrefix(a, "--payload=")
		case a == "--keyid":
			if i+1 >= len(args) {
				return usageErr("--keyid 后面缺值")
			}
			i++
			keyid = args[i]
		case strings.HasPrefix(a, "--keyid="):
			keyid = strings.TrimPrefix(a, "--keyid=")
		default:
			return usageErr(fmt.Sprintf("未知参数 %q", a))
		}
	}
	if strings.TrimSpace(payload) == "" {
		return usageErr("`sign` 要 `--payload <件>`（要对哪一份件签）")
	}
	body, err := os.ReadFile(payload)
	if err != nil {
		fmt.Fprintf(os.Stderr, "zerg-approve: 读不了待签件 %s：%v\n", payload, err)
		return exitFail
	}
	seed, src, err := readSeed()
	if err != nil {
		fmt.Fprintf(os.Stderr, "zerg-approve: 取不到签名私钥 ⇒ 不签（退码 2）：%v\n", err)
		fmt.Fprintf(os.Stderr, "  下一步：`zerg signer keygen --yes`（把 seed 放进钥匙串）；先看：`zerg signer show-signer`\n")
		return exitUsage
	}
	priv := ed25519.NewKeyFromSeed(seed)
	if keyid == "" {
		if pf, _, err := loadPubFile(); err == nil {
			keyid = pf.KeyID
		} else {
			keyid = fingerprint(priv.Public().(ed25519.PublicKey))
		}
	}
	env := envelope{
		PayloadType: payloadType,
		Payload:     base64.StdEncoding.EncodeToString(body),
		Signatures: []envelopeSig{{
			KeyID: keyid,
			Sig:   base64.StdEncoding.EncodeToString(ed25519.Sign(priv, pae(payloadType, body))),
		}},
	}
	out, err := json.Marshal(env)
	if err != nil {
		fmt.Fprintf(os.Stderr, "zerg-approve: 信封序列化失败：%v\n", err)
		return exitFail
	}
	fmt.Printf("%s\n", out)
	fmt.Fprintf(os.Stderr, "已签 %s · %d 字节 · seed 来源 %s · keyid %s\n", payload, len(body), src, keyid)
	return exitOK
}

func runFpr() int {
	if pf, pub, err := loadPubFile(); err == nil {
		fmt.Printf("FPR: %s\n", fingerprint(pub))
		fmt.Fprintf(os.Stderr, "来源 %s（公钥件）· alg %s\n", pubPath(), pf.Alg)
		return exitOK
	}
	seed, src, err := readSeed()
	if err != nil {
		fmt.Fprintf(os.Stderr, "zerg-approve: 公钥件与 seed 都取不到 ⇒ 不给指纹：%v\n", err)
		return exitUsage
	}
	priv := ed25519.NewKeyFromSeed(seed)
	fmt.Printf("FPR: %s\n", fingerprint(priv.Public().(ed25519.PublicKey)))
	fmt.Fprintf(os.Stderr, "来源 seed（%s）—— 公钥件 %s 不在\n", src, pubPath())
	return exitOK
}

func usageErr(msg string) int {
	fmt.Fprintf(os.Stderr, "zerg-approve: %s\n", msg)
	usage(os.Stderr)
	return exitUsage
}
