// check_merge_signature.go —— 门60「合并面验签」判据真身（三步判据 · 三态退码）。
//
// 口径出处：`设计-门60验签口径-20261104.md`（定稿 2026-11-04 · t9 · 仓外口径稿）。
// 本件只做「验」，✗ 不做「签」：私钥永不入仓、永不进聊天、永不接触本进程。
//
// ── 签什么（稿 §一）────────────────────────────────────────────────────────
//
//	被签对象 = 合并面清单的**规范化 JSON**（键序固定 · 无空白 · sha256 小写）：
//	  {"version":…,"source_sha":…,"dirty":…,"artifacts":[{"artifact":…,"sha256":…,"size":…},…]}
//	本件 `--emit-subject` 打的就是这串字节（✗ 不加换行）。签方**必须**签它：
//	  zerg gate check check-merge-signature --emit-subject \
//	    | ssh-keygen -Y sign -f <私钥> -n zerg-release > <清单>.sig
//	验方按同一函数重算这串字节再喂 `ssh-keygen -Y verify` ⇒ 验的是**同一串字节**，
//	不是「同一份语义」（语义等价但字节不同 ⇒ 判「签名与清单不符」，这是设计）。
//
// ── 三步（稿 §三 · 任一步不过即 FAIL，不是 BLOCKED）──────────────────────
//
//	① 公钥在册    SSHSIG 签名档里**内嵌的签名人公钥** ⟷ 信任表逐行比对（键型 ＋ base64 键体）
//	② 签名有效    ssh-keygen -Y verify -f <信任表> -I <identity> -n <namespace> -s <签名> < <主题字节>
//	③ 清单↔制品   清单逐件 sha256 ＋ size ⟷ 盘上件现读
//
// ── 三态退码 ─────────────────────────────────────────────────────────────
//
//	0  全过（三步都过）
//	1  FAIL：① 签名人不在信任表 / ② 签名与清单不符 / ③ 件被换过（含缺件）
//	8  **不给结论**：无签名（未签 ≠ 签错）/ 清单或信任表不在盘 / 清单读不成 /
//	   清单 artifacts 空 / ssh-keygen 不在 PATH ⇒ 判不了
//	2  用法错（未知旗标 · 缺值）—— 与三态无关的 argparse 面
//
//	★ 口径对账（照实登记，✗ 不偷偷改口径）：稿 §三 写「无签名 ⇒ BLOCKED（rc=2）」，
//	  而本仓机器面「不给结论」的既有码是 **8**（`门㉓ 零副作用证明`：8 ⇒ 不给结论；
//	  2 在本仓别处统一表示「用法错 / 缺参数」）。本件取 **8**：口令面仍是「不给结论」，
//	  只是机器码按本仓收口惯例落 8。差异已在交付回执里逐条写明。
//
// ── 默认面（全部可显式覆盖）──────────────────────────────────────────────
//
//	--manifest   缺省 `publish/release/manifest.json`
//	--signature  缺省 `<manifest>.sig`
//	--signers    缺省 `publish/trust/allowed_signers`（稿 §二：公钥入仓，一行一身份）
//	--namespace  缺省 `zerg-release`（稿 §二：`ssh-keygen -Y sign -n zerg-release`）
//	--root       缺省 = cwd 上溯 ≤8 层找含 `scripts/gates/` 的目录（找不到回落 cwd）
//	--identity   缺省 = 信任表里与签名人公钥同键的那一行的首个 principal（通配 `*` ⇒ 用 `*`）
//
// ��─ 只读声明 ─────────────────────────────────────────────────────────────
//
//	默认档 / `--emit-subject` / `--json` 一路**零写盘**（验签主题字节走 stdin 喂 ssh-keygen，
//	✗ 不落临时件）；只有 `--self-test` 在**仓外** `os.MkdirTemp` 沙箱里造夹具，同件
//	`defer os.RemoveAll` 回收（门95 形态）。
//
// ── 自检（成对负控 · ✗ 禁恒绿）────────────────────────────────────────────
//
//	正控 1 组：真钥真签真验 ⇒ rc=0
//	负控 5 组：
//	  · 无签名                 ⇒ rc=8（不给结论 · 未签 ≠ 签错）
//	  · 件被换（盘上件改 1 字节 · 清单不动） ⇒ rc=1（③ 件被换过）
//	  · 签错（签完再改清单 version）        ⇒ rc=1（② 签名与清单不符）
//	  · 签名人不在信任表（换成另一把公钥）  ⇒ rc=1（① 签名人不在信任表）
//	  · 签名档损坏（截断成非 SSHSIG）       ⇒ rc=1（② 签名档读不成 ⇒ 签错档）
//
//	自检产物只在沙箱里；缺 ssh-keygen ⇒ 自检 rc=8（判不了，✗ 不假装绿）。
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	cmsProg             = "check-merge-signature"
	cmsDefaultManifest  = "publish/release/manifest.json"
	cmsDefaultSigners   = "publish/trust/allowed_signers"
	cmsDefaultNamespace = "zerg-release"

	cmsRCOk           = 0
	cmsRCFail         = 1
	cmsRCUsage        = 2
	cmsRCNoConclusion = 8

	cmsSigBegin = "-----BEGIN SSH SIGNATURE-----"
	cmsSigEnd   = "-----END SSH SIGNATURE-----"
)

// ── 数据结构 ────────────────────────────────────────────────────────────────

// cmsManifest —— 合并面清单（稿 §一 · 四键定格）。
type cmsManifest struct {
	Version   string        `json:"version"`
	SourceSHA string        `json:"source_sha"`
	Dirty     bool          `json:"dirty"`
	Artifacts []cmsArtifact `json:"artifacts"`
}

type cmsArtifact struct {
	Artifact string `json:"artifact"`
	SHA256   string `json:"sha256"`
	Size     int64  `json:"size"`
}

type cmsOptions struct {
	Root      string
	Manifest  string
	Signature string
	Signers   string
	Identity  string
	Namespace string
}

// cmsCheck —— 单步读数（①/②/③ 一格一条；机器面 `--json` 逐条出）。
type cmsCheck struct {
	Step   int    `json:"step"`
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// cmsBadArtifact —— ③ 的不符件（逐件点名）。
type cmsBadArtifact struct {
	Artifact   string `json:"artifact"`
	WantSHA256 string `json:"want_sha256"`
	WantSize   int64  `json:"want_size"`
	GotSHA256  string `json:"got_sha256"`
	GotSize    int64  `json:"got_size"`
	Why        string `json:"why"`
}

type cmsReport struct {
	RC        int
	Status    string // pass / fail / blocked
	Reason    string
	Checks    []cmsCheck
	Bad       []cmsBadArtifact
	Manifest  *cmsManifest
	Identity  string
	Subject   []byte
	SigFP     string
	Artifacts int
}

// ── 清单规范化（唯一真源：--emit-subject 与验签同读这一处）────────────────

// cmsJSONString —— 与 `encoding/json` 的串编码逐字同（含 `<>&` 与 U+2028/2029 的转义）。
// 签方/验方都走它 ⇒ 主题字节确定、可复现（✗ 不依赖第三方序列化器）。
func cmsJSONString(s string) string {
	b, err := json.Marshal(s)
	if err != nil { // json.Marshal 对合法 string 不会失败；防御性回落
		return `""`
	}
	return string(b)
}

// cmsNormalize —— 规范化 JSON（键序固定 · 零空白 · sha256 小写）。
func cmsNormalize(m *cmsManifest) []byte {
	var b bytes.Buffer
	b.WriteString(`{"version":`)
	b.WriteString(cmsJSONString(m.Version))
	b.WriteString(`,"source_sha":`)
	b.WriteString(cmsJSONString(strings.ToLower(m.SourceSHA)))
	b.WriteString(`,"dirty":`)
	if m.Dirty {
		b.WriteString("true")
	} else {
		b.WriteString("false")
	}
	b.WriteString(`,"artifacts":[`)
	for i, a := range m.Artifacts {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(`{"artifact":`)
		b.WriteString(cmsJSONString(filepath.ToSlash(a.Artifact)))
		b.WriteString(`,"sha256":`)
		b.WriteString(cmsJSONString(strings.ToLower(a.SHA256)))
		b.WriteString(`,"size":`)
		b.WriteString(strconv.FormatInt(a.Size, 10))
		b.WriteByte('}')
	}
	b.WriteString("]}")
	return b.Bytes()
}

// cmsParseManifest —— 读清单并做形状校验（缺 version / artifacts 空 / sha256 非 64 位十六进制 ⇒ 判不了）。
func cmsParseManifest(data []byte) (*cmsManifest, error) {
	var m cmsManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("非合法 JSON：%v", err)
	}
	if strings.TrimSpace(m.Version) == "" {
		return nil, fmt.Errorf("缺 version 键（或为空）")
	}
	if len(m.Artifacts) == 0 {
		return nil, fmt.Errorf("artifacts 为空（无可验对象）")
	}
	for i, a := range m.Artifacts {
		if strings.TrimSpace(a.Artifact) == "" {
			return nil, fmt.Errorf("artifacts[%d].artifact 为空", i)
		}
		if !cmsIsSHA256Hex(a.SHA256) {
			return nil, fmt.Errorf("artifacts[%d].sha256 不是 64 位十六进制（现读 %q）", i, a.SHA256)
		}
		if a.Size < 0 {
			return nil, fmt.Errorf("artifacts[%d].size 为负（现读 %d）", i, a.Size)
		}
	}
	return &m, nil
}

func cmsIsSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
		case r >= 'a' && r <= 'f':
		case r >= 'A' && r <= 'F':
		default:
			return false
		}
	}
	return true
}

// ── 路径 / 摘要 ────────────────────────────────────────────────────────────

// cmsResolveUnder —— 仓内相对路径 ⇒ 根下绝对路径；绝对路径与 `..` 逃逸一律拒。
func cmsResolveUnder(root, rel string) (string, error) {
	if strings.TrimSpace(rel) == "" {
		return "", fmt.Errorf("空路径")
	}
	if filepath.IsAbs(rel) {
		return "", fmt.Errorf("绝对路径不许：%s", rel)
	}
	clean := filepath.Clean(filepath.FromSlash(rel))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("路径出仓：%s", rel)
	}
	return filepath.Join(root, clean), nil
}

// cmsDigestFile —— 现读 sha256 ＋ size（流式，✗ 不整件读进内存）。
func cmsDigestFile(p string) (string, int64, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// cmsFindRoot —— 缺省根：cwd 上溯 ≤8 层找含 `scripts/gates/` 的目录，找不到回落 cwd。
func cmsFindRoot(start string) string {
	dir, err := filepath.Abs(start)
	if err != nil {
		return start
	}
	cur := dir
	for i := 0; i < 8; i++ {
		if st, err := os.Stat(filepath.Join(cur, "scripts", "gates")); err == nil && st.IsDir() {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return dir
}

// ── SSHSIG 解析（① 的取数面 · ✗ 起子进程）────────────────────────────────

// cmsBlob —— SSH wire 串（uint32 长度前缀 ＋ 体）。
func cmsBlob(b []byte, off int) ([]byte, int, bool) {
	if off < 0 || off+4 > len(b) {
		return nil, off, false
	}
	n := int(binary.BigEndian.Uint32(b[off : off+4]))
	off += 4
	if n < 0 || off+n > len(b) {
		return nil, off, false
	}
	return b[off : off+n], off + n, true
}

// cmsParseSSHSIG —— 从签名档取出「签名人公钥体 ＋ 命名空间」。
//
//	封装：`-----BEGIN/END SSH SIGNATURE-----` 夹 base64；
//	解码后：magic("SSHSIG") ＋ uint32 版本 ＋ string 公钥 ＋ string 命名空间 ＋ …
//	⇒ 公钥体（wire 格式）的 base64 恰好就是 allowed_signers 里那段键体，可直接逐字比对。
func cmsParseSSHSIG(data []byte) (keyType, keyB64, namespace, fp string, err error) {
	txt := string(data)
	i := strings.Index(txt, cmsSigBegin)
	j := strings.Index(txt, cmsSigEnd)
	if i < 0 || j < 0 || j < i {
		return "", "", "", "", fmt.Errorf("不是 SSHSIG 封装（缺 BEGIN/END SSH SIGNATURE 行）")
	}
	var sb strings.Builder
	for _, ln := range strings.Split(txt[i+len(cmsSigBegin):j], "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		sb.WriteString(ln)
	}
	raw, derr := base64.StdEncoding.DecodeString(sb.String())
	if derr != nil {
		return "", "", "", "", fmt.Errorf("签名档 base64 解不开：%v", derr)
	}
	if len(raw) < 10 || string(raw[:6]) != "SSHSIG" {
		return "", "", "", "", fmt.Errorf("签名档魔数不是 SSHSIG")
	}
	off := 6
	if off+4 > len(raw) {
		return "", "", "", "", fmt.Errorf("签名档截断（缺版本字段）")
	}
	ver := binary.BigEndian.Uint32(raw[off : off+4])
	off += 4
	if ver != 1 {
		return "", "", "", "", fmt.Errorf("签名档版本不支持（%d）", ver)
	}
	pub, off2, ok := cmsBlob(raw, off)
	if !ok {
		return "", "", "", "", fmt.Errorf("签名档截断（公钥体读不出）")
	}
	off = off2
	ns, off3, ok := cmsBlob(raw, off)
	if !ok {
		return "", "", "", "", fmt.Errorf("签名档截断（命名空间读不出）")
	}
	off = off3
	// 键型：公钥体自身的第一个 wire 串。
	kt, _, ok := cmsBlob(pub, 0)
	if !ok {
		return "", "", "", "", fmt.Errorf("签名人公钥体读不成")
	}
	kh := sha256.Sum256(pub)
	return string(kt), base64.StdEncoding.EncodeToString(pub), string(ns),
		cmsFingerprint(kh), nil
}

// cmsFingerprint —— OpenSSH 风格指纹 `SHA256:<base64 无填充>`。
func cmsFingerprint(h [32]byte) string {
	return "SHA256:" + strings.TrimRight(base64.StdEncoding.EncodeToString(h[:]), "=")
}

// ── 信任表（allowed_signers）解析 ──────────────────────────────────────────

type cmsSigner struct {
	Principals []string
	KeyType    string
	KeyB64     string
	Line       int
}

func cmsIsKeyType(s string) bool {
	return strings.HasPrefix(s, "ssh-") || strings.HasPrefix(s, "ecdsa-") ||
		strings.HasPrefix(s, "sk-ssh-") || strings.HasPrefix(s, "sk-ecdsa-")
}

// cmsParseSigners —— 一行一身份：`<principals[,principals]> [options] <keytype> <base64>`。
// 空行与 `#` 注释行跳过；options（含 `=` 或 `cert-authority`）不进 principals。
func cmsParseSigners(data []byte) []cmsSigner {
	var out []cmsSigner
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	for idx, raw := range lines {
		ln := strings.TrimSpace(strings.ReplaceAll(raw, "\r", ""))
		if ln == "" || strings.HasPrefix(ln, "#") {
			continue
		}
		fields := strings.Fields(ln)
		ki := -1
		for i, f := range fields {
			if cmsIsKeyType(f) {
				ki = i
				break
			}
		}
		if ki < 0 || ki+1 >= len(fields) {
			continue
		}
		var principals []string
		for _, f := range fields[:ki] {
			for _, p := range strings.Split(f, ",") {
				p = strings.TrimSpace(p)
				if p == "" || strings.Contains(p, "=") || p == "cert-authority" {
					continue
				}
				principals = append(principals, p)
			}
		}
		out = append(out, cmsSigner{
			Principals: principals,
			KeyType:    fields[ki],
			KeyB64:     fields[ki+1],
			Line:       idx + 1,
		})
	}
	return out
}

// cmsPickIdentity —— 给「与签名人公钥同键」的那一行定 -I 身份。
func (s cmsSigner) cmsPickIdentity(pin string) string {
	if pin != "" {
		return pin
	}
	for _, p := range s.Principals {
		if p == "*" {
			return "*"
		}
	}
	if len(s.Principals) > 0 {
		return s.Principals[0]
	}
	return "*"
}

// ── ② 验签子进程 ───────────────────────────────────────────────────────────

// cmsVerify —— `ssh-keygen -Y verify`；主题字节走 stdin（✗ 不落临时件）。
func cmsVerify(signers, identity, namespace, sigPath string, subject []byte) (bool, string, error) {
	bin, lerr := exec.LookPath("ssh-keygen")
	if lerr != nil {
		return false, "", fmt.Errorf("ssh-keygen 不在 PATH（%v）", lerr)
	}
	cmd := exec.Command(bin, "-Y", "verify", "-f", signers, "-I", identity, "-n", namespace, "-s", sigPath)
	cmd.Stdin = bytes.NewReader(subject)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return true, strings.TrimSpace(string(out)), nil
	}
	return false, strings.TrimSpace(string(out)), nil
}

// ── 判据主体 ───────────────────────────────────────────────────────────────

func cmsBlocked(reason string) cmsReport {
	return cmsReport{RC: cmsRCNoConclusion, Status: "blocked", Reason: reason}
}

func cmsFailed(reason string) cmsReport {
	return cmsReport{RC: cmsRCFail, Status: "fail", Reason: reason}
}

// cmsRun —— 三步判据（纯函数面：self-test 直接调它，✗ 自旋子进程）。
func cmsRun(o cmsOptions) cmsReport {
	root := o.Root
	if root == "" {
		root = cmsFindRoot(".")
	}
	manPath, err := cmsResolveUnder(root, o.Manifest)
	if err != nil {
		return cmsBlocked("清单路径不合规：" + err.Error())
	}
	sigRel := o.Signature
	if sigRel == "" {
		sigRel = filepath.ToSlash(o.Manifest) + ".sig"
	}
	sigPath, err := cmsResolveUnder(root, sigRel)
	if err != nil {
		return cmsBlocked("签名路径不合规：" + err.Error())
	}
	signersPath, err := cmsResolveUnder(root, o.Signers)
	if err != nil {
		return cmsBlocked("信任表路径不合规：" + err.Error())
	}
	ns := o.Namespace
	if ns == "" {
		ns = cmsDefaultNamespace
	}

	manBytes, rerr := os.ReadFile(manPath)
	if rerr != nil {
		if os.IsNotExist(rerr) {
			return cmsBlocked("清单不在盘：" + filepath.ToSlash(o.Manifest) + "（未打包 ≠ 签错 ⇒ 不给结论）")
		}
		return cmsBlocked("清单读不到：" + filepath.ToSlash(o.Manifest) + "（" + rerr.Error() + "）")
	}
	man, perr := cmsParseManifest(manBytes)
	if perr != nil {
		return cmsBlocked("清单读不成（" + perr.Error() + "）⇒ 不给结论")
	}
	subject := cmsNormalize(man)

	sigBytes, serr := os.ReadFile(sigPath)
	if serr != nil {
		if os.IsNotExist(serr) {
			rep := cmsBlocked("未签：" + filepath.ToSlash(sigRel) + " 不在盘（未签 ≠ 签错 ⇒ 不给结论）")
			rep.Manifest = man
			rep.Subject = subject
			rep.Artifacts = len(man.Artifacts)
			return rep
		}
		return cmsBlocked("签名档读不到：" + filepath.ToSlash(sigRel) + "（" + serr.Error() + "）")
	}

	rep := cmsReport{Manifest: man, Subject: subject, Artifacts: len(man.Artifacts)}

	// ① 公钥在册
	sigKeyType, sigKeyB64, sigNS, fp, perr2 := cmsParseSSHSIG(sigBytes)
	if perr2 != nil {
		rep.RC = cmsRCFail
		rep.Status = "fail"
		rep.Reason = "② 签名与清单不符：签名档读不成（" + perr2.Error() + "）"
		rep.Checks = append(rep.Checks, cmsCheck{Step: 2, Name: "签名有效", OK: false, Detail: "签名档读不成：" + perr2.Error()})
		return rep
	}
	rep.SigFP = fp

	signerBytes, ferr := os.ReadFile(signersPath)
	if ferr != nil {
		if os.IsNotExist(ferr) {
			return cmsBlocked("信任表不在盘：" + filepath.ToSlash(o.Signers) + " ⇒ 判不了（不给结论）")
		}
		return cmsBlocked("信任表读不到：" + filepath.ToSlash(o.Signers) + "（" + ferr.Error() + "）")
	}
	signers := cmsParseSigners(signerBytes)
	var hit *cmsSigner
	for i := range signers {
		if signers[i].KeyType == sigKeyType && signers[i].KeyB64 == sigKeyB64 {
			hit = &signers[i]
			break
		}
	}
	if hit == nil {
		rep.RC = cmsRCFail
		rep.Status = "fail"
		rep.Reason = "① 签名人不在信任表（签名人 " + fp + " 不在 " + filepath.ToSlash(o.Signers) + " · 表内 " +
			strconv.Itoa(len(signers)) + " 行身份）"
		rep.Checks = append(rep.Checks, cmsCheck{Step: 1, Name: "公钥在册", OK: false, Detail: cmsStripStep(rep.Reason)})
		return rep
	}
	if o.Identity != "" {
		okPin := false
		for _, pr := range hit.Principals {
			if pr == o.Identity || pr == "*" {
				okPin = true
				break
			}
		}
		if !okPin {
			rep.RC = cmsRCFail
			rep.Status = "fail"
			rep.Reason = "① 签名人不在信任表：该公钥在 " + filepath.ToSlash(o.Signers) + " 的行不含身份 " +
				strconv.Quote(o.Identity) + "（该行身份 " + cmsJoinPrincipals(hit.Principals) + "）"
			rep.Checks = append(rep.Checks, cmsCheck{Step: 1, Name: "公钥在册", OK: false, Detail: cmsStripStep(rep.Reason)})
			return rep
		}
	}
	identity := hit.cmsPickIdentity(o.Identity)
	rep.Identity = identity
	rep.Checks = append(rep.Checks, cmsCheck{
		Step: 1, Name: "公钥在册", OK: true,
		Detail: identity + "（" + cmsShortKeyType(sigKeyType) + " " + fp + " · 表第 " + strconv.Itoa(hit.Line) + " 行）",
	})

	// ② 签名有效
	if sigNS != ns {
		rep.RC = cmsRCFail
		rep.Status = "fail"
		rep.Reason = "② 签名与清单不符：签名命名空间 " + strconv.Quote(sigNS) + " ≠ 本门认的 " + strconv.Quote(ns)
		rep.Checks = append(rep.Checks, cmsCheck{Step: 2, Name: "签名有效", OK: false, Detail: cmsStripStep(rep.Reason)})
		return rep
	}
	ok, vout, verr := cmsVerify(signersPath, identity, ns, sigPath, subject)
	if verr != nil {
		return cmsBlocked(verr.Error() + " ⇒ 判不了")
	}
	if !ok {
		rep.RC = cmsRCFail
		rep.Status = "fail"
		detail := "ssh-keygen -Y verify 非 0"
		if vout != "" {
			detail += "：" + cmsOneLine(vout)
		}
		rep.Reason = "② 签名与清单不符（" + detail + "）"
		rep.Checks = append(rep.Checks, cmsCheck{Step: 2, Name: "签名有效", OK: false, Detail: detail})
		return rep
	}
	rep.Checks = append(rep.Checks, cmsCheck{
		Step: 2, Name: "签名有效", OK: true,
		Detail: "ssh-keygen -Y verify 通过（-I " + identity + " -n " + ns + "）",
	})

	// ③ 清单↔制品
	for _, a := range man.Artifacts {
		p, aerr := cmsResolveUnder(root, a.Artifact)
		if aerr != nil {
			rep.Bad = append(rep.Bad, cmsBadArtifact{Artifact: a.Artifact, WantSHA256: a.SHA256, WantSize: a.Size, Why: "路径不合规：" + aerr.Error()})
			continue
		}
		got, size, derr := cmsDigestFile(p)
		if derr != nil {
			rep.Bad = append(rep.Bad, cmsBadArtifact{Artifact: a.Artifact, WantSHA256: strings.ToLower(a.SHA256), WantSize: a.Size, Why: "盘上无此件（缺件）"})
			continue
		}
		if got != strings.ToLower(a.SHA256) || size != a.Size {
			rep.Bad = append(rep.Bad, cmsBadArtifact{
				Artifact: a.Artifact, WantSHA256: strings.ToLower(a.SHA256), WantSize: a.Size,
				GotSHA256: got, GotSize: size, Why: "件被换过",
			})
		}
	}
	if len(rep.Bad) > 0 {
		rep.RC = cmsRCFail
		rep.Status = "fail"
		rep.Reason = "③ 件被换过（" + strconv.Itoa(len(rep.Bad)) + " 件与清单不符）"
		rep.Checks = append(rep.Checks, cmsCheck{Step: 3, Name: "清单↔制品", OK: false, Detail: cmsStripStep(rep.Reason)})
		return rep
	}
	rep.Checks = append(rep.Checks, cmsCheck{
		Step: 3, Name: "清单↔制品", OK: true,
		Detail: strconv.Itoa(len(man.Artifacts)) + " 件逐件 sha256 ＋ size 与盘上件一致",
	})
	rep.RC = cmsRCOk
	rep.Status = "pass"
	rep.Reason = "三步全过"
	return rep
}

// cmsStripStep —— 去掉判词前缀的步号（detail 行已由 cmsCircle 带号，✗ 不叠两次）。
func cmsStripStep(s string) string {
	for _, p := range []string{"① ", "② ", "③ "} {
		if strings.HasPrefix(s, p) {
			return strings.TrimPrefix(s, p)
		}
	}
	return s
}

func cmsJoinPrincipals(ps []string) string {
	if len(ps) == 0 {
		return "（空）"
	}
	return strings.Join(ps, ",")
}

func cmsShortKeyType(t string) string {
	switch t {
	case "ssh-ed25519":
		return "ED25519"
	case "ssh-rsa":
		return "RSA"
	case "ecdsa-sha2-nistp256":
		return "ECDSA"
	}
	return t
}

func cmsOneLine(s string) string {
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\n", "；")
	return strings.Join(strings.Fields(s), " ")
}

// ── 输出（人面 / 机器面）────────────────────────────────────────────────────

func cmsVerdictWord(rc int) string {
	switch rc {
	case cmsRCOk:
		return "全过"
	case cmsRCFail:
		return "FAIL"
	default:
		return "不给结论"
	}
}

// cmsRenderText —— 人面判词（stdout）。判词原文即交付回执里那几行。
func cmsRenderText(w io.Writer, rep cmsReport, o cmsOptions) {
	fmt.Fprintf(w, "门60 合并面验签（清单签名三步）\n")
	if rep.Manifest != nil {
		fmt.Fprintf(w, "  清单：%s（version=%s · source_sha=%s · dirty=%t · 件 %d）\n",
			filepath.ToSlash(o.Manifest), rep.Manifest.Version, rep.Manifest.SourceSHA,
			rep.Manifest.Dirty, len(rep.Manifest.Artifacts))
	} else {
		fmt.Fprintf(w, "  清单：%s\n", filepath.ToSlash(o.Manifest))
	}
	fmt.Fprintf(w, "  信任表：%s · 命名空间：%s\n", filepath.ToSlash(o.Signers), cmsNamespaceOr(o.Namespace))
	for _, c := range rep.Checks {
		mark := "✓"
		if !c.OK {
			mark = "✗"
		}
		fmt.Fprintf(w, "  %s %s %s：%s\n", mark, cmsCircle(c.Step), c.Name, c.Detail)
	}
	if rep.Identity == "" && len(rep.Checks) == 0 {
		fmt.Fprintf(w, "  · ① 公钥在册：未判（见下「不给结论」）\n")
		fmt.Fprintf(w, "  · ② 签名有效：未判\n")
		fmt.Fprintf(w, "  · ③ 清单↔制品：未判\n")
	}
	for _, b := range rep.Bad {
		if b.GotSHA256 == "" {
			fmt.Fprintf(w, "    ✗ %s：%s（清单 sha256=%s size=%d）\n", b.Artifact, b.Why, b.WantSHA256, b.WantSize)
			continue
		}
		fmt.Fprintf(w, "    ✗ %s：清单 sha256=%s size=%d ⟷ 盘上 sha256=%s size=%d\n",
			b.Artifact, b.WantSHA256, b.WantSize, b.GotSHA256, b.GotSize)
	}
	fmt.Fprintf(w, "%s 门60 合并面验签：%s（%d）", cmsMark(rep.RC), cmsVerdictWord(rep.RC), rep.RC)
	if rep.Reason != "" && rep.RC != cmsRCOk {
		fmt.Fprintf(w, " —— %s", rep.Reason)
	}
	fmt.Fprintln(w)
}

func cmsNamespaceOr(ns string) string {
	if ns == "" {
		return cmsDefaultNamespace
	}
	return ns
}

func cmsMark(rc int) string {
	if rc == cmsRCOk {
		return "✓"
	}
	if rc == cmsRCFail {
		return "✗"
	}
	return "⊘"
}

func cmsCircle(step int) string {
	switch step {
	case 1:
		return "①"
	case 2:
		return "②"
	case 3:
		return "③"
	}
	return "·"
}

// cmsRenderJSON —— 机器面（`--json`）：单行 JSON，键序固定。
func cmsRenderJSON(w io.Writer, rep cmsReport, o cmsOptions) {
	var b bytes.Buffer
	b.WriteString(`{"gate":"` + cmsProg + `","rc":` + strconv.Itoa(rep.RC))
	b.WriteString(`,"status":` + cmsJSONString(rep.Status))
	b.WriteString(`,"reason":` + cmsJSONString(rep.Reason))
	b.WriteString(`,"manifest":` + cmsJSONString(filepath.ToSlash(o.Manifest)))
	b.WriteString(`,"signers":` + cmsJSONString(filepath.ToSlash(o.Signers)))
	b.WriteString(`,"namespace":` + cmsJSONString(cmsNamespaceOr(o.Namespace)))
	b.WriteString(`,"identity":` + cmsJSONString(rep.Identity))
	b.WriteString(`,"sig_fingerprint":` + cmsJSONString(rep.SigFP))
	if rep.Manifest != nil {
		b.WriteString(`,"version":` + cmsJSONString(rep.Manifest.Version))
		b.WriteString(`,"source_sha":` + cmsJSONString(rep.Manifest.SourceSHA))
		b.WriteString(`,"dirty":` + strconv.FormatBool(rep.Manifest.Dirty))
		b.WriteString(`,"artifacts":` + strconv.Itoa(len(rep.Manifest.Artifacts)))
	}
	b.WriteString(`,"checks":[`)
	for i, c := range rep.Checks {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(`{"step":` + strconv.Itoa(c.Step) + `,"name":` + cmsJSONString(c.Name) +
			`,"ok":` + strconv.FormatBool(c.OK) + `,"detail":` + cmsJSONString(c.Detail) + `}`)
	}
	b.WriteString(`],"bad":[`)
	for i, x := range rep.Bad {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(`{"artifact":` + cmsJSONString(x.Artifact) + `,"want_sha256":` + cmsJSONString(x.WantSHA256) +
			`,"want_size":` + strconv.FormatInt(x.WantSize, 10) + `,"got_sha256":` + cmsJSONString(x.GotSHA256) +
			`,"got_size":` + strconv.FormatInt(x.GotSize, 10) + `,"why":` + cmsJSONString(x.Why) + `}`)
	}
	b.WriteString("]}\n")
	_, _ = w.Write(b.Bytes())
}

// ── 用法 / 旗标 ────────────────────────────────────────────────────────────

const cmsUsageLine = "usage: zerg gate check check-merge-signature [-h] [--root ROOT]\n" +
	"                                             [--manifest PATH] [--signature PATH]\n" +
	"                                             [--signers PATH] [--identity NAME]\n" +
	"                                             [--namespace NAME] [--json]\n" +
	"                                             [--emit-subject] [--self-test]\n"

func cmsUsageErr(stderr io.Writer, msg string) int {
	fmt.Fprint(stderr, cmsUsageLine)
	fmt.Fprintf(stderr, "check-merge-signature: error: %s\n", msg)
	return cmsRCUsage
}

// checkMergeSignatureGateMain —— 门60 入口（inproc 表分派：gateCheckGoEntry["check-merge-signature"]）。
func checkMergeSignatureGateMain(stdout, stderr io.Writer, argv []string) int {
	o := cmsOptions{
		Manifest:  cmsDefaultManifest,
		Signers:   cmsDefaultSigners,
		Namespace: cmsDefaultNamespace,
	}
	root := ""
	jsonOut := false
	emit := false
	selftest := false

	i := 0
	need := func(flag string) (string, bool) {
		if i+1 >= len(argv) {
			return "", false
		}
		i++
		return argv[i], true
	}
	assign := func(flag, val string) bool {
		switch flag {
		case "--root":
			root = val
		case "--manifest":
			o.Manifest = val
		case "--signature":
			o.Signature = val
		case "--signers", "--allowed-signers":
			o.Signers = val
		case "--identity":
			o.Identity = val
		case "--namespace":
			o.Namespace = val
		default:
			return false
		}
		return true
	}
	for ; i < len(argv); i++ {
		a := argv[i]
		if a == "-h" || a == "--help" {
			fmt.Fprint(stdout, cmsUsageLine)
			fmt.Fprint(stdout, "门60 合并面验签：① 公钥在册 ② 签名有效（ssh-keygen -Y verify） ③ 清单逐件 sha256+size\n")
			return cmsRCOk
		}
		if a == "--json" {
			jsonOut = true
			continue
		}
		if a == "--emit-subject" {
			emit = true
			continue
		}
		if a == "--self-test" {
			selftest = true
			continue
		}
		if strings.HasPrefix(a, "--") && strings.Contains(a, "=") {
			k, v, _ := strings.Cut(a, "=")
			if !assign(k, v) {
				return cmsUsageErr(stderr, "未知旗标："+k)
			}
			continue
		}
		if strings.HasPrefix(a, "--") {
			v, ok := need(a)
			if !ok {
				return cmsUsageErr(stderr, a+" 缺值")
			}
			if !assign(a, v) {
				return cmsUsageErr(stderr, "未知旗标："+a)
			}
			continue
		}
		return cmsUsageErr(stderr, "多余的位置参数："+a)
	}

	if selftest {
		return cmsSelfTest(stdout, stderr)
	}

	if root == "" {
		root = cmsFindRoot(".")
	}
	o.Root = root

	if emit {
		manPath, err := cmsResolveUnder(root, o.Manifest)
		if err != nil {
			fmt.Fprintf(stderr, "✗ 清单路径不合规：%v（不给结论）\n", err)
			return cmsRCNoConclusion
		}
		data, err := os.ReadFile(manPath)
		if err != nil {
			fmt.Fprintf(stderr, "⊘ 清单读不到：%s ⇒ 不给结论\n", filepath.ToSlash(o.Manifest))
			return cmsRCNoConclusion
		}
		man, err := cmsParseManifest(data)
		if err != nil {
			fmt.Fprintf(stderr, "⊘ 清单读不成（%v）⇒ 不给结论\n", err)
			return cmsRCNoConclusion
		}
		_, _ = stdout.Write(cmsNormalize(man))
		return cmsRCOk
	}

	rep := cmsRun(o)
	if jsonOut {
		cmsRenderJSON(stdout, rep, o)
	} else {
		cmsRenderText(stdout, rep, o)
	}
	return rep.RC
}

// ── 自检（正控 1 ＋ 负控 5 · 全部真跑）────────────────────────────────────

type cmsFixture struct {
	root     string
	manPath  string // 绝对
	manRel   string // 仓内相对（相对 root）
	sigPath  string
	signers  string
	key      string
	artRel1  string
	artRel2  string
	origMan  []byte
	origSig  []byte
	origSign []byte
	origArt1 []byte
	origArt2 []byte
	man      *cmsManifest
	o        cmsOptions
}

func cmsFixtureWrite(p string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o644)
}

func cmsRunCmd(dir string, stdin []byte, name string, args ...string) ([]byte, error) {
	cmd := exec.Command(name, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	out, err := cmd.CombinedOutput()
	return out, err
}

// cmsFixtureBuild —— 在仓外沙箱造「两件制品 ＋ 清单 ＋ 密钥 ＋ 信任表 ＋ 真签名」。
func cmsFixtureBuild() (*cmsFixture, error) {
	root, err := os.MkdirTemp("", "zerg-merge-sig-selftest-")
	if err != nil {
		return nil, fmt.Errorf("沙箱建不出：%v", err)
	}
	f := &cmsFixture{root: root, manRel: "publish/release/manifest.json"}
	f.artRel1 = "bin/zerg"
	f.artRel2 = "publish/notes.txt"
	art1 := []byte("selftest-binary\n")
	art2 := []byte("selftest notes\n")
	p1, _ := cmsResolveUnder(root, f.artRel1)
	p2, _ := cmsResolveUnder(root, f.artRel2)
	if err := cmsFixtureWrite(p1, art1); err != nil {
		os.RemoveAll(root)
		return nil, err
	}
	if err := cmsFixtureWrite(p2, art2); err != nil {
		os.RemoveAll(root)
		return nil, err
	}
	h1 := sha256.Sum256(art1)
	h2 := sha256.Sum256(art2)
	f.man = &cmsManifest{
		Version:   "0.0.0-selftest",
		SourceSHA: strings.Repeat("a", 40),
		Dirty:     false,
		Artifacts: []cmsArtifact{
			{Artifact: f.artRel1, SHA256: hex.EncodeToString(h1[:]), Size: int64(len(art1))},
			{Artifact: f.artRel2, SHA256: hex.EncodeToString(h2[:]), Size: int64(len(art2))},
		},
	}
	manBytes, merr := json.MarshalIndent(f.man, "", "  ")
	if merr != nil {
		os.RemoveAll(root)
		return nil, merr
	}
	f.manPath, _ = cmsResolveUnder(root, f.manRel)
	if err := cmsFixtureWrite(f.manPath, append(manBytes, '\n')); err != nil {
		os.RemoveAll(root)
		return nil, err
	}

	f.key = filepath.Join(root, "selftest-key")
	if out, kerr := cmsRunCmd("", nil, "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "selftest", "-f", f.key); kerr != nil {
		os.RemoveAll(root)
		return nil, fmt.Errorf("ssh-keygen 生成自检钥失败：%v（%s）", kerr, cmsOneLine(string(out)))
	}
	pub, perr := os.ReadFile(f.key + ".pub")
	if perr != nil {
		os.RemoveAll(root)
		return nil, perr
	}
	pf := strings.Fields(strings.TrimSpace(string(pub)))
	if len(pf) < 2 {
		os.RemoveAll(root)
		return nil, fmt.Errorf("自检公钥读不成")
	}
	f.signers = filepath.Join(root, "allowed_signers")
	signersLine := "selftest@local " + pf[0] + " " + pf[1] + "\n"
	if err := cmsFixtureWrite(f.signers, []byte(signersLine)); err != nil {
		os.RemoveAll(root)
		return nil, err
	}

	// 真签：主题字节 ⇒ 临时件 ⇒ ssh-keygen -Y sign
	subjPath := filepath.Join(root, "subject.json")
	if err := cmsFixtureWrite(subjPath, cmsNormalize(f.man)); err != nil {
		os.RemoveAll(root)
		return nil, err
	}
	if out, serr := cmsRunCmd("", nil, "ssh-keygen", "-Y", "sign", "-f", f.key, "-n", cmsDefaultNamespace, subjPath); serr != nil {
		os.RemoveAll(root)
		return nil, fmt.Errorf("ssh-keygen -Y sign 失败：%v（%s）", serr, cmsOneLine(string(out)))
	}
	sig, serr2 := os.ReadFile(subjPath + ".sig")
	if serr2 != nil {
		os.RemoveAll(root)
		return nil, serr2
	}
	f.sigPath = f.manPath + ".sig"
	if err := cmsFixtureWrite(f.sigPath, sig); err != nil {
		os.RemoveAll(root)
		return nil, err
	}

	f.origMan = append([]byte(nil), cmsMustRead(f.manPath)...)
	f.origSig = append([]byte(nil), sig...)
	f.origSign = append([]byte(nil), []byte(signersLine)...)
	f.origArt1 = art1
	f.origArt2 = art2
	f.o = cmsOptions{
		Root:      root,
		Manifest:  f.manRel,
		Signature: f.manRel + ".sig",
		Signers:   "allowed_signers",
		Namespace: cmsDefaultNamespace,
	}
	return f, nil
}

func cmsMustRead(p string) []byte {
	b, _ := os.ReadFile(p)
	return b
}

func (f *cmsFixture) restore() error {
	p1, _ := cmsResolveUnder(f.root, f.artRel1)
	p2, _ := cmsResolveUnder(f.root, f.artRel2)
	if err := cmsFixtureWrite(p1, f.origArt1); err != nil {
		return err
	}
	if err := cmsFixtureWrite(p2, f.origArt2); err != nil {
		return err
	}
	if err := cmsFixtureWrite(f.manPath, f.origMan); err != nil {
		return err
	}
	if err := cmsFixtureWrite(f.signers, f.origSign); err != nil {
		return err
	}
	return cmsFixtureWrite(f.sigPath, f.origSig)
}

type cmsCase struct {
	name    string
	want    int
	wantSub string
	setup   func(f *cmsFixture) error
}

// cmsSelfTest —— 正控 1 ＋ 负控 5（成对：每组都断言「退码档」＋「判词子串」，✗ 只看 rc）。
func cmsSelfTest(stdout, stderr io.Writer) int {
	f, err := cmsFixtureBuild()
	if err != nil {
		fmt.Fprintf(stderr, "⊘ check-merge-signature 自检判不了：%v\n", err)
		return cmsRCNoConclusion
	}
	defer os.RemoveAll(f.root)

	cases := []cmsCase{
		{
			name: "正控：真钥真签真验", want: cmsRCOk, wantSub: "门60 合并面验签：全过（0）",
			setup: func(f *cmsFixture) error { return nil },
		},
		{
			name: "负控①：无签名 ⇒ 不给结论（8）", want: cmsRCNoConclusion, wantSub: "未签",
			setup: func(f *cmsFixture) error { return os.Remove(f.sigPath) },
		},
		{
			name: "负控②：盘上件被换 1 字节 ⇒ 件被换过（1）", want: cmsRCFail, wantSub: "件被换过",
			setup: func(f *cmsFixture) error {
				p, _ := cmsResolveUnder(f.root, f.artRel1)
				return cmsFixtureWrite(p, append(append([]byte(nil), f.origArt1...), 'X'))
			},
		},
		{
			name: "负控③：签完再改清单 ⇒ 签名与清单不符（1）", want: cmsRCFail, wantSub: "签名与清单不符",
			setup: func(f *cmsFixture) error {
				m2 := *f.man
				m2.Version = "9.9.9-changed"
				b, err := json.MarshalIndent(&m2, "", "  ")
				if err != nil {
					return err
				}
				return cmsFixtureWrite(f.manPath, append(b, '\n'))
			},
		},
		{
			name: "负控④：信任表换成别的公钥 ⇒ 签名人不在信任表（1）", want: cmsRCFail, wantSub: "签名人不在信任表",
			setup: func(f *cmsFixture) error {
				other := filepath.Join(f.root, "other-key")
				if out, err := cmsRunCmd("", nil, "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "other", "-f", other); err != nil {
					return fmt.Errorf("另造钥失败：%v（%s）", err, cmsOneLine(string(out)))
				}
				pub, err := os.ReadFile(other + ".pub")
				if err != nil {
					return err
				}
				pf := strings.Fields(strings.TrimSpace(string(pub)))
				return cmsFixtureWrite(f.signers, []byte("other@local "+pf[0]+" "+pf[1]+"\n"))
			},
		},
		{
			name: "负控⑤：签名档损坏 ⇒ 签错档（1）", want: cmsRCFail, wantSub: "签名档读不成",
			setup: func(f *cmsFixture) error {
				broken := cmsSigBegin + "\nU1NIU0lHAAAA\n" + cmsSigEnd + "\n"
				return cmsFixtureWrite(f.sigPath, []byte(broken))
			},
		},
	}

	fails := 0
	var detail strings.Builder
	for _, c := range cases {
		if err := f.restore(); err != nil {
			fmt.Fprintf(stderr, "⊘ check-merge-signature 自检判不了（夹具复位失败）：%v\n", err)
			return cmsRCNoConclusion
		}
		if err := c.setup(f); err != nil {
			fmt.Fprintf(stderr, "⊘ check-merge-signature 自检判不了（%s 布置失败）：%v\n", c.name, err)
			return cmsRCNoConclusion
		}
		rep := cmsRun(f.o)
		var buf bytes.Buffer
		cmsRenderText(&buf, rep, f.o)
		out := buf.String()
		if rep.RC != c.want || !strings.Contains(out, c.wantSub) {
			fails++
			got := out
			if len(got) > 400 {
				got = got[:400] + "…"
			}
			fmt.Fprintf(&detail, "  · %s：want rc=%d ∧ 含 %q ⟷ got rc=%d\n%s\n", c.name, c.want, c.wantSub, rep.RC, got)
		}
	}
	if fails > 0 {
		fmt.Fprintf(stdout, "✗ check-merge-signature 自检不过（%d 组）：\n%s", fails, detail.String())
		return cmsRCFail
	}
	fmt.Fprintln(stdout, "✓ check-merge-signature 自检全过（正控 1 组 · 负控 5 组：无签=8 / 件被换=1 / 签错=1 / 不在册=1 / 签名档坏=1）")
	return cmsRCOk
}
