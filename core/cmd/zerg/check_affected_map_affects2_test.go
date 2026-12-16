package main

// affects/2 回归牙（GAP-20261101-10）—— 三件此前无牙的事：
//
//	① 每步带 key/outputs/runtime/env（key 是行身份：同一步在两条 files 条目下不串行）；
//	② 脚本闭包跟**一跳**：步命令执行 all.sh ⇒ all.sh 命令位执行 stage-one.sh 也算受影响
//	   （`HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"` 这类自指目录必须先认，
//	   否则 `bash "${GATES}"` 一条边都收不到 —— 这正是本缺口的实测病根）；
//	③ 二跳**不跟**（负控）：stage-one.sh 里的 stage-two.sh 不在受影响面 —— 闭包只一跳，
//	   多跟一层会把所有门脚本串成一团（受影响面失去鉴别力）。
//
// 另有 ⑤ 格：步对象缺 env/runtime/key ⇒ **明说未声明**，✗ 不读作「该步没有这类输入」。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// afmAffects2Fix —— 步表 1 步（执行 all.sh，带 TMPDIR 前缀）· all.sh → stage-one.sh
// → stage-two.sh（二跳负控用）。两跳件都在盘上，否则「没跟」会被误读成「件不存在」。
func afmAffects2Fix(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	g := filepath.Join(root, "scripts", "gates")
	if err := os.MkdirAll(g, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("scripts/gates/precommit-gates.sh",
		"DEFAULT_SCOPES=(\"gates\")\n"+
			"add_step gates \"门㊹ 门面统一入口\" tri \"${REPO_ROOT}\" \"TMPDIR=/tmp bash scripts/gates/all.sh\"\n"+
			// 第二类源：命令位**没有**执行脚本，靠 gate id 派发到 all-gate.sh（M1 转发壳）。
			// 真仓的 all.sh 就是这条路（门㊹ = `zerg gate check all`）。
			"add_step gates \"门㊹b CLI 派发入口\" tri \"${REPO_ROOT}\" \"zerg gate check all-gate\"\n")
	write("scripts/gates/gate-coverage.config.json",
		`{"scan":{"script_globs":["scripts/gates/*.sh"]},"exclude":{"path_components":[".git"],"prefixes":[]},"whitelist":{"scripts":[]}}`)
	write("scripts/gates/newcmd-paths-baseline.json", `{"count":0}`)
	// 空 inproc 表：闭包推导①先读这张表（缺件 ⇒ 整趟 0 条 closure 边 = 本控空转）。
	// 放空表 ⇒ 走②名录（`scripts/` 下同名唯一）那条路，正好测 CLI 派发面。
	write("core/cmd/zerg/gate_inproc_table.go", "package main\n\nvar gateCheckGoEntry = map[string]func(){\n}\n")
	// all.sh：自指目录惯用式 ⇒ 委派 stage-one.sh（一跳目标）。
	// ★ 中间那道「读环境再赋一次同值」是**真仓同款**（all.sh 的 `GATES` 就这么被赋值两遍：
	//   先 `${HERE}/…`，后 `${ZERG_ALLSH_GATES}`）—— 变量只取最后一值 ⇒ 真件被静态解析
	//   不出来的那次赋值抹掉 ⇒ 一跳边为零。夹具必须带它，否则这条牙在真仓上是空转的。
	write("scripts/gates/all.sh",
		"#!/usr/bin/env bash\n"+
			"HERE=\"$(cd \"$(dirname \"${BASH_SOURCE[0]}\")\" && pwd)\"\n"+
			"STAGE=\"${HERE}/stage-one.sh\"\n"+
			"if [ -n \"${ZERG_ALLSH_STAGE:-}\" ]; then STAGE=\"${ZERG_ALLSH_STAGE}\"; fi\n"+
			"bash \"${STAGE}\" --list\n")
	// stage-one.sh：命令位执行 stage-two.sh —— 二跳目标，**必须不被跟**。
	write("scripts/gates/stage-one.sh", "#!/usr/bin/env bash\nbash scripts/gates/stage-two.sh\n")
	write("scripts/gates/stage-two.sh", "#!/usr/bin/env bash\nexit 0\n")
	// CLI 派发面：all-gate.sh 由 gate id 到达（命令位没有它），它委派 stage-three.sh；
	// stage-three.sh 再执行 stage-four.sh（二跳负控）。
	write("scripts/gates/all-gate.sh",
		"#!/usr/bin/env bash\nHERE=\"$(cd \"$(dirname \"${BASH_SOURCE[0]}\")\" && pwd)\"\nbash \"${HERE}/stage-three.sh\"\n")
	write("scripts/gates/stage-three.sh", "#!/usr/bin/env bash\nbash scripts/gates/stage-four.sh\n")
	write("scripts/gates/stage-four.sh", "#!/usr/bin/env bash\nexit 0\n")
	return root
}

// afmAffects2Steps —— 取 pattern 命中条目的 steps（无条目 ⇒ nil,false）。
func afmAffects2Steps(mp afmJV, pat string) ([]afmJV, bool) {
	fv, okf := mp.get(afmK("files"))
	if !okf || fv.kind != 'a' {
		return nil, false
	}
	for _, e := range fv.arr {
		pv, okp := e.get(afmK("pattern"))
		if !okp || pv.pyStr() != pat {
			continue
		}
		sv, oks := e.get(afmK("steps"))
		if !oks || sv.kind != 'a' {
			return nil, false
		}
		return sv.arr, true
	}
	return nil, false
}

// TestAffectedMapAffects2OneHop — 正控（all.sh ⇒ stage-one.sh 收边）＋ 负控（二跳不跟）。
func TestAffectedMapAffects2OneHop(t *testing.T) {
	root := afmAffects2Fix(t)
	mp, ok := afmBuildMap(root)
	if !ok {
		t.Fatal("afmBuildMap 在夹具上取不到")
	}
	// 正控：stage-one.sh 必须在受影响面，且带的是**执行 all.sh 的那一步**。
	steps, ok := afmAffects2Steps(mp, "scripts/gates/stage-one.sh")
	if !ok {
		t.Fatalf("一跳目标 scripts/gates/stage-one.sh 没有条目（all.sh 一跳之后的脚本又漏了）")
	}
	hit := false
	for _, s := range steps {
		nm, _ := s.get(afmK("step"))
		via, _ := s.get(afmK("via"))
		rule, _ := s.get(afmK("via_rule"))
		if nm.pyStr() != "门㊹ 门面统一入口" {
			t.Fatalf("一跳目标带了不该带的步：%q（只继承执行 all.sh 的那一步）", nm.pyStr())
		}
		if via.pyStr() != "closure_exec" {
			t.Fatalf("一跳边的 via = %q 期望 closure_exec", via.pyStr())
		}
		for _, want := range []string{"closure_exec:1", "scripts/gates/all.sh", "只一跳"} {
			if !strings.Contains(rule.pyStr(), want) {
				t.Fatalf("via_rule 缺 %q：%s", want, rule.pyStr())
			}
		}
		hit = true
	}
	if !hit {
		t.Fatal("一跳目标条目下面一步都没有（收边了却没落到 steps）")
	}
	// 负控：二跳目标 **不许** 出现在任何 steps 里（可声明为未声明件，但不得带这个步）。
	if steps, ok := afmAffects2Steps(mp, "scripts/gates/stage-two.sh"); ok {
		for _, s := range steps {
			nm, _ := s.get(afmK("step"))
			t.Fatalf("二跳被跟了：stage-two.sh 带了步 %q（闭包只许一跳）", nm.pyStr())
		}
	}
	// 第二类源（GAP-20261101-10 · 真仓 all.sh 走的就是这条）：命令位**没有**执行 all-gate.sh，
	// 但有步 `zerg gate check all-gate` ⇒ all-gate.sh 是该步的实现件 ⇒ 它执行的那一层仍要带该步。
	s3, ok3 := afmAffects2Steps(mp, "scripts/gates/stage-three.sh")
	if !ok3 {
		t.Fatal("CLI 派发一跳目标 scripts/gates/stage-three.sh 没有条目（命令位没执行 all-gate.sh 就整段漏了）")
	}
	hit3 := false
	for _, s := range s3 {
		vv, _ := s.get(afmK("via"))
		if stepNameOf(s) != "门㊹b CLI 派发入口" || vv.pyStr() != "closure_exec" {
			t.Fatalf("CLI 派发一跳目标带了不该带的步/via：%q / %q", stepNameOf(s), vv.pyStr())
		}
		if r, _ := s.get(afmK("via_rule")); !strings.Contains(r.pyStr(), "all-gate.sh") {
			t.Fatalf("via_rule 没点到中间的 all-gate.sh：%s", r.pyStr())
		}
		hit3 = true
	}
	if !hit3 {
		t.Fatal("CLI 派发一跳目标条目下面一步都没有")
	}
	if s4, ok4 := afmAffects2Steps(mp, "scripts/gates/stage-four.sh"); ok4 && len(s4) > 0 {
		t.Fatalf("二跳（CLI 派发面）被跟了：stage-four.sh 带了 %d 步", len(s4))
	}
	// _closure_exec 的边集也只要两条（direct 一跳 ＋ CLI 派发一跳）。
	if ce, okc := mp.get(afmK("_closure_exec")); okc {
		if v, okv := ce.get(afmK("count")); okv && v.num != "2" {
			t.Fatalf("_closure_exec.count = %s 期望 2（二跳或注释/数据串多收边）", v.num)
		}
		if es, oks := ce.get(afmK("edges")); oks {
			for _, e := range es.arr {
				if strings.Contains(e.pyStr(), "stage-two.sh") || strings.Contains(e.pyStr(), "stage-four.sh") {
					t.Fatalf("边集含二跳目标：%s", e.pyStr())
				}
			}
		}
	}
}

// TestAffectedMapAffects2SchemaAndKeys — affects/2 的逐格形状：schema / key / 三面在场 / key 唯一且稳定。
func TestAffectedMapAffects2SchemaAndKeys(t *testing.T) {
	root := afmAffects2Fix(t)
	mp, ok := afmBuildMap(root)
	if !ok {
		t.Fatal("afmBuildMap 在夹具上取不到")
	}
	sv, _ := mp.get(afmK("schema"))
	if sv.pyStr() != "affects/2" {
		t.Fatalf("schema = %q 期望 affects/2", sv.pyStr())
	}
	fv, okf := mp.get(afmK("files"))
	if !okf || fv.kind != 'a' || len(fv.arr) == 0 {
		t.Fatal("files 为空 ⇒ 本控空转")
	}
	seen := map[string]string{}
	n := 0
	for _, e := range fv.arr {
		pat, _ := e.get(afmK("pattern"))
		steps, oks := afmAffects2Steps(mp, pat.pyStr())
		if !oks {
			t.Fatalf("条目「%s」steps 不是数组", pat.pyStr())
		}
		for i, s := range steps {
			n++
			if s.kind != 'o' {
				t.Fatalf("条目「%s」steps[%d] 不是对象（affects/2 必须逐格带 key/三面）", pat.pyStr(), i)
			}
			for _, k := range []string{afmK("key"), afmK("outputs"), afmK("runtime"), afmK("env")} {
				if _, okk := s.get(k); !okk {
					t.Fatalf("条目「%s」steps[%d] 缺 %q 键（旧形/半成品表）", pat.pyStr(), i, k)
				}
			}
			kv, _ := s.get(afmK("key"))
			if len(kv.pyStr()) != 16 {
				t.Fatalf("key = %q 期望 16 位十六进制", kv.pyStr())
			}
			if prev, dup := seen[kv.pyStr()]; dup {
				t.Fatalf("key 撞行：%s 与 %s（行身份必须唯一）", prev, pat.pyStr())
			}
			seen[kv.pyStr()] = pat.pyStr() + "/" + stepNameOf(s)
			for _, k := range []string{afmK("outputs"), afmK("runtime"), afmK("env")} {
				if v, _ := s.get(k); v.kind != 'a' {
					t.Fatalf("条目「%s」的 %q 不是数组（kind=%q）", pat.pyStr(), k, string(v.kind))
				}
			}
		}
	}
	if n == 0 {
		t.Fatal("整表 0 步 ⇒ 本控空转")
	}
	// env 面是**现读**的（不是空壳）：夹具那一步有 `TMPDIR=/tmp` 前缀。
	foundEnv := false
	for _, e := range fv.arr {
		steps, _ := afmAffects2Steps(mp, patternOf(e))
		for _, s := range steps {
			if ev, oke := s.get(afmK("env")); oke {
				for _, x := range ev.arr {
					if x.pyStr() == "TMPDIR=/tmp" {
						foundEnv = true
					}
				}
			}
		}
	}
	if !foundEnv {
		t.Fatal("逐格 env 没抽到夹具里的 `TMPDIR=/tmp`（空壳 ⇒ env 面等于没声明）")
	}
	// 稳定性：再算一次，key 必须逐字相同（内容相对 · ✗ 不含 HEAD/时间）。
	mp2, _ := afmBuildMap(root)
	for k := range seen {
		found := false
		fv2, _ := mp2.get(afmK("files"))
		for _, e := range fv2.arr {
			steps, _ := afmAffects2Steps(mp2, patternOf(e))
			for _, s := range steps {
				if kv, _ := s.get(afmK("key")); kv.pyStr() == k {
					found = true
				}
			}
		}
		if !found {
			t.Fatalf("两次 build 的 key 不稳定：%s", k)
		}
	}
}

func stepNameOf(s afmJV) string {
	v, _ := s.get(afmK("step"))
	return v.pyStr()
}

func patternOf(e afmJV) string {
	v, _ := e.get(afmK("pattern"))
	return v.pyStr()
}

// afmDropStepKey —— 测试小改刀：把首条 files 的首步的某个键删掉（造「未声明」）。
func afmDropStepKey(m afmJV, key string) afmJV {
	fv, okf := m.get(afmK("files"))
	if !okf || fv.kind != 'a' || len(fv.arr) == 0 {
		return m
	}
	files := make([]afmJV, len(fv.arr))
	copy(files, fv.arr)
	e := files[0]
	sv, oks := e.get(afmK("steps"))
	if !oks || sv.kind != 'a' || len(sv.arr) == 0 {
		return m
	}
	steps := make([]afmJV, len(sv.arr))
	copy(steps, sv.arr)
	s0 := steps[0]
	pairs := make([]afmKP, 0, len(s0.obj))
	for _, p := range s0.obj {
		if p.k == key {
			continue
		}
		pairs = append(pairs, p)
	}
	steps[0] = afmJV{kind: 'o', obj: pairs}
	epairs := make([]afmKP, 0, len(e.obj))
	for _, p := range e.obj {
		if p.k == afmK("steps") {
			epairs = append(epairs, afmKP{p.k, afmJV{kind: 'a', arr: steps}})
			continue
		}
		epairs = append(epairs, p)
	}
	files[0] = afmJV{kind: 'o', obj: epairs}
	mpairs := make([]afmKP, 0, len(m.obj))
	for _, p := range m.obj {
		if p.k == afmK("files") {
			mpairs = append(mpairs, afmKP{p.k, afmJV{kind: 'a', arr: files}})
			continue
		}
		mpairs = append(mpairs, p)
	}
	return afmJV{kind: 'o', obj: mpairs}
}

// TestAffectedMapStepDeclGapsUndeclared — 缺 env/runtime/key ⇒ 明说「未声明」（不是空数组）。
func TestAffectedMapStepDeclGapsUndeclared(t *testing.T) {
	full := afmObj(
		afmKP{afmK("key"), afmStr("0123456789abcdef")},
		afmKP{afmK("step"), afmStr("全声明")},
		afmKP{afmK("outputs"), afmStrArr(nil)},
		afmKP{afmK("runtime"), afmStrArr([]string{"go test"})},
		afmKP{afmK("env"), afmStrArr(nil)},
	)
	noEnv := afmObj(
		afmKP{afmK("key"), afmStr("fedcba9876543210")},
		afmKP{afmK("step"), afmStr("缺 env")},
		afmKP{afmK("outputs"), afmStrArr(nil)},
		afmKP{afmK("runtime"), afmStrArr(nil)},
	)
	mp := afmObj(afmKP{afmK("files"), afmArr(
		afmObj(afmKP{afmK("pattern"), afmStr("core/**")}, afmKP{afmK("kind"), afmStr("prefix")},
			afmKP{afmK("steps"), afmArr(full, noEnv, afmStr("裸串步"))}),
	)})
	gaps, total := afmStepDeclGaps(mp)
	if total != 3 || len(gaps) != 2 {
		t.Fatalf("未声明计账不对：total=%d gaps=%d（%v）", total, len(gaps), gaps)
	}
	joined := strings.Join(gaps, "\n")
	for _, want := range []string{"缺 `env` 键", "**未声明**", "是裸串", "「缺 env」", "无 key/outputs/runtime/env 四键"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("未声明账缺 %q：%s", want, joined)
		}
	}
	// 正控：四键齐 ⇒ 零差。
	if g, _ := afmStepDeclGaps(mp); len(g) != 2 {
		t.Fatalf("正控被缺键条目污染：%v", g)
	}
	okMP := afmObj(afmKP{afmK("files"), afmArr(
		afmObj(afmKP{afmK("pattern"), afmStr("core/**")}, afmKP{afmK("kind"), afmStr("prefix")},
			afmKP{afmK("steps"), afmArr(full)}),
	)})
	if g, tot := afmStepDeclGaps(okMP); len(g) != 0 || tot != 1 {
		t.Fatalf("四键齐应零差，实得 total=%d gaps=%v", tot, g)
	}

	// 端到端：emit 产物删掉一步的 `env` 键 ⇒ `--check` rc=1 且打印「⑤ 步声明…未声明」。
	root := afmAffects2Fix(t)
	m := afmDropStepKey(func() afmJV { v, _ := afmBuildMap(root); return v }(), afmK("env"))
	p := filepath.Join(root, "map-no-env.json")
	if err := os.WriteFile(p, []byte(afmEmitText(m)), 0o644); err != nil {
		t.Fatal(err)
	}
	rc, so, _ := afmRun(t, "--check", "--root", root, "--map", p)
	if rc != 1 {
		t.Fatalf("缺 env 键的表 rc=%d 期望 1（缺声明 ≠ 空数组）", rc)
	}
	for _, want := range []string{"⑤ 步声明", "未声明", "`env`"} {
		if !strings.Contains(so, want) {
			t.Fatalf("打印面缺 %q：%q", want, so)
		}
	}
}
