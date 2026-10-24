package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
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
	if err := run("-o", "--no-filename", "-I", "-g", "*.go", `"[A-Za-z_][A-Za-z0-9_]{2,}"`); err != nil {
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
	if stage != "sources" && stage != "join" && stage != "cover" {
		fmt.Fprintf(stderr, "zerg atlas dead：阶段 %q 尚未实现（本版有 sources / join / cover；api/level 见 B2 后续任务）\n", stage)
		return 2
	}

	root, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：取当前目录失败：%v\n", err)
		return 2
	}
	if stage == "join" {
		return atlasDeadJoinStage(root, stdout, stderr)
	}
	if stage == "cover" {
		return atlasDeadCoverStage(root, strings.TrimSpace(inv.flagVal("--profile")), stdout, stderr)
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
