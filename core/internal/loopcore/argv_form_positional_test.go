package loopcore

import "testing"

// 第四路的两处形态缺口（2026-12-05 活面实测）· 两态（修前 RED）
//
// 实测：一条 `zerg fs write … --replace …` 真落件成功（审计行已落、sha 变了），判词却报
// `tool写=0 · repo落件=0 ⇒ partial(no_write)` —— 两个原因：
//   ① 工具面把 argv 传成**JSON 字符串**（不是数组）⇒ `isWriteSubcommandCall` 的
//      `[]any/[]string` 两支都落空，写类调用被当成非写；
//   ② `zerg fs write` 的目标件是**第一个位置参数**（不是 `path`/`--path`/`-p`）⇒ 落点解析不到。
// 修法都是客观解析（✗ 不猜）：JSON 串按 token 读；写面动作的第一个位置参数就是件。

func TestWriteCountArgvFormAndPositionalTarget(t *testing.T) {
	root := "/Users/ms01/00Zerg"
	args := map[string]any{
		"command": "",
		"argv":    `["zerg", "fs", "write", "core/cmd/zerg/probe_pos.md", "--content-file", "/tmp/x.md", "--yes"]`,
	}
	if !isWriteSubcommandCall("zerg", args) {
		t.Errorf("① argv 是 JSON 串时必须认写面子命令（实得 false）")
	}
	if !writeTargetsInsideRepo(args, root) {
		t.Errorf("② 写面动作的第一个位置参数就是目标件 ⇒ 必须算仓内落件（实得 false）")
	}
	// 负控①：位置参数在仓外 ⇒ 不算仓内落件
	if writeTargetsInsideRepo(map[string]any{"command": "zerg fs write ../outside/x.md --yes"}, root) {
		t.Errorf("仓外位置参数被算成仓内落件")
	}
	// 负控②：读面动作的位置参数不是落件
	if writeTargetsInsideRepo(map[string]any{"command": "zerg code show core/cmd/zerg/x.go"}, root) {
		t.Errorf("读面动作不该算落件")
	}
	// 负控③：真数组形态照旧（不许把既有行为改坏）
	if !isWriteSubcommandCall("zerg", map[string]any{"argv": []any{"zerg", "dev", "edit", "--proposal", "DEV-1", "--file", "core/x.go"}}) {
		t.Errorf("既有数组形态的识别被改坏")
	}
}
