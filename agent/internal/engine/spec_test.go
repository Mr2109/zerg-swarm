package engine

import (
	"strings"
	"testing"
)

// validSpec 一份**合法**定义，作为各格越界用例的基线 ——
// 每格只改一个字段，确保报错确实来自那一格，而不是别处先炸。
func validSpec() *EngineSpec {
	return &EngineSpec{
		ID:      "rec-mlx",
		Entry:   "{home}/rec-mlx",
		Home:    "{egg}/engine/engine",
		Serve:   ServeSpec{Argv: []string{"--port", "{port}", "serve", "{served_model}"}},
		Ready:   ReadySpec{Kind: ReadyHTTP, URL: "http://127.0.0.1:{port}/v1/models", ExpectStatus: 200},
		Stop:    StopSpec{Kind: StopSignal, Signal: "TERM", GraceS: 10},
		Account: AccountSpec{Kind: AccountMmap},
		Caps:    CapsSpec{SlotsKind: SlotsNone, ServedModel: "flint", CtxMax: 262144},
	}
}

func TestValidateAcceptsValidSpec(t *testing.T) {
	if err := validSpec().Validate(); err != nil {
		t.Fatalf("合法定义被判不合格：%v", err)
	}
}

func TestValidateClosedSets(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*EngineSpec)
		want   string // 期望错误里出现的关键词（说清是哪一格不合格）
	}{
		{"ready.kind 越界", func(s *EngineSpec) { s.Ready.Kind = "grpc" }, "ready.kind"},
		{"stop.kind 越界", func(s *EngineSpec) { s.Stop.Kind = "kill9" }, "stop.kind"},
		{"account.kind 越界", func(s *EngineSpec) { s.Account.Kind = "rss" }, "account.kind"},
		{"slots_kind 越界", func(s *EngineSpec) { s.Caps.SlotsKind = "http" }, "slots_kind"},
		{"id 为空", func(s *EngineSpec) { s.ID = "  " }, "缺 id"},
		{"http 档缺 url", func(s *EngineSpec) { s.Ready.URL = "" }, "url 为空"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := validSpec()
			c.mutate(s)
			err := s.Validate()
			if err == nil {
				t.Fatalf("%s：期望报错，却判通过了", c.name)
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Fatalf("%s：错误信息没说清是哪一格（要含 %q，实际 %q）", c.name, c.want, err.Error())
			}
		})
	}
}

// 空定义必须拒 —— nil 不 panic，而是给一条能读懂的错误。
func TestValidateRejectsNil(t *testing.T) {
	var s *EngineSpec
	if err := s.Validate(); err == nil {
		t.Fatal("空定义：期望报错，却判通过了")
	}
}

// tcp 档不需要 url：这是「引擎没有 HTTP 面」的合法情形（rec 的 /v1/models 就可能 404）。
func TestValidateTCPNeedsNoURL(t *testing.T) {
	s := validSpec()
	s.Ready = ReadySpec{Kind: ReadyTCP}
	if err := s.Validate(); err != nil {
		t.Fatalf("tcp 档被判不合格：%v", err)
	}
}

// 留空的可选项（stop/account/slots_kind）不参与校验 —— 未声明 = 用装载面的默认口径。
func TestValidateAllowsEmptyOptionals(t *testing.T) {
	s := validSpec()
	s.Stop = StopSpec{}
	s.Account = AccountSpec{}
	s.Caps.SlotsKind = ""
	if err := s.Validate(); err != nil {
		t.Fatalf("留空的可选项被判不合格：%v", err)
	}
}
