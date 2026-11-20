package api

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// TestIdeaSinkParse —— 建议-02 判据①：正文里的「建议N：」要能抽出来（去重、去「无」、认全角冒号）。
func TestIdeaSinkParse(t *testing.T) {
	content := "结论文本\n建议1：先补 tree ls\n建议2: 转换率口径要改\n建议3：先补 tree ls\n建议4：无\n"
	got := ideaSinkParse(content)
	if len(got) != 2 {
		t.Fatalf("应抽 2 条（去重 + 去「无」），实得 %d：%v", len(got), got)
	}
	if got[0] != "先补 tree ls" || got[1] != "转换率口径要改" {
		t.Fatalf("抽取内容不对：%v", got)
	}
}

// TestIdeaSinkFromTaskPath —— 建议-02 判据②：任务路收口落池（同 fp 幂等），
// 这是壳侧采集覆盖不到的那条路（任务执行体没有 CLI 壳）。
func TestIdeaSinkFromTaskPath(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)

	cands := []ideaCand{
		{want: "把 x 修掉", origin: "task-1#11"},
		{want: "把 y 补上", origin: "task-1#12"},
	}
	added, touched := ideaSinkWrite(cands, "task-1")
	if added != 2 || touched != 0 {
		t.Fatalf("首次应新增 2 条，实得 added=%d touched=%d", added, touched)
	}

	// 再写同样的两条 ⇒ 只 seen+1，不新增行
	added2, touched2 := ideaSinkWrite(cands, "task-1")
	if added2 != 0 || touched2 != 2 {
		t.Fatalf("重复写应只更新已有 2 条，实得 added=%d touched=%d", added2, touched2)
	}

	b, err := os.ReadFile(ideaSinkPoolPath())
	if err != nil {
		t.Fatalf("池件没写出来：%v", err)
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("池里应恰好 2 行，实得 %d", len(lines))
	}
	var row map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &row); err != nil {
		t.Fatalf("池行不是 JSON：%v", err)
	}
	if row["source"] != "egg" {
		t.Fatalf("source 应落在闭集内（egg），实得 %v", row["source"])
	}
	if row["status"] != "pending" {
		t.Fatalf("新行 status 应为 pending，实得 %v", row["status"])
	}
	if s, _ := row["seen"].(float64); s != 2 {
		t.Fatalf("重复写后 seen 应为 2，实得 %v", row["seen"])
	}
	if o, _ := row["origin"].(string); o != "task-1#11" {
		t.Fatalf("origin 应保留首次来源，实得 %v", o)
	}
}
