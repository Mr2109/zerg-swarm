package main_test

// family_repo_objects_cli_test.go —— `zerg repo objects` 的**真二进制度**（GAP-20261102-06 对象库一格）。
//
// 四道闸：
//
//	3 TestRepoObjectsSummary        —— 松散/包内计数 + 不可达计数与字节（**有不可达仍退 0**）+ JSON 汇总一行
//	4 TestRepoObjectsUnreachableList —— 逐件清单与 `--json oid,type,bytes` 同源同序
//	5 TestRepoObjectsStaysReadOnly   —— **只读牙**：整棵 `.git` 树（路径/大小/模式/mtime）跑前跑后逐字相同
//	                                    + 不落 `.git/lost-found/`（fsck 不带 `--lost-found` 的直接证据）
//	6 TestRepoObjectsRefusals        —— 非 git 仓 2 · 不认识的位置词 2 · `--root` 两次 2 · 坏 JSON 字段 2
//
// 夹具：`gitRepo` 给一次提交，再 `git hash-object -w` 丢一件**真不可达** blob（没引用 → fsck 必报；
// 不靠 reflog 过期那种时间相关的行为）。

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// ---- 3/4/5 的共用夹具 ----

// roGitRun —— 夹具专用（**建仓/造不可达件**才写；被测命令自己绝不走这条）。
func roGitRun(t *testing.T, root string, argv ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", root}, argv...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("夹具 `git %v`：%v（%s）", argv, err, out)
	}
	return strings.TrimSpace(string(out))
}

// roDanglingBlob —— 在仓里丢一件无引用的 blob，返回 (oid, 内容字节数)。
//
// 用 `hash-object -w` 而不是 `commit + reset --hard`：后者要靠 reflog 过期才真不可达
// （fsck 默认把 reflog 当可达），时间相关 —— 夹具不能踩这个。
func roDanglingBlob(t *testing.T, root, body string) (string, int64) {
	t.Helper()
	cmd := exec.Command("git", "-C", root, "hash-object", "-w", "--stdin")
	cmd.Stdin = strings.NewReader(body)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("造不可达 blob：%v（%s）", err, out)
	}
	oid := strings.TrimSpace(string(out))
	if len(oid) != 40 && len(oid) != 64 {
		t.Fatalf("hash-object 给了非 oid：%q", oid)
	}
	return oid, int64(len(body))
}

// roRun —— 跑被测二进制：**不注入 ZERG_REPO**（非 git 那一道要靠 dir 自己说话）。
func roRun(t *testing.T, bin, dir string, argv ...string) (int, string, string) {
	t.Helper()
	cmd := exec.Command(bin, argv...)
	env := make([]string, 0, len(os.Environ()))
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "ZERG_REPO=") || strings.HasPrefix(kv, "ZERG_REPO_ROOT=") {
			continue
		}
		env = append(env, kv)
	}
	cmd.Env = env
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader("")
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	rc := 0
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			rc = ee.ExitCode()
		} else {
			t.Fatalf("跑 %s %v：%v", bin, argv, err)
		}
	}
	return rc, out.String(), errb.String()
}

// roSnapshot —— `.git` 全树指纹（相对路径 → 大小:模式:mtime）。只读牙就靠它逐字对拍。
func roSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	snap := map[string]string{}
	err := filepath.Walk(filepath.Join(root, ".git"), func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		snap[rel] = strconv.FormatInt(fi.Size(), 10) + ":" + fi.Mode().String() + ":" + strconv.FormatInt(fi.ModTime().UnixNano(), 10)
		return nil
	})
	if err != nil {
		t.Fatalf("抓 `.git` 指纹：%v", err)
	}
	return snap
}

func roDiffSnap(t *testing.T, before, after map[string]string) {
	t.Helper()
	var diff []string
	for k, v := range after {
		if b, ok := before[k]; !ok {
			diff = append(diff, "+"+k+"（跑后新增）")
		} else if b != v {
			diff = append(diff, "~"+k+"（"+b+" → "+v+"）")
		}
	}
	for k := range before {
		if _, ok := after[k]; !ok {
			diff = append(diff, "-"+k+"（跑后消失）")
		}
	}
	sort.Strings(diff)
	if len(diff) > 0 {
		t.Fatalf("命令写了 `.git`（只读牙破了 · %d 处）：\n%s", len(diff), strings.Join(diff, "\n"))
	}
}

// ---- 3：汇总档 ----

func TestRepoObjectsSummary(t *testing.T) {
	bin := zergBinaryFromSource(t)
	root := gitRepo(t)
	body := strings.Repeat("unreachable-payload-", 512) // 10 KiB 级
	oid, n := roDanglingBlob(t, root, body)

	rc, out, errb := roRun(t, bin, root, "repo", "objects")
	if rc != 0 {
		t.Fatalf("有不可达对象也应当退 0（状态不是错），实得 rc=%d\nstdout=%s\nstderr=%s", rc, out, errb)
	}
	for _, want := range []string{
		"1) 对象库：",                    // 顶层两格都在
		"2) 不可达：",                    // 主判据
		strconv.Itoa(int(n)) + " 字节", // 字节数是**内容字节**且与本件一致
		"3) 按类型：blob 1",
		"5) 结论：不可达 1 个",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("汇总档缺 %q：\n%s", want, out)
		}
	}
	if strings.Contains(out, "判不了（") {
		t.Fatalf("对象库读到了却出「判不了」：\n%s", out)
	}
	if !strings.Contains(out, oid) {
		t.Fatalf("最大 10 件里应当有刚丢的那件 %s：\n%s", oid, out)
	}

	// JSON 汇总：单行 · 字段齐 · 与字段表同名
	rc, out, errb = roRun(t, bin, root, "repo", "objects", "--json", "unreachable,unreachable_bytes,by_type,verdict")
	if rc != 0 {
		t.Fatalf("`--json` rc=%d：%s", rc, errb)
	}
	var env struct {
		Kind  string           `json:"kind"`
		Items []map[string]any `json:"items"`
		Meta  map[string]any   `json:"meta"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("`--json` 不是合法 JSON：%v\n%s", err, out)
	}
	if env.Kind != "RepoObjects" {
		t.Fatalf("kind 应为 RepoObjects：%q", env.Kind)
	}
	if len(env.Items) != 1 {
		t.Fatalf("汇总档应当只有一行，实得 %d 行", len(env.Items))
	}
	if got, _ := env.Items[0]["unreachable"].(string); got != "1" {
		t.Fatalf("JSON unreachable 应为 \"1\"：%v", env.Items[0])
	}
	if got, _ := env.Items[0]["unreachable_bytes"].(string); got != strconv.FormatInt(n, 10) {
		t.Fatalf("JSON unreachable_bytes 应为 %d：%v", n, env.Items[0])
	}
	if _, ok := env.Items[0]["verdict"]; !ok {
		t.Fatalf("JSON 汇总结论行缺失：%v", env.Items[0])
	}
}

// ---- 4：逐件清单档 ----

func TestRepoObjectsUnreachableList(t *testing.T) {
	bin := zergBinaryFromSource(t)
	root := gitRepo(t)
	oid, n := roDanglingBlob(t, root, strings.Repeat("z", 777))

	rc, out, errb := roRun(t, bin, root, "repo", "objects", "unreachable")
	if rc != 0 {
		t.Fatalf("清单档 rc=%d：%s", rc, errb)
	}
	if !strings.Contains(out, "4) 清单（1 件 · 字节降序）") {
		t.Fatalf("清单档没给清单格：\n%s", out)
	}
	if !strings.Contains(out, "   "+oid+" blob 777 字节") {
		t.Fatalf("清单里没有 %s blob 777 字节：\n%s", oid, out)
	}

	// JSON 逐件：每件一行 · oid/type/bytes 齐 · meta 带汇总（两档同源）
	rc, out, errb = roRun(t, bin, root, "repo", "objects", "unreachable", "--json", "oid,type,bytes")
	if rc != 0 {
		t.Fatalf("清单 `--json` rc=%d：%s", rc, errb)
	}
	var env struct {
		Items []struct {
			Oid   string `json:"oid"`
			Typ   string `json:"type"`
			Bytes string `json:"bytes"`
		} `json:"items"`
		Meta map[string]any `json:"meta"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("清单 `--json` 不是合法 JSON：%v\n%s", err, out)
	}
	if len(env.Items) != 1 || env.Items[0].Oid != oid || env.Items[0].Bytes != "777" {
		t.Fatalf("清单 `--json` 行不对：%+v", env.Items)
	}
	if got, ok := env.Meta["unreachable_bytes"].(float64); !ok || int64(got) != n {
		t.Fatalf("meta 里应带不可达字节合计 %d：%v", n, env.Meta)
	}
}

// ---- 5：只读牙（本缺口最要命的一条）----

func TestRepoObjectsStaysReadOnly(t *testing.T) {
	bin := zergBinaryFromSource(t)
	root := gitRepo(t)
	roDanglingBlob(t, root, strings.Repeat("readonly-", 100))
	roGitRun(t, root, "status", "--porcelain") // 让 index 的 stat 缓存先稳定下来

	before := roSnapshot(t, root)
	for _, argv := range [][]string{
		{"repo", "objects"},
		{"repo", "objects", "unreachable"},
		{"repo", "objects", "--json", "unreachable,unreachable_bytes"},
		{"repo", "objects", "unreachable", "--json", "oid,bytes"},
	} {
		if rc, out, errb := roRun(t, bin, root, argv...); rc != 0 {
			t.Fatalf("%v rc=%d：%s%s", argv, rc, out, errb)
		}
	}
	after := roSnapshot(t, root)
	roDiffSnap(t, before, after)

	// `fsck` 只要带 `--lost-found` 就会建这个目录 —— 本命令不带的硬证据。
	if _, err := os.Stat(filepath.Join(root, ".git", "lost-found")); !os.IsNotExist(err) {
		t.Fatalf("落了 `.git/lost-found/`（fsck 写盘了）：%v", err)
	}
	// 也不许动工作树。
	if got := roGitRun(t, root, "status", "--porcelain"); got != "" {
		t.Fatalf("工作树被动了：%q", got)
	}
}

// ---- 6：拒法（三态退码里的 2）----

func TestRepoObjectsRefusals(t *testing.T) {
	bin := zergBinaryFromSource(t)

	// 非 git 目录：不编造「零不可达」。
	dir := t.TempDir()
	rc, out, errb := roRun(t, bin, dir, "repo", "objects")
	if rc != 2 {
		t.Fatalf("非 git 目录应退 2，实得 %d\n%s%s", rc, out, errb)
	}
	if strings.Contains(out, "不可达") || strings.Contains(out, "无不可达") {
		t.Fatalf("非 git 目录不该给任何对象结论：\n%s", out)
	}

	root := gitRepo(t)
	// 不认识的位置词：不静默当汇总跑。
	rc, out, errb = roRun(t, bin, root, "repo", "objects", "dangling")
	if rc != 2 || !strings.Contains(errb, "不认识的位置词") {
		t.Fatalf("坏位置词应退 2 且点名，实得 rc=%d\n%s%s", rc, out, errb)
	}
	// `--root` 两次：一次只体一仓。
	rc, out, errb = roRun(t, bin, root, "repo", "objects", "--root", root, "--root", root)
	if rc != 2 || !strings.Contains(errb, "只体检一仓") {
		t.Fatalf("`--root` 两次应退 2 且点名，实得 rc=%d\n%s%s", rc, out, errb)
	}
	// `--json` 不认识的字段：拒，不悄悄忽略。
	rc, _, errb = roRun(t, bin, root, "repo", "objects", "--json", "no_such_field")
	if rc != 2 {
		t.Fatalf("`--json no_such_field` 应退 2，实得 %d：%s", rc, errb)
	}
}
