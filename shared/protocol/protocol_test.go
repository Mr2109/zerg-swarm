package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestNegotiate —— 协商规则的**四条负控 + 放行正控**（本单硬要求的那一组）。
//
// 口径：同主版本内可加字段、可差次号 ⇒ 放行；缺 schema / 主号高 / 主号低 / 形状坏 ⇒ 拒。
func TestNegotiate(t *testing.T) {
	cases := []struct {
		name string
		peer string
		kind RejectKind // 空 = 应放行
	}{
		{"同版本", "zerg/v1", ""},
		{"同主版本带次号", "zerg/v1.7", ""},
		{"同主版本带空白", "  zerg/v1  ", ""},
		{"负控①缺 schema", "", KindMissing},
		{"负控②主版本高", "zerg/v2", KindTooNew},
		{"负控③主版本低", "zerg/v0", KindTooOld},
		{"形状坏", "zerg/1", KindMalformed},
		{"形状坏-尾巴", "zerg/v1x", KindMalformed},
		{"形状坏-别的产品", "openai/v1", KindMalformed},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := Negotiate(c.peer)
			if c.kind == "" {
				if err != nil {
					t.Fatalf("应放行，实得拒：%v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("应拒（%s），实得放行", c.kind)
			}
			inc, ok := err.(*Incompatible)
			if !ok {
				t.Fatalf("错误类型应为 *Incompatible，实得 %T", err)
			}
			if inc.Kind != c.kind {
				t.Fatalf("kind = %s（要 %s）", inc.Kind, c.kind)
			}
		})
	}
}

// TestLogLine 日志行**逐字**钉住（运维按它 grep；改一个字就是改契约）。
func TestLogLine(t *testing.T) {
	inc := &Incompatible{Kind: KindTooNew, Peer: "zerg/v2"}
	want := "📜 协议 zerg/v2 不兼容（本端支持 1-1）⇒ 拒"
	if got := inc.LogLine(); got != want {
		t.Fatalf("日志行不逐字：\n got %q\nwant %q", got, want)
	}
	// 缺 schema 的形态：占位 <缺>（不是一个空串，好让 grep 一眼看出「对端没报」）。
	inc = &Incompatible{Kind: KindMissing}
	if got := inc.LogLine(); got != "📜 协议 <缺> 不兼容（本端支持 1-1）⇒ 拒" {
		t.Fatalf("缺 schema 日志行不逐字：%q", got)
	}
}

// TestValidateEnvelope —— 信封级判定：四条负控 + 「同版本缺字段应放行」。
//
// ★ 最后那条是本单的**硬约束**：不得只因缺字段就拒 —— 只有 `schema` 缺席才拒。
func TestValidateEnvelope(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		kind RejectKind
	}{
		{"正常心跳体", `{"schema":"zerg/v1","machine":"edge-node","healthy":true}`, ""},
		{"同版本缺字段（只剩 schema）", `{"schema":"zerg/v1"}`, ""},
		{"同版本多未知键", `{"schema":"zerg/v1","zzz":[1,2,3]}`, ""},
		{"负控①缺 schema", `{"machine":"edge-node","healthy":true}`, KindMissing},
		{"负控①缺 schema（空对象）", `{}`, KindMissing},
		{"负控②主版本高", `{"schema":"zerg/v2","machine":"edge-node"}`, KindTooNew},
		{"负控③主版本低", `{"schema":"zerg/v0","machine":"edge-node"}`, KindTooOld},
		{"schema 不是字符串", `{"schema":1}`, KindMalformed},
		{"不是 JSON 对象", `[1,2]`, KindMalformed},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			id, err := ValidateEnvelope([]byte(c.raw))
			if c.kind == "" {
				if err != nil {
					t.Fatalf("应放行，实得拒：%v", err)
				}
				if id == "" {
					t.Fatalf("放行时应回报对端协议号")
				}
				return
			}
			if err == nil {
				t.Fatalf("应拒（%s），实得放行（id=%q）", c.kind, id)
			}
			inc, ok := err.(*Incompatible)
			if !ok || inc.Kind != c.kind {
				t.Fatalf("kind = %v（要 %s）", err, c.kind)
			}
		})
	}
}

// TestStampJSON —— 只加不改：补 schema 之后原字节一个不丢，已有 schema 一字不动。
func TestStampJSON(t *testing.T) {
	in := []byte(`{"machine":"edge-node","healthy":true}`)
	out := StampJSON(in)
	if !strings.HasPrefix(string(out), `{"schema":"zerg/v1",`) {
		t.Fatalf("schema 不是首键：%s", out)
	}
	var obj map[string]interface{}
	if err := json.Unmarshal(out, &obj); err != nil {
		t.Fatalf("补完不是合法 JSON：%v", err)
	}
	if obj["machine"] != "edge-node" || obj["healthy"] != true {
		t.Fatalf("原有键丢了：%s", out)
	}
	if strings.Count(string(out), `"schema"`) != 1 {
		t.Fatalf("schema 重复：%s", out)
	}
	// 已有 schema ⇒ 原样返回（✗ 不覆盖对端自报的版本：覆盖就等于替对端说谎）。
	has := []byte(`{"schema":"zerg/v2","machine":"edge-node"}`)
	if string(StampJSON(has)) != string(has) {
		t.Fatalf("已有 schema 被改写：%s", StampJSON(has))
	}
	// 空对象与非对象。
	if got := string(StampJSON([]byte(`{}`))); got != `{"schema":"zerg/v1"}` {
		t.Fatalf("空对象补错：%s", got)
	}
	arr := []byte(`[1,2]`)
	if string(StampJSON(arr)) != string(arr) {
		t.Fatalf("非对象不应改：%s", StampJSON(arr))
	}
}
