line	text
1	package api
2	
3	import (
4	\t"fmt"
5	\t"log"
6	\t"os"
7	\t"strconv"
8	\t"strings"
9	\t"sync"
10	
11	\t"github.com/Mr2109/zerg-swarm/core/internal/chat"
12	)
13	
14	// chatWorkdirs —— 会话 ID → 该会话的工具工作目录（任务走工作树时非空）。
15	//
16	// 为什么要有它：对话工具的工作目录原先只有一个包级常量（chat.ChatToolsWorkDir），
17	// 所有会话共用仓根 ⇒「一任务一树」在默认路径（任务体=对话）上无路可走。
18	// 用 sync.Map 而不是改全局变量：并发 2 路时按任务切换全局变量会互相踩。
19	var chatWorkdirs sync.Map
20	
21	// SetChatSessionWorkdir —— 登记某会话的工作目录（空串 = 注销，回落全局默认）。
22	func SetChatSessionWorkdir(sessionID, dir string) {
23	\tif sessionID == "" {
24	\t\treturn
25	\t}
26	\tif dir == "" {
27	\t\tchatWorkdirs.Delete(sessionID)
28	\t\treturn
29	\t}
30	\tchatWorkdirs.Store(sessionID, dir)
31	}
32	
33	// GetChatSessionWorkdir —— 取该会话的工作目录；未登记返回空串（调用方回落默认）。
34	func GetChatSessionWorkdir(sessionID string) string {
35	\tif sessionID == "" {
36	\t\treturn ""
37	\t}
38	\tif v, ok := chatWorkdirs.Load(sessionID); ok {
39	\t\tif s, ok2 := v.(string); ok2 {
40	\t\t\treturn s
41	\t\t}
42	\t}
43	\treturn ""
44	}
45	
46	// chatWorktreeBranchFor —— 会话 → 工作树分支名（委托统一命名函数，前缀只在 `worktreeBranchName` 一处拼）。
47	func chatWorktreeBranchFor(sid string) string {
48	\treturn worktreeBranchName(worktreeKindChat, sid)
49	}
50	
51	// isChatWriteTool —— 是否**写盘**工具（fs_read 不算）。
52	//
53	// ✗ 别拿 chat.ChatFsWriteToolNames 当判据：那份清单是「结构化文件工具」（注册/派发共用），
54	//
55	//\t里面含 FsReadToolName —— 拿它判写盘会让只读会话也去建树（判据实测抓到的就是这个）。
56	func isChatWriteTool(name string) bool {
57	\tswitch name {
58	\tcase chat.WriteFileToolName, chat.PatchFileToolName, chat.FsWriteToolName, chat.FsPatchToolName:
59	\t\treturn true
60	\t}
61	\treturn false
62	}
63	
64	// ensureChatWorktree —— 片7：对话路**懒创建**。
65	//
66	// 为什么要懒：对话可能只读（调研/问问题），一进会话就建树会白造一堆空树；
67	// 而**要写盘时没有树**就等于直接改主干——今晚两路并行全靠人工配平改件，根因就在这里。
68	// 规则：第一次调用写盘工具时建树并登记会话工作目录；之后同一会话复用。
69	// 建树失败：只记日志、**不删分支、不回落主干**（回落＝回到撞文件老路），让写盘自己失败。
70	// ensureChatWorktreeOrErr —— **fail-closed** 版：建不出树就返错，✗ 不许静默回落主树。
71	//
72	// ★ 2026-11-25（实证事故）：主控 cwd 不在仓内 + ZERG_REPO 未设 ⇒ 取根失败 ⇒ 旧实现 return ""
73	//
74	//\t而调用方把空串当成"没树也能写" ⇒ 写盘落到主树。当晚 4 路并行互相覆盖就是这个默认值造成的。
75	//\t现在：有写意图且无树 ⇒ 直接拒（错误文本点名原因与出路），✗ 不再"悄悄写主树"。
76	//\t逃生门：`ZERG_WORKTREE_OPTIONAL=1` 显式声明"这台机器就是直写主树"（仅供无仓环境），默认关。
77	func ensureChatWorktreeOrErr(sid string) (string, error) {
78	\tif wt := ensureChatWorktree(sid); wt != "" {
79	\t\treturn wt, nil
80	\t}
81	\tif os.Getenv("ZERG_WORKTREE_OPTIONAL") == "1" {
82	\t\treturn "", nil // 显式放弃隔离（调用方继续用默认 workdir）
83	\t}
84	\trepo := worktreeRepoRoot()
85	\twhy := "取不到仓根（ZERG_REPO 未设 且 从可执行件上溯也没找到 .git）"
86	\tif repo != "" {
87	\t\twhy = "建树失败（看服务端日志 `❌ 对话 … 懒建树失败`）或工作树已达上限"
88	\t}
89	\treturn "", fmt.Errorf("rc=2 拒写[worktree_required]：本会话没有独立工作树 ⇒ **拒绝写盘**（%s）。"+
90	\t\t"下一步：① 设 ZERG_REPO=<仓根> 后重启主控；② 或显式设 ZERG_WORKTREE_OPTIONAL=1 放弃隔离（会直写主树，✗ 并发时会互相覆盖）", why)
91	}
92	
93	func ensureChatWorktree(sid string) string {
94	\tif strings.TrimSpace(sid) == "" {
95	\t\treturn ""
96	\t}
97	\tif wd := GetChatSessionWorkdir(sid); wd != "" {
98	\t\treturn wd
99	\t}
100	\trepo := worktreeRepoRoot()
101	\tif repo == "" {
102	\t\treturn ""
103	\t}
104	\tbranch := chatWorktreeBranchFor(sid)
105	\twt, err := createWorktree(repo, branch)
106	\tif err != nil {
107	\t\tlog.Printf("❌ 对话 %s 懒建树失败（不删分支/不回落主干）: %v", sid, err)
108	\t\treturn ""
109	\t}
110	\t_ = recordTreeBuild(wt, sid, branch, nil, true)
111	\tSetChatSessionWorkdir(sid, wt)
112	\tlog.Printf("🌿 对话 %s 懒建树（首次写盘）：%s", sid, wt)
113	\treturn wt
114	}
115	
116	// ── 合流人签 · 只读摘要（2026-11-24 · 设计-主对话树 v0.6 §六）───────────────
117	//
118	// ★ 本系统**不做自动合流**：合流是不可逆动作（Mr2109 口径属「重大事件」），
119	//   由人执行 git merge。系统只负责把「看清楚」的成本降到最低：
120	//   分支名 + 改了哪些件 + 增删行数 + 领先主干几笔提交。
121	//
122	// 为什么不做"小改动自动合"：判断"什么算小"本身靠猜，猜错就等于静默把坏东西放进主干。
123	
124	// WtFile 一件改动。
125	type WtFile struct {
126	\tPath    string `json:"path"`
127	\tAdded   int    `json:"added"`
128	\tRemoved int    `json:"removed"`
129	\tBinary  bool   `json:"binary,omitempty"`
130	}
131	
132	// WtSummary 会话工作树相对主干的只读摘要。
133	type WtSummary struct {
134	\tHasTree      bool     `json:"has_tree"`
135	\tBranch       string   `json:"branch"`
136	\tBase         string   `json:"base"`          // 主干分支名
137	\tAheadCommits int      `json:"ahead_commits"` // 领先主干几笔提交
138	\tFiles        []WtFile `json:"files"`
139	\tTotalAdded   int      `json:"total_added"`
140	\tTotalRemoved int      `json:"total_removed"`
141	}
142	
143	// parseNumstat 解析 `git diff --numstat` 输出。
144	// 格式：`<added>\t<removed>\t<path>`；二进制件是 `-\t-\t<path>`。
145	// 解析不了的行走空件（不猜），保证"数不出来就不显示"而不是瞎报。
146	func parseNumstat(out string) []WtFile {
147	\tvar files []WtFile
148	\tfor _, line := range strings.Split(out, "\n") {
149	\t\tline = strings.TrimRight(line, "\r")
150	\t\tif strings.TrimSpace(line) == "" {
151	\t\t\tcontinue
152	\t\t}
153	\t\tparts := strings.SplitN(line, "\t", 3)
154	\t\tif len(parts) != 3 {
155	\t\t\tcontinue
156	\t\t}
157	\t\tf := WtFile{Path: parts[2]}
158	\t\tif parts[0] == "-" || parts[1] == "-" {
159	\t\t\tf.Binary = true
160	\t\t\tfiles = append(files, f)
161	\t\t\tcontinue
162	\t\t}
163	\t\ta, errA := strconv.Atoi(parts[0])
164	\t\tr, errR := strconv.Atoi(parts[1])
165	\t\tif errA != nil || errR != nil {
166	\t\t\tcontinue
167	\t\t}
168	\t\tf.Added, f.Removed = a, r
169	\t\tfiles = append(files, f)
170	\t}
171	\treturn files
172	}
173	
174	// WorktreeSummary 取某会话工作树的只读摘要（无树 ⇒ HasTree=false，不报错）。
175	func WorktreeSummary(sid string) WtSummary {
176	\twd := GetChatSessionWorkdir(sid)
177	\tif wd == "" {
178	\t\treturn WtSummary{}
179	\t}
180	\tout := WtSummary{HasTree: true}
181	\tif b, err := gitOut(wd, "rev-parse", "--abbrev-ref", "HEAD"); err == nil {
182	\t\tout.Branch = strings.TrimSpace(b)
183	\t}
184	\tif b, err := gitOut(wd, "symbolic-ref", "--short", "HEAD"); err == nil {
185	\t\t_ = b // 分支名上面已取；此处保留避免未来换实现时漏取
186	\t}
187	\t// 主干分支名：从仓根取
188	\tif repo := worktreeRepoRoot(); repo != "" {
189	\t\tif b, err := gitOut(repo, "symbolic-ref", "--short", "HEAD"); err == nil {
190	\t\t\tout.Base = strings.TrimSpace(b)
191	\t\t}
192	\t}
193	\t// 未提交改动
194	\tif ns, err := gitOut(wd, "diff", "--numstat", "HEAD"); err == nil {
195	\t\tout.Files = parseNumstat(ns)
196	\t\tfor _, f := range out.Files {
197	\t\t\tout.TotalAdded += f.Added
198	\t\t\tout.TotalRemoved += f.Removed
199	\t\t}
200	\t}
201	\t// 领先主干几笔提交
202	\tif out.Base != "" {
203	\t\tif c, err := gitOut(wd, "rev-list", "--count", out.Base+"..HEAD"); err == nil {
204	\t\t\tif n, err2 := strconv.Atoi(strings.TrimSpace(c)); err2 == nil {
205	\t\t\t\tout.AheadCommits = n
206	\t\t\t}
207	\t\t}
208	\t}
209	\treturn out
210	}
