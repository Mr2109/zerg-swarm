// weight_identity_test.go —— 「名字 → 蛋 → 权重」解析与起后身份对账的判据。
package backend

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/agent/internal/registry"
)

func TestModelArgValue(t *testing.T) {
	cases := []struct {
		name string
		argv []string
		want string
		ok   bool
	}{
		{"短参", []string{"llama-server", "-m", "/a/b.gguf", "-c", "8"}, "/a/b.gguf", true},
		{"长参", []string{"llama-server", "--model", "/a/b.gguf"}, "/a/b.gguf", true},
		{"等号", []string{"llama-server", "--model=/a/b.gguf"}, "/a/b.gguf", true},
		{"无权重参", []string{"srv", "--port", "9400"}, "", false},
	}
	for _, c := range cases {
		got, ok := modelArgValue(c.argv)
		if ok != c.ok || got != c.want {
			t.Fatalf("%s: got (%q,%v), want (%q,%v)", c.name, got, ok, c.want, c.ok)
		}
	}
}

func TestSameWeightPath(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "model.gguf")
	if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !sameWeightPath(p, filepath.Join(dir, ".", "model.gguf")) {
		t.Fatal("同一路径（Clean 后）应判等")
	}
	if sameWeightPath(p, filepath.Join(dir, "other.gguf")) {
		t.Fatal("不同文件不得判等")
	}
	if sameWeightPath("", p) {
		t.Fatal("空路径不得判等")
	}
}

func TestResolveStartWeight_MissingEggNamed(t *testing.T) {
	t.Setenv(EnvEggRoot, t.TempDir())
	entry := &registry.ModelEntry{Egg: "ghost-model.egg"}
	_, _, code, err := resolveStartWeight("ghost-model", entry)
	if err == nil {
		t.Fatal("蛋不存在时必须报错")
	}
	if code != "egg_expand_failed" {
		t.Fatalf("error code = %q, want egg_expand_failed", code)
	}
	for _, want := range []string{"ghost-model", "ghost-model.egg"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("拒因必须点名 %q（实际：%s）", want, err.Error())
		}
	}
}

func TestResolveStartWeight_BareFileMissingNamed(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope.gguf")
	entry := &registry.ModelEntry{File: missing}
	_, _, code, err := resolveStartWeight("x", entry)
	if err == nil || code != "weight_source_missing" {
		t.Fatalf("code=%q err=%v，want weight_source_missing", code, err)
	}
	if !strings.Contains(err.Error(), missing) || !strings.Contains(err.Error(), "x") {
		t.Fatalf("拒因必须点名模型与权重路径：%s", err.Error())
	}
}

func TestResolveStartWeight_BareFileZeroByteRefused(t *testing.T) {
	p := filepath.Join(t.TempDir(), "zero.gguf")
	if err := os.WriteFile(p, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, code, err := resolveStartWeight("zero", &registry.ModelEntry{File: p})
	if err == nil || code != "weight_source_missing" {
		t.Fatalf("0 字节权重必须拒起（code=%q err=%v）", code, err)
	}
	if !strings.Contains(err.Error(), "0 B") && !strings.Contains(err.Error(), "空文件") {
		t.Fatalf("拒因应指出空文件：%s", err.Error())
	}
}

func TestResolveStartWeight_BareFileOK(t *testing.T) {
	p := filepath.Join(t.TempDir(), "ok.gguf")
	if err := os.WriteFile(p, []byte("w"), 0o600); err != nil {
		t.Fatal(err)
	}
	w, dir, code, err := resolveStartWeight("ok", &registry.ModelEntry{File: p})
	if err != nil || code != "" || w != p || dir != "" {
		t.Fatalf("got (%q,%q,%q,%v)", w, dir, code, err)
	}
}

func TestResolveStartWeight_NoSourceNamed(t *testing.T) {
	_, _, code, err := resolveStartWeight("nosrc", &registry.ModelEntry{})
	if err == nil || code != "weight_source_missing" || !strings.Contains(err.Error(), "nosrc") {
		t.Fatalf("既无 egg 又无 file 必须具名拒起（code=%q err=%v）", code, err)
	}
}

func stubIdentity(t *testing.T, argv []string, listeners []int, argErr, lsErr error) {
	t.Helper()
	oldRead, oldLs, oldRetry := readProcessArgvFn, portListenerPIDsFn, verifyIdentityRetry
	readProcessArgvFn = func(pid int) ([]string, error) { return argv, argErr }
	portListenerPIDsFn = func(port int) ([]int, error) { return listeners, lsErr }
	verifyIdentityRetry = 1
	t.Cleanup(func() {
		readProcessArgvFn, portListenerPIDsFn, verifyIdentityRetry = oldRead, oldLs, oldRetry
	})
}

// ① 名字解析出的权重 == 真 argv 的 -m ⇒ 通过。
func TestVerifyWeightIdentity_Match(t *testing.T) {
	w := "/Users/ms01/.zerg/eggs/ornith-1.5-35b/model.gguf"
	stubIdentity(t, []string{"llama-server", "-m", w, "--port", "9400"}, []int{4242}, nil, nil)
	if err := verifyWeightIdentity("ornith-1.5-35b", "ornith-1.5-35b.egg", w, "", 4242, 9400); err != nil {
		t.Fatalf("身份一致却报错：%v", err)
	}
}

// ④ 真 argv 加载的是别的权重 ⇒ 具名报错（调用方不得写 ready）。
func TestVerifyWeightIdentity_Mismatch(t *testing.T) {
	want := "/Users/ms01/.zerg/eggs/ornith-1.5-35b/model.gguf"
	got := "/Users/ms01/.zerg/eggs/Qwen3.8-27B/model.gguf"
	stubIdentity(t, []string{"llama-server", "-m", got}, []int{4242}, nil, nil)
	err := verifyWeightIdentity("ornith-1.5-35b", "ornith-1.5-35b.egg", want, "", 4242, 9400)
	if err == nil {
		t.Fatal("权重身份不符必须报错")
	}
	var wie *weightIdentityError
	if !errors.As(err, &wie) {
		t.Fatalf("错误类型应是 *weightIdentityError，实际 %T", err)
	}
	for _, s := range []string{"ornith-1.5-35b", want, got, strconv.Itoa(4242), "fail-closed"} {
		if !strings.Contains(err.Error(), s) {
			t.Fatalf("拒因缺 %q：%s", s, err.Error())
		}
	}
}

// 端口被别的进程占着（healthCheck 会误判成自己 ready）⇒ 必须报错。
func TestVerifyWeightIdentity_ForeignPortOwner(t *testing.T) {
	w := "/e/a/model.gguf"
	stubIdentity(t, []string{"llama-server", "-m", w}, []int{999}, nil, nil)
	err := verifyWeightIdentity("a", "", w, "", 4242, 9400)
	if err == nil || !strings.Contains(err.Error(), "不是本端刚起的") {
		t.Fatalf("端口归属不符必须报错，实际：%v", err)
	}
}

// 读不到真 argv ⇒ fail-closed（拿不到证据不当成功）。
func TestVerifyWeightIdentity_UnreadableArgv(t *testing.T) {
	w := "/e/a/model.gguf"
	stubIdentity(t, nil, []int{4242}, errors.New("ps: boom"), nil)
	if err := verifyWeightIdentity("a", "", w, "", 4242, 9400); err == nil {
		t.Fatal("读不到 argv 必须报错（不得放行）")
	}
}

// 引擎驱动（无 -m）：真 argv 必须含蛋展开落点。
func TestVerifyWeightIdentity_EggDirFallback(t *testing.T) {
	dir := t.TempDir()
	stubIdentity(t, []string{"/e/rec-mlx", "--egg", dir, "--port", "9400"}, []int{4242}, nil, nil)
	if err := verifyWeightIdentity("ternary", "ternary.egg", dir, dir, 4242, 9400); err != nil {
		t.Fatalf("蛋根命中却报错：%v", err)
	}
	stubIdentity(t, []string{"/e/rec-mlx", "--egg", "/somewhere/else"}, []int{4242}, nil, nil)
	if err := verifyWeightIdentity("ternary", "ternary.egg", dir, dir, 4242, 9400); err == nil {
		t.Fatal("蛋根不符必须报错")
	}
}
