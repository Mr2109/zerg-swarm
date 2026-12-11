package persona

import (
	"crypto/sha256"
	"encoding/hex"
)

// Doc 是 persona 文档的版本化单元。
type Doc struct {
	Name    string `json:"name"`
	Version int    `json:"version"`
	Body    string `json:"body"`
	SHA     string `json:"sha"`
}

// Stamp 对一份文档内容打版本戳：SHA = sha256("<version>:<body>") 十六进制前 16 位。
func Stamp(name string, version int, body string) Doc {
	sum := sha256.Sum256([]byte(itoa(version) + ":" + body))
	return Doc{
		Name:    name,
		Version: version,
		Body:    body,
		SHA:     hex.EncodeToString(sum[:])[:16],
	}
}

// Compare 比较两份同名文档：
//   - name 不同 ⇒ (false, "不同件不可比")
//   - 同 name 且 new.Version > old.Version ⇒ (true, "")
//   - 同 name 且 version 未增但 body 变了 ⇒ (false, "...提示改动必须带版本号...")
//   - 完全没变 ⇒ (false, "无变化")
func Compare(old, new Doc) (bumped bool, why string) {
	if old.Name != new.Name {
		return false, "不同件不可比"
	}
	if new.Version > old.Version {
		return true, ""
	}
	if old.Body == new.Body {
		return false, "无变化"
	}
	return false, "提示改动必须带版本号：body 已变更但 version 未增加（old.v=" + itoa(old.Version) + " new.v=" + itoa(new.Version) + ")"
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	neg := i < 0
	if neg {
		i = -i
	}
	var b [20]byte
	pos := len(b)
	for i > 0 {
		pos--
		b[pos] = byte('0' + i%10)
		i /= 10
	}
	if neg {
		pos--
		b[pos] = '-'
	}
	return string(b[pos:])
}
