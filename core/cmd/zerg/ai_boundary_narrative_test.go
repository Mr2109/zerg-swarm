// ai_boundary_narrative_test.go —— GAP-20261109-11：sudo 词检只认**会被执行的参数位**。
//
// 病（实测）：销案证据要如实写「用户亲手做了什么」，旧口径对全部 argv 做词检 ⇒
// 一句如实叙述就让整条命令被拒，只能改写成转述（等于逼人把事实说含糊）。
//
// 五格：
//
//	① 叙述旗标的值里出现 ⇒ 放行（--text "…sudo…"）
//	② --flag=值 写法同样放行（--evidence=…sudo…）
//	③ 可执行旗标 ⇒ 照旧拒（--repro-cmd "sudo …"）
//	④ 位置参数 ⇒ 照旧拒（zerg sudo status）
//	⑤ 负控：叙述旗标放过之后，紧随其后的**另一个**可执行参数仍要被检出来
package main

import "testing"

func TestSudoRefusal_NarrativeFieldAllowed(t *testing.T) {
	if hit, ok := sudoRefusal([]string{"gap", "note", "GAP-x", "--text", "记录：用户用 sudo 删了该件"}); ok {
		t.Fatalf("叙述字段被词检拦了：%q —— 如实写事实不该被拒", hit)
	}
	if hit, ok := sudoRefusal([]string{"gap", "set-state", "GAP-x", "--evidence=用户用 sudo 删除"}); ok {
		t.Fatalf("`--flag=值` 写法没被豁免：%q", hit)
	}
}

func TestSudoRefusal_ExecutableFieldStillBlocked(t *testing.T) {
	if _, ok := sudoRefusal([]string{"gap", "add", "--repro-cmd", "sudo rm -rf /tmp/x"}); !ok {
		t.Fatal("可执行字段 --repro-cmd 里的 sudo 竟然放行了 —— 这才是这道闸要挡的东西")
	}
	if _, ok := sudoRefusal([]string{"gap", "add", "--verify-cmd", "sudo zerg gap ls"}); !ok {
		t.Fatal("--verify-cmd 里的 sudo 竟然放行了")
	}
}

func TestSudoRefusal_PositionalStillBlocked(t *testing.T) {
	if _, ok := sudoRefusal([]string{"sudo", "status"}); !ok {
		t.Fatal("位置参数 sudo 竟然放行了")
	}
}

// ⑤ 负控：跳过叙述值之后，扫描必须继续（不能把整条 argv 都跳过）。
func TestSudoRefusal_ResumesAfterNarrativeValue(t *testing.T) {
	if _, ok := sudoRefusal([]string{"gap", "add", "--text", "用户 sudo 删除", "--repro-cmd", "sudo rm -rf /tmp/x"}); !ok {
		t.Fatal("跳过一个叙述值后没继续扫 —— 后面的可执行参数被漏检")
	}
}
