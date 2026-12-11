package failures

// read_test.go —— 读取面的两态用例（2026-12-07）。
//
// 为什么必须有：`Load` 是账本**唯一读取方**，它要是把坏行当正常、或把「无文件」当错误，
// 排障时就会得出相反结论（「账里没失败」vs「读坏了」）。三个位各钉一件事：
//   ① 正常行必须逐字读出（含 At）；
//   ② 坏行必须**跳过并计数**（✗ 整份账作废）；
//   ③ 文件不存在 ⇒ 空结果 + bad=0 + 无错（"还没失败过"是正常态）。

import (
	"os"
	"path/filepath"
	"testing"
)

func setStateDir(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", d)
	return d
}

func TestLoadReadsFactsAndSkipsBadLines(t *testing.T) {
	d := setStateDir(t)
	body := `{"subject":"sess-1","kind":"undelivered","basis":"loopcore/run.go:100","evidence":"vd.Detail","action":"report","at":"2026-12-07T09:00:00Z"}
{ 这一行是坏的
{"subject":"sess-2","kind":"stream_broken","basis":"gateway/gateway.go:900","at":"2026-12-07T09:01:00Z"}
`
	if err := os.WriteFile(filepath.Join(d, "zerg-failures.jsonl"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	recs, bad, dup, err := Load()
	if err != nil {
		t.Fatalf("正常文件不该报错：%v", err)
	}
	if len(recs) != 2 {
		t.Fatalf("应读出 2 条事实（坏行跳过），实得 %d", len(recs))
	}
	if bad != 1 {
		t.Fatalf("坏行应计 1，实得 %d（不计数 ⇒ 读方会把残缺账当完整账）", bad)
	}
	if dup != 0 {
		t.Fatalf("这三条键各不相同 ⇒ 不该有去重，实得 dup=%d", dup)
	}
	if recs[0].Kind != "undelivered" || recs[0].Subject != "sess-1" || recs[0].At == "" {
		t.Fatalf("第一条字段没逐字读出：%+v", recs[0])
	}
	if recs[1].Kind != "stream_broken" {
		t.Fatalf("第二条 kind 错：%q", recs[1].Kind)
	}
}

// 负控位：文件不存在时必须「空 + 无错」，✗ 返回 os.IsNotExist 让调用方判成故障。
func TestLoadMissingFileIsCleanEmpty(t *testing.T) {
	setStateDir(t) // 空目录
	recs, bad, dup, err := Load()
	if err != nil {
		t.Fatalf("账本还没建就报错 ⇒ 首次运行必红：%v", err)
	}
	if len(recs) != 0 || bad != 0 || dup != 0 {
		t.Fatalf("空账应 0 条 0 坏行 0 去重，实得 %d 条 %d 坏行 %d 去重", len(recs), bad, dup)
	}
}

// 去重位（2026-12-07 · MO 审计发现）：同一条 subject|kind|basis 只留首次，其余计入 dup。
// 没有这一格时，「同一轮重试两次」在列表里长得像两个独立失败（设计稿早写了 dedupe_key，实现漏了）。
func TestLoadCollapsesDuplicateFacts(t *testing.T) {
	d := setStateDir(t)
	body := `{"subject":"sess-9","kind":"undelivered","basis":"api/chat_handlers.go:2229","dedupe_key":"sess-9|undelivered|api/chat_handlers.go:2229"}
{"subject":"sess-9","kind":"undelivered","basis":"api/chat_handlers.go:2229","dedupe_key":"sess-9|undelivered|api/chat_handlers.go:2229"}
{"subject":"sess-9","kind":"stream_broken","basis":"gateway/gateway.go:900"}
`
	if err := os.WriteFile(filepath.Join(d, "zerg-failures.jsonl"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	recs, bad, dup, err := Load()
	if err != nil || bad != 0 {
		t.Fatalf("err=%v bad=%d", err, bad)
	}
	if len(recs) != 2 {
		t.Fatalf("三条里两条同键 ⇒ 应折叠成 2 条，实得 %d", len(recs))
	}
	if dup != 1 {
		t.Fatalf("去重计数应为 1，实得 %d（不计数 ⇒ 读方看不出重复）", dup)
	}
}
