// ai_resolve_test.go —— P2 判据件：模型 id / 上游端点的**来源**必须可判、降级必须明告。
//
// 六格（①–⑥ 见 README 的四格表；⑤ 是 SkipLive 的负控格，⑥ 是静态守卫）：
//
//	① 显式参数 ⇒ 用它，来源 option，零明告、零拨号。
//	② 只有 env ⇒ 用它，来源 env:…，零明告、零拨号。
//	③ 都没有 + 上游只有一个模型 ⇒ 用它，来源 live:<url>/v1/models，零明告。
//	④ 都没有 + 上游报多个 ⇒ **拒**（ErrAIModelAmbiguous），不猜、候选进明告。
//	⑤ 都没有 + 读不到 / 跳过探测 ⇒ 内置值 + **恰好一条**明告（✗ 静默回落）。
//	⑥ 静态守卫：`DefaultCocoonAIModel` / `DefaultAIUpstream` 只许在 ai_resolve.go 与 spec.go 出现。
package cocoon

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// aiTestModelsServer —— 假上游：只答 `/v1/models`（返回给定 id 表），并把调用次数记在 hits 里。
func aiTestModelsServer(t *testing.T, ids ...string) (*httptest.Server, *int) {
	t.Helper()
	hits := 0
	mux := http.NewServeMux()
	mux.HandleFunc(aiModelsPath, func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Header().Set("Content-Type", "application/json")
		parts := make([]string, 0, len(ids))
		for _, id := range ids {
			parts = append(parts, fmt.Sprintf(`{"id":%q}`, id))
		}
		fmt.Fprintf(w, `{"object":"list","data":[%s]}`, strings.Join(parts, ","))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, &hits
}

// ① 显式参数最高优先：不读 env、不拨号、零明告。
func TestResolveAIExplicitWins(t *testing.T) {
	t.Setenv(EnvAIModel, "env-model-should-lose")
	t.Setenv(EnvAIUpstream, "http://127.0.0.1:1")
	var warn bytes.Buffer
	// 上游给一个必然拨不通的地址：显式 model ⇒ 本函数**不许**拨它。
	res, err := ResolveAI(context.Background(), AIResolveRequest{
		Model:    "explicit-model",
		Upstream: "http://127.0.0.1:9",
	}, &warn)
	if err != nil {
		t.Fatalf("显式参数不该失败：%v", err)
	}
	if res.Model != "explicit-model" || res.ModelSource != AISourceOption {
		t.Fatalf("model=%q source=%q，want explicit-model/option", res.Model, res.ModelSource)
	}
	if res.Upstream != "http://127.0.0.1:9" || res.UpstreamSource != AISourceOption {
		t.Fatalf("upstream=%q source=%q，want option", res.Upstream, res.UpstreamSource)
	}
	if warn.Len() != 0 {
		t.Fatalf("有显式参数时不许有降级明告，实得 %q", warn.String())
	}
	if res.Degraded() {
		t.Fatal("有显式参数 ⇒ Degraded() 必须为 false")
	}
}

// ② 只有 env：来源如实报，且同样零明告、零拨号。
func TestResolveAIEnvSecond(t *testing.T) {
	t.Setenv(EnvAIModel, "env-model")
	t.Setenv(EnvAIUpstream, "http://127.0.0.1:9")
	var warn bytes.Buffer
	res, err := ResolveAI(context.Background(), AIResolveRequest{}, &warn)
	if err != nil {
		t.Fatalf("env 档不该失败：%v", err)
	}
	if res.Model != "env-model" || res.ModelSource != AISourceEnvModel {
		t.Fatalf("model=%q source=%q，want env-model/%s", res.Model, res.ModelSource, AISourceEnvModel)
	}
	if res.UpstreamSource != AISourceEnvUpstream {
		t.Fatalf("upstream source=%q，want %q", res.UpstreamSource, AISourceEnvUpstream)
	}
	if warn.Len() != 0 || res.Degraded() {
		t.Fatalf("env 档不许有降级明告，实得 %q", warn.String())
	}
}

// ③ 都没有 + 上游恰好一个模型 ⇒ 现读的那个就是它（来源 live:…）。
func TestResolveAILiveSingleModel(t *testing.T) {
	t.Setenv(EnvAIModel, "")
	t.Setenv(EnvAIUpstream, "")
	srv, hits := aiTestModelsServer(t, "live-only-model")
	var warn bytes.Buffer
	res, err := ResolveAI(context.Background(), AIResolveRequest{Upstream: srv.URL}, &warn)
	if err != nil {
		t.Fatalf("单模型档不该失败：%v", err)
	}
	if res.Model != "live-only-model" {
		t.Fatalf("model=%q，want live-only-model（必须现读上游，✗ 用静态表）", res.Model)
	}
	if !strings.HasPrefix(res.ModelSource, AISourceLivePrefix) || !strings.Contains(res.ModelSource, aiModelsPath) {
		t.Fatalf("model_source=%q，want 前缀 %q 且含 %q", res.ModelSource, AISourceLivePrefix, aiModelsPath)
	}
	if *hits != 1 {
		t.Fatalf("上游 /v1/models 应被探 1 次，实得 %d", *hits)
	}
	if warn.Len() != 0 || res.Degraded() {
		t.Fatalf("现读成功不许有明告，实得 %q", warn.String())
	}
	if res.Model == DefaultCocoonAIModel {
		t.Fatal("现读结果撞上内置缺省名 ⇒ 本格无法区分 live 与 builtin（换一个假模型名）")
	}
}

// ④ 上游报多个模型且没配置 ⇒ **拒**，不猜；候选进明告（人要知道该配哪一个）。
func TestResolveAILiveAmbiguousRefuses(t *testing.T) {
	t.Setenv(EnvAIModel, "")
	t.Setenv(EnvAIUpstream, "")
	srv, _ := aiTestModelsServer(t, "model-b", "model-a")
	var warn bytes.Buffer
	res, err := ResolveAI(context.Background(), AIResolveRequest{Upstream: srv.URL}, &warn)
	if !errors.Is(err, ErrAIModelAmbiguous) {
		t.Fatalf("多模型 ⇒ 必须 ErrAIModelAmbiguous，实得 %v", err)
	}
	if res.Model != "" || res.ModelSource != "" {
		t.Fatalf("拒的档不许留一个「猜出来的」模型：model=%q source=%q", res.Model, res.ModelSource)
	}
	if !strings.Contains(warn.String(), "model-a") || !strings.Contains(warn.String(), "model-b") {
		t.Fatalf("明告必须列出候选（model-a / model-b），实得 %q", warn.String())
	}
	if n := strings.Count(warn.String(), aiWarnPrefix); n != 1 {
		t.Fatalf("明告应恰好 1 行，实得 %d 行：%q", n, warn.String())
	}
}

// ⑤ 读不到 / 空表 / 跳过探测 ⇒ 内置值 + **恰好一条**明告（这是"降级明告"的本体）。
func TestResolveAIFallbackAlwaysWarns(t *testing.T) {
	t.Setenv(EnvAIModel, "")
	t.Setenv(EnvAIUpstream, "")

	cases := []struct {
		name     string
		req      AIResolveRequest
		wantHint string
	}{
		{
			name:     "上游拨不到",
			req:      AIResolveRequest{Upstream: "http://127.0.0.1:9", Timeout: 500 * time.Millisecond},
			wantHint: "读不到",
		},
		{
			name:     "上游空表",
			req:      AIResolveRequest{Upstream: "", Timeout: 500 * time.Millisecond}, // 占位，下面覆盖
			wantHint: "没报任何模型",
		},
		{
			name:     "跳过探测",
			req:      AIResolveRequest{Upstream: "http://127.0.0.1:9", SkipLive: true},
			wantHint: "跳过上游探测",
		},
	}
	emptySrv, _ := aiTestModelsServer(t) // 空表
	cases[1].req.Upstream = emptySrv.URL

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var warn bytes.Buffer
			res, err := ResolveAI(context.Background(), tc.req, &warn)
			if err != nil {
				t.Fatalf("降级档不该报错（要的是「可用但明告」）：%v", err)
			}
			if res.Model != DefaultCocoonAIModel || res.ModelSource != AISourceBuiltin {
				t.Fatalf("model=%q source=%q，want 内置缺省/builtin", res.Model, res.ModelSource)
			}
			if !res.Degraded() {
				t.Fatal("走到 builtin ⇒ Degraded() 必须为 true")
			}
			if n := strings.Count(warn.String(), aiWarnPrefix); n != 1 {
				t.Fatalf("明告应恰好 1 行，实得 %d 行：%q", n, warn.String())
			}
			if !strings.Contains(warn.String(), tc.wantHint) {
				t.Fatalf("明告缺原因 %q，实得 %q", tc.wantHint, warn.String())
			}
			if !strings.Contains(warn.String(), EnvAIModel) {
				t.Fatalf("明告必须给出可用旋钮 %s，实得 %q", EnvAIModel, warn.String())
			}
		})
	}
}

// ⑥ 静态守卫：静态表只许一个读者。
//
// 为什么用"读源码"这种笨办法：Go 的类型系统拦不住"再抄一次常量"，而这一件要防的正是
// 那个抄——某天有人在 `/health` 里再写一句 `st.model = DefaultCocoonAIModel`，
// 编译、测试、运行全绿，只有"换模型不再生效"这一件事坏掉，且坏得无声。
// 本格把"读者只有一个"变成一条**会红的**字符串判据。
func TestAISourceIsSingleReader(t *testing.T) {
	// ★ 只判**代码行**（注释行跳过）：注释里提常量名是说明，不是读点。
	//   `DefaultAIUpstreamSecret` 这类前缀相同的另一个常量靠词边界排除。
	pats := []*regexp.Regexp{
		regexp.MustCompile(`\bDefaultCocoonAIModel\b`),
		regexp.MustCompile(`\bDefaultAIUpstream\b`),
	}
	files := []string{
		"broker_http.go",
		"inject.go",
		"broker.go",
		filepath.Join("..", "..", "cmd", "zerg", "family_cocoon_broker.go"),
		filepath.Join("..", "..", "cmd", "zerg", "family_cocoon_lifecycle.go"),
		filepath.Join("..", "..", "internal", "api", "chat_default_model.go"),
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("读不到 %s（静态守卫必须跑在真源上，✗ 跳过）：%v", f, err)
		}
		for i, line := range strings.Split(string(raw), "\n") {
			code := strings.TrimSpace(line)
			if strings.HasPrefix(code, "//") || strings.HasPrefix(code, "/*") || strings.HasPrefix(code, "*") {
				continue
			}
			for _, re := range pats {
				if re.MatchString(code) {
					t.Fatalf("%s:%d 出现了静态表读点（%s）：%s\n模型名/端点只许经 cocoon.ResolveAI 取"+
						"（并经明告降级）；直接读常量等于把「换模型只改配置」这条路重新堵死", f, i+1, re.String(), code)
				}
			}
		}
	}
}
