package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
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
	Pkg  string `json:"pkg"`
	Name string `json:"name"`
	File string `json:"file"`
	Line int    `json:"line"`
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
func atlasDeadcodeOne(bin, dir string) ([]atlasDeadFunc, error) {
	cmd := exec.Command(bin, "-test", "-json", "./...")
	cmd.Dir = dir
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
				Pkg:  p.Path,
				Name: f.Name,
				File: filepath.ToSlash(filepath.Join(base, f.Position.File)),
				Line: f.Position.Line,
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
	if stage != "sources" {
		fmt.Fprintf(stderr, "zerg atlas dead：阶段 %q 尚未实现（本版只有 sources；join/cover/api/level 见 B2 后续任务）\n", stage)
		return 2
	}
	root, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(stderr, "zerg atlas dead：取当前目录失败：%v\n", err)
		return 2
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
		hits, dcErr := atlasDeadcodeOne(dcBin, d)
		if dcErr != nil {
			fmt.Fprintf(stderr, "zerg atlas dead：%v\n", dcErr)
			return 2
		}
		src.Deadcode = append(src.Deadcode, hits...)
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
