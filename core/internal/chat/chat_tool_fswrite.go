// chat_tool_fswrite.go —— 对话的**结构化写工具**（write_file / patch_file）：参数即结构。
//
// 为什么要单独开这两门（2026-11-08 · 六条缺陷同源）：
//
//	模型此前只能把「写什么」塞进命令串或 argv（`zerg fs write --content "<整段 JSON>"`），
//	于是引号、分号、反引号、换行、载荷豁免、argv/command 混用这六条坑全落在**字符串转义**上。
//	根因不是转义没写对，而是意图（改这个件这一段）被迫先序列化成一段文本再反序列化。
//	⇒ 这两门让 path/content/old/new/at 各占一个**独立参数**：不经 shell、不经命令串、
//	  不经 JSON 兜一层字符串，模型吐什么字节就是什么字节（含缩进、分号、反引号、换行）。
//
// 与 `zerg fs write` 的关系（✗ 另造一套）：
//
//	后端**直连** internal/write —— BuildPlan → Gate → Apply，与 fs write 的内核档**同一套**
//	允许根（仓根 / 状态目录）、系统目录闭集、符号链接、体积/二进制、身份来源判据，
//	连回执字段（字节数 / 写前写后 sha / 审计落点）都照它的样子印。差别只有两处：
//	  ① 审计由内核 Apply 写（Source=chat.write_file / chat.patch_file），不经 CLI 那份带
//	     confirm/rollback_to 的 CLI 审计形状 —— 对话侧没有 `--yes`、也没有回滚指令要发；
//	  ② 回执里多一行 rc，供模型像 CLI 一样按码分流。
//
// 旧通道不动：`zerg fs write` / `zerg dev edit` / argv 直传全在，本件只加门不拆门。
package chat

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
	zwrite "github.com/Mr2109/zerg-swarm/core/internal/write"
)

const (
	// WriteFileToolName —— 整件写（新建或整件替换）。
	WriteFileToolName = "write_file"
	// PatchFileToolName —— 改一处（old 须恰命中 1 次；at 定点行）。
	PatchFileToolName = "patch_file"
	// FsWriteToolName / FsPatchToolName / FsReadToolName —— T7 要的 fs_* 命名（2026-11-11）。
	// ★ 只**加别名**、不改旧名：旧名已在工具提示、判据与调用方里用着，改名会牵一片；
	//   新名落进同一份清单 ⇒ 注册/执行/提示三处自动跟上（ChatFsWriteTool 内部分叉，调用方零改动）。
	FsWriteToolName = "fs_write"
	FsPatchToolName = "fs_patch"
	FsReadToolName  = "fs_read"
)

// ChatFsWriteToolNames —— 结构化写工具名（注册 / 执行 / 提示 / 测试共用这一处清单）。
var ChatFsWriteToolNames = []string{
	WriteFileToolName, PatchFileToolName,
	FsWriteToolName, FsPatchToolName, FsReadToolName,
}

// ChatFsWriteToolDefs —— 两门的工具定义（ChatFaceToolDefs 从这里取，✗ 别在别处再抄字段）。
//
// 描述写法沿用对话面既有纪律：第一句说「什么时候用」，括号里给**关键判据**，
// 最后点名「下一步错了该走哪门」——小模型先看描述再决策，描述含糊它就去猜参数。
func ChatFsWriteToolDefs() []ChatToolDef {
	return []ChatToolDef{
		{
			Name: WriteFileToolName,
			Desc: "写文件（整件）：参数 path + content 原文直传，新件直接建、旧件整件替换。" +
				"要改一两处**别**用它（用 patch_file，省 token 也不碰别的行）。" +
				"content 是件里该有的**全部字节**（含缩进/分号/反引号/换行，照常写，✗ 不要再套一层引号或 JSON 字符串）。" +
				"可选 expect_sha256：写前摘要，与盘上现读不等 ⇒ 一个字节都不写（并发乐观锁）。" +
				"回执给 字节数 / 写前写后 sha / 审计落点；rc≠0 按判词改参数，别原样重试。",
			Props: map[string]any{
				"path": map[string]any{
					"type":        "string",
					"description": "件路径：仓根相对（如 core/internal/chat/x.go）或允许根内绝对路径；~ 会展开",
				},
				"content": map[string]any{
					"type":        "string",
					"description": "整件新内容（原文直传 · 逐字落盘；空串 = 清空该件）",
				},
				"expect_sha256": map[string]any{
					"type":        "string",
					"description": "可选：写前 sha256（hex）。与盘上现读不等 ⇒ 拒写（防并发覆盖别人的改动）",
				},
				// ★ 2026-11-25：缩水闸的确认位。整件覆盖会让行数降 50% 以上时，
				//   第一次调用会被拒（回执里给原/新行数与降幅）；确要这样写 ⇒ 重发并置 true。
				"confirm_shrink": map[string]any{
					"type":        "boolean",
					"description": "确认整件覆盖导致的**行数骤降**（>50%）。首调被拒后，确有意重写才置 true 重发；不置 = 命令无效（一个字节不写）",
				},
				"shrink_reason": map[string]any{
					"type":        "string",
					"description": "可选：配合 confirm_shrink 的一句话理由（落审计）",
				},
			},
			Required: []string{"path", "content"},
		},
		{
			Name: PatchFileToolName,
			Desc: "改文件的一处：old（原文片段）恰命中 1 次就地换成 new，其余字节一字不动。" +
				"命中 0 次 / 多处 ⇒ 拒写并给判词（多处时用 at=<原文件行号> 定点行；行号从 1 起、按改前的件算）。" +
				"old 要带**缩进逐字**照抄（从 code show 里复制），✗ 别手打空格数；" +
				"要整件重写或新建用 write_file。回执同 write_file（字节数 / 写前写后 sha / 审计落点）。",
			Props: map[string]any{
				"path": map[string]any{
					"type":        "string",
					"description": "件路径：仓根相对或允许根内绝对路径（件必须已存在）",
				},
				"old": map[string]any{
					"type":        "string",
					"description": "要替换的原文片段（逐字一致 · 含缩进；整件恰命中 1 次，或配 at 只在该行命中 1 次）。**不想背原文就改给 line=<行号> + new**（工具从盘上读第 N 行当 old，逐字含缩进）",
				},
				"new": map[string]any{
					"type":        "string",
					"description": "替换成什么（可以为空串 = 删掉这段；✗ 不要再写一遍 old）",
				},
				"at": map[string]any{
					"type":        "integer",
					"description": "可选：原文件行号（从 1 起 · 按改前的件算）。给了就只在这一行里找 old，用于消歧多处逐字相同的行",
				},
			},
			Required: []string{"path", "old", "new"},
		},
		{
			Name: FsWriteToolName,
			Desc: "读/写/改仓内文件的**结构化三件**之一（T7 别名：与 write_file 同一实现、同一道 Gate）。" +
				"什么时候用：模型能结构化传参时优先用它 —— 参数是 JSON 字段，不必拼命令行串，也就不会踩引号/转义。" +
				"仓外件（如 ~/.zerg/state）需走 `zerg fs write` 命令（本工具守同一套根，越根一律拒）。" +
				"仓内件在无工作树时也会报 worktree_required——此时走 `zerg fs write` CLI。",
			Props: map[string]any{
				"path":    map[string]any{"type": "string", "description": "件路径：仓根相对或允许根内绝对路径；越根一律拒"},
				"content": map[string]any{"type": "string", "description": "整件新内容（原文直传 · 逐字落盘）"},
			},
			Required: []string{"path", "content"},
		},
		{
			Name: FsPatchToolName,
			Desc: "改仓内文件的一处（T7 别名：与 patch_file 同一实现、同一道 Gate）。" +
				"什么时候用：只改一两段时用它 —— old 逐字照抄（含缩进），恰命中 1 次就地换成 new。",
			Props: map[string]any{
				"path": map[string]any{"type": "string", "description": "件路径：仓根相对或允许根内绝对路径；越根一律拒"},
				"old":  map[string]any{"type": "string", "description": "要替换的原文片段（逐字一致 · 含缩进）；不想背原文 ⇒ 省掉它，改给 line + new"},
				"line": map[string]any{"type": "integer", "description": "可选：第 N 行（从 1 起）。给了就不必给 old —— 工具自己从盘上取那一行当 old"},
				"new":  map[string]any{"type": "string", "description": "替换成什么（可为空串 = 删掉这段）"},
			},
			Required: []string{"path", "old", "new"},
		},
		{
			Name: FsReadToolName,
			Desc: "读仓内文件（T7 · 只读门）。什么时候用：要看某件原文时用它，**守与写面同一套根**（越根一律拒）。" +
				"回执给 行数 / 字节数；超 64KB 只给前 64KB 并在回执里注明截断。",
			Props: map[string]any{
				"path":  map[string]any{"type": "string", "description": "件路径：仓根相对（如 core/internal/chat/x.go）；越根一律拒"},
				"query": map[string]any{"type": "string", "description": "可选：只回命中该子串的行（带行号）。想定位某一行时用它 —— 比整件读省，且行号可直接喂 patch_file 的 line"},
			},
			Required: []string{"path"},
		},
	}
}

// chatFsRead —— 结构化只读门（T7）：与写面**共用同一套根判定**（越根一律拒），但不过写闸。
//
// 为什么要单独一门：字符串工具面（`zerg fs read`）要拼命令串，模型常在引号/空格上翻车；
// 结构化传参没有这层损耗。根判定必须与写面一致 —— 否则「读得到、写不了」会诱使模型绕道。
func chatFsRead(args map[string]any, root string) ChatToolResult {
	if root == "" {
		return ChatToolResult{Error: "rc=1 拒读[gate_root_missing]：不知道仓根（本轮的 workDir 为空）；" +
			"下一步：在仓内重发（服务端按会话的仓根解析）"}
	}
	raw, ok := args["path"].(string)
	if !ok || strings.TrimSpace(raw) == "" {
		return ChatToolResult{Error: "rc=2 拒读[arg_missing]：path 缺失或不是字符串；" +
			"下一步：给 path（仓根相对，如 core/internal/chat/x.go）"}
	}
	p := chatFsExpandTilde(strings.TrimSpace(raw))
	abs := p
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(root, abs)
	}
	rel, err := filepath.Rel(root, filepath.Clean(abs))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return ChatToolResult{Error: fmt.Sprintf(
			"rc=2 拒读[path_outside_root]：%q 落到仓根之外（根=%s）；下一步：改用仓根相对路径（✗ 别用 .. 越根）", raw, root)}
	}
	data, rerr := os.ReadFile(abs)
	if rerr != nil {
		return ChatToolResult{Error: fmt.Sprintf(
			"rc=1 拒读[read_failed]：%v；下一步：① 先 zerg code find 确认路径存在；② ✗ 别用 .. 越根", rerr)}
	}
	// ★ 结构解法：query 让「定位一行」一次到位 —— 不必整件读（16KB/几百行）再另开一次搜索。
	// 回的是 `行号<TAB>原文`，模型可直接拿行号走 patch_file 的 line 模式。
	if q, ok := args["query"].(string); ok && strings.TrimSpace(q) != "" {
		needle := strings.TrimSpace(q)
		var b strings.Builder
		hit := 0
		for i, ln := range strings.Split(string(data), "\n") {
			if strings.Contains(ln, needle) {
				hit++
				fmt.Fprintf(&b, "%d\t%s\n", i+1, ln)
			}
		}
		if hit == 0 {
			return ChatToolResult{Error: fmt.Sprintf(
				"rc=1 未命中[query_no_match]：%q 在 %s 里 0 处；下一步：① 换更短的关键词（只给标识符）② ✗ 别猜行号", needle, filepath.Clean(rel))}
		}
		return ChatToolResult{Content: fmt.Sprintf("rc=0 命中 %d 处（%s，共 %d 行；行号可直接喂 patch_file 的 line）\n%s",
			hit, filepath.Clean(rel), strings.Count(string(data), "\n")+1, strings.TrimRight(b.String(), "\n"))}
	}
	const readLimit = 64 << 10
	note := ""
	if len(data) > readLimit {
		note = fmt.Sprintf("\n（已截断：共 %d 字节，只给前 %d 字节；要看后面用 zerg code show --at 定位）", len(data), readLimit)
		data = data[:readLimit]
	}
	lines := strings.Count(string(data), "\n") + 1
	return ChatToolResult{Content: fmt.Sprintf("rc=0 已读 %s · %d 行 · %d 字节%s\n%s",
		filepath.Clean(rel), lines, len(data), note, string(data))}
}

// ChatFsWriteTool —— 结构化写工具执行入口（name ∈ ChatFsWriteToolNames）。
//
// 返回的 Content/Error 都是**给人看也给模型看**的一段文本：成功 = 回执（与 fs write 同形），
// 失败 = 「rc + 具名判词 + 下一步」——模型照判词改一个参数就能成，不必重读整个件来猜哪里错了。
func ChatFsWriteTool(name string, args map[string]any, workDir string) ChatToolResult {
	// 只读门（T7）：守**同一套根**，但不过写闸 —— 读不需要 BuildPlan/Apply。
	if name == FsReadToolName {
		return chatFsRead(args, chatFsWriteRoot(workDir))
	}
	// ★ T11 实测：模型改一行时凭记忆写 old ⇒ patch_no_match 反复重试（一轮能烧 6 次调用）。
	// 这里给一条**不需要背原文**的路：给 line=<行号> + new，就从盘上读第 N 行当 old（逐字，含缩进），
	// 再交给同一套 BuildPlan/Gate/Apply —— 只多一次读文件，省掉模型两三次瞎猜。
	if name == PatchFileToolName || name == FsPatchToolName {
		root0 := chatFsWriteRoot(workDir)
		args = chatFsPatchFromLine(args, root0)
		// ★ 结构解法之二：容忍空白差异。模型凭印象写 old 时，缩进/空格常与盘上不同 ⇒
		// 整段不等却肉眼一样。这里按「逐行去缩进+压缩空格」归一化后比对，**唯一命中**才采用盘上原文
		// （✗ 多处命中不猜，照常让内核报 patch_no_match —— 不引入歧义写）。
		if old, ok := args["old"].(string); ok && strings.TrimSpace(old) != "" {
			args = chatFsPatchFuzzy(args, root0, old)
		}
	}
	op, refuse := chatFsWriteOp(name, args)
	if refuse != "" {
		return ChatToolResult{Error: refuse}
	}
	root := chatFsWriteRoot(workDir)
	if root == "" {
		return ChatToolResult{Error: "rc=1 拒写[gate_root_missing]：不知道仓根（本轮的 workDir 为空）；" +
			"下一步：① 在仓内重发（服务端按会话的仓根解析）；② ✗ 别改用 fs write 拼命令串绕开这一门"}
	}
	plan, err := zwrite.BuildPlan(op, root)
	if err != nil {
		text := chatFsWriteFailText(name, err)
		// ★ 结构解法（不是提示词）：old 没命中时把**候选行号**写进判词 —— 失败即拿到答案，
		// 模型下一发直接改用 line，不必再花一次调用去 grep 定位。
		if strings.Contains(text, "patch_no_match") {
			if hints := chatFsPatchHints(root, op.Path, op.Old, 5); hints != "" {
				text += "\n候选行号：" + hints + "（可改用 line=<行号> + new，不必重写 old）"
			}
		}
		return ChatToolResult{Error: text}
	}
	// ★ 2026-11-25（实测事故 · 3984 行 → 99 行）：整件覆盖的**缩水闸**。
	//   病灶：模型把整件 content 写成"伪造 stub"（2881 字节）覆盖掉 3984 行真代码，
	//   而当时**没有任何一道闸**看得见"行数量级崩了"。这里只加一件事：
	//   目标件已存在且新内容行数 < 原行数的一半 ⇒ **不写**，把两个数字回给模型，让它确认一次。
	if op.Kind == zwrite.OpWrite {
		if oldN, newN, hit := chatFsShrinkCheck(plan.Abs, op.Content); hit {
			if ok, _ := args["confirm_shrink"].(bool); !ok {
				pct := 100 - (newN * 100 / oldN)
				return ChatToolResult{Error: fmt.Sprintf(
					"rc=2 拒写[shrink_guard]：整件覆盖会让 `%s` 从 **%d 行** 变成 **%d 行**（降 %d%%）。\n"+
						"下一步（二选一）：① 确有意图整件重写 ⇒ 原样重发，并带 `confirm_shrink=true`、`shrink_reason=\"<一句话为什么>\"`；"+
						"② 只是改几处 ⇒ 改用 `patch_file`（带 old 或 line=<行号>）。✗ 不要换别的工具绕开这道闸。",
					op.Path, oldN, newN, pct)}
			}
		}
	}
	meta := chatFsWriteMeta(name)
	if gerr := zwrite.Gate(plan, meta); gerr != nil {
		// Gate 只判不写：这里一个字节都还没动（与 fs write 同一道闸）。
		return ChatToolResult{Error: chatFsWriteFailText(name, gerr)}
	}
	// 父目录不存在 ⇒ 新建（只在 Gate 放行之后、且落点真在根内时才建）。
	madeDir := ""
	if dir := filepath.Dir(plan.Abs); dir != "" && dir != "." {
		if _, stErr := os.Stat(dir); errors.Is(stErr, os.ErrNotExist) {
			if mkErr := os.MkdirAll(dir, 0o755); mkErr != nil {
				return ChatToolResult{Error: fmt.Sprintf(
					"rc=1 写失败[mkdir_failed]：父目录建不出来（%v）；下一步：① 换一个已存在的目录；② 检查该路径是否可写（✗ 别再重试同一路径）",
					mkErr)}
			}
			madeDir = dir
		}
	}
	rc, aerr := zwrite.Apply(plan, meta)
	if aerr != nil {
		return ChatToolResult{Error: chatFsWriteFailText(name, aerr)}
	}
	return ChatToolResult{Content: chatFsWriteReceipt(name, plan, rc, madeDir)}
}

// chatFsWriteOp —— 参数 → 写内核的 Op（缺/错参数在这里就挡下，不惊动内核）。
//
// 参数从 args[k] 直接取，**原样**进 Op：✗ TrimSpace（写文件时行首缩进/行尾空格都是内容的一部分）。
func chatFsWriteOp(name string, args map[string]any) (zwrite.Op, string) {
	rawPath, ok := args["path"].(string)
	if !ok || strings.TrimSpace(rawPath) == "" {
		return zwrite.Op{}, "rc=2 拒写[arg_missing]：path 缺失或不是字符串；" +
			"下一步：给 path（仓根相对如 core/internal/chat/x.go，或允许根内绝对路径）"
	}
	op := zwrite.Op{Path: chatFsExpandTilde(strings.TrimSpace(rawPath))}
	switch name {
	case WriteFileToolName, FsWriteToolName:
		content, ok := args["content"].(string)
		if !ok {
			return zwrite.Op{}, "rc=2 拒写[arg_missing]：content 缺失或不是字符串；" +
				"下一步：把整件内容原文放进 content（✗ 别包成 JSON 字符串再转义；空文件给空串）"
		}
		op.Kind = zwrite.OpWrite
		op.Content = []byte(content)
		if s, isStr := args["expect_sha256"].(string); isStr {
			op.ExpectSHA = strings.TrimSpace(s)
		}
	case PatchFileToolName, FsPatchToolName:
		old, okOld := args["old"].(string)
		if !okOld {
			return zwrite.Op{}, "rc=2 拒写[arg_missing]：old 缺失或不是字符串；" +
				"下一步：old 填要替换的那一小段原文（含缩进 · 逐字照抄）；整件重写用 write_file"
		}
		newText, okNew := args["new"].(string)
		if !okNew {
			return zwrite.Op{}, "rc=2 拒写[arg_missing]：new 缺失或不是字符串（删掉这段就给空串 \"\"）；" +
				"下一步：new 填替换后的原文，✗ 别把 old 再写一遍"
		}
		op.Kind = zwrite.OpPatch
		op.Old = old
		op.New = newText
		op.At = chatFsWriteAt(args["at"])
	default:
		return zwrite.Op{}, fmt.Sprintf("rc=2 拒执[unknown_tool]：%q 不是结构化写工具（只认 %s / %s）",
			name, WriteFileToolName, PatchFileToolName)
	}
	return op, ""
}

// chatFsExpandTilde —— `~/…` 展开成家目录（本工具不经 shell，`~` 不会被 shell 展开）。
//
// 口径与 `fsToolResolveAllowedPath` 一致：只有 `~` 与 `~/…` 两种形态；`~user` 不猜。
// 为什么必须有：模型给 `~/.zerg/state/x` 时，若按字面拼在仓根下 ⇒ 件落到 `<仓根>/~/.…`，
// 回执还写着 `~/.…`（看着成功、盘上找不到）—— 2026-11-07 在 CLI 侧踩过一次。
func chatFsExpandTilde(p string) string {
	if p != "~" && !strings.HasPrefix(p, "~/") {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	return filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(p, "~"), "/"))
}

// chatFsWriteAt —— at 宽容取整数：模型有时把 12 写成 "12"（JSON 数字/字符串两种都收）。
// 非法值一律 0（= 整件唯一匹配档）而不是猜一个行号：猜错行会把改动落到别处。
func chatFsWriteAt(v any) int {
	switch t := v.(type) {
	case float64:
		if t > 0 && t == float64(int(t)) {
			return int(t)
		}
	case int:
		if t > 0 {
			return t
		}
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(t)); err == nil && n > 0 {
			return n
		}
	}
	return 0
}

// chatFsPatchFromLine —— `line` 模式：把「第 N 行替换成 new」降级成内核已有的 old+at 形态。
//
// 为什么放在这一层而不是内核：内核只认「old 恰命中 1 次」的语义（那是它的正确性来源），
// 「按行号取原文」是**调用方的便利**，不该污染内核判据。取不到（行号越界/读不到件）就原样返回，
// 让下游照常报 patch_no_match/arg_missing —— ✗ 不在这里编造 old。
func chatFsPatchFromLine(args map[string]any, root string) map[string]any {
	if args == nil {
		return args
	}
	if old, ok := args["old"].(string); ok && strings.TrimSpace(old) != "" {
		return args // 已给 old ⇒ 走原路，line 只当消歧提示
	}
	n := chatFsWriteAt(args["line"])
	if n <= 0 {
		return args
	}
	raw, ok := args["path"].(string)
	if !ok || strings.TrimSpace(raw) == "" {
		return args
	}
	abs := chatFsExpandTilde(strings.TrimSpace(raw))
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(root, abs)
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return args
	}
	lines := strings.Split(string(data), "\n")
	if n > len(lines) {
		return args
	}
	out := make(map[string]any, len(args)+2)
	for k, v := range args {
		out[k] = v
	}
	out["old"] = lines[n-1] // 逐字（含缩进），✗ TrimSpace —— 行尾空格也是内容
	if _, has := args["at"]; !has {
		out["at"] = n
	}
	return out
}

// chatFsPatchHints —— old 未命中时给候选行号：按 old 的首个标识符扫件，取前 limit 条命中行。
//
// 为什么用「首标识符」而非整段：模型写 old 常见错法是缩进/空格/行尾不同，
// 头部标识符（如 FsReadToolName）通常抄得对 ⇒ 用它定位最稳；整段比对反而一条不中。
func chatFsPatchHints(root, rel, old string, limit int) string {
	if strings.TrimSpace(old) == "" {
		return ""
	}
	tok := ""
	for _, f := range strings.Fields(old) {
		if t := strings.TrimSpace(f); t != "" && t != "//" && t != "/*" && t != "*" {
			tok = strings.Trim(t, `"'()[]{},:;`)
			break
		}
	}
	if len([]rune(tok)) < 3 {
		return ""
	}
	abs := rel
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(root, abs)
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return ""
	}
	var nums []string
	for i, ln := range strings.Split(string(data), "\n") {
		if strings.Contains(ln, tok) {
			nums = append(nums, strconv.Itoa(i+1))
			if len(nums) >= limit {
				break
			}
		}
	}
	if len(nums) == 0 {
		return ""
	}
	return strings.Join(nums, "、")
}

// chatFsPatchFuzzy —— 空白容错：old 与盘上某行「归一化后相等」且唯一 ⇒ 用盘上原文替换 old（并带 at）。
//
// 为什么值得做：模型写 old 的错法九成是空白（缩进 2↔4 空格、tab↔空格、行尾多一个空格），
// 整段逐字比必然 misses=0 ⇒ 它只能重读再改。归一化比对把这类「肉眼一样」的失败消掉，
// 而唯一性要求保证不会改错行。
func chatFsPatchFuzzy(args map[string]any, root, old string) map[string]any {
	raw, ok := args["path"].(string)
	if !ok || strings.TrimSpace(raw) == "" {
		return args
	}
	if _, hasLine := args["line"]; hasLine {
		return args // 已给行号 ⇒ 走 line 模式，无需猜行
	}
	if _, hasAt := args["at"]; hasAt {
		// ★ 显式给了 at 就是「我认定这一行」：容错在这里必须让位。
		// 否则 at 指错行 / 越界也会被悄悄改到别的行上 —— 那是把 fail-closed 变成静默写错处。
		return args
	}
	abs := chatFsExpandTilde(strings.TrimSpace(raw))
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(root, abs)
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return args
	}
	norm := func(x string) string { return strings.Join(strings.Fields(x), " ") }
	want := norm(old)
	if want == "" {
		return args
	}
	lines := strings.Split(string(data), "\n")
	hitIdx, hits := -1, 0
	for i, ln := range lines {
		if norm(ln) == want {
			hitIdx, hits = i, hits+1
		}
	}
	if hits != 1 {
		return args // 0 处 ⇒ 没办法；多处 ⇒ 不猜（交给内核报错，模型该给 at/line）
	}
	out := make(map[string]any, len(args)+2)
	for k, v := range args {
		out[k] = v
	}
	out["old"] = lines[hitIdx]
	out["at"] = hitIdx + 1
	return out
}

// chatFsWriteRoot —— 本次写的根：workDir（调用方显式给的仓根）；空则回落到 statepath 的仓根探测。
//
// 为什么不用 cwd：cwd 是**进程**的，不是这次对话的；服务端并发会话共用进程，
// 拿 cwd 当根会把 A 会话的写解析到 B 会话的仓。workDir 由 loopcore 逐轮传真仓根。
func chatFsWriteRoot(workDir string) string {
	if r := strings.TrimSpace(workDir); r != "" {
		if abs, err := filepath.Abs(r); err == nil {
			return abs
		}
		return r
	}
	return statepath.WorkspaceRoot()
}

// chatFsWriteMeta —— 回执/审计的来源面：对话是「父进程派发」（parent），不冒充 token/env。
// Session 取 CLI 侧注入的会话号（ZERG_CHAT_SESSION）；拿不到就留空（审计照落，只是少了归属）。
func chatFsWriteMeta(name string) zwrite.Meta {
	sid := strings.TrimSpace(os.Getenv(zergChatSessionEnv))
	actor := sid
	if actor == "" {
		actor = "chat"
	}
	return zwrite.Meta{
		Source:      "chat." + name,
		Actor:       actor,
		ActorSource: "parent",
		Session:     sid,
	}
}

// chatFsWriteReceipt —— 成功回执：字段与 fs write 人面**同形**（已写 / 字节 / sha 前后 / 审计落点）。
//
// 多印两行全量 sha256：模型下次要带 expect_sha256 时直接抄，不必再 code show 一遍。
func chatFsWriteReceipt(name string, plan zwrite.Plan, rc zwrite.Receipt, madeDir string) string {
	label := rc.Rel
	if label == "" {
		label = plan.Abs
	}
	mode := "（整件写）"
	if name == PatchFileToolName {
		mode = "（定点替换）"
		if plan.Op.At > 0 {
			mode = fmt.Sprintf("（定点替换 · at=%d）", plan.Op.At)
		}
	}
	if rc.Outcome == "already_applied" {
		mode = "（盘上已是目标态 · 未落件、未记审计）"
	}
	var b strings.Builder
	beforeShort := chatFsSHA16(rc.BeforeSHA)
	if !plan.Existed {
		beforeShort = "(新)"
	}
	fmt.Fprintf(&b, "rc=0 已写 %s · %d 字节 · sha %s → %s%s\n",
		label, rc.Bytes, beforeShort, chatFsSHA16(rc.AfterSHA), mode)
	fmt.Fprintf(&b, "写前 sha256 %s\n", chatFsWriteBeforeSHA(plan, rc))
	fmt.Fprintf(&b, "写后 sha256 %s\n", chatFsSHA(rc.AfterSHA))
	// 新建件 / 新建父目录要留痕：人看到「这个目录是这一笔创建的」，不必去猜是谁建的。
	switch {
	case !plan.Existed && madeDir != "":
		fmt.Fprintf(&b, "新建 %s（父目录 %s 由本笔创建）\n", label, madeDir)
	case !plan.Existed:
		fmt.Fprintf(&b, "新建 %s\n", label)
	}
	if ap, err := zwrite.AuditPath(); err == nil {
		fmt.Fprintf(&b, "审计落点 %s（事件 fs_file_written · 追加只写）\n", ap)
	}
	return strings.TrimRight(b.String(), "\n")
}

// chatFsWriteFailText —— 失败判词：rc + 具名码 + 内核判词（自带字段/期望/下一步）。
//
// rc 与 CLI 侧同口径：2 = 参数要改（modify）· 8 = 换门/前置不满足 · 1 = 稍后原样重试。
// ✗ 不在这里重写判词——内核的 Fields/Next 已经说清哪个字段错、该给什么，重写必然分家。
func chatFsWriteFailText(name string, err error) string {
	var we *zwrite.Error
	if errors.As(err, &we) {
		rc := 2
		switch we.Kind {
		case zwrite.ErrRetry:
			rc = 1
		case zwrite.ErrSwitchTool:
			rc = 8
		}
		return fmt.Sprintf("rc=%d 拒写 %s\n%s", rc, name, we.Error())
	}
	return fmt.Sprintf("rc=1 写失败 %s\n%v\n下一步：① 先确认该路径可读、父目录存在；② 原样重试一次；持续失败 ⇒ zerg doctor（看状态目录/审计落点）", name, err)
}

// chatFsWriteBeforeSHA —— 写前摘要：新建件标「空」而不是印空串的 sha256（e3b0c442…）。
//
// 为什么非要分这一档：那串 e3b0c442… 是**空字节**的摘要，看起来像真摘要 —— 模型会把它当
// 乐观锁再带回来（下一笔必然不符），或者当成「这文件以前有内容」。新建就说新建。
func chatFsWriteBeforeSHA(plan zwrite.Plan, rc zwrite.Receipt) string {
	if !plan.Existed {
		return "(空 · 件此前不存在)"
	}
	return chatFsSHA(rc.BeforeSHA)
}

// chatFsSHA —— 空摘要兜底（件在但摘要真取不到时，别印空白让人以为漏了一行）。
func chatFsSHA(h string) string {
	if strings.TrimSpace(h) == "" {
		return "(空 · 摘要缺失)"
	}
	return h
}

// chatFsSHA16 —— 与 fs write 人面同一截法（前 16 位 hex）。
func chatFsSHA16(h string) string {
	if len(h) <= 16 {
		return h
	}
	return h[:16]
}

// chatFsShrinkCheck —— 整件覆盖的缩水判定（2026-11-25 · 实测事故 3984→99）。
//
// 只在三条件同时成立时返回 hit：
//
//	· 目标件**已存在**（新建不拦）
//	· 原文件 ≥ 10 行（小文件不拦，防误伤夹具/短件）
//	· 新内容行数 * 2 < 原行数（即降幅 > 50%）
//
// 返回原/新行数，供判词把**具体数字**回给模型（要它自己确认一次）。
func chatFsShrinkCheck(abs string, content []byte) (oldLines, newLines int, hit bool) {
	old, err := os.ReadFile(abs)
	if err != nil {
		return 0, 0, false
	}
	oldLines = chatLineCount(old)
	if oldLines < 10 {
		return 0, 0, false
	}
	newLines = chatLineCount(content)
	if newLines*2 < oldLines {
		return oldLines, newLines, true
	}
	return 0, 0, false
}

// chatLineCount —— 行数（以 \n 计；末行无换行也算一行）。与 BuildPlan 的写盘口径一致即可。
func chatLineCount(b []byte) int {
	if len(b) == 0 {
		return 0
	}
	n := 0
	for _, c := range b {
		if c == '\n' {
			n++
		}
	}
	if b[len(b)-1] != '\n' {
		n++
	}
	return n
}
