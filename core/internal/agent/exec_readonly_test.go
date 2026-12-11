// exec_readonly_test.go —— 只读会话闸（GAP-20261109-13）的判据件。
//
// 病：`--no-tools` 只影响首轮系统提示（chat_handlers.go 的建会话分支），后续轮次照旧注入工具；
// 派出去的「只读」路全靠提示词自觉 ⇒ 模型一旦调写面工具就是零拦截。
//
// 修：执行侧单点闸 —— ExecContext.ReadOnly 为真时，只放读取面工具，写面一律当场拒。
//
// 四格（正反各半）：
//
//	① 只读 ⇒ read 放行（真读到内容）
//	② 只读 ⇒ write 被拒（且**盘上没落件**：拒发生在执行前，不是写坏再回滚）
//	③ 只读 ⇒ bash 被拒（任意命令能写盘/起进程，不进只读集）
//	④ 负控：不带 ReadOnly ⇒ write 照常能写（别把正常会话也锁死）
package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// t13Ctx —— 在临时工作区建一个执行上下文。
func t13Ctx(t *testing.T, readOnly bool) (*ExecContext, string) {
	t.Helper()
	dir := t.TempDir()
	ec := NewExecContext(dir)
	ec.ReadOnly = readOnly
	return ec, dir
}

// ① 只读会话：read 放行。
func TestReadOnlyGate_AllowsRead(t *testing.T) {
	ec, dir := t13Ctx(t, true)
	p := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(p, []byte("hello\n"), 0o644); err != nil {
		t.Fatalf("夹具写件失败：%v", err)
	}
	res := ec.ExecuteTool(context.Background(), "read", map[string]any{"path": p}, nil)
	if res.Error != "" {
		t.Fatalf("只读会话里 read 该放行，实得错误：%s", res.Error)
	}
	if !strings.Contains(res.Content, "hello") {
		t.Fatalf("read 没读到内容：%q", res.Content)
	}
}

// ② 只读会话：write 被拒，且盘上不落件。
func TestReadOnlyGate_RejectsWriteAndWritesNothing(t *testing.T) {
	ec, dir := t13Ctx(t, true)
	p := filepath.Join(dir, "b.txt")

	res := ec.ExecuteTool(context.Background(), "write", map[string]any{"path": p, "content": "x"}, nil)
	if res.Error == "" {
		t.Fatalf("只读会话里 write 必须被拒，实际放行了")
	}
	if !strings.Contains(res.Error, "只读会话") {
		t.Fatalf("拒词该点名只读会话，实得：%s", res.Error)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatalf("拒执必须发生在写之前 —— 盘上不该出现 %s", p)
	}
}

// ③ 只读会话：bash 被拒（它能写盘、能起进程）。
func TestReadOnlyGate_RejectsBash(t *testing.T) {
	ec, _ := t13Ctx(t, true)
	res := ec.ExecuteTool(context.Background(), "bash", map[string]any{"command": "echo hi"}, nil)
	if res.Error == "" {
		t.Fatalf("只读会话里 bash 必须被拒，实际放行了")
	}
	if !strings.Contains(res.Error, "只读会话") {
		t.Fatalf("拒词该点名只读会话，实得：%s", res.Error)
	}
}

// ④ 负控：正常会话（ReadOnly=false）write 照常能写 —— 闸不能把普通会话也锁死。
func TestReadOnlyGate_OffStillWrites(t *testing.T) {
	ec, dir := t13Ctx(t, false)
	p := filepath.Join(dir, "c.txt")
	res := ec.ExecuteTool(context.Background(), "write", map[string]any{"path": p, "content": "ok"}, nil)
	if res.Error != "" {
		t.Fatalf("非只读会话 write 该成，实得：%s", res.Error)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("非只读会话该真落件：%v", err)
	}
}
