// Package protocol —— 主控 ↔ 子端/茧 消息信封的**协议版本协商**（单一真源）。
//
// 病灶（本件要挡的那一件事）：两端之间跑的全是 JSON 消息，从前只按**字段名**互相
// 猜形状 —— 对端换了版本也照解，解不出的键静默变零值（= 错解析，比报错更贵：
// 它让「不兼容」伪装成「一切正常」）。协议号进信封之后，不兼容在**入口**就被拒。
//
// 三条规则（本单口径 · Mr2109 定）：
//
//	① 同一主版本内**可以加字段**：旧端忽略未识别的键 ⇒ **不许因「缺字段」拒**
//	   （唯一例外是信封的 `schema` 键本身：它缺席 = 对端没报版本 ⇒ 拒）；
//	② 主版本**高于**本端支持上限 ⇒ 拒，并提示升级**本端**（本端太老）；
//	③ 主版本**低于**本端支持下限 ⇒ 拒，并提示升级**对端**（对端太老）。
//
// 信封形态 = 「原来的消息体 + 一个 `schema` 键」—— **不嵌套、不改旧键**（只加不改），
// 所以既有的 `{"machine":…}` / `{"ok":true,…}` / `{"schema":…}` 消费侧零改动。
//
// 为什么放在 shared（而不是各写一份）：主控与子端是两个 Go module（core / agent），
// 判定规则一旦各写一份就必然漂成两套（与《设计-资源管理器》§八 用 shared 的理由同源）。
package protocol

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// 协议号与支持区间。
//
// Schema 是**当前**协议号（信封里写这一个）；MinMajor/MaxMajor 是本端**能读**的主号区间。
// 区间目前是单点 [1,1] —— 以后放宽（比如 1 与 2 并存一版）只改这两个常量，
// 判定逻辑与文案不动。
const (
	Schema   = "zerg/v1"
	Major    = 1
	MinMajor = 1
	MaxMajor = 1
)

// RCode —— 不兼容的**退码约定**：2（与 CLI「用法错 / 不给结论」同一档）。
//
// 为什么复用 2：这一族错误的语义就是「这次调用**不成立**，别拿回执当结果」，
// 而不是「跑了但结果坏」（1/8 各有其主）。HTTP 侧按 400 落地并把本值写进体里（`rc`）。
const RCode = 2

// Supported 渲染本端支持的主号区间（`1-1`）—— 日志与错误文案共用的**唯一**渲染口。
func Supported() string { return fmt.Sprintf("%d-%d", MinMajor, MaxMajor) }

// RejectKind —— 拒执的机读原因（进响应体的 `reason`，供调用方分辨「该升级谁」）。
type RejectKind string

const (
	KindMissing   RejectKind = "protocol_missing"   // 信封里没有 schema 键
	KindMalformed RejectKind = "protocol_malformed" // schema 不是 `zerg/v<主>[.<次>]`
	KindTooNew    RejectKind = "protocol_too_new"   // 对端主号 > 本端上限（本端该升级）
	KindTooOld    RejectKind = "protocol_too_old"   // 对端主号 < 本端下限（对端该升级）
)

// MissingLabel —— 缺 schema 时日志/文案里的占位（逐字，便于 grep 与判据）。
const MissingLabel = "<缺>"

// Incompatible —— 协议不兼容的**唯一**错误类型（调用方用 errors.As 取 Kind/Peer）。
type Incompatible struct {
	Kind RejectKind
	Peer string // 对端自报的协议号（缺 schema 时为空串）
}

// Error 是给人读的判词（含「该升级哪一端」）。
func (e *Incompatible) Error() string {
	peer := e.Peer
	if peer == "" {
		peer = MissingLabel
	}
	switch e.Kind {
	case KindMissing:
		return fmt.Sprintf("协议信封缺 `schema` 键（对端没报协议版本）⇒ 拒 —— 本端要求 %s；"+
			"✗ 不按缺省值错解析（缺版本 ≠ v%s）", Schema, Schema)
	case KindMalformed:
		return fmt.Sprintf("协议号 %q 认不得（要形如 %s）⇒ 拒", peer, Schema)
	case KindTooNew:
		return fmt.Sprintf("协议 %s 主号高于本端支持（%s）⇒ 拒；请升级**本端**", peer, Supported())
	case KindTooOld:
		return fmt.Sprintf("协议 %s 主号低于本端支持（%s）⇒ 拒；请升级**对端**", peer, Supported())
	}
	return fmt.Sprintf("协议 %s 不兼容（本端支持 %s）⇒ 拒", peer, Supported())
}

// LogLine 是**逐字**约定的日志行（运维/判据按它 grep）：
//
//	📜 协议 <v> 不兼容（本端支持 <min>-<max>）⇒ 拒
func (e *Incompatible) LogLine() string {
	peer := e.Peer
	if peer == "" {
		peer = MissingLabel
	}
	return fmt.Sprintf("📜 协议 %s 不兼容（本端支持 %s）⇒ 拒", peer, Supported())
}

// Parse 拆 `zerg/v<主>[.<次>]`（严格：多余字符/空段/非数字 ⇒ ok=false）。
func Parse(id string) (major, minor int, ok bool) {
	s := strings.TrimSpace(id)
	if !strings.HasPrefix(s, "zerg/v") {
		return 0, 0, false
	}
	rest := strings.TrimPrefix(s, "zerg/v")
	parts := strings.SplitN(rest, ".", 2)
	m, err := parseUint(parts[0])
	if err != nil {
		return 0, 0, false
	}
	mi := 0
	if len(parts) == 2 {
		mi, err = parseUint(parts[1])
		if err != nil {
			return 0, 0, false
		}
	}
	return m, mi, true
}

func parseUint(s string) (int, error) {
	if s == "" {
		return 0, fmt.Errorf("空")
	}
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("非数字")
		}
		n = n*10 + int(r-'0')
	}
	return n, nil
}

// Negotiate 是对端协议号的**唯一判定口**（nil = 同主版本内 ⇒ 放行）。
//
// 放行的含义（写死，别处不许再解释）：对端主号落在 [MinMajor,MaxMajor] 内即为兼容 ——
// 次号差异、多出来的键、缺席的**其它**字段一律不影响判定（规则①：同主版本内可加字段）。
func Negotiate(peer string) error {
	id := strings.TrimSpace(peer)
	if id == "" {
		return &Incompatible{Kind: KindMissing}
	}
	major, _, ok := Parse(id)
	if !ok {
		return &Incompatible{Kind: KindMalformed, Peer: id}
	}
	if major > MaxMajor {
		return &Incompatible{Kind: KindTooNew, Peer: id}
	}
	if major < MinMajor {
		return &Incompatible{Kind: KindTooOld, Peer: id}
	}
	return nil
}

// ValidateEnvelope 校验一条**消息信封**（原始 JSON 字节），返回对端自报的协议号。
//
// 只做三件事：① 必须是 JSON 对象；② 必须带 `schema` 键且是字符串；③ 协议号过 Negotiate。
// **不**要求任何别的键（规则①：不得只因缺字段就拒），也**不**因为多了未识别的键而拒。
func ValidateEnvelope(raw []byte) (string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "", &Incompatible{Kind: KindMissing}
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return "", &Incompatible{Kind: KindMalformed, Peer: "<非 JSON 对象>"}
	}
	rv, ok := obj["schema"]
	if !ok {
		return "", &Incompatible{Kind: KindMissing}
	}
	var id string
	if err := json.Unmarshal(rv, &id); err != nil {
		return "", &Incompatible{Kind: KindMalformed, Peer: string(rv)}
	}
	if err := Negotiate(id); err != nil {
		return id, err
	}
	return id, nil
}

// StampJSON 给一条 JSON 对象消息**补上** `schema` 键（已有 ⇒ 一字不动），返回新字节。
//
// 形态：`{"schema":"zerg/v1",` + 原对象去掉首个 `{` 的余下字节 —— **首键插入**，
// 其余键的字节与顺序逐字保留（不 round-trip 重排缩进，避免造出假 diff）。
// 非对象（数组/标量/坏 JSON/空）⇒ 原样返回（那里没有信封可补，判断交给调用方）。
func StampJSON(raw []byte) []byte {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return raw
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return raw
	}
	if _, ok := obj["schema"]; ok {
		return raw
	}
	out := make([]byte, 0, len(trimmed)+len(Schema)+16)
	out = append(out, '{')
	out = append(out, `"schema":`...)
	out = append(out, strconv.Quote(Schema)...)
	rest := trimmed[1:]
	if strings.TrimSpace(string(rest)) == "}" {
		// 空对象 `{}`（或只有空白）⇒ 补完即闭合，✗ 别留一个尾逗号造出坏 JSON。
		out = append(out, '}')
	} else {
		out = append(out, ',')
		out = append(out, rest...)
	}
	return out
}

// StampObject 给 map 形态的消息体补 `schema`（子端心跳/上报这类在内存里拼的体用它）。
func StampObject(body map[string]interface{}) map[string]interface{} {
	if body == nil {
		return map[string]interface{}{"schema": Schema}
	}
	if _, ok := body["schema"]; !ok {
		body["schema"] = Schema
	}
	return body
}
