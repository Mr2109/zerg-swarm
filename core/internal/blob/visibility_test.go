package blob

import (
	"os"
	"strings"
	"testing"
)

// 正控 + 3b 硬判据：茧 A 看得见自己的，看不见 B 的（**知道 B 的 sha 也读不到**）。
func TestVisibilityIsolationBySHA(t *testing.T) {
	s := newStore(t)
	f, _ := NewFarm(t.TempDir(), s)
	a := seed(t, s, 2)
	b := seed(t, s, 2)
	if _, err := f.BuildView("appa", a); err != nil {
		t.Fatal(err)
	}
	if _, err := f.BuildView("appb", b); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f.ViewPath("appa") + "/" + b[0]); !os.IsNotExist(err) {
		t.Fatalf("A 的视图里应看不见 B 的件：%v", err)
	}
	if _, err := f.AppPath("appa", b[0]); err == nil {
		t.Fatal("AppPath 应拒绝未授权 sha")
	}
	if _, err := f.AppPath("appa", a[0]); err != nil {
		t.Fatalf("自己的件应可取：%v", err)
	}
	plan, err := f.PlanVisibility([]string{"appa"})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Mounts) != 1 || plan.Mounts[0].Inner != "/data/appa" {
		t.Fatalf("只挂授权 ns：%+v", plan)
	}
	// 计划里**不许**出现 CAS 根 —— 出现即等于把宿主路径交给应用。
	for _, m := range plan.Mounts {
		if strings.Contains(m.Host, s.Root) {
			t.Fatalf("挂载源落在 CAS 根里：%s", m.Host)
		}
	}
}

// 负控：路径穿越 / 绝对路径 / 非 sha 名一律拒（视图之间同父目录，穿越=越权）。
func TestAppPathTraversalRejected(t *testing.T) {
	s := newStore(t)
	f, _ := NewFarm(t.TempDir(), s)
	a := seed(t, s, 1)
	if _, err := f.BuildView("appa", a); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"../appb/" + a[0], "/etc/passwd", "..", ".zerg-view.json", a[0] + "/x"} {
		if _, err := f.AppPath("appa", name); err == nil {
			t.Fatalf("名字 %q 应拒", name)
		}
	}
}

// 负控：视图不完整/未建 ⇒ 拒挂（挂半套 = 假可见）。
func TestPlanRejectsIncompleteView(t *testing.T) {
	s := newStore(t)
	f, _ := NewFarm(t.TempDir(), s)
	if _, err := f.PlanVisibility([]string{"never"}); err == nil {
		t.Fatal("未建视图应拒挂")
	}
	a := seed(t, s, 2)
	f.BuildView("appa", a)
	os.Remove(f.ViewPath("appa") + "/" + a[0]) // 抽掉一件 ⇒ 不完整
	if _, err := f.PlanVisibility([]string{"appa"}); err == nil {
		t.Fatal("缺件视图应拒挂")
	}
}

// 负控：CAS 路径不许进环境面（0h/3b 接缝）。
func TestCASPathInEnvRejected(t *testing.T) {
	s := newStore(t)
	f, _ := NewFarm(t.TempDir(), s)
	if err := f.CheckNoCASInEnv(map[string]string{"ZERG_BLOB": s.Root + "/objects/sha256/aa/bb"}); err == nil {
		t.Fatal("env 含 CAS 路径应拒")
	}
	if err := f.CheckNoCASInEnv(map[string]string{"ZERG_BLOB": "/data/appa"}); err != nil {
		t.Fatalf("视图路径应放行：%v", err)
	}
}

// 负控：挂载源指向 CAS 根（含经符号链接绕进去）⇒ 拒。
func TestAssertNotCASIncludesSymlink(t *testing.T) {
	s := newStore(t)
	f, _ := NewFarm(t.TempDir(), s)
	if err := f.assertNotCAS(s.Root); err == nil {
		t.Fatal("CAS 根应拒")
	}
	link := t.TempDir() + "/sneaky"
	os.Symlink(s.Root, link)
	if err := f.assertNotCAS(link); err == nil {
		t.Fatal("符号链接绕进 CAS 应拒")
	}
	// 名字相近的兄弟目录不算（前缀比较必须带分隔符）。
	if err := f.assertNotCAS(s.Root + "-other"); err != nil {
		t.Fatalf("前缀相近的兄弟目录被误拒：%v", err)
	}
}
