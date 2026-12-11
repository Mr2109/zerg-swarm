// gap_fp2_shadow.go —— IDEA-3b · **影子列**（新指纹 fp2：只记账、不参与任何判定）
//
// 铁律（Mr2109 2026-12-10 拍 3a/3b 分治）：
//   ✗ 不许把 fp2 写进池行 —— 池行加新键会让 `TestGapIdeaAddTTLDaysDefault7`（逐字节比行）判红。
//   ✗ 不许改 `gapSuggestionFP`，✗ 不许让去重/幂等读 fp2。老 `fp` 一字不动。
//   fp2 一律写**独立旁路件** `<状态目录>/gap-fp2-shadow.jsonl`（best-effort：失败只忽略）。
//
// 白名单的理由（行号/版本号/PR 号**不归一**）：
//   行号（`:41`）与版本号（`3.0`/`v2.5.11`）是**不同事实的分界** —— 归一化会把两个不同缺陷
//   并成一条（`:41` 的越界与 `:97` 的越界是两个缺陷；`v2.5.11` 与 `v2.5.12` 是两个版本）。
//   `#123` 的 PR 号同理：不同 PR 是不同事实。归一它们 = 把不同缺陷并成一条 = 影子列失去意义。

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// gapFP2NormRe —— 单遍归一的正则：白名单（保留）在前、归一（替换）在后。
//
// 分支顺序即优先级（Go regexp 交替 = 最左最先）：
//
//	:\d+                    冒号后行号   ⇒ 保留（不同落点 = 不同事实）
//	v?\d+\.\d+(?:\.\d+)*    版本号       ⇒ 保留（不同版本 = 不同事实）
//	#\d+                    PR 号        ⇒ 保留（不同 PR = 不同事实）
//	第\d+条                  第N条        ⇒ 第#条（同条目的不同编号 = 同一事实）
//	\d+                     纯数字串     ⇒ #（编号差异 = 同一事实）
var gapFP2NormRe = regexp.MustCompile(`:\d+|v?\d+\.\d+(?:\.\d+)*|#\d+|第\d+条|\d+`)

// gapFP2VersionRe —— 版本号形状（给替换函数判分支用）。
var gapFP2VersionRe = regexp.MustCompile(`^v?\d+(\.\d+)+$`)

// gapFP2Canon —— 规范化：小写、压缩空白、去标点；数字归一但有白名单。
//
// 归一规则（逐条）：
//   - 纯数字串（`123`）⇒ `#`
//   - `第N条` 里的 N ⇒ `#`（`第3条` 与 `第7条` 同指纹）
//   - 冒号后带行号的（`:41`）**不归一**（保留原样 · 不同落点 = 不同事实）
//   - 版本号（`3.0`/`v2.5.11`）**不归一**（保留原样 · 不同版本 = 不同事实）
//   - `#123` 的 PR 号**不归一**（保留原样 · 不同 PR = 不同事实）
//
// 去标点只去**原有**标点；归一产生的 `#` 是标记、保留（否则「有编号」与「无编号」会并掉）。
func gapFP2Canon(s string) string {
	// ① 小写 + 压缩空白
	s = strings.ToLower(s)
	s = regexp.MustCompile(`\s+`).ReplaceAllString(s, " ")
	s = strings.TrimSpace(s)

	// ② 单遍归一（白名单保留 · 其余数字归一）
	s = gapFP2NormRe.ReplaceAllStringFunc(s, gapFP2NormReplace)

	// ③ 去标点：只留字母/数字/汉字/空格/`#`（`#` 是②产生的归一标记）
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ' || r == '#' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// gapFP2NormReplace —— ② 的替换函数：按匹配形状决定「保留」还是「归一」。
func gapFP2NormReplace(m string) string {
	switch {
	case strings.HasPrefix(m, ":"):
		return m // 冒号后行号 ⇒ 保留（`:41` ≠ `:97`）
	case strings.HasPrefix(m, "#"):
		return m // PR 号 ⇒ 保留（`#123` ≠ `#456`）
	case gapFP2VersionRe.MatchString(m):
		return m // 版本号 ⇒ 保留（`v2.5.11` ≠ `v2.5.12`）
	case strings.HasPrefix(m, "第"):
		return "第#条" // 第N条 ⇒ 第#条（`第3条` == `第7条`）
	default:
		return "#" // 纯数字串 ⇒ #（`123` == `456`）
	}
}

// gapFP2 —— 新指纹：blake2b-256(kind + "\x00" + canon) 取前 16 hex。
//
// ★ 仓里没引 blake2b 依赖（`golang.org/x/crypto/blake2b` 不在 go.mod），影子列又只是
//
//	记账、不参与判定 ⇒ 用标准库 sha256 代替（口径差记在这里，将来真要 blake2b 再换）。
//	与老 `fp`（`gapSuggestionFP` = sha256 口径）**互不相干**：fp2 只进旁路件。
func gapFP2(kind, symptom string) string {
	canon := gapFP2Canon(symptom)
	payload := kind + "\x00" + canon
	h := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(h[:])[:16]
}

// gapFP2ShadowAppend —— 追加一行到 `<stateDir>/gap-fp2-shadow.jsonl`。
//
// 行形状：`{"cid","kind","fp_old","fp2","at"}`（五格 · 与池行**完全无关**）。
// best-effort：失败只忽略（影子列是记账、不是判定，写不进不影响主流程）。
func gapFP2ShadowAppend(stateDir, cid, kind, symptom, fpOld string) error {
	fp2 := gapFP2(kind, symptom)
	row := map[string]string{
		"cid":    cid,
		"kind":   kind,
		"fp_old": fpOld,
		"fp2":    fp2,
		"at":     time.Now().Format(time.RFC3339),
	}
	line, err := json.Marshal(row)
	if err != nil {
		return err
	}
	line = append(line, '\n')

	path := filepath.Join(stateDir, "gap-fp2-shadow.jsonl")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(line)
	return err
}
