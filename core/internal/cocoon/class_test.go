package cocoon

// class_test.go —— P1 · queue-open-class 的三条判据：
//
//	① 契约 `[茧.ai].class` 缺省 ⇒ cocoon（Q-F），写错 ⇒ **解契约这一刻就拒**（行号点名）；
//	② open 定档 = 冻结：首写成功、同值幂等、异值拒（ErrClassImmutable）；
//	③ 运行期只能自降不能自升（AuthorizeClassRequest）。

import (
	"errors"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/prioqueue"
)

// aiClassSpec —— 复用 spec_test.go 的合法骨架（有 digest 的最小契约）+ 一行 class。
func aiClassSpec(classLine string) string {
	return aiSpecWith("[茧.ai]\nenabled = true\n" + classLine)
}

func TestSpecAIClassDefaultsToCocoon(t *testing.T) {
	sp := mustParseSpec(t, aiClassSpec(`model = "m-x"`))
	if got := sp.Cocoon.AI.ClassOrDefault(); got != prioqueue.ClassCocoon {
		t.Fatalf("没写 class 落到了 %s，want cocoon（Q-F：默认 batch 会被当成 bug）", got)
	}
}

func TestSpecAIClassParsed(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{`class = "interactive"`, "interactive"},
		{`class = "cocoon"`, "cocoon"},
		{`class = "batch"`, "batch"},
		{`class = "  INTERACTIVE  "`, "interactive"}, // 归一化：落盘只留三个字面量之一
	} {
		sp := mustParseSpec(t, aiClassSpec(tc.in))
		if got := sp.Cocoon.AI.ClassOrDefault().String(); got != tc.want {
			t.Fatalf("%s ⇒ %s，want %s", tc.in, got, tc.want)
		}
	}
}

func TestSpecAIClassUnknownRejected(t *testing.T) {
	src := aiClassSpec(`class = "urgent"`)
	sp, err := ParseSpec([]byte(src))
	if err == nil {
		t.Fatalf("未知 class 竟然通过了：%+v", sp.Cocoon.AI)
	}
	var se *SpecError
	if !errors.As(err, &se) {
		t.Fatalf("错误不是 SpecError（拿不到行号）：%v", err)
	}
	if !strings.Contains(err.Error(), "茧.ai.class") {
		t.Fatalf("报错没点名 茧.ai.class：%v", err)
	}
}

// 关了 AI 面却写 class ⇒ 笔误，拒（与 base/model 同一条纪律）。
func TestSpecAIClassWithoutEnabledRejected(t *testing.T) {
	src := aiSpecWith("[茧.ai]\nclass = \"interactive\"")
	if _, err := ParseSpec([]byte(src)); err == nil {
		t.Fatal("enabled 不是 true 时给了 class，竟然通过了")
	}
}

func TestMetaFreezeAIClass(t *testing.T) {
	m := New("c1", "", "tester")

	if err := m.FreezeAIClass("interactive"); err != nil {
		t.Fatalf("首写失败：%v", err)
	}
	if m.AIClass != "interactive" {
		t.Fatalf("冻结值没落上：%q", m.AIClass)
	}
	// 同值幂等（dry-run 之后真跑 / 失败重试都会再写一次）
	if err := m.FreezeAIClass("interactive"); err != nil {
		t.Fatalf("同值重写被拒了（重试会红）：%v", err)
	}
	// 换成另一个档 ⇒ 拒
	err := m.FreezeAIClass("batch")
	if !errors.Is(err, ErrClassImmutable) {
		t.Fatalf("换档没被拒：%v", err)
	}
	if m.AIClass != "interactive" {
		t.Fatalf("被拒后冻结值被改坏了：%q", m.AIClass)
	}
	// 未知档 ⇒ 拒（解析层）
	if err := m.FreezeAIClass("urgent"); err == nil {
		t.Fatal("未知档竟然冻结成功")
	}
}

func TestMetaAIClassOldMetaIsCocoon(t *testing.T) {
	m := New("c1", "", "tester") // 老 meta：没有 ai_class 这一格
	if got := m.AIClassOrDefault(); got != prioqueue.ClassCocoon {
		t.Fatalf("老 meta 的档 = %s，want cocoon（Q-F）", got)
	}
	var nilMeta *Meta
	if got := nilMeta.AIClassOrDefault(); got != prioqueue.ClassCocoon {
		t.Fatalf("nil meta 的档 = %s，want cocoon", got)
	}
}

func TestAuthorizeClassRequest(t *testing.T) {
	// 冻结在 cocoon：自降（batch）可以，自升（interactive）拒
	if got, err := AuthorizeClassRequest("cocoon", "batch"); err != nil || got != prioqueue.ClassBatch {
		t.Fatalf("自降被拒了：%v %v", got, err)
	}
	if _, err := AuthorizeClassRequest("cocoon", "interactive"); !errors.Is(err, ErrClassImmutable) {
		t.Fatalf("自升没被拒：%v", err)
	}
	// 空请求 ⇒ 沿用冻结值
	if got, err := AuthorizeClassRequest("cocoon", ""); err != nil || got != prioqueue.ClassCocoon {
		t.Fatalf("空请求没有沿用冻结值：%v %v", got, err)
	}
	// 冻结在 batch：连 cocoon 也算自升
	if _, err := AuthorizeClassRequest("batch", "cocoon"); !errors.Is(err, ErrClassImmutable) {
		t.Fatalf("batch → cocoon 没被拒：%v", err)
	}
	// 未知请求值 ⇒ 拒，且原因里带上原值
	if _, err := AuthorizeClassRequest("cocoon", "urgent"); !errors.Is(err, ErrClassImmutable) {
		t.Fatalf("未知请求值没被拒：%v", err)
	}
	// 报错要能读懂"从哪升到哪"
	_, err := AuthorizeClassRequest("cocoon", "interactive")
	if err == nil || !strings.Contains(err.Error(), "cocoon") || !strings.Contains(err.Error(), "interactive") {
		t.Fatalf("报错没回显两个档位名：%v", err)
	}
}
