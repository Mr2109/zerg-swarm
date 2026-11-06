// chat_refine_exec_test.go — 执行体的三条判据（不联网、不碰真机 state/记忆/技能目录）：
//
//  1. 解析认三种形态（记忆 / 技能 / 无），坏格式**报错**；
//  2. 假模型调用产出两条 MEMORY ⇒ 记忆真的落两条、带 `refine:<run_id>` 出处；
//  3. 无产出 ⇒ skipped_reason=nothing；坏格式 ⇒ 报错且**一个字节都不落盘**。
//
// 模型调用一律用假 ModelCall（真调模型的那一层在 cmd 侧注入，本包不建 HTTP 客户端）。
package chat

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/memory"
)

// refineExecMemStore — 临时记忆根（真 Store，落盘到 t.TempDir()，不碰 ~/.zerg/memory）。
func refineExecMemStore(t *testing.T) *memory.Store {
	t.Helper()
	return memory.Open(t.TempDir())
}

// refineExecCall — 假模型调用：固定返回 raw，并记调用次数与最后一次提示词。
func refineExecCall(raw string, calls *int32, lastPrompt *string) ModelCall {
	return func(_ context.Context, prompt string) (string, error) {
		atomic.AddInt32(calls, 1)
		if lastPrompt != nil {
			*lastPrompt = prompt
		}
		return raw, nil
	}
}

// TestParseRefineOutputShapes — 三种形态各认一次。
func TestParseRefineOutputShapes(t *testing.T) {
	t.Run("记忆两店", func(t *testing.T) {
		raw := "MEMORY: 本机 Go 在 /opt/homebrew/bin/go\nUSER: 主人偏好短报告，不要过程复述\n"
		ops, body, err := ParseRefineOutput(raw)
		if err != nil {
			t.Fatalf("解析应成功，却报错：%v", err)
		}
		if len(ops) != 2 {
			t.Fatalf("应得 2 条记忆，实得 %d：%+v", len(ops), ops)
		}
		if ops[0].Target != memory.TargetMemory || !strings.Contains(ops[0].Content, "homebrew") {
			t.Fatalf("第 1 条应进 MEMORY 且保留正文：%+v", ops[0])
		}
		if ops[1].Target != memory.TargetUser || !strings.Contains(ops[1].Content, "短报告") {
			t.Fatalf("第 2 条应进 USER：%+v", ops[1])
		}
		if strings.TrimSpace(body) != "" {
			t.Fatalf("没有 SKILL 时正文应为空，实得 %q", body)
		}
	})

	t.Run("技能块多行形态", func(t *testing.T) {
		// 新提示词的形态：SKILL-ID 只给名，正文在 SKILL-BODY 之后，END-SKILL 收尾。
		raw := "MEMORY: 回顾写技能前先过 LintSkill\n" +
			"SKILL-ID: go-test-isolation\n" +
			"SKILL-BODY:\n" +
			"## 何时使用\n" +
			"在仓内跑 go test 之前。\n" +
			"## 步骤\n" +
			"1. export ZERG_STATE_DIR=$(mktemp -d)\n" +
			"2. go test -run 'TestX' ./internal/x\n" +
			"END-SKILL\n" +
			"USER: 主人偏好短报告\n"
		got, err := parseRefineOutput(raw)
		if err != nil {
			t.Fatalf("多行技能形态应解析成功，却报错：%v", err)
		}
		if got.Skill.Name != "go-test-isolation" {
			t.Fatalf("技能名应取 SKILL-ID，实得 %q", got.Skill.Name)
		}
		for _, want := range []string{"## 何时使用", "## 步骤", "ZERG_STATE_DIR"} {
			if !strings.Contains(got.Skill.Body, want) {
				t.Fatalf("技能正文缺 %q，实得 %q", want, got.Skill.Body)
			}
		}
		if strings.Contains(got.Skill.Body, "END-SKILL") {
			t.Fatalf("END-SKILL 是收尾标记，不该进正文：%q", got.Skill.Body)
		}
		if strings.Contains(got.Skill.Body, "短报告") {
			t.Fatalf("END-SKILL 之后的行不该被吞进技能正文：%q", got.Skill.Body)
		}
		if len(got.Memory) != 2 {
			t.Fatalf("一条 MEMORY + END-SKILL 之后的一条 USER 都应被收，实得 %+v", got.Memory)
		}
	})

	t.Run("旧单行技能仍认", func(t *testing.T) {
		raw := "MEMORY: 跑测试前隔离 ZERG_STATE_DIR\n" +
			"SKILL: go-test-isolation — 先隔离状态目录再跑测试；为什么：否则污染真账\n" +
			"## 何时使用\n" +
			"- 在仓内跑 go test 之前\n"
		ops, body, err := ParseRefineOutput(raw)
		if err != nil {
			t.Fatalf("解析应成功，却报错：%v", err)
		}
		if len(ops) != 1 {
			t.Fatalf("应得 1 条记忆，实得 %d", len(ops))
		}
		if !strings.Contains(body, "何时使用") || !strings.Contains(body, "先隔离状态目录再跑测试") {
			t.Fatalf("技能正文应含首段与续行，实得 %q", body)
		}
		got, err := parseRefineOutput(raw)
		if err != nil {
			t.Fatalf("带名形态也应解析成功：%v", err)
		}
		if got.Skill.Name != "go-test-isolation" {
			t.Fatalf("技能名应为 go-test-isolation，实得 %q", got.Skill.Name)
		}
	})

	t.Run("无", func(t *testing.T) {
		for _, raw := range []string{"无", "无。", "NOTHING", "nothing", "", "  \n\n"} {
			ops, body, err := ParseRefineOutput(raw)
			if err != nil {
				t.Fatalf("%q 应视为「无」而不是错，却报错：%v", raw, err)
			}
			if len(ops) != 0 || strings.TrimSpace(body) != "" {
				t.Fatalf("%q 应无任何产物，实得 ops=%+v body=%q", raw, ops, body)
			}
		}
	})
}

// TestParseRefineOutputBadFormat — 认不出的行必须报错（不许猜着写记忆）。
func TestParseRefineOutputBadFormat(t *testing.T) {
	cases := map[string]string{
		"顶层散文":           "这段对话里似乎有一些值得记的东西，我列一下：",
		"前缀错字":           "MEMMORY: 拼错前缀就该报错",
		"事实为空":           "MEMORY:   ",
		"技能没名":           "SKILL: — 只有破折号",
		"技能只有名没正文":       "SKILL: empty-skill",
		"只有SKILL-ID没正文段": "SKILL-ID: only-id\n",
		"正文段缺ID":         "SKILL-BODY:\n## 何时使用\n随便写点\n",
		"两个技能块": "SKILL-ID: a-one\nSKILL-BODY:\n## 何时使用\n甲\nEND-SKILL\n" +
			"SKILL-ID: b-two\nSKILL-BODY:\n## 何时使用\n乙\nEND-SKILL\n",
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if _, _, err := ParseRefineOutput(raw); err == nil {
				t.Fatalf("坏格式应报错，却通过了：%q", raw)
			}
		})
	}
}

// TestRefineRunnerWritesMemory — 假模型调用给两条 MEMORY ⇒ 落两条 + 出处可对账。
func TestRefineRunnerWritesMemory(t *testing.T) {
	mem := refineExecMemStore(t)
	var calls int32
	var prompt string
	call := refineExecCall("MEMORY: 本机 Go 在 /opt/homebrew/bin/go\n"+
		"MEMORY: 仓根用 go build ./... 验编译，不用 make build\n", &calls, &prompt)

	runner := NewRefineRunner(mem, call)
	run, err := runner(context.Background(), "s1", "user: 你好\u200b\nassistant: 在\n")
	if err != nil {
		t.Fatalf("执行体不该报错：%v", err)
	}
	if calls != 1 {
		t.Fatalf("模型应恰好被调 1 次，实得 %d", calls)
	}
	if !run.WroteMemory || run.WroteSkill {
		t.Fatalf("应只写记忆：%+v", run)
	}
	if run.SkippedReason != "" || !strings.HasPrefix(run.RunID, "run-") || run.At == "" {
		t.Fatalf("记录字段不对：%+v", run)
	}
	if strings.ContainsRune(prompt, '\u200b') {
		t.Fatalf("提示词里的零宽字符没净化")
	}
	if !strings.Contains(prompt, "你好") {
		t.Fatalf("提示词应含对话正文，实得前 200 字：%.200s", prompt)
	}

	entries, err := mem.Entries("global", memory.TargetMemory)
	if err != nil {
		t.Fatalf("读记忆：%v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("应落 2 条记忆，实得 %d：%+v", len(entries), entries)
	}

	// 出处：provenance.json 里必须留下 refine:<run_id>（H7：每条记忆都能回答「哪次回顾写的」）。
	// 这条断言就是「归一不再吃掉 run_id」的落盘证据——之前这里只能断言 model。
	b, err := os.ReadFile(filepath.Join(mem.ScopeDir("global"), "provenance.json"))
	if err != nil {
		t.Fatalf("读 provenance.json：%v", err)
	}
	var prov map[string]struct {
		Source string `json:"source"`
	}
	if err := json.Unmarshal(b, &prov); err != nil {
		t.Fatalf("provenance.json 不是合法 JSON：%v", err)
	}
	if len(prov) != 2 {
		t.Fatalf("provenance 应有 2 条，实得 %d", len(prov))
	}
	for k, v := range prov {
		if v.Source != "refine:"+run.RunID {
			t.Fatalf("provenance source 应保留 run_id（refine:%s），实得 %q（key=%s）", run.RunID, v.Source, k)
		}
	}
}

// refineExecFakeApplier — 记下执行体到底传了什么（不经 Store 的归一，看原始值）。
type refineExecFakeApplier struct {
	scopes  []string
	targets []memory.Target
	ops     []memory.Op
	fail    bool
}

func (f *refineExecFakeApplier) Apply(scope string, t memory.Target, ops []memory.Op) memory.Result {
	f.scopes = append(f.scopes, scope)
	f.targets = append(f.targets, t)
	f.ops = append(f.ops, ops...)
	if f.fail {
		return memory.Result{Success: false, Error: "假拒绝"}
	}
	return memory.Result{Success: true}
}

// TestRefineRunnerOpsShape — 每条事实一条 add，scope=global，Source=refine:<run_id>。
func TestRefineRunnerOpsShape(t *testing.T) {
	ap := &refineExecFakeApplier{}
	var calls int32
	runner := newRefineRunner(ap, refineExecCall("MEMORY: 事实甲\nUSER: 事实乙\n", &calls, nil))

	run, err := runner(context.Background(), "s1b", "user: 甲\nassistant: 乙\n")
	if err != nil {
		t.Fatalf("执行体不该报错：%v", err)
	}
	if len(ap.ops) != 2 || len(ap.targets) != 2 {
		t.Fatalf("应逐条 Apply 两次，实得 ops=%d targets=%d", len(ap.ops), len(ap.targets))
	}
	for i, op := range ap.ops {
		if op.Action != "add" {
			t.Fatalf("第 %d 条 action 应为 add，实得 %q", i+1, op.Action)
		}
		if op.Source != "refine:"+run.RunID {
			t.Fatalf("第 %d 条 source 应为 refine:%s，实得 %q", i+1, run.RunID, op.Source)
		}
		if ap.scopes[i] != "global" {
			t.Fatalf("第 %d 条 scope 应为 global，实得 %q", i+1, ap.scopes[i])
		}
	}
	if ap.targets[0] != memory.TargetMemory || ap.targets[1] != memory.TargetUser {
		t.Fatalf("两店应按事实归属分开：%v", ap.targets)
	}

	// 假 applier 全拒 ⇒ 什么都没写 ⇒ 必须留一条 reason（别装成「回顾过、没东西可写」）。
	ap2 := &refineExecFakeApplier{fail: true}
	run2, err := newRefineRunner(ap2, refineExecCall("MEMORY: 事实丙\n", &calls, nil))(context.Background(), "s1c", "user: 丙\n")
	if err != nil {
		t.Fatalf("记忆被拒不是执行错误：%v", err)
	}
	if run2.WroteMemory || run2.SkippedReason != "memory_rejected" {
		t.Fatalf("全被拒应记 memory_rejected：%+v", run2)
	}
}

// TestRefineRunnerNothing — 模型说「无」⇒ skipped_reason=nothing，且没写任何东西。
func TestRefineRunnerNothing(t *testing.T) {
	mem := refineExecMemStore(t)
	var calls int32
	runner := NewRefineRunner(mem, refineExecCall("无\n", &calls, nil))

	run, err := runner(context.Background(), "s2", "user: 闲聊一句\n")
	if err != nil {
		t.Fatalf("「无」不是错误：%v", err)
	}
	if run.SkippedReason != "nothing" {
		t.Fatalf("skipped_reason 应为 nothing，实得 %q", run.SkippedReason)
	}
	if run.WroteMemory || run.WroteSkill {
		t.Fatalf("「无」不该写任何产物：%+v", run)
	}
	entries, err := mem.Entries("global", memory.TargetMemory)
	if err != nil {
		t.Fatalf("读记忆：%v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("不该有记忆条目，实得 %+v", entries)
	}
}

// TestRefineRunnerBadFormatNoWrite — 坏格式 ⇒ 报错，记忆与技能目录都没动。
func TestRefineRunnerBadFormatNoWrite(t *testing.T) {
	mem := refineExecMemStore(t)
	skills := t.TempDir()
	t.Setenv("ZERG_SKILLS_DIR", skills)

	var calls int32
	runner := NewRefineRunner(mem, refineExecCall("我想了想，这次没有特别要记的。\n", &calls, nil))
	run, err := runner(context.Background(), "s3", "user: 随便聊聊\n")
	if err == nil {
		t.Fatalf("坏格式应报错，实得 %+v", run)
	}

	entries, err := mem.Entries("global", memory.TargetMemory)
	if err != nil {
		t.Fatalf("读记忆：%v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("坏格式不该写记忆，实得 %+v", entries)
	}
	if ents, err := os.ReadDir(skills); err != nil || len(ents) != 0 {
		t.Fatalf("坏格式不该写技能目录：ents=%v err=%v", ents, err)
	}
}

// TestRefineRunnerSkill — 过 lint 的技能写成 SKILL.md；同名第二次不覆盖。
func TestRefineRunnerSkill(t *testing.T) {
	mem := refineExecMemStore(t)
	skills := t.TempDir()
	t.Setenv("ZERG_SKILLS_DIR", skills)

	raw := "SKILL-ID: go-test-isolation\n" +
		"SKILL-BODY:\n" +
		"## 何时使用\n" +
		"- 在仓内跑 go test 之前\n" +
		"## 步骤\n" +
		"1. export ZERG_STATE_DIR=$(mktemp -d)\n" +
		"2. go test -run 'TestX' ./internal/x\n" +
		"END-SKILL\n"

	var calls int32
	runner := NewRefineRunner(mem, refineExecCall(raw, &calls, nil))
	run, err := runner(context.Background(), "s4", "user: 跑测试又污染了真账\n")
	if err != nil {
		t.Fatalf("执行体不该报错：%v", err)
	}
	if !run.WroteSkill || run.WroteMemory {
		t.Fatalf("应写技能、不写记忆：%+v", run)
	}
	path := filepath.Join(skills, "go-test-isolation", "SKILL.md")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("SKILL.md 应存在：%v", err)
	}
	text := string(b)
	for _, want := range []string{"---\nname: go-test-isolation\n", "description: ", "## 何时使用", "## 步骤", run.RunID} {
		if !strings.Contains(text, want) {
			t.Fatalf("SKILL.md 缺 %q：\n%s", want, text)
		}
	}

	// 第二次同名：跳过且不改写既有文件（后台任务覆盖别人技能 = 最难追溯的破坏）。
	sentinel := "已被前一次写入"
	if err := os.WriteFile(path, []byte(sentinel), 0o644); err != nil {
		t.Fatalf("改写哨兵：%v", err)
	}
	run2, err := runner(context.Background(), "s5", "user: 又跑了一遍\n")
	if err != nil {
		t.Fatalf("同名技能不该让整次回顾失败：%v", err)
	}
	if run2.WroteSkill {
		t.Fatalf("同名技能不该再写：%+v", run2)
	}
	if after, _ := os.ReadFile(path); string(after) != sentinel {
		t.Fatalf("既有 SKILL.md 被覆盖了：%q", string(after))
	}
}

// TestRefineRunnerGuards — 空正文不烧模型调用；没注入模型调用 ⇒ 报错（接线侧记 error）。
func TestRefineRunnerGuards(t *testing.T) {
	mem := refineExecMemStore(t)

	var calls int32
	runner := NewRefineRunner(mem, refineExecCall("MEMORY: 不该被读到\n", &calls, nil))
	run, err := runner(context.Background(), "s6", "   \n")
	if err != nil {
		t.Fatalf("空正文不该是错误：%v", err)
	}
	if calls != 0 {
		t.Fatalf("空正文不该调模型，实得 %d 次", calls)
	}
	if run.SkippedReason != "empty_transcript" {
		t.Fatalf("skipped_reason 应为 empty_transcript，实得 %q", run.SkippedReason)
	}

	SetRefineModelCall(nil)
	t.Cleanup(func() { SetRefineModelCall(nil) })
	_, err = NewRefineRunner(mem, nil)(context.Background(), "s7", "user: 有正文\n")
	if err == nil || !strings.Contains(err.Error(), "ModelCall") {
		t.Fatalf("没注入模型调用应报错，实得 %v", err)
	}

	// 注入全局调用：nil 入参时应在调用时取到它（接线侧只 Set 一次即可）。
	SetRefineModelCall(func(_ context.Context, _ string) (string, error) {
		return "", errors.New("全局调用被用了")
	})
	_, err = NewRefineRunner(mem, nil)(context.Background(), "s8", "user: 有正文\n")
	if err == nil || !strings.Contains(err.Error(), "全局调用被用了") {
		t.Fatalf("应回落到 SetRefineModelCall 注入的调用，实得 %v", err)
	}
}
