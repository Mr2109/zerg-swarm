package loopcore

// compress_compact_path_test.go — 压缩·05（迁移回退开关）：ZERG_CHAT_COMPACT 三态。
//
// 要什么：线上新压缩出问题时，**不改代码、不重编**就能退回旧的粗压路径；
// 写成非法值时**拒启**（而不是默默按某个默认跑 —— 那会造出「以为退了、其实没退」）。
//
// 四组判据（与本任务验收逐条对应）：
//  ① 未设 / on        ⇒ 新路径（默认），短会话不触发压缩；
//  ② off              ⇒ 旧路径，且与 CompactToolResults 的产物**逐字节**相等（不调摘要器）；
//  ③ 非法值           ⇒ InitCompactPath 报错 + 日志点名值 + 「拒启」，且不静默切旧路；
//  ④ 开关不改变存储面 ⇒ 两档都不改调用方持有的历史、不落任何盘。
//
// 另一枚共存判据：ZERG_COMPRESSOR_ON（管「要不要加载压缩器」）与本开关（管「走哪条路径」）
// 各读各的 env：本开关不读、不写、不覆盖它。

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

// compactPathSession —— 13 条消息、6 条工具结果（每条 >100 rune）：旧路径必然真截断
// （toolCount 6 > keepRecent 3 且 len > 8）。
func compactPathSession() []map[string]any {
	msgs := []map[string]any{{"role": "system", "content": "约束：不许 sudo"}}
	for i := 0; i < 6; i++ {
		msgs = append(msgs, map[string]any{
			"role":    "user",
			"content": fmt.Sprintf("第 %d 步：跑 gate", i),
		})
		msgs = append(msgs, map[string]any{
			"role":         "tool",
			"tool_call_id": fmt.Sprintf("call-%d", i),
			"content":      strings.Repeat("命令输出 core/internal/x.go 通过 ", 12),
		})
	}
	return msgs
}

// compactPathCopy —— 深拷贝一份（对拍基准用；✗ 让两条路径共享同一批 map）。
func compactPathCopy(in []map[string]any) []map[string]any {
	b, _ := json.Marshal(in)
	var out []map[string]any
	_ = json.Unmarshal(b, &out)
	return out
}

// compactPathFiles —— 目录下的全部文件（相对路径）。用来证明「一个字节都没落」。
func compactPathFiles(t *testing.T, root string) []string {
	t.Helper()
	out := []string{}
	err := filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return rerr
		}
		out = append(out, rel)
		return nil
	})
	if err != nil {
		t.Fatalf("遍历状态目录失败：%v", err)
	}
	return out
}

// ① 未设 ⇒ 新路径（默认）；on ⇒ 同样新路径。
func TestCompactPathDefaultsToNew(t *testing.T) {
	t.Setenv(CompactPathEnv, "")
	if got := compactPath(); got != CompactPathNew {
		t.Fatalf("未设 %s 时应走新路径，实测 Label=%s", CompactPathEnv, got.Label())
	}
	if err := InitCompactPath(); err != nil {
		t.Fatalf("未设是默认档，不该报错：%v", err)
	}
	// 新路径的真行为：2 条消息远不到门槛 ⇒ 不触发（旧路径会无条件跑一遍）。
	short := []map[string]any{
		{"role": "user", "content": "在"},
		{"role": "assistant", "content": "在的"},
	}
	if shouldCompact(short, Config{}) {
		t.Fatalf("新路径下 %d 条消息不该触发压缩", len(short))
	}

	for _, on := range []string{"on", "ON", " on ", "1", "true"} {
		t.Setenv(CompactPathEnv, on)
		if got := compactPath(); got != CompactPathNew {
			t.Fatalf("%s=%q 应落到新路径，实测 Label=%s", CompactPathEnv, on, got.Label())
		}
	}
}

// ② off ⇒ 旧路径，产物与 CompactToolResults 逐字节相等，且一次摘要器都不调。
func TestCompactPathOffUsesLegacyVerbatim(t *testing.T) {
	t.Setenv(CompactPathEnv, "off")
	cfg := Config{KeepRecent: 3, CompactBudget: 200}
	msgs := compactPathSession()

	// 旧行为基准：同一份输入的另一份副本，直接喂 pre-#11b 的 CompactToolResults。
	want := CompactToolResults(compactPathCopy(msgs), cfg.KeepRecent)
	if reflect.DeepEqual(want, msgs) {
		t.Fatalf("基准无效：这组会话在旧路径下应当真被截断")
	}

	// 旧路径没有阈值门 ⇒ 一条 2 消息的短会话也应放行（够不够条件由 CompactToolResults 自己判）。
	tiny := []map[string]any{{"role": "user", "content": "在"}}
	if !shouldCompact(tiny, cfg) {
		t.Fatalf("%s=off 时 shouldCompact 应恒放行（旧实现没有阈值门）", CompactPathEnv)
	}

	var inferCalls int64
	d := Deps{Infer: func(ctx context.Context, model, sysPrompt string,
		m []map[string]any, onDelta func(deltaType, text string), tools []map[string]any) (*Response, error) {
		atomic.AddInt64(&inferCalls, 1)
		return &Response{Content: "旧路径不该走摘要器"}, nil
	}}

	got, ok := compactMessagesViaCompress(context.Background(), cfg, "test-model", d, msgs)
	if !ok {
		t.Fatalf("%s=off 时旧路径必须交回结果（第二个返回值恒 true）", CompactPathEnv)
	}
	if n := atomic.LoadInt64(&inferCalls); n != 0 {
		t.Fatalf("旧路径不得调用摘要器，实测调用 %d 次", n)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("旧路径产物与 CompactToolResults 不相等\n got=%v\nwant=%v", got, want)
	}
	gotB, _ := json.Marshal(got)
	wantB, _ := json.Marshal(want)
	if !bytes.Equal(gotB, wantB) {
		t.Fatalf("逐字节对拍失败\n got=%s\nwant=%s", gotB, wantB)
	}

	// 预压（rec != nil）是新路径机制 ⇒ 旧路径不跑、不留摘要。
	rec := &compactRecorder{}
	if _, ok := compactMessagesViaCompressMode(context.Background(), cfg, "test-model", d, msgs, rec); ok || len(rec.list()) != 0 {
		t.Fatalf("旧路径下预压应被跳过（ok=%v segs=%d）", ok, len(rec.list()))
	}
}

// ③a 三态启动行（格式契约）：未设 ⇒ 新 · off ⇒ 旧 · 非法 ⇒ 拒启（并点名值）。
// 这三行就是线上排查时第一眼要看的东西，格式写死在这里，不许各调用点自己发挥。
func TestCompactPathStartupLines(t *testing.T) {
	cases := []struct {
		val      string
		wantLine string
		wantErr  bool
	}{
		{"", "[chat] compact 路径=新（ZERG_CHAT_COMPACT=未设）", false},
		{"off", "[chat] compact 路径=旧（ZERG_CHAT_COMPACT=off）", false},
		{"yes", "[chat] compact 路径=拒启（ZERG_CHAT_COMPACT=yes）", true},
	}
	for _, c := range cases {
		t.Setenv(CompactPathEnv, c.val)
		var buf bytes.Buffer
		prev := log.Writer()
		log.SetOutput(&buf)
		err := InitCompactPath()
		log.SetOutput(prev)

		line := strings.TrimSpace(buf.String())
		t.Logf("ZERG_CHAT_COMPACT=%-3q ⇒ %s", c.val, line)
		if !strings.Contains(line, c.wantLine) {
			t.Fatalf("启动行应含 %q，实测 %q", c.wantLine, line)
		}
		if (err != nil) != c.wantErr {
			t.Fatalf("%q：err=%v，wantErr=%v", c.val, err, c.wantErr)
		}
	}
}

// ③ 非法值 ⇒ 报错拒启：返回错误、日志点名值、且不静默落到旧路。
func TestCompactPathIllegalRefusesStart(t *testing.T) {
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(prev)

	for _, bad := range []string{"yes", "legacy2", "新"} {
		t.Setenv(CompactPathEnv, bad)

		if _, err := ParseCompactPath(bad); err == nil {
			t.Fatalf("%q 应被判非法", bad)
		}

		buf.Reset()
		err := InitCompactPath()
		if err == nil {
			t.Fatalf("%s=%q 必须拒启，实测放行", CompactPathEnv, bad)
		}
		msg := err.Error()
		if !strings.Contains(msg, CompactPathEnv) || !strings.Contains(msg, bad) {
			t.Fatalf("拒启错误必须点名变量与值，实测 %q", msg)
		}
		line := buf.String()
		if !strings.Contains(line, "路径=拒启") {
			t.Fatalf("启动日志必须写「路径=拒启」，实测 %q", line)
		}
		if !strings.Contains(line, CompactPathEnv+"="+bad) {
			t.Fatalf("启动日志必须点名非法值，实测 %q", line)
		}
		// 不默默回落：拒启档在运行期取用点不得被解释成「旧路径」。
		if got := compactPath(); got != CompactPathNew {
			t.Fatalf("非法值不许静默切到 %s 路径", got.Label())
		}
	}

	// 合法档不产生「拒启」行（正控，防判据恒真）。
	buf.Reset()
	t.Setenv(CompactPathEnv, "off")
	if err := InitCompactPath(); err != nil {
		t.Fatalf("off 是合法值，不该报错：%v", err)
	}
	if strings.Contains(buf.String(), "拒启") {
		t.Fatalf("合法档不该出现拒启行：%q", buf.String())
	}
	if !strings.Contains(buf.String(), "[chat] compact 路径=旧（ZERG_CHAT_COMPACT=off）") {
		t.Fatalf("启动行格式不符：%q", buf.String())
	}
}

// ④ 开关不改变存储面：两档都不动调用方持有的历史（chat.db 的真源），也不落任何文件。
func TestCompactPathDoesNotMoveStorageSurface(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", stateDir)
	t.Setenv(CompactLegacyEnv, "") // 本判据只看路径开关，✗ 被「完全不压缩」那枚搅进来

	cfg := Config{KeepRecent: 3, CompactBudget: 200}
	d := fakeDeps(&Response{Content: "摘要：6 步 gate 全过"}, nil)

	for _, v := range []string{"", "off"} {
		t.Setenv(CompactPathEnv, v)
		msgs := compactPathSession()
		before, _ := json.Marshal(msgs)
		if _, ok := compactMessagesViaCompress(context.Background(), cfg, "test-model", d, msgs); !ok {
			t.Fatalf("%q：压缩应返回结果", v)
		}
		after, _ := json.Marshal(msgs)
		if !bytes.Equal(before, after) {
			t.Fatalf("%q：压缩不得原地改调用方历史（存储面真源）\nbefore=%s\nafter=%s", v, before, after)
		}
		if files := compactPathFiles(t, stateDir); len(files) != 0 {
			t.Fatalf("%q：压缩路径不该落任何盘，实测 %v", v, files)
		}
	}
}

// 共存：ZERG_COMPRESSOR_ON 管「要不要加载压缩器」，ZERG_CHAT_COMPACT 管「走哪条路径」。
// 两枚同时设成任意组合都各自生效；本开关不读、不改写那枚。
func TestCompactPathCoexistsWithCompressorOn(t *testing.T) {
	cases := []struct {
		compressor string
		compact    string
		want       CompactPath
	}{
		{"1", "", CompactPathNew},
		{"1", "off", CompactPathLegacy},
		{"0", "off", CompactPathLegacy},
		{"0", "on", CompactPathNew},
		{"", "", CompactPathNew},
	}
	for _, c := range cases {
		t.Setenv("ZERG_COMPRESSOR_ON", c.compressor)
		t.Setenv(CompactPathEnv, c.compact)
		if got := compactPath(); got != c.want {
			t.Fatalf("COMPRESSOR_ON=%q COMPACT=%q 应得 %s 路径，实测 %s",
				c.compressor, c.compact, c.want.Label(), got.Label())
		}
		if got := os.Getenv("ZERG_COMPRESSOR_ON"); got != c.compressor {
			t.Fatalf("本开关不得改写 ZERG_COMPRESSOR_ON：want %q got %q", c.compressor, got)
		}
		// 非法组合也不该把「压缩器开关」拖下水：错误只点名本开关。
		t.Setenv(CompactPathEnv, "maybe")
		if err := InitCompactPath(); err == nil {
			t.Fatalf("maybe 应拒启")
		} else if strings.Contains(err.Error(), "ZERG_COMPRESSOR_ON") {
			t.Fatalf("拒启判词不该扯上 ZERG_COMPRESSOR_ON：%v", err)
		}
	}
}
