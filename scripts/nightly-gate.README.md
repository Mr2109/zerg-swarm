# nightly-gate —— 夜间全量门（`scripts/nightly-gate.sh`）使用说明

> 状态：**新增件**（T-05）。本文件与 `scripts/nightly-gate.sh` 是这一批的两个新件；
> 同批另**改了既有件** `scripts/gates/gate-coverage.config.json` 两处（白名单登记 + `_scan_note` 现值句，
> 见 §6）。**没有做任何 git 提交**（两件仍是 `??`、config 仍是 `M`，须三件同批提交，否则门①/门③ 口径分家）。

## 1. 它解决什么问题

提交闸（`.githooks/pre-commit`）只跑 `precommit-gates.sh --fast` —— 便宜子集；
**全量门**与两棵 Go module 的 `go test ./... -count=1` 不在必经之路上，只靠「记得手动跑」。
于是全量面的红会一路拖到发布前才炸。本脚本把「全量」钉在**时间**上：每夜 06:00 跑一遍，红了留证（实际时刻以仓外 plist 为准，见 §7）。

三步，顺序固定，**失败不中断**（三步都跑完才给结论，避免「第一步红了就看不到后两步」）：

| # | 步骤名 | 工作目录 | 命令 |
|---|---|---|---|
| 1 | `gates` | 仓根 | `bash scripts/gates/precommit-gates.sh --outdir <STATE>/<YYYYMMDD>/gates-<run_id>` |
| 2 | `core-go-test` | `core/` | `go test ./... -count=1` |
| 3 | `agent-go-test` | `agent/` | `go test ./... -count=1` |

第 1 步**不带 `--fast`**（全档 = 默认 scope 全集，步数由门脚本自己现印）。

## 2. 用法

```bash
bash scripts/nightly-gate.sh --dry-run   # 只打印计划：仓根/日志目录/锁路径/三步命令/等锁策略；不建目录、不跑任何一步
bash scripts/nightly-gate.sh             # 真跑
bash scripts/nightly-gate.sh -h          # 帮助（含下面的环境变量表）
```

环境变量（都有默认值，一般不用给）：

| 变量 | 默认 | 含义 |
|---|---|---|
| `ZERG_NIGHTLY_STATE` | `~/.zerg/state/nightly` | 日志根 |
| `ZERG_NIGHTLY_WAIT_MAX` | `1800` | 等锁上限秒（= 30 分钟） |
| `ZERG_NIGHTLY_POLL` | `30` | 等锁复查间隔秒 |
| `ZERG_NIGHTLY_STEP_TIMEOUT` | `1800` | 单步超时秒；`0` = **关掉护栏**（不限）。`>0` 时按「**独立进程组** + `TERM` →（宽限 5s）→ `KILL`」硬杀，**整棵子进程树一起回收**；超时记 `rc=142` + `note=timeout(Ns)`（`seconds` 列是真实耗时，含宽限） |
| `ZERG_GATE_LOCK_DIR` | `$TMPDIR/zerg-gate-instance` | 与门脚本**同一把**单实例锁的目录 |
| `ZERG_NIGHTLY_GATE_MIN_AGE` | `3` | 进程表证据的最短存活秒（§4.1 的 B 档）；`0` = 不设门槛 |
| `ZERG_NIGHTLY_GATE_NOLOCK_AGE` | `10` | 锁件整个不在（fail-open）时的门槛秒（§4.1 的 ③），自动夹到 ≥ 上一条 |

### 2.1 超时护栏为什么是「进程组 + TERM→KILL」（2026-10-27 修过一次实伤）

老写法是 `perl -e 'alarm shift; exec @ARGV' N bash -c "$cmd"` —— **对 `go test` 完全无效**：

1. `bash -c "单条命令"` 对单命令做 **exec 优化** ⇒ 那一发的 pid 直接被 `go` 顶替；
2. **Go 运行时默认丢弃 `SIGALRM`** ⇒ `alarm` 打在 `go` 上等于没打。

实测（睡 60s 的假 go 二进制）：`perl … 2 bash -c './fakego'` ⇒ **rc=0、耗时 61s**（超时没生效）。
同一形态换 `/bin/sleep`（不忽略 `SIGALRM`）⇒ rc=142 —— 所以当年用 bash+sleep 做的夹具验证「逐条相符」是真的，
但**覆盖不到 go 步**。后果：一旦 `go test` 卡死（网络/锁/死循环），夜跑会无限挂住 ⇒ 当夜没有 `NIGHTLY_RESULT` 行，
`last-result.txt` 停在前一晚 ⇒ 只看内容不看 mtime 的看门狗会**假绿**。

现在的形态（`scripts/nightly-gate.sh` 的 `run_with_timeout`）：

- `set -m` 让该步成为**独立进程组**（`pgid == 该步 pid`）⇒ 不依赖「哪个 pid 收信号」，打的是**整组**；
- 到点先 `kill -TERM -<pgid>`（Go 忽略的是 `SIGALRM`，**不是** `SIGTERM`），宽限 5s 仍不退 ⇒ `kill -KILL -<pgid>`；
- 超时**只由本脚本的计时器置位**，不从退出码反推 ⇒ 子命令自己真的退出 `142/143` **不会**被误标成超时；
- 无论哪条路径都 `wait` 回收子进程（不留僵尸）。

读数（夹具，假 `go` 睡 60s、上限 2s）：`core/agent` 两步各 `rc=142` + `note=timeout(2s)`、
`seconds=3`、整趟 wall **≈7–8s**（不是 60s）；假 `go` 与其 fork 的 `/bin/sleep 300` 儿子在超时后 `pgrep` 均为 **0**；
把父子都改成「拒收 `SIGTERM`」再跑一遍 ⇒ 走 `KILL` 分支，整趟 **14–16s**、残留同样为 **0**。

⚠ **默认 1800s 是按两个 `go test` 步量的**。第 1 步（全量门，`--list` 现读 135 步）在真仓上以小时计 ⇒
**装机时务必调大**（§7 的 plist 给了 `ZERG_NIGHTLY_STEP_TIMEOUT=14400` = 4 小时），否则第一夜就会把门步判成超时红。

## 3. 输出契约（为什么不刷屏）

- 每步输出**全部进文件**，stdout 一个字节都不带；
- **全绿** ⇒ stdout 只有一行：`NIGHTLY_RESULT=OK steps=0/3`
- **有红** ⇒ stdout 两行：先一行摘要，末行是机器可读结论

```
NIGHTLY_SUMMARY=FAIL failed=gates(rc=1),core-go-test(rc=1) slowest=gates:812s logdir=/Users/ms01/.zerg/state/nightly/20261028
NIGHTLY_RESULT=FAIL steps=2/3 failed=gates(rc=1),core-go-test(rc=1)
```

末行格式恒为 `NIGHTLY_RESULT=OK|FAIL steps=…`（`FAIL` 时 `steps=<错步数>/<总数>`，后缀 `failed=` 逐条点名），
可直接 `grep '^NIGHTLY_RESULT='` 取判据。

退出码：`0` 全绿 · `1` 有失败步（含门步因等锁超时而放弃 = `75`）· `2` 用法错/前置缺件 · `90` 本脚本语法自检不过。

### 3.1 红了怎么通知到人（O8 · 2026-11-05 补）

`last-result.txt` 只有看门狗会读，没人盯屏 ⇒ 失败必须**主动**叫一次。落完结果（先落盘、再通知）：

| 顺序 | 渠道 | 判可用性 |
|---|---|---|
| ① | `terminal-notifier -title … -message … -sound Basso` | `command -v terminal-notifier` |
| ② | `osascript -e 'display notification … with title …'` | `command -v osascript`（macOS 自带） |
| ③ | `~/Library/Logs/zerg-nightly-gate-FAIL.txt` 追加一行 ＋ stderr `🔔 …` | ①② 都不可用/都失败 ⇒ **不许静默** |

- **只在红时发一次**；全绿一声不出（不打扰）。内容 = 红了几步 / 第一步名 / 日志目录 / 时间。
- 通知成败**不进退码**（红不红只看 `steps.tsv`），但实际渠道会进 run.log（`NOTIFY=…`）与 stderr。
- 验径：`--notify-test` = 发一条假「失败」通知（不跑门、不写 `last-result.txt`）；
  `--self-test` = 成对负控（红 ⇒ 通知恰好 1 次且字段齐 · 绿 ⇒ 0 次且 stderr 不响），12 条断言。
- 自检用 `ZERG_NIGHTLY_NOTIFY_SINK=<文件>` 把消息拦进文件（不弹窗）；断言口径 = 脚本的 `nightly_self_test`。

## 4. 不与提交抢锁（本脚本最容易写错的一处）

门脚本自带单实例闸（内核 `flock`，锁文件 `${ZERG_GATE_LOCK_DIR:-$TMPDIR/zerg-gate-instance}/gate-run.lock`），
撞上就直接 `rc=2`「不给结论」，**不排队**。⇒ 本脚本跑前先探，有在飞就等：

1. **探锁**：锁文件 `pid:` 行指向的进程**真活着**（不是僵尸、且不比锁件本身更老 —— 后者挡 pid 复用）；
2. **探进程表**：只认「**本仓这一把**门脚本正在跑」的进程，且要过下面 §4.1 的三层收窄
   （补「已判定要跑、还没 flock」的空窗，以及锁目录不可写时门脚本 fail-open 的形态）；
3. 在飞 ⇒ 每 `ZERG_NIGHTLY_POLL` 秒复查，上限 `ZERG_NIGHTLY_WAIT_MAX`（默认 30 分钟）；
   探测/等待/超时三处都打印**为什么判在飞**（`锁件持有者存活（pid N）` / `同路径门进程 pid=N 已跑 Xs`），
   误判事后能一眼追到是锁还是进程表；
4. 等满仍不空闲 ⇒ 门步记 `rc=75` + `note=lock-timeout(1800s)`，**跳过门步、照跑两个 go test**，
   整趟判 `FAIL` —— 宁可红，也不叠跑（叠跑只会让提交方拿到 `rc=2`）。
   `steps.tsv` 里这一步的 `seconds` 是**真实等待秒数**（不是 `0`、也不是上限）：`slowest=` 排序靠它，
   写 0 会让「等锁等掉半小时」从慢步榜上消失。

### 4.1 等锁条件（人话版：什么时候会等、什么时候不等）

**一句话**：只有「锁里那个人真的还活着」或「**本仓这一把** `precommit-gates.sh` 正在跑」才等；
进程表里**只是提到**这个文件名的进程（编辑器、`grep`/`rg`、`tail -f`、别人 shell 里的 `pkill -f`）
一律不等。

**会等**（按判据从硬到软）：

| # | 情形 | 门槛 | 例 |
|---|---|---|---|
| ① | 锁件的 `pid:` 指向活进程（非僵尸，且这个 pid 不比锁件本身更老） | 立刻 | 提交时的 `.githooks/pre-commit`、`zerg gate run` 正在跑 |
| ② | 同路径门进程（`argv[0]` 是 shell、`argv[1]` 基名恰为 `precommit-gates.sh`、解析后就是本仓的 `scripts/gates/precommit-gates.sh`），且已存活 ≥ 3s | `ZERG_NIGHTLY_GATE_MIN_AGE`（默认 3s） | 人手 `bash scripts/gates/precommit-gates.sh` 在另一个终端跑全量 |
| ③ | 同上，但**锁件整个不存在**（锁目录不可写 ⇒ 门脚本 fail-open，锁文件根本不会生成） | ≥ 10s（更严） | 锁目录被清掉/权限坏了，门还在飞 |

**不会等**（都是实测踩过的白等，不是假想）：

| 情形 | 为什么以前会白等 | 现在靠哪层挡掉 |
|---|---|---|
| `vim` / 编辑器开着 `precommit-gates.sh` | 旧判据是「命令行里任何位置出现这个子串」 | A：`argv[0]` 是 vim 不是 shell |
| `grep` / `rg` 扫日志或扫源码 | 同上（图案本身就带这个词） | A：`argv[0]` 是 grep/rg |
| `tail -f …precommit-gates.sh.log` | 同上（文件名里带这个词） | A |
| `bash -c 'grep precommit-gates …'` 这类包一层 | 同上 | A：`argv[1]` 是 `-c` 而不是脚本 |
| 别人 shell 里的 `pkill -f precommit-gates`、`ps \| grep …` | 同上（**包括你自己那条 grep 命令行**） | A |
| 人正在 `bash scripts/gates/precommit-gates.sh --list` 看清单 | 形状对了，但门脚本这一档**不取锁** | A 的「干跑档不算」+ B 的 3s 门槛 |
| `bash … --step <写错的名字>` 之类的用法错 | 同上（秒退） | B |
| **另一个仓库/另一份克隆**里的门在跑 | 旧判据只看名字 | C：路径必须解析到本仓这一把 |
| 锁件是上一趟的残留、`pid:` 那个号已被别的进程复用 | 旧判据只 `kill -0` | ① 的「不比锁件更老」对拍 |
| 锁件里写着 `pid: 0`（写坏的占位） | `kill -0 0` 打的是自己的进程组，恒成功 | ① 挡 `pid ≤ 1` |

**两个旋钮**（一般不用动）：

- `ZERG_NIGHTLY_GATE_MIN_AGE`（默认 `3`）：② 的最短存活秒。调大更保守（更不容易误判，但真门刚起的那几秒可能被漏），
  调小到 `0` = 不设门槛（等于只看形状，误判面会回来）。
- `ZERG_NIGHTLY_GATE_NOLOCK_AGE`（默认 `10`）：③ 的门槛，且**永远 ≥ 上一条**（调小会被自动夹到上一条）。

**已知窗口（如实写）**：③ 那种 fail-open 形态下，门**刚开始跑的头 10 秒**还不满足「自证 ≥10s」⇒
这 10 秒里起夜跑会与它并行（两边都不持锁，所以谁也拦不住谁）。正常机器上锁目录是可写的，
门脚本一定先落锁 ⇒ 走 ①，没有这个窗口。要把窗口压到最小可以调小 `ZERG_NIGHTLY_GATE_NOLOCK_AGE`
（代价是「恰好长得像门的一拍扫描」更容易被认成门）。

**✗ 别做的事**：把进程表这条判据整个删掉。锁目录不可写时门脚本 fail-open（锁文件根本不会生成），
那一瞬间只有进程表挡得住叠跑 —— 验收报告给过这条反证，③ 就是给这条路留的窄门。

## 5. 日志布局（全部在仓外，不往工作树写任何件）

```
~/.zerg/state/nightly/
├── last-result.txt                     最近一次的 NIGHTLY_RESULT=… 末行（给看门狗/告警读）
└── 20261028/
    ├── 030000-12345-01-gates.log       第 1 步全量门输出（门脚本自己的 --outdir 在 gates-030000-12345/）
    ├── 030000-12345-02-core-go-test.log
    ├── 030000-12345-03-agent-go-test.log
    ├── 030000-12345-run.log            本次头部（时间/host/HEAD/脏件数/go 版本/锁路径）+ 每步 rc 与耗时
    └── steps.tsv                       每步一行，追加：run_id · step · rc · seconds · log · note
```

- `run_id` = `HHMMSS-<pid>`：同一天跑多趟互不覆盖；同一秒起两趟也不会串趟（`steps.tsv` 靠它结账）。
- 失败数**从 `steps.tsv` 数出来**（`awk` 数 `rc!=0` 的行），不在内存里累加 —— 这是仓里
  「子壳里自增的计数器」假绿事故的反面写法。
- `SECONDS` 用秒级整数（`date +%s` 前后差），不追求毫秒。

## 6. 落地状态：两处「既有文件」的改动**已同批登记**（原「待办」口径已作废）

> 本节原文写的是「落地后门①（`check-gate-coverage`）会红，但那两处都在既有文件里 ⇒ 受『只新增、不改既有』
> 约束，**没做**」。**该口径已过期**：两处已在 2026-10-27 同批落盘，`git status` 里
> `scripts/gates/gate-coverage.config.json` 是 `M`（未提交，须与本批两件同批提交）。

已登记的两处，逐字指出位置：

1. **`scripts/gates/gate-coverage.config.json:118-122`** —— `whitelist.scripts` 里已有本件一条
   `{"path": "scripts/nightly-gate.sh", "date": "2026-10-27", "reason": "A 类·夜间全量门调度件…"}`。
   为什么只能进**第二档白名单**（而不是 `add_step`）：挂 `add_step` ＝**每次提交**都真跑一遍全量门 + 两棵 module
   全测（小时级 ⇒ 门禁反向危害）；且本件跑前要探**同一把**门实例锁 ⇒ 被父门在锁内调用就是**自锁**，
   等满 `ZERG_NIGHTLY_WAIT_MAX` 后记 `rc=75` 恒红。
2. **同文件 `:39` 的 `_scan_note`** —— 现值句已从「`scripts/*.sh` 实测 0 件 / 11 条空桶」改成「**10 条实测 0 件**」，
   并写明「本批新建的 `scripts/nightly-gate.sh` 就落在顶层」。该句要求与本门机侧读数**双向对拍**（分家 ⇒ rc=1）。

⚠ **本批没有跑门**（跑全量门要小时级且会取实例锁，见验收报告边界）⇒ 上面是「登记已落盘」，不是「门①已回绿」的实测。
门① 的复跑与前两个门步的联动口径，由下一次真跑/门自己承担。

仍有一条**已知遗留**（不在 config 的豁免面里，本批未动）：`check-wired-scripts` 的断言 B 按「命令位引用」判死件，
而本件的真调度方在**仓外** plist ⇒ 命令位 `refs=0`。该门的白名单表在 Go 源
`core/cmd/zerg/check_wired_scripts.go`（**不是** config），处置另案；本 README 入库后作为已跟踪文本件
出现 `scripts/nightly-gate.sh` 字样，只对断言 B 的「文本点名」那一路构成引用，命令位那一路仍需单独处置。

## 7. 安装（LaunchAgent · 本批**不安装**，只给文本）

落盘路径：`~/Library/LaunchAgents/com.zerg.nightly-gate.plist`（**仓外**）。

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>com.zerg.nightly-gate</string>
	<key>ProgramArguments</key>
	<array>
		<string>/bin/bash</string>
		<string>/Volumes/AHZ/00 项目/模型类/Zerg/scripts/nightly-gate.sh</string>
	</array>
	<key>WorkingDirectory</key>
	<string>/Volumes/AHZ/00 项目/模型类/Zerg</string>
	<!-- 每夜 06:00（本地时区）。StartCalendarInterval 比 StartInterval 准：睡醒/开机后补跑一次，不会漂 -->
	<key>StartCalendarInterval</key>
	<dict>
		<key>Hour</key>
		<integer>6</integer>
		<key>Minute</key>
		<integer>0</integer>
	</dict>
	<key>RunAtLoad</key>
	<false/>
	<!-- ★ launchd 的 PATH 只有 /usr/bin:/bin:/usr/sbin:/sbin：不给这段，`go` 与 `zerg` 都找不到
	     （脚本会 rc=2 前置缺件退出，不会静默假绿）。

	     PATH 三段都要，缺一即红：
	       ① <仓内>/bin          —— 门步里**大量裸调 `zerg`**（precommit-gates.sh 的 add_step 命令串是裸名，
	                                `scripts/gates/precommit-gates.sh:2414-2417`）⇒ 靠 `~/.local/bin/zerg` 那个
	                                符号链接也能解析，但那是**易碎依赖**：链接被删/改指向旧件 ⇒ 门步成片 127。
	                                所以仓内 bin 直接排在**最前**，优先取仓内当批制品。
	       ② /opt/homebrew/bin   —— `go`（Apple Silicon 上的 homebrew 前缀）。
	       ③ /Users/ms01/.local/bin /usr/bin /bin /usr/sbin /sbin —— 其余工具与链接兜底。 -->
	<key>EnvironmentVariables</key>
	<dict>
		<key>PATH</key>
		<string>/Volumes/AHZ/00 项目/模型类/Zerg/bin:/opt/homebrew/bin:/Users/ms01/.local/bin:/usr/bin:/bin:/usr/sbin:/sbin</string>
		<key>HOME</key>
		<string>/Users/ms01</string>
		<!-- ★ 单步超时：默认 1800s 是按两个 `go test` 步量的；第 1 步（全量门，135 步）真仓上**小时级**
		     ⇒ 夜跑必须给大值，否则第一夜就把门步判成超时红（note=timeout(14400s) 一眼可辨，不会假绿）。 -->
		<key>ZERG_NIGHTLY_STEP_TIMEOUT</key>
		<string>14400</string>
	</dict>
	<!-- 只有 NIGHTLY_RESULT / NIGHTLY_SUMMARY 这几行会进这里（脚本自身不刷屏） -->
	<key>StandardOutPath</key>
	<string>/Users/ms01/.zerg/state/nightly.launchd.log</string>
	<key>StandardErrorPath</key>
	<string>/Users/ms01/.zerg/state/nightly.launchd.log</string>
	<!-- 别让 launchd 在断电/长睡后堆一串补跑 -->
	<key>ThrottleInterval</key>
	<integer>300</integer>
</dict>
</plist>
```

安装步骤（**未执行**，等拍板）：

```bash
mkdir -p ~/.zerg/state
# 1) 把上面的 plist 存成 ~/Library/LaunchAgents/com.zerg.nightly-gate.plist
# 2) 校验 plist 语法（不装也能验）
plutil -lint ~/Library/LaunchAgents/com.zerg.nightly-gate.plist
# 3) 装载（现代写法；macOS 26 上 launchctl load 仍可用但已不建议）
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/com.zerg.nightly-gate.plist
# 4) 立刻试跑一次（不等到 06:00）
launchctl kickstart -k gui/$(id -u)/com.zerg.nightly-gate
# 5) 看结果：末行即判据
tail -3 ~/.zerg/state/nightly.launchd.log
cat ~/.zerg/state/nightly/$(date +%Y%m%d)/steps.tsv
# 卸载
launchctl bootout gui/$(id -u)/com.zerg.nightly-gate
```

⚠ 前置：`/Volumes/AHZ` 是外置卷。卷没挂时脚本会 `rc=2`（缺 `core/go.mod` 等前置）而**不是**假绿；
若机器夜里会休眠到卷卸载，请在 plist 前面加一层 `scripts/ops/volume-ready-exec.sh` 形态的就绪等待器
（既有件，本批不动它），或把 `StartCalendarInterval` 挪到卷确定在线的时段。

## 8. 本批的验证记录（真跑，不是推测）

1. `bash -n scripts/nightly-gate.sh` ⇒ `rc=0`；另把坏行塞进副本尾部 ⇒ 脚本自己 `rc=90`（语法自检**先于**一切动作）。
2. `--dry-run` ⇒ 打印计划、`rc=0`、**不产生任何目录/文件**（已实测 `state` 目录不存在）。
3. 假仓夹具（stub `precommit-gates.sh` / 真 `go test`）跑遍分支，结果与预期逐条相符：
   全绿 `NIGHTLY_RESULT=OK steps=0/3`（stdout 恰 1 行）· 门红 `FAIL steps=1/3 failed=gates(rc=1)` ·
   两棵 go 红 `FAIL steps=2/3` · 锁在飞且等满 ⇒ `gates(rc=75)`（`seconds` = 真实等待秒数）·
   陈旧锁（`pid` 已死）⇒ 不等、0s 直接跑 · 进程表有**别的**门根 ⇒ 等满 3s 放弃 ·
   门根 3s 后退出 ⇒ 等到空闲后照跑（`✓ 门已空闲（等了 3s）`）· 祖先链里挂着门根 ⇒ **不等自己**（1s 内跑完）·
   门 `rc=2` ⇒ `note=不给结论(rc=2)`（「不给结论」与「红」在结果表里分开标，读日志的人不会去修错地方）·
   未知参数 `rc=2`。
4. **单步超时（2026-10-27 重做夹具，旧读数作废）**：旧记录写的「单步超时 1s（门睡 5s）⇒ `rc=142`」
   用的是 **bash + `sleep`**，天生覆盖不到 `go` 步（见 §2.1 的根因）。现在的读数用**睡 60s 的假 `go`
   二进制**（Go 语义 = 丢弃 `SIGALRM`，且 fork 一个 `/bin/sleep 300` 当儿子）：
   - 上限 2s ⇒ 两个 `go test` 步各 `rc=142` + `note=timeout(2s)`、`seconds=3`、整趟 wall **≈7–8s**；
   - 超时后 `pgrep` 假 go 与其 `/bin/sleep 300` 儿子均为 **0**（探针先做阳性对照：自起一个 `/bin/sleep 300` 能命中，再测残留）；
   - 把父子都改成**拒收 `SIGTERM`** ⇒ 走 `KILL` 分支，整趟 14–16s、残留 **0**；
   - 反证：让假 go 自己 `exit 142`（非超时）⇒ `note` 列为**空**，没被误标成超时；
   - `ZERG_NIGHTLY_STEP_TIMEOUT=0` ⇒ 关掉护栏，`NIGHTLY_RESULT=OK`（旧行为仍可用）。
5. 真仓单步验形：`bash scripts/gates/precommit-gates.sh --step 'gofmt -l core' --only-step --outdir <仓外目录>`
   ⇒ `rc=0`，日志落 `<仓外目录>/gates-<ts>/`（证明第 1 步的命令形态 + 仓外 `--outdir` 都被真门接受）。
6. **未做**：整趟真跑（全量门 + 两棵 `go test ./...`）—— 耗时以小时计，不在本批验证范围内；
   首次装机请用 §7 第 4 步 `kickstart` 手工验一趟。
7. **等锁探针的三层收窄（2026-10-27 · D6）**：修前实测被无关进程白等 **30s / 31s / 120s** 三次。
   逐档读数（假仓夹具 + 真噪声进程，`WAIT_MAX=8 POLL=1`，旧版=修前字节 / 新版=修后字节）：
   - 噪声 = `tail -f …precommit-gates.sh.log`：旧版**白等 8s 后门步记 75**，新版 **0 等、`rc=0`**；
   - 噪声 = 编辑器 `vim` 打开该件、`grep` 扫日志、`pkill -f precommit-gates`、以及**自己那条
     `ps | grep` 命令行**：旧版全部判「在飞」，新版全部判「空闲」；
   - 噪声 = 同仓同形的干跑档 `bash …precommit-gates.sh --list`（桩故意睡 20s）：旧版白等 8s → 75，
     新版 0 等 → `rc=0`；
   - 负控（真门在跑 ⇒ 必须等）：真门持锁时等满它（15s 的门等了 14s）；持锁者中途退出 ⇒ 等 9s 后**立即**继续；
     fail-open（无锁件、门已跑 ≥10s）⇒ 等待并在其退出后立刻继续；
   - 负控（不该等的锁）：残留锁件 + 已被复用的旧 pid ⇒ 旧版白等 8s → 75，新版 **0 等**；
     锁件写着 `pid: 0` ⇒ 旧版判「在飞」（`kill -0 0` 打自己的进程组恒成功），新版判空闲；
   - 原四趟夹具（全绿 / 一步红 / 门 `rc=2` / 等锁满 3s → `75 seconds=3`）读数与修前**逐条相同**。
8. **失败通知（O8 · 2026-11-05）**：`bash -n` ⇒ `rc=0`；`--self-test` ⇒ `SELFTEST=PASS 通过 12 条`、`rc=0`
   （红档：通知 1 次 + 字段齐 + `last-result` 已落 `FAIL steps=2/3`；绿档：0 次 + stderr 无 `🔔`）；
   变异负控（把「只在红时通知」改成恒通知）⇒ 该自检 `rc=1` 并点名两条（绿档计数 / 绿档 stderr）⇒ 判据有牙；
   `--notify-test` 本机读数 ⇒ `channel=osascript`、`NOTIFY_TEST=OK`、`rc=0`（`terminal-notifier` 未装，自动落到 ②）；
   把 `osascript` 换成「恒 `exit 1`」的桩再跑 ⇒ `channel=file`，`~/Library/Logs/zerg-nightly-gate-FAIL.txt`
   实得一行（时间/标题/正文 tab 分隔）⇒ 第三档兜底也验过。
