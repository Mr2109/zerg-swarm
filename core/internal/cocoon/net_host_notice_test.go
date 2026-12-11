// net_host_notice_test.go — #99「host 网络档必打一行警告」的四格判据（本机可验）。
//
// 四格（判据是「stderr 上有没有那一行」，不是「旗标插没插对」——后者由
// TestNsjailNetFromSpec 单独守）：
//
//	① none      ⇒ 无警告
//	② host      ⇒ **恰一行**警告（且含「为何默认不用 host」）
//	③ 未知值     ⇒ 无警告（手搓 Spec 的路径；兜底往更隔离那一侧走）
//	④ 未给       ⇒ 无警告（nil 契约 / 不写这个键 = 缺省断网）
//
// ★ 为什么这一件能在 macOS 上跑：档位落地是纯函数（nsjailApplyNetNoticing 在无 build tag 的
//
//	文件里，见 net_host_notice.go）。真拉起 nsjail 才需要 linux —— 那部分见 README 的 [A] 栏。
package cocoon

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// TestNsjailNetNoticeFourCells — 四格：只有 host 打，且只打一行。
func TestNsjailNetNoticeFourCells(t *testing.T) {
	const inst = "cocoon-net-1"
	argv := []string{"/bin/sh", "-c", "true"}
	base := nsjailExecArgv(nil, nil, "/", "", argv)

	cases := []struct {
		name string
		spec *Spec
		warn bool // 是否该打警告
		flag int  // 期望 --disable_clone_newnet 出现次数
	}{
		{"① none（显式断网档）", &Spec{Cocoon: CocoonSpec{Net: NetNone}}, false, 0},
		{"② host（显式共享宿主 netns）", &Spec{Cocoon: CocoonSpec{Net: NetHost}}, true, 1},
		{"③ 未知值（手搓 Spec）", &Spec{Cocoon: CocoonSpec{Net: "bridge"}}, false, 0},
		{"④ 未给（nil 契约）", nil, false, 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var warn bytes.Buffer
			got := nsjailApplyNetNoticing(&warn, inst, base, tc.spec)

			// (1) 警告面：host 恰一行，其余零行。
			lines := splitNonEmpty(warn.String())
			if tc.warn {
				if len(lines) != 1 {
					t.Fatalf("host 档必须在 stderr 上**恰一行**警告，实得 %d 行: %q", len(lines), warn.String())
				}
				line := lines[0]
				for _, must := range []string{
					"警告：net=host",         // 说得清是哪一档
					"共享宿主 netns",          // 说清这一档是什么
					"茧**能出网**",            // 说清代价
					"为何默认不用 host",         // ★ #99 的判据：必须回答「为什么不默认 host」
					"隔离是承诺",               // 以及答案本身
					`inst="` + inst + `"`, // 定位到哪座茧
				} {
					if !strings.Contains(line, must) {
						t.Fatalf("警告行缺 %q:\n%s", must, line)
					}
				}
				if strings.Count(line, "\n") != 0 {
					t.Fatalf("警告必须是单行（内嵌换行会把一行审计/日志打散）: %q", line)
				}
			} else if len(lines) != 0 {
				t.Fatalf("%s 档不该有任何警告，实得 %d 行: %q", tc.name, len(lines), warn.String())
			}

			// (2) 旗标面：警告与「真拼没拼 host 旗标」必须同进同退（唯一判定点）。
			if n := argCount(got, "--disable_clone_newnet"); n != tc.flag {
				t.Fatalf("--disable_clone_newnet 出现 %d 次，want %d：%v", n, tc.flag, got)
			}
			// (3) 茧内 argv 逐字不变、仍在 `--` 之后（警告不许碰用户命令）。
			sep := -1
			for i, a := range got {
				if a == "--" {
					sep = i
					break
				}
			}
			if sep < 0 || strings.Join(got[sep+1:], "\x00") != strings.Join(argv, "\x00") {
				t.Fatalf("`--` 之后的 argv 被改动了：%v", got)
			}
		})
	}
}

// TestNsjailNetNoticeNilWriterNotSilent — ★ 不给 writer ≠ 免除警告：兜到 os.Stderr。
//
// 判据不看 stderr 的内容（那会把测试绑到进程级 fd 上），而是判「该打的那一格仍然是 need=true」，
// 且 nil writer 的调用**不 panic**（真落点由 netWarnWriter() 兜到 os.Stderr）。
func TestNsjailNetNoticeNilWriterNotSilent(t *testing.T) {
	host := &Spec{Cocoon: CocoonSpec{Net: NetHost}}
	line, need := nsjailNetNotice("cocoon-nil-w", host)
	if !need || line == "" {
		t.Fatalf("host 档的 need 必须为 true（nil writer 不是免除警告的理由）")
	}
	argv := []string{"/bin/sh", "-c", "true"}
	got := nsjailApplyNetNoticing(nil, "cocoon-nil-w", nsjailExecArgv(nil, nil, "/", "", argv), host)
	if argCount(got, "--disable_clone_newnet") != 1 {
		t.Fatalf("nil writer 时旗标仍须拼上：%v", got)
	}

	// 负控同格：none / 未知值 / 未给 的 need 一律 false（不许「喊了但没开」）。
	for _, spec := range []*Spec{
		{Cocoon: CocoonSpec{Net: NetNone}},
		{Cocoon: CocoonSpec{Net: "bridge"}},
		{Cocoon: CocoonSpec{Net: ""}},
		nil,
	} {
		if l, n := nsjailNetNotice("x", spec); n || l != "" {
			t.Fatalf("非 host 档不该 need（spec=%+v）: line=%q need=%v", spec, l, n)
		}
	}
}

// TestNsjailNetWarnWriterDefault — 后端字段缺省兜到 os.Stderr（不是「没有就不喊」）。
func TestNsjailNetWarnWriterDefault(t *testing.T) {
	var nilBackend *NsjailBackend
	for _, b := range []*NsjailBackend{nilBackend, {}} {
		if w := b.netWarnWriter(); w == nil {
			t.Fatalf("netWarnWriter 不许返回 nil（静默的 host 正是 #99 要堵的）")
		}
	}
	var buf bytes.Buffer
	b := &NsjailBackend{NetWarn: &buf}
	b.netWarnWriter().Write([]byte("x\n"))
	if buf.String() != "x\n" {
		t.Fatalf("注入的 writer 没被用上：%q", buf.String())
	}
}

// TestNsjailExecWiringNoticingOnly — ★ 静态守卫：Exec（linux-only 文件，本机跑不到）必须走
// 「先喊再拼」的那一条，不许绕过警告直接拼旗标。
//
// ★ 为什么用读源码这种笨办法：backend_nsjail.go 带 `//go:build linux`，本机（darwin）编不到它，
//
//	而「有没有绕过」恰恰是 #99 的全部内容 —— 一个能在 macOS 上跑的静态判据，好过一句
//	「等 linux 上再看」。它的极限也写明：只管文本层（改名/换封装要一起改这条）。
//	★ 编译层面的真判据是 GOOS=linux go build/vet（见 README 的验证记录）。
func TestNsjailExecWiringNoticingOnly(t *testing.T) {
	src, err := os.ReadFile("backend_nsjail.go")
	if err != nil {
		t.Fatalf("读 backend_nsjail.go 失败: %v", err)
	}
	body := string(src)
	if !strings.Contains(body, "nsjailApplyNetNoticing(") {
		t.Fatalf("Exec 没有走 nsjailApplyNetNoticing（host 档将**无警告**）：#99 的唯一拦点丢了")
	}
	if strings.Contains(body, "nsjailApplyNet(args") {
		t.Fatalf("Exec 仍在直接调 nsjailApplyNet(args…)：绕过警告的路径必须消失")
	}
}

// splitNonEmpty — 按行拆，丢掉空行（\r 也丢：跨平台口径）。
func splitNonEmpty(s string) []string {
	var out []string
	for _, ln := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(ln) != "" {
			out = append(out, ln)
		}
	}
	return out
}
