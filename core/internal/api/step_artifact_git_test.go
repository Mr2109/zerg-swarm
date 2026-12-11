package api

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// GAP-20261209-06：改码步产物判定必须看会话工作树的真实 git 仓——
// 改动落在会话工作树时，若判定看主仓会一律判无产物。
func TestStepCodeArtifactOKAtUsesWorktreeGitRepo(t *testing.T) {
	dir := t.TempDir()

	runGit := func(args ...string) {
		t.Helper()
		full := append([]string{"-C", dir}, args...)
		out, err := exec.Command("git", full...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}

	if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte("a"), 0o644); err != nil {
		t.Fatalf("write f.txt: %v", err)
	}
	runGit("init")
	runGit("-c", "user.email=t@t", "-c", "user.name=t", "add", ".")
	runGit("-c", "user.email=t@t", "-c", "user.name=t", "-c", "commit.gpgsign=false", "commit", "-m", "init")

	codeStep := TaskStep{N: 1, Kind: "do", Do: "改一件", Check: "true"}

	// a) 仓干净 ⇒ 无产物 ⇒ false
	if ok, why := stepCodeArtifactOKAt(codeStep, nil, dir); ok {
		t.Fatalf("干净仓应判无产物，却得到 true（%s）", why)
	}

	// b) before 取改动前的脏集（净仓 ⇒ 空），改 f.txt 后再判 ⇒ 有产物 ⇒ true
	before, err := repoDirtySet(dir)
	if err != nil {
		t.Fatalf("repoDirtySet: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte("b"), 0o644); err != nil {
		t.Fatalf("rewrite f.txt: %v", err)
	}
	if ok, why := stepCodeArtifactOKAt(codeStep, before, dir); !ok {
		t.Fatalf("工作树有改动应判有产物，却得到 false（%s）", why)
	}

	// c) 文档步（Doc=true）恒 true——脏仓、净仓都判 true
	docStep := TaskStep{N: 1, Kind: "do", Do: "写文档", Check: "true", Doc: true}
	if ok, why := stepCodeArtifactOKAt(docStep, before, dir); !ok {
		t.Fatalf("文档步（脏仓）应恒判有产物，却得到 false（%s）", why)
	}
	if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte("a"), 0o644); err != nil {
		t.Fatalf("restore f.txt: %v", err)
	}
	if ok, why := stepCodeArtifactOKAt(docStep, nil, dir); !ok {
		t.Fatalf("文档步（净仓）应恒判有产物，却得到 false（%s）", why)
	}
}
