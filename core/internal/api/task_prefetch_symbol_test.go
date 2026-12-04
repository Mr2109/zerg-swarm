package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// task_prefetch_symbol_test.go —— 切片5 增强的牙（DEV-3343）。
//
// 锁三件事：
//  1. 命中落在方法体内 ⇒ 返回 `Type.Method`（模型据此能直接 code context --symbol）
//  2. 命中落在包级声明（var/const/type）⇒ 返回空（不在函数里，不该瞎标）
//  3. 件不存在 / 解析不了 ⇒ 返回空（渲染层据此退化成普通指针，不许崩）

func TestEnclosingSymbol_MethodBody(t *testing.T) {
	// ★ 必须 chdir 到**仓根**：`detectRepoRoot` 是「从 cwd 向上找 go.mod」，
	//   测试默认跑在 core/internal/api，向上先撞到 core/go.mod ⇒ 返回 core/，
	//   于是 `core/agent/internal/backend/manager.go` 不存在（这正是第一轮 FAIL 的原因，
	//   不是实现 bug —— 真实调用场景 cwd 就是仓根）。
	t.Chdir(repoRootForTest(t))

	// ★ 2026-12-05：行号改为**现读符号**定位。原来硬编码 815/828，只要 manager.go 里
	//   任何一处增删行（片收口时撤回了一段注释）就会假红 —— 测的是「符号归属」，
	//   不该顺带把「文件第几行」也钉死。
	const (
		file = "agent/internal/backend/manager.go"
		decl = "func (m *Manager) CurrentModel() string {"
	)
	raw, rerr := os.ReadFile(file)
	if rerr != nil {
		t.Fatalf("读不到 %s：%v", file, rerr)
	}
	funcLine := 0
	for i, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) == decl {
			funcLine = i + 1
			break
		}
	}
	if funcLine == 0 {
		t.Fatalf("%s 里找不到 %q（方法被改名/挪走了？）", file, decl)
	}
	// doc 注释行（func 行上一行）也必须归属 Manager.CurrentModel（doc 注释算进函数范围）
	if got := enclosingSymbol(file, funcLine-1); got != "Manager.CurrentModel" {
		t.Fatalf("%d 行（doc 注释）应落在 Manager.CurrentModel 内，实得 %q", funcLine-1, got)
	}
	// 函数体内深处（func 行 +12，指向 return 那一段）也必须归属同一个方法
	if inner := enclosingSymbol(file, funcLine+12); inner != "Manager.CurrentModel" {
		t.Errorf("%d 行应仍属 Manager.CurrentModel，实得 %q", funcLine+12, inner)
	}
}

func TestEnclosingSymbol_PackageLevelIsEmpty(t *testing.T) {
	// manager.go:144 是 `type Manager struct {` 的定义行 —— 包级声明，不在函数体内
	got := enclosingSymbol("agent/internal/backend/manager.go", 144)
	if got != "" {
		t.Errorf("包级声明行不该标成任何函数，实得 %q", got)
	}
}

func TestEnclosingSymbol_MissingFileIsEmpty(t *testing.T) {
	if got := enclosingSymbol("no/such/file.go", 1); got != "" {
		t.Errorf("不存在的件应返回空，实得 %q", got)
	}
}

// 渲染：命中带符号标注时必须给出 code context 用法（否则模型不知道能这么用）
func TestPrefetchRender_MentionsCodeContext(t *testing.T) {
	// 直接构造渲染路径太绕（要 TaskStep/acceptance + 真扫盘），
	// 这里只断言「渲染模板里含 code context」这个契约 —— 用源文件自检最直接。
	src, err := os.ReadFile("task_prefetch.go")
	if err != nil {
		t.Skipf("读不到本包源件（工作树变动？）: %v", err)
	}
	s := string(src)
	if !strings.Contains(s, "code context --symbol") {
		t.Error("预检索渲染模板必须给出 code context --symbol 的用法（切片5 的落点）")
	}
	if !strings.Contains(s, "〔在 ") {
		t.Error("命中若落在函数内，必须渲染成 〔在 <符号> 内〕 形态")
	}
}

// repoRootForTest —— core/internal/api → 仓根（三级上跳）。
func repoRootForTest(t *testing.T) string {
	t.Helper()
	abs, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatalf("解析仓根失败: %v", err)
	}
	return abs
}
