// broker_audit_gate_test.go — #87「审计写不进 ⇒ 拒执」的四格判据（本机可验，不借真机）。
//
// 判据四格（每一格**单独一个 Test**，这样负控能逐格看出哪一格变红）：
//
//	① 审计写正常     ⇒ 写操作**执行**（两行审计：begin + 结果）
//	② 审计写失败     ⇒ 写操作**拒执**（码 audit_blocked · handler 一次没跑 · 明告一次）
//	③ 审计写失败 + 只读面 ⇒ **不拒**（照常执行 · 失败只明告）
//	④ 注入恢复       ⇒ 恢复正常（先拒一次、恢复后照跑）
//
// ★ 这一件测的是行为面（wire 上回什么、handler 跑没跑、盘上留没留行），不是内部函数：
//
//	每个格子都从"连上去、发一行、读一行"开始 —— 与 broker_test.go 同一口径。
//
// ★ 审计写者是**构造期注入**的 fake（gateSink），不在 Serve 跑起来之后改 b.Audit：
//
//	后者与 accept 循环里的读之间没有同步边，-race 下会红（而且那也不是"可注入失败写者"
//	的正确形状 —— 注入点应该在构造时）。
package cocoon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// errGateSinkDown — 注入的写失败（形状取最常见的真因：盘写不下去）。
var errGateSinkDown = errors.New("注入：审计盘写失败（ENOSPC）")

// gateSink — 可注入失败的审计写者（fake）。
//
// ★ 失败时**不落缓冲**：真盘写失败也不会在文件里留下半行 —— fake 必须同形，
//
//	否则"写失败但盘上有一行"这种假象会把判据读反。
type gateSink struct {
	mu   sync.Mutex
	fail bool
	buf  bytes.Buffer
	// attempts — 尝试写次数（含失败的）：用来证明"拒执前确实试过写"。
	attempts int
}

func (s *gateSink) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.attempts++
	if s.fail {
		return 0, errGateSinkDown
	}
	return s.buf.Write(p)
}

func (s *gateSink) setFail(v bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail = v
}

func (s *gateSink) lines() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw := strings.TrimRight(s.buf.String(), "\n")
	if raw == "" {
		return nil
	}
	return strings.Split(raw, "\n")
}

func (s *gateSink) auditLines(t *testing.T) []AuditLine {
	t.Helper()
	var out []AuditLine
	for _, ln := range s.lines() {
		var a AuditLine
		if err := json.Unmarshal([]byte(ln), &a); err != nil {
			t.Fatalf("审计行不是合法 JSON: %q (%v)", ln, err)
		}
		out = append(out, a)
	}
	return out
}

func (s *gateSink) attemptCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.attempts
}

// gateHook — 明告出口的替身（ErrorHook）：记住每次"说出来了"的细节。
type gateHook struct {
	mu    sync.Mutex
	errs  []error
	insts []string
	ops   []string
}

func (h *gateHook) hook(inst, op string, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.errs = append(h.errs, err)
	h.insts = append(h.insts, inst)
	h.ops = append(h.ops, op)
}

func (h *gateHook) snapshot() []error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]error(nil), h.errs...)
}

// gateRig — 自带注册表的 broker（不动 DefaultOps）。
//
// 两个测试 op：
//
//	test.mutate — 写操作（ReadOnly 缺省 false）⇒ 只数它跑了几次，够判"执行没执行"
//	test.peek   — 只读面（ReadOnly: true）⇒ 审计不可写时也要能跑
type gateRig struct {
	sock   string
	b      *Broker
	tm     *TokenManager
	sink   *gateSink
	hook   *gateHook
	wrote  atomic.Int64
	peeked atomic.Int64
	// atHandler — 写操作 handler **进场那一刻**的审计写尝试次数（证「意图行先落盘」）。
	atHandler atomic.Int64
}

func newGateRig(t *testing.T) *gateRig {
	t.Helper()
	dir := shortDir(t) // 复用 broker_test.go 的短路径临时目录（sun_path 只有 104 字节）
	sock := filepath.Join(dir, "gate.sock")

	g := &gateRig{tm: NewTokenManager(), sink: &gateSink{}, hook: &gateHook{}}

	reg := NewOpRegistry()
	if err := reg.Register(OpSpec{
		Name: "test.mutate",
		Handle: func(_ context.Context, _ *Broker, req OpRequest) (any, error) {
			g.wrote.Add(1)
			g.atHandler.Store(int64(g.sink.attemptCount()))
			return map[string]any{"mutated": true, "inst": req.Inst}, nil
		},
	}); err != nil {
		t.Fatalf("注册 test.mutate 失败: %v", err)
	}
	if err := reg.Register(OpSpec{
		Name:     "test.peek",
		ReadOnly: true,
		Handle: func(_ context.Context, _ *Broker, _ OpRequest) (any, error) {
			g.peeked.Add(1)
			return map[string]any{"peeked": true}, nil
		},
	}); err != nil {
		t.Fatalf("注册 test.peek 失败: %v", err)
	}

	b := NewBroker(g.tm)
	b.Ops = reg
	b.Audit = g.sink // ★ 构造期注入：不是事后改
	b.PeerProbe = strongProbe
	b.ErrorHook = g.hook.hook
	if err := b.Listen(sock); err != nil {
		t.Fatalf("Listen(%q) 失败: %v", sock, err)
	}
	g.b, g.sock = b, sock

	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() { errc <- b.Serve(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-errc:
			if err != nil {
				t.Errorf("Serve 收工时返回错误: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("Serve 在 5s 内没有退出")
		}
	})
	return g
}

func (g *gateRig) issue(t *testing.T, inst string) string {
	t.Helper()
	tok, err := g.tm.IssueToken(inst)
	if err != nil {
		t.Fatalf("IssueToken(%q) 失败: %v", inst, err)
	}
	return tok.Value
}

// call — 发一条规整请求，回解析后的响应（与 rig.call 同口径，只是换了 socket）。
func (g *gateRig) call(t *testing.T, inst, token, op string) map[string]any {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"inst": inst, "token": token, "op": op, "args": map[string]any{}})
	if err != nil {
		t.Fatalf("序列化请求失败: %v", err)
	}
	c, err := net.Dial("unix", g.sock)
	if err != nil {
		t.Fatalf("拨 broker socket 失败: %v", err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Write(append(raw, '\n')); err != nil {
		t.Fatalf("写帧失败: %v", err)
	}
	var resp map[string]any
	dec := json.NewDecoder(c)
	if err := dec.Decode(&resp); err != nil {
		t.Fatalf("读响应失败: %v", err)
	}
	return resp
}

// ── ① 审计写正常 ⇒ 写操作执行（行为面）───────────────────────────────

func TestAuditGateCell1_WriteOKExecutes(t *testing.T) {
	g := newGateRig(t) // sink 缺省不失败
	const inst = "gate-1"
	tok := g.issue(t, inst)

	resp := g.call(t, inst, tok, "test.mutate")
	if ok, _ := resp["ok"].(bool); !ok {
		t.Fatalf("审计写正常时写操作应当执行，实得 %#v", resp)
	}
	if res, _ := resp["result"].(map[string]any); res == nil || res["mutated"] != true {
		t.Fatalf("result 形状不对: %#v", resp)
	}
	if n := g.wrote.Load(); n != 1 {
		t.Fatalf("handler 应当恰好跑 1 次，实得 %d", n)
	}
	if errs := g.hook.snapshot(); len(errs) != 0 {
		t.Fatalf("这一格不该有任何明告，实得 %v", errs)
	}
	if lines := g.sink.auditLines(t); len(lines) == 0 || !lines[len(lines)-1].OK {
		t.Fatalf("审计里该有一条 ok=true 的结果行: %#v", lines)
	}
}

// ── ①′ 行形：写操作 = 意图行（先落盘）+ 结果行 ──────────────────────────
//
// ★ 这条与①分开：它证的是「审计行在**动手之前**就已经在盘上」这个次序，
//
//	而不是「执行成功了」这件事。两件事各自可判，负控才看得清是哪一件坏了。
func TestAuditGateRowShape_IntentBeforeExec(t *testing.T) {
	g := newGateRig(t)
	const inst = "gate-shape"
	tok := g.issue(t, inst)

	resp := g.call(t, inst, tok, "test.mutate")
	if ok, _ := resp["ok"].(bool); !ok {
		t.Fatalf("这一格要求正常放行，实得 %#v", resp)
	}
	lines := g.sink.auditLines(t)
	if len(lines) != 2 {
		t.Fatalf("写操作应留 2 行审计（意图 + 结果），实得 %d: %#v", len(lines), lines)
	}
	if lines[0].Phase != auditPhaseBegin || lines[0].OK {
		t.Fatalf("第一行该是意图行（phase=begin · ok=false）: %#v", lines[0])
	}
	if lines[1].Phase != auditPhaseEnd || !lines[1].OK {
		t.Fatalf("第二行该是结果行（无 phase · ok=true）: %#v", lines[1])
	}
	if lines[0].Inst != inst || lines[0].Op != "test.mutate" {
		t.Fatalf("意图行的 inst/op 不对: %#v", lines[0])
	}
	// ★ 次序的硬证据：handler 进场那一刻，审计缓冲里**已经有**意图行这次写尝试。
	if got := g.atHandler.Load(); got != 1 {
		t.Fatalf("handler 进场时审计写尝试次数 = %d，want 1（意图行必须先行落盘）", got)
	}
}

// ── ② 审计写失败 ⇒ 写操作拒执（handler 一次没跑）─────────────────────────

func TestAuditGateCell2_WriteFailRefused(t *testing.T) {
	g := newGateRig(t)
	g.sink.setFail(true)
	const inst = "gate-2"
	tok := g.issue(t, inst)

	resp := g.call(t, inst, tok, "test.mutate")

	// (a) wire：拒，且码专指"审计不可用 ⇒ 未执行"（不是 internal）。
	errorCode(t, resp, CodeAuditBlocked)
	// (b) 副作用面：handler **一次都没跑** —— 这才是"拒执"而不是"执行后报错"。
	if n := g.wrote.Load(); n != 0 {
		t.Fatalf("审计写不进时 handler 居然跑了 %d 次（拒执没生效）", n)
	}
	// (c) 盘上：一行都没有（写不进去，也不许伪造）。
	if lines := g.sink.lines(); len(lines) != 0 {
		t.Fatalf("审计写不进却出现了行: %v", lines)
	}
	if n := g.sink.attemptCount(); n != 1 {
		t.Fatalf("拒执前应当**试写过一次**审计（实得 %d 次）——否则判不出写不进", n)
	}
	// (d) 明告：服务端出口收到一次，且说得清是"审计不可写"。
	errs := g.hook.snapshot()
	if len(errs) != 1 {
		t.Fatalf("应当明告恰好 1 次，实得 %d: %v", len(errs), errs)
	}
	if !errors.Is(errs[0], ErrAuditUnwritable) {
		t.Fatalf("明告的错误应当包 ErrAuditUnwritable，实得 %v", errs[0])
	}
	if !strings.Contains(errs[0].Error(), "审计不可写") {
		t.Fatalf("明告的文本没说清是审计不可写: %v", errs[0])
	}
}

// ── ③ 审计写失败 + 只读面 ⇒ 不拒（照常执行，只明告）────────────────────

func TestAuditGateCell3_ReadOnlyNotRefused(t *testing.T) {
	g := newGateRig(t)
	g.sink.setFail(true)
	const inst = "gate-3"
	tok := g.issue(t, inst)

	resp := g.call(t, inst, tok, "test.peek")
	if ok, _ := resp["ok"].(bool); !ok {
		t.Fatalf("只读面不该因审计故障被拒，实得 %#v", resp)
	}
	if res, _ := resp["result"].(map[string]any); res == nil || res["peeked"] != true {
		t.Fatalf("只读面的 result 形状不对: %#v", resp)
	}
	if n := g.peeked.Load(); n != 1 {
		t.Fatalf("只读 handler 应当跑 1 次，实得 %d", n)
	}
	// 只读面**不写意图行**（没有要动的东西）⇒ 只有结果行的一次尝试。
	if n := g.sink.attemptCount(); n != 1 {
		t.Fatalf("只读面应只试写结果行 1 次，实得 %d 次", n)
	}
	// 失败仍然要喊出来（不拒 ≠ 不报）。
	if errs := g.hook.snapshot(); len(errs) != 1 {
		t.Fatalf("只读面写不进也应当明告 1 次，实得 %d: %v", len(errs), errs)
	}
}

// ── ④ 注入恢复 ⇒ 恢复正常（先拒一次，恢复后照跑）───────────────────────

func TestAuditGateCell4_RecoveredExecutes(t *testing.T) {
	g := newGateRig(t)
	const inst = "gate-4"
	tok := g.issue(t, inst)

	g.sink.setFail(true)
	if resp := g.call(t, inst, tok, "test.mutate"); resp["code"] != CodeAuditBlocked {
		t.Fatalf("故障期该拒执，实得 %#v", resp)
	}
	if n := g.wrote.Load(); n != 0 {
		t.Fatalf("故障期 handler 不该跑，实得 %d 次", n)
	}

	g.sink.setFail(false) // ← 注入恢复
	resp := g.call(t, inst, tok, "test.mutate")
	if ok, _ := resp["ok"].(bool); !ok {
		t.Fatalf("审计恢复后应当照常执行，实得 %#v", resp)
	}
	if n := g.wrote.Load(); n != 1 {
		t.Fatalf("恢复后 handler 应当跑 1 次，实得 %d", n)
	}
	lines := g.sink.auditLines(t)
	if len(lines) != 2 {
		t.Fatalf("恢复后该留 2 行审计，实得 %d: %#v", len(lines), lines)
	}
	if !lines[1].OK {
		t.Fatalf("恢复后的结果行该是 ok=true: %#v", lines[1])
	}
	// 明告只发生在故障期那一次（恢复后不许再喊）。
	if errs := g.hook.snapshot(); len(errs) != 1 {
		t.Fatalf("明告应当只有故障期 1 次，实得 %d: %v", len(errs), errs)
	}
}
