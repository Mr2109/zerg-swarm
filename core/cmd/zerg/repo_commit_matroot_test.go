// repo_commit_matroot_test.go —— 物化树**泄漏**五成因的判据件（内部测试包：要够得着登记位 / 扫描面）。
//
// 冻的判据（逐条对应"泄漏单"的验收面）：
//
//	① **登记窗口**：`materializeInto` 在 `fill` **全程**都已登记（旧形态是 fill 跑完、返回之后才登记
//	   ⇒ checkout-index 那段（实测 3s–6m58s）是裸窗口）。正控 = fill 里读得到登记；负控 = 旧顺序会被判出来。
//	② **失败面就地回收**：fill 出错 ⇒ 半棵树与登记都不许留。
//	③ **reaper 认前缀 + 只删"过窗 ∧ 无活 pid"**：
//	   负控一 = 活 pid 的假树**必须拒删**（真实存在的一棵，甚至过窗也不许碰）；
//	   负控二 = 过窗 + 无活 pid ⇒ 才删；未过窗 ⇒ 留。
//	④ **计划件与 reaper 同源**：`printMatTreePlan` 说"将删 N 棵" ⇔ `scanMatTrees` 判 deletable 的棵数。
package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// matTestScratch —— 每格一套隔离盘面：`ZERG_TMP_ROOT` 指到临时根（旁挂声明件与扫描面都在它下面），
// 返回"仓根"（父目录里有兄弟树的那格，正是 `filepath.Dir(root)` 落点）。
func matTestScratch(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("ZERG_TMP_ROOT", tmp)
	t.Setenv("ZERG_MAT_TREE_TTL", "")
	base := filepath.Join(tmp, "parent")
	root := filepath.Join(base, "repo")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

// matTestFakeTree —— 在仓同级造一棵假物化树，可指定 mtime 与旁挂 pid（0 = 不写声明件）。
func matTestFakeTree(t *testing.T, root, name string, age time.Duration, pid int) string {
	t.Helper()
	p := filepath.Join(filepath.Dir(root), matRootPrefix+name)
	if err := os.MkdirAll(filepath.Join(p, "core"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p, "core", "a.go"), []byte("package core\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if age > 0 {
		ts := time.Now().Add(-age)
		if err := os.Chtimes(p, ts, ts); err != nil {
			t.Fatal(err)
		}
	}
	if pid > 0 {
		if err := os.MkdirAll(matRootClaimsDir(), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(matRootClaimPath(p), []byte(strconv.Itoa(pid)+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

// matTestDeadPID —— 起一个进程、拿它的 pid、再把它打死 ⇒ 一个"确定死掉"的 pid。
func matTestDeadPID(t *testing.T) int {
	t.Helper()
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	_ = cmd.Process.Kill()
	_, _ = cmd.Process.Wait()
	return pid
}

// ① 登记窗口：fill 跑的那一刻**已经**登记（旧形态在这一刻还没登记）。
func TestMatRootRegisteredBeforeFill(t *testing.T) {
	root := matTestScratch(t)
	var seenDuringFill bool
	var dirDuringFill string
	dir, err := materializeInto(root, func(d string) error {
		dirDuringFill = d
		seenDuringFill = matRootRegistered(d)
		// 旁挂声明件也要在窗口内就有（别的进程据此拒删）
		if _, stErr := os.Stat(matRootClaimPath(d)); stErr != nil {
			t.Errorf("窗口内没有旁挂声明件：%v", stErr)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("materializeInto：%v", err)
	}
	if !seenDuringFill {
		t.Fatal("fill 期间**未登记** ⇒ ① 的登记窗口没关上（旧病复发）")
	}
	if dir != dirDuringFill {
		t.Fatalf("返回的树与 fill 收到的不是同一棵：%q vs %q", dir, dirDuringFill)
	}
	if !matRootRegistered(dir) {
		t.Fatal("fill 之后登记丢了")
	}
	// 收口：与生产档同一条（`defer removeActiveMaterialized()`）。
	removeActiveMaterialized()
	if _, stErr := os.Stat(dir); !os.IsNotExist(stErr) {
		t.Fatalf("收口没回收物化树（盘上还留着 %s）", dir)
	}
	if matRootRegistered(dir) {
		t.Fatal("收口后登记位没清")
	}
	if _, stErr := os.Stat(matRootClaimPath(dir)); !os.IsNotExist(stErr) {
		t.Fatalf("收口后旁挂声明件没清：%s", matRootClaimPath(dir))
	}
}

// ② 失败面：fill 出错 ⇒ 半棵树 + 登记 + 声明件一并不留。
func TestMatRootFillFailureLeavesNothing(t *testing.T) {
	root := matTestScratch(t)
	dir, err := materializeInto(root, func(d string) error {
		if werr := os.WriteFile(filepath.Join(d, "half.go"), []byte("x"), 0o644); werr != nil {
			t.Fatal(werr)
		}
		return os.ErrPermission // 半途出错
	})
	if err == nil {
		t.Fatal("fill 出错必须冒泡（同旧形态：物化失败 ⇒ 调用方按不给结论处置）")
	}
	if dir != "" {
		t.Fatalf("失败不许返回树路径：%q", dir)
	}
	ents, rerr := os.ReadDir(filepath.Dir(root))
	if rerr != nil {
		t.Fatal(rerr)
	}
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), matRootPrefix) {
			t.Fatalf("失败面漏了半棵树：%s", e.Name())
		}
	}
	if len(activeMatRoots) != 0 {
		t.Fatalf("失败面漏了登记：%v", activeMatRoots)
	}
}

// ① 正控（真 git）：真物化一棵 ⇒ 收口后仓同级零残留。
func TestMaterializeIndexCleansWithRealRepo(t *testing.T) {
	root := matTestScratch(t)
	for _, args := range [][]string{
		{"init", "-q"},
		{"-c", "user.name=t", "-c", "user.email=t@e.invalid", "add", "-A"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v：%v（%s）", args, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", root, "add", "-A").CombinedOutput(); err != nil {
		t.Fatalf("git add：%v（%s）", err, out)
	}
	dir, err := materializeIndex(root)
	if err != nil {
		t.Fatalf("物化索引：%v", err)
	}
	if _, stErr := os.Stat(filepath.Join(dir, "a.go")); stErr != nil {
		t.Fatalf("物化树里该有索引里的件：%v", stErr)
	}
	if !matRootRegistered(dir) {
		t.Fatal("真物化没登记 ⇒ ① 窗口没过")
	}
	removeActiveMaterialized()
	ents, _ := os.ReadDir(filepath.Dir(root))
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), matRootPrefix) {
			t.Fatalf("收口后仓同级还留着物化树：%s", e.Name())
		}
	}
}

// ③ 负控一：**活 pid** 的假树 ⇒ 必须拒删（哪怕早过了窗）。
func TestReapRefusesLivePIDTree(t *testing.T) {
	root := matTestScratch(t)
	tree := matTestFakeTree(t, root, "live", 48*time.Hour, os.Getpid()) // 活 pid = 本进程
	ttl := time.Millisecond
	states := scanMatTrees(root, time.Now(), ttl, false)
	var found *matTreeState
	for i := range states {
		if states[i].Path == tree {
			found = &states[i]
		}
	}
	if found == nil {
		t.Fatalf("扫描面没认出这棵树（%s）：%+v", tree, states)
	}
	if found.deletable() {
		t.Fatalf("活 pid 的树被判成可删（负控一破了）：%+v", *found)
	}
	if !strings.Contains(found.KeepWhy, "活 pid") {
		t.Fatalf("保留理由该点名活 pid：%q", found.KeepWhy)
	}
	if del := reapMatTrees(root, time.Now(), ttl, nil); len(del) != 0 {
		t.Fatalf("活 pid 的树被真删了：%+v", del)
	}
	if _, err := os.Stat(tree); err != nil {
		t.Fatalf("活 pid 的树被删掉了：%v", err)
	}
}

// ③ 负控二：过窗 + 无活 pid（死 pid 声明件）⇒ 才删；未过窗 ⇒ 留。
func TestReapDeletesOnlyExpiredDeadPID(t *testing.T) {
	root := matTestScratch(t)
	old := matTestFakeTree(t, root, "old", 48*time.Hour, matTestDeadPID(t))
	fresh := matTestFakeTree(t, root, "fresh", 0, 0)
	var logb strings.Builder
	del := reapMatTrees(root, time.Now(), time.Hour, &logb)
	if len(del) != 1 || del[0].Path != old {
		t.Fatalf("该只删过窗那棵：%+v", del)
	}
	if !strings.Contains(logb.String(), "清掉陈旧物化树") || !strings.Contains(logb.String(), old) {
		t.Fatalf("清理日志行没点名：%q", logb.String())
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("过窗 + 死 pid 的树该删掉：%v", err)
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatalf("未过窗的树不许删：%v", err)
	}
}

// ③ 窗口判据的注入缝：env 压短 / 缺省 = 24h（生产口径）。
func TestMatTreeTTLEnv(t *testing.T) {
	t.Setenv("ZERG_MAT_TREE_TTL", "")
	if got := matTreeTTL(); got != repoCommitLogTTL {
		t.Fatalf("缺省窗口该是 %s，实得 %s", repoCommitLogTTL, got)
	}
	t.Setenv("ZERG_MAT_TREE_TTL", "90s")
	if got := matTreeTTL(); got != 90*time.Second {
		t.Fatalf("env 注入没生效：%s", got)
	}
	t.Setenv("ZERG_MAT_TREE_TTL", "不是时长")
	if got := matTreeTTL(); got != repoCommitLogTTL {
		t.Fatalf("坏值该回落到缺省：%s", got)
	}
}

// ④ 计划件与 reaper 同源：说"将删 N 棵"就是 N 行、且 N == 真删棵数。
func TestMatTreePlanMatchesReaper(t *testing.T) {
	root := matTestScratch(t)
	matTestFakeTree(t, root, "o1", 48*time.Hour, matTestDeadPID(t))
	matTestFakeTree(t, root, "o2", 48*time.Hour, 0)
	matTestFakeTree(t, root, "kept", 48*time.Hour, os.Getpid()) // 活 pid ⇒ 保留
	var plan strings.Builder
	printMatTreePlan(root, &plan)
	got := plan.String()
	if n := strings.Count(got, "· 将删  "); n != 2 {
		t.Fatalf("计划件该出 2 行「将删」，实得 %d：\n%s", n, got)
	}
	if !strings.Contains(got, "保留 · 活 pid") {
		t.Fatalf("活 pid 那棵该标「保留」：\n%s", got)
	}
	if !strings.Contains(got, "将删 2 棵") {
		t.Fatalf("表头棵数不符：\n%s", got)
	}
	// 计划件零删（`--dry-run` 的零副作用）
	if ents, _ := os.ReadDir(filepath.Dir(root)); len(ents) != 4 { // repo + 3 棵树
		t.Fatalf("计划件动了盘（条目数 %d）：%+v", len(ents), ents)
	}
	// 同参真删 ⇒ 棵数与计划件一致
	if del := reapMatTrees(root, time.Now(), repoCommitLogTTL, nil); len(del) != 2 {
		t.Fatalf("真删棵数与计划件不一致：%+v", del)
	}
}
