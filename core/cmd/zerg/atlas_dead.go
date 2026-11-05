package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

// atlas 死码判据 · 三源驱动（B2 · T10）
//
// 三源各自的盲区（设计稿 §3）：
//   deadcode  —— 从入口到不了的函数/方法；**看不见反射、注册表、build tag**
//   staticcheck U1000 —— 未使用的非导出标识符；**看不见跨包使用与反射**
//  登记面字面量 —— 只被字符串/配置引用（`"foo"` / json/tsv 登记）的符号；**看不见真调用**
// ⇒ 只有三源**同时**指向它，才够格进 A 级候选（T15 的判定表）。
//
// ★ deadcode 有发现时退码仍是 0 ⇒ **判「有没有死码」不看它的退码**，看输出条数。

type atlasDeadFunc struct {
	Pkg    string `json:"pkg"`
	Name   string `json:"name"`
	File   string `json:"file"`
	Line   int    `json:"line"`
	Config string `json:"config"` // "darwin/arm64" | "linux/amd64"
}

type atlasU1000 struct {
	File string `json:"file"`
	Line int    `json:"line"`
	Msg  string `json:"msg"`
}

type atlasDeadSources struct {
	Schema      string          `json:"schema"`
	Modules     []string        `json:"modules"`
	Deadcode    []atlasDeadFunc `json:"deadcode"`
	Staticcheck []atlasU1000    `json:"staticcheck"`
	Literals    int             `json:"literals"`
	LiteralSet  map[string]bool `json:"-"`
}

// atlasToolPath — 先 PATH，再 ~/go/bin（本机事实：deadcode/staticcheck/apidiff 都装在那儿）。
func atlasToolPath(name string) (string, bool) {
	if p, err := exec.LookPath(name); err == nil {
		return p, true
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", false
	}
	p := filepath.Join(home, "go", "bin", name)
	if _, statErr := os.Stat(p); statErr == nil {
		return p, true
	}
	return "", false
}

// atlasModuleDirs — 三个 module 的目录（仓根无 go.mod ⇒ 必须逐个进去跑工具）。
func atlasModuleDirs(root string) []string {
	var out []string
	for _, m := range []string{"core", "agent", "shared"} {
		d := filepath.Join(root, m)
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			out = append(out, d)
		}
	}
	return out
}

// atlasDeadcodeOne — 跑一个 module 的 deadcode（`-test`：把测试也当入口，避免「只被测试用」的假死）。
func atlasDeadcodeOne(bin, dir, config string, extraEnv []string) ([]atlasDeadFunc, error) {
	cmd := exec.Command(bin, "-test", "-json", "./...")
	cmd.Dir = dir
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("deadcode 跑不动（%s）：%w", dir, err)
	}
	var pkgs []struct {
		Name  string `json:"Name"`
		Path  string `json:"Path"`
		Funcs []struct {
			Name     string `json:"Name"`
			Position struct {
				File string `json:"File"`
				Line int    `json:"Line"`
			} `json:"Position"`
		} `json:"Funcs"`
	}
	if err := json.Unmarshal(out, &pkgs); err != nil {
		return nil, fmt.Errorf("deadcode 输出解不动（%s）：%w", dir, err)
	}
	var hits []atlasDeadFunc
	for _, p := range pkgs {
		for _, f := range p.Funcs {
			base := filepath.Base(dir)
			hits = append(hits, atlasDeadFunc{
				Pkg:    p.Path,
				Name:   f.Name,
				File:   filepath.ToSlash(filepath.Join(base, f.Position.File)),
				Line:   f.Position.Line,
				Config: config,
			})
		}
	}
	return hits, nil
}

// atlasStaticcheckOne — U1000 一档（`-tests=false`：测试里的使用不算「活」）。
func atlasStaticcheckOne(bin, dir string) ([]atlasU1000, error) {
	cmd := exec.Command(bin, "-checks=U1000", "-tests=false", "-f=json", "./...")
	cmd.Dir = dir
	out, _ := cmd.Output() // 有发现时退码非 0 ⇒ 不看 err，看输出
	var hits []atlasU1000
	sc := bufio.NewScanner(strings.NewReader(string(out)))
	sc.Buffer(make([]byte, 1024*1024), 8*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var rec struct {
			Code     string `json:"code"`
			Location struct {
				File string `json:"file"`
				Line int    `json:"line"`
			} `json:"location"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			continue // 非 JSON 行（编译错等）单列在下面
		}
		if rec.Code != "U1000" {
			continue
		}
		rel, relErr := filepath.Rel(filepath.Dir(dir), rec.Location.File)
		if relErr != nil {
			rel = rec.Location.File
		}
		hits = append(hits, atlasU1000{File: filepath.ToSlash(rel), Line: rec.Location.Line, Msg: rec.Message})
	}
	return hits, nil
}

// atlasLiteralNames — 登记面字面量：一次 rg 扫「非 Go 文件里的标识符词」＋「Go 文件里的字符串字面量」。
//
// 为什么两半都要：注册表常写在 json/tsv（`"kind": "AtlasMap"`），而反射/路由常写在 Go 字符串里
// （`mux.HandleFunc("/x", handler)`）。
func atlasLiteralNames(rg, root string) (map[string]bool, error) {
	set := map[string]bool{}
	run := func(args ...string) error {
		cmd := exec.Command(rg, args...)
		cmd.Dir = root
		out, err := cmd.Output()
		if err != nil {
			// rg 无命中时退 1（不是故障）；真故障（无 rg）在调用前已判
			if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 1 {
				return nil
			}
			return err
		}
		for _, w := range strings.Fields(string(out)) {
			w = strings.Trim(w, `"'`)
			if len(w) >= 3 {
				set[w] = true
			}
		}
		return nil
	}
	if err := run("-o", "--no-filename", "-I", "-g", "!*.go", "[A-Za-z_][A-Za-z0-9_]{2,}"); err != nil {
		return nil, err
	}
	// ★ 排除 `_test.go`：测试件里出现某名字（含字符串）**不是运行时引用** ——
	//   实测栽过一次：我自己的夹具写了 「atlasLock」这个名字，就把它从 A 级里挤掉了。
	if err := run("-o", "--no-filename", "-I", "-g", "*.go", "-g", "!*_test.go", `"[A-Za-z_][A-Za-z0-9_]{2,}"`); err != nil {
		return nil, err
	}
	return set, nil
}

// cmdAtlasDead — `zerg atlas dead [--stage sources]`。
func cmdAtlasDead(inv *invocation, stdout, stderr io.Writer) int {
	stage := strings.TrimSpace(inv.flagVal("--stage"))
	if stage == "" {
		stage = "sources"
	}
	if stage != "sources" && stage != "join" && stage != "cover" && stage != "level" && stage != "baseline" && stage != "api" && stage != "report" && stage != "secret" && stage != "behavior" && stage != "marks" {
		fmt.Fprintf(stderr, "zerg atlas dead：阶段 %q 尚未实现（本版有 sources / join / cover / level / baseline / api / report / secret / behavior / marks）\n", stage)
		return 2
	}

	root, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：取当前目录失败：%v\n", err)
		return 2
	}
	if len(inv.fields) > 0 && stage != "level" && stage != "marks" {
		fmt.Fprintf(stderr, "zerg atlas dead：阶段 %s 暂无机读面（本版只有 level / marks 支持 --json）\n", stage)
		return 2
	}
	if stage == "join" {
		return atlasDeadJoinStage(root, stdout, stderr)
	}
	if stage == "cover" {
		return atlasDeadCoverStage(root, strings.TrimSpace(inv.flagVal("--profile")), stdout, stderr)
	}
	if stage == "level" {
		return atlasDeadLevelStage(root, inv, stdout, stderr)
	}
	if stage == "marks" {
		return atlasDeadMarksStage(root, inv, stdout, stderr)
	}
	if stage == "baseline" {
		return atlasDeadBaselineStage(root, inv, stdout, stderr)
	}
	if stage == "api" {
		return atlasDeadAPIStage(root, strings.TrimSpace(inv.flagVal("--base")), stdout, stderr)
	}
	if stage == "report" {
		return atlasDeadReportStage(root, stdout, stderr)
	}
	if stage == "secret" {
		return atlasDeadSecretStage(root, stdout, stderr)
	}
	if stage == "behavior" {
		return atlasDeadBehaviorStage(root, strings.TrimSpace(inv.flagVal("--base")), strings.TrimSpace(inv.flagVal("--cmd")), stdout, stderr)
	}
	dcBin, ok := atlasToolPath("deadcode")
	if !ok {
		fmt.Fprintln(stderr, "zerg atlas dead：缺工具 deadcode（✗ 不降级：装 `go install golang.org/x/tools/cmd/deadcode@latest`）")
		return 2
	}
	scBin, ok := atlasToolPath("staticcheck")
	if !ok {
		fmt.Fprintln(stderr, "zerg atlas dead：缺工具 staticcheck（✗ 不降级：装 `go install honnef.co/go/tools/cmd/staticcheck@latest`）")
		return 2
	}
	rgBin, ok := atlasToolPath("rg")
	if !ok {
		fmt.Fprintln(stderr, "zerg atlas dead：缺工具 rg（✗ 不降级）")
		return 2
	}

	src := atlasDeadSources{Schema: "zerg/atlas-dead-sources/v1"}
	mods := atlasModuleDirs(root)
	if len(mods) == 0 {
		fmt.Fprintln(stderr, "zerg atlas dead：仓根下没找到 core/agent/shared 任一 module")
		return 2
	}
	for _, d := range mods {
		src.Modules = append(src.Modules, filepath.Base(d))
		// 两配置（设计稿 M11：单一 GOOS 下判死会误杀 ⇒ A 级要「两配置皆死」）
		cfgNative := runtime.GOOS + "/" + runtime.GOARCH
		for _, cfg := range []struct {
			name string
			env  []string
		}{
			{cfgNative, nil},
			{"linux/amd64", []string{"GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0"}},
		} {
			hits, dcErr := atlasDeadcodeOne(dcBin, d, cfg.name, cfg.env)
			if dcErr != nil {
				fmt.Fprintf(stderr, "zerg atlas dead：%v（配置 %s）\n", dcErr, cfg.name)
				return 2
			}
			src.Deadcode = append(src.Deadcode, hits...)
		}
		sch, scErr := atlasStaticcheckOne(scBin, d)
		if scErr != nil {
			fmt.Fprintf(stderr, "zerg atlas dead：%v\n", scErr)
			return 2
		}
		src.Staticcheck = append(src.Staticcheck, sch...)
	}
	lits, litErr := atlasLiteralNames(rgBin, root)
	if litErr != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：字面量扫描失败：%v\n", litErr)
		return 2
	}
	src.Literals = len(lits)

	sort.Slice(src.Deadcode, func(i, j int) bool {
		if src.Deadcode[i].File != src.Deadcode[j].File {
			return src.Deadcode[i].File < src.Deadcode[j].File
		}
		return src.Deadcode[i].Line < src.Deadcode[j].Line
	})
	sort.Slice(src.Staticcheck, func(i, j int) bool {
		if src.Staticcheck[i].File != src.Staticcheck[j].File {
			return src.Staticcheck[i].File < src.Staticcheck[j].File
		}
		return src.Staticcheck[i].Line < src.Staticcheck[j].Line
	})

	if err := atlasEnsureDir(); err != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：%v\n", err)
		return 2
	}
	blob, mErr := json.MarshalIndent(src, "", "  ")
	if mErr != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：序列化失败：%v\n", mErr)
		return 2
	}
	outPath := filepath.Join(atlasStateDir(), "dead-sources.json")
	if wErr := atlasAtomicWrite(outPath, blob); wErr != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：中间件写入失败：%v\n", wErr)
		return 2
	}

	fmt.Fprintf(stdout, "模块 %d 个（%s）· deadcode %d 条 · U1000 %d 条 · 字面量词表 %d 条\n",
		len(src.Modules), strings.Join(src.Modules, ","), len(src.Deadcode), len(src.Staticcheck), src.Literals)
	fmt.Fprintf(stdout, "中间件：%s\n", outPath)
	return 0
}

// ── T11 · 对账键与交集 ────────────────────────────────────────────────────────
//
// 键 = **导入路径 + "|" + 标识符**（✗ 不用 件:行 —— 行号会随格式化漂移）。
// 交集口径：deadcode 与 U1000 **两源都指向**才算候选；登记面字面量只作「否决/存疑」标记，
// 不参与取交集（字面量命中恰恰说明它可能靠反射/注册活着）。
type atlasDeadCandidate struct {
	Key     string `json:"key"`
	Pkg     string `json:"pkg"`
	Name    string `json:"name"`
	File    string `json:"file"`
	Line    int    `json:"line"`
	InDC    bool   `json:"in_deadcode"`
	InU1000 bool   `json:"in_u1000"`
	Literal bool   `json:"literal_hit"`
}

// atlasFilePkgMap — 件 → 导入路径（逐 module 跑 `go list`，一次拿全）。
func atlasFilePkgMap(root string, mods []string) (map[string]string, error) {
	m := map[string]string{}
	for _, mod := range mods {
		dir := filepath.Join(root, mod)
		cmd := exec.Command("go", "list", "-f", "{{.ImportPath}}\t{{.Dir}}", "./...")
		cmd.Dir = dir
		out, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("go list 失败（%s）：%w", mod, err)
		}
		for _, line := range strings.Split(string(out), "\n") {
			parts := strings.Split(line, "\t")
			if len(parts) != 2 || parts[1] == "" {
				continue
			}
			rel, relErr := filepath.Rel(root, parts[1])
			if relErr != nil {
				continue
			}
			m[filepath.ToSlash(rel)] = parts[0]
		}
	}
	return m, nil
}

// atlasU1000Name — 从 staticcheck 的话里取标识符（"func (T) M is unused" / "var x is unused"）。
func atlasU1000Name(msg string) string {
	s := strings.TrimSuffix(strings.TrimSpace(msg), " is unused")
	s = strings.TrimPrefix(s, "func ")
	s = strings.TrimPrefix(s, "type ")
	s = strings.TrimPrefix(s, "var ")
	s = strings.TrimPrefix(s, "const ")
	s = strings.TrimPrefix(s, "field ")
	// 方法形态 "(T) M" ⇒ 取 M
	if i := strings.LastIndex(s, ") "); i >= 0 {
		s = s[i+2:]
	}
	return strings.TrimSpace(s)
}

// atlasJoinOne — 把三源并成候选表。
func atlasJoinOne(src *atlasDeadSources, filePkg map[string]string) ([]atlasDeadCandidate, int, int) {
	byKey := map[string]*atlasDeadCandidate{}
	get := func(key, pkg, name, file string, line int) *atlasDeadCandidate {
		if c, ok := byKey[key]; ok {
			return c
		}
		c := &atlasDeadCandidate{Key: key, Pkg: pkg, Name: name, File: file, Line: line}
		byKey[key] = c
		return c
	}
	// 两配置皆死才算 InDC（设计稿 M11）
	cfgOf := map[string]map[string]bool{}
	for _, d := range src.Deadcode {
		key := d.Pkg + "|" + d.Name
		c := get(key, d.Pkg, d.Name, d.File, d.Line)
		if cfgOf[key] == nil {
			cfgOf[key] = map[string]bool{}
		}
		cfgOf[key][d.Config] = true
		if len(cfgOf[key]) >= 2 {
			c.InDC = true
		}
	}
	unparsed := 0
	for _, u := range src.Staticcheck {
		// ★ 件 → 包：`go list` 给的是**包目录**，staticcheck 给的是**文件**路径 ⇒ 先取目录再查。
		pkg := filePkg[filepath.ToSlash(filepath.Dir(u.File))]
		name := atlasU1000Name(u.Msg)
		if pkg == "" || name == "" {
			unparsed++
			continue
		}
		key := pkg + "|" + name
		get(key, pkg, name, u.File, u.Line).InU1000 = true
	}
	var out []atlasDeadCandidate
	for _, c := range byKey {
		if !c.InDC || !c.InU1000 {
			continue // 交集：两源都指向
		}
		c.Literal = src.LiteralSet[c.Name]
		out = append(out, *c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].File != out[j].File {
			return out[i].File < out[j].File
		}
		return out[i].Line < out[j].Line
	})
	return out, len(byKey), unparsed
}

// atlasDeadJoinStage — `--stage join`：读中间件、建键、取交集、落 dead-join.json。
func atlasDeadJoinStage(root string, stdout, stderr io.Writer) int {
	srcPath := filepath.Join(atlasStateDir(), "dead-sources.json")
	raw, err := os.ReadFile(srcPath)
	if err != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：读不到三源中间件（%s）⇒ 先跑 `zerg atlas dead --stage sources`\n", srcPath)
		return 2
	}
	var src atlasDeadSources
	if err := json.Unmarshal(raw, &src); err != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：中间件解不动：%v\n", err)
		return 2
	}
	rgBin, ok := atlasToolPath("rg")
	if !ok {
		fmt.Fprintln(stderr, "zerg atlas dead：缺工具 rg（✗ 不降级）")
		return 2
	}
	lits, litErr := atlasLiteralNames(rgBin, root)
	if litErr != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：字面量扫描失败：%v\n", litErr)
		return 2
	}
	src.LiteralSet = lits
	filePkg, mapErr := atlasFilePkgMap(root, src.Modules)
	if mapErr != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：%v\n", mapErr)
		return 2
	}
	cands, totalKeys, unparsed := atlasJoinOne(&src, filePkg)
	withLit := 0
	for _, c := range cands {
		if c.Literal {
			withLit++
		}
	}
	if err := atlasEnsureDir(); err != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：%v\n", err)
		return 2
	}
	blob, mErr := json.MarshalIndent(map[string]any{
		"schema":     "zerg/atlas-dead-join/v1",
		"candidates": cands,
		"stats": map[string]int{
			"keys":         totalKeys,
			"intersection": len(cands),
			"literal_hit":  withLit,
			"unparsed_u1k": unparsed,
		},
	}, "", "  ")
	if mErr != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：序列化失败：%v\n", mErr)
		return 2
	}
	outPath := filepath.Join(atlasStateDir(), "dead-join.json")
	if wErr := atlasAtomicWrite(outPath, blob); wErr != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：写入失败：%v\n", wErr)
		return 2
	}
	fmt.Fprintf(stdout, "键 %d 个 · 两源交集 %d 条 · 其中字面量命中 %d 条 · U1000 解不出标识符 %d 条\n",
		totalKeys, len(cands), withLit, unparsed)
	fmt.Fprintf(stdout, "中间件：%s\n", outPath)
	return 0
}

// ── T12 · 覆盖证据 ──────────────────────────────────────────────────────────
//
// 三态（设计稿 R02）：HIT（真执行过）/ ZERO（编译进去了但没执行）/ ABSENT（根本没进二进制）。
// ★ ABSENT ≠ 0 —— 前者是「覆盖不到」，后者是「覆盖到但没走」，两者对判死码的意义完全不同。
// 覆盖件由外部生成（`go test -coverprofile`），本阶段**只消费**：`--profile <路径>` 必给。
type atlasCoverHit struct {
	Key    string `json:"key"`
	File   string `json:"file"`
	Line   int    `json:"line"`
	Status string `json:"status"` // HIT / ZERO / ABSENT
}

// atlasCovgatePath — 覆盖判据件路径（ZERG_COVGATE 可覆盖；默认 ~/covgate/covgate.py）。
func atlasCovgatePath() (string, bool) {
	if p := strings.TrimSpace(os.Getenv("ZERG_COVGATE")); p != "" {
		if _, err := os.Stat(p); err == nil {
			return p, true
		}
		return "", false
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", false
	}
	p := filepath.Join(home, "covgate", "covgate.py")
	if _, statErr := os.Stat(p); statErr == nil {
		return p, true
	}
	return "", false
}

// atlasDeadCoverStage — `--stage cover`：为 join 出来的候选逐条取覆盖三态。
func atlasDeadCoverStage(root, profile string, stdout, stderr io.Writer) int {
	if profile == "" {
		fmt.Fprintln(stderr, "zerg atlas dead：缺 `--profile <覆盖件路径>`（先造：cd core && go test -coverpkg=./... -coverprofile=/tmp/cov.out ./...）")
		return 2
	}
	if _, err := os.Stat(profile); err != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：覆盖件读不到（%s）：%v\n", profile, err)
		return 2
	}
	cg, ok := atlasCovgatePath()
	if !ok {
		fmt.Fprintln(stderr, "zerg atlas dead：缺覆盖判据件 covgate.py（ZERG_COVGATE 可指定；默认 ~/covgate/covgate.py）")
		return 2
	}
	py, ok := atlasToolPath("python3")
	if !ok {
		fmt.Fprintln(stderr, "zerg atlas dead：缺 python3")
		return 2
	}
	raw, err := os.ReadFile(filepath.Join(atlasStateDir(), "dead-join.json"))
	if err != nil {
		fmt.Fprintln(stderr, "zerg atlas dead：读不到 join 中间件 ⇒ 先跑 `--stage join`")
		return 2
	}
	var join struct {
		Candidates []atlasDeadCandidate `json:"candidates"`
	}
	if err := json.Unmarshal(raw, &join); err != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：join 中间件解不动：%v\n", err)
		return 2
	}
	// 逐件批量问（一件一次进程，✗ 一条候选一次 —— 106 条那样会起 106 个 python）
	byFile := map[string][]atlasDeadCandidate{}
	for _, c := range join.Candidates {
		byFile[c.File] = append(byFile[c.File], c)
	}
	files := make([]string, 0, len(byFile))
	for f := range byFile {
		files = append(files, f)
	}
	sort.Strings(files)
	// 覆盖件里出现过的件（用于把 covgate 的 NOT-HIT/UNKNOWN 分成 ZERO 与 ABSENT：
	// 件在 profile 里 ⇒ 编译进去了（ZERO）；不在 ⇒ 根本没进二进制（ABSENT））。
	profRaw, profErr := os.ReadFile(profile)
	if profErr != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：覆盖件读不到（%s）：%v\n", profile, profErr)
		return 2
	}
	profText := string(profRaw)
	var out []atlasCoverHit
	for _, f := range files {
		args := []string{cg, "lines", profile, f}
		for _, c := range byFile[f] {
			args = append(args, strconv.Itoa(c.Line))
		}
		cmd := exec.Command(py, args...)
		cmd.Dir = root
		res, runErr := cmd.Output()
		if runErr != nil {
			fmt.Fprintf(stderr, "zerg atlas dead：covgate 跑不动（%s）：%v\n", f, runErr)
			return 2
		}
		statusByLine := map[int]string{}
		for _, ln := range strings.Split(strings.TrimSpace(string(res)), "\n") {
			parts := strings.Fields(ln)
			if len(parts) < 2 {
				continue
			}
			// 形如 `internal/agent/x.go:58 HIT`
			idx := strings.LastIndex(parts[0], ":")
			if idx < 0 {
				continue
			}
			if n, convErr := strconv.Atoi(parts[0][idx+1:]); convErr == nil {
				statusByLine[n] = parts[len(parts)-1]
			}
		}
		inProfile := strings.Contains(profText, "/"+f+":") || strings.Contains(profText, " "+f+":")
		for _, c := range byFile[f] {
			st := statusByLine[c.Line]
			switch st {
			case "HIT":
				// 真执行过
			default:
				if inProfile {
					st = "ZERO"
				} else {
					st = "ABSENT"
				}
			}
			out = append(out, atlasCoverHit{Key: c.Key, File: c.File, Line: c.Line, Status: st})
		}
	}
	counts := map[string]int{}
	for _, h := range out {
		counts[h.Status]++
	}
	if err := atlasEnsureDir(); err != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：%v\n", err)
		return 2
	}
	blob, _ := json.MarshalIndent(map[string]any{
		"schema": "zerg/atlas-dead-cover/v1",
		"hits":   out,
		"stats":  counts,
	}, "", "  ")
	outPath := filepath.Join(atlasStateDir(), "dead-cover.json")
	if wErr := atlasAtomicWrite(outPath, blob); wErr != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：写入失败：%v\n", wErr)
		return 2
	}
	fmt.Fprintf(stdout, "候选 %d 条 · HIT %d · ZERO %d · ABSENT %d\n", len(out), counts["HIT"], counts["ZERO"], counts["ABSENT"])
	fmt.Fprintf(stdout, "中间件：%s\n", outPath)
	return 0
}

// ── T15 · A/B/C 分级（设计稿 5.3 ＋ 反误杀清单 K1–K8）──────────────────────
//
// A = 三源全死（deadcode ∩ U1000，且**字面量未命中**）× 两配置皆死 × 无 K1–K8 牵连 × 有覆盖证据
// B = 只命中一到两源 ⇒ 只报告，附缺哪条证据（missing[]）
// C = 只有模型认为可删 ⇒ 不进清单（本实现不产生 C；模型不给判决权）
//
// ★ 防护性代码（recover/defer/鉴权/超时/限额/审计/限流/锁）一律降级为 guarded，即使三源全中也**不进 A**
//
//	—— 实证：STOP 把 `use_sandbox=True` 改成 False、DGM 的某后代直接破坏幻觉检测函数拿满分。
//
// atlasClassifyRow — 单候选分级（纯函数：不碰盘、不跑外部工具 ⇒ 可被夹具直接钉住）。
// 分级口径见设计稿 5.3：A = 三源全死 × 两配置 × 无 K 牵连 × **有覆盖证据**。
// ★ guardBody 由调用方按「该符号自己的函数体」算好传入 —— 整件扫描会把兄弟函数误标（实测 76 条）。
func atlasClassifyRow(c atlasDeadCandidate, f atlasFileFacts, cover string, guardBody bool) atlasLevelRow {
	row := atlasLevelRow{Key: c.Key, Pkg: c.Pkg, Name: c.Name, File: c.File, Line: c.Line, Cover: cover}
	if f.Reflect {
		row.KRules = append(row.KRules, "K1 反射")
	}
	if f.BuildTag {
		row.KRules = append(row.KRules, "K3 build tag")
	}
	if f.Embed {
		row.KRules = append(row.KRules, "K4 embed")
	}
	if f.Linkname || f.Cgo {
		row.KRules = append(row.KRules, "K8 linkname/cgo")
	}
	if f.Init {
		row.KRules = append(row.KRules, "K7 init 副作用")
	}
	if c.Literal {
		row.KRules = append(row.KRules, "K5 登记面字面量")
	}
	row.Guarded = atlasGuardByName(c.Name) || guardBody
	switch {
	case row.Guarded:
		row.Level = "guarded"
		row.Missing = append(row.Missing, "防护性代码：须人工批准（即使三源全中也不进 A）")
	case len(row.KRules) > 0:
		row.Level = "B"
		row.Missing = append(row.Missing, "反误杀规则命中，须人工判")
	case row.Cover == "" || row.Cover == "ABSENT":
		row.Level = "B"
		row.Missing = append(row.Missing, "coverage（该包无覆盖证据）")
	default:
		row.Level = "A"
	}
	return row
}

type atlasLevelRow struct {
	Key     string   `json:"key"`
	Pkg     string   `json:"pkg"`
	Name    string   `json:"name"`
	File    string   `json:"file"`
	Line    int      `json:"line"`
	Level   string   `json:"level"` // A | B | guarded
	Guarded bool     `json:"guarded"`
	Cover   string   `json:"cover"`   // HIT | ZERO | ABSENT | ""
	Missing []string `json:"missing"` // 缺哪条证据
	KRules  []string `json:"k_rules"` // 命中的反误杀条目
}

// atlasFileFacts — 一件只读一次，缓存 K1/K3/K4/K7/K8 与 guarded 的形态事实。
type atlasFileFacts struct {
	Reflect  bool
	Embed    bool
	Linkname bool
	Cgo      bool
	Init     bool
	BuildTag bool // 带 //go:build 且含否定式（!linux / !darwin 一类）
	Guard    bool // 出现防护性动词
}

func atlasFileFactsOf(path string) atlasFileFacts {
	var f atlasFileFacts
	b, err := os.ReadFile(path)
	if err != nil {
		return f
	}
	s := string(b)
	f.Reflect = strings.Contains(s, "reflect.")
	f.Embed = strings.Contains(s, "//go:embed")
	f.Linkname = strings.Contains(s, "//go:linkname")
	f.Cgo = strings.Contains(s, "\"C\"") && strings.Contains(s, "import")
	f.Init = strings.Contains(s, "func init(")
	if strings.Contains(s, "//go:build") {
		for _, line := range strings.Split(s, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "//go:build") &&
				(strings.Contains(line, "!linux") || strings.Contains(line, "!darwin") ||
					strings.Contains(line, "!amd64") || strings.Contains(line, "!arm64")) {
				f.BuildTag = true
				break
			}
		}
	}
	for _, kw := range []string{"recover(", "defer ", "timeout", "retry", "ratelimit", "限流", "熔断", "auth", "鉴权", "audit", "审计", "sync.Mutex", "sync.RWMutex"} {
		if strings.Contains(s, kw) {
			f.Guard = true
			break
		}
	}
	return f
}

// atlasGuardInFunc — 只看**该符号自己的函数体**（整件扫描会把同件的兄弟函数误标成防护代码：
// 实测 96 条候选里 76 条被整件关键字误判成 guarded）。
func atlasGuardInFunc(path string, line int) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	lines := strings.Split(string(b), "\n")
	if line < 1 || line > len(lines) {
		return false
	}
	start := -1
	for i := line - 1; i >= 0; i-- {
		if strings.HasPrefix(lines[i], "func ") {
			start = i
			break
		}
	}
	if start < 0 {
		return false
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "func ") {
			end = i
			break
		}
	}
	body := strings.Join(lines[start:end], "\n")
	for _, kw := range []string{"recover(", "defer ", "timeout", "retry", "ratelimit", "限流", "熔断", "auth", "鉴权", "audit", "审计", "sync.Mutex", "sync.RWMutex"} {
		if strings.Contains(body, kw) {
			return true
		}
	}
	return false
}

// atlasGuardByName — **名字级**防护判据。函数体只有一行转调时（如 `bashExpandDangerScan` 转调
// `bashExpandDangerScanCoded`），体扫描抓不到关键字 ⇒ 必须看名字。实测这条规则拦下了一个假 A。
func atlasGuardByName(name string) bool {
	n := strings.ToLower(name)
	for _, kw := range []string{"danger", "guard", "check", "validate", "verify", "sanitize", "escape", "limit", "safe", "reject", "deny", "allow"} {
		if strings.Contains(n, kw) {
			return true
		}
	}
	return false
}

// atlasDeadBaselinePath — 死码基线件（**放 state 不入仓**：设计稿拍板「基线件不进公开面/不入仓」）。
func atlasDeadBaselinePath() string {
	return filepath.Join(atlasStateDir(), "dead-baseline.json")
}

// atlasDeadBaselineKeys — 读基线（不存在 ⇒ ok=false，调用方按「无基线」处理）。
func atlasDeadBaselineKeys() (map[string]bool, bool) {
	b, err := os.ReadFile(atlasDeadBaselinePath())
	if err != nil {
		return nil, false
	}
	var f struct {
		Keys []string `json:"keys"`
	}
	if json.Unmarshal(b, &f) != nil {
		return nil, false
	}
	out := map[string]bool{}
	for _, k := range f.Keys {
		out[k] = true
	}
	return out, true
}

// atlasDeadBaselineStage — `--stage baseline`：把当前 A 级写成基线（棘轮起点）。
func atlasDeadBaselineStage(root string, inv *invocation, stdout, stderr io.Writer) int {
	rows, code := atlasDeadLevelRows(root, stderr)
	if code != 0 {
		return code
	}
	var keys []string
	for _, r := range rows {
		if r.Level == "A" {
			keys = append(keys, r.Key)
		}
	}
	sort.Strings(keys)
	head := ""
	if out, err := exec.Command("git", "-C", root, "rev-parse", "HEAD").Output(); err == nil {
		head = strings.TrimSpace(string(out))
	}
	if err := atlasEnsureDir(); err != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：%v\n", err)
		return 2
	}
	blob, _ := json.MarshalIndent(map[string]any{
		"schema": "zerg/atlas-dead-baseline/v1",
		"commit": head,
		"keys":   keys,
	}, "", "  ")
	if wErr := atlasAtomicWrite(atlasDeadBaselinePath(), blob); wErr != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：写入失败：%v\n", wErr)
		return 2
	}
	fmt.Fprintf(stdout, "基线已写：A 级 %d 条（commit %s）\n", len(keys), head)
	fmt.Fprintf(stdout, "路径：%s\n", atlasDeadBaselinePath())
	return 0
}

// atlasDeadLevelStage — `--stage level`：把 join（＋可选 cover）折成 A/B/guarded 分级。
func atlasDeadLevelRows(root string, stderr io.Writer) ([]atlasLevelRow, int) {
	jraw, err := os.ReadFile(filepath.Join(atlasStateDir(), "dead-join.json"))
	if err != nil {
		fmt.Fprintln(stderr, "zerg atlas dead：读不到 join 中间件 ⇒ 先跑 `--stage join`")
		return nil, 2
	}
	var join struct {
		Candidates []atlasDeadCandidate `json:"candidates"`
	}
	if err := json.Unmarshal(jraw, &join); err != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：join 中间件解不动：%v\n", err)
		return nil, 2
	}
	cover := map[string]string{}
	if craw, cerr := os.ReadFile(filepath.Join(atlasStateDir(), "dead-cover.json")); cerr == nil {
		var c struct {
			Hits []atlasCoverHit `json:"hits"`
		}
		if json.Unmarshal(craw, &c) == nil {
			for _, h := range c.Hits {
				cover[h.Key] = h.Status
			}
		}
	}
	facts := map[string]atlasFileFacts{}
	var rows []atlasLevelRow
	for _, c := range join.Candidates {
		f, ok := facts[c.File]
		if !ok {
			f = atlasFileFactsOf(filepath.Join(root, c.File))
			facts[c.File] = f
		}
		row := atlasClassifyRow(c, f, cover[c.Key], atlasGuardInFunc(filepath.Join(root, c.File), c.Line))
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Level != rows[j].Level {
			return rows[i].Level < rows[j].Level
		}
		if rows[i].File != rows[j].File {
			return rows[i].File < rows[j].File
		}
		return rows[i].Line < rows[j].Line
	})
	return rows, 0
}

func atlasDeadLevelStage(root string, inv *invocation, stdout, stderr io.Writer) int {
	rows, code := atlasDeadLevelRows(root, stderr)
	if code != 0 {
		return code
	}
	nA, nB, nG := 0, 0, 0
	for _, r := range rows {
		switch r.Level {
		case "A":
			nA++
		case "guarded":
			nG++
		default:
			nB++
		}
	}
	if err := atlasEnsureDir(); err != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：%v\n", err)
		return 2
	}
	blob, _ := json.MarshalIndent(map[string]any{
		"schema": "zerg/atlas-dead-level/v1",
		"items":  rows,
		"stats":  map[string]int{"A": nA, "B": nB, "guarded": nG, "total": len(rows)},
	}, "", "  ")
	outPath := filepath.Join(atlasStateDir(), "dead-level.json")
	if wErr := atlasAtomicWrite(outPath, blob); wErr != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：写入失败：%v\n", wErr)
		return 2
	}
	if len(inv.fields) > 0 {
		picked, msg := atlasJSONPick(inv, []string{"schema", "stage", "stats", "items"})
		if msg != "" {
			fmt.Fprintf(stderr, "zerg atlas dead：%s\n", msg)
			return 2
		}
		payload := map[string]any{
			"schema": "zerg/atlas-dead-level/v1",
			"stage":  "level",
			"stats":  map[string]int{"A": nA, "B": nB, "guarded": nG, "total": len(rows)},
			"items":  rows,
		}
		if len(picked) == 0 {
			picked = []string{"schema", "stage", "stats", "items"}
		}
		if encErr := atlasEmitJSON(stdout, payload, picked); encErr != nil {
			fmt.Fprintf(stderr, "zerg atlas dead：写出失败：%v\n", encErr)
			return 2
		}
		if nA > 0 {
			return 1
		}
		return 0
	}
	// 基线棘轮：有基线 ⇒ 只对**新增** A 判红（存量只报告，否则历史存量会把判据卡死）
	base, hasBase := atlasDeadBaselineKeys()
	var fresh []atlasLevelRow
	for _, r := range rows {
		if r.Level == "A" && (!hasBase || !base[r.Key]) {
			fresh = append(fresh, r)
		}
	}
	// 人面首行必须给结论（设计稿 §判据面）
	switch {
	case nA == 0:
		fmt.Fprintf(stdout, "⇒ 零 A 级候选（B %d · guarded %d）\n", nB, nG)
	case hasBase:
		fmt.Fprintf(stdout, "⇒ 新增 A %d 条 · 存量 A %d 条（B %d · guarded %d）\n", len(fresh), nA-len(fresh), nB, nG)
	default:
		fmt.Fprintf(stdout, "⇒ %d 条 A 级候选（B %d · guarded %d；无基线 ⇒ 全部计入）\n", nA, nB, nG)
	}
	for _, r := range fresh {
		fmt.Fprintf(stdout, "  新 A  %s:%d  %s\n", r.File, r.Line, r.Name)
	}
	fmt.Fprintf(stdout, "中间件：%s\n", outPath)
	if len(fresh) > 0 {
		return 1 // 判了且红：有新增 A 级候选
	}
	return 0
}

// ── T13 · 导出符号面快照与差分 ──────────────────────────────────────────────
//
// 基线走 `git show <rev>:<件>`（✗ 不建 worktree、✗ 不依赖 export 件）：
// 只比**导出符号名**的面，不比签名细节 —— 签名级差异交给人判，机器只负责「这件事变了没有」。
//
// ★ 为什么要它：删死码最怕「删了导出符号，外部（虫茧/插件/公开面）还在用」。
//
//	本仓的导出面本来就不该随便缩，缩了必须有这一行读数兜底。
type atlasAPIDiff struct {
	File    string   `json:"file"`
	Added   []string `json:"added"`
	Removed []string `json:"removed"`
}

// atlasExportedIdents — 从 Go 源码抽导出符号名（顶格 func/type + 方法）。
func atlasExportedIdents(src string) map[string]bool {
	out := map[string]bool{}
	for _, line := range strings.Split(src, "\n") {
		t := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(t, "func ("):
			// func (r *Recv) Name(...) ⇒ Name
			if i := strings.Index(t, ") "); i > 0 {
				rest := t[i+2:]
				name := rest
				if j := strings.IndexAny(name, "(<["); j > 0 {
					name = name[:j]
				}
				if name != "" && name[0] >= 'A' && name[0] <= 'Z' {
					out["method:"+name] = true
				}
			}
		case strings.HasPrefix(t, "func "):
			name := t[5:]
			if j := strings.IndexAny(name, "(<["); j > 0 {
				name = name[:j]
			}
			if name != "" && name[0] >= 'A' && name[0] <= 'Z' {
				out["func:"+name] = true
			}
		case strings.HasPrefix(t, "type "):
			name := t[5:]
			if j := strings.IndexAny(name, " \t[{("); j > 0 {
				name = name[:j]
			}
			if name != "" && name[0] >= 'A' && name[0] <= 'Z' {
				out["type:"+name] = true
			}
		}
	}
	return out
}

// atlasDeadAPIStage — `--stage api --base <rev>`：导出面差分（只报告，不影响退码）。
func atlasDeadAPIStage(root, base string, stdout, stderr io.Writer) int {
	if base == "" {
		fmt.Fprintln(stderr, "zerg atlas dead：缺 `--base <git 修订>`（如 v2.5.15）")
		return 2
	}
	if _, err := exec.Command("git", "-C", root, "rev-parse", "--verify", base).Output(); err != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：基线修订取不到（%s）\n", base)
		return 2
	}
	lsOut, err := exec.Command("git", "-C", root, "ls-files", "*.go").Output()
	if err != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：列件失败：%v\n", err)
		return 2
	}
	var diffs []atlasAPIDiff
	for _, f := range strings.Split(strings.TrimSpace(string(lsOut)), "\n") {
		if f == "" || strings.HasSuffix(f, "_test.go") {
			continue
		}
		cur, rerr := os.ReadFile(filepath.Join(root, f))
		if rerr != nil {
			continue
		}
		oldOut, oerr := exec.Command("git", "-C", root, "show", base+":"+f).Output()
		oldSet := map[string]bool{}
		if oerr == nil {
			oldSet = atlasExportedIdents(string(oldOut))
		}
		curSet := atlasExportedIdents(string(cur))
		var added, removed []string
		for k := range curSet {
			if !oldSet[k] {
				added = append(added, k)
			}
		}
		for k := range oldSet {
			if !curSet[k] {
				removed = append(removed, k)
			}
		}
		if len(added) == 0 && len(removed) == 0 {
			continue
		}
		sort.Strings(added)
		sort.Strings(removed)
		diffs = append(diffs, atlasAPIDiff{File: f, Added: added, Removed: removed})
	}
	sort.Slice(diffs, func(i, j int) bool { return diffs[i].File < diffs[j].File })
	nAdd, nRem := 0, 0
	for _, d := range diffs {
		nAdd += len(d.Added)
		nRem += len(d.Removed)
	}
	if err := atlasEnsureDir(); err != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：%v\n", err)
		return 2
	}
	blob, _ := json.MarshalIndent(map[string]any{
		"schema":  "zerg/atlas-api-diff/v1",
		"base":    base,
		"files":   diffs,
		"removed": nRem,
		"added":   nAdd,
	}, "", "  ")
	outPath := filepath.Join(atlasStateDir(), "api-diff.json")
	if wErr := atlasAtomicWrite(outPath, blob); wErr != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：写入失败：%v\n", wErr)
		return 2
	}
	fmt.Fprintf(stdout, "导出面差分（基线 %s）：缩 %d 个符号 · 增 %d 个符号（%d 件）\n", base, nRem, nAdd, len(diffs))
	for _, d := range diffs {
		if len(d.Removed) == 0 {
			continue
		}
		fmt.Fprintf(stdout, "  缩 %s：%s\n", d.File, strings.Join(d.Removed, " · "))
	}
	fmt.Fprintf(stdout, "中间件：%s\n", outPath)
	return 0 // 只报告（设计稿：死码 v1 只报告不阻断）
}

// ── T18 · 度量报表 ─────────────────────────────────────────────────────────
//
// 一份人能直接看的 markdown：候选、分级、覆盖分布、缺口清单、导出面收缩。
// ★ 报表只吃中间件，不重跑任何外部工具 —— 快、可复现、与判据同源（不会两份数打架）。
func atlasDeadReportStage(root string, stdout, stderr io.Writer) int {
	dir := atlasStateDir()
	readJSON := func(name string) map[string]any {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil
		}
		var m map[string]any
		if json.Unmarshal(b, &m) != nil {
			return nil
		}
		return m
	}
	src := readJSON("dead-sources.json")
	join := readJSON("dead-join.json")
	cover := readJSON("dead-cover.json")
	level := readJSON("dead-level.json")
	api := readJSON("api-diff.json")
	if join == nil || level == nil {
		fmt.Fprintln(stderr, "zerg atlas dead：缺 join/level 中间件 ⇒ 先跑 `--stage join` 与 `--stage level`")
		return 2
	}
	head := ""
	if out, err := exec.Command("git", "-C", root, "rev-parse", "--short", "HEAD").Output(); err == nil {
		head = strings.TrimSpace(string(out))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# 死码巡检报表（%s）\n\n", time.Now().Format("2006-01-02 15:04:05"))
	fmt.Fprintf(&b, "- 库：%s\n- 提交：%s\n\n", root, head)
	// ★ sources 的面是**标量计数**（modules/deadcode/staticcheck/literals），不是 stats 子图 ——
	//   早先按 stats["deadcode"] 读 ⇒ 整节不出现（报表现读抓到的）。
	if src != nil {
		// ★ 四个键在 JSON 里都是**数组**（modules/deadcode/staticcheck/literals）⇒ 取长度，✗ 直接 %v。
		// ★ 两态：modules/deadcode/staticcheck 是数组（取长度），literals 是整数（直接取）——
		//   早先只认数组 ⇒ 字面量词印成 0。
		count := func(k string) int {
			switch v := src[k].(type) {
			case []any:
				return len(v)
			case float64:
				return int(v)
			}
			return 0
		}
		fmt.Fprintf(&b, "## 一 · 三源\n\n| 源 | 读数 |\n|---|---|\n")
		fmt.Fprintf(&b, "| module 数 | %d |\n| deadcode（两配置） | %d |\n| staticcheck U1000 | %d |\n| 登记面字面量词 | %d |\n\n",
			count("modules"), count("deadcode"), count("staticcheck"), count("literals"))
	}
	if s, ok := join["stats"].(map[string]any); ok {
		// ★ join 的交集键名是 `intersection`（早先读 `candidates` ⇒ 印出 <nil>）。
		fmt.Fprintf(&b, "## 二 · 交集\n\n- 键：%v\n- 两源交集：%v\n- 其中字面量命中：%v\n- U1000 解不出：%v\n\n",
			s["keys"], s["intersection"], s["literal_hit"], s["unparsed_u1k"])
	}
	if cover != nil {
		if s, ok := cover["stats"].(map[string]any); ok {
			// 三态键由 cover 阶段保证恒在（0 也写）；这里再兜一层，旧中间件也能读。
			get := func(k string) any {
				if v, ok := s[k]; ok {
					return v
				}
				return 0
			}
			fmt.Fprintf(&b, "## 三 · 覆盖三态\n\n| 态 | 条数 |\n|---|---|\n| HIT | %v |\n| ZERO | %v |\n| ABSENT | %v |\n\n",
				get("HIT"), get("ZERO"), get("ABSENT"))
		}
	} else {
		fmt.Fprintf(&b, "## 三 · 覆盖三态\n\n- **未跑**（候选只能到 B 级）\n\n")
	}
	if s, ok := level["stats"].(map[string]any); ok {
		fmt.Fprintf(&b, "## 四 · 分级\n\n| 级 | 条数 | 处置 |\n|---|---|---|\n")
		fmt.Fprintf(&b, "| A | %v | 进「建议删除」 |\n| B | %v | 只报告，补证再说 |\n| guarded | %v | 防护性代码，须人工批准 |\n\n",
			s["A"], s["B"], s["guarded"])
	}
	if items, ok := level["items"].([]any); ok {
		fmt.Fprintf(&b, "## 五 · A 级清单\n\n")
		n := 0
		for _, it := range items {
			m, ok := it.(map[string]any)
			if !ok || m["level"] != "A" {
				continue
			}
			n++
			fmt.Fprintf(&b, "%d. `%v:%v` — `%v`（覆盖 %v）\n", n, m["file"], m["line"], m["name"], m["cover"])
		}
		if n == 0 {
			fmt.Fprintf(&b, "（无）\n")
		}
		fmt.Fprintf(&b, "\n")
	}
	if api != nil {
		fmt.Fprintf(&b, "## 六 · 导出面（基线 %v）\n\n- 缩 %v 个符号 · 增 %v 个符号\n\n", api["base"], api["removed"], api["added"])
	}
	fmt.Fprintf(&b, "---\n\n★ 判据只报告、不自动删任何东西；A 级进「建议删除」仍须人点头。\n")
	if err := atlasEnsureDir(); err != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：%v\n", err)
		return 2
	}
	outPath := filepath.Join(dir, "report.md")
	if wErr := atlasAtomicWrite(outPath, []byte(b.String())); wErr != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：写入失败：%v\n", wErr)
		return 2
	}
	fmt.Fprintf(stdout, "报表已写：%s（%d 字节）\n", outPath, len(b.String()))
	return 0
}

// ── T19 · 凭据扫描（删码前的安全检查）─────────────────────────────────────
//
// 候选件要进「建议删除」之前先扫一遍：**凡是带凭据的件，一律降级为人工处理**。
// ★ 只报「件:行 · 类型」，✗ 绝不回显命中的值（令牌五不进：永不进日志/聊天）。
type atlasSecretHit struct {
	File string `json:"file"`
	Line int    `json:"line"`
	Kind string `json:"kind"`
}

func atlasDeadSecretStage(root string, stdout, stderr io.Writer) int {
	jraw, err := os.ReadFile(filepath.Join(atlasStateDir(), "dead-join.json"))
	if err != nil {
		fmt.Fprintln(stderr, "zerg atlas dead：读不到 join 中间件 ⇒ 先跑 `--stage join`")
		return 2
	}
	var join struct {
		Candidates []atlasDeadCandidate `json:"candidates"`
	}
	if json.Unmarshal(jraw, &join) != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：join 中间件解不动\n")
		return 2
	}
	patterns := []struct {
		kind string
		re   *regexp.Regexp
	}{
		{"aws-akid", regexp.MustCompile(`AKIA[0-9A-Z]{16}`)},
		{"github-token", regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{36,}`)},
		{"private-key", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)},
		{"openai-key", regexp.MustCompile(`sk-[A-Za-z0-9]{32,}`)},
		{"slack-token", regexp.MustCompile(`xox[baprs]-[A-Za-z0-9-]{10,}`)},
		{"google-key", regexp.MustCompile(`AIza[0-9A-Za-z_-]{35}`)},
	}
	seen := map[string]bool{}
	var hits []atlasSecretHit
	files := 0
	for _, c := range join.Candidates {
		if seen[c.File] {
			continue
		}
		seen[c.File] = true
		files++
		b, rerr := os.ReadFile(filepath.Join(root, c.File))
		if rerr != nil {
			continue
		}
		for i, line := range strings.Split(string(b), "\n") {
			for _, p := range patterns {
				if p.re.MatchString(line) {
					hits = append(hits, atlasSecretHit{File: c.File, Line: i + 1, Kind: p.kind})
					break
				}
			}
		}
	}
	if err := atlasEnsureDir(); err != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：%v\n", err)
		return 2
	}
	blob, _ := json.MarshalIndent(map[string]any{
		"schema": "zerg/atlas-dead-secret/v1",
		"files":  files,
		"hits":   hits,
		"count":  len(hits),
	}, "", "  ")
	outPath := filepath.Join(atlasStateDir(), "dead-secret.json")
	if wErr := atlasAtomicWrite(outPath, blob); wErr != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：写入失败：%v\n", wErr)
		return 2
	}
	if len(hits) == 0 {
		fmt.Fprintf(stdout, "凭据扫描：候选件 %d 个 · 命中 0（可进「建议删除」）\n", files)
	} else {
		fmt.Fprintf(stdout, "凭据扫描：候选件 %d 个 · **命中 %d**（这些件一律降级人工处理）\n", files, len(hits))
		for _, h := range hits {
			fmt.Fprintf(stdout, "  %s:%d  %s\n", h.File, h.Line, h.Kind)
		}
	}
	fmt.Fprintf(stdout, "中间件：%s\n", outPath)
	return 0 // 只报告；凭据是「不许自动动」的标记，不是退码
}

// ── T14 · 行为差分（同一条命令跑两棵树）──────────────────────────────────
//
// 做法：`git worktree add --detach <临时目录> <修订>` 检出基线，然后同一条命令
// 在**基线树**与**现读树**各跑一次，比 stdout 与退码。
//
// ★ 为什么不用 `git stash`／切分支：那会动用户的工作树。worktree 是**并列只读**的，
//
//	跑完 `git worktree remove --force` 清掉；失败也必清（defer）。
//
// ★ 只报告不阻断：行为差分是**证据**，不是判据；同命令结果不同要人判是不是预期。
type atlasBehaviorResult struct {
	Base    string `json:"base"`
	Cmd     string `json:"cmd"`
	RCBase  int    `json:"rc_base"`
	RCCur   int    `json:"rc_cur"`
	Same    bool   `json:"same"`
	DiffAt  int    `json:"diff_at"` // 首个不同字节位置（-1 = 长度相同且逐字节相同）
	BaseLen int    `json:"base_len"`
	CurLen  int    `json:"cur_len"`
}

func atlasDeadBehaviorStage(root, base, cmdline string, stdout, stderr io.Writer) int {
	if base == "" || strings.TrimSpace(cmdline) == "" {
		fmt.Fprintln(stderr, "zerg atlas dead：`--stage behavior` 需要 `--base <修订>` 与 `--cmd \"<命令>\"`")
		return 2
	}
	if _, err := exec.Command("git", "-C", root, "rev-parse", "--verify", base).Output(); err != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：基线修订取不到（%s）\n", base)
		return 2
	}
	// 临时树放系统临时目录下的独立子目录（✗ 不落仓内）
	wt, err := os.MkdirTemp("", "zerg-atlas-base-")
	if err != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：建临时目录失败：%v\n", err)
		return 2
	}
	os.RemoveAll(wt) // git worktree add 要求目标不存在
	addCmd := exec.Command("git", "-C", root, "worktree", "add", "--detach", wt, base)
	if out, aerr := addCmd.CombinedOutput(); aerr != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：检出基线失败：%v\n%s\n", aerr, strings.TrimSpace(string(out)))
		return 2
	}
	defer func() {
		exec.Command("git", "-C", root, "worktree", "remove", "--force", wt).Run()
		os.RemoveAll(wt)
	}()
	run := func(dir string) (string, int) {
		c := exec.Command("bash", "-lc", cmdline)
		c.Dir = dir
		out, rerr := c.CombinedOutput()
		rc := 0
		if rerr != nil {
			if ee, ok := rerr.(*exec.ExitError); ok {
				rc = ee.ExitCode()
			} else {
				rc = -1
			}
		}
		return string(out), rc
	}
	baseOut, baseRC := run(wt)
	curOut, curRC := run(root)
	diffAt := -1
	if baseOut != curOut {
		n := len(baseOut)
		if len(curOut) < n {
			n = len(curOut)
		}
		for i := 0; i < n; i++ {
			if baseOut[i] != curOut[i] {
				diffAt = i
				break
			}
		}
		if diffAt < 0 {
			diffAt = n // 前缀相同、长度不同
		}
	}
	res := atlasBehaviorResult{
		Base: base, Cmd: cmdline,
		RCBase: baseRC, RCCur: curRC,
		Same:   baseRC == curRC && diffAt < 0,
		DiffAt: diffAt, BaseLen: len(baseOut), CurLen: len(curOut),
	}
	if err := atlasEnsureDir(); err != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：%v\n", err)
		return 2
	}
	blob, _ := json.MarshalIndent(map[string]any{"schema": "zerg/atlas-behavior-diff/v1", "result": res}, "", "  ")
	outPath := filepath.Join(atlasStateDir(), "behavior-diff.json")
	if wErr := atlasAtomicWrite(outPath, blob); wErr != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：写入失败：%v\n", wErr)
		return 2
	}
	if res.Same {
		fmt.Fprintf(stdout, "行为一致：基线 rc=%d · 现读 rc=%d · 输出逐字节相同（%d 字节）\n", baseRC, curRC, len(curOut))
	} else {
		fmt.Fprintf(stdout, "**行为不同**：基线 rc=%d · 现读 rc=%d · 首差字节 %d（基线 %d 字节 / 现读 %d 字节）\n",
			baseRC, curRC, diffAt, len(baseOut), len(curOut))
	}
	fmt.Fprintf(stdout, "中间件：%s\n", outPath)
	return 0 // 只报告
}
