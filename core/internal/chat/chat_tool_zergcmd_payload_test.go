package chat

// chat_tool_zergcmd_payload_test.go —— 载荷豁免面的判据（2026-11-07 扩）
//
// 病灶：`fs write --replace '[{"old":"a; b","new":"c"}]'` 的补丁内容里只要出现 `; | & < >`
// （Go 代码里遍地都是），就被 zergCmdBannedSeqs 当 shell 元字符拒执 ⇒ 对话永远改不进 Go 件。
// 执行面是 exec.Command 直调、不经 shell ⇒ 这些字符在 argv 里没有注入语义。
//
// 钉住四件事：
//  ① `--replace` / `--content` 的值免扫 `; | & < >`（fs write 数据面）
//  ② 载荷**之外**的 arg 仍要被扫（不许借载荷夹带）
//  ③ `--replace-inline` 仍要求合法补丁 JSON（非法 ⇒ 退回全扫，原口径不松）
//  ④ 反引号 / `$(` / 字面换行 任何位置恒禁

import (
	"strings"
	"testing"
)

func TestZergCmdPayloadExemptionFswrite(t *testing.T) {
	// ① fs write --replace 的补丁里带 `; | > &` ⇒ 免扫
	argv := []string{"zerg", "fs", "write", "core/a.go", "--replace", `[{"old":"if a; b {","new":"x > 0 && y | z"}]`, "--yes"}
	if bad, _ := zergCmdBannedInArgv(argv); bad != "" {
		t.Fatalf("载荷内的元字符不该拒执，实际拒于 %q", bad)
	}
	// ①b fs write --content 整段代码 ⇒ 免扫
	argv2 := []string{"zerg", "fs", "write", "core/a.go", "--content", "if a; b { x > 0 }", "--yes"}
	if bad, _ := zergCmdBannedInArgv(argv2); bad != "" {
		t.Fatalf("--content 的值不该拒执，实际拒于 %q", bad)
	}
	// ② 载荷之外的 arg 仍被扫：--yes; 后面夹带命令
	argv3 := []string{"zerg", "fs", "write", "core/a.go", "--replace", `[{"old":"a","new":"b"}]`, "--yes; rm -rf /"}
	if bad, _ := zergCmdBannedInArgv(argv3); !strings.Contains(bad, ";") {
		t.Fatalf("载荷外出现分号必须拒执，实际 bad=%q", bad)
	}
	// ③ --replace-inline 非法 JSON ⇒ 退回全扫（原口径不松）
	argv4 := []string{"zerg", "dev", "edit", "--replace-inline", `not json; rm -rf /`}
	if bad, _ := zergCmdBannedInArgv(argv4); !strings.Contains(bad, ";") {
		t.Fatalf("--replace-inline 非法载荷必须退回全扫，实际 bad=%q", bad)
	}
	// ④b 载荷里的**字面换行**也免扫（模型把 JSON 排成多行是自然写法）
	argvNL := []string{"zerg", "fs", "write", "core/a.go", "--replace", "[\n  {\"old\":\"a; b\",\n   \"new\":\"c\"}\n]", "--yes"}
	if bad, _ := zergCmdBannedInArgv(argvNL); bad != "" {
		t.Fatalf("载荷内的字面换行不该拒执，实际拒于 %q", bad)
	}
	// ④c 非载荷 arg 里的换行仍拒（整条命令多行 = 串联语义）
	argvNL2 := []string{"zerg", "fs", "write", "core/a.go\nzerg fs read x", "--yes"}
	if bad, _ := zergCmdBannedInArgv(argvNL2); bad == "" {
		t.Fatal("非载荷 arg 的字面换行必须拒执")
	}
	// ④ 载荷里的反引号 / $( 也免扫（Go 源码的结构体 tag 就是反引号）——但它们出现在**非载荷** arg 里仍恒禁
	if bad, _ := zergCmdBannedInArgv([]string{"zerg", "fs", "write", "a.go", "--content", "x := `json:\"k\"`"}); bad != "" {
		t.Fatalf("载荷内的反引号是正常 Go 代码，不该拒执，实际拒于 %q", bad)
	}
	for _, argv5 := range [][]string{
		{"zerg", "fs", "write", "a.go", "`id`"},
		{"zerg", "fs", "write", "a.go", "$(id)"},
	} {
		if bad, _ := zergCmdBannedInArgv(argv5); bad == "" {
			t.Fatalf("非载荷 arg 里的反引号 / $( 应恒禁：%v", argv5)
		}
	}
}
