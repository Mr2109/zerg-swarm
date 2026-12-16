// atlas_dead_marks.go —— 死码**人工三档标记**（`zerg atlas dead --stage marks`）。
//
// 为什么有这件（设计取向）：
//
//	自动死码工具只会说「从入口到不了」；删不删是人的判断。本件把判断**落成盘上可审计的标记**，
//	且**只标不删**：标记是决策记录，不是删除指令 —— 删码是另一张单，必须能逐条回查理由。
//
// 三档（闭集 · 别处不许自造档名）：
//
//	dead-keep    —— 看着像死码但必须留（反射 / 接口实现 / 只被测试调用 / 外部 API / 将来要用）
//	                ⇒ **必须带非空理由**：理由就是这条标记的全部价值
//	dead-retire  —— 确定可删（全仓零引用 + 无测试 + 非公开面）⇒ 本版**只标记**，不删
//	dead-unknown —— 判不了（动态调用 / 生成代码 / 同名通用词污染引用计数）⇒ 不假装判过了
//
// 三条判据（每条都有反控用例，见 atlas_dead_marks_test.go）：
//
//	① 空理由必红      —— 任何档位的 reason trim 后为空 ⇒ rc=1
//	② 幽灵符号必红    —— 标记必须指向盘上**真实存在**的顶层声明（func/type/var/const，含方法）⇒ 否则 rc=1
//	③ 公开面死码必红  —— dead-retire 不得落在公开面：导出符号 / 公开标记表 yes / CLI 命令表登记 /
//	                     公开导出契约登记，四条任中 ⇒ rc=1
//
// 另加一条防「标了别的、放过 A」：
//
//	④ A 级候选必须逐条有标记 —— dead-level.json 的每个 A 必须能在标记表里找到同件同名的一条 ⇒ 否则 rc=1
//
// 标记文件：core/internal/contract/atlas-dead-marks.json（json · 与人共读 · 进版本库）。
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	atlasDeadMarksRel    = "core/internal/contract/atlas-dead-marks.json"
	atlasDeadMarksSchema = "zerg/atlas-dead-marks/v1"

	atlasDeadTierKeep    = "dead-keep"
	atlasDeadTierRetire  = "dead-retire"
	atlasDeadTierUnknown = "dead-unknown"
)

// atlasDeadMark —— 一条人工判定。file+symbol 是**盘上坐标**，tier+reason 是判断。
type atlasDeadMark struct {
	File   string `json:"file"`
	Symbol string `json:"symbol"`
	Tier   string `json:"tier"`
	Reason string `json:"reason"`
	Line   int    `json:"line,omitempty"` // 观测行（扫描那一刻的行号 · 只供人找位置，不参与判据）
}

type atlasDeadMarksDoc struct {
	Schema string          `json:"schema"`
	Note   string          `json:"note,omitempty"`
	Marks  []atlasDeadMark `json:"marks"`
}

// atlasMarksProblem —— 判红的一格。code 是闭集（机读），msg 给人看。
type atlasMarksProblem struct {
	Code   string `json:"code"` // empty-reason | bad-tier | ghost-symbol | public-face | duplicate | unmarked-a | bad-schema | bad-path
	File   string `json:"file"`
	Symbol string `json:"symbol"`
	Msg    string `json:"msg"`
}

type atlasDeadMarksReport struct {
	Total    int                 `json:"total"`
	Items    []atlasDeadMark     `json:"items"`
	Keep     int                 `json:"keep"`
	Retire   int                 `json:"retire"`
	Unknown  int                 `json:"unknown"`
	Problems []atlasMarksProblem `json:"problems"`
}

// atlasDeadMarksDefault — 仓内标记件的绝对路径。
func atlasDeadMarksDefault(root string) string {
	return filepath.Join(root, filepath.FromSlash(atlasDeadMarksRel))
}

// atlasDeadRelInside — 把仓相对路径管到仓内（拒绝对路径 / `..` 穿越 / 空串）。
func atlasDeadRelInside(root, rel string) (string, bool) {
	rel = strings.TrimSpace(strings.TrimPrefix(filepath.ToSlash(rel), "./"))
	if rel == "" || filepath.IsAbs(rel) {
		return "", false
	}
	clean := filepath.Clean(filepath.FromSlash(rel))
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.Join(root, clean), true
}

var atlasDeadWordMemo = map[string]*regexp.Regexp{}

// atlasDeadNameIn — 名字按「整词」出现在正文里（前后不能是标识符字符）。
func atlasDeadNameIn(src, name string) bool {
	re, ok := atlasDeadWordMemo[name]
	if !ok {
		re = regexp.MustCompile(`(^|[^A-Za-z0-9_])` + regexp.QuoteMeta(name) + `([^A-Za-z0-9_]|$)`)
		atlasDeadWordMemo[name] = re
	}
	return re.MatchString(src)
}

// atlasDeadDeclLine — 在源码里找 symbol 的**顶层声明**行号；找不到 ⇒ (0,false)。
//
// 认这四种形态（Go 的全部顶层声明）：
//
//	func Name(...)            顶层函数
//	func (r *T) Name(...)     方法
//	type Name ...             类型
//	var/const Name ...        变量/常量（含 `var (` / `const (` 分组块里的裸名字行）
//
// ★ 只认声明、不认引用：幽灵标记（写了个只在注释里出现的名字）必须判红。
func atlasDeadDeclLine(src, symbol string) (int, bool) {
	if symbol == "" {
		return 0, false
	}
	quoted := regexp.QuoteMeta(symbol)
	reFunc := regexp.MustCompile(`^func\s+(?:\([^)]*\)\s*)?` + quoted + `\s*(?:\(|\[)`)
	reType := regexp.MustCompile(`^type\s+` + quoted + `\b`)
	reVar := regexp.MustCompile(`^(?:var|const)\s+` + quoted + `\b`)
	reBare := regexp.MustCompile(`^` + quoted + `\b`)
	block := "" // "var" / "const" / "type" 分组块
	for i, raw := range strings.Split(src, "\n") {
		t := strings.TrimSpace(raw)
		if t == "" || strings.HasPrefix(t, "//") {
			continue
		}
		if block != "" {
			if t == ")" {
				block = ""
				continue
			}
			if reBare.MatchString(t) {
				return i + 1, true
			}
			continue
		}
		switch t {
		case "var (", "const (", "type (":
			block = strings.Fields(t)[0]
			continue
		}
		if reFunc.MatchString(t) || reType.MatchString(t) || reVar.MatchString(t) {
			return i + 1, true
		}
	}
	return 0, false
}

// atlasDeadMarksTableYes — `scripts/公开标记.tsv` 里这件是否判了 public=yes。
func atlasDeadMarksTableYes(root, rel string) bool {
	raw, err := os.ReadFile(filepath.Join(root, "scripts", "公开标记.tsv"))
	if err != nil {
		return false
	}
	for _, ln := range strings.Split(string(raw), "\n") {
		f := strings.Split(ln, "\t")
		if len(f) >= 2 && strings.TrimSpace(f[0]) == rel && strings.TrimSpace(f[1]) == "yes" {
			return true
		}
	}
	return false
}

// atlasDeadPublicFace — 这个符号是不是公开面的一部分；是 ⇒ (true, 哪条腿)。
//
// 四条腿（任一命中即公开面 · 宁可误拦不可放行）：
//
//	① Go 导出标识符（首字母大写）
//	② 所在件在 `scripts/公开标记.tsv` 判 public=yes（发布/公开快照面）
//	③ 名字被 `core/cmd/zerg/cmdtable*.go` 引用（CLI 公开命令面）
//	④ 名字在 `core/internal/contract/export.schema.json` 里（公开导出契约）
func atlasDeadPublicFace(root, rel, symbol string) (bool, string) {
	if r, _ := utf8.DecodeRuneInString(symbol); unicode.IsUpper(r) {
		return true, "Go 导出符号（首字母大写）"
	}
	if atlasDeadMarksTableYes(root, rel) {
		return true, "所在件在 scripts/公开标记.tsv 判 public=yes"
	}
	for _, p := range atlasDeadCmdtableFiles(root) {
		if raw, err := os.ReadFile(p); err == nil && atlasDeadNameIn(string(raw), symbol) {
			return true, "CLI 命令表登记（" + filepath.Base(p) + " 引用）"
		}
	}
	if raw, err := os.ReadFile(filepath.Join(root, "core", "internal", "contract", "export.schema.json")); err == nil {
		if atlasDeadNameIn(string(raw), symbol) {
			return true, "公开导出契约 export.schema.json 登记"
		}
	}
	return false, ""
}

func atlasDeadCmdtableFiles(root string) []string {
	paths, _ := filepath.Glob(filepath.Join(root, "core", "cmd", "zerg", "cmdtable*.go"))
	sort.Strings(paths)
	return paths
}

// atlasDeadMarksValidate — 读标记件 + 逐条验；返回报告与 rc（0 绿 / 1 红）；error = 取数面不可判（rc=2）。
//
// levelPath 为空 / 不存在 ⇒ A 覆盖这一格**判不了**，由调用方按 BLOCKED 处置（✗ 不静默绿）。
func atlasDeadMarksValidate(root, marksPath, levelPath string) (atlasDeadMarksReport, int, error) {
	var rep atlasDeadMarksReport
	raw, err := os.ReadFile(marksPath)
	if err != nil {
		return rep, 2, fmt.Errorf("读不到标记件 %s：%w", marksPath, err)
	}
	var doc atlasDeadMarksDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return rep, 2, fmt.Errorf("标记件解不动（%s）：%w", marksPath, err)
	}
	if doc.Schema != atlasDeadMarksSchema {
		rep.Problems = append(rep.Problems, atlasMarksProblem{
			Code: "bad-schema", Msg: fmt.Sprintf("schema %q ≠ %q", doc.Schema, atlasDeadMarksSchema),
		})
	}

	seen := map[string]bool{}
	for _, m := range doc.Marks {
		m.File = strings.TrimSpace(strings.TrimPrefix(filepath.ToSlash(m.File), "./"))
		m.Symbol = strings.TrimSpace(m.Symbol)
		rep.Total++
		switch m.Tier {
		case atlasDeadTierKeep:
			rep.Keep++
		case atlasDeadTierRetire:
			rep.Retire++
		case atlasDeadTierUnknown:
			rep.Unknown++
		default:
			rep.Problems = append(rep.Problems, atlasMarksProblem{
				Code: "bad-tier", File: m.File, Symbol: m.Symbol,
				Msg: fmt.Sprintf("档位 %q 不在闭集（%s / %s / %s）", m.Tier, atlasDeadTierKeep, atlasDeadTierRetire, atlasDeadTierUnknown),
			})
		}
		key := m.File + "|" + m.Symbol
		if seen[key] {
			rep.Problems = append(rep.Problems, atlasMarksProblem{
				Code: "duplicate", File: m.File, Symbol: m.Symbol, Msg: "同一件同一符号标了两次（后一条覆盖不了前一条 ⇒ 判红）",
			})
		}
		seen[key] = true
		rep.Items = append(rep.Items, m)

		// ① 空理由必红（三档一视同仁：unknown 也要写清「为什么判不了」）
		if strings.TrimSpace(m.Reason) == "" {
			rep.Problems = append(rep.Problems, atlasMarksProblem{
				Code: "empty-reason", File: m.File, Symbol: m.Symbol,
				Msg: "理由为空 —— 标记必须写清「为什么留/为什么可删/为什么判不了」",
			})
		}

		// ② 幽灵符号必红：必须指向盘上真实声明
		abs, ok := atlasDeadRelInside(root, m.File)
		if !ok {
			rep.Problems = append(rep.Problems, atlasMarksProblem{
				Code: "bad-path", File: m.File, Symbol: m.Symbol, Msg: "件路径不在仓内（拒绝对路径 / `..` 穿越）",
			})
			continue
		}
		src, rerr := os.ReadFile(abs)
		if rerr != nil {
			rep.Problems = append(rep.Problems, atlasMarksProblem{
				Code: "ghost-symbol", File: m.File, Symbol: m.Symbol, Msg: "件不在盘上",
			})
			continue
		}
		if _, found := atlasDeadDeclLine(string(src), m.Symbol); !found {
			rep.Problems = append(rep.Problems, atlasMarksProblem{
				Code: "ghost-symbol", File: m.File, Symbol: m.Symbol,
				Msg: "该件里找不到这个顶层声明（幽灵符号）",
			})
		}

		// ③ 公开面死码必红
		if m.Tier == atlasDeadTierRetire {
			if pub, why := atlasDeadPublicFace(root, m.File, m.Symbol); pub {
				rep.Problems = append(rep.Problems, atlasMarksProblem{
					Code: "public-face", File: m.File, Symbol: m.Symbol,
					Msg: "dead-retire 踩到公开面：" + why + " —— 公开面只能 dead-keep / dead-unknown",
				})
			}
		}
	}

	// ④ A 级候选必须逐条有标记
	if levelPath != "" {
		if lraw, lerr := os.ReadFile(levelPath); lerr == nil {
			var lv struct {
				Items []atlasLevelRow `json:"items"`
			}
			if json.Unmarshal(lraw, &lv) == nil {
				for _, it := range lv.Items {
					if it.Level != "A" {
						continue
					}
					k := strings.TrimPrefix(filepath.ToSlash(it.File), "./") + "|" + it.Name
					if !seen[k] {
						rep.Problems = append(rep.Problems, atlasMarksProblem{
							Code: "unmarked-a", File: it.File, Symbol: it.Name,
							Msg: "A 级候选没有人工标记 —— 不许让扫描器替人决定",
						})
					}
				}
			}
		}
	}

	sort.SliceStable(rep.Problems, func(i, j int) bool {
		if rep.Problems[i].Code != rep.Problems[j].Code {
			return rep.Problems[i].Code < rep.Problems[j].Code
		}
		if rep.Problems[i].File != rep.Problems[j].File {
			return rep.Problems[i].File < rep.Problems[j].File
		}
		return rep.Problems[i].Symbol < rep.Problems[j].Symbol
	})
	if len(rep.Problems) > 0 {
		return rep, 1, nil
	}
	return rep, 0, nil
}

// atlasDeadMarksStage — `--stage marks`：只读标记件 + A 分级，逐条验，红就 rc=1。
func atlasDeadMarksStage(root string, inv *invocation, stdout, stderr io.Writer) int {
	marksPath := atlasDeadMarksDefault(root)
	levelPath := filepath.Join(atlasStateDir(), "dead-level.json")
	if _, err := os.Stat(levelPath); err != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：读不到 dead-level.json（%s）⇒ A 覆盖判不了，先跑 `--stage join` / `--stage level`\n", levelPath)
		return 2
	}
	rep, code, err := atlasDeadMarksValidate(root, marksPath, levelPath)
	if err != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：%v\n", err)
		return 2
	}
	byCode := map[string]int{}
	for _, p := range rep.Problems {
		byCode[p.Code]++
	}
	if len(inv.fields) > 0 {
		picked, msg := atlasJSONPick(inv, []string{"schema", "stage", "stats", "items", "problems"})
		if msg != "" {
			fmt.Fprintf(stderr, "zerg atlas dead：%s\n", msg)
			return 2
		}
		payload := map[string]any{
			"schema": "zerg/atlas-dead-marks-report/v1",
			"stage":  "marks",
			"stats": map[string]int{
				"total": rep.Total, "keep": rep.Keep, "retire": rep.Retire, "unknown": rep.Unknown,
				"red": len(rep.Problems), "empty_reason": byCode["empty-reason"],
				"ghost_symbol": byCode["ghost-symbol"], "public_face": byCode["public-face"],
				"unmarked_a": byCode["unmarked-a"],
			},
			"items":    rep.Items,
			"problems": rep.Problems,
		}
		if len(picked) == 0 {
			picked = []string{"schema", "stage", "stats", "items", "problems"}
		}
		if encErr := atlasEmitJSON(stdout, payload, picked); encErr != nil {
			fmt.Fprintf(stderr, "zerg atlas dead：写出失败：%v\n", encErr)
			return 2
		}
		return code
	}
	switch {
	case len(rep.Problems) == 0:
		fmt.Fprintf(stdout, "⇒ 死码人工标记全绿：%d 条（keep %d · retire %d · unknown %d）\n", rep.Total, rep.Keep, rep.Retire, rep.Unknown)
	default:
		fmt.Fprintf(stdout, "⇒ 死码人工标记 %d 处红（标记共 %d 条：keep %d · retire %d · unknown %d）\n", len(rep.Problems), rep.Total, rep.Keep, rep.Retire, rep.Unknown)
	}
	fmt.Fprintf(stdout, "  反控读数：空理由 %d · 幽灵符号 %d · 公开面死码 %d · 未标 A %d\n",
		byCode["empty-reason"], byCode["ghost-symbol"], byCode["public-face"], byCode["unmarked-a"])
	for _, p := range rep.Problems {
		fmt.Fprintf(stdout, "  ✗ [%s] %s:%s —— %s\n", p.Code, p.File, p.Symbol, p.Msg)
	}
	fmt.Fprintf(stdout, "标记件：%s\n", marksPath)
	return code
}
