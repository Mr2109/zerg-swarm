package cocoon

// backend_seatbelt_profile_test.go — seatbelt profile 的**形状**（纯函数，任何平台都能判）。
//
// 为什么这份不带 `//go:build darwin`：profile 是字符串，拼得对不对与宿主平台无关；
// 而「sandbox-exec 真跑」只有 darwin 能判（见 backend_seatbelt_it_darwin_test.go）。
// 分开后 CI 在 linux 上也能打住「有人把 (deny default) 删了」这种改坏。

import (
	"strings"
	"testing"
)

func TestSeatbeltProfileShape(t *testing.T) {
	prof, err := seatbeltProfile(seatbeltProfileOptions{
		ExecDirs:     seatbeltDefaultExecDirs,
		WritableDirs: []string{"/tmp/cocoon-1/tmp"},
	})
	if err != nil {
		t.Fatalf("拼 profile 失败：%v", err)
	}

	// ★ 五条「缺一条就不是隔离」的硬要求（顺序也有意义：deny default 必须在 allow 之前）。
	want := []string{
		"(version 1)",    // 缺它 sandbox-exec 退 65（实测）
		"(deny default)", // 真正的闸
		"(deny network*)",
		"(allow file-read*)", // 只读根
		"(allow process-fork)",
		"(allow process-exec ",
		"(allow sysctl-read)",
		"(allow mach-lookup)",
		"(allow file-write* ",
	}
	pos := 0
	for _, w := range want {
		i := strings.Index(prof[pos:], w)
		if i < 0 {
			t.Fatalf("profile 缺 %q（或顺序不对）：\n%s", w, prof)
		}
		pos += i + len(w)
	}
	// 只读根：不许出现 file-write* 的全放行档（那等于把「只读」这条删掉）。
	if strings.Contains(prof, "(allow file-write*)\n") {
		t.Fatalf("profile 里出现了 file-write* 全放行：\n%s", prof)
	}
	// 可写面必须只落在给的那一个目录上。
	if !strings.Contains(prof, `(subpath "/tmp/cocoon-1/tmp")`) {
		t.Fatalf("文件写白名单里缺少茧内可写面：\n%s", prof)
	}
	// 设备白名必须在（不给的话 `> /dev/null` 都会被拒 —— 实测 rc=1）。
	if !strings.Contains(prof, `(literal "/dev/null")`) {
		t.Fatalf("缺 /dev/null 写白名（服务第一行日志就会死）：\n%s", prof)
	}
}

// TestSeatbeltProfileNetworkSwitch — 网络档只有一位：false ⇒ deny，true ⇒ allow。
//
// 负控的**代码面**：这一位翻过去，profile 里的那一行必须跟着翻 —— 否则「去掉禁网」
// 这件事在代码里根本不存在（那就没法证明网闸有牙）。
func TestSeatbeltProfileNetworkSwitch(t *testing.T) {
	denyProf, err := seatbeltProfile(seatbeltProfileOptions{ExecDirs: seatbeltDefaultExecDirs})
	if err != nil {
		t.Fatalf("拼 deny profile 失败：%v", err)
	}
	if !strings.Contains(denyProf, "(deny network*)") || strings.Contains(denyProf, "(allow network*)") {
		t.Fatalf("缺省档必须拒网：\n%s", denyProf)
	}
	allowProf, err := seatbeltProfile(seatbeltProfileOptions{ExecDirs: seatbeltDefaultExecDirs, AllowNetwork: true})
	if err != nil {
		t.Fatalf("拼 allow profile 失败：%v", err)
	}
	if !strings.Contains(allowProf, "(allow network*)") || strings.Contains(allowProf, "(deny network*)") {
		t.Fatalf("AllowNetwork=true 时必须放开网络：\n%s", allowProf)
	}
	// ★ 除了那一行，两份 profile 其余部分必须逐字相同（不然「翻这一位」就不只是翻网络）。
	denyRest := strings.ReplaceAll(denyProf, "(deny network*)", "(x)")
	allowRest := strings.ReplaceAll(allowProf, "(allow network*)", "(x)")
	if denyRest != allowRest {
		t.Fatalf("网络档之外的部分不该变：\n denv=%q\n allow=%q", denyRest, allowRest)
	}
}

// TestSeatbeltProfileRejectsBadPaths — profile 里拼不进去的路径必须报错，不许「拼进去再说」。
func TestSeatbeltProfileRejectsBadPaths(t *testing.T) {
	cases := []struct {
		name string
		opt  seatbeltProfileOptions
		want string
	}{
		{"引号", seatbeltProfileOptions{ExecDirs: []string{`/tmp/a"b`}}, "引号"},
		{"反斜杠", seatbeltProfileOptions{ExecDirs: []string{`/tmp/a\b`}}, "引号"},
		{"相对路径", seatbeltProfileOptions{ExecDirs: []string{"tmp/rel"}}, "绝对路径"},
		{"没有 exec 白名单", seatbeltProfileOptions{}, "process-exec"},
	}
	for _, c := range cases {
		if _, err := seatbeltProfile(c.opt); err == nil {
			t.Errorf("%s: 应当报错，却拼出去了", c.name)
		} else if !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: 报错文案该含 %q，得到 %v", c.name, c.want, err)
		}
	}
}

// TestSeatbeltResultNormalization — 结果归一（超时压过退出码/信号；信号杀 128+n）。
func TestSeatbeltResultNormalization(t *testing.T) {
	res, err := seatbeltResult(0, 0, false, []byte("ok"), nil, 5)
	if err != nil || !res.Success() {
		t.Fatalf("RC=0 应成功：%+v %v", res, err)
	}
	res, err = seatbeltResult(7, 0, false, nil, nil, 5)
	if err != nil || res.RC != 7 || res.Success() {
		t.Fatalf("RC=7 应原样透传且不算成功：%+v %v", res, err)
	}
	res, err = seatbeltResult(0, 15, false, nil, nil, 5)
	if err != nil || res.Signal != "SIGTERM" || res.RC != 143 {
		t.Fatalf("信号杀应报 SIGTERM/143：%+v %v", res, err)
	}
	res, err = seatbeltResult(143, 15, true, nil, nil, 5)
	if err != nil || !res.TimedOut || res.RC != RCTimeout || res.Signal != "" {
		t.Fatalf("超时必须是 TimedOut + RC=124 + 空信号：%+v %v", res, err)
	}
}
