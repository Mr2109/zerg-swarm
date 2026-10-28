// check_affected_map_test.go —— `check_affected_map.go` 的**成对负控**单测
// （M2 · 承接 GAP-20261001-13 · 入口 `checkAffectedMapGateMain`）。
//
// 口径：✗ 禁恒绿 —— 每格都断言**判据面**（rc ＋ 关键正文行），不是只断言「跑起来了」。
// 成对：正控（声明齐 ⇒ rc=0）与负控（悬空声明 / 空表 `[]` / `null` / 缺 `files` 键 / 缺件 ⇒ rc=1）成对，
// 空值三形态（`[]` · `null` · 缺键）**逐形态**各一格。
// 有牙实证（仓外副本哑化 ⇒ 本件用例 FAIL）见交付回执：把 `afmCheckMap` 的
// `if len(class2) > 0 { rc = 1 }` 掐成 `rc = 0` ⇒ 「负控:悬空声明」当场 FAIL（带行号）。
package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// afmFix —— 造一棵**仓外夹具树**（自带 scripts/gates 三件 + 一件脚本候选）。
func afmFix(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	g := filepath.Join(root, "scripts", "gates")
	if err := os.MkdirAll(g, 0o755); err != nil {
		t.Fatal(err)
	}
	sc := "scripts/gates/" + "check-gate-coverage.py"
	step := "DEFAULT_SCOPES=(\"go\")\n" +
		"add_step go \"core: build\" rc \"${REPO_ROOT}/core\" \"go build ./...\"\n" +
		"add_step docs \"门① 覆盖面\" tri \"${REPO_ROOT}\" \"python3 " + sc + "\"\n"
	if err := os.WriteFile(filepath.Join(g, "precommit-gates.sh"), []byte(step), 0o644); err != nil {
		t.Fatal(err)
	}
	cov := `{"scan":{"script_globs":["scripts/gates/*.py"]},` +
		`"exclude":{"path_components":[".git"],"prefixes":[]},` +
		`"whitelist":{"scripts":[{"path":"` + sc + `"}]}}`
	if err := os.WriteFile(filepath.Join(g, "gate-coverage.config.json"), []byte(cov), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(g, "newcmd-paths-baseline.json"), []byte(`{"count":3}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "core"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "core", "a.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 声明表里那条 literal 必须在盘上（否则正控自己会变成「悬空声明 ⇒ rc=1」）。
	if err := os.WriteFile(filepath.Join(root, sc), []byte("print(1)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func afmRun(t *testing.T, argv ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	rc := checkAffectedMapGateMain(&out, &errb, argv)
	return rc, out.String(), errb.String()
}

// substrAfter —— 取子串 needle 之后的剩余正文（解析打印行用；找不到 ⇒ 空串）。
func substrAfter(s, needle string) string {
	i := strings.Index(s, needle)
	if i < 0 {
		return ""
	}
	return s[i+len(needle):]
}

// afmWriteMap —— 往夹具落一张声明表，返回其路径。
func afmWriteMap(t *testing.T, root, body string) string {
	t.Helper()
	p := filepath.Join(root, "map-crafted.json")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// afmEmitTable —— 落一张「`--emit` 会写出的表」（**④′ 的诚实夹具基线**）。
//
// 口径（A-3）：④′ 比的正是「现算表 ⟷ 盘上表」，所以正控/负控的夹具**必须是 emit 产物**
// （或从它改一处）—— 手搓「schema＋files＋faces」三键表天然不是 emit 产物（缺
// `undeclared`/`dropped_ghosts`/注记）⇒ ④′ 判红是对的，红的是夹具不诚实（同 ④ 落地时的口径）。
func afmEmitTable(t *testing.T, root, name string, edit func(afmJV) afmJV) string {
	t.Helper()
	live, ok := afmBuildMap(root)
	if !ok {
		t.Fatal("afmBuildMap 在夹具上取不到 ⇒ emit 产物造不出（④/④′ 的取数面坏了）")
	}
	m := live
	if edit != nil {
		m = edit(live)
	}
	p := filepath.Join(root, name)
	if err := os.WriteFile(p, []byte(afmEmitText(m)), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// afmSetFileField —— 把 `files` 里 pattern 命中那条的 `field` 改成 val（④′ 正控的改刀）。
func afmSetFileField(m afmJV, pat, field, val string) afmJV {
	fv, okf := m.get(afmK("files"))
	if !okf || fv.kind != 'a' {
		return m
	}
	arr := make([]afmJV, len(fv.arr))
	copy(arr, fv.arr)
	for i, e := range arr {
		pv, okp := e.get(afmK("pattern"))
		if !okp || pv.pyStr() != pat {
			continue
		}
		pairs := make([]afmKP, 0, len(e.obj))
		for _, p := range e.obj {
			if p.k == field {
				pairs = append(pairs, afmKP{field, afmStr(val)})
				continue
			}
			pairs = append(pairs, p)
		}
		arr[i] = afmJV{kind: 'o', obj: pairs}
	}
	out := make([]afmKP, 0, len(m.obj))
	for _, p := range m.obj {
		if p.k == afmK("files") {
			out = append(out, afmKP{p.k, afmJV{kind: 'a', arr: arr}})
			continue
		}
		out = append(out, p)
	}
	return afmJV{kind: 'o', obj: out}
}

// afmFirstFilePattern —— 现算表首条 `files[].pattern`（④′ 正控点名的那个 pattern）。
func afmFirstFilePattern(t *testing.T, root string) string {
	t.Helper()
	live, ok := afmBuildMap(root)
	if !ok {
		t.Fatal("afmBuildMap 在夹具上取不到")
	}
	fv, okf := live.get(afmK("files"))
	if !okf || fv.kind != 'a' || len(fv.arr) == 0 {
		t.Fatal("现算表没有 files 条目 ⇒ ④′ 正控无从落脚")
	}
	pv, okp := fv.arr[0].get(afmK("pattern"))
	if !okp {
		t.Fatal("现算表首条缺 pattern")
	}
	return pv.pyStr()
}

// afmWithFreshFP —— 给手写声明表正文补上**现算真指纹**（④ 指纹格落地的夹具随动）。
//
// 口径：本用例要测的仍是它自己那份 `files`/`faces`（正文一字不改），只补「这张表是这份
// 输入的产物」那一项（`afmBuildMap` 现读算出的 `input_fingerprint`）—— ④ 落地后不补
// 真指纹，rc=0 的正控会被 rc=1（缺读数）争走，而那不是判据太严，是**夹具不诚实**。
// ★ 现在它**只用于非 rc=0 的格**（① ② ③ 的负控：期望 1/3）：这些表的正文本来就要"错"，
//
//	④′ 判红也正确（它排在 1/3 之后 ⇒ 不改这些格的 rc）。
func afmWithFreshFP(t *testing.T, root, body string) string {
	t.Helper()
	mp, err := afmLoadBytes([]byte(body))
	if err != nil {
		t.Fatalf("夹具正文不是合法 JSON：%v", err)
	}
	live, ok := afmBuildMap(root)
	if !ok {
		t.Fatal("afmBuildMap 在夹具上取不到 ⇒ 真指纹注入失败（④ 的取数面坏了）")
	}
	fp, okf := live.get(afmK("input_fingerprint"))
	if !okf || fp.pyStr() == "" {
		t.Fatal("afmBuildMap 产物缺 input_fingerprint")
	}
	mp.obj = append([]afmKP{{afmK("input_fingerprint"), afmStr(fp.pyStr())}}, mp.obj...)
	return afmWriteMap(t, root, afmDump(mp, 0, false, 0))
}

func TestCheckAffectedMapGatePort(t *testing.T) {
	root := afmFix(t)
	diskOK := `[{"pattern":"core/**","kind":"prefix"},` +
		`{"pattern":"scripts/gates/check-gate-coverage.py","kind":"literal"}]`
	// ★ 步面格（③）夹具：`faces` 命名步必须 ⟷ 夹具步骤表（afmFix 的 2 步）。
	facesOK := `{"core":["core: build"],"repo":["门① 覆盖面"]}`

	t.Run("正控:emit 落件 rc=0 且出 schema", func(t *testing.T) {
		outMap := filepath.Join(root, "emitted.json")
		rc, so, se := afmRun(t, "--emit", "--root", root, "--out", outMap)
		if rc != 0 {
			t.Fatalf("emit rc=%d 期望 0（stderr=%q）", rc, se)
		}
		if !strings.Contains(so, "已生成声明表：") {
			t.Fatalf("emit 未打印生成行：%q", so)
		}
		b, err := os.ReadFile(outMap)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), `"schema"`) {
			t.Fatalf("emit 落件缺 schema 键")
		}
	})

	t.Run("正控:声明齐 rc=0 且 both 计数在场", func(t *testing.T) {
		// ★ ④′（A-3）后本控改用 **emit 产物**：手搓三键表不是 emit 产物 ⇒ ④′ 必红（那是夹具不诚实）。
		mp := afmEmitTable(t, root, "m-declared.json", nil)
		rc, so, _ := afmRun(t, "--check", "--root", root, "--map", mp)
		if rc != 0 {
			t.Fatalf("rc=%d 期望 0（%q）", rc, so)
		}
		// both 计数：`both=` 必须等于声明条目数（emit 产物里每条 literal 都在盘上 · prefix 不计）。
		n, m := 0, 0
		if _, err := fmt.Sscanf(substrAfter(so, "声明条目 "), "%d（both=%d）", &n, &m); err != nil {
			t.Fatalf("both 计数行解析不出（%v）：%q", err, so)
		}
		if n == 0 || n != m {
			t.Fatalf("both 计数不对：声明 %d / both %d（emit 产物应逐条命中）", n, m)
		}
		if !strings.Contains(so, "④′ 全文") || !strings.Contains(so, "：绿") {
			t.Fatalf("④′ 未判绿（emit 产物应逐字段相等）：%q", so)
		}
	})

	t.Run("负控:悬空声明 rc=1 且点名叫出", func(t *testing.T) {
		mp := afmWriteMap(t, root, `{"files":[{"pattern":"core/**","kind":"prefix"},`+
			`{"pattern":"scripts/gates/ghost.py","kind":"literal"}],"faces":`+facesOK+`}`)
		rc, so, _ := afmRun(t, "--check", "--root", root, "--map", mp)
		if rc != 1 {
			t.Fatalf("rc=%d 期望 1", rc)
		}
		if !strings.Contains(so, "表里有件盘上无（悬空声明 ⇒ 红）：1 条") {
			t.Fatalf("未点名悬空声明：%q", so)
		}
	})

	t.Run("负控:空表 [] rc=1", func(t *testing.T) {
		mp := afmWriteMap(t, root, `{"schema":"affected-map/1","files":[]}`)
		rc, so, _ := afmRun(t, "--check", "--root", root, "--map", mp)
		if rc != 1 {
			t.Fatalf("rc=%d 期望 1", rc)
		}
		if !strings.Contains(so, "无鉴别力") {
			t.Fatalf("未走「空表无鉴别力」档：%q", so)
		}
	})

	t.Run("负控:files 为 null rc=1", func(t *testing.T) {
		mp := afmWriteMap(t, root, `{"schema":"affected-map/1","files":null}`)
		rc, so, _ := afmRun(t, "--check", "--root", root, "--map", mp)
		if rc != 1 {
			t.Fatalf("rc=%d 期望 1", rc)
		}
		if !strings.Contains(so, "无鉴别力") {
			t.Fatalf("null 未与 [] 同档：%q", so)
		}
	})

	t.Run("负控:缺 files 键 rc=1", func(t *testing.T) {
		mp := afmWriteMap(t, root, `{"schema":"affected-map/1"}`)
		rc, so, _ := afmRun(t, "--check", "--root", root, "--map", mp)
		if rc != 1 {
			t.Fatalf("rc=%d 期望 1", rc)
		}
		if !strings.Contains(so, "缺 `files`") {
			t.Fatalf("缺键未走坏件档：%q", so)
		}
	})

	t.Run("负控:声明表缺件 rc=1", func(t *testing.T) {
		rc, so, _ := afmRun(t, "--check", "--root", root, "--map", filepath.Join(root, "no-such.json"))
		if rc != 1 {
			t.Fatalf("rc=%d 期望 1", rc)
		}
		if !strings.Contains(so, "声明表不在") {
			t.Fatalf("缺件未点名：%q", so)
		}
	})

	t.Run("负控:未声明件不是红 rc=0", func(t *testing.T) {
		// emit 产物 ＋ 盘上多一件没声明的件（夹具里本就有 emitted.json 等未声明件）⇒ ① 计数 >0、rc 仍 0。
		mp := afmEmitTable(t, root, "m-undeclared.json", nil)
		rc, so, _ := afmRun(t, "--check", "--root", root, "--map", mp)
		if rc != 0 {
			t.Fatalf("rc=%d 期望 0（未声明是常态）（%q）", rc, so)
		}
		if !strings.Contains(so, "盘上有件但表里没声") {
			t.Fatalf("未列未声明面：%q", so)
		}
		if strings.Contains(so, "但表里没声（未声明 ⇒ 默认每轮都跑）：0 条") {
			t.Fatalf("① 计数为 0 ⇒ 本控没造出「未声明件」场景（控空转）：%q", so)
		}
	})

	t.Run("负控:无参 rc=2 用法档", func(t *testing.T) {
		rc, so, se := afmRun(t)
		if rc != 2 {
			t.Fatalf("rc=%d 期望 2", rc)
		}
		if so != "" || !strings.Contains(se, "用法：check-affected-map.py") {
			t.Fatalf("用法档错面：stdout=%q stderr=%q", so, se)
		}
	})

	t.Run("负控:未知旗标 rc=2", func(t *testing.T) {
		rc, _, se := afmRun(t, "--nope")
		if rc != 2 {
			t.Fatalf("rc=%d 期望 2", rc)
		}
		if !strings.Contains(se, "unrecognized arguments: --nope") {
			t.Fatalf("未报未知旗标：%q", se)
		}
	})

	t.Run("正控:步面齐 rc=0 且 ③ 绿", func(t *testing.T) {
		// ★ ④′ 后改用 emit 产物（手搓表不是现读产物 ⇒ ④′ 红 · 与 ③ 无关）。
		mp := afmEmitTable(t, root, "m-faces-ok.json", nil)
		rc, so, _ := afmRun(t, "--check", "--root", root, "--map", mp)
		if rc != 0 {
			t.Fatalf("rc=%d 期望 0（%q）", rc, so)
		}
		if !strings.Contains(so, "③ 步面") || !strings.Contains(so, "：绿 · ") {
			t.Fatalf("③ 步面未判绿：%q", so)
		}
	})

	t.Run("负控:步面漂移 D≠N rc=3（≠悬空声明的 1）", func(t *testing.T) {
		mp := afmWithFreshFP(t, root, `{"files":`+diskOK+`,"faces":{"core":["core: build"]}}`)
		rc, so, _ := afmRun(t, "--check", "--root", root, "--map", mp)
		if rc != 3 {
			t.Fatalf("rc=%d 期望 3（步面漂移）", rc)
		}
		if !strings.Contains(so, "静默漏选") {
			t.Fatalf("未点名步面漂移：%q", so)
		}
	})

	t.Run("负控:步面集合不等 rc=3", func(t *testing.T) {
		mp := afmWithFreshFP(t, root, `{"files":`+diskOK+`,"faces":{"core":["core: build"],"repo":["zzz"]}}`)
		rc, so, _ := afmRun(t, "--check", "--root", root, "--map", mp)
		if rc != 3 {
			t.Fatalf("rc=%d 期望 3（集合不等）", rc)
		}
		if !strings.Contains(so, "命名集合 ≠ 表集合") {
			t.Fatalf("未点名集合不等：%q", so)
		}
	})

	// ★ ④ 指纹格（A-2 · 门84 第四格）：正控「手改盘上一行 ⇒ rc=4 且点名行号」／
	//   负控「`--emit` 出来的表 ⇒ rc=0 且 ④ 绿」。两格都真起入口（不是纯函数自证）。
	t.Run("正控:④ 手改指纹 rc=4 且点名盘上行号", func(t *testing.T) {
		mp := afmWithFreshFP(t, root, `{"files":`+diskOK+`,"faces":`+facesOK+`}`)
		b, err := os.ReadFile(mp)
		if err != nil {
			t.Fatal(err)
		}
		txt := string(b)
		kq := afmEncStr(afmK("input_fingerprint"))
		i := strings.Index(txt, kq)
		if i < 0 {
			t.Fatalf("夹具里找不到指纹键（%q）：%q", kq, txt)
		}
		j := i + len(kq)
		for j < len(txt) && txt[j] != '"' { // 跳过 `: ` 到值的开引号
			j++
		}
		j++
		if j >= len(txt) {
			t.Fatalf("夹具里指纹值取不到：%q", txt)
		}
		c := byte('e')
		if txt[j] == 'e' {
			c = 'f'
		}
		tampered := txt[:j] + string(c) + txt[j+1:]
		if err := os.WriteFile(mp, []byte(tampered), 0o644); err != nil {
			t.Fatal(err)
		}
		rc, so, _ := afmRun(t, "--check", "--root", root, "--map", mp)
		if rc != 4 {
			t.Fatalf("手改指纹 rc=%d 期望 4（指纹过期）（%q）", rc, so)
		}
		if !strings.Contains(so, "④ 指纹") || !strings.Contains(so, "：红") {
			t.Fatalf("④ 未判红：%q", so)
		}
		ln := afmLineOfKey([]byte(tampered), afmK("input_fingerprint"))
		want := fmt.Sprintf("%s:%d %s", filepath.Base(mp), ln, afmEncStr(afmK("input_fingerprint")))
		if ln <= 0 || !strings.Contains(so, want) {
			t.Fatalf("未点名盘上行号（缺 %q）：%q", want, so)
		}
	})

	t.Run("负控:④ emit 出来的表必绿", func(t *testing.T) {
		outMap := filepath.Join(root, "emitted-fp.json")
		if rc, _, se := afmRun(t, "--emit", "--root", root, "--out", outMap); rc != 0 {
			t.Fatalf("emit rc=%d 期望 0（stderr=%q）", rc, se)
		}
		rc, so, _ := afmRun(t, "--check", "--root", root, "--map", outMap)
		if rc != 0 {
			t.Fatalf("emit 后 --check rc=%d 期望 0（%q）", rc, so)
		}
		if !strings.Contains(so, "④ 指纹") || !strings.Contains(so, "：绿") {
			t.Fatalf("④ 未判绿：%q", so)
		}
	})

	// ★ ④′ 全文对拍（A-3 · 门84 第五格）：四控 —— ① 改一条 evidence 必红且点名（路径＋盘上行号）；
	//   ② 只改顺序必绿（证明是语义比，✗ 文本 diff）；③ `--emit` 后必绿；④ 只改 source_head 必绿（自指豁免）。
	t.Run("正控:④′ 改一条 evidence rc=4 且点名路径与盘上行号", func(t *testing.T) {
		pat := afmFirstFilePattern(t, root)
		const tag = "（篡改：④′ 端到端正控）"
		mp := afmEmitTable(t, root, "m-fulltext-ev.json", func(m afmJV) afmJV {
			ev, _ := func() (afmJV, bool) {
				fv, _ := m.get(afmK("files"))
				for _, e := range fv.arr {
					pv, okp := e.get(afmK("pattern"))
					if okp && pv.pyStr() == pat {
						return e.get(afmK("evidence"))
					}
				}
				return afmJV{}, false
			}()
			return afmSetFileField(m, pat, afmK("evidence"), ev.pyStr()+tag)
		})
		rc, so, _ := afmRun(t, "--check", "--root", root, "--map", mp)
		if rc != 4 {
			t.Fatalf("改 evidence 后 rc=%d 期望 4（表不是现读输入的产物）（%q）", rc, so)
		}
		if !strings.Contains(so, "④′ 全文") || !strings.Contains(so, "：红") {
			t.Fatalf("④′ 未判红：%q", so)
		}
		if want := "files[" + pat + "]." + afmK("evidence"); !strings.Contains(so, want) {
			t.Fatalf("未点名差异路径（缺 %q）：%q", want, so)
		}
		// ④ 必须仍绿：evidence 不在指纹入键里 ⇒ 本控证到的是「④ 看不见、④′ 看得见」。
		fpLine := substrAfter(so, "④ 指纹（")
		if i := strings.IndexByte(fpLine, '\n'); i >= 0 {
			fpLine = fpLine[:i]
		}
		if fpLine == "" || !strings.Contains(fpLine, "：绿") {
			t.Fatalf("④ 应仍绿（evidence 不在指纹入键）：%q", so)
		}
		// 盘上行号：独立锚（扫 raw 找被篡改的串所在行）。
		raw, err := os.ReadFile(mp)
		if err != nil {
			t.Fatal(err)
		}
		wantLn := 0
		for i, ln := range strings.Split(string(raw), "\n") {
			if strings.Contains(ln, tag) {
				wantLn = i + 1
				break
			}
		}
		if wantLn <= 0 {
			t.Fatal("夹具里定位不到被篡改的 evidence 行")
		}
		if want := fmt.Sprintf("%s:%d", filepath.Base(mp), wantLn); !strings.Contains(so, want) {
			t.Fatalf("未点名盘上行号（缺 %q）：%q", want, so)
		}
	})

	t.Run("负控:④′ 只改顺序 rc=0（语义比 ≠ 文本 diff）", func(t *testing.T) {
		mp := afmEmitTable(t, root, "m-fulltext-order.json", func(m afmJV) afmJV {
			fv, _ := m.get(afmK("files"))
			arr := make([]afmJV, 0, len(fv.arr))
			for i := len(fv.arr) - 1; i >= 0; i-- {
				arr = append(arr, fv.arr[i])
			}
			out := make([]afmKP, 0, len(m.obj))
			for _, p := range m.obj {
				if p.k == afmK("files") {
					out = append(out, afmKP{p.k, afmJV{kind: 'a', arr: arr}})
					continue
				}
				out = append(out, p)
			}
			return afmJV{kind: 'o', obj: out}
		})
		// 前置：夹具字节必须与 emit 不同（否则「只改顺序」没造出来 ⇒ 控空转）。
		raw, err := os.ReadFile(mp)
		if err != nil {
			t.Fatal(err)
		}
		live, _ := afmBuildMap(root)
		if string(raw) == afmEmitText(live) {
			t.Fatal("夹具与 emit 字节逐字相同 ⇒ 本控空转（必须造出顺序差）")
		}
		rc, so, _ := afmRun(t, "--check", "--root", root, "--map", mp)
		if rc != 0 {
			t.Fatalf("只改顺序 rc=%d 期望 0（%q）", rc, so)
		}
		if !strings.Contains(so, "④′ 全文") || !strings.Contains(so, "：绿") {
			t.Fatalf("④′ 未判绿（顺序不算差异）：%q", so)
		}
		if !strings.Contains(so, "字节不同（仅排版/顺序/自指字段") {
			t.Fatalf("字节附注未照实报「不同但语义等价」：%q", so)
		}
	})

	t.Run("负控:④′ 只改 source_head rc=0（自指豁免）", func(t *testing.T) {
		live, ok := afmBuildMap(root)
		if !ok {
			t.Fatal("afmBuildMap 取不到")
		}
		m := live
		out := make([]afmKP, 0, len(m.obj))
		for _, p := range m.obj {
			if p.k == afmK("source_head") {
				out = append(out, afmKP{p.k, afmStr("0000000000000000")})
				continue
			}
			out = append(out, p)
		}
		m = afmJV{kind: 'o', obj: out}
		mp := filepath.Join(root, "m-fulltext-head.json")
		if err := os.WriteFile(mp, []byte(afmEmitText(m)), 0o644); err != nil {
			t.Fatal(err)
		}
		rc, so, _ := afmRun(t, "--check", "--root", root, "--map", mp)
		if rc != 0 {
			t.Fatalf("只改 source_head rc=%d 期望 0（自指豁免）（%q）", rc, so)
		}
		if !strings.Contains(so, "④′ 全文") || !strings.Contains(so, "：绿") {
			t.Fatalf("④′ 未判绿（source_head 应豁免）：%q", so)
		}
	})

	t.Run("--self-test rc=0 十控全过", func(t *testing.T) {
		rc, so, _ := afmRun(t, "--self-test")
		if rc != 0 {
			t.Fatalf("self-test rc=%d 期望 0：%q", rc, so)
		}
		if !strings.Contains(so, "自检通过：10 控") {
			t.Fatalf("自检文案不对：%q", so)
		}
		if !strings.Contains(so, "自检通过：5 控（④′ 全文对拍") {
			t.Fatalf("④′ 自检控未挂牌（缺「5 控（④′ 全文对拍」）：%q", so)
		}
	})

	t.Run("-h rc=0 帮助正文在场", func(t *testing.T) {
		rc, so, _ := afmRun(t, "-h")
		if rc != 0 {
			t.Fatalf("rc=%d 期望 0", rc)
		}
		if !strings.Contains(so, "usage: check-affected-map.py") || !strings.Contains(so, "--self-test") {
			t.Fatalf("帮助正文不全：%q", so)
		}
	})
}
