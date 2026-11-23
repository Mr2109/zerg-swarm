// Package agent 包含凭据类路径的识别与拒读守卫（第一段：T4）。
//
// 凭据面铁律（Mr2109 定）：口令/令牌/验证码不进 argv、URL、日志、聊天；
// 凭据类路径默认拒读，须由人工在白名单件 ~/.zerg/brain-read-allow.txt 中
// 显式放行才可读。本文件只识别、只描述，不执行任何读取。
package agent

import (
	"os"
	"path/filepath"
	"strings"
)

// credentialBaseSuffixes 是「后缀」基名规则（命中后缀即视为凭据基名）。
// 例：*.pem、*.key、*.p12、*.pfx、*.keystore。
var credentialBaseSuffixes = []string{
	".pem",
	".key",
	".p12",
	".pfx",
	".keystore",
}

// credentialBasePrefixes 是「前缀」基名规则（命中前缀即视为凭据基名）。
// 例：.env.*（.env.local、.env.prod …）。
var credentialBasePrefixes = []string{
	".env.",
}

// credentialBaseExact 是「精确」基名规则。
var credentialBaseExact = []string{
	".env",
	"id_rsa",
	"id_ed25519",
	"id_ecdsa",
	"id_dsa",
	"token",
	"token.txt",
	"credentials",
	"credentials.json",
	".netrc",
	".git-credentials",
}

// credentialPathSegments 是「路径段」规则：路径中任一段等于其中任一值即命中。
var credentialPathSegments = []string{
	".ssh",
	".gnupg",
	".aws",
	"vault",
	"secrets",
	// ★ 不列 `.zerg`：整个目录段匹配会把 ~/.zerg/state 下的设计稿/任务单/账本
	//   一并判成凭据（脑连自己的稿都读不了）。.zerg 里的真凭据靠基名规则
	//   (`token` / `token.txt` / `credentials.json`) 命中，粒度更准。
}

// credentialNameKeywords 是「名字关键词」规则（大小写不敏感）：
// 基名含其中任一关键词即视为凭据，除非是模板/示例（见 isTemplateLike）。
var credentialNameKeywords = []string{
	"token",
	"secret",
	"password",
	"apikey",
	"api_key",
	"credential",
}

// IsCredentialPath 判定 p 是否属「凭据类路径」。
//
// 判定分三档，任一命中即返回 true：
//   - 基名匹配（精确 / *.pem 之类后缀 / .env.* 之类前缀）；
//   - 路径段匹配（任一段等于 .ssh、.zerg、secrets …）；
//   - 基名含 token/secret/password/apikey/api_key/credential（大小写不敏感）。
//
// 全局排除：路径段含 testdata 的件一律不算（即便基名命中 token.txt 亦然）。
// 模板/示例排除：含关键词但基名以 *.example / *.sample / *.md 结尾，
// 或含 _test.go 的件，一律不算。
func IsCredentialPath(p string) bool {
	segments := strings.Split(p, "/")

	// 全局排除：testdata/ 下的件一律不算凭据。
	for _, s := range segments {
		if s == "testdata" {
			return false
		}
	}

	base := filepath.Base(p)

	if matchCredentialBase(base) {
		return true
	}

	for _, s := range segments {
		if isCredentialSegment(s) {
			return true
		}
	}

	lower := strings.ToLower(base)
	for _, kw := range credentialNameKeywords {
		if strings.Contains(lower, kw) {
			if isTemplateLike(base) {
				return false
			}
			return true
		}
	}

	return false
}

// matchCredentialBase 判定 base 是否命中基名规则（后缀 / 前缀 / 精确）。
func matchCredentialBase(base string) bool {
	for _, suf := range credentialBaseSuffixes {
		if strings.HasSuffix(base, suf) {
			return true
		}
	}
	for _, pre := range credentialBasePrefixes {
		if strings.HasPrefix(base, pre) {
			return true
		}
	}
	for _, ex := range credentialBaseExact {
		if base == ex {
			return true
		}
	}
	return false
}

// isCredentialSegment 判定路径段 s 是否命中路径段规则。
func isCredentialSegment(s string) bool {
	for _, seg := range credentialPathSegments {
		if s == seg {
			return true
		}
	}
	return false
}

// isTemplateLike 判定 base 是否为模板/示例（应被排除）。
func isTemplateLike(base string) bool {
	return strings.HasSuffix(base, ".example") ||
		strings.HasSuffix(base, ".sample") ||
		strings.HasSuffix(base, ".md") ||
		strings.Contains(base, "_test.go")
}

// CredentialRefusalMessage 返回一句中文拒读说明：点明该路径属凭据面、
// 默认拒读、需人签白名单才可读，并指明白名单件名 ~/.zerg/brain-read-allow.txt。
func CredentialRefusalMessage(p string) string {
	return "路径 `" + p + "` 属凭据类文件，系统默认拒读；如确需读取，须由人工在白名单件 ~/.zerg/brain-read-allow.txt 中显式放行。"
}

// brainReadAllowPath —— 人签白名单件（逐行一个绝对路径或目录前缀，`#` 注释）。
func brainReadAllowPath() string {
	if v := os.Getenv("ZERG_BRAIN_READ_ALLOW"); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".zerg", "brain-read-allow.txt")
}

// IsPathAllowedByWhitelist —— 该路径是否被人签白名单显式放行。
//
// fail-closed：白名单件读不到 / 为空 ⇒ 一律不放行（宁可拦错，不可放错）。
func IsPathAllowedByWhitelist(p string) bool {
	f := brainReadAllowPath()
	if f == "" {
		return false
	}
	b, err := os.ReadFile(f)
	if err != nil {
		return false
	}
	want := filepath.Clean(p)
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		got := filepath.Clean(line)
		if got == want {
			return true
		}
		// 目录前缀放行：`<dir>/` 形式，命中其下任意件
		if strings.HasSuffix(line, "/") && strings.HasPrefix(want, got+string(os.PathSeparator)) {
			return true
		}
	}
	return false
}

// readSurfaceTools —— 带路径参数的只读工具（凭据闸只对这些生效）。
var readSurfaceTools = map[string]bool{
	"read": true, "fs_read": true, "doc_search": true, "grep": true, "glob": true, "ls": true,
}

// CredentialReadGate —— 凭据路径闸（可在单测里直接调，不依赖 ExecuteTool）。
//
// 返回 deny=true 时 msg 为拒读说明、path 为被拦的路径；deny=false 时 path 仍会带上
// 「本调用带的路径」（便于观测），空串表示本次调用不带路径参数。
func CredentialReadGate(toolName string, args map[string]any) (deny bool, msg, path string) {
	if !readSurfaceTools[toolName] {
		return false, "", ""
	}
	for _, k := range []string{"path", "file_path", "filename"} {
		v, ok := args[k].(string)
		if !ok || strings.TrimSpace(v) == "" {
			continue
		}
		path = v
		break
	}
	if path == "" {
		return false, "", ""
	}
	if !IsCredentialPath(path) {
		return false, "", path
	}
	if IsPathAllowedByWhitelist(path) {
		return false, "", path
	}
	return true, CredentialRefusalMessage(path), path
}
