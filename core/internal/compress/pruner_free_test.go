package compress

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// 余量闸死循环的回归（本闸曾整批跑批闷死：eval 侧 2048/1024 档 10s 超时）。
//
// 病根：带 raw_ptr 的段被卸成占位符后 Tokens 仍 >0、段也仍在窗口里，
// 于是每轮都被选成「最大候选」再卸一次 —— 占位符里的数字越缩越小，token 几乎不降，
// 而循环体不看 ctx、也不看有没有进展。
//
// 这里的三条测试分别钉住三处防呆：ctx 可取消、unload 幂等、进展检测。

// ① unload 幂等：带指针段卸一次就到位，再卸必须返回 false（否则就是空转的燃料）。
func TestUnloadIdempotentRawPtr(t *testing.T) {
	s := &Segment{Kind: KindObservation, Text: strings.Repeat("x", 6000), RawPtr: "/tmp/raw-1.txt", Source: "t"}
	if !unload(s) {
		t.Fatal("首次卸载应返回 true")
	}
	first, firstTok := s.Text, s.Tokens
	if firstTok <= 0 || firstTok >= 1500 {
		t.Fatalf("占位符 token 不合理：%d", firstTok)
	}
	changed := 0
	for i := 0; i < 8; i++ {
		if unload(s) {
			changed++
			continue
		}
		break
	}
	if t.Failed() || changed > 2 {
		t.Fatalf("占位符改写次数异常：%d（应很快收敛）", changed)
	}
	if !strings.Contains(s.Text, "/tmp/raw-1.txt") || s.Tokens != EstimateTokens(s.Text) {
		t.Fatalf("收敛后形态不对：text=%q tokens=%d", s.Text, s.Tokens)
	}
	if !strings.Contains(first, "/tmp/raw-1.txt") {
		t.Fatalf("首次卸载没留指针：%q", first)
	}
	// 收敛后必须稳定：再卸 3 次也不许再改
	for i := 0; i < 3; i++ {
		if unload(s) {
			t.Fatalf("收敛后再卸载仍返回 true（第 %d 次）：%q", i+1, s.Text)
		}
	}
}

// ② unload 幂等：无指针段折叠一次后收敛，不许无限「保头尾」。
func TestUnloadIdempotentFolded(t *testing.T) {
	s := &Segment{Kind: KindObservation, Text: strings.Repeat("y", 5000), Source: "t"}
	if !unload(s) {
		t.Fatal("首次折叠应返回 true")
	}
	if !strings.Contains(s.Text, "已折叠") {
		t.Fatalf("折叠标记缺失：%q", s.Text)
	}
	n := 0
	for unload(s) {
		n++
		if n > 4 {
			t.Fatalf("折叠不收敛：%d 次仍在改", n)
		}
	}
	if !strings.Contains(s.Text, "已折叠") || s.Tokens != EstimateTokens(s.Text) {
		t.Fatalf("收敛后形态不对：text=%q tokens=%d", s.Text, s.Tokens)
	}
}

// ③ 余量闸必须在有限步内收手：卸完「可卸的唯一一条」后，窗口仍在线以上
// （钉住段与最近 N 条不可动），循环不许再转 —— 这就是修前 2048/1024 档卡死的地方。
func TestCompressHeadroomLoopTerminates(t *testing.T) {
	for _, budget := range []int{2048, 1024} {
		budget := budget
		t.Run(strconv.Itoa(budget), func(t *testing.T) {
			segs := []Segment{
				// 钉住的走查结论（不可卸载，且大到让累计永远在线以上）
				seg(KindTrajectory, strings.Repeat("p", 12000), true, ""),
				// 可卸载：带指针的工具输出（单条闸先卸，余量闸不许再「卸」它）
				seg(KindObservation, strings.Repeat("o", 6000), false, "/tmp/raw-1.txt"),
				seg(KindObservation, strings.Repeat("q", 6000), false, "/tmp/raw-2.txt"),
				// 不可卸载：无指针且短于保头尾门槛（折叠也拿不到 token）
				seg(KindObservation, strings.Repeat("s", 400), false, ""),
			}
			pol := DefaultPolicy(budget)

			type res struct {
				out []Segment
				err error
			}
			done := make(chan res, 1)
			go func() {
				out, _, err := (&PrunerFree{}).Compress(context.Background(), segs, pol)
				done <- res{out, err}
			}()
			select {
			case r := <-done:
				if r.err != nil {
					t.Fatalf("Compress: %v", r.err)
				}
				total := TotalTokens(r.out)
				headroomLimit := int(float64(budget) * pol.HeadroomPct)
				t.Logf("budget=%d headroom线=%d 修后 after=%d（>线是应然：钉住段不可动）", budget, headroomLimit, total)
				if total <= 0 {
					t.Fatal("after=0：把窗口掏空了")
				}
				if !strings.Contains(r.out[1].Text, "/tmp/raw-1.txt") {
					t.Fatalf("可卸段没卸：%q", r.out[1].Text)
				}
				if strings.Contains(r.out[0].Text, "已卸载") || strings.Contains(r.out[0].Text, "已折叠") {
					t.Fatal("钉住的段被改了")
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("budget=%d：5s 内没终止 —— 余量闸又在同一段上反复卸载", budget)
			}
		})
	}
}

// ④ ctx 一取消就得收手：循环体每轮都要看 ctx（不是只在进函数时看一次）。
func TestCompressHeadroomLoopHonorsCancel(t *testing.T) {
	segs := []Segment{
		// 每条都在单条闸以下（perOut=250），只能由余量闸处理 ⇒ 必然进 ② 的循环体
		seg(KindObservation, strings.Repeat("a", 800), false, "/tmp/r1.txt"),
		seg(KindObservation, strings.Repeat("b", 800), false, "/tmp/r2.txt"),
		seg(KindObservation, strings.Repeat("c", 800), false, "/tmp/r3.txt"),
		seg(KindTrajectory, strings.Repeat("t", 400), true, ""),
	}
	pol := DefaultPolicy(1000) // perOut=250/token，headroom=700 ⇒ 累计 600+100 撞线
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan error, 1)
	go func() {
		_, _, err := (&PrunerFree{}).Compress(ctx, segs, pol)
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("ctx 已取消却返回 nil —— 循环体没看 ctx")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("ctx 取消后 3s 仍在循环里")
	}
}

// ⑤ 折叠必须带**可执行**回读指针：件路径 + 按「已保留行数」算出来的 offset。
// 判据不只看字面 —— 独立按行重算 offset，再把指针里的 offset 拿去核「中段首字真在这一行」。
func TestFoldPointerCarriesPathAndOffset(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "sample.txt")
	var b strings.Builder
	for i := 1; i <= 400; i++ {
		fmt.Fprintf(&b, "line %03d · 这是一行正文，用来把件撑过六百字。\n", i)
	}
	text := b.String()
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatalf("写夹具件: %v", err)
	}
	s := &Segment{Kind: KindObservation, Text: text, Source: p}
	if !unload(s) {
		t.Fatal("首次折叠应返回 true")
	}

	// 独立算期望 offset：逐行累加 rune（不读折叠实现里的任何中间量）。
	rs := []rune(text)
	lines := strings.Split(text, "\n")
	wantOff, acc := 1, 0
	for i, ln := range lines {
		n := len([]rune(ln)) + 1 // +1 = 换行符
		if acc+n > unloadHeadN {
			wantOff = i + 1
			break
		}
		acc += n
	}
	wantCmd := fmt.Sprintf("可用 zerg work read --path %s --offset %d --limit 200 取回", p, wantOff)
	if !strings.Contains(s.Text, wantCmd) {
		t.Fatalf("指针不合形：\n想看到 %q\n实得   %q", wantCmd, s.Text)
	}
	// 指针必须真指向中段：offset 那一行要含被折掉的首字。
	if wantOff > len(lines) || !strings.Contains(lines[wantOff-1], string(rs[unloadHeadN])) {
		t.Fatalf("offset=%d 没落在中段首字所在行：%q", wantOff, lines[wantOff-1])
	}
	if s.Tokens != EstimateTokens(s.Text) {
		t.Fatalf("Tokens 没跟着折叠后的正文重算：%d", s.Tokens)
	}
}

// ⑥ 拿不到原件路径 ⇒ 明确写「无法回读」，而不是留白、也不是编一条跑不动的命令。
// 三种形态都要覆盖：非件来源（对话真身 Source="loopcore"）、件不存在（指针腐烂）、目录。
func TestFoldPointerSaysUnreadableWithoutPath(t *testing.T) {
	cases := []struct{ name, source string }{
		{"对话路径真身", "loopcore"},
		{"样本 id", "R07"},
		{"件不存在", "core/does/not/exist-xyz.go"},
		{"点的是目录", t.TempDir()},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			s := &Segment{Kind: KindObservation, Text: strings.Repeat("z", 5000), Source: c.source}
			if !unload(s) {
				t.Fatal("首次折叠应返回 true")
			}
			if !strings.Contains(s.Text, "无法回读") {
				t.Fatalf("没写「无法回读」：%q", s.Text)
			}
			if strings.Contains(s.Text, "work read") {
				t.Fatalf("拿不到路径却给了回读命令（假指针）：%q", s.Text)
			}
		})
	}
}

// ⑦ 字数报告必须真实：等于中段真实 rune 数，且**反复折叠不改数**。
// 旧实现用「重算 == 当前文本」判幂等，收敛后字数会被折成标记自身长度（约 20）——
// 这条用例就是钉死那个假读数的。
func TestFoldReportsExactMiddleRunes(t *testing.T) {
	text := strings.Repeat("中", 3000)
	s := &Segment{Kind: KindObservation, Text: text, Source: "loopcore"}
	if !unload(s) {
		t.Fatal("首次折叠应返回 true")
	}
	want := len([]rune(text)) - unloadHeadN - unloadTailN
	mark := fmt.Sprintf("〔中段 %d 字已折叠", want)
	if !strings.Contains(s.Text, mark) {
		t.Fatalf("字数报告不真实：想看到 %q，实得 %q", mark, s.Text)
	}
	first := s.Text
	for i := 0; i < 8; i++ {
		if unload(s) {
			t.Fatalf("折叠后再 unload 仍返回 true（第 %d 次）—— 幂等破了", i+1)
		}
	}
	if s.Text != first {
		t.Fatalf("折叠形态不稳定：\n原 %q\n后 %q", first, s.Text)
	}
	// 头尾字数也要真的保住了：600 + 标记 + 两行换行。
	if !strings.HasPrefix(s.Text, string([]rune(text)[:unloadHeadN])) ||
		!strings.HasSuffix(s.Text, string([]rune(text)[len([]rune(text))-unloadTailN:])) {
		t.Fatal("头 400 / 尾 200 没保住")
	}
}

// ⑧ 短内容零回归：不超过「头 + 尾」门槛的段，一个字都不许动。
func TestUnloadLeavesShortTextAlone(t *testing.T) {
	for _, n := range []int{0, 1, unloadHeadN, unloadHeadN + unloadTailN} {
		s := &Segment{Kind: KindObservation, Text: strings.Repeat("短", n), Source: "loopcore"}
		before := s.Text
		if unload(s) {
			t.Fatalf("n=%d 的短内容被折叠了", n)
		}
		if s.Text != before {
			t.Fatalf("n=%d 的短内容被改了", n)
		}
	}
	// 刚刚越过门槛（601）才折：边界不许提前。
	s := &Segment{Kind: KindObservation, Text: strings.Repeat("界", unloadHeadN+unloadTailN+1), Source: "loopcore"}
	if !unload(s) {
		t.Fatal("601 字应折叠（门槛是 >600）")
	}
	if !strings.Contains(s.Text, "〔中段 1 字已折叠") {
		t.Fatalf("601 字的中段应为 1 字：%q", s.Text)
	}
}

// ⑨ 工具输出（对话路径真身）折叠后必须给**可执行**指针：真件路径 + 表格里认出来的行号。
//
// 修前桥接把 Source 写死 "loopcore"，这一档永远只能写「无法回读」；而只把 Source 换成
// 件路径还不够：工具面的正文是 [成功·N字] ＋ 响应 JSON，真实换行只有包装那几个，
// 数换行会算出 offset=2，把「中段」指回件头 —— 那是另一种假指针。
func TestFoldPointerForToolOutputUsesTableLine(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "big.go")
	var src strings.Builder
	for i := 1; i <= 600; i++ {
		fmt.Fprintf(&src, "line %03d of the file\n", i)
	}
	if err := os.WriteFile(p, []byte(src.String()), 0o644); err != nil {
		t.Fatalf("写夹具件: %v", err)
	}
	text := toolOutputFixture(1, 600)
	s := &Segment{Kind: KindObservation, Text: text, Source: p}
	if !unload(s) {
		t.Fatal("首次折叠应返回 true")
	}
	if want := "可用 zerg work read --path " + p + " --offset "; !strings.Contains(s.Text, want) {
		t.Fatalf("没给带真件路径的指针：%q", s.Text)
	}
	off := pointerOffset(t, s.Text)
	head := string([]rune(text)[:unloadHeadN])
	inHead := map[int]bool{}
	for _, m := range foldRowLineRe.FindAllStringSubmatch(head, -1) {
		n, _ := strconv.Atoi(m[1])
		inHead[n] = true
	}
	if !inHead[off] {
		t.Fatalf("offset=%d 不是头段表格里的行号 %v —— 指针没落在中段", off, inHead)
	}
	if nl := strings.Count(head, "\n") + 1; off <= nl {
		t.Fatalf("offset=%d 仍是「数换行」的老算法（数出来是 %d）：中段会被指回件头", off, nl)
	}
}

// ⑩ 拿不到「件正文」（命令输出）⇒ 照旧「无法回读」，但要说清**重跑哪条命令**，
// 而且 ✗ 不许冒出 work read（那等于编了一条件路径）。
func TestFoldPointerForCommandOutputSaysHowToRefetch(t *testing.T) {
	cmd := "zerg work diff --file core/x.go --max-chars 8000"
	s := &Segment{Kind: KindObservation, Text: strings.Repeat("d", 5000), Source: "cmd:" + cmd}
	if !unload(s) {
		t.Fatal("首次折叠应返回 true")
	}
	if !strings.Contains(s.Text, "无法回读") {
		t.Fatalf("没写「无法回读」：%q", s.Text)
	}
	if !strings.Contains(s.Text, "重跑 "+cmd) {
		t.Fatalf("没给出具体的重新取数命令：%q", s.Text)
	}
	if !strings.Contains(s.Text, "--max-chars 调大") {
		t.Fatalf("命令带窗口旗标却没给建议：%q", s.Text)
	}
	if strings.Contains(s.Text, "work read") {
		t.Fatalf("命令输出却给了 work read 指针（假指针）：%q", s.Text)
	}
}

// ⑪ 命令里的绝对路径带空格又没加引号 ⇒ 贴回去会跑成两条命令。
// 宁可「不给可执行串」，也不许把一条会跑错的命令当「重新取数建议」发出去。
func TestFoldCommandOutputWithUnquotedSpacePathNotReplayed(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "有 空格")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("建目录: %v", err)
	}
	p := filepath.Join(dir, "x.go")
	if err := os.WriteFile(p, []byte("package x\n"), 0o644); err != nil {
		t.Fatalf("写件: %v", err)
	}

	broken := "zerg work diff --file " + p + " --max-chars 8000" // 路径未加引号
	s := &Segment{Kind: KindObservation, Text: strings.Repeat("d", 5000), Source: "cmd:" + broken}
	if !unload(s) {
		t.Fatal("首次折叠应返回 true")
	}
	if !strings.Contains(s.Text, "无法回读") {
		t.Fatalf("没写「无法回读」：%q", s.Text)
	}
	if strings.Contains(s.Text, "重跑 zerg") {
		t.Fatalf("把一条会跑错的命令当建议给出去了：%q", s.Text)
	}
	if !strings.Contains(s.Text, "未加引号") {
		t.Fatalf("没说清为什么不能重放：%q", s.Text)
	}

	// 同一件加上引号 ⇒ 可以重放，且带窗口建议。
	quoted := "zerg work diff --file '" + p + "' --max-chars 8000"
	s2 := &Segment{Kind: KindObservation, Text: strings.Repeat("d", 5000), Source: "cmd:" + quoted}
	if !unload(s2) {
		t.Fatal("首次折叠应返回 true")
	}
	if !strings.Contains(s2.Text, "重跑 "+quoted) {
		t.Fatalf("加引号后仍不敢给命令：%q", s2.Text)
	}
	if !strings.Contains(s2.Text, "--max-chars 调大") {
		t.Fatalf("命令带窗口旗标却没给建议：%q", s2.Text)
	}
}

// toolOutputFixture —— 工具面真身：包装 ＋ 响应 JSON（换行/制表已转义）＋ work read 的 TSV 行。
func toolOutputFixture(from, to int) string {
	var b strings.Builder
	b.WriteString("[成功·9800字] <tool_response>\n")
	b.WriteString("{\"name\": \"zerg\", \"content\": \"rc=0\\n[EXEC x-1a2b3c4d] 取证凭据\\n--- stdout ---")
	for i := from; i <= to; i++ {
		fmt.Fprintf(&b, "\\n%d\\tline %03d of the file", i, i)
	}
	b.WriteString("\"}</tool_response>")
	return b.String()
}

var foldPointerOffsetRe = regexp.MustCompile("--offset ([0-9]+)")

func pointerOffset(t *testing.T, s string) int {
	t.Helper()
	m := foldPointerOffsetRe.FindStringSubmatch(s)
	if len(m) != 2 {
		t.Fatalf("指针里没有 --offset：%q", s)
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		t.Fatalf("offset 不是数字：%q", m[1])
	}
	return n
}
