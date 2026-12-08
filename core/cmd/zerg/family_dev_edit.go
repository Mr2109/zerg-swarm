// family_dev_edit.go —— 受控写面（`zerg dev edit` · D3b 第二步 · §17.3 铁律③「可受控写」）。
//
// 病灶（D3b 逐字）：七环里**唯一「缺」的那一环是「② 改」** —— 判据与取证已全在命令面，
// 而「改源码 / 写文件」今天只有「人/AI 直接编辑 + git」。本件把它变成**一条命令**，且四条硬约束：
//
//	① **作用域 = 提案声明过的件**（§17.3 铁律③①「写只落候选区」的等价物）：
//	   `--proposal <id>` 必给，`--file` 必须在那件提案的 `files[]` 里 ⇒ 没声明过的件**写不进去**（退码 2）。
//	   提案本身就是那次写的「可审查物 + 回滚路径（`rollback_ref`）」。
//	② **默认干跑**（§九 M3 `C4` 三态的第一态）：不带旗标 = `--dry-run`，只出计划件、零副作用；
//	   真写要 D3 档齐 —— `--confirm=<本机名>`（值必须与本机名逐字相同）+ `--yes`。
//	③ **逐条审计**（§九 M3 `C5`：一行一事件 · 追加只写 · **写失败即拒**）：审计行**先落盘**，
//	   落不下就不改件（「写不进日志就不许执行」）。审计记：谁 / 何时 / 改哪件 / 前后 sha256 / 字节数。
//	④ **可回滚**（§17.3 铁律③③）：件在 git 工作树里 ⇒ 回滚路径 = 提案的 `rollback_ref`（件级 `dev rollback` **本版未开放**；
//	   真退法 = 提案退点件 `cp -p <退点件> <件>` 回写 + 判据 `shasum -a 256 <件>` 逐字 == `before_sha256`）。
//
// ③-a（2026-09-21 本枚）**真写要一枚人签批准件**（§17.3 铁律④③ · §九 M18 `C4`② 的落点）：
//
//	`dev edit` 能把工作树改掉这件事，等价于「AI 手里那几件写工具」的能力 —— 所以它**不再靠纪律**，
//	而是与 `approve` 族**同一套验签**（同包的 `verifyTicketState` = `control.VerifyApprovalSignature` 那一个判定口）：
//	**无件 ⇒ 拒**（退码 2）· **手写件（字段齐、没签名）⇒ 拒** · 件批的工具/范围不符 ⇒ 拒。
//	干跑（`--dry-run`）**不需要**批准件 —— 它零副作用；计划面照旧把批准件的判决打出来，好让人先看后签。
//
// ③-b（2026-09-22 本枚 · **真事故级**）**写入前语法自检**：改后的内容先过一遍机检 ——
//
//	`.py` ⇒ `python3 -c "import ast; ast.parse(...)"`（内容走 stdin，永不进 argv）；`.sh`/`.bash` ⇒ `bash -n`。
//	**不过 ⇒ 拒写**（退码 2 · 不落盘、不记审计、目标件一个字节不动）；**判不了**（解释器起不来）⇒
//	退码 8 **不给结论**（不假装检过）。别的扩展名**不适用**（不在口径里 ⇒ 不自造检查器，也不假装检过）。
//	★ 2026-09-24（`待拍清单终版-20260924.md` 条 9 · `序 130`）**扩面到 `.json` / `.yaml` / `.yml`**：
//	走**进程内**支（Go 侧 `encoding/json` ＋ `gopkg.in/yaml.v3 v3.0.1` 已在 `core/go.mod` ⇒
//	**零新依赖**、**零新命令节点**）；四类之外仍**不适用** ✗。
//	为什么：一次 `--replace` 漏闭括号它**照写** ⇒ 写上盘的是一件当场 SyntaxError 的件（改前只有
//	「回读 sha256 对拍」，那对得上恰恰证明**写坏了也照过**）。
//
// ③-c（2026-09-22 本枚 · **A4 挂干跑**）**干跑多一段影响面摘要 + 一枚钩子判决**：
//
//	干跑分支里多出：① 影响面摘要（§八 第 1–3 件）—— 人面三行**只在受影响项 ≥1 时**打
//	（零影响时打三行 = 灌噪声）；② 一枚**钩子判决**（§四.3 分档 · `R28` 裁决：「能找回的只报，
//	找不回的必拦」）—— **改 = 只记 · 符号级删 = 必拦 · 件级（整件）= 只报 + 可找回证据 /
//	不可找回三条任一命中 ⇒ 升为必拦**。判决与取数在 `family_impact_hook.go`（**只读**）。
//
//	真写路径上审计行多**两枚字段**（`impact_digest` + `impact_actual`）：前者 = 波纹摘要的 `sha256`
//	（**只留指纹，不留正文** —— §四.2 第 3 件）；后者属 `B3`（真红对拍），本批**只立字段、不填值** ✗。
//
//	**真写前置一字未动** ✗：人签批准件验签（③-a）· 审计先落盘（③）· 语法自检闸（③-b）三条判据
//	逐字不变；**钩子判决不是放行条件** ✗（卡片铁律 §3.5「提 ≠ 批」）—— 干跑里「必拦」那一档
//	**只让干跑退 2**，`R28` 的「删前波纹门」是**另开一门**（属 `C1`），本批不许塞进真写前置。
//
// ⑤（2026-10-01 · `GAP-20261001-07` 甲案）**同级文仓显式开闸**：`--file` 此前到不了与主仓同级的
// 文仓（`Zerg-内部文档`）—— 带 `..` 被前闸按用法错杀、不带 `..` 被 `Join` 静默改道到仓内假路径。
// 新增 `--allow-sibling-repo <名>`（**只收闭集里的名，不收路径** · 先例 `--allow-cross-root`）：给旗标 ⇒ 换根到
// `<filepath.Dir(仓根)>/<名>`（与 `statepath.DocsAltRoot()` 同一条默认规则 · ✗ 不引第三个 env）、落点判据用**路径段版**
// `pathWithinDir`（✗ 不用 `strings.HasPrefix`），放行写进审计行两格（`sibling_repo` / `sibling_root` · 只增键）。
// **不给旗标 ⇒ 两条旧闸逐字不动** ✗。
//
// ⑥（2026-10-19 · `GAP-20260928-91` · 本枚）**预检档（第三态）**：`--dry-run` 会出计划件却**跳过批准闸**
// （验签与 scope 判定要到真写那一档才跑）⇒ 缺「只验人签批准件、不写件」的预检面。本枚补上它：
//
//	触发 = `--dry-run` ＋ `--confirm=<本机名>`（**不给 `--yes`** —— `--dry-run --yes` 同给已在上面的
//	`dryRunYesConflict` 判成退 2，位置在本分档之前 ⇒ 两档不可能同时成立）。三态互斥（本命令**唯一**分档表）：
//
//	  ① 干跑档  `--dry-run`                     —— 出计划件：**不验**批准链（无件也退 0 · 只把判决打出来看）
//	  ② 预检档  `--dry-run --confirm=<本机名>`   —— **只验**：批准链全跑（读件 · 验签 · 工具名 · scope）·
//	                                              零写入 · 零审计 · **不读目标件** ⇒ 内容来源整档不评
//	  ③ 真写档  `--confirm=<本机名> --yes`       —— 批准链 ＋ 资格闸 ＋ 审计先落盘 ＋ 写件
//
//	★ 为什么不开一枚新旗标（如 `--verify-approval`）：旗标名表（`main.go` 的 `valueFlagName`）与解析面
//	  （`parseInvocation` 的逐条 `case`）是那两处的**唯一真源**，本单可动面只有本件 ⇒ 新旗标在解析面
//	  一律「未知旗标 ⇒ 退 2」＝命令面不可用。故第三态复用两枚**既已登记、且互斥规则里本就成对**的旗标。
//	★ 判据四态（`TestDevEdit_VerifyApprovalPrecheck`）：① 无批准件 ⇒ 退 2 且点名「无批准件」·
//	  ② 有件但 scope 不含本件 ⇒ 退 2 且点名 · ③ 合格 ⇒ 退 0 且打出验签结论与命中工具 ·
//	  ④ **三态（干跑 / 预检 / 真写拒执）下 `edit_audit.jsonl` 零新增行**（本档的核心承诺：不落审计）。
//
// 与既有条文的接缝（**不重复立项** ✗）：写面**不新立锁**（§九 M5：真源在持锁者）、**不新立退码**
// （照 §4.1 K3 那张表）、**不改契约**；本件只是「改」这一环的**唯一入口**。
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// devEditFields —— `--json` 面的全部字段（K1：机器面先定）。
// ★ 2026-09-27（`GAP-20260927-216` 同族 · 本枚）：末四格 = **退点档**（**只有干跑档填**；真写档一行不加 ✗）。
//
//	病灶（上游刚报的缺口）：退建议此前**只走 stderr 人面** ⇒ `--json` 里没有退点档字段 ⇒ 脚本切不出
//	「可退 / 不可退」与退法那一行（★ 目测能用、程序用不了 ✗）。四格取值**与 stderr 那一块同源** ——
//	同一个 `devEditReturnPoint`（禁人面一套、机器面另一套 ✗ · 禁二次算 ✗）。
//	`rollback_verdict` = 能不能退（闭集 `可退` / `不可退`）· `rollback_tier` = 档位（闭集 `1`/`2`/`3`/`4`）·
//	`rollback_cmd` = 退法那一行（档 1 = `cp -p <退点件> <件>` · 档 3 = `rm <件>` · 档 2/4 = **可用性标记**
//	  〈不可退 + 原因〉而**不再留空** —— `GAP-20261009-01`：空串会被读成「没提到 = 大概没事」）·
//	`rollback_why` = 不可退的原因片段（档 1 = 空；2/3/4 逐字 = stderr 那一行里的同一段）。
//	★ `GAP-20260928-115`（2026-09-28 · 本枚）：这张表原来是一枚**写死的长串** —— 里面混着
//	**只由干跑档产出**的五格（`approver` 与退点四格），而**真写档一个都不产出**（见下面写前那一拒）。
//	帮助面照它印，于是表与产出面不实：人按表点名 `approver` 写，真写档当场写前拒（退 2）。
//	治法（**两片拼接 · 名字仍只此一处**）：把「两档都产出」与「只干跑档产出」拆成两片、
//	本表由两片拼出（次序 = 帮助面次序，逐字与拆前相同），帮助面那句注解由**后一片派生** ——
//	这样注解里的名字**不可能与表漂**，也不新立第二份字段名单 ✗。
//
//	★ `GAP-20260928-106`（本单）：病灶逐字 =「回执的 warnings[] 恒为空数组，**且件正文不进回执** ⇒
//	  改后正文只能靠仓内现读 sha16 复核，**回执本身不足以验改动**」。本格补的是**件正文摘要**：
//	  `before_sha256_full` / `after_sha256_full` = 改前 / 改后正文本体的**全 64 位 sha256**（不是 16 位截断）。
//	  ★ 这两枚值**本就在 row 里**（`GAP-20260927-239` 起只由人面直接打出来、**不进字段表**）⇒ 本单只把它们
//	  登进字段表（**零新算法 · 零新取值**）：至此 `--json file,after_sha256_full` 就能从回执自身核改动，
//	  不必回仓现读。两片拼接结构（两档都产出 ⟷ 只干跑档产出）**一字未动** —— 这两枚**两档都产出**，故进前一片。
var devEditFieldsShared = []string{"proposal", "file", "mode", "result", "before_sha256", "after_sha256",
	"before_sha256_full", "after_sha256_full",
	"before_bytes", "after_bytes", "audit_path", "out_path", "approval"}

// devEditDryRunOnlyFields —— 只由**干跑档**填的那几格（真写档产出不了 ⇒ 写前拒）。
// ★ 2026-09-29（`GAP-20260927-261` · 本枚）：末两格 = **红契约机器面**。此前「会红」判决
// **只有自然语言**（stderr 那一行「预测会红：契约 S-g（`change_class=B` …）」）⇒ 机读方切不出
// 「红线是哪条契约」；`--json contract_hits` 当时直接判**未知字段**（退 2）。两格取值与
// 人面那一行**同源**（同一趟 `Layers` · 同一个抽取函数 `impactRedContractIDs` —— 禁二次算 ✗）。
var devEditDryRunOnlyFields = []string{"approver", "rollback_verdict", "rollback_tier",
	"rollback_cmd", "rollback_why", "diff_body", "diff_body_truncated",
	"red_contracts", "contract_hits", "approval_scope_hit",
	// ★ GAP-20261029-14（2026-10-29 本枚）：**编译预检**两格（只干跑档产 —— 真写档给出这两名 ⇒ 写前拒）。
	"check", "check_detail"}

// devEditFields —— `--json` 面的全部字段（K1：机器面先定 · 两片拼接 = **唯一**定义处）。
var devEditFields = append(append([]string{}, devEditFieldsShared...), devEditDryRunOnlyFields...)

// devEditRedContractsCell —— 干跑档机器面 `red_contracts` 这一格（`GAP-20260927-261`）。
// 取值 = 与人面「会红」行**同一趟**的抽取结果（`impactRedContractIDs(summary.Layers)`），
// 红契约 id 用 `,` 拼 · 无红 ⇒ 空串（与 ③ 层 `red` 字段「空 = 没有」同款）。
// ★ 「没取到数」**不写空串**（空串会被读成「一条红契约都没有」＝ 把「没数」当「没有」✗）。
func devEditRedContractsCell(s impactDryRunSummary) string {
	if !s.Taken {
		if s.State == impactSummaryUnreadable {
			return "（读不到 —— 不是「没有」· 不给结论）"
		}
		return "（未取数 —— 不是「没有」）"
	}
	return strings.Join(impactRedContractIDs(s.Layers), ",")
}

// devEditContractHitsCell —— 干跑档机器面 `contract_hits` 这一格（同上 · 只给计数）。
func devEditContractHitsCell(s impactDryRunSummary) string {
	if !s.Taken {
		if s.State == impactSummaryUnreadable {
			return "（读不到 —— 不是「没有」· 不给结论）"
		}
		return "（未取数 —— 不是「没有」）"
	}
	return fmt.Sprintf("%d", impactContractHitCount(s.Layers))
}

// devEditDryRunOnlyNote —— 帮助面上紧跟在用法串后的那句话（`main.go` 的 `usage` 尾接它）。
// 名字由上面那片**派生** ⇒ 字段表改了它自己跟着改（`GAP-20260928-115` 要的「表与产出集同源」落在这里）。
var devEditDryRunOnlyNote = "（★ `--json` 字段表里的这几格 " + strings.Join(devEditDryRunOnlyFields, ",") +
	" **只有干跑档**（`--dry-run` / 未走确认档那一态）产出 —— 真写档给出这些名字 ⇒ **写前拒**（退 2 · `json_field_unknown`）；脚本要这几格就先跑 `--dry-run`）"

// ── GAP-20260928-136（本单）：`--file` / `--from` / `--replace` 的**同一套路径口径** ──────────────
//
// 病灶（缺口正文逐字）：提案面的 `--file` 只收**仓内相对路径**，而改件面的 `--from` 只收**仓外整件路径**
// ⇒ 同一次改动要在两种形态间手工搬运，**无自动转换**。
//
// 归一（**无新旗标 · 只动解析口径**）：
//
//	① `--file`（提案面与改件面同一处置）：**仓内绝对**路径 ⇒ 自动转成**仓内相对**（与旧口径同形 ⇒
//	   两侧可互换）；**仓外绝对**路径不转（`--file` 是作用域真源 ⇒ 仍是越界写 / 越界声明 ⇒ 退 2）。
//	② `--from` / `--replace`：**仓内相对**路径 ⇒ 按**仓根**解析（旧口径是相对 cwd）；绝对路径按原样。
//
// ⇒ 同一件，写「仓内相对」或写「仓内绝对」两侧都认（这就是缺口要的「自动转换」）—— 见 `devPathCanonical`
// 与 `devPathResolveFrom`（纯函数 · 可单测）。
func devPathCanonical(root, p string) string {
	s := strings.TrimSpace(p)
	if s == "" {
		return ""
	}
	// 仓内绝对 ⇒ 仓内相对（`filepath.Rel` 落在仓根外时给出 `..` 起头的串 ⇒ 不转、原样）。
	if root != "" && filepath.IsAbs(s) {
		if rel, err := filepath.Rel(root, s); err == nil {
			if rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
				return filepath.ToSlash(rel)
			}
		}
	}
	return filepath.ToSlash(filepath.Clean(s))
}

// devPathResolveFrom —— `--from` / `--replace` 的落点：**仓内相对**按仓根解析，绝对按原样
// （与 `--file` 同一套口径 · GAP-20260928-136）。空串原样回（调用方自己判空）。
func devPathResolveFrom(root, p string) string {
	s := strings.TrimSpace(p)
	if s == "" || filepath.IsAbs(s) {
		return s
	}
	return filepath.Join(root, filepath.FromSlash(s))
}

// devEditNote —— 一条**真事**同时落两处（GAP-20260928-106）：`warnings[]`（机器面 · 只读包封）
// 与 stderr（人面）。空串不落（**不编造**）。
//
// 病灶（缺口正文逐字）：真写档此前只在 stderr 出声、**从不进 `warnings[]`** ⇒ 包封的 `warnings[]`
// 恒 `[]`（件自己印「CLI 缺口，`A4` 再点一次名」）。人面一字不动（仍打 stderr），机器面从此有落点。
func devEditNote(stderr io.Writer, inv *invocation, format string, a ...any) {
	msg := strings.TrimSpace(fmt.Sprintf(format, a...))
	if msg == "" {
		return
	}
	inv.warnf("%s", msg)
	fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
}

// replacePair —— `--replace <件>` 里的一枚替换（JSON 数组的一格）。
// 形态：`[{"old":"…","new":"…"}, …]` —— **精确、唯一命中**才许改（模糊替换会静默改错地方）。
//
//	★ GAP-20260927-386：**锚点插入**形态 —— `{"anchor":"…","insert":"…","pos":"after|before"}`
//	（`pos` 缺省 `after`）＝ `old`/`new` 的**糖**：`anchor` 走**同一把尺**（必须在件里**恰好命中 1 次**），
//	落点 = 在命中处**之后 / 之前**原样拼上 `insert`。用途：一件要插多处（如各函数体首）时，
//	✗ 不必把 anchor 行原文再抄进 `new`（本批 14 件 15 处因手抄漏字造成「命中 0 次」）。
//	「插入到函数体首」= `{"anchor":"func Foo() {\n","insert":"\t…\n"}`（after）—— ✗ 不单立 head 语义。
type replacePair struct {
	Old string `json:"old"`
	New string `json:"new"`
	// 锚点插入（可选 · 与 `old` 互斥）：anchor 唯一命中 ⇒ New 位置拼 Insert。
	Anchor string `json:"anchor,omitempty"`
	Insert string `json:"insert,omitempty"`
	Pos    string `json:"pos,omitempty"`
}

// editAuditLine —— 审计的一行（一行一事件 · 追加只写）。
type editAuditLine struct {
	At           string `json:"at"`
	Event        string `json:"event"`
	Proposal     string `json:"proposal"`
	File         string `json:"file"`
	Mode         string `json:"mode"`
	BeforeSHA256 string `json:"before_sha256"`
	AfterSHA256  string `json:"after_sha256"`
	BeforeBytes  int64  `json:"before_bytes"`
	AfterBytes   int    `json:"after_bytes"`
	By           string `json:"by"`
	Confirm      string `json:"confirm"`
	AuditPath    string `json:"audit_path"`
	Session      string `json:"session,omitempty"`
	Note         string `json:"note,omitempty"`
	// ③-a（2026-09-21）：**批准件**（谁签的、签的哪一件）——「谁让它改的」也要能回读。
	Approval string `json:"approval,omitempty"`
	Approver string `json:"approver,omitempty"`
	// ③-b（2026-09-22）：写入前的**语法自检判决**（过 / 不适用）—— 拒的那一格不落审计（没写就不记账）。
	Syntax string `json:"syntax,omitempty"`
	// ③-c（2026-09-22 · `A4`）：**波纹指纹两枚**（§四.2 —— 与 `impact_digest` 配对的第二枚属 `B3`）。
	//   `impact_digest`  = 波纹摘要的 `sha256`（**只留指纹，不留正文** ✗）
	//   `impact_actual`  = 真红对拍的结果（`B3` 落它 —— 本批**只立字段、不填值** ✗）
	// `omitempty`：取不到波纹（例如仓根解析不到）⇒ 这一格不写，**不写空串冒充「有了」**（「读不到」不当「没有」）。
	ImpactDigest string `json:"impact_digest,omitempty"`
	ImpactActual string `json:"impact_actual,omitempty"`
	// ★ GAP-20260928-79（2026-09-28）：**回指授权物**两格 —— 审计行原先只记提案号，
	//   而作用域闸读的提案目录（proposalDir）与审计落点（editAuditPath）取自两条互相独立的
	//   变量链，之间原无一致性判据：只覆写 ZERG_PROPOSAL_DIR 就能用沙箱提案授权真仓内件，
	//   审计行落真审计、却携带指不回当趟授权物的沙箱提案号。这里增记**当趟真用的提案落点**
	//   与**提案件 sha16**，使任一行审计都能回读到「谁授权了这次写」的那份件。只增键，既有键不动。
	ProposalDir   string `json:"proposal_dir,omitempty"`
	ProposalSHA16 string `json:"proposal_sha16,omitempty"`
	// ★ GAP-20260928-79 **显式放行档**（2026-09-28 · 本枚）：合法分根沙箱（提案目录与审计目录
	//   不同根是**故意的**）此前会被上面的拒写档误伤 —— 放行闸 `--allow-cross-root <理由>`。放行时
	//   本行**明写**放行标志与理由（机器可读、可回读 ✗ 不许只在 stderr 说一句）。两格 `omitempty`：
	//   没放行 ⇒ 两格都不写（既有行 / 历史行逐字节不变 · 只增键，既有键不动）。
	AllowCrossRoot string `json:"allow_cross_root,omitempty"`
	AllowReason    string `json:"allow_reason,omitempty"`
	// ★ GAP-20261001-07（甲案 · 2026-10-01）：**目标件换仓**两格 —— 显式开闸
	//   `--allow-sibling-repo <名>` 放行时明写「同级仓名」与「它的根」（机器可读 · 可回读）；
	//   `File` 仍是**同级仓内**的相对路径 ⇒ 绝对落点 = SiblingRoot + "/" + File。
	//   两格 `omitempty`：不给旗标 ⇒ 两格都不写（既有行 / 历史行逐字节不变 · 只增键，既有键不动）。
	SiblingRepo string `json:"sibling_repo,omitempty"`
	SiblingRoot string `json:"sibling_root,omitempty"`
	// ★ L1-T5：与 `fs write` 的审计行**对齐两格**（均 `omitempty` ⇒ 默认档 / 历史行逐字节不变）。
	//
	//   `actor` —— 机器可读的分派身份：取自 `--by 'subagent:<id>'` 的 id 段。`by` 是自由文本
	//   （`dev edit` 缺省回落提案的 `subject`），按它筛「某个子代理改过哪几件」不可靠；
	//   `fs write` 的审计早就有这一格，同一条写面族两处形状不一致 = 对账要写两套。
	//   `plan_id` —— 这一笔写属于哪份计划（`--plan` 旗标优先，缺则 `$ZERG_PLAN_ID`），
	//   与 `fs write` 用**同一个**取值函数（`planTraceID`）· 不另立第二套口径。
	Actor  string `json:"actor,omitempty"`
	PlanID string `json:"plan_id,omitempty"`
}

// ── GAP-20261001-07（甲案 · 2026-10-01）：同级文仓显式开闸 `--allow-sibling-repo <名>` ──────────
//
// 病灶（现读）：`--file` 够不着与主仓**同级**的文仓（`Zerg-内部文档`）—— 两条路都断：
// `--file ../Zerg-内部文档/x.md`（含 `..`）在**前闸** `declaredFilesWhy` 被按用法错杀（rc=2 · `bad_file_path`）；
// `--file Zerg-内部文档/x.md`（无 `..`）被 `filepath.Join(root, …)` **静默改道**到仓内不存在的
// 假路径 `<仓根>/Zerg-内部文档/…`（当成新建件）—— 主闸也放行，件落在错的地方。
// ⇒ 只动一处闸不够，换根与落点判据都要动。
//
// 本条的选择（甲案 · 有先例、不另造成语）：
// 旗标**只收「名」不收路径**，名必须 ∈ 下面这份**编译期闭集** ⇒ 可达面 = 固定的
// 「主仓 + 表里那几个同级仓」两棵树（与门禁侧 `check-newfile-registry.py` 的 `LEDGER_SIBLING`
// 与 `check-docs-orphans-links.py` 的「两棵树 = 仓根 + 同级 Zerg-内部文档」**同集** ⇒ 不留「仓外任意件」的口子）。
// 根解析**接现读、不另造**：`<主仓根>/../<名>` —— 与 `statepath.DocsAltRoot()` / `scriptInvDocsRoot`
// 已有的同一条默认规则同形（✗ **不引第三个 env 名**：同级根的两枚 env 是既存债，不在本单扩）。
// 落点包含判据用**路径段版** `pathWithinDir`（`family_code.go` 那一件）✗ 不用 `strings.HasPrefix`。
// **默认态逐字节不变**：不给旗标 ⇒ 两条旧闸（`declaredFilesWhy` / `file_outside_repo`）判定式、
// 退码、输出逐字不动（下面走 `else` 那一支，语句与改前一字不差）。
var devEditSiblingRepos = []string{"Zerg-内部文档"}

// devEditSiblingRepoKnown —— 名是否在编译期闭集里（**逐字相等** · 不做大小写/路径规范化）。
func devEditSiblingRepoKnown(name string) bool {
	for _, n := range devEditSiblingRepos {
		if name == n {
			return true
		}
	}
	return false
}

// cmdDevEdit —— `zerg dev edit`：受控写入的唯一入口（默认干跑）。
func cmdDevEdit(inv *invocation, stdout, stderr io.Writer) int {
	// ★ 同给判定（`GAP-20260927-376` · `--dry-run` 与确认档**同给**）：`--dry-run`（只出计划件）与
	//   `--yes`（真写）**同给** = 两道确认档自相矛盾 ⇒ 用法错 2（不给结论）。
	//   修前：本命令走下面那条合并判定 `inv.dryRun || !(inv.confirmGiven && inv.yes)` ⇒ `inv.dryRun`
	//	   一真就进干跑支、**退 0**（零写入、审计也不落）—— 人给了 `--confirm=<本机名> --yes` 以为写了，
	//   实际一个字节没落：真写与计划件**退码不可区分、输出同形**（靠 sha256 回读才发现）。
	//   ★ 判定走**共享**那一处（`guard.go` 的 `dryRunYesConflict` —— `D3b` 反向对齐（2026-09-27）的
	//   **唯一共享判定**，全树 19 条真判「同给 ⇒ 2」命令同一口径）⇒ **不另写第二套**（禁同一口径两处实现 ✗）。
	//   ★ 位置 = **命令处理器入口**、在任何分支 / 任何盘面动作之前（与 `cmdGuarded` 同一形状；
	//   本命令的 `usage` 串早已声明互斥：`[--dry-run | --confirm=<本机名> --yes]`）。
	//   ★ 未同给（两枚未同时到）⇒ `dryRunYesConflict` 返回 `exitOK` ⇒ 照原样往下走
	//   （**单给任一档零行为改动**：`--dry-run` 独给仍退 0 · 确认档独给仍走下面原有的闸）。
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	// ★ 本单（Mr2109「甲案」仓内半 · 缺口 GAP-20260927-234「守卫 literal-text」）：`dev edit --literal-text` —— **声明口**的**可见回执**。
	//   用了该旗标就在 stderr 出一行逐字回执（「已声明本次命令行含字面文本」）。★ 硬线（本单铁律①/②）：**只出声、✗ 不放宽任何闸 / 审批 / 判据**
	//   —— 本块只印一行、不改任何变量 / 不改退码；下面所有判据（作用域 / 语法闸 / 批准件闸 / 钩子判决 / 审计）逐字不动
	//   ⇒ 带与不带，闸与审批的判决**逐字相同**。
	if inv.hasFlag("--literal-text") {
		fmt.Fprintf(stderr, "%s: ★ 已声明（--literal-text）：本次命令行含**字面文本**（不是命令）—— 本旗标只作**声明**、**不放宽任何闸 / 审批 / 判据**；免检口 = 命令串里出现 `literal-text`（缺口 GAP-20260927-234）。\n", progName)
	}
	proposalID := strings.TrimSpace(inv.flagVal("--proposal"))
	fileRel := strings.TrimSpace(inv.flagVal("--file"))
	fromPath := strings.TrimSpace(inv.flagVal("--from"))
	replacePath := strings.TrimSpace(inv.flagVal("--replace"))
	// ★ GAP-20261018-22（2026-10-18）：**内联补丁** `--replace-inline <JSON>`。
	//
	// 病灶（已亲核）：模型唯一工具面就是本 CLI —— `fs write` 明确「禁绝对路径出仓」，`fs run` 白名单
	// 不含 cp/tee ⇒ 它造不出装着补丁 JSON 的临时件，于是 `--replace <件>` 这条路对模型**物理上走不通**
	// （仓内写一枚临时件会把工作树弄脏，且 CLI 没有删件手段）。本旗标吃**内联 JSON 串**，落进程私有
	// 临时件（`os.CreateTemp` 走 TMPDIR · 跑完即删）后复用 `applyReplacements` —— 判据一字不新立。
	replaceInline := strings.TrimSpace(inv.flagVal("--replace-inline"))
	// ★ GAP-20261018-24（2026-10-18）：**base64 档** `--replace-inline-b64 <base64>`。
	//
	// 病灶（对话层实测 · 干净会话里真撞）：`--replace-inline` 在 CLI 直跑没问题，但模型经 `zerg chat`
	// 调它时会被**对话层的禁用字符扫描**拦掉 —— 补丁 JSON 里的 Go 源码必然含 `|`（`os.O_CREATE|os.O_RDWR`）
	// 与 `;`，而该扫描**不识别引号上下文**、直接扫整条命令串 ⇒ 任何真实补丁都带不过去（两次 rc=2）。
	// base64 的字符集只有 `A-Za-z0-9+/=` ⇒ 必不被过滤；解码后走同一条 `applyReplacements` 判据。
	if b64 := strings.TrimSpace(inv.flagVal("--replace-inline-b64")); b64 != "" {
		if replaceInline != "" {
			inv.setErr("usage", "bad_content_source", "`--replace-inline` 与 `--replace-inline-b64` 互斥")
			fmt.Fprintf(stderr, "%s: `--replace-inline <JSON>` 与 `--replace-inline-b64 <base64>` 是同一档的两种给法 ⇒ 只许给一种（退码 2 · GAP-20261018-24）\n", progName)
			return exitUsage
		}
		raw, derr := base64.StdEncoding.DecodeString(b64)
		if derr != nil {
			inv.setErr("usage", "replace_failed", "base64 解不开")
			fmt.Fprintf(stderr, "%s: `--replace-inline-b64` 解不开 base64：%v（退码 2）\n", progName, derr)
			return exitUsage
		}
		replaceInline = string(raw)
	}
	// ★ GAP-20260928-136（本单）：**路径口径归一** —— 三条路径入参（`--file` / `--from` / `--replace`）
	//   先过同一套口径 `devPathCanonical`：**仓内绝对**路径自动转成**仓内相对**（与提案面声明的形态同形
	//   ⇒ 两侧可互换；仓外绝对不转 —— `--file` 仍是越界写 ⇒ 2，矩阵格 `dev/edit#--file 绝对路径（越界写）` 不变）。
	//   位置：在**任何盘面动作**与作用域判定（`declaredFilesWhy` / 声明清单比对）之前 ⇒ 下游一律读归一后的形态。
	//   ★ 默认态（给的是仓内相对路径）**逐字不变**（`filepath.Clean` 对已净的串是恒等）。
	if r := repoRoot(); r != "" {
		fileRel = devPathCanonical(r, fileRel)
		fromPath = devPathCanonical(r, fromPath)
		replacePath = devPathCanonical(r, replacePath)
	}
	// ★ GAP-20261009-10 修法①（本枚）：**基线回放** `--base <件路径|HEAD|sha>`。
	baseSpec := strings.TrimSpace(inv.flagVal("--base"))

	// ★ GAP-20260928-22（本单）：**字段面先判** —— 照正解先例 `routeCheckFields`（`family_route.go`）把
	//   `--json <未知字段>` 的点名放到**处理器最前**（先于一切「前置缺参」判定）。修前坏字段名被
	//   `missing_proposal` 先撞（改前：`dev edit --json __zzbad__` ⇒ rc=2 detail=missing_proposal）⇒
	//   字段面够不到；前移后 ⇒ rc=2 detail=json_field_unknown:<字段>（与 `route ls` / `approve show` 同形）。
	//   ★ 口径一字不新立：判据仍是 `reportBadField`（同一句「未知字段 %q」+ 合法字段清单）；退码仍 2。
	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		for _, f := range inv.fields {
			ok := false
			for _, l := range fieldListOf(inv.path) {
				if l == f {
					ok = true
					break
				}
			}
			if !ok {
				inv.setErr("usage", "json_field_unknown:"+f, fmt.Sprintf("未知字段 %q", f))
				return reportBadField(stderr, inv.path, f)
			}
		}
	}

	// ①② 用法面先判（在任何盘面动作之前）
	if proposalID == "" {
		inv.setErr("usage", "missing_proposal", "缺提案 id")
		fmt.Fprintf(stderr, "%s: `dev edit` 必须给 `--proposal <提案 id>` —— 写**只允许改提案声明过的件**（§17.3 铁律③①）\n", progName)
		fmt.Fprintf(stderr, "先看现有件：%s dev proposal list\n", progName)
		return exitUsage
	}
	if fileRel == "" {
		inv.setErr("usage", "missing_file", "缺件名")
		fmt.Fprintf(stderr, "%s: `dev edit` 要一枚 `--file <仓内相对路径>`（可重复时逐次调用 —— 一次一个件，便于逐件对账）\n", progName)
		return exitUsage
	}
	if replacePath != "" && replaceInline != "" {
		inv.setErr("usage", "bad_content_source", "`--replace` 与 `--replace-inline` 互斥")
		fmt.Fprintf(stderr, "%s: `--replace <件>` 与 `--replace-inline <JSON>` 是**同一种内容来源的两种给法** ⇒ 只许给一种（退码 2 · GAP-20261018-22）\n", progName)
		return exitUsage
	}
	// ★ GAP-20260928-91（本枚）：**预检档不读目标件** ⇒ 内容来源整档不评（给了也不评、不给也不拒 ——
	//   预检要的只是「提案 ＋ 件名 ＋ 那枚批准件」）。但「`--from` 与 `--replace` 同给」这种**自相矛盾**
	//   的组合仍拒（不当它是第三态的一部分）；`--force` 一类无关旗标不受影响。
	if devEditPrecheckMode(inv) {
		if fromPath != "" && (replacePath != "" || replaceInline != "") {
			inv.setErr("usage", "bad_content_source", "`--from` 与 `--replace` 互斥")
			fmt.Fprintf(stderr, "%s: **预检档**（`--dry-run --confirm=<本机名>`）不读目标件 ⇒ 内容来源整档不评，但 `--from` 与 `--replace` 仍**不许同给**（退码 2）\n", progName)
			return exitUsage
		}
	} else if (fromPath == "") == (replacePath == "" && replaceInline == "") {
		inv.setErr("usage", "bad_content_source", "内容来源要给且只给一种")
		fmt.Fprintf(stderr, "%s: 内容来源**恰给一种**：`--from <件>`（整件替换）或 `--replace <件>` / `--replace-inline <JSON>`（逐格精确替换）；要「只验批准件、不写件」走**预检档**：`--dry-run --confirm=<本机名>`（第三态 · 零写入 · 零审计）\n", progName)
		return exitUsage
	}
	// ★ GAP-20261009-10 修法①：`--base` 只与 `--replace` 合用（`--from` 是整件替换，用不上基线）。
	if baseSpec != "" && fromPath != "" {
		inv.setErr("usage", "base_with_from", "基线回放只与逐格替换合用")
		fmt.Fprintf(stderr, "%s: `--base` 只与 `--replace` 合用（`--from` 是整件替换，用不上基线）⇒ 拒执（退码 2 · GAP-20261009-10 修法①）\n", progName)
		return exitUsage
	}
	if why := declaredFilesWhy([]string{fileRel}); why != "" {
		inv.setErr("usage", "bad_file_path", why)
		fmt.Fprintf(stderr, "%s: %s\n", progName, why)
		return exitUsage
	}
	root := repoRoot()
	if root == "" {
		inv.setErr("blocked", "repo_root_absent", "解析不到仓根")
		fmt.Fprintf(stderr, "%s: 解析不到仓根 ⇒ 不给结论（退码 8）\n", progName)
		return exitBlocked
	}
	// ★ GAP-20261001-07（甲案）：同级文仓显式开闸 —— `--allow-sibling-repo <名>`（**只收闭集里的名**）。
	//   名不在闭集（含给路径 / 给 `../Zerg-内部文档` / 空名）⇒ 退码 2；名在闭集但根不在盘 ⇒ 退码 8（不猜）。
	siblingGiven := inv.hasFlag("--allow-sibling-repo")
	siblingName, siblingRoot := "", ""
	if siblingGiven {
		siblingName = strings.TrimSpace(inv.flagVal("--allow-sibling-repo"))
		if !devEditSiblingRepoKnown(siblingName) {
			inv.setErr("usage", "unknown_sibling_repo", "同级仓名不在编译期闭集里")
			fmt.Fprintf(stderr, "%s: ★ **拒执** —— `--allow-sibling-repo %s`：同级仓**只收闭集里的名**（%s · 只收名、**不收路径** —— 路径形态一律拒）⇒ 退码 2（可达面 = 固定的「主仓 + 同级仓」两棵树 · GAP-20261001-07）\n",
				progName, siblingName, strings.Join(devEditSiblingRepos, " / "))
			return exitUsage
		}
		siblingRoot = filepath.Join(filepath.Dir(root), siblingName)
		if st, serr := os.Stat(siblingRoot); serr != nil || !st.IsDir() {
			inv.setErr("blocked", "sibling_root_absent", "同级仓根不在盘上")
			fmt.Fprintf(stderr, "%s: 同级仓 %s 的根不在盘上（%s）⇒ 不给结论（退码 8 · 不猜 · GAP-20261001-07）\n",
				progName, siblingName, siblingRoot)
			return exitBlocked
		}
		devEditNote(stderr, inv, "★ **显式开闸**（`--allow-sibling-repo %s`）—— 目标件换仓：相对路径按同级仓根 %s 解析（同级仓名与根进审计行 · GAP-20261001-07）",
			siblingName, siblingRoot)
	}
	outPath := filepath.Join(root, filepath.FromSlash(fileRel))
	if siblingGiven {
		outPath = filepath.Join(siblingRoot, filepath.FromSlash(fileRel))
		// 落点包含判据 = **路径段**版（✗ 不用 `strings.HasPrefix` —— 字符串前缀会把
		// `…/模型类/Zerg-内部文档` 当成 `…/模型类/Zerg` 的「仓内」，正是 `W-03` 病根）。
		if !pathWithinDir(siblingRoot, outPath) {
			inv.setErr("usage", "file_outside_repo", "件不在同级仓根下")
			fmt.Fprintf(stderr, "%s: `--file %s` 解析后不在同级仓根 %s 下 ⇒ 拒执（越界写 · 退码 2）\n", progName, fileRel, siblingRoot)
			return exitUsage
		}
	} else if !strings.HasPrefix(outPath, root+string(os.PathSeparator)) {
		inv.setErr("usage", "file_outside_repo", "件不在仓根下")
		fmt.Fprintf(stderr, "%s: `--file %s` 解析后不在仓根下 ⇒ 拒执（越界写 · 退码 2）\n", progName, fileRel)
		return exitUsage
	}

	// ★ GAP-20261012-09（本单）：**同级仓件防呆** —— 件路径按主仓根解析、而该**相对路径**在某个同级仓里
	//   真身存在、且本次未给 `--allow-sibling-repo` ⇒ 出**显式警告行**（多半是漏给旗标 = 会把文仓件
	//   静默新建到主仓同名路径 —— scope 是目录前缀、不区分两仓）。✗ 不拒执（合法主仓同名件仍可落），
	//   但绝不再静默：机器面 = stderr 逐字含 `sibling_missing`（缺口 GAP-20261012-09 的 want）。
	if !siblingGiven && fileRel != "" {
		for _, n := range devEditSiblingRepos {
			cand := filepath.Join(filepath.Dir(root), n, filepath.FromSlash(fileRel))
			if st, serr := os.Stat(cand); serr == nil && st.Mode().IsRegular() {
				fmt.Fprintf(stderr, "%s: ⚠ sibling_missing —— 件 `%s` 在**同级仓 %s** 里存在（%s），而本次未给 `--allow-sibling-repo %s` ⇒ 会落成**主仓同名路径** %s（两仓分家风险 · 缺口 GAP-20261012-09）\n",
					progName, fileRel, n, cand, n, outPath)
				break
			}
		}
	}

	// ③ 作用域：提案必须存在，且**声明过**这一件
	dir := proposalDir()
	// ★ GAP-20260928-79：两个落点不同源 ⇒ 真写档**拒执** · 干跑档**只出声**。同源（默认态）零输出。
	//   窄口径（Mr2109 拍）：拒写档**只在用户显式设了 `ZERG_PROPOSAL_DIR` 时**才进 —— 未显式给（默认态）
	//   或干跑（`--dry-run`，含确认档不齐的计划档）一律**只出声、不拒写**，逐字与改前相同（合法分根部署不受影响）。
	// ★ 2026-09-28（`GAP-20260928-79` · 本枚）**显式放行档**：合法分根沙箱（提案目录与审计目录不同根
	//   是**故意的**）此前被上面那条拒写档误伤 ⇒ 加一枚**显式**放行闸 `--allow-cross-root <理由>`
	//   （照 `--waive <步名> --reason` 先例 · **理由进审计行**）：
	//     给了**非空理由** ⇒ 放行（理由 + 放行标志写进审计行 · 后面照常走）
	//     **不给旗标**   ⇒ 与改前**逐字节相同**（fail-closed rc=2 · 零行为改动 ✓）
	//     给了旗标但**理由空 / 纯空白** ⇒ 拒执 rc=2（**有理由**才叫放行 —— 空理由 = 无声覆盖）
	//   ★ 明确**不**开 env 静默档：env 正是被同源假设坏掉的那个旋钮（静默覆盖 = 本缺口的病根）。
	allowCrossGiven := inv.hasFlag("--allow-cross-root")
	allowCrossReason := ""
	allowCrossUsed := false
	if allowCrossGiven {
		allowCrossReason = strings.TrimSpace(inv.flagVal("--allow-cross-root"))
		if allowCrossReason == "" {
			inv.setErr("usage", "allow_cross_root_no_reason", "放行旗标缺理由")
			fmt.Fprintf(stderr, "%s: ★ **拒执** —— `--allow-cross-root` 必须带**非空理由**（理由要进审计行）：空串 / 纯空白**不给放行**（退码 2 · 目标件与真审计零改动 · GAP-20260928-79）\n", progName)
			return exitUsage
		}
	}
	if m := proposalAuditMismatch(); m != "" {
		if allowCrossGiven {
			allowCrossUsed = true
			devEditNote(stderr, inv, "★ **显式放行**（`--allow-cross-root`）—— %s；理由：%s（放行标志与理由进审计行 · GAP-20260928-79）", m, allowCrossReason)
		} else if proposalAuditRefuse(inv) {
			// **在任何真写动作之前**拒执（退码 2 · 用法/配置错档，不取 8）：零写入、零审计。
			inv.setErr("usage", "proposal_audit_root_mismatch", m)
			fmt.Fprintf(stderr, "%s: ★ **拒执** —— %s；显式设了 ZERG_PROPOSAL_DIR ⇒ 真写前拒（退码 2 · 目标件与真审计零改动 · GAP-20260928-79）\n", progName, m)
			return exitUsage
		} else {
			fmt.Fprintf(stderr, "%s: ★ %s\n", progName, m)
		}
	}
	recs, err := loadProposals(dir)
	if err != nil {
		inv.setErr("blocked", "state_dir_unreadable", err.Error())
		fmt.Fprintf(stderr, "%s: 读不了提案目录 %s：%v ⇒ 不给结论（退码 8）\n", progName, dir, err)
		return exitBlocked
	}
	var prop *proposalRecord
	for i := range recs {
		if recs[i].ID == proposalID {
			prop = &recs[i]
			break
		}
	}
	if prop == nil {
		inv.setErr("usage", "proposal_not_found", "没有这个提案 id")
		fmt.Fprintf(stderr, "%s: 提案目录里没有 %q ⇒ 拒执（写必须有可审查物 ⇒ 先 `%s dev proposal new`）\n",
			progName, proposalID, progName)
		return exitUsage
	}
	if !containsStr(prop.Files, fileRel) {
		inv.setErr("usage", "file_not_declared", "这一件不在提案声明的改件清单里")
		fmt.Fprintf(stderr, "%s: **越界写被拒** —— 件 %s 不在提案 %s 声明的清单里（声明的是：%s）\n",
			progName, fileRel, proposalID, orDashList(prop.Files))
		fmt.Fprintf(stderr, "口径（§17.3 铁律③①）：写只允许改**提案声明过**的件 —— 要改这一件，先提一件声明它的提案\n")
		return exitUsage
	}
	if prop.State != "未决" && prop.State != "已批准" {
		inv.setErr("usage", "proposal_not_open", "提案已否决")
		fmt.Fprintf(stderr, "%s: 提案 %s 的状态是 %q ⇒ 拒执（已否决的件不许照它改码）\n", progName, proposalID, prop.State)
		return exitUsage
	}

	// ★★ GAP-20260928-91（本枚）**预检档（第三态）** —— 位置：提案闸 / 件路径闸 / 同级仓闸**之后**
	//   （那三闸都是只读的「这一件到底能不能碰」判定，预检要跟着同一套口径），读目标件 / 算 after /
	//   影响面 / 退点 / 审计**之前**（⇒ 本档物理上够不到写面：`outPath` 只用于打印，不读不写）。
	//   互斥：与干跑档（无 `--confirm`）、真写档（`--confirm` ＋ `--yes`）三档两两不重叠；同给判定
	//   （`--dry-run --yes`）在入口已退 2 ⇒ 本条只在「干跑 ＋ 确认值」这一格成立。
	if devEditPrecheckMode(inv) {
		return devEditPrecheck(stdout, stderr, inv, prop, proposalID, fileRel)
	}

	// ④ 算出「改完以后长什么样」+ 前后 sha256/字节数（不落盘的那一半）
	before, err := os.ReadFile(outPath) // 新件（还不存在）⇒ 空内容 + 记明「新建」
	beforeMissing := false
	if err != nil {
		if !os.IsNotExist(err) {
			inv.setErr("failed", "read_target_failed", err.Error())
			fmt.Fprintf(stderr, "%s: 读不了目标件 %s：%v（写失败即拒 · 不吞）\n", progName, outPath, err)
			return exitFail
		}
		beforeMissing = true
		before = []byte{}
	}
	// ★ GAP-20261009-10 修法①（本枚）**基线回放** `--base <件路径|HEAD|sha>`：给该旗标 ⇒
	//   `--replace` 的匹配基与审计的 `before` 取**基线内容**（而非现盘件）⇒ 已手改过盘的件
	//   （改前文本已不在盘上）也能把同一笔改动**回放**出真 before→after 的审计链。
	//   ★ 默认态（不给旗标）**逐字节不改**：`diskBefore` 只是 `before` 的副本，仅在 baseUsed 时被读。
	diskBefore := before
	baseUsed := false
	if baseSpec != "" && fromPath == "" {
		if beforeMissing {
			inv.setErr("usage", "base_target_absent", "基线回放要求目标件在盘上")
			fmt.Fprintf(stderr, "%s: `--base` 要求目标件 %s **在盘上**（基线回放 = 把同一笔改动落到已存在的现盘件；新件没有「回放」一说）⇒ 拒执（退码 2 · GAP-20261009-10 修法①）\n", progName, fileRel)
			return exitUsage
		}
		bc, berr := devEditResolveBase(baseSpec, root, fileRel)
		if berr != nil {
			inv.setErr("usage", "base_unresolvable", berr.Error())
			fmt.Fprintf(stderr, "%s: %v\n", progName, berr)
			return exitUsage
		}
		before = bc
		baseUsed = true
	}
	mode := "from"
	after := []byte{}
	if fromPath != "" {
		// ★ GAP-20260928-136：`--from` 与 `--file` 同一套口径 —— **仓内相对**按仓根解析、绝对原样。
		fromResolved := devPathResolveFrom(root, fromPath)
		after, err = os.ReadFile(fromResolved)
		if err != nil {
			inv.setErr("usage", "content_unreadable", err.Error())
			fmt.Fprintf(stderr, "%s: 读不了内容来源 %s：%v（退码 2 · 不猜内容）\n", progName, fromResolved, err)
			return exitUsage
		}
	} else {
		mode = "replace"
		// ★ GAP-20260928-136：`--replace` 同口径（仓内相对 ⇒ 仓根）。
		patchRef := devPathResolveFrom(root, replacePath)
		if replaceInline != "" {
			// 内联 JSON ⇒ 落进程私有临时件（TMPDIR · 跑完即删），复用同一套逐格判据。
			tmpf, terr := os.CreateTemp("", "zerg-inline-replace-*.json")
			if terr != nil {
				inv.setErr("usage", "replace_failed", terr.Error())
				fmt.Fprintf(stderr, "%s: 落不了内联补丁的临时件：%v\n", progName, terr)
				return exitUsage
			}
			if _, werr := tmpf.WriteString(replaceInline); werr != nil {
				_ = tmpf.Close()
				_ = os.Remove(tmpf.Name())
				inv.setErr("usage", "replace_failed", werr.Error())
				fmt.Fprintf(stderr, "%s: 写不进内联补丁的临时件：%v\n", progName, werr)
				return exitUsage
			}
			_ = tmpf.Close()
			patchRef = tmpf.Name()
			defer func() { _ = os.Remove(patchRef) }()
		}
		after, err = applyReplacements(before, patchRef)
		if err != nil {
			inv.setErr("usage", "replace_failed", err.Error())
			fmt.Fprintf(stderr, "%s: %v\n", progName, err)
			return exitUsage
		}
		if baseUsed {
			// ★ 安全闸（**只能更严** · 本单口径）：基线回放的结果必须与**现盘件逐字节相同** ——
			//   本旗标只做**零内容变更的回放**（补真 before→after 的审计链）；若不等，说明回放结果
			//   会覆盖现盘（可能含别路改动）⇒ 拒执（退码 2），绝不盲写。
			if !bytes.Equal(after, diskBefore) {
				inv.setErr("usage", "base_replay_diverges", "回放结果与现盘件不逐字节相同")
				fmt.Fprintf(stderr, "%s: **基线回放落点不符 ⇒ 拒执**：基线 %s ＋ `--replace` 算出的结果与现盘件 %s **不逐字节相同**（基线 %d 字节 → 结果 %d 字节 · 现盘 %d 字节）—— `--base` 只做**零内容变更的回放**（补真 before→after 的审计链），绝不覆盖现盘可能有的后改；要真改现盘请走 `--from <改后整件>` 或还原真前态后用 `--replace`（GAP-20261009-10 修法①）\n",
					progName, baseSpec, fileRel, len(before), len(after), len(diskBefore))
				return exitUsage
			}
			fmt.Fprintf(stderr, "%s: ★ **基线回放**（`--base %s`）—— `--replace` 的匹配基与审计的 `before` 取**基线内容**；回放结果与现盘逐字节相同 ⇒ **零内容变更**、只补真 before→after 的审计链（GAP-20261009-10 修法①）\n", progName, baseSpec)
		}
	}
	// ④-b **写入前语法自检**（③-b）：判的是「改完之后长什么样」，不是原件 —— 干跑也照样判，
	// 好让人先看见（计划面与真写面**同一份判决**，不是一个说绿一个说红）。
	syntaxJudg, syntaxWhy := editSyntaxCheck(fileRel, after)

	// ④-c **逐行 diff**（缺口 #1）：人签闸此前只拿到两枚 16 位短 sha + 字节数 ⇒ 看得出「变了」、
	// 看不出「改了哪几行」。这一块把**行级区间摘要**（`@@ -a,b +c,d @@` · 只行号 + 增减标记）补上 ——
	// ★ 与 sha256 **同一趟**算（`before`/`after` 就在手 ⇒ 不重读盘、不另算一遍）；★ 件正文一个字节
	// 都不进回执（进 = 泄露面 + 巨量输出，两条都犯 ✗）。同一枚 `lineDiff` 给人面两块（计划卡片 / 真写收尾）
	// 用 ⇒ 没有第二处算法。
	// ★ `GAP-20260928-133`：**一趟对齐**算两块 —— 行号面（`lineDiff`）与**差异正文面**（`bodyDiff`）
	// 共用同一份 ops 与**同一处** hunk 边界（`devEditHunkRanges`）⇒ 没有第二处算、也没有第二处划界。
	// 正文面**只喂干跑档**（`emitDevEditPlan`）；真写档（下面 `emitDevEditLineDiff` 那一处）一个字节
	// 都不进 ⇒ **真写面逐字不变** ✗。
	align := devEditAlignOf(before, after)
	lineDiff := devEditLineDiffOf(align)
	bodyDiff := devEditDiffBodyOf(align)

	beforeSHA := sha256Of(before)
	afterSHA := sha256Of(after)
	auditPath := editAuditPath()
	// ★ GAP-20260928-79：审计行**回指授权物** —— 记下当趟真用的提案落点与提案件 sha16。
	//   提案号由 line.Proposal 给；落点 + sha16 补上「点回那份授权物」的另外两格。
	//   提案件读不到 ⇒ 该格留空（omitempty · 不写空串冒充「有了」）。
	propDirUsed := dir
	propSHA16 := ""
	if prop != nil && prop.ID != "" {
		if pb, rerr := os.ReadFile(filepath.Join(propDirUsed, prop.ID+".json")); rerr == nil {
			propSHA16 = shortSHA(sha256Of(pb))
		}
	}
	row := map[string]string{
		"proposal": proposalID, "file": fileRel, "mode": mode,
		"before_sha256": shortSHA(beforeSHA), "after_sha256": shortSHA(afterSHA),
		// ★ GAP-20260927-239：**回执直出全 64 位 sha256** —— 两枚短 sha（16 位）只够判「变了没」，
		//   定点复核（对拍某一份候件 / 核回滚点）还得另跑一次哈希工具。这里把全 64 位放在**内部行键**
		//   （`_full` 后缀 · **不进 `devEditFields`** ⇒ `--json` 点名不到它 = 契约面一字不动 ✗），
		//   只由下面的人面（计划面 `emitDevEditPlan` / 真写面 stderr）直接打出来。
		"before_sha256_full": beforeSHA, "after_sha256_full": afterSHA,
		"before_bytes": fmt.Sprintf("%d", len(before)), "after_bytes": fmt.Sprintf("%d", len(after)),
		"audit_path": auditPath, "out_path": outPath, "syntax": syntaxJudg,
	}

	// ③-a 人签批准件（**只读**判定）：干跑也要能看见「有没有、验没验过」——
	// 这一格是**本命令的真写前置**，不是提示语（无件/手写件/范围不符 ⇒ 下面直接拒执）。
	appr := devEditLoadApproval(inv, fileRel)
	row["approval"], row["approval_path"] = appr.Judg, appr.Path

	// ⑤ 干跑（默认那一态）：计划件 + 零副作用 + **`A4` 影响面摘要与钩子判决**
	//    判据（任务单 §二 `A4`）：① 干跑零副作用（前后件字节不变 · 无审计件产生）；
	// ★ 写面角色闸（2026-10-29）：真写只许虫族对话（干跑一律放行）。
	if rc := writeActorGuard(inv, stderr); rc != exitOK {
		return rc
	}
	//    ② 三行**只在受影响项 ≥1 时**打；④ 批准件判据逐字未变（下面那条闸与 ③-a 一字未动）。
	if inv.dryRun || !(inv.confirmGiven && inv.yes) {
		// `A4`：钩子分档（纯判据 + 只读取数 —— 不写任何东西）。判据与取数在 `family_impact_hook.go`。
		// ★ `GAP-20261001-77`（丙案）：把提案的退点件（`--rollback`）喂进钩子 —— 找回路径多一条。
		hook := impactHookOf(root, fileRel, before, after, prop.Rollback)
		summary := impactDryRunSummaryOf(root, fileRel, beforeMissing)
		if summary.Taken {
			row["impact_digest"] = impactDigestOf(summary.Text)
		} else if summary.State == impactSummaryNewFile {
			// ★ 本单：**新增件**与「没取到数」**不许同一种输出**（此前两态都写「未取数 —— 不是「没有」」）。
			row["impact_digest"] = "（新增件 —— 本件改前没有前态）"
		} else if summary.State == impactSummaryUnreadable {
			row["impact_digest"] = "（读不到 —— 不是「没有」· 不给结论）"
		} else {
			row["impact_digest"] = "（未取数 —— 不是「没有」）"
		}
		// 影响面摘要打 stderr（人面三行**只在受影响项 ≥1 时**打 —— 零影响时打三行 = 灌噪声）。
		emitImpactDryRunSummary(stderr, summary)
		emitImpactHookBlock(stderr, hook)
		// ★ 退建议（本件口径 · `GAP-20260927-216`）：上面那张卡片的「能退吗」档 2 给的是
		// `git revert <末笔碰本件的提交> -- <件>` —— 它**跑不通**（`git revert` 不吃 pathspec）、
		// 也**取不到改前态**（改前工作树含未提交改动 ⇒ 那一版不在任何提交里）。这一块把真能回来的
		// 那一行给出来（锚 `before_sha256` + 提案退点件），无退点可用时**明说不可退**。
		// ★ 2026-09-27（本枚）**退点档只算一次**：这一枚 `rp` **同时**给人面（下面那块）与机器面
		// （`rollback_*` 四格）用 ⇒ 两个面读**同一格**，没有第二处算法。
		rp := devEditReturnPointOf(root, prop, fileRel, beforeSHA, beforeMissing)
		row["rollback_verdict"] = rp.Verdict()
		row["rollback_tier"] = fmt.Sprintf("%d", rp.Tier)
		row["rollback_cmd"] = devEditRollbackCmdCell(rp)
		row["rollback_why"] = rp.Why
		// ★ `approver` 这一格今天**悬空**：`devEditFields` 列着它、干跑 row 里却没有 ⇒ 任何 `--json`
		// 都在字段面倒下、还报「未知字段 approver」而同一行又把 approver 列成合法字段（本枚实测）。
		// 这里补上**同一枚批准件**读出的批准人（与上面「批准件」那一格同源 · 不另算）。
		// ★ **真写档一字不动** ✗（本单要求：真写档机器面逐字不变 ⇒ 只在这一支里补）。
		row["approver"] = appr.Appr
		// ★ GAP-20260927-339（2026-10-04 本枚）：`approval_scope_hit` 这一格 —— 干跑档机器面
		//   直读「批准件 scope 覆不覆盖本次改件」（`yes`/`no`/`（… 判不了）`）。取值与真写闸那一枚
		//   `approvalScopeCovers` **同源**（读同一枚批准件 · 不另算）；只在这一支（干跑）落，真写档
		//   一字不加（真写档给出这些名字 ⇒ 写前拒 · 见 `devEditDryRunOnlyFields`）。
		row["approval_scope_hit"] = appr.ScopeHit
		// ★ GAP-20260927-441（2026-10-04 本枚）：**批准面外**这一档 —— 批准件在盘（读得动）但
		//   `devEditLoadApproval` 判「不算批准」（范围不含本件 / 未签名 / 工具不符 / 件读不动）时，
		//   干跑此前只在 `批准件` 那一行的括号里提示「（不算批准）」却仍**退 0** ⇒ 干跑绿 ≠ 可落
		//   （同一输入真写退 2）。这里把它标进 row：计划面直出「本件不在批准面」一整行，下面再把
		//   判决**升级为可判定的退码**（退 2 · 与「钩子必拦 / 缺确认档」同档 · 不新立码）。
		//   ★ 「无件」一档（`!appr.Present`）**不在此列** —— 那是「先看后签」的正路，仍退 0。
		if appr.Present && !appr.OK {
			row["approval_outside"] = "本件**不在批准面**（批准件在盘但不算批准）：" + appr.Judg
		}
		// ★ `GAP-20260928-155`（2026-09-28 · 本枚）：**差异正文进机器面** —— 人面那一块
		//   （`emitDevEditDiffBody`）已可用，可机器面此前只有行号面 + `±N` ⇒ 脚本切不出「到底改了什么」。
		//   两格都取自**同一趟对齐 / 同一处 hunk 边界**（上面那句 `devEditDiffBodyOf(align)` 的 `bodyDiff`）
		//   ⇒ 与人面正文**逐字同源**，**不新开第二条差异生成链** ✗；人面既有输出一字不动 ✗。
		//   ★ `diff_body` = 统一差异正文（` `上下文 / `-`改前 / `+`改后 · 每行一条）逐字。
		//   ★ `diff_body_truncated` = **未给全的实话**（三态可判 · `true` 起头那一档自带宽条数）：
		//     · 逐字节相同 ⇒ 正文空 + `false`（没有正文可给 —— 与「粗档不给」不是一回事）
		//     · 粗档（超预算）⇒ 正文空 + `不适用（…）`（逐行对齐无精确值 ⇒ 不给正文，禁编）
		//     · 真截断 ⇒ 正文 = 已给的条 + `true（未列 N 条 …）`（**条数照实 · 禁默默丢** ✗）
		//     · 未截断 ⇒ 正文 = 全部条 + `false`
		//   ★ 两格只在**干跑档**填（真写档一格不给 ⇒ 写前拒 · 见 `devEditDryRunOnlyFields`）。
		row["diff_body"] = strings.Join(bodyDiff.Lines, "\n")
		row["diff_body_truncated"] = devEditDiffBodyTruncFlag(bodyDiff)
		// ★ GAP-20260928-160（残留第三处）：**截断 / 粗档进 `warnings[]`** —— 此前这两档只在
		//   `diff_body_truncated` 这一格里自报（脚本不点名那一格就看不见「正文没给全」⇒ 把截断读成完整）。
		//   口径与「影响面摘要读不到」那几条同款：**是事实才报**（未截断 / 逐行无差 ⇒ 一条不报，不装）。
		if bodyDiff.More > 0 {
			inv.warnf("差异正文**截断**：只给了前 %d 条，还有 %d 条未列（正文面预算 %d 字节 —— 只给前面这些，不说成完整 ✗）；要全量差异请在本机对这两版跑 `diff -u`",
				len(bodyDiff.Lines), bodyDiff.More, devEditDiffBodyBudget)
		}
		if bodyDiff.Coarse {
			inv.warnf("差异正文**粗档不给**（老行×新行 超预算 %d 格 ⇒ 逐行对齐无精确值 ⇒ 正文一格不给）—— `diff_body` 为空**不是「没有差异」**，别读成「没改动」",
				devEditDiffCellBudget)
		}
		// ★ 2026-09-29（`GAP-20260927-261` · 本枚）：**红契约进机器面**。上面那个
		//   `impactDryRunSummaryOf` 已经把层行算好（`summary.Layers` —— 人面那三行也是从它出的）
		//   ⇒ 这里**不另跑一遍、不解析散文** ✗，只把同一趟层行里的**闭集字段 `red`** 抽出来。
		//   ★ 「没取到数」那一档（`summary.Taken == false`）**不许写零 / 不许写空当「没有」**：
		//     三态逐字（与 `impact_digest` 那一格同款纪律）：取到数 ⇒ 取值 · 未取数 ⇒ 明写「未取数」·
		//     读不到 ⇒ 明写「读不到 ⇒ 不给结论」。脚本据此可把「没红」与「没数」分开。
		row["red_contracts"] = devEditRedContractsCell(summary)
		row["contract_hits"] = devEditContractHitsCell(summary)
		emitDevEditRollbackAdvice(stderr, prop, fileRel, beforeSHA, len(before), rp)
		// 指纹（**摘要正文逐字进哈希** ⇒ 第三者可复算；正文本身打到上面那段，不进审计）。
		if summary.Taken {
			fmt.Fprintf(stderr, "%s: 波纹指纹 impact_digest=%s（sha256 of 上面那段摘要正文 · 第三者可复算 · §四.2 只留指纹）\n",
				progName, row["impact_digest"])
		} else if summary.State == impactSummaryNewFile {
			fmt.Fprintf(stderr, "%s: 波纹指纹：**新增件**（本件改前没有前态 ⇒ 没有「改前波纹」可摘要）⇒ 干跑不写指纹\n", progName)
		} else if summary.State == impactSummaryUnreadable {
			fmt.Fprintf(stderr, "%s: 波纹指纹：**读不到**（改前态取不到 —— 不是「没有」）⇒ 干跑不写指纹（不给结论）\n", progName)
		} else {
			fmt.Fprintf(stderr, "%s: 波纹指纹 **未取数** ⇒ 干跑不写指纹（真写那一侧的审计行照「缺摘要」处置并点名）\n", progName)
		}
		// ★ 包封真值（`G-08` 已解 · **同一份取值**，不与上面两行各算一遍）：干跑摘要 + 钩子判决自本批
		// 起进 `meta` 的按需子键（`dry_run` / `impact_digest` / `impact_rows` / `impact_hook`），
		// 拿不到 / 必拦 这两类**真事**进 `warnings[]` —— 顶层仍是那六键（一个键都没加）。
		inv.metaAddJSON("dry_run", "true")
		if summary.Taken {
			inv.metaAddStr("impact_digest", row["impact_digest"])
			inv.metaAddJSON("impact_rows", fmt.Sprintf("%d", summary.Rows))
		} else if summary.State == impactSummaryNewFile {
			inv.warnf("影响面摘要：**新增件**（本件改前本来就没有前态）—— 不是「未取数」、也不是「没有」：%s", summary.Reason)
		} else if summary.State == impactSummaryUnreadable {
			inv.warnf("影响面摘要**读不到**（改前态取不到 —— 不是「没有」）⇒ **不给结论**：%s", summary.Reason)
		} else {
			inv.warnf("影响面摘要**未取数**（不是「没有」）：%s —— 真写那一侧照「缺摘要」处置并点名", summary.Reason)
		}
		inv.metaAddStr("impact_hook", fmt.Sprintf("%s（类=%s）", hook.Tier, hook.Class))
		if hook.Tier == impactHookTierBlock {
			inv.warnf("钩子判决**必拦**（类=%s）：%s", hook.Class, hook.Why)
		}
		// ★ `GAP-20261029-14`（2026-10-29 本枚）：**编译预检**（`go build -overlay` · 只报不拒）。
		//   差口：干跑此前只判「`old` 恰好命中 1 次」，**不判新件能不能编译** —— 改了签名而调用点
		//   没跟上时，干跑绿、真写绿、回读也对，整包却编不过（树断到有人手工 `go build` 才发现）；
		//   而对话（卵）没有 bash 工具、**永远无法自验编译** ⇒ 这道读数只能由干跑给出。
		//   ★ **只报不拒**：两格只进 `--json` 与人面一行，**真写档的放行条件一个字未动** ✗。
		//   ★ 两格只在干跑档填（真写档给出这两名 ⇒ 写前拒 · 见 `devEditDryRunOnlyFields`）。
		row["check"], row["check_detail"] = devEditCompileCheck(root, fileRel, after)
		if !inv.dryRun {
			// 三态：**没带干跑旗标但确认档不齐** ⇒ 出计划件（fail-closed：从不提问、也从不偷偷写）
			row["result"] = "planned"
			if rc := emitDevEditPlan(stdout, stderr, row, prop, beforeMissing, inv, true, hook, lineDiff, bodyDiff); rc != exitOK {
				return rc
			}
			return exitUsage
		}
		row["result"] = "planned"
		if rc := emitDevEditPlan(stdout, stderr, row, prop, beforeMissing, inv, false, hook, lineDiff, bodyDiff); rc != exitOK {
			return rc
		}
		// ★ GAP-20260927-441：**批准面外 ⇒ 干跑不给放行判决**（退 2 · 与「钩子必拦」同档 · 不新立码）。
		//   件与审计一个字节不动（只改判决），但要落本件必须先扩 scope —— 逐字给人下一步。
		if appr.Present && !appr.OK {
			inv.setErr("usage", "approval_outside", "干跑：批准件不含本次要改的件 ⇒ 真写会被拒")
			fmt.Fprintf(stderr, "%s: **本件不在批准面 ⇒ 干跑退 2**（批准件在盘但不算批准）：%s\n", progName, appr.Judg)
			fmt.Fprintf(stderr, "%s: 目标件一个字节未动：%s（审计也未落 —— 没写就不记账）\n", progName, outPath)
			fmt.Fprintf(stderr, "%s: 要落本件先扩 scope：%s approve new --tool %s --scope %s --by <人名> --note <理由>\n",
				progName, progName, devEditApprovalTool, fileRel)
			fmt.Fprintf(stderr, "error.kind=usage · detail=approval_outside · retryable=false · remedy=fix_usage\n")
			return exitUsage
		}
		// 钩子判决「必拦」⇒ **这一步没通过钩子**：干跑不给放行判决（退码 2 · 与既有的
		//「缺确认档 ⇒ 2」同一档，不新立码）。**真写前置一字未动** ⇒ 这一条**只落在干跑上**
		//（`R28` 的「删前波纹门」是另开一门，属 `C1`）—— 差口在上面那一块里照实点名。
		if hook.Tier == impactHookTierBlock {
			inv.setErr("usage", "impact_hook_block", "钩子判决为必拦（"+hook.Class+"）")
			fmt.Fprintf(stderr, "%s: **钩子判决「必拦」⇒ 干跑退 2**（类=%s）：%s\n", progName, hook.Class, hook.Why)
			fmt.Fprintf(stderr, "%s: 目标件一个字节未动：%s（审计也未落 —— 没写就不记账）\n", progName, outPath)
			fmt.Fprintf(stderr, "%s: 判断口径见上面那两块（`impact_hook` / `impact_criteria` 两行可脚本切分）\n", progName)
			fmt.Fprintf(stderr, "error.kind=usage · detail=impact_hook_block · retryable=false · remedy=fix_usage\n")
			return exitUsage
		}
		return exitOK
	}
	if !devEditHostAccept(inv.confirm) {
		inv.setErr("usage", "confirm_mismatch", "确认值不匹配本机名")
		fmt.Fprintf(stderr, "%s: 确认值不匹配目标（--confirm 给的是 %q，本机名是 %q）⇒ 不执行\n",
			progName, inv.confirm, planHost())
		return exitUsage
	}

	// ⑤-b 真写的**语法闸**（③-b）：不过 ⇒ 拒写（退码 2）；判不了 ⇒ 不给结论（退码 8）。
	//     位置在批准件闸**之前**：先看「改成了什么」再看「谁批的」—— 内容本身就是废件时，
	//     让人先改内容，别先去签一枚批废件的批准件。
	if syntaxJudg == "不过" {
		inv.setErr("usage", "syntax_check_failed", "改后的内容语法不过")
		fmt.Fprintf(stderr, "%s: **语法自检不过 ⇒ 拒写**（改后的 %s 解析不了）：\n    %s\n", progName, fileRel, syntaxWhy)
		fmt.Fprintf(stderr, "口径（③-b）：写盘前先自检 —— `.py` 走 `ast.parse`、`.sh` 走 `bash -n`、`.json`/`.yaml` 走 Go 侧解析；**不过的件一个字节都不写**\n")
		fmt.Fprintf(stderr, "  目标件未动：%s（审计也未落 —— 没写就不记账）\n", outPath)
		fmt.Fprintf(stderr, "先看计划件：%s dev edit --proposal %s --file %s … --dry-run（计划面会打出同一份判决）\n", progName, proposalID, fileRel)
		fmt.Fprintf(stderr, "error.kind=usage · detail=syntax_check_failed · retryable=false · remedy=fix_usage\n")
		return exitUsage
	}
	if syntaxJudg == "不判" {
		inv.setErr("blocked", "syntax_check_unavailable", "语法自检跑不起来")
		fmt.Fprintf(stderr, "%s: **语法自检跑不起来 ⇒ 不给结论**（不假装检过）：%s\n", progName, syntaxWhy)
		fmt.Fprintf(stderr, "口径（③-b）：判不了就不写 —— 要么把解释器装上，要么改一个不适用自检的件\n")
		return exitBlocked
	}

	// ⑥ 真写的第一道闸 = **人签批准件**（无件 / 手写件 / 批的范围不含本次改件 ⇒ 退码 2）：
	//   与 `approve` 族同一条验签路（`verifyTicketState` = 消费者那一个判定口），**不另写第二套**。
	if rc := devEditRequireApproval(inv, appr, fileRel, stderr); rc != exitOK {
		return rc
	}

	// ★ 2026-09-28（`GAP-20260928-09` 同族 · 本枚）**字段面先判**（`--json <字段>` 的**名字**校验前移到写盘之前）。
	//   修前这一判**只有一个落点** —— 真写档末尾 `selectJSON(…, devEditFields, row)`（`requireFields`
	//   与 `reportBadField` 都在它里面）：件**已经写完了**才因字段面退 2 ⇒ 实测审计里照落一条
	//   `before_sha256 == after_sha256` 的 `edit` 事件（「拒执」与「真写」从盘面分不开）。★ 口径**一字不新立**：
	//   仍是 §九 M6 I5 的 `reportBadField`（同一句「未知字段 %q」+ 合法字段清单 + `See …--help`）与 `K2` 的
	//   `requireFields`（不给字段 ⇒ 2）；形状与 `family_impact.go` / `family_approve.go` / `family_agent_ops.go` /
	//   `family_route.go` / `family_gate_show.go` / `family_gate_results.go` / `family_eggs_cocoons.go` 那 8 处**逐字同形**
	//   （同一枚口 · 不另写第二套）。
	//   ★ 位置选择：落在**写盘动作之前**、而**不**提到命令入口 —— 上面那些读面分支（干跑档已自带
	//   同一枚字段面判定：`emitDevEditPlan` 传 `inv.fields`）与确认档 / 语法闸 / 批准件闸的**优先级一字不动**：
	//   干跑档倍数与天平都跟修前**逐字同值**，变的只有一件事 —— 真写档不再先写后报。
	//   第一个真写动作 = 下面的 `appendEditAudit`（审计先落盘）⇒ 本块在它之前 ✓（本条下面的两道门都只读）。
	// ★ GAP-20260928-22（本单）：**字段面（名字校验）已前移到 `cmdDevEdit` 处理器最前**（见本件上方入口那一块）
	//   ⇒ 本处不再重复名字校验；`--json` 走到这里时字段名**必已在闭集内**（否则早在入口退 2）。
	if inv.jsonGiven {
		// ★ 2026-09-28（`GAP-20260928-09` **残留** · 本枚）**本档必不产出的字段名 ⇒ 写前拒**。
		//   上面那一段只判「名字在不在命令的字段表里」：`approver` / `rollback_verdict` / `rollback_tier` /
		//   `rollback_cmd` / `rollback_why` 五格**在表里**（`devEditFields` 列着），却只由**干跑档**填
		//   （退点四格见干跑支的 `devEditReturnPoint`、`approver` 见干跑支那一行）⇒ 真写档的 row 里没有它们，
		//   收口落在末尾 `selectJSON(…, inv.fields, row)` 里的 `marshalObject` 上 ⇒ **件已经写完了**才退 2
		//   （与修前同病：同一发「既写了件、又退 2 报 usage」）。
		//   口径**一字不新立**：判据就是 `--json` 出口那一枚 `marshalObject` —— 这里拿**本档 row 的原样**先试
		//   一次投影，试出 `bad` 就用**同一枚** `reportBadField`（逐字同句）报，只把位置挪到第一个真写动作
		//   （下面 `appendEditAudit`）之前。`result` 那一格本档**确实产出**（写成功后置 `written`）⇒
		//   探针里照置，好字段名**不误伤**（`proposal` / `file` / `mode` / 两枚 sha / 两枚字节 / 审计与目标路径 /
		//   `approval` / `approval_path` / `syntax` 与 `result` 全在 probe 里 ⇒ 逐字照旧）。
		probe := make(map[string]string, len(row)+1)
		for k, v := range row {
			probe[k] = v
		}
		probe["result"] = "written"
		if _, bad := marshalObject(inv.fields, probe); bad != "" {
			fmt.Fprintf(stderr, "%s: 本档（真写）不产出字段 %q ⇒ **写前拒**（未落盘、未记审计）\n", progName, bad)
			inv.setErr("usage", "json_field_unknown:"+bad, fmt.Sprintf("未知字段 %q", bad))
			return reportBadField(stderr, inv.path, bad)
		}
	}

	// ⑦ 真写：**审计先落盘**（写不进日志就不许执行 · §九 M3 C5）⇒ 再写件 ⇒ 再自检回读 sha256
	by := strings.TrimSpace(inv.flagVal("--by"))
	if by == "" {
		by = prop.Subject
	}
	if by == "" {
		by = "（未声明）"
	}
	// ⑥-b（`A4`）**波纹指纹**：取一次影响面摘要（**只读** · 默认档），把它的 `sha256` 记进审计行 ——
	// **只留指纹、不留正文** ✗（§四.2 第 3 件）。**未取到数** ⇒ 那一格不写（`omitempty`）+ stderr 点名
	//（「读不到」不当「没有」）；**一律不拦写**（`impact_digest` **不是放行条件** ✗ —— `R14` 只拍「先只记」那一步）。
	impactSum := impactDryRunSummaryOf(root, fileRel, beforeMissing)
	digest := ""
	if impactSum.Taken {
		digest = impactDigestOf(impactSum.Text)
	}
	// ★ L1-T5：`--by 'subagent:<id>'` 的 id 段单列进 `actor`（与 `fs write` 同一枚前缀常量 ·
	//   默认档 `by` 不是子代理形态 ⇒ actor 留空 ⇒ omitempty 不写这一格，历史行形状不变）。
	editActor := ""
	if strings.HasPrefix(by, fsSubagentByPrefix) {
		editActor = strings.TrimSpace(strings.TrimPrefix(by, fsSubagentByPrefix))
	}
	line := editAuditLine{
		At: time.Now().Format(time.RFC3339), Event: "edit", Proposal: proposalID, File: fileRel,
		Mode: mode, BeforeSHA256: beforeSHA, AfterSHA256: afterSHA,
		BeforeBytes: int64(len(before)), AfterBytes: len(after), By: by,
		Confirm: inv.confirm, AuditPath: auditPath,
		Session: os.Getenv("ZERG_CHAT_SESSION"),
		Actor:   editActor, PlanID: planTraceID(inv),
		Approval: appr.Path, Approver: appr.Appr, Syntax: syntaxJudg,
		ImpactDigest: digest,
		// ★ GAP-20260928-79：回指授权物 —— 当趟真用的提案落点与提案件 sha16
		// （提案号 → 件 = <proposal_dir>/<proposal>.json，sha16 钉住它的字节）。
		ProposalDir: propDirUsed, ProposalSHA16: propSHA16,
	}
	if siblingGiven {
		// ★ GAP-20261001-07：目标件换仓的放行**必须留痕** —— 同级仓名 + 它的根两格写进审计行
		//   （`File` 仍是同级仓内相对路径；绝对落点 = `SiblingRoot` + "/" + `File`）。
		//   只增键 + `omitempty` ⇒ 不给旗标的行 / 历史行逐字节不变。
		line.SiblingRepo = siblingName
		line.SiblingRoot = siblingRoot
	}
	if allowCrossUsed {
		// ★ GAP-20260928-79 显式放行档：放行**必须留痕** —— 放行标志 + 理由两格写进审计行
		// （「凭什么允许这次异源写」要能事后回读到 · 只增键，既有键不动）。
		line.AllowCrossRoot = "yes"
		line.AllowReason = allowCrossReason
	}
	if beforeMissing {
		line.Note = "新建件（写前不存在）"
	}
	// ★★ 退点前置（本单 · 任务单 退-1·拍-6）：**写盘之前**先把改前整件落进退点归档 ＋ 落一枚可执行
	//   退点档（`cp -p <退点件> <原路径>` ＋ `sha256 == before_sha256` 断言）。落不下 ⇒ **fail-closed
	//   拒写** —— 目标件一字节不动、审计也不落（「退点没落下 ⇒ 拒写」）。顺序：本步**先于** appendEditAudit。
	rpArchive, rpRestore, rpErr := devEditLandReturnPoint(outPath, fileRel, before, beforeSHA, beforeMissing)
	if rpErr != nil {
		inv.setErr("failed", "rollback_point_unlanded", rpErr.Error())
		fmt.Fprintf(stderr, "%s: **退点没落下 ⇒ 拒写**（fail-closed · 退点前置）：%v\n", progName, rpErr)
		fmt.Fprintf(stderr, "%s: 口径：写盘**之前**先把改前整件落 `<状态目录>/退点归档-<日期>/`（同目录落一枚可执行退点档 `<件名>.恢复.sh`）—— 落不下就**不动件、不记账**\n", progName)
		fmt.Fprintf(stderr, "%s: 目标件一个字节未动：%s（审计也未落 —— 没写就不记账）\n", progName, outPath)
		fmt.Fprintf(stderr, "error.kind=failed · detail=rollback_point_unlanded · retryable=true · remedy=fix_env\n")
		return exitFail
	}
	if rpArchive != "" {
		fmt.Fprintf(stderr, "%s: ★ 退点前置：改前整件已落退点归档 —— 退点件 %s · 可执行退点档 %s\n", progName, rpArchive, rpRestore)
	} else {
		fmt.Fprintf(stderr, "%s: ★ 退点前置：本件写前不在盘（新件）⇒ 无退点件可落；可执行退点档（`rm`）→ %s\n", progName, rpRestore)
	}
	if err := appendEditAudit(auditPath, line); err != nil {
		inv.setErr("failed", "audit_unwritable", err.Error())
		fmt.Fprintf(stderr, "%s: **审计落不下盘 ⇒ 拒执**（§九 M3 C5「写不进日志就不许执行」）：%v\n", progName, err)
		return exitFail
	}
	if digest == "" {
		// ★ GAP-20260928-106（本单）：这三条**真事**经 `devEditNote` 同时落两处 —— stderr（人面**一字未变**）
		//   与包封 `warnings[]`（机器面）。修前它们**只在 stderr 出声** ⇒ 真写档的 `warnings[]` 恒 `[]`。
		if impactSum.State == impactSummaryNewFile {
			devEditNote(stderr, inv, "★ 波纹指纹：**新增件**（本件改前本来就没有前态 ⇒ 没有「改前波纹」可摘要）—— 不是「取不到」，也不是「没有」：%s",
				impactSum.Reason)
		} else if impactSum.State == impactSummaryUnreadable {
			devEditNote(stderr, inv, "★ 波纹指纹**读不到**（改前态取不到 —— 不是「没有」）⇒ 不给结论：%s",
				impactSum.Reason)
		} else {
			devEditNote(stderr, inv, "★ 波纹指纹**取不到**（`impact_digest` 那一格没写 —— 「读不到」不当「没有」）：%s",
				impactSum.Text)
		}
		// ★ 上面那句「包封的 `warnings[]` 今天恒 `[]` ⇒ 没有落点」的**症状**已治（GAP-20260928-106）：
		//   缺摘要这一格现在**有落点**（`warnings[]`）。此句改为声明落点，机器面可读、不再恒 `[]`。
		devEditNote(stderr, inv, "★ 本趟 `impact_digest` 未写 ⇒ 「缺摘要」这一格**已进包封的 `warnings[]`**（机器面可读 · 不再恒 `[]` · GAP-20260928-106）")
	} else {
		fmt.Fprintf(stderr, "%s: 波纹指纹 impact_digest=%s（摘要正文**不进审计** · §四.2 第 3 件；%s）\n",
			progName, digest, impactSum.Reason)
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		inv.setErr("failed", "mkdir_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 建不了目录 %s：%v（审计已留痕：%s）\n", progName, filepath.Dir(outPath), err, auditPath)
		return exitFail
	}
	// 序138 的「先复原再报」：**动手写之前**把这一件的现盘样子登记进本趟的墙钟前像本
	// （到点 ⇒ `wallclockRestoreAll` 逐件还原；写前不在盘 ⇒ 到点删残留）。
	// 登记失败不当失败（它只是「到点时多做一件事」的那一格 —— 与 `impact_digest` 取不到同口径：照实不拦）。
	if werr := wallclockRecordPreImage(outPath); werr != nil {
		devEditNote(stderr, inv, "写面前像登记不上（%v）⇒ 本件到点时复原不了，照实记一行", werr)
	}
	if err := os.WriteFile(outPath, after, 0o644); err != nil {
		inv.setErr("failed", "write_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 写不进 %s：%v（审计已留痕：%s）\n", progName, outPath, err, auditPath)
		return exitFail
	}
	back, err := os.ReadFile(outPath)
	if err != nil || sha256Of(back) != afterSHA {
		inv.setErr("failed", "writeback_mismatch", "回读与写前算出的 sha256 不一致")
		fmt.Fprintf(stderr, "%s: **回读对拍不一致**（写的是 %s，盘上读到的不一样）⇒ 报失败、不报成功\n", progName, shortSHA(afterSHA))
		return exitFail
	}
	row["result"] = "written"
	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		// ★ 投影表 = **用户点名的那几个**（`inv.fields`）—— 与干跑档同一个口（`emitDevEditPlan` 那一处）。
		//   原写法传整张 `devEditFields` ⇒ row 里真写档没有的几格（`approver` / `rollback_*`）把任何 `--json` 在**字段面**
		//   上就顶倒（每一发都是「写完了再退 2」）。字段名的合法性**已在上面那一段判过**。
		rc := selectJSON(stdout, stderr, inv, inv.path, inv.fields, row)
		// ★ 2026-11-05：写面**统一 session 回执** —— 与 `fs write` 同一形状（`--json` 档也照打：
		//   它在 stderr、不污染 stdout 的机器面）。
		writeReceiptEmit(stderr, line.Session, line.By, fileRel, beforeMissing, beforeSHA, afterSHA, len(after))
		return rc
	}
	fmt.Fprintf(stdout, "%s	%s	%s	%s\n", fileRel, shortSHA(beforeSHA), shortSHA(afterSHA), fmt.Sprintf("%d 字节", len(after)))
	// ★ 逐行 diff（缺口 #1）：真写这一档同样给「改了哪几行」——走 **stderr**（人面），
	// stdout 那一行（逐字四格记录）**一个字节不动** ✗（脚本按位切它）。
	emitDevEditLineDiff(stderr, "", lineDiff)
	// ★ GAP-20260927-239：真写这一档也把**全 64 位 sha256** 打到 stderr 人面（stdout 四格**一个字节不动** ✗
	//   —— 脚本按位切它）；`before`/`after` 就在手（同一趟 sha256Of，不重读盘、不另算）。
	fmt.Fprintf(stderr, "%s: 前后 sha256（全 64 位）: %s → %s\n", progName, beforeSHA, afterSHA)
	fmt.Fprintf(stderr, "%s: 已改 %s（提案 %s · 审计 %s）\n", progName, outPath, proposalID, auditPath)
	// ★ GAP-20260927-410：`dev edit` 只写源码、不触发重编 ⇒ Go 件改完与 `bin/` 制品分离
	//   （新行为在进程内真跑得了、`./bin/zerg` 却还是旧的）。此处**只出声、不改退码**（零行为改动）：
	//   点名「制品可能已过期」，把「源码 ↔ 制品」对拍可读面的最小一格补上。
	if strings.HasSuffix(fileRel, ".go") {
		devEditNote(stderr, inv, "★ 制品对拍：本件是 Go 源码 —— `dev edit` 只写源码、不触发重编 ⇒ `bin/%s` 可能仍是旧制品（新行为要重编后才在 `./bin/%s` 生效）",
			progName, progName)
	}
	// ★ `GAP-20261009-01`：真写回执的退点槽也带**可用性标记**（与干跑档同一枚 `devEditReturnPointOf` ——
	//   同一个算法、不另写第二份；不可退时才在那一行缀上标记，可退时那一行逐字不变）。
	rpT := devEditReturnPointOf(root, prop, fileRel, beforeSHA, beforeMissing)
	rbMark := ""
	if rpT.Verdict() == "不可退" {
		rbMark = fmt.Sprintf(" · **不可退（档 %d：%s）**", rpT.Tier, rpT.Why)
	}
	fmt.Fprintf(stderr, "回滚路径：提案 %s 的退点 = %s（件级 `%s dev rollback` **本版未开放** · 真退法见上一条退建议）%s\n", proposalID, orDash(prop.Rollback), progName, rbMark)
	// ★ 2026-11-05：写面**统一 session 回执** —— 本命令 stderr 的最后一行（与 `fs write` 同一形状）。
	writeReceiptEmit(stderr, line.Session, line.By, fileRel, beforeMissing, beforeSHA, afterSHA, len(after))
	return exitOK
}

// editSyntaxProbe（**外部检查器支**）—— 语法自检的口径之一（扩展名 → 检查器 argv；内容一律走
// **stdin**，永不进 argv）。为什么不按「脚本里有没有 shebang」猜：判据要**机械可判** —— 只看扩展名这一件事。
var editSyntaxProbe = map[string][]string{
	".py":   {"python3", "-c", "import ast, sys; ast.parse(sys.stdin.read())"},
	".sh":   {"bash", "-n"},
	".bash": {"bash", "-n"},
}

// ★ 2026-09-24（`待拍清单终版-20260924.md` 条 9 · `序 130` · 设计 `v1.2` §5 `O-16` 邻位）：语法自检
// **扩面到 `.json` / `.yaml`**。
//
// 为什么走这一支（**进程内**）而不是再往上面那张表加行：`.json` / `.yaml` 的检查器在 Go 侧**已是现成
// 依赖**（`encoding/json` 标准库 · `gopkg.in/yaml.v3 v3.0.1` 已在 `core/go.mod` 的 `require` 块 ⇒
// **零新依赖**）；而走 argv 表就得先造一枚**子命令入口**，那是**新命令节点** ⇒ 命令树 127→128 ＋
// 矩阵随动 ＋ 契约重冻 —— 给一件小检查器换来一整轮契约动作 ✗。⇒ 照 `O-16` 代价栏那个括号里的两支，
// 取**「那张表加一支非命令串」**这一支。
//
// 返回 `nil` = 解析得动（判决「过」）；非 `nil` = `Error()` 原文照转（判决「不过」，逐字不润色）。
var editSyntaxInProc = map[string]func([]byte) error{
	".json": func(b []byte) error {
		var v any
		return json.Unmarshal(b, &v)
	},
	// ★ GAP-20260927-263（2026-09-29 本枚）：**扩面到 `.go`**（「只做语法检查」的 Go 正门）。
	// 病灶：`.go` 此前既不在本表、也不在外部检查器表（`editSyntaxProbe`）⇒ 任何 Go 件的改后内容
	// 一律落 `editSyntaxCheck` 的「不适用」⇒ 写面**零守门**（与 GAP-20260927-209「编译不过不在提交闸里」互补）。
	// 走**进程内**支与「零新依赖 / 零新命令节点」同口径：`go/parser` + `go/token` 是**标准库**（`core/go.mod` 零改动）。
	// 口径边界**照实**：纯 `parser.ParseFile` = **语法级**（读得动 / 读不动）—— **不是**类型检查
	// （逐件类型检查需要**整包上下文 + import 解析**，单件走 stdin 拿不到 ⇒ 硬做只会把好件误判「不过」= 假红）。
	// 故本门点名的能力是 **go-syntax-gate**（缺口标题逐字），不是 `go vet` 级。空 `token.FileSet` 只为定位，不落盘。
	".go": func(b []byte) error {
		_, err := parser.ParseFile(token.NewFileSet(), "src.go", b, parser.SkipObjectResolution)
		return err
	},
	".yaml": yamlParse,
	".yml":  yamlParse,
}

// yamlParse —— `.yaml` / `.yml` 的进程内检查器（`gopkg.in/yaml.v3`）。
//
// 为什么逐文档走 `Decoder` 而不是 `yaml.Unmarshal(..., &any)`：`.yaml` 顶层可以是**多文档**（`---`
// 分段）⇒ 单文档解码会**漏掉第二份起的坏语法**（判成「过」＝假绿）；逐文档解到 `io.EOF` 才与
// 「这一件能不能整件解析」同义。
func yamlParse(b []byte) error {
	dec := yaml.NewDecoder(bytes.NewReader(b))
	for {
		var n yaml.Node
		err := dec.Decode(&n)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// editSyntaxCheck —— 写入前的**语法自检**（③-b）。返回三态判决：
//
//	"过"     —— 检查器跑完且没报（`.py` 解析得动 / `.sh` 语法对 / `.json`·`.yaml` 解得出）
//	"不适用" —— 扩展名不在口径里（本仓可机检的四类之外 ⇒ 不自造检查器，也不假装检过）
//	"不过"   —— 检查器报了（why = 原文，逐字转出，不润色）
//	"不判"   —— 检查器起不来（why = 为什么）⇒ 调用方按**不给结论**处理（不写）
//
// ★ 2026-09-24（条 9 · `序 130`）：**两支口径**——先查**进程内**支（`editSyntaxInProc`：`.json` /
// `.yaml` / `.yml`）再查**外部检查器**支（`editSyntaxProbe`：`.py` / `.sh` / `.bash`）。进程内支
// **没有「不判」这一态**（不依赖任何外部解释器 ⇒ 「起不来」这件事不存在）；其余三态语义**一字未动** ✗。
//
// 内容走 stdin：`.py` 的源码里有引号/反斜杠是常态，拼进 `-c` 的字符串就是**二次转义**的坑；
// stdin 是逐字节的，内容一个字都不改。
func editSyntaxCheck(fileRel string, content []byte) (judg, why string) {
	ext := strings.ToLower(filepath.Ext(fileRel))
	if parse, ok := editSyntaxInProc[ext]; ok {
		if err := parse(content); err != nil {
			return "不过", strings.TrimSpace(err.Error())
		}
		return "过", ""
	}
	probe, ok := editSyntaxProbe[ext]
	if !ok {
		return "不适用", ""
	}
	cmd := exec.Command(probe[0], probe[1:]...)
	cmd.Stdin = bytes.NewReader(content)
	var errb bytes.Buffer
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		if _, isExit := err.(*exec.ExitError); isExit {
			msg := strings.TrimSpace(errb.String())
			if msg == "" {
				msg = err.Error()
			}
			return "不过", msg
		}
		return "不判", err.Error()
	}
	return "过", ""
}

// ── GAP-20261029-14（2026-10-29 · 本枚）：干跑档的**编译预检**（`go build -overlay` · 只报不拒）──
//
// 病灶（缺口正文逐字）：干跑只判「`old` 恰好命中 1 次」，**不判新件能不能编译** —— 给一个函数加了
// 参数（`ListSessionsArchived` 加 `offset`），干跑绿、真写绿、回读也对，但第三个调用点没跟上 ⇒
// **整包编不过**，树断到有人手工 `go build` 才发现。而对话（卵）**没有 bash 工具、永远无法自验编译**
// ⇒ 这道预检只能长在 `dev edit` 里。
//
// 口径（**只报不拒**）：把算出来的**新件全文**落到 `$TMPDIR` 下的独立目录，用 Go 官方 `-overlay`
// 把它映到目标件的**仓内路径**上，在该件所在**模块根**对**该件所在包**跑一次编译。判决只进
// `--json` 的 `check` / `check_detail` 两格（＋计划件一行），**不改真写档的放行条件、不新增旗标**。
//
// 五档闭集：
//
//	`ok`                 —— 编译过（明细给跑了什么 · 用时 · 模块根）
//	`fail`               —— 编不过（`check_detail` **逐字转出编译器原文**，首行错误在最前）
//	`skip(非 go 件)`      —— 不是 `.go` / 不在任何 Go 模块内 ⇒ **不是失败**
//	`skip(无 go 工具链)`  —— PATH 里没有 `go`、或临时件/overlay 落不下 ⇒ **不是失败**（明细说为什么）
//	`timeout`            —— 超过 90s ⇒ **fail-closed**（没跑完就是没检过，✗ 当 ok）
//
// 硬约束：① **零写入** —— 目标件一个字节不碰；临时新件、overlay JSON、编译产物全在
// `$TMPDIR/zerg-devedit-check-*` 下并 `defer os.RemoveAll`；② `-o` 指**临时目录**（✗ 不落仓内：
// `go build ./cmd/zerg` 会把可执行件写进模块根 ＝ 改工作树）；③ `go build` **不编 `_test.go`**
// （实测：测试件里写 `var x int = "s"` 时 `go build` rc=0）⇒ 测试件那一档换 `go test -c`（只编不跑）。
const (
	devEditCheckOK       = "ok"
	devEditCheckFail     = "fail"
	devEditCheckSkipGo   = "skip(非 go 件)"
	devEditCheckSkipTool = "skip(无 go 工具链)"
	devEditCheckTimeout  = "timeout"
	// devEditCheckBudget —— 编译预检的超时（90s · 超时 **fail-closed**）。
	devEditCheckBudget = 90 * time.Second
	// devEditCheckDetailMax —— `check_detail` 的字节上限（截断时**自报**未给全，✗ 不默默丢）。
	devEditCheckDetailMax = 2000
)

// devEditCheckTrim —— `check_detail` 的截断：只截正文、**切在字符边界**、截了就自报（原文字节数照实）。
func devEditCheckTrim(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= devEditCheckDetailMax {
		return s
	}
	b := []byte(s)
	cut := devEditCheckDetailMax
	for cut > 0 && cut < len(b) && b[cut]&0xC0 == 0x80 {
		cut--
	}
	return string(b[:cut]) + fmt.Sprintf(" …（**截断**：编译器原文 %d 字节，只给前 %d 字节）", len(b), cut)
}

// devEditGoModuleOf —— 目标件所在**模块根** ＋ 该包相对模块根的路径（`ok=false` ⇒ 不在任何 Go 模块里）。
// ★ 上溯找 `go.mod`（锚是稳定件，不是 `.git` —— 包目录下常有游离的嵌套 `.git`），到文件系统根为止。
func devEditGoModuleOf(dir string) (modRoot, pkgRel string, ok bool) {
	d, err := filepath.Abs(dir)
	if err != nil {
		return "", "", false
	}
	for {
		if fi, serr := os.Stat(filepath.Join(d, "go.mod")); serr == nil && !fi.IsDir() {
			rel, rerr := filepath.Rel(d, dir)
			if rerr != nil {
				return "", "", false
			}
			return d, filepath.ToSlash(rel), true
		}
		parent := filepath.Dir(d)
		if parent == d {
			return "", "", false
		}
		d = parent
	}
}

// devEditCompileCheck —— 干跑档的**编译预检**（`GAP-20261029-14` · 只读 · 只报不拒）。
// 返回 (判决, 明细)：判决属上面那五档闭集；明细是给人也够给脚本的原文（`ok` 那一档也给一行，
// 说明跑了哪条编译命令 —— 不给明细 = 读者无法区分「真编过」与「什么都没跑」）。
func devEditCompileCheck(root, fileRel string, content []byte) (string, string) {
	if !strings.HasSuffix(strings.ToLower(fileRel), ".go") {
		return devEditCheckSkipGo, "目标件不是 `.go` 件（本档只对 Go 源件做编译预检）"
	}
	absTarget := filepath.Join(root, filepath.FromSlash(fileRel))
	modRoot, pkgRel, ok := devEditGoModuleOf(filepath.Dir(absTarget))
	if !ok {
		return devEditCheckSkipGo, "目标件不在任何 Go 模块内（上溯找不到 `go.mod`）⇒ 本档不做编译预检"
	}
	goExe, lerr := exec.LookPath("go")
	if lerr != nil {
		return devEditCheckSkipTool, "PATH 里找不到 `go`（" + strings.TrimSpace(lerr.Error()) + "）⇒ 跳过编译预检（**不当失败** · 这一档只报不拒）"
	}
	tmpDir, terr := os.MkdirTemp("", "zerg-devedit-check-")
	if terr != nil {
		return devEditCheckSkipTool, "落不了临时目录（" + terr.Error() + "）⇒ 跳过编译预检（一个仓内件都没碰）"
	}
	// 收尾删除：临时新件 / overlay JSON / 编译产物都在这一棵下。
	defer func() { _ = os.RemoveAll(tmpDir) }()
	// ① 新件落到临时目录（✗ 不落仓内）—— 文件名取**目标件基名**，编译器报错的行号与件名即可对上。
	newPath := filepath.Join(tmpDir, filepath.Base(absTarget))
	if werr := os.WriteFile(newPath, content, 0o600); werr != nil {
		return devEditCheckSkipTool, "写不进临时新件（" + werr.Error() + "）⇒ 跳过编译预检"
	}
	// ② overlay JSON（Go 官方机制）：键 = 目标件的**仓内绝对路径**，值 = 临时新件。
	ovBody, merr := json.Marshal(map[string]map[string]string{"Replace": {absTarget: newPath}})
	if merr != nil {
		return devEditCheckSkipTool, "造不出 overlay JSON（" + merr.Error() + "）⇒ 跳过编译预检"
	}
	ovPath := filepath.Join(tmpDir, "overlay.json")
	if werr := os.WriteFile(ovPath, ovBody, 0o600); werr != nil {
		return devEditCheckSkipTool, "写不进 overlay JSON（" + werr.Error() + "）⇒ 跳过编译预检"
	}
	// ③ 编译该件所在包（`-o` 一律落临时目录）。
	pkgArg := "."
	if pkgRel != "" && pkgRel != "." {
		pkgArg = "./" + pkgRel
	}
	args := []string{"build", "-overlay", ovPath, "-o", filepath.Join(tmpDir, "out"), pkgArg}
	how := "go build -overlay <该件> " + pkgArg
	if strings.HasSuffix(strings.ToLower(fileRel), "_test.go") {
		// 测试件不在 `go build` 的编译面（只被 `go test` 编）⇒ 换 `go test -c`（只编不跑）。
		args = []string{"test", "-c", "-overlay", ovPath, "-o", filepath.Join(tmpDir, "x.test"), pkgArg}
		how = "go test -c -overlay <该件> " + pkgArg
	}
	ctx, cancel := context.WithTimeout(context.Background(), devEditCheckBudget)
	defer cancel()
	cmd := exec.CommandContext(ctx, goExe, args...)
	cmd.Dir = modRoot
	var combo bytes.Buffer
	cmd.Stdout, cmd.Stderr = &combo, &combo
	started := time.Now()
	runErr := cmd.Run()
	spent := time.Since(started)
	if ctx.Err() == context.DeadlineExceeded {
		return devEditCheckTimeout, fmt.Sprintf("超时 %s（%s · 模块根 %s）⇒ **不给结论**（fail-closed：没跑完就是没检过）；已收到的输出：\n%s",
			devEditCheckBudget, how, modRoot, devEditCheckTrim(combo.String()))
	}
	if runErr != nil {
		if _, isExit := runErr.(*exec.ExitError); !isExit {
			return devEditCheckSkipTool, "`go` 起不来（" + runErr.Error() + "）⇒ 跳过编译预检（**不当失败**）"
		}
		out := devEditCheckTrim(combo.String())
		if out == "" {
			out = strings.TrimSpace(runErr.Error())
		}
		// 两档「没编到这件」不算失败：`go test -c` 的「no test files」与构建约束排除（该件没进编译面）。
		if strings.Contains(out, "no test files") || strings.Contains(out, "build constraints exclude all Go files") {
			return devEditCheckOK, fmt.Sprintf("%s rc=%v —— 该件**没进这一包的编译面**（构建约束排除 / 该包无测试件）⇒ 没有可编的东西，不判失败：\n%s",
				how, runErr, out)
		}
		return devEditCheckFail, out
	}
	return devEditCheckOK, fmt.Sprintf("%s rc=0（%s · 模块根 %s · 临时件与 overlay 已删）",
		how, spent.Round(time.Millisecond), modRoot)
}

// emitDevEditPlan —— 计划件（干跑与「确认档不齐」两条路共用；零副作用）。
// blocked=true 时，最后一行点明为什么没执行（三态里 fail-closed 的那一格）。
// `A4` 起多一行**钩子判决**（`hook`）：它是**计划的一部分**（这一步的钩子是哪一档），
// 但**不是放行条件** ✗（§3.5 卡片铁律「提 ≠ 批」）。
// ★ 本枚起多一块**逐行 diff**（`lineDiff` · 缺口 #1）：人签闸要能看见「改了哪几行」——
// 只给行号与增减标记，件正文不进这一块（与 `before`/`after` 同一趟算出，见调用点）。
// ★ `GAP-20260928-133` 起，干跑档再补一块**差异正文**（`bodyDiff` · 统一差异格式，带 `-`/`+` 前缀的
// 正文条）—— 病灶：只有 hunk 行号 + `+N -M` ⇒ 改前/改后对拍只能靠 `before_sha256`/`after_sha256`
// 两枚摘要哈希，**看不到到底改了什么**。本块**只在干跑 / 计划面**打（`--json` 面与真写面一个字节不进）。
func emitDevEditPlan(stdout, stderr io.Writer, row map[string]string, prop *proposalRecord,
	beforeMissing bool, inv *invocation, blocked bool, hook impactHook,
	lineDiff devEditLineDiffBlock, bodyDiff devEditDiffBodyBlock) int {
	fmt.Fprintln(stdout, "计划件（--dry-run · 零副作用 —— 未写任何文件、未改任何状态）")
	fmt.Fprintf(stdout, "  动作     : %s dev edit（受控写 · 只改提案声明过的件）\n", progName)
	// ★ L1-T8：计划件表头补**计划号**那一格（取值口与审计行同源 `planTraceID` · 只呈现不拦）。
	fmt.Fprintf(stdout, "  计划件   : %s\n", planTraceLabel(planTraceID(inv)))
	fmt.Fprintf(stdout, "  提案     : %s（状态 %s · 声明改件 %s）\n", prop.ID, prop.State, orDashList(prop.Files))
	fmt.Fprintf(stdout, "  目标件   : %s%s\n", row["file"], ifStr(beforeMissing, "（**新建**：写前不存在）", ""))
	fmt.Fprintf(stdout, "  内容来源 : %s（mode=%s）\n", ifStr(row["mode"] == "from", "--from <件>", "--replace <件>"), row["mode"])
	fmt.Fprintf(stdout, "  前后 sha : %s → %s\n", row["before_sha256"], row["after_sha256"])
	// ★ GAP-20260927-239：**全 64 位 sha256 直出回执** —— 上面那行是 16 位短 sha（够判「变了没」），
	//   定点复核（对拍候件 / 核回滚点）要的 64 位在此一次给全，省掉「另跑一次哈希工具」。
	if f := row["before_sha256_full"]; f != "" {
		fmt.Fprintf(stdout, "  前后 sha256（全 64）: %s → %s\n", f, row["after_sha256_full"])
	}
	fmt.Fprintf(stdout, "  前后字节 : %s → %s\n", row["before_bytes"], row["after_bytes"])
	emitDevEditLineDiff(stdout, "  ", lineDiff)
	// ★ `GAP-20260928-133`：**差异正文面**（干跑档独有 —— 真写档不走本函数；`--json` 面不掺人面正文）。
	if !inv.jsonGiven {
		emitDevEditDiffBody(stdout, "  ", bodyDiff)
	}
	fmt.Fprintf(stdout, "  审计落点 : %s（一行一事件 · 追加只写 · **写不进审计就不改件**）\n", row["audit_path"])
	fmt.Fprintf(stdout, "  批准件   : %s —— %s\n", row["approval_path"], row["approval"])
	// ★ GAP-20260928-91：第三态的**人面入口**（干跑这一档不验批准链 ⇒ 要「只验不写」得再加 `--confirm`）。
	fmt.Fprintf(stdout, "  预检档   : 只验批准件、不写件 ⇒ 本命令再加 `--confirm=<本机名>`（**第三态**：批准链全跑 · 零写入 · 审计零新增行）\n")
	if g := row["approval_outside"]; g != "" {
		fmt.Fprintf(stdout, "  批准面   : %s\n", g)
	}
	// ★ GAP-20260928-105（本枚）：**批准面说明块** —— 干跑（零副作用）就是 `dev edit` 的
	//   **只读自查口**：「这一枚批准件从哪来 · 怎么续期 · scope 闭集怎么扩」此前**没有任何 CLI 面**
	//   写出来 ⇒ 换机器 / 新会话撞退 2 时使用者不知从哪起手、也无从自查。与拒执面
	//   `devEditRequireApproval` **共用同一处**（不另写第二份口径）。
	for _, ln := range devEditApprovalHowto(row["approval_path"], row["file"]) {
		fmt.Fprintf(stdout, "  %s\n", ln)
	}
	fmt.Fprintf(stdout, "  语法自检 : %s%s\n", row["syntax"], ifStr(row["syntax"] == "不过", " —— **真写会被拒**（`.py`=ast.parse / `.sh`=bash -n / `.json`·`.yaml`=Go 侧解析；先改内容）", ""))
	// ★ `GAP-20261029-14`（2026-10-29 本枚）：**编译预检**那一行 —— 与人面「语法自检」并排（都在
	//   「改完之后长什么样」这一档）。★ **只报不拒**：`fail` 时这一行明说「真写仍会放行」（判据在
	//   真写档一个字未动），人按它自己决定要不要落 —— 并把编译器原文接在后面（首行错误最前）。
	if row["check"] != "" {
		fmt.Fprintf(stdout, "  编译预检 : %s%s\n", row["check"], ifStr(row["check"] == devEditCheckFail,
			" —— **改后这一包编不过** ⇒ 落了就是一棵编不过的树（**只报不拒**：真写档不放行条件未动，但**别落**）", ""))
		if row["check_detail"] != "" {
			for _, ln := range strings.Split(row["check_detail"], "\n") {
				fmt.Fprintf(stdout, "             %s\n", ln)
			}
		}
	}
	fmt.Fprintf(stdout, "  影响面钩子: %s（类=%s · §4.3 分档 —— 判据见 stderr 的 `impact_hook` 那两行）\n", hook.Tier, hook.Class)
	// ★ GAP-20261009-01 残余：干跑人面这一行此前**不带可用性标记**（真写档那一行带）⇒ 两态不一致 ——
	//   取值与机器面**同源**（同一枚 `row` 的 `rollback_verdict/tier/why`，见上方 `rp` 那三格 · ✗ 不另算）；
	//   可退时这一行**逐字不变**（只在不可退时缀标记）。
	rbMarkPlan := ""
	if row["rollback_verdict"] == "不可退" {
		rbMarkPlan = fmt.Sprintf(" · **不可退（档 %s：%s）**", row["rollback_tier"], row["rollback_why"])
	}
	fmt.Fprintf(stdout, "  回滚路径 : %s（提案的退点件 —— **退建议见 stderr 那一块**：判据 = 回到 before_sha256；`git revert` 不算退点）%s\n", orDash(prop.Rollback), rbMarkPlan)
	if blocked {
		fmt.Fprintf(stdout, "  未执行   : D3 档确认不齐 —— 要 `--confirm=<本机名> --yes` 同时到（fail-closed：从不提问）\n")
	} else if hook.Tier == impactHookTierBlock {
		fmt.Fprintf(stdout, "  未执行   : 钩子判决「必拦」（类=%s）⇒ 干跑退 2 · **真写前置一字未动**（差口见 stderr 那一块）\n", hook.Class)
	} else if row["approval_outside"] != "" {
		fmt.Fprintf(stdout, "  未执行   : 本件**不在批准面**（批准件在盘但不含本件）⇒ 干跑退 2 · **真写前置一字未动**（先扩 scope 再落）\n")
	}
	if inv.jsonGiven {
		// ★ 2026-09-27（本枚）：投影表传 `inv.fields`（**用户点名的那几个**）而不是 `devEditFields` ——
		// 原写法把整张字段表当投影表 ⇒ ① 用户点名的字段被**忽略**；② 任何 `--json` 都因 row 缺
		// `approver` 在**字段面**就倒下（`--json proposal` 也报「未知字段 approver」· 实测 rc=0 且无包封）。
		// 口径与同族单件出口一致（`family_impact.go:294` 传 `inv.fields`）。rc **不再丢**（见下面 `return exitOK`）。
		if rc := selectJSON(stdout, stderr, inv, inv.path, inv.fields, row); rc != exitOK {
			return rc
		}
	}
	if blocked {
		fmt.Fprintf(stderr, "%s: `dev edit` 是 D3 档（改仓内件）——**缺 `--confirm=<本机名>` 或 `--yes` ⇒ 不执行**（退码 2）\n", progName)
		printNomination(stderr,
			"补确认重发：zerg dev edit <件> --content-file <新件> --confirm=<本机名> --yes",
			"先看计划（零副作用）：同一条命令加 --dry-run",
			"不确定本机名：zerg agent ls 看第一列，或 `hostname -s`",
		)
		return exitOK
	}
	fmt.Fprintln(stderr, "（--dry-run：只出计划件 · 零副作用 —— 未写任何文件）")
	return exitOK
}

// ── ⑥（`GAP-20260928-91`）预检档（第三态）：只验批准件、不写件 ──────────────────────────
//
// 触发面 = `--dry-run` ＋ `--confirm=<本机名>`（**不给 `--yes`**；同给已在入口 `dryRunYesConflict` 判 2）。
// 它跑的是**与真写同一枚**批准链（`devEditLoadApproval` = 读件 ⇒ 验签 `verifyTicketState` ⇒ 工具名 ⇒
// `approvalScopeCovers`），**不另写第二套判据**；差别只在「验完就停」：
//
//	· **不读目标件**（不取改前态、不算 after / diff / 影响面 / 退点）⇒ 内容来源（`--from` / `--replace` /
//	  `--replace-inline` / `--base`）**整档不评**（给了也不评、不给也不拒）；
//	· **零写入**（`outPath` 只用来打印，一个字节不碰）· **零审计**（不调 `appendEditAudit` ⇒
//	  `edit_audit.jsonl` **零新增行** —— 本档的核心承诺）。
//
// 退码：合格 ⇒ 0（打出验签结论 ＋ 命中工具）· 不合格 ⇒ 2 且**逐字点名**是哪一档（无件 / scope 不含本件 /
// 不算批准）· 确认值不匹配 ⇒ 2（与真写同一判据 `devEditHostAccept` —— 预检不写件，但值错了真写也过不去）。
// 不新立退码（照 §4.1 K3 那张表）：全部落在既有的 2 / 0 两档。
func devEditPrecheckMode(inv *invocation) bool {
	return inv.dryRun && inv.confirmGiven && !inv.yes
}

func devEditPrecheck(stdout, stderr io.Writer, inv *invocation, prop *proposalRecord, proposalID, fileRel string) int {
	fmt.Fprintf(stdout, "预检件（预检档 · `--dry-run --confirm=<本机名>` · **只验人签批准件** · 零写入零审计）\n")
	fmt.Fprintf(stdout, "  动作     : %s dev edit —— 第三态：完整批准链跑一遍，验完就停（不读目标件、不落审计）\n", progName)
	fmt.Fprintf(stdout, "  提案     : %s（状态 %s · 声明改件 %s）\n", prop.ID, prop.State, orDashList(prop.Files))
	fmt.Fprintf(stdout, "  目标件   : %s（本档**只验不读** —— 不取改前态、不算 diff）\n", fileRel)
	fmt.Fprintf(stdout, "  内容来源 : 本档不评（`--from` / `--replace` / `--base` 一律不适用 —— 预检只需要「提案 ＋ 件名 ＋ 批准件」）\n")

	// ① D3 确认值：与真写**同一判据**（不另写第二套）。
	if !devEditHostAccept(inv.confirm) {
		inv.setErr("usage", "confirm_mismatch", "确认值不匹配本机名")
		fmt.Fprintf(stderr, "%s: **预检档**：`--confirm` 给的是 %q，本机名是 %q ⇒ 真写这一档过不去（退码 2 · 本档仍未写任何件、未记审计）\n",
			progName, inv.confirm, planHost())
		return exitUsage
	}
	fmt.Fprintf(stdout, "  确认值   : %s（与本机名逐字相同 —— 真写那一档的 D3 值也对得上）\n", inv.confirm)

	// ② 完整批准链（同一枚 `devEditLoadApproval`）：读件 ⇒ scope 命中 ⇒ 验签 ⇒ 工具名 ⇒ scope 覆盖。
	appr := devEditLoadApproval(inv, fileRel)
	fmt.Fprintf(stdout, "  批准件   : %s\n", appr.Path)
	fmt.Fprintf(stdout, "  判决     : %s\n", appr.Judg)
	toolHit := "（件里没有工具名 —— 判不了）"
	switch {
	case appr.Tool == "":
		// 保持上面那句「判不了」（读不到不当没有）
	case appr.Tool == appr.WantTool:
		toolHit = fmt.Sprintf("对上（件批的是 %q ＝ 本命令要的 %q）", appr.Tool, appr.WantTool)
	default:
		toolHit = fmt.Sprintf("**不符**（件批的是 %q，本命令要 %q）", appr.Tool, appr.WantTool)
	}
	fmt.Fprintf(stdout, "  命中工具 : %s\n", toolHit)
	if appr.Scope != "" {
		fmt.Fprintf(stdout, "  scope    : %s（命中 = %s）\n", appr.Scope, appr.ScopeHit)
	} else {
		fmt.Fprintf(stdout, "  scope    : %s\n", appr.ScopeHit)
	}

	res := "verified"
	if !appr.OK {
		res = "refused"
	}
	row := map[string]string{
		"proposal": proposalID, "file": fileRel, "mode": "verify", "result": res,
		"approval": appr.Path, "approval_scope_hit": appr.ScopeHit, "approver": appr.Appr,
	}
	// ★ 字段面（与真写档同一枚探针口径 · `marshalObject` 缺键即 bad）：本档产不出的名字 ⇒ 验前拒，
	//   **不是**静默略去（禁「要了这一格却什么也没给」）。
	if inv.jsonGiven {
		if _, bad := marshalObject(inv.fields, row); bad != "" {
			fmt.Fprintf(stderr, "%s: 本档（预检）不产出字段 %q ⇒ **拒执**（未读目标件、未记审计 —— 这一档只产 approval / approver / approval_scope_hit 一类）\n", progName, bad)
			inv.setErr("usage", "json_field_unknown:"+bad, fmt.Sprintf("未知字段 %q", bad))
			return reportBadField(stderr, inv.path, bad)
		}
	}

	if appr.OK {
		fmt.Fprintf(stdout, "  预检结论 : **验过 · 可落** —— 批准链全过（读件 · 验签 · 工具名 · scope 覆盖本件）\n")
		fmt.Fprintf(stdout, "  下一步   : 真写要 `--confirm=<本机名> --yes`（本档**不写**：目标件与审计都一个字节未动）\n")
	} else {
		why := "**批准件不算批准** —— " + appr.Judg
		switch {
		case !appr.Present:
			why = "**无批准件** —— 真写会被拒（本档只验不写）：" + appr.Path
		case appr.ScopeHit == "no":
			why = fmt.Sprintf("**批准件 scope 不含本件** %s —— 真写会被拒（先扩 scope 重签）：%s", fileRel, appr.Judg)
		}
		inv.setErr("usage", "approval_required", "预检：批准链不过（"+appr.Judg+"）")
		fmt.Fprintf(stdout, "  预检结论 : **不合格** —— %s\n", why)
		fmt.Fprintf(stderr, "%s: **预检不过** —— %s\n", progName, why)
		fmt.Fprintf(stderr, "%s:   批准件落点：%s\n", progName, appr.Path)
		fmt.Fprintf(stderr, "%s:   下一步（**批准要人亲自在终端上敲**）：%s approve new --tool %s --scope %s --by <人名> --note <理由>\n",
			progName, progName, devEditApprovalTool, fileRel)
		fmt.Fprintf(stderr, "%s:   本档零副作用：目标件一个字节未动、审计未落（`edit_audit.jsonl` 零新增行）\n", progName)
	}

	if inv.jsonGiven {
		if rc := selectJSON(stdout, stderr, inv, inv.path, inv.fields, row); rc != exitOK {
			return rc
		}
	}
	fmt.Fprintf(stderr, "%s: （预检档：只验批准件 · 零写入 · 未落审计 —— `edit_audit.jsonl` 零新增行；要真写就 `--confirm=%s --yes`）\n",
		progName, planHost())
	if !appr.OK {
		return exitUsage
	}
	return exitOK
}

// ---- ③-a 人签批准件（与 `approve` 族同一套验签 · 不另立第二套）----

// devEditApproval —— 一枚批准件的**判定结果**（人面一句话 + 机器面两个字段）。
type devEditApproval struct {
	Path string
	OK   bool
	Judg string // 判决（拒因逐字给出 —— 错误文案要给下一步 · K14）
	Appr string // 批准人（验过时才有）
	// ★ GAP-20260927-441（2026-10-04 本枚）：**批准件在不在盘** —— 「无件」与「件在盘但不算批准」
	//   是两档：前者是「先看后签」正路（干跑仍放行）；后者是**批准面外**（干跑要拦 —— 见 cmdDevEdit）。
	Present bool
	// ★ GAP-20260927-339（2026-10-04 本枚）：`approval_scope_hit` 这一格的取值 —— 批准件的
	//   `scope` **覆不覆盖**本次要改的件（与 `dev edit` 真写闸那一枚 `approvalScopeCovers`
	//   **同源**，不另算一套判据）。三态（`--json` 里直读 · 脚本据此切「该不该先扩 scope」）：
	//     `yes` ⇒ 覆盖（真写这一格没问题）· `no` ⇒ 不覆盖（真写会被拒 —— 要先重签扩 scope）·
	//     `（… 判不了）` ⇒ 件读不到 / 读不动（**判不了 ≠ 没覆盖** · 本仓铁律：读不到不当没有）。
	//   病灶（缺口逐字）：干跑档此前只有一句人话判决（`approval`），脚本切不出「范围命中没有」——
	//   只能人读 `approval` 那句散文里有没有「范围」两字。
	ScopeHit string
	// ★ GAP-20260928-91（2026-10-19 本枚）：**命中工具**与 scope 原文 —— 预检档要把「这一枚件到底批的是
	//   哪个工具、scope 原文是什么」直出来（缺口要的「打印验签结论与命中工具」）。三格都取自**同一趟**
	//   读件（`devEditLoadApproval` 里 unmarshal 后立刻填）⇒ 不另开第二条读件 / 验签链 ✗；
	//   `omitempty` 之外无副作用：既有判定（`OK` / `Judg` / `ScopeHit`）逐字不动。
	Tool     string // 件里签的工具名（件读得动才有值）
	Scope    string // 件里签的 scope 原文（同上）
	WantTool string // 本命令要的工具名（`--approval-tool` 可覆盖 · 缺省 `dev_edit`）
}

// devEditApprovalTool —— 本命令向人要的那枚批准件的工具名（件名 = `<状态目录>/approvals/<工具名>.json`）。
const devEditApprovalTool = "dev_edit"

// devEditLoadApproval —— **只读**判定：读批准件 ⇒ 验签 ⇒ 核对工具名与范围。
// fail-closed 的四格（都对「不算批准」这一侧收）：件不在 / 件读不动 / 签名验不过（含**手写件**）/
// 工具名或范围不符。**读不到不许当通过**（与 `approve show` 的判决同源）。
func devEditLoadApproval(inv *invocation, fileRel string) devEditApproval {
	wantTool := strings.TrimSpace(inv.flagVal("--approval-tool"))
	if wantTool == "" {
		wantTool = devEditApprovalTool
	}
	path := strings.TrimSpace(inv.flagVal("--approval"))
	if path == "" {
		path = filepath.Join(approveDir(), wantTool+".json")
	}
	a := devEditApproval{Path: path, ScopeHit: "（无件 —— 判不了）", WantTool: wantTool}
	b, err := os.ReadFile(path)
	if err != nil {
		a.Judg = "无件（真写要一枚人签批准件）"
		return a
	}
	a.Present = true // 件读得动 = 「在盘」；判不算批准是另一档（GAP-20260927-441）
	var tk approvalTicketFile
	if err := json.Unmarshal(b, &tk); err != nil {
		a.Judg = "件读不动（不算批准）：" + err.Error()
		a.ScopeHit = "（件读不动 —— 判不了）"
		return a
	}
	// ★ GAP-20260928-91：命中工具 / scope 原文 —— 同一趟读件的产物（判不了就不填，不编）。
	a.Tool, a.Scope = tk.Tool, tk.Scope
	// ★ GAP-20260927-339：范围命中这一格在**验签之前**就能算（它只看 scope 与件名，与签名无关）；
	//   件读得动 ⇒ 算出来（yes/no）；读不动 ⇒ 保持「判不了」。与真写闸同源（同一枚 `approvalScopeCovers`）。
	if approvalScopeCovers(tk.Scope, fileRel) {
		a.ScopeHit = "yes"
	} else {
		a.ScopeHit = "no"
	}
	if st := verifyTicketState(tk); st != "验过" {
		a.Judg = st // 「无签名（不算批准）」= 手写件那一格，逐字转出，不润色
		return a
	}
	if tk.Tool != wantTool {
		a.Judg = fmt.Sprintf("件批的是 %q，不是 %q（不算批准）", tk.Tool, wantTool)
		return a
	}
	if !approvalScopeCovers(tk.Scope, fileRel) {
		a.Judg = fmt.Sprintf("件批的范围 %q 不含本次改的件 %s（不算批准）", tk.Scope, fileRel)
		return a
	}
	a.OK, a.Appr = true, tk.Approver
	a.Judg = fmt.Sprintf("验过（%s · %s · key_id=%s）", tk.Approver, tk.ApprovedAt, tk.KeyID)
	return a
}

// approvalScopeCovers —— 批准件的 `scope` 覆盖不覆盖这一件：`*`（全部）· 逐字同路径 ·
// 以 `/` 结尾的目录前缀（如 `core/cmd/zerg/`）。分隔符认 逗号/分号/空白 —— 逗号分隔的清单逐条比。
// 口径**只认这三种**：不做模糊匹配（模糊范围 = 等于没范围）。
func approvalScopeCovers(scope, fileRel string) bool {
	for _, s := range strings.FieldsFunc(scope, func(r rune) bool {
		return r == ',' || r == ';' || r == '；' || r == ' ' || r == '\t'
	}) {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if s == "*" || s == fileRel {
			return true
		}
		if strings.HasSuffix(s, "/") && strings.HasPrefix(fileRel, s) {
			return true
		}
	}
	return false
}

// devEditApprovalHowto —— 「这一枚批准件从哪来 · 怎么续期 · scope 闭集怎么扩 · 怎么自查」的
// **只读说明块**（GAP-20260928-105）。病灶（缺口逐字）：真写前置是一枚人签批准件
// （`<状态目录>/approvals/dev_edit.json`），却**没有任何 CLI 面**说明它从哪来、怎么续期、
// scope 闭集怎么扩 ⇒ 换机器 / 新会话必撞退 2，使用者**无从自查**。
// 本块把四步给全，并由 ① 干跑计划面（`--dry-run` · 零副作用）与 ② 真写拒执面**共用同一处**
// （不另写第二份口径）—— 干跑就是本命令的**只读自查口**；路径 / 件名由调用方传现读值。
func devEditApprovalHowto(path, fileRel string) []string {
	return []string{
		"批准面·从哪来 : " + progName + " approve new --tool " + devEditApprovalTool +
			" --by <人名> --note <理由> --scope <范围>   （**人签**：要人在终端上敲口令；非交互会话一律拒）",
		"批准面·续期/扩scope : " + progName + " approve new **同名不覆盖** —— 先 `cp -p` 备份旧件、`mv` 到仓外让位，" +
			"再签一枚新 `scope` = 旧 scope **∪ 本次要加的件**（必须是**超集** · 只增不减）；换 scope 只能重签（`approve` 族无 revoke/覆盖）",
		"批准面·scope闭集 : 只认三档 —— `*`（全部）· 逐字同路径 · 以 `/` 结尾的**目录前缀**（例 `core/cmd/zerg/`）；" +
			"本次改件 " + fileRel + " 必须落在其内，否则真写退 2",
		"批准面·自查 : " + progName + " approve show " + devEditApprovalTool + "（全貌+验签判决 · 只读）· " +
			progName + " approve ls（列全部）· 本命令 `--dry-run`（计划面直出本件的批准判决 · 零副作用）· 落点 " + path,
	}
}

// devEditRequireApproval —— 真写的那道闸：不齐 ⇒ 退 2（并把「下一步」给人 —— 怎么签那枚件）。
func devEditRequireApproval(inv *invocation, a devEditApproval, fileRel string, stderr io.Writer) int {
	if a.OK {
		fmt.Fprintf(stderr, "%s: 批准件 %s ⇒ %s\n", progName, a.Path, a.Judg)
		return exitOK
	}
	inv.setErr("usage", "approval_required", "真写要一枚人签批准件（无件/手写件/范围不含 ⇒ 拒）")
	fmt.Fprintf(stderr, "%s: **真写要一枚人签批准件** —— 与 `approve` 族同一套验签（§17.3 铁律④③ · §九 M18 C4②）\n", progName)
	fmt.Fprintf(stderr, "  批准件落点：%s\n", a.Path)
	fmt.Fprintf(stderr, "  判决      ：%s\n", a.Judg)
	fmt.Fprintf(stderr, "  下一步（**批准要人亲自在终端上敲**，模型够不着）：%s approve new --tool %s --scope %s --by <人名> --note <理由>\n",
		progName, devEditApprovalTool, fileRel)
	// ★ GAP-20260928-105（本枚）：把**批准面说明块**也给全（从哪来 / 续期换 scope / scope 闭集 /
	//   自查）—— 与干跑计划面**同一处**（`devEditApprovalHowto` · 不另写第二份）。
	for _, ln := range devEditApprovalHowto(a.Path, fileRel) {
		fmt.Fprintf(stderr, "  %s\n", ln)
	}
	return exitUsage
}

// applyReplacements —— 逐格精确替换（每一格的 `old` 必须**恰好命中一次**；否则拒执 —— 不猜、不模糊）。
func applyReplacements(before []byte, replacePath string) ([]byte, error) {
	// 空 label ⇒ 判词与改前**逐字相同**（`dev edit --replace` 一位不动）。
	return applyReplacementsLabel(before, replacePath, "")
}

// applyReplacementsLabel —— 同 `applyReplacements`（**同一把尺** · ✗ 不另造第二套替换判据）；只多一档
// **判词**：`label` 非空（= 调用方知道目标件的显示路径）时，`old` 命中 **>1 次**的那一格**逐条列出**
// 每一处命中位置（`<件>:<行>` ＋ 行首 40 字），让人一眼选改哪一处 —— 缺口 D28：只说「命中 N 次」，
// 调用方既不知道改哪一处、也不知道上下文该加长到哪 ⇒ 只能猜着重试、连烧预算。
func applyReplacementsLabel(before []byte, replacePath, label string) ([]byte, error) {
	return applyReplacementsAt(before, replacePath, label, nil)
}

// applyReplacementsAt —— 同 `applyReplacementsLabel`，多一档**定点行**（`--at <件:行>` · 可重复 ·
// 按补丁格顺序一一对应）：
//
//	给了 `--at` 的那一格 ⇒ **只改那一行**：行号必须在界内、该行内容必须与 `old` 相符（且在这一行里
//	  `old` 恰 1 次）；越界 / 不符 ⇒ 拒执并**逐格点名**（✗ 猜着改、✗ 就近改一行）。
//	没给 `--at` 的格 ⇒ 与 `applyReplacementsLabel` **一位不动**（`old` 在整件里必须恰好命中 1 次）。
//
// ★ 为什么要有它：两处**逐字相同**的行，`old` 无论加多长都还是两处都中 ⇒ 「加长上下文」这条
//
//	唯一正解在命令面**无解**，调用方只能先 `code find` 自己确认，再眼睁睁看着拒执。
func applyReplacementsAt(before []byte, replacePath, label string, at []string) ([]byte, error) {
	body, err := os.ReadFile(replacePath)
	if err != nil {
		return nil, fmt.Errorf("读不了替换件 %s：%v", replacePath, err)
	}
	return applyReplacementsBody(before, body, "替换件 "+replacePath, label, at)
}

// applyReplacementsInline —— 同 `applyReplacementsAt`（**同一把尺**），补丁体来自 `--replace` 的**内联值**
// （值以 `[` 开头 ⇒ 直接当 JSON 数组，✗ 不要求先落一枚补丁件到盘上）。
//
// 病灶（对话实测 · chat_20261107_194211）：模型已经把补丁内容算对了，却要先把它写成一件——
// 而补丁件必须落在允许根内，`/tmp` 不在根内 ⇒「造件」与「用件」互为前提，连烧 7 次 `fs write` 零写入。
// 判据一位不动：内联只是**补丁体的来源**换了一处，解析后仍走 `applyReplacementsBody` 的同一条循环。
func applyReplacementsInline(before, body []byte, label string, at []string) ([]byte, error) {
	return applyReplacementsBody(before, body, "内联补丁（`--replace` 的值，以 `[` 开头 ⇒ 直接当 JSON 数组）", label, at)
}

// applyReplacementsBody —— 补丁**体**已在手的替换本体（文件档 / 内联档共用的唯一实现）。
//
// `what` 只进判词（文件档 = `替换件 <路径>`；内联档 = `内联补丁（…）`），判据与错误分支一条不另立。
func applyReplacementsBody(before, body []byte, what, label string, at []string) ([]byte, error) {
	var pairs []replacePair
	if err := json.Unmarshal(body, &pairs); err != nil {
		return nil, fmt.Errorf("%s 不是 `[{\"old\":…,\"new\":…}]`（或锚点形态 `[{\"anchor\":…,\"insert\":…}]`）形态：%v", what, err)
	}
	if len(pairs) == 0 {
		return nil, fmt.Errorf("%s 是空数组 —— 空替换 = 什么也不改 ⇒ 拒执（不给结论）", what)
	}
	// ★ GAP-20260927-386：锚点插入 = `old`/`new` 的**糖** —— 先原样展开成 `old`/`new`，
	//   再走下面**同一条**「恰好命中 1 次」循环（✗ 不新造第二把尺、✗ 不另立 head 语义）。
	for i := range pairs {
		p := &pairs[i]
		if p.Anchor == "" {
			continue
		}
		if p.Old != "" {
			return nil, fmt.Errorf("第 %d 格同时给了 `old` 与 `anchor` ⇒ 拒执（只许给一种：`anchor` 是 `old`/`new` 的糖）", i+1)
		}
		if p.Insert == "" {
			return nil, fmt.Errorf("第 %d 格给了 `anchor` 却没给 `insert`（要插入的文本）⇒ 拒执", i+1)
		}
		switch p.Pos {
		case "", "after":
			p.Old, p.New = p.Anchor, p.Anchor+p.Insert
		case "before":
			p.Old, p.New = p.Anchor, p.Insert+p.Anchor
		default:
			return nil, fmt.Errorf("第 %d 格的 `pos` = %q 不认（只收 `after` / `before`，缺省 after）⇒ 拒执", i+1, p.Pos)
		}
	}
	// ★ `--at` 是**按格顺序**的清单：数量对不上就判不了「哪一格点哪一行」⇒ 拒执（✗ 猜配对）。
	if len(at) > 0 && len(at) != len(pairs) {
		return nil, fmt.Errorf("`--at` 给了 %d 个、补丁有 %d 格 ⇒ 拒执（`--at` 按补丁格顺序**一一对应**，数量必须相等 —— ✗ 猜哪一格）", len(at), len(pairs))
	}
	// ★ 给了 `--at` 的那一档：行号一律按**本次改前**的件算。补丁格逐格在**同一份行切片**上改
	//   （✗ 每格重切一次 —— 否则前一格 `new` 里带换行就会把后一格的 `--at 12` 挪到别处）。
	if len(at) > 0 {
		lines := strings.Split(string(before), "\n")
		for i, p := range pairs {
			if p.Old == "" {
				return nil, fmt.Errorf("第 %d 格的 `old` 是空的 ⇒ 拒执（空模式会命中任意位置 —— 那是模糊替换）", i+1)
			}
			if aerr := replaceAtLine(&lines, at[i], p.Old, p.New, i+1, label); aerr != nil {
				return nil, aerr
			}
		}
		return []byte(strings.Join(lines, "\n")), nil
	}
	cur := string(before)
	for i, p := range pairs {
		if p.Old == "" {
			return nil, fmt.Errorf("第 %d 格的 `old` 是空的 ⇒ 拒执（空模式会命中任意位置 —— 那是模糊替换）", i+1)
		}
		n := strings.Count(cur, p.Old)
		if n != 1 {
			// ★ GAP-20261009-10 ②：命中 0 次时**消歧** —— 若这一格的 `new` **已在件里**（改前文本已不在盘上、
			//   改后文本已在盘上）⇒ 多半是**本改动已落盘**（手改 / 直写批），此时 `old` 已被吃掉、`--replace`
			//   **回放不了**；替掉原句误导性的「改成更长的上下文」（它默认 old 只是太短，对 0 次不成立）。
			//   给替补路线：把**真前态**还原回盘、再用 `--from <改后整件>` 补走正门 ⇒ 审计留真 before→after。
			if n == 0 && p.New != "" && strings.Contains(string(before), p.New) {
				return nil, fmt.Errorf("第 %d 格的 `old` 在件里命中 0 次、而它的 `new` **已在件里**："+
					"本改动多半**已落盘**（改前文本已不在盘上）⇒ `--replace` **回放不了**（old 已被吃掉）—— "+
					"替补路线：把**真前态**（`git show HEAD:<件>` / 仓外前态快照）还原回盘，再用 `--from <改后整件>` 补走正门"+
					"（✗ 别直接拿现盘整件喂 `--from` ⇒ 那是 before==after 空动作，真前态指纹会永久丢失）", i+1)
			}
			msg := fmt.Sprintf("第 %d 格的 `old` 在件里命中 %d 次（要**恰好 1 次**）⇒ 拒执："+
				"改成更长的上下文，别用会命中多处的模式", i+1, n)
			// ★ T26：多处命中时把「命中哪几行」逐格报到判词首行，并给出**可执行的下一手**
			//   （`--at <件>:<行>`）—— 只说「命中 N 次」时，两处逐字相同的行连加长上下文都无解。
			if n > 1 && label != "" {
				nos := replaceHitLineNos(cur, p.Old)
				ss := make([]string, len(nos))
				for j, v := range nos {
					ss[j] = strconv.Itoa(v)
				}
				msg = fmt.Sprintf("第 %d 格的 `old` 在件里命中 %d 处（要**恰好 1 次**），行号：%s（用 `--at <件>:<行>` 定点）⇒ 拒执",
					i+1, n, strings.Join(ss, ","))
			}
			if n > 1 && label != "" {
				msg += "\n命中位置（逐处 · `<件>:<行>` ＋ 行首 40 字）：\n" +
					strings.Join(replaceHitLines(cur, p.Old, label), "\n") +
					"\n改哪一处 ⇒ `--at <件>:<行号>`（可重复 · 按补丁格顺序一一对应）；" +
					"或把 `old` 加长到**只包住那一处**（写到与相邻命中不同为止）"
			}
			return nil, errors.New(msg)
		}
		cur = strings.Replace(cur, p.Old, p.New, 1)
	}
	return []byte(cur), nil
}

// replaceHitLines —— 一格 `old` 在文本里的**每一处**命中，逐条给 `<label>:<行>  <行首 40 字>`
// （D28：多命中时要「能选改哪一处」，只报次数选不了）。
//
// 计数口径与 `applyReplacementsLabel` 里的 `strings.Count` **同一把尺**：不重叠、从左到右扫；
// 命中起点落在哪一行就报哪一行（跨行的 `old` 报它起始那一行）。
func replaceHitLines(text, old, label string) []string {
	lines := strings.Split(text, "\n")
	starts := make([]int, len(lines))
	off := 0
	for i, ln := range lines {
		starts[i] = off
		off += len(ln) + 1
	}
	var out []string
	for from := 0; from+len(old) <= len(text) && old != ""; {
		k := strings.Index(text[from:], old)
		if k < 0 {
			break
		}
		pos := from + k
		li := 0
		for j := 1; j < len(starts) && starts[j] <= pos; j++ {
			li = j
		}
		out = append(out, fmt.Sprintf("  %s:%d  %s", label, li+1, replaceLineHead(lines[li])))
		from = pos + len(old)
	}
	return out
}

// replaceHitLineNos —— 一格 `old` 在文本里每一处命中的**行号**（1 起 · 与 `replaceHitLines`
// 同一把尺：不重叠、从左到右扫 · 跨行 `old` 报起始行）。
func replaceHitLineNos(text, old string) []int {
	if old == "" {
		return nil
	}
	var out []int
	for from := 0; from+len(old) <= len(text); {
		k := strings.Index(text[from:], old)
		if k < 0 {
			break
		}
		pos := from + k
		out = append(out, 1+strings.Count(text[:pos], "\n"))
		from = pos + len(old)
	}
	return out
}

// replaceAtLine —— `--at <件:行>` 那一档的**一格**：只改指定那一行。
//
// 三道判据都在**动字节之前**（✗ 猜着改）：
//
//	① 形态：`<件>:<行>`，行号是 1 起的正整数；
//	② 件：给的件名必须就是本次改的件（全路径 / 仓根相对 / 纯件名三种写法都认）；
//	③ 行：行号在界内 · 该行内容**含** `old` 且**恰 1 次**（0 次 = 内容不符 ⇒ 拒执）。
func replaceAtLine(lines *[]string, spec, old, new string, cell int, label string) error {
	file, lineNo, perr := replaceAtParse(spec)
	if perr != nil {
		return fmt.Errorf("第 %d 格的 `--at %s` %v ⇒ 拒执（形态 = `<件>:<行>`，行号从 1 起）", cell, spec, perr)
	}
	if file != "" && label != "" && !replaceAtSameFile(file, label) {
		return fmt.Errorf("第 %d 格的 `--at %s` 点的是 **%s**，不是本次改的件 %s ⇒ 拒执（✗ 换件改）", cell, spec, file, label)
	}
	// 行数按「逻辑行」算：件尾换行切出来的那一个空元素**不算一行**（14 行的件就该报 14）。
	total := len(*lines)
	if total > 1 && (*lines)[total-1] == "" {
		total--
	}
	if lineNo < 1 || lineNo > total {
		return fmt.Errorf("第 %d 格的 `--at %s` **行号越界**：%s 只有 %d 行 ⇒ 拒执（✗ 猜着改）", cell, spec, label, total)
	}
	ln := (*lines)[lineNo-1]
	switch c := strings.Count(ln, old); {
	case c == 0:
		return fmt.Errorf("第 %d 格的 `--at %s` 该行内容与 `old` **不符** ⇒ 拒执（✗ 猜着改）\n  第 %d 行现文：%s\n  本格 `old`：%s",
			cell, spec, lineNo, replaceLineHead(ln), replaceLineHead(old))
	case c > 1:
		return fmt.Errorf("第 %d 格的 `--at %s` 那一**行**里 `old` 命中 %d 次（要**恰好 1 次**）⇒ 拒执（把 `old` 收到这一行里唯一）", cell, spec, c)
	}
	(*lines)[lineNo-1] = strings.Replace(ln, old, new, 1)
	return nil
}

// replaceAtParse —— 拆 `--at <件:行>`（按**最后一个** `:` 分 —— 件名里允许有 `:`）。
func replaceAtParse(spec string) (string, int, error) {
	s := strings.TrimSpace(spec)
	k := strings.LastIndex(s, ":")
	if k < 0 {
		return "", 0, fmt.Errorf("缺 `:<行>`")
	}
	file := strings.TrimSpace(s[:k])
	rawNo := strings.TrimSpace(s[k+1:])
	n, err := strconv.Atoi(rawNo)
	if err != nil || n < 1 {
		return "", 0, fmt.Errorf("行号 %q 不是正整数", rawNo)
	}
	return file, n, nil
}

// replaceAtSameFile —— `--at` 里的件名是不是本次改的件：全路径逐字 / 绝对化后逐字 /
// 纯件名按 basename。只收这三种（不做模糊匹配 —— 模糊的件名 = 等于没点名）。
func replaceAtSameFile(at, label string) bool {
	if filepath.Clean(at) == filepath.Clean(label) {
		return true
	}
	if a, e1 := filepath.Abs(at); e1 == nil {
		if l, e2 := filepath.Abs(label); e2 == nil && a == l {
			return true
		}
	}
	if !strings.ContainsAny(at, "/\\") && filepath.Base(label) == at {
		return true
	}
	return false
}

// replaceLineHead —— 行首 40 字（去掉行首缩进空白 · 超长加省略号：这一列只为人眼选位置，不做判据）。
func replaceLineHead(ln string) string {
	s := strings.TrimLeft(ln, " \t")
	if r := []rune(s); len(r) > 40 {
		return string(r[:40]) + "…"
	}
	return s
}

// ── GAP-20261009-10 修法①（本枚）：`dev edit --base <件路径|HEAD|sha>` 的基线解析 ─────────────

// devEditResolveBase —— 解析 `--base` 的取值 ⇒ (基线内容, 错误)。
//
//	`HEAD`           ⇒ git 显示 `<root>` 里 `HEAD:<fileRel>`（该件的已提交版 = 最常用的真前态）；
//	`[0-9a-f]{7,40}` ⇒ git 显示 `<root>` 里 `<sha>:<fileRel>`（某提交版）；
//	其它             ⇒ 当**件路径**读（绝对路径或相对 cwd 的仓外前态快照整件）。
//
// ★ 解析不到 / git 起不来 / git 报错 ⇒ 返回错误（调用方退码 2 · **不猜基线**）。
func devEditResolveBase(spec, root, fileRel string) ([]byte, error) {
	if spec == "HEAD" || devEditLooksLikeSHA(spec) {
		rel := filepath.ToSlash(fileRel)
		cmd := exec.Command("git", "-C", root, "show", spec+":"+rel)
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		if err := cmd.Run(); err != nil {
			msg := strings.TrimSpace(errb.String())
			if msg == "" {
				msg = err.Error()
			}
			return nil, fmt.Errorf("`--base %s`：git show %s:%s 取不到（%s）—— 仓里有没有这个版本的 %s？", spec, spec, rel, msg, fileRel)
		}
		return out.Bytes(), nil
	}
	b, err := os.ReadFile(spec)
	if err != nil {
		return nil, fmt.Errorf("`--base %s` 当件路径**读不了**：%v", spec, err)
	}
	return b, nil
}

// devEditLooksLikeSHA —— 取值是否形如 git 对象名（7..40 位小写 hex）。纯函数 · 可单测。
func devEditLooksLikeSHA(s string) bool {
	if len(s) < 7 || len(s) > 40 {
		return false
	}
	for _, r := range s {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return false
		}
	}
	return true
}

// proposalAuditMismatch —— ★ GAP-20260928-79：作用域闸读的提案目录（proposalDir）与审计落点
// （editAuditPath）取自**两条互相独立**的变量链（ZERG_PROPOSAL_DIR vs ZERG_STATE_DIR /
// ZERG_EDIT_AUDIT）—— 之间原无一致性判据 ⇒ 只覆写 ZERG_PROPOSAL_DIR 就能用沙箱提案授权写
// 真仓内件，而审计行落进真审计、携带的是指不回那份授权物的沙箱提案号。
//
// 本函数只判「两个落点解析出来的**根**是否同源」：
//
//	同源（默认态）⇒ 返回 ""（**零输出、零行为改动** —— 同源态 stdout/stderr/退码与改前逐字节相同）
//	不同源 ⇒ 返回一行点名两个目录的话（调用方打 stderr）
//
// 触发后的行为由调用方按档决定：**干跑档只出声**（本函数自己不出声、不拒写）· **真写档拒执**
// （判据见 `proposalAuditRefuse` —— 窄口径：只在用户显式设了 `ZERG_PROPOSAL_DIR` 时才进拒写档；GAP-20260928-79）。
func proposalAuditMismatch() string {
	ap := editAuditPath()
	if ap == "" {
		return ""
	}
	pd := proposalDir()
	if pd == "" {
		return ""
	}
	proot := filepath.Dir(pd)
	aroot := filepath.Dir(filepath.Dir(ap))
	if proot == aroot {
		return ""
	}
	return fmt.Sprintf("提案落点 %s 与审计落点 %s 不同源（各自的根 %s / %s）—— 作用域闸读的授权物不在审计落点同一根下：审计行里的提案号可能回指不到当趟真用的那份件（GAP-20260928-79）",
		pd, ap, proot, aroot)
}

// proposalAuditRefuse —— ★ GAP-20260928-79 拒写档的触发判据（**窄口径** · Mr2109 拍）：
// **只在用户显式设了 `ZERG_PROPOSAL_DIR`**（`os.Getenv` 非空）**且**两个落点不同源时才拒写；
// 未显式给（默认态 / 合法分根部署）⇒ 一律 false（零行为改动）· `--dry-run`（含确认档不齐的计划档）
// ⇒ 一律 false（保持现有「只出声」）。
func proposalAuditRefuse(inv *invocation) bool {
	if os.Getenv("ZERG_PROPOSAL_DIR") == "" {
		return false
	}
	if inv.dryRun || !(inv.confirmGiven && inv.yes) {
		return false
	}
	return proposalAuditMismatch() != ""
}

// editAuditPath —— 审计落点：`ZERG_EDIT_AUDIT` > `<ZERG_STATE_DIR>/edit_audit.jsonl` > `~/.zerg/state/edit_audit.jsonl`。
func editAuditPath() string {
	if d := strings.TrimSpace(os.Getenv("ZERG_EDIT_AUDIT")); d != "" {
		return d
	}
	if d := strings.TrimSpace(os.Getenv("ZERG_STATE_DIR")); d != "" {
		return filepath.Join(d, "edit_audit.jsonl")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".zerg", "state", "edit_audit.jsonl")
}

// appendEditAudit —— 追加一行（O_APPEND · 一行一事件）。**失败即拒**（调用方据此不改件）。
func appendEditAudit(path string, line editAuditLine) error {
	if path == "" {
		return fmt.Errorf("审计落点解析不出来（HOME / ZERG_STATE_DIR 都取不到）")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	body, err := json.Marshal(line)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(append(body, '\n')); err != nil {
		return err
	}
	return f.Sync()
}

// sha256Of / shortSHA —— 现算 sha256（审计与对拍都读它，不缓存、不估计）。
func sha256Of(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func shortSHA(s string) string {
	if len(s) <= 16 {
		return s
	}
	return s[:16]
}

// orDashList / ifStr —— 两枚只在报面上用的小工具（空清单 ⇒ `（未声明）`）。
func orDashList(v []string) string {
	if len(v) == 0 {
		return "（未声明）"
	}
	return strings.Join(v, " · ")
}

func ifStr(cond bool, yes, no string) string {
	if cond {
		return yes
	}
	return no
}

// ---- 逐行 diff（缺口 #1：写面人签闸此前只看得到两枚短 sha + 字节数）----
//
// 口径（每条都硬）：
//
//	① **只给行号与增减标记**（`@@ -a,b +c,d @@` + `+N -M` 行数）—— **件正文一个字节都不进回执**
//	   （正文进 = 泄露面 + 巨量输出，两条都犯 ✗）。逐行级可见 = 人拿 hunk 头 + 行号就能落到具体行。
//	② **与 sha256 同一趟算**（`before` / `after` 就在手）—— 不重读盘、不另算一遍（禁二次算 ✗）。
//	③ 算法 = **线性空间 LCS**（Hirschberg：前向 / 反向两排 DP 取中点切分 ⇒ 内存 O(列数)），
//	   所以增减行数与 hunk 边界是**精确**的。件大到超预算（`devEditDiffCellBudget` 格）⇒ 退**粗档**，
//	   并**照实标注「粗档」**（不说成精确 · 禁假装算过 ✗）。
type devEditLineDiffBlock struct {
	Added   int      // 逐行新增行数（粗档 = 中段整段，见 Coarse）
	Removed int      // 逐行删除行数（同上）
	Hunks   []string // `@@ -a,b +c,d @@`（只行号 · 正文永不进）
	Coarse  bool     // 粗档（行×行 超预算 ⇒ 只给首尾裁剪后的中段范围）
	More    int      // 因 `devEditDiffMaxHunks` 截掉、没列出的处数
	Same    bool     // 逐字节相同 ⇒ 真写是空动作
}

const (
	// devEditDiffContext —— hunk 头两侧留几行上下文（**只用于合并相邻改动** · 不输出正文）。
	devEditDiffContext = 3
	// devEditDiffCellBudget —— LCS 预算（老行数 × 新行数 的格数）：超了退粗档。
	devEditDiffCellBudget = 4000000
	// devEditDiffMaxHunks —— 回执最多列几处（多了只给处数与总数 —— 回执不灌巨量输出）。
	devEditDiffMaxHunks = 12
)

// devEditDiffOp —— 一条对齐操作（`=` 两侧同 / `-` 只在老 / `+` 只在新）。
type devEditDiffOp struct {
	Kind byte
	Old  int // 老侧 0 基行号（`+` 时 = 插在这儿的老侧位置）
	New  int // 新侧 0 基行号（`-` 时 = 删掉后新侧的对位）
}

// devEditDiffAlign —— **一趟对齐**（切行 + 预算判定 + Hirschberg 对齐 ops）：行号面与差异正文面
// **共用这一趟** ⇒ 没有第二处算（两块的 `@@` 逐字同源）。
type devEditDiffAlign struct {
	Old, New []string // 两侧行
	Ops      []devEditDiffOp
	Same     bool // 逐字节相同
	Coarse   bool // 老行×新行 超预算 ⇒ 逐行对齐没有精确值（只有首尾裁剪后的中段范围）
}

// devEditAlignOf —— 切行 + 预算判定 + 对齐（**纯函数 · 不碰盘 · 不吐正文**）。
func devEditAlignOf(before, after []byte) devEditDiffAlign {
	a := devEditDiffAlign{}
	if string(before) == string(after) {
		a.Same = true
		return a
	}
	a.Old = devEditSplitLines(before)
	a.New = devEditSplitLines(after)
	if len(a.Old)*len(a.New) > devEditDiffCellBudget {
		a.Coarse = true
		return a
	}
	a.Ops = devEditDiffOps(a.Old, a.New)
	return a
}

// devEditLineDiffOf —— 人面那一块**逐行 diff（行号面）**（`GAP-20260928-133` 起吃对齐结果）。
func devEditLineDiffOf(a devEditDiffAlign) devEditLineDiffBlock {
	d := devEditLineDiffBlock{}
	if a.Same {
		d.Same = true
		return d
	}
	if a.Coarse {
		// 粗档：首尾裁剪 + 中段整段替换（**照实标注** —— 这不是精确逐行计数）。
		p := 0
		for p < len(a.Old) && p < len(a.New) && a.Old[p] == a.New[p] {
			p++
		}
		s := 0
		for s < len(a.Old)-p && s < len(a.New)-p &&
			a.Old[len(a.Old)-1-s] == a.New[len(a.New)-1-s] {
			s++
		}
		d.Coarse = true
		d.Removed = len(a.Old) - p - s
		d.Added = len(a.New) - p - s
		if d.Removed > 0 || d.Added > 0 {
			d.Hunks = append(d.Hunks, devEditHunkHeader(p, d.Removed, p, d.Added))
		}
		return d
	}
	added, removed, hunks := devEditHunksOf(a.Ops)
	d.Added, d.Removed = added, removed
	if len(hunks) > devEditDiffMaxHunks {
		d.More = len(hunks) - devEditDiffMaxHunks
		hunks = hunks[:devEditDiffMaxHunks]
	}
	d.Hunks = hunks
	return d
}

// emitDevEditLineDiff —— 打人面那一块（indent = 缩进；只给行号与标记 ✗ 正文）。
func emitDevEditLineDiff(w io.Writer, indent string, d devEditLineDiffBlock) {
	switch {
	case d.Same:
		fmt.Fprintf(w, "%s逐行 diff : **逐行无差**（件逐字节相同 ⇒ 真写是空动作，没有一行要复核）\n", indent)
		return
	case d.Coarse:
		fmt.Fprintf(w, "%s逐行 diff : **粗档**（老行×新行 超预算 %d 格 ⇒ 只给首尾裁剪后的**中段范围**，逐行计数不给精确值）：老 -%d 行 / 新 +%d 行\n",
			indent, devEditDiffCellBudget, d.Removed, d.Added)
	case d.Added == 0 && d.Removed == 0:
		fmt.Fprintf(w, "%s逐行 diff : **逐行无差**（行内容逐行相同 —— 差在字节面，例如末行换行 / 行尾空白）⇒ 复核落到 sha256 对拍\n", indent)
		return
	default:
		fmt.Fprintf(w, "%s逐行 diff : +%d -%d 行 · %d 处（只给行号与增减标记 —— **件正文不进回执** ✗）\n",
			indent, d.Added, d.Removed, len(d.Hunks)+d.More)
	}
	for _, h := range d.Hunks {
		fmt.Fprintf(w, "%s  %s\n", indent, h)
	}
	if d.More > 0 {
		fmt.Fprintf(w, "%s  …还有 %d 处未列（本块上限 %d 处 —— 要逐行细看请在本机 `git diff`；本块只给行号）\n",
			indent, d.More, devEditDiffMaxHunks)
	}
}

// ---- ★ 差异**正文面**（`GAP-20260928-133`）-----------------------------------------------------
//
// 病灶（缺口正文逐字）：「dev edit 的 `--dry-run` 逐行 diff 只给 hunk 行号与 `±N`，不给正文 ⇒
// 改前/改后对拍只能靠 `before_sha256` 与 `after_sha256`，**看不到到底改了什么**」。
//
// 本块口径（每条都硬）：
//
//	① **只在干跑 / 计划面**打（`emitDevEditPlan` 那一处）—— **真写档一个字节不进** ✗（真写面是
//	   stdout 的 `<件>\t<短sha>…` 四格 + stderr 的行号面，脚本按位切它 ⇒ 正文面进真写面 = 行为面改动）。
//	② 与行号面**同一趟对齐**（`devEditAlignOf`）· hunk 边界**只此一处**（`devEditHunkRanges`）
//	   ⇒ 正文面的 `@@` 与行号面的 `@@` 逐字同源，不可能各划各的。
//	③ **统一差异格式**：前缀 ` `（上下文）/ `-`（老行）/ `+`（新行）＋**行正文**；行号已在上一块给过，
//	   本块不重复 ⇒ 拿到 `-旧行` / `+新行` 就能**逐字对拍**，不必再回盘翻件。
//	④ **预算封顶**（`devEditDiffBodyBudget` 字节）：超了**照实截断并说明条数**（不说成完整 ✗）。
//	⑤ 粗档（老行×新行 超预算）**不给正文** —— 那一档逐行对齐本来就没有精确值，给正文等于编。
type devEditDiffBodyBlock struct {
	Lines  []string // `@@` 头 + 前缀正文条
	More   int      // 因预算截掉、没列出的条数
	Coarse bool     // 粗档 ⇒ 不给正文
	Same   bool     // 逐字节相同 ⇒ 没有正文可给
}

// devEditDiffBodyBudget —— 正文面字节预算（回执不灌巨量输出 · 同族既有口径）。
const devEditDiffBodyBudget = 20000

// devEditDiffBodyOf —— 差异正文（**纯函数 · 不碰盘** · 吃同一趟对齐结果）。
func devEditDiffBodyOf(a devEditDiffAlign) devEditDiffBodyBlock {
	b := devEditDiffBodyBlock{}
	if a.Same {
		b.Same = true
		return b
	}
	if a.Coarse {
		b.Coarse = true
		return b
	}
	total, over := 0, false
	for _, r := range devEditHunkRanges(a.Ops) {
		s, e := r[0], r[1]
		oldCount, newCount := 0, 0
		for k := s; k <= e; k++ {
			if a.Ops[k].Kind != '+' {
				oldCount++
			}
			if a.Ops[k].Kind != '-' {
				newCount++
			}
		}
		block := []string{devEditHunkHeader(a.Ops[s].Old+1, oldCount, a.Ops[s].New+1, newCount)}
		for k := s; k <= e; k++ {
			switch a.Ops[k].Kind {
			case '=':
				block = append(block, " "+a.Old[a.Ops[k].Old])
			case '-':
				block = append(block, "-"+a.Old[a.Ops[k].Old])
			default:
				block = append(block, "+"+a.New[a.Ops[k].New])
			}
		}
		for _, ln := range block {
			if over || total+len(ln)+1 > devEditDiffBodyBudget {
				over = true
				b.More++
				continue
			}
			b.Lines = append(b.Lines, ln)
			total += len(ln) + 1
		}
	}
	return b
}

// devEditDiffBodyTruncFlag —— 差异正文面的**未给全**档（机器面一格 · **纯函数** · 与人面同源）。
// 取值三态（`true` 起头那一档自带**未列条数** —— 禁默默丢 ✗）：逐字节相同 / 未截断 ⇒ `false`；
// 粗档 ⇒ `不适用（…）`（那一档本来就没有精确正文可给，**不是「没有差异」**）；真截断 ⇒
// `true（未列 N 条 · 正文面预算 B 字节）`。
func devEditDiffBodyTruncFlag(b devEditDiffBodyBlock) string {
	switch {
	case b.Same:
		return "false"
	case b.Coarse:
		return fmt.Sprintf("不适用（粗档：老行×新行超预算 %d 格 ⇒ 逐行对齐无精确值 ⇒ 正文一格不给 · 未列条数未算（不是 0））",
			devEditDiffCellBudget)
	case b.More > 0:
		return fmt.Sprintf("true（未列 %d 条 · 正文面预算 %d 字节 —— 只给前面这些，不说成完整）",
			b.More, devEditDiffBodyBudget)
	}
	return "false"
}

// emitDevEditDiffBody —— 打差异正文那一块（**只由 `emitDevEditPlan` 调** —— 干跑 / 计划面独有）。
func emitDevEditDiffBody(w io.Writer, indent string, b devEditDiffBodyBlock) {
	switch {
	case b.Same:
		fmt.Fprintf(w, "%s差异正文 : **逐行无差**（件逐字节相同 ⇒ 没有正文可给 —— 复核落到 sha256 对拍）\n", indent)
		return
	case b.Coarse:
		fmt.Fprintf(w, "%s差异正文 : **粗档不给正文**（老行×新行 超预算 %d 格 ⇒ 这一档逐行对齐没有精确值，给正文等于编）—— 要正文请在本机对这两版跑 `diff -u`\n",
			indent, devEditDiffCellBudget)
		return
	}
	fmt.Fprintf(w, "%s差异正文 : 统一差异格式（` `=上下文 / `-`=改前 / `+`=改后 · 行号见上一块 · 可逐字对拍）\n", indent)
	for _, ln := range b.Lines {
		fmt.Fprintf(w, "%s  %s\n", indent, ln)
	}
	if b.More > 0 {
		fmt.Fprintf(w, "%s  …还有 %d 条未列（正文面预算 %d 字节 —— 本块只给前面这些，不说成完整 ✗）\n",
			indent, b.More, devEditDiffBodyBudget)
	}
}

// devEditHunkHeader —— hunk 头（只行号与计数）。纯插入 / 纯删除那一侧按统一 diff 惯例写 0 基起点。
func devEditHunkHeader(oldStart, oldCount, newStart, newCount int) string {
	if oldCount == 0 {
		oldStart--
	}
	if newCount == 0 {
		newStart--
	}
	return fmt.Sprintf("@@ -%d,%d +%d,%d @@", oldStart, oldCount, newStart, newCount)
}

// devEditSplitLines —— 按 `\n` 切行（**末尾换行不算一行** —— 与「行数」的人面直觉对齐）。
func devEditSplitLines(b []byte) []string {
	if len(b) == 0 {
		return nil
	}
	lines := strings.Split(string(b), "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// devEditDiffOps —— 对齐摊平：Hirschberg 递归出来的 ops 顺序即行序，这里补上两侧行号。
func devEditDiffOps(a, b []string) []devEditDiffOp {
	var raw []devEditDiffOp
	devEditLCSOps(a, b, &raw)
	ops := make([]devEditDiffOp, 0, len(raw))
	oi, ni := 0, 0
	for _, op := range raw {
		switch op.Kind {
		case '=':
			ops = append(ops, devEditDiffOp{'=', oi, ni})
			oi++
			ni++
		case '-':
			ops = append(ops, devEditDiffOp{'-', oi, ni})
			oi++
		default:
			ops = append(ops, devEditDiffOp{'+', oi, ni})
			ni++
		}
	}
	return ops
}

// devEditLCSOps —— Hirschberg（线性空间 LCS）递归：把 a↔b 的对齐按行序摊平成 ops。
func devEditLCSOps(a, b []string, out *[]devEditDiffOp) {
	switch {
	case len(a) == 0:
		for j := range b {
			*out = append(*out, devEditDiffOp{'+', 0, j})
		}
	case len(b) == 0:
		for i := range a {
			*out = append(*out, devEditDiffOp{'-', i, 0})
		}
	case len(a) == 1:
		k := -1
		for j := range b {
			if b[j] == a[0] {
				k = j
				break
			}
		}
		if k < 0 {
			*out = append(*out, devEditDiffOp{'-', 0, 0})
			for j := range b {
				*out = append(*out, devEditDiffOp{'+', 0, j})
			}
			return
		}
		for j := 0; j < k; j++ {
			*out = append(*out, devEditDiffOp{'+', 0, j})
		}
		*out = append(*out, devEditDiffOp{'=', 0, k})
		for j := k + 1; j < len(b); j++ {
			*out = append(*out, devEditDiffOp{'+', 0, j})
		}
	default:
		mid := len(a) / 2
		f := devEditLCSRow(a[:mid], b)
		r := devEditLCSRow(devEditReversed(a[mid:]), devEditReversed(b))
		best, k := -1, 0
		for j := 0; j <= len(b); j++ {
			if v := f[j] + r[len(b)-j]; v > best {
				best, k = v, j
			}
		}
		devEditLCSOps(a[:mid], b[:k], out)
		devEditLCSOps(a[mid:], b[k:], out)
	}
}

// devEditLCSRow —— 一排 LCS 长度（内存 O(len(b))）：返回「a vs b 各前缀」的结尾那一排。
func devEditLCSRow(a, b []string) []int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for i := range a {
		for j := range b {
			switch {
			case a[i] == b[j]:
				cur[j+1] = prev[j] + 1
			case prev[j+1] >= cur[j]:
				cur[j+1] = prev[j+1]
			default:
				cur[j+1] = cur[j]
			}
		}
		prev, cur = cur, prev
		for j := range cur {
			cur[j] = 0
		}
	}
	return prev
}

func devEditReversed(s []string) []string {
	out := make([]string, len(s))
	for i := range s {
		out[i] = s[len(s)-1-i]
	}
	return out
}

// devEditHunkRanges —— ops ⇒ 每处 hunk 的 op 下标闭区间 `[s,e]`：**hunk 边界只此一处定义**
// （行号面 `devEditHunksOf` 与正文面 `devEditDiffBodyOf` 都读它 ⇒ 两块不可能各划各的）。
// 划界口径：老侧间隔 ≤ 2×上下文的改动合一处 · 两侧各留 `devEditDiffContext` 行上下文。
func devEditHunkRanges(ops []devEditDiffOp) [][2]int {
	var changed []int
	for i, op := range ops {
		if op.Kind == '+' || op.Kind == '-' {
			changed = append(changed, i)
		}
	}
	var out [][2]int
	for i := 0; i < len(changed); {
		j := i
		for j+1 < len(changed) && devEditGapWithin(ops, changed[j], changed[j+1]) {
			j++
		}
		s, e := changed[i], changed[j]
		for n := 0; n < devEditDiffContext && s > 0 && ops[s-1].Kind == '='; n++ {
			s--
		}
		for n := 0; n < devEditDiffContext && e+1 < len(ops) && ops[e+1].Kind == '='; n++ {
			e++
		}
		out = append(out, [2]int{s, e})
		i = j + 1
	}
	return out
}

// devEditHunksOf —— ops ⇒ (增行数, 删行数, hunk 头)：边界**读上面那一处**（`devEditHunkRanges` · 只此一处定义）。
func devEditHunksOf(ops []devEditDiffOp) (added, removed int, hunks []string) {
	for _, op := range ops {
		switch op.Kind {
		case '+':
			added++
		case '-':
			removed++
		}
	}
	for _, r := range devEditHunkRanges(ops) {
		s, e := r[0], r[1]
		oldCount, newCount := 0, 0
		for k := s; k <= e; k++ {
			if ops[k].Kind != '+' {
				oldCount++
			}
			if ops[k].Kind != '-' {
				newCount++
			}
		}
		hunks = append(hunks, devEditHunkHeader(ops[s].Old+1, oldCount, ops[s].New+1, newCount))
	}
	return added, removed, hunks
}

// devEditGapWithin —— 两条改动之间只隔着 ≤ 2×上下文的**未改行** ⇒ 算同一处（否则拆两处）。
func devEditGapWithin(ops []devEditDiffOp, i, j int) bool {
	same := 0
	for k := i + 1; k < j; k++ {
		if ops[k].Kind == '=' {
			same++
		}
	}
	return j-i-1 == same && same <= 2*devEditDiffContext
}

// ---- ★ 退建议（本件口径 · `GAP-20260927-216` · 2026-09-27 本枚）--------------------------------
//
// 病灶（**上游实测坐实**，不是「不推荐」）：干跑那张卡片的「能退吗」档 2（`family_impact_card.go`
// `impactReversibilityDecide`）给的退法是 `git revert <末笔碰本件的提交> -- <件>`。三条错：
//
//	① **跑不通**：`git revert` **不吃 pathspec** ⇒ `git revert <sha> -- <件>` 实测
//	   `fatal: bad revision '<件>'`（rc=128）；
//	② **取不到改前态**：就算去掉后半截，revert 回到的是**提交记录里**那一版；而「改前工作树」
//	   含**未提交**改动 ⇒ 那一版**不在任何提交里**（`HEAD:<件>` ≠ 改前工作树）⇒ 照它跑完 sha ≠ 改前 sha；
//	③ **锚错了对象**：`git log -1 -- <件>` 只是「末笔碰过本件」，**不保证它是本件的基线** ——
//	   那笔提交可能与本次改动无关（实测那笔提交还顺手改了别的件）。
//
// 真的退点**就在手边**：干跑回执里已经有 `before_sha256`（改前件内容的指纹），提案侧有
// `--rollback <仓外退点件>`。⇒ 退建议改锚这两样，判据只有一条机械可判的：
//
//	**写回之后，件的 sha256 要 == `before_sha256`**（不等 ⇒ 没回到改前态）。
//
// ★ 无退点可用的两格**明说不可退**（新件 = 写前不在盘 ⇒ 无改前内容；退点件 sha 对不上 ⇒ 取不回改前态），
// **禁编一条看起来能的建议** —— 编出来比空着更坏：空着会被读成「没提到」，编了会被照着跑。
//
// 只读：本块读退点件算一遍 sha256 就完事（**一个字节不写**，干跑仍零副作用）。
type devEditReturnPoint struct {
	Tier int    // 1 退点件即改前那一版 · 2 退点件不是改前那一版 · 3 新件（无改前态）· 4 提案没给退点
	Cmd  string // 可执行的那一行（Tier 1 是 `cp -p <退点件> <件>`、Tier 3 是 `rm <件>`）
	// Why = **不可退的原因片段**（Tier 1 为空；2/3/4 逐字给）。★ 它是**唯一**一份原因文本：
	// 人面那一行把它原样嵌进句子、机器面 `rollback_why` 直接取它 ⇒ 不存在第二份措辞。
	Why string
}

// Verdict —— 「能不能退」的两态（机器面 `rollback_verdict` 的**唯一**取法：档 1 ⇒ 可退，其余 ⇒ 不可退）。
// 为什么不写成一个常量对：`rollback_verdict` 与 `rollback_tier` 必须由**同一个** `Tier` 派生
// （两个面各自判一次 = 迟早自相矛盾 ✗）。
func (r devEditReturnPoint) Verdict() string {
	if r.Tier == 1 {
		return "可退"
	}
	return "不可退"
}

// devEditRollbackCmdCell —— `rollback_cmd` 这一格（`GAP-20261009-01`）：**有可执行退法就给命令**，没有
// （档 2/4：退点读不到 / 不是同一版 / 没给退点）就**带可用性标记**、不留空 —— 空串会被机读方读成
// 「没提到 = 大概没事」，而这一格要明说「不可退 · 退点不可得」（取值与退建议 stderr 那一块同源：同一个 `rp`）。
// ★ 字段名不改（仍 `rollback_cmd`）· 档 1/3 的命令一字不动 ✗（`cp -p …` / `rm …`）。
func devEditRollbackCmdCell(r devEditReturnPoint) string {
	if c := strings.TrimSpace(r.Cmd); c != "" {
		return c
	}
	return "（不可退 —— " + r.Why + "）"
}

// devEditReturnPointOf 现算退点档（**只读**：读退点件 + 算 sha256 → 与改前指纹对拍）。
func devEditReturnPointOf(root string, prop *proposalRecord, fileRel, beforeSHA string, beforeMissing bool) devEditReturnPoint {
	if beforeMissing {
		// 写前不在盘 ⇒ 没有「改前内容」可退回；要回到「写前态」只有删件这一条。
		return devEditReturnPoint{Tier: 3, Cmd: fmt.Sprintf("rm %s", fileRel), Why: "该件写前**不在盘**（新件 · 无改前内容）"}
	}
	rb := strings.TrimSpace(prop.Rollback)
	if rb == "" {
		return devEditReturnPoint{Tier: 4, Why: "没给 `--rollback` 退点件"}
	}
	// ★ GAP-20261005-70（本单）：**提案级退点清单**在场 ⇒ 按件（`fileRel`）挑该件的退点，再照单值路核
	//   `before_sha256`（清单= `{件仓内相对路径: 该件前态件路径}` · 提案仍只占一个 `rollback_ref` 槽）。
	//   清单不在场 ⇒ 逐字走下面那条原单值路（单值形态语义一字不改 · 既有调用不受影响 —— ✗ 不放宽/不换口径）。
	if m, ok := rollbackManifestOf(rb); ok {
		pre, found := m[fileRel]
		if !found {
			return devEditReturnPoint{Tier: 4, Why: fmt.Sprintf("提案退点清单（%d 件）里没有本件 %q ⇒ 本件无退点可用", len(m), fileRel)}
		}
		rb = pre
	}
	p := rb
	if !filepath.IsAbs(p) {
		p = filepath.Join(root, filepath.FromSlash(p))
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return devEditReturnPoint{Tier: 2, Why: "退点件读不到：" + err.Error()}
	}
	if got := sha256Of(b); got != beforeSHA {
		return devEditReturnPoint{Tier: 2, Why: fmt.Sprintf("退点件现读 sha256 = %s ≠ 改前态 sha256 = %s（**不是同一版** ⇒ 照它写回取不到改前态）", got, beforeSHA)}
	}
	return devEditReturnPoint{Tier: 1, Cmd: fmt.Sprintf("cp -p %s %s", rb, fileRel)}
}

// ── ★ 退点前置（本单 · 任务单 退-1·拍-6）：写盘**之前**把整件落进退点归档 · 失败 ⇒ 拒写 ------------
//
// 病灶（本单 · 缺口逐字）：`dev edit` 的退点档（`devEditReturnPoint` 四档）只产出「退点件在不在盘 ·
// sha 对不对」的**记录**，**没有**在写盘之前**亲手**把改前整件落进退点归档 ⇒ 回退的正门缺前半截：
// 写盘一旦落定，改前那一版（常含未提交改动）就只活在提案 `--rollback` 指的那份件里 ——
// 那份件谁落、落没落、落得下来吗，写盘**不闻不问**（退点落不下也照写 ⇒ 退不回头）。
//
// 本前置（**件全复用 · 零新机制** —— 不动四档语义、不新旗标、不新命令、不碰 `dev rollback`）：
//
//	① **落退点**：写盘**之前**把改前整件（审计面的 `before` · 常态下逐字节等于盘上改前件）落
//	   `<状态目录>/退点归档-<YYYYMMDD>/<件名>`；
//	② **可执行退点档**：同目录再落一枚 `<件名>.恢复.sh` —— 里面是**能直接跑**的恢复命令
//	   （`cp -p <退点件> <原路径>`；写前不在盘 ⇒ `rm <原路径>`）＋**断言**（恢复后 `sha256` 要 == 写前
//	   指纹；不等 ⇒ 非 0 退出）。空前态那一档断言 = 恢复后该件**不存在**。
//	③ **fail-closed**：①或②任一步落不下（目录建不出 / 件写不进 / 落下的版本 sha 对不上）⇒ **拒写** ——
//	   目标件一字节不动、审计也不落（「退点没落下 ⇒ 拒写」）。
func devEditArchiveDir() string {
	return filepath.Join(stateDirOf(), "退点归档-"+time.Now().Format("20060102"))
}

// devEditSafeName —— 把仓内相对路径压成一枚安全的退点档件名（分隔符 ⇒ `__`，不留子目录）。
func devEditSafeName(fileRel string) string {
	return strings.ReplaceAll(filepath.ToSlash(fileRel), "/", "__")
}

// devEditSHQuote —— 把一枚路径包成 POSIX shell 单引号字面量（恢复档里的路径要能原样跑）。
func devEditSHQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// devEditLandReturnPoint —— ★ 退点前置（本单）：写盘**之前**落退点；失败 ⇒ 返回非 nil（调用方据此拒写）。
// 返回 (退点件路径, 恢复档路径, err)。空前态 ⇒ 退点件为空串（无改前内容可落），恢复档给 `rm` 那条。
func devEditLandReturnPoint(outPath, fileRel string, before []byte, beforeSHA string, beforeMissing bool) (string, string, error) {
	dir := devEditArchiveDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", fmt.Errorf("退点归档目录建不出来（%s）：%w", dir, err)
	}
	base := devEditSafeName(fileRel)
	archivePath := filepath.Join(dir, base)
	restorePath := filepath.Join(dir, base+".恢复.sh")

	// ① 落退点件（写前在盘 ⇒ 落改前整件；写前不在盘 ⇒ 无改前内容可落，只落恢复档）。
	//   ★ 落的是**审计面的 `before` 整件**（sha256 == 写前指纹 `before_sha256`）：常态下它逐字节
	//     等于盘上改前件（`before` 就取自盘上件）；`--base` 基线回放那一档 `before` 取**基线内容**
	//     而盘上已是回放后的结果 ⇒ 只能照 `before` 落 —— 照盘上件落会把结果当成改前态（落错版本）。
	if !beforeMissing {
		mode := os.FileMode(0o644)
		if fi, serr := os.Stat(outPath); serr == nil {
			mode = fi.Mode().Perm()
		}
		if werr := os.WriteFile(archivePath, before, mode); werr != nil {
			return "", "", fmt.Errorf("退点件落不下（%s）：%w", archivePath, werr)
		}
		// 回读自校：刚落下的退点件 sha256 要 == 写前指纹（写坏 / 写残 ⇒ 落错版本 ⇒ 拒写）。
		got, rerr := os.ReadFile(archivePath)
		if rerr != nil {
			return "", "", fmt.Errorf("退点件刚落又读不回（%s）：%w", archivePath, rerr)
		}
		if g := sha256Of(got); g != beforeSHA {
			return "", "", fmt.Errorf("落下的退点件 sha256 = %s ≠ 写前指纹 %s（落错版本 ⇒ 拒写）", shortSHA(g), shortSHA(beforeSHA))
		}
	}

	// ② 可执行退点档：能直接跑的恢复命令 ＋ 断言（`sha256 == before_sha256`；不等 ⇒ 非 0 退出）。
	var sb strings.Builder
	sb.WriteString("#!/bin/sh\n")
	sb.WriteString("# 可执行退点档 —— 由 `zerg dev edit` 写盘前落（退点前置 · 任务单 退-1·拍-6）。\n")
	sb.WriteString("# 用法：sh " + devEditSHQuote(restorePath) + "\n")
	sb.WriteString("# 恢复命令把退点件整件写回原路径，并断言写回后的 sha256 == 写前指纹。\n")
	sb.WriteString("set -e\n")
	if beforeMissing {
		sb.WriteString("# 写前不在盘（新件）⇒ 回到写前态 = 删掉该件。\n")
		sb.WriteString("rm -f " + devEditSHQuote(outPath) + "\n")
		sb.WriteString("if [ -e " + devEditSHQuote(outPath) + " ]; then\n")
		sb.WriteString("  echo \"退点恢复断言失败：" + outPath + " 仍在盘（写前不在盘 ⇒ 恢复后应不存在）\" >&2\n")
		sb.WriteString("  exit 1\n")
		sb.WriteString("fi\n")
		sb.WriteString("echo \"退点恢复 OK：" + outPath + " 已不存在（回到写前态）\"\n")
	} else {
		sb.WriteString("cp -p " + devEditSHQuote(archivePath) + " " + devEditSHQuote(outPath) + "\n")
		sb.WriteString("got=$(shasum -a 256 " + devEditSHQuote(outPath) + " | awk '{print $1}')\n")
		sb.WriteString("if [ \"$got\" != " + devEditSHQuote(beforeSHA) + " ]; then\n")
		sb.WriteString("  echo \"退点恢复断言失败：sha256=$got ≠ 写前指纹 " + beforeSHA + "\" >&2\n")
		sb.WriteString("  exit 1\n")
		sb.WriteString("fi\n")
		sb.WriteString("echo \"退点恢复 OK：" + outPath + " sha256=" + beforeSHA + "\"\n")
	}
	// ★ 退-3（本单 · 退点档补栏）：**需复位的派生面 ＋ 正门命令 ＋ 次序**（★ 只列出 · 本档**不代跑**下列正门）。
	//   理据：本档复位的是**源件**；与它同批的**派生面**是源件的**确定性函数** ⇒ 复位源件**不会**顺带改它们 ⇒ 须**另跑**下列正门。
	//   ★ 次序铁律：与「切」**同向**（✗ 非逆序）—— 拓扑序恒「**源件 → 制品 → 派生**」；先复位派生在方向上是错的
	//     （生成器读的是**未复位**的源 ⇒ 产出仍是「切后」文本）。
	//   ★ 本清单**硬编**（本仓**无**「需复位派生面」的登记面 —— `affected-map.json` 是「件→步/面 声明表」而非复位命令表）
	//     ⇒ ★ **须与本仓派生面同步**。门步锚：`precommit-gates.sh:2688`（gen-cli-reference · 阻断）/ `:2690`（help-snapshot）/ `:3645`（affected-map · 门84 · 阻断）。
	sb.WriteString("# ★ 需复位的派生面 ＋ 正门命令 ＋ 次序（源件 → 制品 → 派生）—— ★ 只列出 · 本档不代跑下列正门。\n")
	sb.WriteString("echo \"★ 需复位的派生面（本件是源件 · 上面的恢复只复位它 · 下列派生面须按此次序另跑 · 本档只列出不代跑）：\"\n")
	sb.WriteString("echo \"  次序铁律：源件 → 制品 → 派生（派生面是源件的确定性函数 ⇒ 先复位源件 · 再重编 · 后重导派生）。\"\n")
	sb.WriteString("echo \"  ① 制品       bin/zerg                                 ⇒ zerg build all --only cli\"\n")
	sb.WriteString("echo \"  ② 命令页 zh  docs/zh/参考-命令行.md                   ⇒ zerg gate check gen-cli-reference --emit\"\n")
	sb.WriteString("echo \"  ③ 命令页 en  docs/en/参考-命令行.md                   ⇒ 同上（--emit 同刷 zh/en）\"\n")
	sb.WriteString("echo \"  ③b 公开页 zh  publish/docs/CLI.zh-CN.md          ⇒ zerg gate check gen-cli-reference --emit（无参即四件同刷：正式面 zh/en ＋ 公开面 CLI.zh-CN/en）\"\n")
	sb.WriteString("echo \"  ③c 公开页 en  publish/docs/CLI.en.md             ⇒ 同上\"\n")
	sb.WriteString("echo \"  ④ 帮助快照   zerg help export --dry-run --out <目录>  ⇒ zerg gate check check-help-snapshot --runtime-artifact <目录>\"\n")
	sb.WriteString("echo \"  ⑤ 契约矩阵   core/cmd/zerg/testdata/cli-matrix.json   ⇒ zerg gate check check-cli-contract --emit-matrix\"\n")
	sb.WriteString("echo \"  ⑥ 契约基线   scripts/gates/cli-contract-baseline.json ⇒ 随 ⑤ 同批重冻\"\n")
	sb.WriteString("echo \"  ⑦ 新命令基线 scripts/gates/newcmd-paths-baseline.json ⇒ 随 ⑤ 同批重冻\"\n")
	sb.WriteString("echo \"  ⑧ 判据注册表 scripts/gates/judge-registry.json        ⇒ zerg gate check check-judge-registry --emit\"\n")
	sb.WriteString("echo \"  ⑨ 受影响面表 scripts/gates/affected-map.json          ⇒ zerg gate check check-affected-map --emit\"\n")
	sb.WriteString("echo \"  ★ 收口门：gen-cli-reference（步:2688 · 阻断） · help-snapshot（步:2690） · affected-map（门84 · 步:3645 · 阻断）\"\n")
	if err := os.WriteFile(restorePath, []byte(sb.String()), 0o755); err != nil {
		return "", "", fmt.Errorf("可执行退点档落不下（%s）：%w", restorePath, err)
	}
	if beforeMissing {
		return "", restorePath, nil
	}
	return archivePath, restorePath, nil
}

// emitDevEditRollbackAdvice —— 干跑档的**退建议**（stderr 一块 · 人读 + 逐条理由）。
// 位置：紧跟影响面摘要与钩子判决之后 —— 卡片给的是「波纹」判决，本块给的是「退得回来吗」。
// ★ 2026-09-27（本枚）：`r` 由**调用方算好传进来**（干跑档那一处 `devEditReturnPointOf`）——
// 人面这一段与机器面 `rollback_*` 四格读的是**同一格**（禁二次算 ✗ · 禁两套措辞 ✗）。
func emitDevEditRollbackAdvice(w io.Writer, prop *proposalRecord, fileRel, beforeSHA string, beforeBytes int, r devEditReturnPoint) {
	fmt.Fprintf(w, "%s: ★ 退建议（本件口径 · `GAP-20260927-216`）—— 回到改前态锚 **`before_sha256` + 提案退点件**，不锚 git 提交\n", progName)
	switch r.Tier {
	case 1:
		fmt.Fprintf(w, "  改前态指纹：before_sha256 = %s（%d 字节）—— **回到没回到，让这一个数说话**\n", beforeSHA, beforeBytes)
		fmt.Fprintf(w, "  可执行那一行：%s\n", r.Cmd)
		fmt.Fprintf(w, "  判据      ：`shasum -a 256 %s` 的输出要**逐字等于**上面那个 sha256（不等 ⇒ 没回到改前态）\n", fileRel)
		fmt.Fprintf(w, "  退点件核验：%s（现读 sha256 == 改前态 ⇒ **同一版**）\n", orDash(prop.Rollback))
	case 3:
		fmt.Fprintf(w, "  退建议    ：**不可退** —— %s：`before_sha256` = %s 是**空内容**的指纹，它只说「没有」，**没有一版可以退回**。\n", r.Why, shortSHA(beforeSHA))
		fmt.Fprintf(w, "  写前态      ：不存在 ⇒ 要「回到写前」只有一条：删掉该件 —— `%s`（本命令不会自动执行）\n", r.Cmd)
		fmt.Fprintf(w, "  ★ 禁编：这一格**不存在**「revert 一笔提交回到改前」这回事（写前根本没有这一件、也没有基线）\n")
	case 4:
		fmt.Fprintf(w, "  退建议    ：**不可退（今天没有退点可用）** —— 提案 %s %s，而改前那一版（sha256 = %s · %d 字节）**不在任何提交里**就取不回来 ⇒ **明说不可退**，不编一条看起来能的建议。\n", prop.ID, r.Why, beforeSHA, beforeBytes)
		fmt.Fprintf(w, "  下一步    ：要么**动手写之前**把改前那一版留成退点件（sha256 要对得上 %s）再重跑本命令，要么这一趟别写（`--dry-run` 不改件）\n", shortSHA(beforeSHA))
	default:
		fmt.Fprintf(w, "  退建议    ：**不可退（今天的退点件取不到改前态）** —— 提案 `--rollback` 指 %s：%s ⇒ 照它写回得到的是**另一版**，不是改前态。\n", orDash(prop.Rollback), r.Why)
		fmt.Fprintf(w, "  改前态指纹：before_sha256 = %s（%d 字节）—— 退点件要**逐字节**是这一版才叫退得回来\n", beforeSHA, beforeBytes)
		fmt.Fprintf(w, "  ★ 禁编：不许拿一个 sha 对不上的退点件冒充退点（`cp -p` 跑完 `shasum -a 256` ≠ 上面那个 sha ⇒ 没回到改前态）\n")
	}
	fmt.Fprintf(w, "  ✗ 不用 `git revert <末笔碰本件的提交>`（卡片那一条为什么不算退点）：\n")
	fmt.Fprintf(w, "      · ① 跑不通：`git revert` **不吃 pathspec** —— 卡片的 `git revert <sha> -- %s` 实测 `fatal: bad revision '%s'`（rc=128）\n", fileRel, fileRel)
	fmt.Fprintf(w, "      · ② 取不到改前态：revert 回到的是**提交记录里**那一版，而**改前工作树含未提交改动** ⇒ 那一版不在任何提交里（`HEAD:本件` ≠ 改前工作树）⇒ 跑完 sha ≠ 改前 sha %s\n", shortSHA(beforeSHA))
	fmt.Fprintf(w, "      · ③ 锚错对象：`git log -1 -- <件>` 只是「**末笔碰过本件**」，不保证它是本件的基线（那笔提交可能与本次改动无关）\n")
}

// ── 本机名两种写法（2026-09-28 补） ────────────────────────────────────────────────
// 同族其它 `--confirm` 面取本机名一律 `planHost()`（`family_impact.go:134` / `family_build.go:273` /
// `family_publish_run.go:139` / `family_core_restart.go:525` —— 逐字 `inv.confirm != host`）：
// 本面照那条体例取数（仍只走 `planHost()`，不新开取源），只在**判等**那一格放宽一档 ——
// macOS 上 `os.Hostname()` 给 FQDN（`X.local`），而 `hostname -s` 给短名（`X`）：两者指的是**同一台机器**，
// 只收其中一种 ⇒ 最自然的取法（`hostname -s`）必然踩一次。
// ★ 放宽只到「本机名原值 + 它第一个点之前的短名」为止 —— 他机名（既非原值、又非它的短名）照样拒（fail-closed 不松）。
func devEditHostAliases() []string {
	full := planHost()
	out := []string{full}
	if i := strings.IndexByte(full, '.'); i > 0 {
		if short := full[:i]; short != "" && short != full {
			out = append(out, short)
		}
	}
	return out
}

// devEditHostAccept —— `--confirm` 的值是否指向**本机**（逐字命中本机名原值、或它的短名）。
func devEditHostAccept(confirm string) bool {
	for _, a := range devEditHostAliases() {
		if confirm == a {
			return true
		}
	}
	return false
}
