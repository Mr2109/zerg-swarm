package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ── 死码三档标记的判据用例 ─────────────────────────────────────────────────
//
// 每条判据都要有**反控**（构造坏输入 ⇒ 必须红），再加一条成对的正控（改对 ⇒ 回绿），
// 否则「恒红」和「恒绿」都看不出来。四条：
//
//	① 空理由必红（empty-reason）
//	② 幽灵符号必红（ghost-symbol）
//	③ 公开面死码必红（public-face · 四条腿逐条）
//	④ A 级未标必红（unmarked-a · 防「标了别的、放过 A」）

func atmWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("建目录 %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("写件 %s: %v", path, err)
	}
}

// atmFixture — 合成仓：三条公开面腿各有一枚可撞的符号，外加两枚干净的退役候选。
func atmFixture(t *testing.T) (root, marksPath, levelPath string) {
	t.Helper()
	root = t.TempDir()

	atmWrite(t, filepath.Join(root, "core/demo/dead.go"), `package demo

func deadThing() {}

func retireMe() {}

func ExportedThing() {}

func wiredThing() {}

func contractThing() {}
`)
	atmWrite(t, filepath.Join(root, "core/demo/public.go"), `package demo

func hiddenButPublicFile() {}
`)
	atmWrite(t, filepath.Join(root, "core/cmd/zerg/cmdtable_demo.go"), `package main

var _ = wiredThing
`)
	atmWrite(t, filepath.Join(root, "core/internal/contract/export.schema.json"), `{"exported":["contractThing"]}
`)
	atmWrite(t, filepath.Join(root, "scripts/公开标记.tsv"),
		"文件\tpublic\t理由\ncore/demo/public.go\tyes\t合成夹具：本件判公开面\n")

	levelPath = filepath.Join(root, "dead-level.json")
	atmWrite(t, levelPath, `{"schema":"zerg/atlas-dead-level/v1","stats":{"A":1},"items":[
	  {"key":"demo|deadThing","name":"deadThing","file":"core/demo/dead.go","line":3,"level":"A"}
	]}`)

	marksPath = filepath.Join(root, "marks.json")
	return root, marksPath, levelPath
}

func atmDoc(t *testing.T, marksPath string, marks []atlasDeadMark) {
	t.Helper()
	raw, err := json.MarshalIndent(atlasDeadMarksDoc{
		Schema: atlasDeadMarksSchema,
		Marks:  marks,
	}, "", "  ")
	if err != nil {
		t.Fatalf("序列化标记件: %v", err)
	}
	atmWrite(t, marksPath, string(raw))
}

func atmCodes(rep atlasDeadMarksReport) []string {
	var out []string
	for _, p := range rep.Problems {
		out = append(out, p.Code)
	}
	return out
}

func atmWantCode(t *testing.T, rep atlasDeadMarksReport, code string) {
	t.Helper()
	for _, p := range rep.Problems {
		if p.Code == code {
			return
		}
	}
	t.Fatalf("缺判红格 %q；实际 problems=%v", code, atmCodes(rep))
}

// 正控：三档齐 + A 已标 ⇒ 全绿（证明判据不是恒红）。
func TestAtlasDeadMarksGreenControl(t *testing.T) {
	root, marksPath, levelPath := atmFixture(t)
	atmDoc(t, marksPath, []atlasDeadMark{
		{File: "core/demo/dead.go", Symbol: "deadThing", Tier: atlasDeadTierKeep, Reason: "夹具：A 级也必须留的人工判定"},
		{File: "core/demo/dead.go", Symbol: "retireMe", Tier: atlasDeadTierRetire, Reason: "零引用非导出非公开面"},
		{File: "core/demo/dead.go", Symbol: "wiredThing", Tier: atlasDeadTierUnknown, Reason: "命令表里有同名，判不了"},
	})
	rep, code, err := atlasDeadMarksValidate(root, marksPath, levelPath)
	if err != nil {
		t.Fatalf("正控取数失败: %v", err)
	}
	if code != 0 || len(rep.Problems) != 0 {
		t.Fatalf("正控应 rc=0，实得 rc=%d problems=%v", code, atmCodes(rep))
	}
	if rep.Keep != 1 || rep.Retire != 1 || rep.Unknown != 1 || rep.Total != 3 {
		t.Fatalf("分档读数不对: %+v", rep)
	}
}

// 反控①：理由为空/纯空白 ⇒ 必红（三档一视同仁）。
func TestAtlasDeadMarksEmptyReasonRed(t *testing.T) {
	root, marksPath, levelPath := atmFixture(t)
	atmDoc(t, marksPath, []atlasDeadMark{
		{File: "core/demo/dead.go", Symbol: "deadThing", Tier: atlasDeadTierKeep, Reason: "   "},
	})
	rep, code, err := atlasDeadMarksValidate(root, marksPath, levelPath)
	if err != nil {
		t.Fatalf("取数失败: %v", err)
	}
	if code != 1 {
		t.Fatalf("空理由应 rc=1，实得 %d", code)
	}
	atmWantCode(t, rep, "empty-reason")
}

// 反控②：幽灵符号（件里没有这个声明 / 件不在盘）⇒ 必红。
func TestAtlasDeadMarksGhostSymbolRed(t *testing.T) {
	root, marksPath, levelPath := atmFixture(t)
	atmDoc(t, marksPath, []atlasDeadMark{
		{File: "core/demo/dead.go", Symbol: "deadThing", Tier: atlasDeadTierKeep, Reason: "A 级人工判定"},
		{File: "core/demo/dead.go", Symbol: "onlyInAComment", Tier: atlasDeadTierRetire, Reason: "假称零引用"},
	})
	rep, code, err := atlasDeadMarksValidate(root, marksPath, levelPath)
	if err != nil {
		t.Fatalf("取数失败: %v", err)
	}
	if code != 1 {
		t.Fatalf("幽灵符号应 rc=1，实得 %d", code)
	}
	atmWantCode(t, rep, "ghost-symbol")

	// 件不在盘：同一格也要红
	atmDoc(t, marksPath, []atlasDeadMark{
		{File: "core/demo/dead.go", Symbol: "deadThing", Tier: atlasDeadTierKeep, Reason: "A 级人工判定"},
		{File: "core/demo/not_here.go", Symbol: "deadThing", Tier: atlasDeadTierRetire, Reason: "件不在盘"},
	})
	rep2, code2, err := atlasDeadMarksValidate(root, marksPath, levelPath)
	if err != nil {
		t.Fatalf("取数失败: %v", err)
	}
	if code2 != 1 {
		t.Fatalf("缺件应 rc=1，实得 %d", code2)
	}
	atmWantCode(t, rep2, "ghost-symbol")
}

// 反控③：公开面死码 ⇒ 四条腿逐条红；同一符号改判 keep ⇒ 回绿。
func TestAtlasDeadMarksPublicFaceRed(t *testing.T) {
	cases := []struct {
		name   string
		file   string
		symbol string
	}{
		{"导出符号", "core/demo/dead.go", "ExportedThing"},
		{"公开标记表 yes", "core/demo/public.go", "hiddenButPublicFile"},
		{"CLI 命令表登记", "core/demo/dead.go", "wiredThing"},
		{"公开导出契约", "core/demo/dead.go", "contractThing"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root, marksPath, levelPath := atmFixture(t)
			atmDoc(t, marksPath, []atlasDeadMark{
				{File: "core/demo/dead.go", Symbol: "deadThing", Tier: atlasDeadTierKeep, Reason: "A 级人工判定"},
				{File: c.file, Symbol: c.symbol, Tier: atlasDeadTierRetire, Reason: "假称可删"},
			})
			rep, code, err := atlasDeadMarksValidate(root, marksPath, levelPath)
			if err != nil {
				t.Fatalf("取数失败: %v", err)
			}
			if code != 1 {
				t.Fatalf("公开面退役应 rc=1，实得 %d", code)
			}
			atmWantCode(t, rep, "public-face")

			// 成对回绿：同一符号改判 keep（公开面允许保留）⇒ 不再有 public-face
			atmDoc(t, marksPath, []atlasDeadMark{
				{File: "core/demo/dead.go", Symbol: "deadThing", Tier: atlasDeadTierKeep, Reason: "A 级人工判定"},
				{File: c.file, Symbol: c.symbol, Tier: atlasDeadTierKeep, Reason: "公开面 ⇒ 只能留"},
			})
			rep2, code2, err := atlasDeadMarksValidate(root, marksPath, levelPath)
			if err != nil {
				t.Fatalf("取数失败: %v", err)
			}
			for _, p := range rep2.Problems {
				if p.Code == "public-face" {
					t.Fatalf("改判 keep 后仍红: %+v", p)
				}
			}
			if code2 != 0 {
				t.Fatalf("改判 keep 后应 rc=0，实得 %d（problems=%v）", code2, atmCodes(rep2))
			}
		})
	}
}

// 反控④：A 级候选没标 ⇒ 必红（不许让扫描器替人决定）。
func TestAtlasDeadMarksUnmarkedARed(t *testing.T) {
	root, marksPath, levelPath := atmFixture(t)
	atmDoc(t, marksPath, []atlasDeadMark{
		{File: "core/demo/dead.go", Symbol: "retireMe", Tier: atlasDeadTierRetire, Reason: "零引用"},
	})
	rep, code, err := atlasDeadMarksValidate(root, marksPath, levelPath)
	if err != nil {
		t.Fatalf("取数失败: %v", err)
	}
	if code != 1 {
		t.Fatalf("未标 A 应 rc=1，实得 %d", code)
	}
	atmWantCode(t, rep, "unmarked-a")
}

// 声明识别：func/方法/type/var/const 分组块都算；函数体里的同名调用不算声明。
func TestAtlasDeadDeclLine(t *testing.T) {
	src := `package demo

// func ghost() {}  ← 注释里的不算
func topFunc() {}

func (r *recv) method() {}

type aType struct{}

var aVar = 1

const (
	aConst = 1
	bConst = 2
)

func body() {
	aVar = 2
}
`
	cases := []struct {
		sym  string
		want bool
	}{
		{"topFunc", true},
		{"method", true},
		{"aType", true},
		{"aVar", true},
		{"aConst", true},
		{"bConst", true},
		{"ghost", false},
		{"missing", false},
	}
	for _, c := range cases {
		if _, got := atlasDeadDeclLine(src, c.sym); got != c.want {
			t.Errorf("atlasDeadDeclLine(%q)=%v，期望 %v", c.sym, got, c.want)
		}
	}
}

// 真标记件自检：仓内那份 atlas-dead-marks.json 必须逐条站得住（理由非空 · 符号真实 · 退役不踩公开面）。
func TestAtlasDeadMarksRepoFile(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatalf("定位仓根: %v", err)
	}
	marksPath := atlasDeadMarksDefault(root)
	if _, statErr := os.Stat(marksPath); statErr != nil {
		t.Fatalf("仓内标记件不在盘: %s", marksPath)
	}
	rep, code, err := atlasDeadMarksValidate(root, marksPath, "") // 不依赖状态目录：A 覆盖另由 --stage marks 判
	if err != nil {
		t.Fatalf("自检取数失败: %v", err)
	}
	if code != 0 {
		var lines []string
		for _, p := range rep.Problems {
			lines = append(lines, p.Code+" "+p.File+":"+p.Symbol+" — "+p.Msg)
		}
		t.Fatalf("仓内标记件判红：\n%s", strings.Join(lines, "\n"))
	}
	if rep.Total == 0 {
		t.Fatal("仓内标记件是空的 ⇒ 判据没有分母，等于恒绿")
	}
}
