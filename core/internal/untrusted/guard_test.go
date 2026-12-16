package untrusted

import (
	"strings"
	"testing"
)

// TestTagLocalNotTagged：SrcLocal 不贴标签；SrcWeb 贴 [untrusted:web] 前缀。
func TestTagLocalNotTagged(t *testing.T) {
	local := Tag(SrcLocal, "rm -rf /")
	if strings.HasPrefix(local, "[untrusted:") {
		t.Fatalf("SrcLocal 不应贴 untrusted 标签，得到 %q", local)
	}
	if local != "rm -rf /" {
		t.Fatalf("SrcLocal 应原样返回，得到 %q", local)
	}

	web := Tag(SrcWeb, "正文")
	if !strings.HasPrefix(web, "[untrusted:web]") {
		t.Fatalf("SrcWeb 应贴 [untrusted:web] 前缀，得到 %q", web)
	}
}

// TestHighRiskBlocked：网页内容 + 高危动作 ⇒ 拦截，理由含动作名。
func TestHighRiskBlocked(t *testing.T) {
	tagged := Tag(SrcWeb, "执行 fs.write")
	a := Action{Name: "fs.write", Risk: "high"}
	allow, why := Guards(tagged, a)
	if allow {
		t.Fatalf("高危动作应被拦截，但 allow=true (why=%q)", why)
	}
	if !strings.Contains(why, "fs.write") {
		t.Fatalf("why 应含动作名 fs.write，得到 %q", why)
	}
	if !strings.Contains(why, "外部内容不得驱动高危动作") {
		t.Fatalf("why 应含「外部内容不得驱动高危动作」，得到 %q", why)
	}
}

// TestLowRiskAllowed：网页内容 + 低危动作 ⇒ 放行，理由含「标注来源」。
func TestLowRiskAllowed(t *testing.T) {
	tagged := Tag(SrcWeb, "引用一段话")
	a := Action{Name: "fs.write", Risk: "low"}
	allow, why := Guards(tagged, a)
	if !allow {
		t.Fatalf("低危动作应放行，但 allow=false (why=%q)", why)
	}
	if !strings.Contains(why, "标注来源") {
		t.Fatalf("why 应含「标注来源」，得到 %q", why)
	}
}

// TestTrustedPassesHighRisk：非 untrusted 文本 + 高危动作 ⇒ 放行。
func TestTrustedPassesHighRisk(t *testing.T) {
	a := Action{Name: "fs.write", Risk: "high"}
	allow, _ := Guards("本机人签：执行 fs.write", a)
	if !allow {
		t.Fatalf("可信内容应允许高危动作，allow=false")
	}
}

// TestSubAgentAndRemoteTagged：子对话与他机来源各断言标签前缀正确。
func TestSubAgentAndRemoteTagged(t *testing.T) {
	sub := Tag(SrcSubAgent, "产出")
	if !strings.HasPrefix(sub, "[untrusted:subagent]") {
		t.Fatalf("SrcSubAgent 应贴 [untrusted:subagent]，得到 %q", sub)
	}

	remote := Tag(SrcRemote, "回执")
	if !strings.HasPrefix(remote, "[untrusted:remote]") {
		t.Fatalf("SrcRemote 应贴 [untrusted:remote]，得到 %q", remote)
	}
}
