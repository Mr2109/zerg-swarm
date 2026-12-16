package blob

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var seedSalt int

func seed(t *testing.T, s *Store, n int) []string {
	t.Helper()
	seedSalt++
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		r, err := s.PutBytes([]byte(fmt.Sprintf("blob-%d-%d-%s", seedSalt, i, strings.Repeat("x", 8))))
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, r.SHA)
	}
	return out
}

// 正控（3c 的硬判据）：100 个 sha ⇒ 挂载点仍为 1；每件与 CAS 同 inode（零拷贝）。
func TestFarmOneHundredShasOneMount(t *testing.T) {
	s := newStore(t)
	f, err := NewFarm(t.TempDir(), s)
	if err != nil {
		t.Fatal(err)
	}
	shas := seed(t, s, 100)
	t0 := time.Now()
	res, err := f.BuildView("app", shas)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("建视图 100 件：%d ms · links=%d copied=%d swap=%.3f ms", time.Since(t0).Milliseconds(), res.Links, res.Copied, res.SwapMS)
	if res.Links != 100 || res.Copied != 0 {
		t.Fatalf("links=%d copied=%d（要 100/0）", res.Links, res.Copied)
	}
	plan, err := f.PlanVisibility([]string{"app"})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Mounts) != 1 {
		t.Fatalf("挂载点 %d 个（要 1）", len(plan.Mounts))
	}
	if plan.Mounts[0].Inner != "/data/app" || !plan.Mounts[0].RO {
		t.Fatalf("挂载落点不对：%+v", plan.Mounts[0])
	}
	// 同一 inode：视图里没有 copy。
	cas, _ := s.ObjectPath(shas[0])
	vi, _ := os.Stat(cas)
	vj, _ := os.Stat(filepath.Join(f.ViewPath("app"), shas[0]))
	if !os.SameFile(vi, vj) {
		t.Fatal("视图件与 CAS 不是同一 inode（退化成了 copy？）")
	}
	// nlink = CAS + 视图 = 2。
	st, _ := s.Stat(shas[0])
	if st.Nlink != 2 {
		t.Fatalf("nlink=%d（要 2）", st.Nlink)
	}
	// 读完能取回原字节。
	b, err := os.ReadFile(filepath.Join(f.ViewPath("app"), shas[1]))
	if err != nil || len(b) == 0 {
		t.Fatalf("视图读失败：%v", err)
	}
}

// 边界：重建视图把某件摘掉 ⇒ 该件 nlink 回到 1、视图里消失（GC 才可能收它）。
func TestFarmRebuildDrops(t *testing.T) {
	s := newStore(t)
	f, _ := NewFarm(t.TempDir(), s)
	shas := seed(t, s, 2)
	if _, err := f.BuildView("app", shas); err != nil {
		t.Fatal(err)
	}
	if _, err := f.BuildView("app", shas[:1]); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(f.ViewPath("app"), shas[1])); !os.IsNotExist(err) {
		t.Fatalf("摘掉的件还在视图里：%v", err)
	}
	st, _ := s.Stat(shas[1])
	if st.Nlink != 1 {
		t.Fatalf("摘掉后 nlink=%d（要 1）", st.Nlink)
	}
}

// 负控：缺一件 ⇒ 整次拒建，旧视图一分不动。
func TestFarmMissingShaRejectsWholeBuild(t *testing.T) {
	s := newStore(t)
	f, _ := NewFarm(t.TempDir(), s)
	shas := seed(t, s, 2)
	if _, err := f.BuildView("app", shas[:1]); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(filepath.Join(f.ViewPath("app"), viewManifestName))
	missing := strings.Repeat("0", 64)
	if _, err := f.BuildView("app", append(shas[:1], missing)); err == nil {
		t.Fatal("缺件应拒建")
	}
	after, _ := os.ReadFile(filepath.Join(f.ViewPath("app"), viewManifestName))
	if string(before) != string(after) {
		t.Fatal("失败的重建动了旧视图")
	}
	if !viewComplete(f.ViewPath("app")) {
		t.Fatal("旧视图不再完整")
	}
}

// 跨卷：数据根与 CAS 不同卷 ⇒ 退化 copy 且必须打警告（本机 /Users 与 /Volumes/AHZ 不同卷）。
func TestFarmCrossVolumeCopiesWithWarning(t *testing.T) {
	alt := "/Volumes/AHZ"
	if _, err := os.Stat(alt); err != nil {
		t.Skip("本机没有第二个卷")
	}
	s := newStore(t) // 家在 /（disk3s1s1）
	data, err := os.MkdirTemp(alt, "p3-farm-")
	if err != nil {
		t.Skipf("第二个卷不可写：%v", err)
	}
	defer os.RemoveAll(data)
	var warns []string
	f, err := NewFarm(data, s)
	if err != nil {
		t.Fatal(err)
	}
	f.Warnf = func(format string, args ...any) { warns = append(warns, format) }
	shas := seed(t, s, 3)
	res, err := f.BuildView("app", shas)
	if err != nil {
		t.Fatal(err)
	}
	if res.Copied != 3 || len(res.Warnings) == 0 || len(warns) == 0 {
		t.Fatalf("跨卷应 copy+警告：%+v warns=%v", res, warns)
	}
	st, _ := s.Stat(shas[0])
	if st.Nlink != 1 {
		t.Fatalf("跨卷不应产生硬链：nlink=%d", st.Nlink)
	}
}

// 故障（换根窗口）：模拟「旧 view 已挪成 retired、gen 还没扶正」时崩溃 ⇒ Recover 扶正完整的一套。
func TestRecoverBetweenRenames(t *testing.T) {
	s := newStore(t)
	f, _ := NewFarm(t.TempDir(), s)
	shas := seed(t, s, 4)
	if _, err := f.BuildView("app", shas); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(f.DataRoot, "app")
	live := f.ViewPath("app")
	retired := filepath.Join(root, "retired-1")
	if err := os.Rename(live, retired); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(live); !os.IsNotExist(err) {
		t.Fatal("夹具没造出「live 缺失」")
	}
	what, err := f.Recover("app")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(what, "restored:") {
		t.Fatalf("Recover=%q（要 restored:*）", what)
	}
	if !viewComplete(live) {
		t.Fatal("扶正后的视图不完整")
	}
	m, err := f.ReadViewManifest("app")
	if err != nil || m.Count != 4 {
		t.Fatalf("清单：%+v %v", m, err)
	}
}

// 故障（半套）：残缺的 gen 不许被扶正，且必须被清掉。
func TestRecoverIgnoresIncompleteGen(t *testing.T) {
	s := newStore(t)
	f, _ := NewFarm(t.TempDir(), s)
	shas := seed(t, s, 3)
	if _, err := f.BuildView("app", shas); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(f.DataRoot, "app")
	// 造一个「清单说 3 件、实际只有 1 件」的 gen。
	bad := filepath.Join(root, "gen-999")
	if err := os.Mkdir(bad, 0o755); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(ViewManifest{NS: "app", Count: 3, Shas: shas})
	os.WriteFile(filepath.Join(bad, viewManifestName), b, 0o444)
	os.Link(mustPath(t, s, shas[0]), filepath.Join(bad, shas[0]))
	os.Rename(f.ViewPath("app"), filepath.Join(root, "retired-2"))

	what, err := f.Recover("app")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(what, "restored:retired-2") {
		t.Fatalf("应扶正完整旧套，得 %q", what)
	}
	if _, err := os.Lstat(bad); !os.IsNotExist(err) {
		t.Fatal("残缺 gen 应被清掉")
	}
}
