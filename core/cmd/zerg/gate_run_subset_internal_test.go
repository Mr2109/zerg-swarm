// gate_run_subset_internal_test.go —— 白盒：T30 子集跑的**判据**、**计数**与 `meta.partial` 两态。
//
// 为什么白盒也要一格：人面那行（黑盒可验）与机器面那格 `meta.partial` 必须**同源**，
// 而 `--json` 面只在单步档上开（`gate run --json` 不带 `--step` 是用法错 2）⇒ 「整档 = false」
// 这一态在黑盒里**没有可读的面**。这里直接调生产函数（不是重写一份判据）把两态都钉住：
//
//	① `gateRunSubsetFlag`：只认 `--step`/`--only`/`--last`（含 `=` 形态），`--` 之后不算，
//	   `--only-step`（修饰）与 `--fast`/`--scope`（另一档，不是「少跑几步」）也不算；
//	② `gateRunSubsetNotice`：子集跑 ⇒ 逐字「本趟只跑了 1 / 2 步（局部）…」；整档 ⇒ **零字节**；
//	   读数说 `N ≥ M` ⇒ 也不打（声明必须可核，✗ 当常量）；
//	③ `gateRunPartialMeta` + `writeGateFreshness`：`partial` 两态真值（包封 / 随件各一份）。
package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// subsetUnitRoot —— 合成仓根：只给 `gateFullStepNames` 的 `--list --json` 面（2 步）。
func subsetUnitRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	p := filepath.Join(root, "scripts", "gates", "precommit-gates.sh")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "#!/usr/bin/env bash\n" +
		"printf '{\"count\":2,\"gates_total\":2,\"steps\":[{\"scope\":\"gates\",\"mode\":\"tri\",\"name\":\"甲\"},{\"scope\":\"gates\",\"mode\":\"tri\",\"name\":\"乙\"}]}\\n'\n"
	if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

// ① 判据：逐字列举 · ✗ 通配。
func TestGateRunSubsetFlag_OnlyTheThreeFilters(t *testing.T) {
	yes := []struct {
		tail []string
		want string
	}{
		{[]string{"--step", "甲"}, "--step"},
		{[]string{"--step=甲"}, "--step"},
		{[]string{"--only", "go"}, "--only"},
		{[]string{"--last"}, "--last"},
		{[]string{"--fast", "--step", "甲"}, "--step"},
	}
	for _, c := range yes {
		if got := gateRunSubsetFlag(c.tail); got != c.want {
			t.Errorf("tail=%v ⇒ 判 %q，要 %q", c.tail, got, c.want)
		}
	}
	no := [][]string{
		nil,
		{"--fast"},
		{"--scope", "go"},
		{"--only-step"},  // 修饰，不是筛选（单给它是用法错）
		{"--", "--step"}, // `--` 之后是透传口
	}
	for _, tail := range no {
		if got := gateRunSubsetFlag(tail); got != "" {
			t.Errorf("tail=%v ⇒ 判 %q，要「整档」（空）", tail, got)
		}
	}
}

// ② 结尾那行：子集跑逐字给 N / M；整档零字节；N ≥ M 不打。
func TestGateRunSubsetNotice_OnlyWhenCoverageIsShort(t *testing.T) {
	root := subsetUnitRoot(t)
	dir := filepath.Join(t.TempDir(), "out")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(rows int) {
		var b strings.Builder
		for i := 0; i < rows; i++ {
			b.WriteString("PASS\t步\t0\t0s\tlog\n")
		}
		if err := os.WriteFile(filepath.Join(dir, gateResultsTSV), []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// 子集：1 / 2。
	write(1)
	var buf bytes.Buffer
	if !gateRunSubsetNotice(&buf, root, dir, time.Now(), []string{"--step", "甲"}) {
		t.Fatalf("子集跑必须打这一行：%q", buf.String())
	}
	want := "⚠ 本趟只跑了 1 / 2 步（局部）· 不代表整档绿 · 整档请跑 `zerg gate run`\n"
	if buf.String() != want {
		t.Errorf("子集跑那行要逐字：\n 要 %q\n 实 %q", want, buf.String())
	}

	// 整档（无筛选）：零字节 —— 限定语 ✗ 当常量。
	buf.Reset()
	if gateRunSubsetNotice(&buf, root, dir, time.Now(), []string{"--fast"}) {
		t.Errorf("无筛选 ⇒ 不打；却打了 %q", buf.String())
	}
	if buf.Len() != 0 {
		t.Errorf("无筛选 ⇒ stderr 零字节，得到 %q", buf.String())
	}

	// 谎报防线：读数说整档都跑了（N=2=M）⇒ 不许说「只跑了 2 / 2 步（局部）」。
	write(2)
	buf.Reset()
	if gateRunSubsetNotice(&buf, root, dir, time.Now(), []string{"--step", "甲"}) {
		t.Errorf("N ≥ M ⇒ 不许打「局部」（声明要可核），却打了 %q", buf.String())
	}
}

// ③ `meta.partial` 两态：包封那格（--json 直读）+ 随件那格（freshness.json）。
func TestGateRunPartialMeta_TwoStates(t *testing.T) {
	cases := []struct {
		name string
		tail []string
		want bool
	}{
		{"子集跑 --step", []string{"--step", "甲"}, true},
		{"子集跑 --last", []string{"--last"}, true},
		{"整档跑", nil, false},
		{"整档跑 --fast", []string{"--fast"}, false},
	}
	for _, c := range cases {
		inv := &invocation{}
		if got := gateRunPartialMeta(inv, c.tail); got != c.want {
			t.Errorf("%s：判 %v，要 %v", c.name, got, c.want)
		}
		// 包封面（`--json` 直读的那一格）：值必须是 JSON 真值 true/false，不是字符串。
		var env struct {
			Meta map[string]any `json:"meta"`
		}
		raw := `{"meta":{` + metaKVsJSON(inv.envMeta) + `}}`
		if err := json.Unmarshal([]byte(raw), &env); err != nil {
			t.Fatalf("%s：包封解析失败：%v · %s", c.name, err, raw)
		}
		if env.Meta["partial"] != c.want {
			t.Errorf("%s：包封 meta.partial 要 %v，实得 %#v（%s）", c.name, c.want, env.Meta["partial"], raw)
		}
	}

	// 随件面：同一个判据写进这一趟的 freshness.json。
	for _, want := range []bool{true, false} {
		d := t.TempDir()
		// 随件只认「一趟」：目里先得有脚本落的 results.tsv（写手的前置，同生产路径）。
		if err := os.WriteFile(filepath.Join(d, gateResultsTSV), []byte("PASS	甲	0	0s	log\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := writeGateFreshness(d, d, "fp-1", "deadbee", "commit", want); err != nil {
			t.Fatalf("partial=%v：写 freshness.json 失败：%v", want, err)
		}
		raw, err := os.ReadFile(filepath.Join(d, "freshness.json"))
		if err != nil {
			t.Fatal(err)
		}
		var rec struct {
			Partial *bool `json:"partial"`
		}
		if err := json.Unmarshal(raw, &rec); err != nil || rec.Partial == nil {
			t.Fatalf("freshness.json 的 partial 格读不出来：%v · %s", err, raw)
		}
		if *rec.Partial != want {
			t.Errorf("freshness.json 的 partial 要 %v，实得 %v（%s）", want, *rec.Partial, raw)
		}
	}
}

// metaKVsJSON —— 把 inv.envMeta 拼成 JSON 对象体（白盒读包封用）。
func metaKVsJSON(kvs []envMetaKV) string {
	var b strings.Builder
	for i, kv := range kvs {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`"` + kv.Key + `":` + kv.Val)
	}
	return b.String()
}
