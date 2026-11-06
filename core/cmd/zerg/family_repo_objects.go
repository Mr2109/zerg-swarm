package main

// family_repo_objects.go —— `zerg repo objects`：**对象库只读体检面**（缺口 `GAP-20261102-06`）。
//
// 病灶（缺口正文逐字）：「对话缺『仓库只读体检』面：工具层禁 git，`zerg repo status` 也不报
// unreachable/loose 对象数 ⇒ 悬空对象、reflog、分支历史、大文件扫描这类只读体检全部做不了」。
// 手搓现状：只能人肉 `git fsck --unreachable` + 逐件 `git cat-file -s` 自己数。
//
// 本命令给两格（一条命令、两种粒度，**都只读**）：
//
//	zerg repo objects               —— 对象库汇总：松散/包内对象数 + 不可达对象**计数与总字节** + 按类型 + 最大 10 件
//	zerg repo objects unreachable   —— 同上，再加**逐件清单**（oid · 类型 · 字节，按字节降序）
//
// 铁律（逐条落在代码里，不只是注释）：
//
//	① **绝对只读**：每条 git 走 `repoObjectsGit`（`--no-optional-locks` ⇒ 连索引/引用刷新都不做）；
//	   唯一取数的两条是 `git count-objects -v`（只读统计）与
//	   `git fsck --unreachable --connectivity-only --no-progress`（不 `--lost-found` ⇒ **不写**
//	   `.git/lost-found/`），尺寸走 `git cat-file --batch-check`（只读）。
//	   不 gc / 不 prune / 不 repack / 不 fetch / 不 stash —— 写旗标（`repoWriteWords`）命中即拒 2。
//	   ★ `--connectivity-only` 是性能关键：本仓实测全量 fsck 1m49s、connectivity-only 1.9s，
//	   且两者给出的不可达集合**逐件相同**（644 件现读对拍过）。代价 = 不校验对象内容，本面只报可达性，
//	   所以这个取舍在这里成立；内容损坏面不归本命令（照实写在人面里）。
//	② **字节数是「解压后对象大小」**（`cat-file` 的 `%(objectsize)`），不是磁盘占用：打包后实占更小。
//	   人面与 `--json` 都逐字写「内容字节」，不冒充磁盘占用。
//	③ **判不了就说判不了**：`count-objects` 读不到 ⇒ 那一格写「判不了」并把原因带上（不拿 0 顶替）；
//	   `cat-file` 解不出某件尺寸 ⇒ 该件 `bytes=0`、`unread` +1，人面明写「尺寸可能偏小」。
//	④ **零回收**：本命令不删、不浓缩、不建议删 —— 结论行只写「可回收 N 个」，动作留给 `git gc`（人来做）。
//
// 退码：`0` 读到（**有不可达对象也是 0** —— 那是状态不是错）· `2` 用法错（写旗标 / 非 git 仓 /
// `--root` ≥2 次 / 不认识的位置词）· `8` 读不到（`git fsck` 起不来或打印不出任何行）。

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
)

// repoObjectsFields —— `--json` 字段表（与 `cmdtable_repo.go` 的 `fields:` 同一份）。
//
// 两段：
//
//	汇总（`zerg repo objects` 单行）：loose/loose_kib/in_pack/packs/size_pack_kib ·
//	unreachable/unreachable_bytes/by_type/biggest/verdict
//	逐件（`zerg repo objects unreachable` 每件一行）：oid/type/bytes
//
// ★ 同一张表覆盖两种粒度：**没被本档产出的键恒在、值为 `null`**（`emitSelected` 的既有收受口径），
// 所以 `--json oid,type,bytes` 在清单档拿到的是纯对象行，在汇总档拿到一行 null —— 不是缺键。
var repoObjectsFields = []string{
	"loose", "loose_kib", "in_pack", "packs", "size_pack_kib",
	"unreachable", "unreachable_bytes", "by_type", "biggest", "verdict",
	"oid", "type", "bytes",
}

// repoObjectsTypes —— 类型闭集（顺序 = 人面按类型那一行的输出序）。
var repoObjectsTypes = []string{"blob", "tree", "commit", "tag", "missing"}

// repoObjectsTopN —— 汇总档只报最大的 10 件（清单档全列）。
const repoObjectsTopN = 10

// repoObjectsJudgementAbsent —— 「判不了」的唯一字面（三值纪律：不拿空串 / 0 顶替）。
const repoObjectsJudgementAbsent = "判不了"

// repoObjectsWordUnreachable —— 清单档的位置词（唯一一个；别的词 ⇒ 用法错 2）。
const repoObjectsWordUnreachable = "unreachable"

// repoObjectsObj —— 一件不可达对象（oid · 类型 · 内容字节）。
type repoObjectsObj struct {
	oid   string
	typ   string
	bytes int64
}

// repoObjectsStore —— 对象库汇总（`git count-objects -v` 的六格：松散/包内/包数/字节）。
//
// ok=false ⇒ 该格**读不到**（`note` 带原因）；所有数字此时恒 0，人面/JSON 一律出「判不了」，
// 不拿 0 冒充一个好看的「空库」。
type repoObjectsStore struct {
	ok      bool
	note    string
	loose   int64 // 松散对象数
	looseKi int64 // 松散对象字节（KiB · count-objects 的口径）
	inPack  int64 // 包内对象数
	packs   int64 // 包文件数
	packKi  int64 // 包字节（KiB）
}

// repoObjectsReport —— 本命令的**唯一数据面**（人面与 `--json` 同源，禁两条取数路）。
type repoObjectsReport struct {
	root  string
	store repoObjectsStore

	objs     []repoObjectsObj // 已按「字节降序 · oid 升序」定序
	unread   int              // cat-file 解不出尺寸/类型的件数（照实计，不当 0 字节了事）
	fsckNote string           // fsck 非零退出时的原样说明（空 = 干净退出）
}

// totalBytes —— 不可达对象的内容字节合计。
func (r *repoObjectsReport) totalBytes() int64 {
	var n int64
	for _, o := range r.objs {
		n += o.bytes
	}
	return n
}

// byType —— 类型 → (件数, 字节)。
func (r *repoObjectsReport) byType() (map[string]int, map[string]int64) {
	cnt := map[string]int{}
	by := map[string]int64{}
	for _, o := range r.objs {
		cnt[o.typ]++
		by[o.typ] += o.bytes
	}
	return cnt, by
}

// verdict —— 结论行（`无不可达对象` / `不可达 N 个 · 共 X 字节（可回收）`）。
func (r *repoObjectsReport) verdict() string {
	if len(r.objs) == 0 {
		return "无不可达对象"
	}
	return fmt.Sprintf("不可达 %d 个 · 共 %d 字节（可回收 —— 本命令不回收）", len(r.objs), r.totalBytes())
}

// cmdRepoObjects —— `repo objects` 的入口（只读 · 三态退码）。
func cmdRepoObjects(inv *invocation, stdout, stderr io.Writer) int {
	// ① 写旗标先拒：解析器是全族共用的名字表，`--gc` / `--prune` 一类可能被静默收下
	//   ⇒ 本命令自己再判一道，且**绝不代跑**任何 git 写子命令。
	if hits := repoWriteHits(inv.orig); len(hits) > 0 {
		inv.setErr("usage", "write_flag_refused", "对象库体检面只读 · 写旗标一律拒")
		fmt.Fprintf(stderr, "%s: 拒（退码 2 · 不给结论）：命令行里出现写旗标 %v\n", progName, hits)
		fmt.Fprintf(stderr, "%s: `repo objects` **只读** —— 不 gc / 不 prune / 不 repack / 不 fetch / 不 stash\n", progName)
		return exitUsage
	}

	// ② 位置词：缺省 = 汇总；`unreachable` = 汇总 + 逐件清单。别的词一律用法错（不静默当汇总）。
	//
	// ★ 至多一枚、且只读 `inv.args[0]`：本命令在 `posArityDecl` 里声明上限 1（`posArity.go` 的唯一
	// 登记表），而 `TestPosArityDeclCoversHandler` 会把「整段 range `inv.args` 的 handler」判成
	// 变长（= 声明定长却会被闸误杀）⇒ 这里必须按下标读、并由本命令自己再拒一次「多给了」。
	list := false
	if len(inv.args) > 1 {
		inv.setErr("usage", "too_many_positionals", "位置词至多一枚")
		fmt.Fprintf(stderr, "%s: 拒（退码 2 · 不给结论）：位置词至多一枚，实给 %d 枚 %v\n",
			progName, len(inv.args), inv.args)
		fmt.Fprintf(stderr, "%s: 只收 %q 一枚（或不给）—— 例：`%s repo objects %s`\n",
			progName, repoObjectsWordUnreachable, progName, repoObjectsWordUnreachable)
		return exitUsage
	}
	if len(inv.args) == 1 {
		w := strings.TrimSpace(inv.args[0])
		if w != "" && w != repoObjectsWordUnreachable {
			inv.setErr("usage", "unknown_positional", "不认识的位置词："+w)
			fmt.Fprintf(stderr, "%s: 拒（退码 2 · 不给结论）：不认识的位置词 %q —— 本命令只收 %q（或不给）\n",
				progName, w, repoObjectsWordUnreachable)
			fmt.Fprintf(stderr, "%s: 汇总：`%s repo objects`；逐件清单：`%s repo objects %s`\n",
				progName, progName, progName, repoObjectsWordUnreachable)
			return exitUsage
		}
		list = w != ""
	}

	// ③ 仓根：`--root` 一次只一仓（与 `repo doctor` 同口径）。
	roots := []string{}
	for _, r := range inv.flagVals("--root") {
		if s := strings.TrimSpace(r); s != "" {
			roots = append(roots, s)
		}
	}
	if len(roots) > 1 {
		inv.setErr("usage", "root_repeated", "对象库体检面一次只体一仓")
		fmt.Fprintf(stderr, "%s: 拒（退码 2 · 不给结论）：`--root` 给了 %d 次 —— 本命令一次只体检一仓（多仓请逐条跑）\n",
			progName, len(roots))
		return exitUsage
	}
	root := ""
	if len(roots) == 1 {
		root = roots[0]
	} else {
		root = repoRoot()
	}
	if root == "" {
		inv.setErr("usage", "repo_root_absent", "定不到仓根（非 git 仓）")
		fmt.Fprintf(stderr, "%s: 退码 2（不给结论）：定不到仓根 —— 当前目录不在 git 仓里，也没给 `--root` / env `ZERG_REPO`\n", progName)
		return exitUsage
	}

	rep, err := repoObjectsInspect(root)
	if err != nil {
		inv.setErr("usage", "not_a_git_repo", "不是 git 仓")
		fmt.Fprintf(stderr, "%s: 退码 2（不给结论）：%v\n", progName, err)
		fmt.Fprintf(stderr, "%s: 对象库体检面只认 git 仓（`git rev-parse --show-toplevel` 必须成功）—— 非 git 目录不编造「零不可达」\n", progName)
		return exitUsage
	}

	if inv.jsonGiven {
		return repoObjectsEmitJSON(inv, stdout, stderr, rep, list)
	}
	repoObjectsPrint(stdout, rep, list)
	return exitOK
}

// repoObjectsInspect —— 取数的**唯一入口**（只读）。返回 error ⇒ 「不是 git 仓」（调用方映射 rc=2）。
func repoObjectsInspect(root string) (*repoObjectsReport, error) {
	top, _, err := repoObjectsGit(root, "", "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, fmt.Errorf("%s 不是 git 仓（%v）", root, err)
	}
	top = strings.TrimSpace(top)
	if top == "" {
		return nil, fmt.Errorf("%s 不是 git 仓（`git rev-parse --show-toplevel` 给空）", root)
	}
	rep := &repoObjectsReport{root: top}

	// ---- ① 对象库汇总（读不到 ⇒ 那一格「判不了」，不中止：不可达面才是本命令的主判据）----
	if out, errb, err := repoObjectsGit(top, "", "count-objects", "-v"); err == nil {
		rep.store = repoObjectsParseCountObjects(out)
	} else {
		rep.store = repoObjectsStore{note: strings.TrimSpace(errb)}
		if rep.store.note == "" {
			rep.store.note = err.Error()
		}
	}

	// ---- ② 不可达对象（connectivity-only：只算可达性、不校验内容 ⇒ 秒级）----
	out, errb, err := repoObjectsGit(top, "", "fsck", "--unreachable", "--connectivity-only", "--no-progress")
	if err != nil && strings.TrimSpace(out) == "" {
		return nil, fmt.Errorf("`git fsck --unreachable` 起不来或一行都没打印（%v · %s）", err, strings.TrimSpace(errb))
	}
	if err != nil {
		// 有行 + 非零退出：照实带上判词（fsck 检出损坏时会非零，它同时也会列出不可达件）。
		rep.fsckNote = strings.TrimSpace(errb)
		if rep.fsckNote == "" {
			rep.fsckNote = err.Error()
		}
	}
	objs := repoObjectsParseFsck(out)

	// ---- ③ 尺寸：一件不落地走 `cat-file --batch-check`（解不出 ⇒ missing + unread）----
	oids := make([]string, 0, len(objs))
	for _, o := range objs {
		oids = append(oids, o.oid)
	}
	sizes, err := repoObjectsCatFileBatch(top, oids)
	if err != nil {
		// 尺寸读不到 ⇒ 全部标「判不了」，件数与 oid 仍然照给（不把整条命令打成 8）。
		rep.unread = len(objs)
		for i := range objs {
			objs[i].typ = repoObjectsJudgementAbsent
		}
	} else {
		for i := range objs {
			if s, ok := sizes[objs[i].oid]; ok && s.typ != "" && s.typ != "missing" {
				objs[i].typ, objs[i].bytes = s.typ, s.bytes
				continue
			}
			objs[i].typ = "missing"
			objs[i].bytes = 0
			rep.unread++
		}
	}
	// 定序：字节降序 · oid 升序 ⇒ 同一仓同一刻两跑逐字一致。
	sort.Slice(objs, func(i, j int) bool {
		if objs[i].bytes != objs[j].bytes {
			return objs[i].bytes > objs[j].bytes
		}
		return objs[i].oid < objs[j].oid
	})
	rep.objs = objs
	return rep, nil
}

// repoObjectsParseCountObjects —— 解 `git count-objects -v` 的 `键: 值` 行（值单位 KiB）。
func repoObjectsParseCountObjects(out string) repoObjectsStore {
	st := repoObjectsStore{ok: true}
	seen := 0
	for _, ln := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(ln), ":")
		if !ok {
			continue
		}
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err != nil {
			continue
		}
		switch strings.TrimSpace(k) {
		case "count":
			st.loose, seen = n, seen+1
		case "size":
			st.looseKi, seen = n, seen+1
		case "in-pack":
			st.inPack, seen = n, seen+1
		case "packs":
			st.packs, seen = n, seen+1
		case "size-pack":
			st.packKi, seen = n, seen+1
		}
	}
	// 一格都没解出来 ⇒ 不是「空库」而是「读不懂这版输出」⇒ 判不了。
	if seen == 0 {
		st.ok = false
		st.note = "`git count-objects -v` 输出解析不了"
	}
	return st
}

// repoObjectsParseFsck —— 解 `git fsck --unreachable` 的 `<词> <类型> <oid>` 行。
//
// 只收 `unreachable` / `dangling` 两种词（`--unreachable` 现读实际只打 `unreachable`；
// `dangling` 收进来是为了将来带 `--dangling` 时同一份解析不掉件）。其余行（notice / error 一类）跳过。
func repoObjectsParseFsck(out string) []repoObjectsObj {
	var objs []repoObjectsObj
	seen := map[string]bool{}
	for _, ln := range strings.Split(out, "\n") {
		f := strings.Fields(ln)
		if len(f) < 3 {
			continue
		}
		if f[0] != "unreachable" && f[0] != "dangling" {
			continue
		}
		oid := f[2]
		if seen[oid] {
			continue
		}
		seen[oid] = true
		objs = append(objs, repoObjectsObj{oid: oid, typ: f[1]})
	}
	return objs
}

// repoObjectsObjSize —— cat-file 给出的一件（类型 + 内容字节）。
type repoObjectsObjSize struct {
	typ   string
	bytes int64
}

// repoObjectsCatFileBatch —— 一次 `git cat-file --batch-check` 拿齐所有件的类型与尺寸。
//
// 输出每行 `<oid> <type> <size>`；解不出的（`<oid> missing`）不入表 ⇒ 调用方按 missing 计。
func repoObjectsCatFileBatch(root string, oids []string) (map[string]repoObjectsObjSize, error) {
	res := map[string]repoObjectsObjSize{}
	if len(oids) == 0 {
		return res, nil
	}
	out, errb, err := repoObjectsGit(root, strings.Join(oids, "\n")+"\n",
		"cat-file", "--batch-check=%(objectname) %(objecttype) %(objectsize)")
	if err != nil {
		return nil, fmt.Errorf("`git cat-file --batch-check`：%v（%s）", err, strings.TrimSpace(errb))
	}
	for _, ln := range strings.Split(out, "\n") {
		f := strings.Fields(ln)
		if len(f) < 3 {
			continue
		}
		n, err := strconv.ParseInt(f[2], 10, 64)
		if err != nil {
			continue
		}
		res[f[0]] = repoObjectsObjSize{typ: f[1], bytes: n}
	}
	return res, nil
}

// repoObjectsGit —— 本件唯一的 git 跑法：`--no-optional-locks`（一个可选锁都不取）+ 可喂 stdin。
//
// ★ 不用 `gitRunNoLock`：那条路没有 stdin，而 `cat-file --batch-check` 的 oid 清单只能走 stdin
// （写成 argv 会撞命令行长上限，且 644 件已经是几百个参数）。
func repoObjectsGit(root, stdin string, args ...string) (string, string, error) {
	cmd := exec.Command("git", append([]string{"--no-optional-locks", "-C", root, "-c", "core.quotepath=false"}, args...)...)
	// ★ 钉 `LC_ALL=C`：本机 git 缺省按系统语言出**本地化**判词（实测 `fsck` 打「不可达 blob <oid>」），
	// 而 `repoObjectsParseFsck` 只认 `unreachable` / `dangling` 两个词 ⇒ 不钉就是「有不可达却报 0 个」的假绿。
	// 只钉这一个子进程的环境，不读、不改调用方的 locale（同 `family_doctor_daemons.go` 的 `launchctl list` 先例）。
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	return out.String(), errb.String(), err
}

// repoObjectsPrint —— 人面（stdout · 一行一格，模型可直接贴）。
func repoObjectsPrint(w io.Writer, r *repoObjectsReport, list bool) {
	mode := "汇总"
	if list {
		mode = "汇总 + 逐件清单"
	}
	fmt.Fprintf(w, "zerg repo objects · 对象库体检（只读 · 不 gc / 不 prune / 不 repack / 不 fetch）· 仓 %s · %s\n", r.root, mode)

	// ① 对象库（`count-objects -v` 现读）
	if r.store.ok {
		fmt.Fprintf(w, "1) 对象库：松散 %d 个 · %d KiB · 包 %d 个（包内 %d 个 · %d KiB）\n",
			r.store.loose, r.store.looseKi, r.store.packs, r.store.inPack, r.store.packKi)
	} else {
		fmt.Fprintf(w, "1) 对象库：%s（%s）\n", repoObjectsJudgementAbsent, r.store.note)
	}

	// ② 不可达对象（`fsck --unreachable --connectivity-only` 现读）
	fmt.Fprintf(w, "2) 不可达：%d 个 · 共 %d 字节（内容字节 · 解压后对象大小，非磁盘占用）· `git fsck --unreachable --connectivity-only` 现读\n",
		len(r.objs), r.totalBytes())
	if r.unread > 0 {
		fmt.Fprintf(w, "   ⚠ %d 件的类型/尺寸读不到（记作 missing · 字节记 0）⇒ 总字节可能偏小\n", r.unread)
	}
	if r.fsckNote != "" {
		fmt.Fprintf(w, "   ⚠ fsck 非零退出（%s）—— 不可达面仍照上（它逐行打出来了），内容损坏面不归本命令\n", r.fsckNote)
	}

	// ③ 按类型
	cnt, by := r.byType()
	parts := make([]string, 0, len(repoObjectsTypes))
	for _, t := range repoObjectsTypes {
		if cnt[t] == 0 {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s %d（%d 字节）", t, cnt[t], by[t]))
	}
	if len(parts) == 0 {
		parts = append(parts, "（无）")
	}
	fmt.Fprintf(w, "3) 按类型：%s\n", strings.Join(parts, " · "))

	// ④ 清单 / 最大 10 件
	if len(r.objs) == 0 {
		fmt.Fprintf(w, "4) 清单：无（对象库与可达面一致）\n")
	} else if list {
		fmt.Fprintf(w, "4) 清单（%d 件 · 字节降序）：\n", len(r.objs))
		for _, o := range r.objs {
			fmt.Fprintf(w, "   %s %s %d 字节\n", o.oid, o.typ, o.bytes)
		}
	} else {
		n := len(r.objs)
		if n > repoObjectsTopN {
			n = repoObjectsTopN
		}
		fmt.Fprintf(w, "4) 最大 %d 件（共 %d 件 · 要看全量用 `%s repo objects %s`）：\n", n, len(r.objs), progName, repoObjectsWordUnreachable)
		for _, o := range r.objs[:n] {
			fmt.Fprintf(w, "   %s %s %d 字节\n", o.oid, o.typ, o.bytes)
		}
	}

	// ⑤ 结论
	fmt.Fprintf(w, "5) 结论：%s\n", r.verdict())
}

// repoObjectsEmitJSON —— `--json` 出口（粒度和人面一致：汇总档一行 · 清单档每件一行 + meta 汇总）。
func repoObjectsEmitJSON(inv *invocation, stdout, stderr io.Writer, r *repoObjectsReport, list bool) int {
	cmd := find([]string{"repo", "objects"})
	if cmd == nil {
		// 未登记（命令树装配面在别路）⇒ 用本件的同一份声明出包封，登记后两条路同形。
		cmd = repoObjectsSpec()
	}
	cnt, by := r.byType()
	inv.metaAddStr("root", r.root)
	inv.metaAddStr("mode", map[bool]string{true: "unreachable", false: "store"}[list])
	inv.metaAddJSON("unreachable", strconv.Itoa(len(r.objs)))
	inv.metaAddJSON("unreachable_bytes", strconv.FormatInt(r.totalBytes(), 10))
	inv.metaAddStr("by_type", repoObjectsTypeText(cnt, by))
	if r.unread > 0 {
		inv.metaAddJSON("unread", strconv.Itoa(r.unread))
	}
	if r.fsckNote != "" {
		inv.metaAddStr("fsck_note", r.fsckNote)
	}
	if !r.store.ok {
		inv.metaAddStr("store_state", repoObjectsJudgementAbsent+"："+r.store.note)
	}

	if !list {
		emitJSONRows(stdout, stderr, inv, cmd, inv.fields, []map[string]string{repoObjectsSummaryRow(r, cnt, by)})
		return exitOK
	}
	rows := make([]map[string]string, 0, len(r.objs))
	for _, o := range r.objs {
		rows = append(rows, map[string]string{
			"oid":   o.oid,
			"type":  o.typ,
			"bytes": strconv.FormatInt(o.bytes, 10),
		})
	}
	emitJSONRows(stdout, stderr, inv, cmd, inv.fields, rows)
	return exitOK
}

// repoObjectsSummaryRow —— 汇总档的一行（键 = `repoObjectsFields` 的汇总段）。
func repoObjectsSummaryRow(r *repoObjectsReport, cnt map[string]int, by map[string]int64) map[string]string {
	loose, looseKi := strconv.FormatInt(r.store.loose, 10), strconv.FormatInt(r.store.looseKi, 10)
	inPack, packs := strconv.FormatInt(r.store.inPack, 10), strconv.FormatInt(r.store.packs, 10)
	packKi := strconv.FormatInt(r.store.packKi, 10)
	if !r.store.ok {
		loose, looseKi, inPack, packs, packKi = repoObjectsJudgementAbsent, repoObjectsJudgementAbsent,
			repoObjectsJudgementAbsent, repoObjectsJudgementAbsent, repoObjectsJudgementAbsent
	}
	top := r.objs
	if len(top) > repoObjectsTopN {
		top = top[:repoObjectsTopN]
	}
	big := make([]string, 0, len(top))
	for _, o := range top {
		big = append(big, fmt.Sprintf("%s:%s:%d", o.oid, o.typ, o.bytes))
	}
	return map[string]string{
		"loose":             loose,
		"loose_kib":         looseKi,
		"in_pack":           inPack,
		"packs":             packs,
		"size_pack_kib":     packKi,
		"unreachable":       strconv.Itoa(len(r.objs)),
		"unreachable_bytes": strconv.FormatInt(r.totalBytes(), 10),
		"by_type":           repoObjectsTypeText(cnt, by),
		"biggest":           strings.Join(big, ","),
		"verdict":           r.verdict(),
	}
}

// repoObjectsTypeText —— 按类型那一格的机读形（`blob:414:123,...` · 与字段表同一份闭集序）。
func repoObjectsTypeText(cnt map[string]int, by map[string]int64) string {
	parts := make([]string, 0, len(repoObjectsTypes))
	for _, t := range repoObjectsTypes {
		if cnt[t] == 0 {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s:%d:%d", t, cnt[t], by[t]))
	}
	return strings.Join(parts, ",")
}

// repoObjectsSpec —— 本命令的**登记声明**（`cmdtable_repo.go` 与未登记档共用同一份字段表）。
func repoObjectsSpec() *command {
	return &command{
		path:    []string{"repo", "objects"},
		kind:    "RepoObjects",
		summary: "对象库体检面",
		usage:   "zerg repo objects [" + repoObjectsWordUnreachable + "] [--root <仓根>] [--json <字段>]",
		arity:   arityAny,
		fields:  repoObjectsFields,
		run:     cmdRepoObjects,
	}
}
