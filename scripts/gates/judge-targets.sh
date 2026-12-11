#!/usr/bin/env bash
# =============================================================================
# judge-targets.sh — 旧件对拍靶（judge-targets）· 阶段 1
# -----------------------------------------------------------------------------
# 设计稿逐字依据：`设计-旧件对拍靶-v0.1-20261003.md`
#   §2.1 靶形状 / §2.2 两条命令 / §2.3 只留什么 / §4.2 overlay 件数与诚实边界 /
#   §8ter 七条硬前置 / §5 样板验收（GAP-20261003-01 · 785bf66e ⇒ 断言 7 条）。
#
# ★ 红线（设计稿 §8-4 / §9）：靶**只作取证** —— 供「改前读数」取证用；
#   ✗ 禁用于改判据 · ✗ 禁把它当「绿色标准」去放宽判据 · ✗ 不进公开面。
# ★ 取件一律 `git show <commit>:<路径>`（✗ 不依赖工作树干净态 · 设计稿 §8-5）。
# ★ 路径一律以**仓库根**推算（脚本位 = <仓根>/scripts/gates/judge-targets.sh ⇒ 上两级）。
# ★ 靶目录 = <ZERG_TARGET_ROOT>/<判据名>/<commit8>-<件sha16>/（天然幂等 · 并发只多不坏 · §8-6）。
# ★ 只留 `src/`(源件) + `overlay.json` + `manifest.tsv`；**默认不留构建产物**（前置⑥ · §2.3）。
#
# ── §8ter 七条硬前置（逐条落点见各行注释）────────────────────────────────────
#   ① run 默认隔离 ZERG_STATE_DIR 到靶自己的临时目录（✗ 旧件不碰真状态）      → cmd_run
#   ② PATH 只注入**子进程 env**、✗ 不 export 给调用者；跑完校验 which zerg 还原  → cmd_run
#   ③ 登记面同批补（门76 分母 / 面② / 面③④⑤）—— 落仓本批随动，见文件末「落仓随动」段
#   ④ 靶注入 env 统一 `ZERG_TARGET_*` 前缀（唯一例外 = CLI 既有 ZERG_STATE_DIR，见①）→ cmd_run
#   ⑤ manifest.tsv 含 `dirty?` 列（＋ wt_vs_commit? 作 #12 的第二读）          → write_manifest
#   ⑥ 默认只留源件 + manifest（/overlay.json）、不留构建产物                 → cmd_build / cmd_run
#   ⑦ 跑通 §5 样板（--self-test 的正控逐字断言 = 785bf66e ⇒ 断言 7 条）        → cmd_selftest
#
# ── env 命名空间（§8bis-10）────────────────────────────────────────────────
#   靶**新增**的环境变量一律走 `ZERG_TARGET_*`：
#     ZERG_TARGET_ROOT   靶库根（缺省 /var/tmp/zerg-judge-targets）· 亦是本脚本的配置旋钮
#     ZERG_TARGET_REPO   仓根覆盖（缺省以脚本位推算）
#     ZERG_TARGET_GO     go 可执行名（缺省 go）
#     ZERG_TARGET_JUDGE / _COMMIT / _SHA16 / _RUN_DIR —— 跑时注入给子进程的靶身份注解
#   ★ 唯一**非** ZERG_TARGET_ 前缀的注入项 = `ZERG_STATE_DIR`：它是 CLI 既有变量，
#     前置① 要求把它隔离掉（✗ 不在靶命名空间里另造一个，否则隔离不了真状态）。
#   ★ PATH = 子进程专用（前置②）。
#
# ── 用法 ────────────────────────────────────────────────────────────────────
#   judge-targets.sh build <判据名> <commit> [--with-bin] [--quiet]
#   judge-targets.sh run   <判据名> <commit> -- <zerg 子命令…>
#   judge-targets.sh --self-test
#
# ── 退码（三档 · 与判据同口径）──────────────────────────────────────────────
#   0 = 成         1 = 判负（件找不到 / 构建失败）
#   2 = 用法错 / 提交不存在 / 靶未建（**不给结论** —— ✗ 不猜、✗ 不假绿）
#
# ── 阶段 1 边界（诚实 · §4.2）───────────────────────────────────────────────
#   · 只支持「已 Go 真搬」的判据件（`core/cmd/zerg/<判据名去横线>.go`）。纯脚本判据件
#     （scripts/**.py|.sh）本阶段只建「源件 + 清单」，run 不支持（脚本件旧版运行需另一套
#     机制，留待阶段 2）。
#   · **单件 overlay 重建 ≠ 当时全量重建**：manifest 记 `overlay_count`；账里必须逐字标注
#     「单件重建 / N 件重建（逐件列出）」。行为若依赖同期其他源件，读数**可能不真代表当时行为**。
# =============================================================================
set -u

PROG="judge-targets"
SELF="$0"
# 仓根：以脚本位推算（scripts/gates/judge-targets.sh → 上两级）
SELF_DIR="$(cd "$(dirname "$SELF")" >/dev/null 2>&1 && pwd || printf '')"
DEFAULT_REPO="$(cd "$SELF_DIR/../.." >/dev/null 2>&1 && pwd || printf '')"

# 每次调用时在 cmd_ 函数里按当前 env 重算（自检会用 `ZERG_TARGET_ROOT=… cmd_build` 覆盖）
REPO_ROOT="${ZERG_TARGET_REPO:-$DEFAULT_REPO}"
TARGET_ROOT="${ZERG_TARGET_ROOT:-/var/tmp/zerg-judge-targets}"
GO_BIN="${ZERG_TARGET_GO:-go}"

# §5 样板（验收）钉死：从靶库复现的改前读数
KNOWN_JUDGE="check-signature-identity"
KNOWN_COMMIT="785bf66e"
KNOWN_READING="自检结论: 全过（断言 7 条 · 失败 0 条）"

say()  { printf '%s\n' "$*"; }
info() { printf '%s: %s\n' "$PROG" "$*" >&2; }
warn() { printf '%s: %s\n' "$PROG" "$*" >&2; }

usage() {
  say "judge-targets.sh — 旧件对拍靶（阶段 1 · 只作取证）"
  say "用法:"
  say "  $PROG build <判据名> <commit> [--with-bin] [--quiet]   # 取件 + 写 overlay/manifest"
  say "  $PROG run   <判据名> <commit> -- <zerg 子命令…>        # 重建旧版 CLI（以 zerg 名前置 PATH）跑子命令"
  say "  $PROG --self-test                                     # 正控（已知靶必成）+ 负控（无此提交必红）"
  say "配置旋钮（env · 统一 ZERG_TARGET_* 前缀）: ZERG_TARGET_ROOT(缺省 /var/tmp/zerg-judge-targets) · ZERG_TARGET_REPO · ZERG_TARGET_GO"
}

hash_stream() { if command -v shasum >/dev/null 2>&1; then shasum -a 256 | cut -c1-16; else sha256sum | cut -c1-16; fi; }
hash_file()   { if command -v shasum >/dev/null 2>&1; then shasum -a 256 "$1" | cut -c1-16; else sha256sum "$1" | cut -c1-16; fi; }
git_ro()      { git -C "$REPO_ROOT" "$@"; }

# ── 靶元数据（全局 · write_manifest 消费）────────────────────────────────────
M_NAME=""; M_FULL=""; M_SHORT8=""; M_SHA16=""; M_PIECE=""; M_KIND=""
M_DIRTY=""; M_WTVSC=""; M_OVERLAY=""; M_TDIR=""

# ── 账里「引用它的账号」（best-effort · 只读真源 · 设计稿 §2.1）───────────────
accounts_for() {
  local name="$1" led ids
  led="${ZERG_STATE_DIR:-$HOME/.zerg}/state/zerg-cli-gaps.jsonl"
  [ -r "$led" ] || { printf '%s' "-"; return; }
  ids="$(grep -F -- "$name" "$led" 2>/dev/null | grep -o '"id": *"[^"]*"' | grep -o 'GAP-[0-9][0-9]*-[0-9][0-9]*' | sort -u | paste -sd, -)"
  if [ -n "$ids" ]; then printf '%s' "$ids"; else printf '%s' "-"; fi
}

# ── manifest 写面（前置⑤/⑥ · §2.1 列面 + §4.2 overlay 件数 + #12 dirty?）──────
write_manifest() {
  local asrt="$1" bcmd fcmd acct
  [ -n "$M_TDIR" ] && [ -n "$M_NAME" ] || return 1
  if [ "$M_KIND" = "go" ]; then
    bcmd="cd '$REPO_ROOT/core' && $GO_BIN build -overlay='$M_TDIR/overlay.json' -o '$M_TDIR/bin/zerg' ./cmd/zerg"
  else
    bcmd="-（脚本件：阶段1 不重建 CLI）"
  fi
  fcmd="git -C '$REPO_ROOT' show $M_FULL:$M_PIECE"
  acct="$(accounts_for "$M_NAME")"
  # dirty?      = 工作树该件有未提交改动（git status porcelain 非空）= #12「件是否已提交」
  # wt_vs_commit? = 工作树该件与本次 commit 版逐字不同（旧靶此列常为 1 —— 件后来已改）
  {
    printf '# schema=judge-target/1 · %s（旧件对拍靶 · 只作取证 · ✗ 不改判据）\n' "$PROG"
    printf '# judge\tcommit\tsha16\tpiece\tkind\tdirty?\twt_vs_commit?\toverlay_count\tselftest_assertions\tbuild_cmd\tfetch_cmd\taccounts\n'
    printf '%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n' \
      "$M_NAME" "$M_FULL" "$M_SHA16" "$M_PIECE" "$M_KIND" \
      "$M_DIRTY" "$M_WTVSC" "$M_OVERLAY" "$asrt" "$bcmd" "$fcmd" "$acct"
  } > "$M_TDIR/manifest.tsv"
}

# ── 件解析：判据名 ⇒ 该 commit 上的源件路径（go 真搬优先；否则 scripts 件）─────
resolve_piece() {
  local name="$1" commit="$2" full gofile hit
  full="$(git_ro rev-parse --verify --quiet "${commit}^{commit}" 2>/dev/null || printf '')"
  if [ -z "$full" ]; then warn "提交不存在（或不是 commit）：${commit}（✗ 不猜）"; return 2; fi
  M_NAME="$name"; M_FULL="$full"; M_SHORT8="$(printf '%s' "$full" | cut -c1-8)"
  M_PIECE=""; M_KIND=""
  gofile="core/cmd/zerg/$(printf '%s' "$name" | tr '-' '_').go"
  if git_ro cat-file -e "${full}:${gofile}" 2>/dev/null; then
    M_PIECE="$gofile"; M_KIND="go"
  else
    hit="$(git_ro ls-tree -r --name-only "$full" -- scripts 2>/dev/null | grep -E "^scripts/.*/${name}\.(py|sh)$" | head -n 1 || printf '')"
    if [ -n "$hit" ]; then M_PIECE="$hit"; M_KIND="script"; fi
  fi
  if [ -z "$M_PIECE" ]; then
    warn "判据件找不到（既非 core/cmd/zerg/$(printf '%s' "$name" | tr '-' '_').go，scripts/ 下也无 ${name}.py|.sh）⇒ 判负"
    return 1
  fi
  M_SHA16="$(git_ro show "${full}:${M_PIECE}" | hash_stream)"
  return 0
}

# ── overlay 现写（用**当前**仓根 → 靶可移植）────────────────────────────────
write_overlay() {
  local td="$1" piece="$2" out="$3" base
  base="$(basename "$piece")"
  [ -f "$td/src/$base" ] || return 1
  {
    printf '{\n  "Replace": {\n'
    printf '    "%s": "%s"\n' "$REPO_ROOT/$piece" "$td/src/$base"
    printf '  }\n}\n'
  } > "$out"
}

build_bin_to() {
  local td="$1"
  [ "$M_KIND" = "go" ] || { warn "非 Go 判据件：阶段1 不重建 CLI"; return 2; }
  mkdir -p "$td/bin" || return 1
  ( cd "$REPO_ROOT/core" && "$GO_BIN" build -overlay="$td/overlay.json" -o "$td/bin/zerg" ./cmd/zerg )
  local r=$?
  if [ $r -ne 0 ]; then warn "重建失败（rc=${r}）· overlay=$td/overlay.json"; return 1; fi
  return 0
}

# =============================================================================
# build <判据名> <commit> [--with-bin] [--quiet]
# =============================================================================
cmd_build() {
  REPO_ROOT="${ZERG_TARGET_REPO:-$DEFAULT_REPO}"
  TARGET_ROOT="${ZERG_TARGET_ROOT:-/var/tmp/zerg-judge-targets}"
  GO_BIN="${ZERG_TARGET_GO:-go}"
  local name="${1:-}" commit="${2:-}" withbin=0 quiet=0
  if [ -z "$name" ] || [ -z "$commit" ]; then
    warn "build 用法: $PROG build <判据名> <commit> [--with-bin] [--quiet]"; return 2
  fi
  shift 2
  while [ $# -gt 0 ]; do
    case "$1" in
      --with-bin) withbin=1 ;;
      --quiet|-q) quiet=1 ;;
      *) warn "build 未知参数：$1"; return 2 ;;
    esac
    shift
  done
  if [ -z "$REPO_ROOT" ] || [ ! -d "$REPO_ROOT" ]; then warn "仓库根不存在：$REPO_ROOT"; return 2; fi

  resolve_piece "$name" "$commit"; local rr=$?
  [ $rr -eq 0 ] || return $rr

  M_TDIR="$TARGET_ROOT/$name/${M_SHORT8}-${M_SHA16}"
  local base; base="$(basename "$M_PIECE")"
  mkdir -p "$M_TDIR/src" || { warn "建靶目录失败：$M_TDIR"; return 1; }
  # 取件：git show（✗ 不依赖工作树 · §8-5）
  git_ro show "${M_FULL}:${M_PIECE}" > "$M_TDIR/src/$base" || { warn "取件失败：$M_PIECE@$M_SHORT8"; return 1; }
  write_overlay "$M_TDIR" "$M_PIECE" "$M_TDIR/overlay.json" || { warn "写 overlay.json 失败"; return 1; }

  # dirty? / wt_vs_commit?（#12）
  local wt="$REPO_ROOT/$M_PIECE" wt16=absent
  [ -f "$wt" ] && wt16="$(hash_file "$wt")"
  if [ "$wt16" = "$M_SHA16" ]; then M_WTVSC=0; else M_WTVSC=1; fi
  if [ -n "$(git_ro status --porcelain -- "$M_PIECE" 2>/dev/null || printf '')" ]; then M_DIRTY=1; else M_DIRTY=0; fi
  if [ "$M_KIND" = "go" ]; then M_OVERLAY=1; else M_OVERLAY=0; fi
  # 重建时保留已捕获的断言数（若此靶曾 run 过 ⇒ 不把已知读数倒退回 '?'）
  local asrt="?"
  if [ -r "$M_TDIR/manifest.tsv" ]; then
    local prev; prev="$(grep -v '^#' "$M_TDIR/manifest.tsv" | tail -n 1 | cut -f9)"
    case "$prev" in ''|'?') ;; *) asrt="$prev" ;; esac
  fi
  write_manifest "$asrt" || { warn "写 manifest.tsv 失败"; return 1; }

  if [ $withbin -eq 1 ]; then
    if [ "$M_KIND" = "go" ]; then build_bin_to "$M_TDIR" || return 1; fi
  fi
  if [ $quiet -eq 0 ]; then
    info "靶已建：$M_TDIR"
    info "  件=${M_PIECE}（${M_KIND}）· sha16=$M_SHA16 · commit=${M_SHORT8} · dirty?=$M_DIRTY · wt_vs_commit?=$M_WTVSC · overlay=$M_OVERLAY 件"
  fi
  return 0
}

# =============================================================================
# run <判据名> <commit> -- <zerg 子命令…>
# =============================================================================
cmd_run() {
  REPO_ROOT="${ZERG_TARGET_REPO:-$DEFAULT_REPO}"
  TARGET_ROOT="${ZERG_TARGET_ROOT:-/var/tmp/zerg-judge-targets}"
  GO_BIN="${ZERG_TARGET_GO:-go}"
  local name="${1:-}" commit="${2:-}"
  if [ -z "$name" ] || [ -z "$commit" ]; then
    warn "run 用法: $PROG run <判据名> <commit> -- <zerg 子命令…>"; return 2
  fi
  shift 2
  if [ "${1:-}" != "--" ]; then warn "run 缺分隔符 --（其后给 zerg 子命令）"; return 2; fi
  shift
  if [ $# -eq 0 ]; then warn "run 没给 zerg 子命令"; return 2; fi
  # 前置：首词必须是 zerg（⇒ 读数只是正门读数 · §2.2）
  if [ "$(basename "$1")" != "zerg" ]; then
    warn "子命令首词必须是 zerg（收到 $(basename "$1")）⇒ 否则读数不是正门读数（✗ 禁改名 zerg-old）"; return 2
  fi

  local full short8 tdir d
  full="$(git_ro rev-parse --verify --quiet "${commit}^{commit}" 2>/dev/null || printf '')"
  [ -n "$full" ] || { warn "提交不存在：$commit"; return 2; }
  short8="$(printf '%s' "$full" | cut -c1-8)"
  tdir=""
  for d in "$TARGET_ROOT/$name/$short8"-*; do [ -d "$d" ] && { tdir="$d"; break; }; done
  [ -n "$tdir" ] || { warn "靶未建：先跑 $PROG build $name $commit"; return 2; }
  local man="$tdir/manifest.tsv"
  [ -r "$man" ] || { warn "靶缺 manifest.tsv：$man"; return 2; }

  local row; row="$(grep -v '^#' "$man" | tail -n 1)"
  M_TDIR="$tdir"
  M_NAME="$(printf '%s' "$row" | cut -f1)"
  M_FULL="$(printf '%s' "$row" | cut -f2)"
  M_SHA16="$(printf '%s' "$row" | cut -f3)"
  M_PIECE="$(printf '%s' "$row" | cut -f4)"
  M_KIND="$(printf '%s' "$row" | cut -f5)"
  M_DIRTY="$(printf '%s' "$row" | cut -f6)"
  M_WTVSC="$(printf '%s' "$row" | cut -f7)"
  M_OVERLAY="$(printf '%s' "$row" | cut -f8)"
  if [ "$M_KIND" != "go" ]; then
    warn "阶段1 只支持 Go 判据件；本靶 kind=$M_KIND ⇒ run 不支持（源件+清单已留）"; return 2
  fi

  local rundir rbin
  rundir="$(mktemp -d "${TMPDIR:-/var/tmp}/zerg-target-run.XXXXXX" 2>/dev/null || printf '')"
  [ -n "$rundir" ] || { warn "mktemp 失败"; return 1; }
  rbin="$rundir/bin"; mkdir -p "$rbin"
  # ⑥：优先复用靶内**显式**留的产物；否则现建到临时目录（默认不留产物）
  if [ -x "$tdir/bin/zerg" ]; then
    cp "$tdir/bin/zerg" "$rbin/zerg" || { warn "拷贝靶产物失败"; rm -rf "$rundir"; return 1; }
  else
    write_overlay "$tdir" "$M_PIECE" "$rundir/overlay.json" || { warn "写 overlay 失败"; rm -rf "$rundir"; return 1; }
    if ! ( cd "$REPO_ROOT/core" && "$GO_BIN" build -overlay="$rundir/overlay.json" -o "$rbin/zerg" ./cmd/zerg ); then
      warn "重建失败（overlay=$rundir/overlay.json）"; rm -rf "$rundir"; return 1
    fi
  fi

  # ① 状态隔离：ZERG_STATE_DIR ⇒ 靶自己的临时目录（✗ 旧件不碰真状态）
  local state="$rundir/state"; mkdir -p "$state"
  # ② 记跑前 which zerg（跑后校验还原）
  local pre post; pre="$(command -v zerg 2>/dev/null || printf '')"

  info "靶运行：judge=$M_NAME@${short8}（sha16=$M_SHA16 · kind=${M_KIND}）"
  info "  ① 隔离状态：ZERG_STATE_DIR=${state}（✗ 旧件不碰真状态）"
  info "  ② PATH 只注入子进程 env：前置 ${rbin}（✗ 不 export 给调用者）"
  info "  子进程 CWD=${REPO_ROOT}（正门 CLI 从 CWD 认仓根 ⇒ 固定到仓根，不依赖调用者 cwd）"

  # ④ 注入统一 ZERG_TARGET_* 前缀；② PATH 只在本子进程 env；子进程 CWD 固定到仓根
  local out rc
  out="$( cd "$REPO_ROOT" && env \
      PATH="$rbin:$PATH" \
      ZERG_STATE_DIR="$state" \
      ZERG_TARGET_ROOT="$TARGET_ROOT" \
      ZERG_TARGET_JUDGE="$M_NAME" \
      ZERG_TARGET_COMMIT="$M_FULL" \
      ZERG_TARGET_SHA16="$M_SHA16" \
      ZERG_TARGET_RUN_DIR="$rundir" \
      "$@" 2>&1 )"
  rc=$?
  printf '%s\n' "$out"

  # ② 校验 which zerg 已还原
  post="$(command -v zerg 2>/dev/null || printf '')"
  if [ "$pre" != "$post" ]; then
    warn "PATH 泄漏：跑后 which zerg 变了（'${pre:-（无）}' → '${post:-（无）}'）"; rm -rf "$rundir"; return 2
  fi
  info "② PATH 还原校验：✓ which zerg 未变（${pre:-（未安装）}）"
  info "读数回执：cmd=$* · rc=$rc · 靶=$M_NAME@$short8"

  # 回填断言数（design §2.1：manifest 记该版自检断言数）
  local n; n="$(printf '%s\n' "$out" | grep -o '断言 [0-9][0-9]* 条' | head -n 1 | grep -o '[0-9][0-9]*' || printf '')"
  if [ -n "$n" ]; then write_manifest "$n"; fi

  rm -rf "$rundir"
  return $rc
}

# =============================================================================
# --self-test（前置③/⑦ · 正控 build+run 已知靶必成；负控 无此提交 ⇒ 必红）
# =============================================================================
cmd_selftest() {
  REPO_ROOT="${ZERG_TARGET_REPO:-$DEFAULT_REPO}"
  GO_BIN="${ZERG_TARGET_GO:-go}"
  local scratch fails=0 out rc
  scratch="$(mktemp -d "${TMPDIR:-/var/tmp}/zerg-target-selftest.XXXXXX" 2>/dev/null || printf '')"
  [ -n "$scratch" ] || { warn "mktemp 失败"; return 1; }
  say "== $PROG --self-test（正控 + 负控 · 隔离根：$scratch · 不碰真靶库/真状态）=="

  # 正控①：build 已知靶 ⇒ rc=0（在隔离根里跑，不污染真靶库）
  if ZERG_TARGET_ROOT="$scratch" cmd_build "$KNOWN_JUDGE" "$KNOWN_COMMIT" --quiet; then
    say "  ✓ 正控① build $KNOWN_JUDGE $KNOWN_COMMIT ⇒ rc=0"
  else
    say "  ✗ 正控① build 失败"; fails=$((fails+1))
  fi

  # 正控②③：run 已知靶 ⇒ 读数逐字含 §5 改前读数
  out="$(ZERG_TARGET_ROOT="$scratch" cmd_run "$KNOWN_JUDGE" "$KNOWN_COMMIT" -- zerg gate check "$KNOWN_JUDGE" --self-test 2>&1)"
  rc=$?
  if [ $rc -eq 0 ]; then say "  ✓ 正控② run -- zerg gate check $KNOWN_JUDGE --self-test ⇒ rc=0"
  else say "  ✗ 正控② run ⇒ rc=$rc"; fails=$((fails+1)); fi
  if printf '%s\n' "$out" | grep -Fq -- "$KNOWN_READING"; then
    say "  ✓ 正控③ 读数逐字含「${KNOWN_READING}」"
  else
    say "  ✗ 正控③ 读数不含预期（实读末行：$(printf '%s\n' "$out" | tail -n 1)）"; fails=$((fails+1))
  fi
  # 正控④：PATH 还原（防 #8 回归）
  if printf '%s\n' "$out" | grep -Fq "PATH 还原校验：✓"; then
    say "  ✓ 正控④ which zerg 已还原（PATH 未泄漏给调用者）"
  else
    say "  ✗ 正控④ 未见 PATH 还原校验"; fails=$((fails+1))
  fi

  # 负控①：不存在的 commit ⇒ build 必红
  if ZERG_TARGET_ROOT="$scratch" cmd_build "$KNOWN_JUDGE" "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef" --quiet 2>/dev/null; then
    say "  ✗ 负控① 不存在的 commit 竟成功（应红）"; fails=$((fails+1))
  else
    say "  ✓ 负控① build <不存在提交> ⇒ rc≠0（必红）"
  fi
  # 负控②：未建靶 run ⇒ 必红
  if ZERG_TARGET_ROOT="$scratch" cmd_run no-such-judge-xyz 785bf66e -- zerg gate check no-such-judge-xyz --self-test 2>/dev/null; then
    say "  ✗ 负控② 未建靶 run 竟成功（应红）"; fails=$((fails+1))
  else
    say "  ✓ 负控② run 未建靶 ⇒ rc≠0（必红）"
  fi

  rm -rf "$scratch"
  if [ $fails -eq 0 ]; then
    say "自检结论: 全过（正控 4 条 · 负控 2 条 · 失败 0 条）"
    return 0
  fi
  say "自检结论: 不过（失败 $fails 条）"
  return 1
}

# =============================================================================
main() {
  local cmd="${1:-}"
  case "$cmd" in
    build)      shift; cmd_build "$@"; exit $? ;;
    run)        shift; cmd_run "$@"; exit $? ;;
    --self-test|self-test|selftest) cmd_selftest; exit $? ;;
    -h|--help|help|"") usage; exit 0 ;;
    *) warn "未知子命令：${cmd}（可：build / run / --self-test）"; usage >&2; exit 2 ;;
  esac
}
main "$@"

# =============================================================================
# 落仓随动（前置③ · 落 `scripts/gates/judge-targets.sh` 时**同批**补 —— 设计稿 §8bis #9）
# 本脚本是 scripts/gates/ 面下的新 .sh 件 ⇒ 进门76 分母，需六面随动（✗ 不手抄，走正门）：
#   ① 公开标记表   scripts/公开标记.tsv        ：加一行 `scripts/gates/judge-targets.sh<TAB>no<TAB>B 类·开发工具…`
#   ② 干跑登记     门⑩ check-dryrun-semantics  ：本件**不暴露**其语义、正文亦无该 ASCII 串 ⇒ 面② 不适用（落件后跑门⑩确认不在 R1 覆盖）
#   ③ 门①两张真源 scripts/gates/precommit-gates.sh 的 add_step **或** gate-coverage.config.json 的 whitelist.scripts
#                  ⇒ 本件是**写盘开发工具**（写仓外靶库 + go build）⇒ 取 whitelist 档（带 reason + date），✗ 不进步骤表
#   ④ 脚本台账     仓外 `项目文档/*/清单-脚本现状-*.tsv`（生成件）⇒ 走台账生成正门重生成（本单不写）
#   ⑤ 两器排除表   publish/mirror-public-lib.py 的 DROP_EXACT ＋ scripts/build/publish-public.sh 的 EXCLUDES（两条同批）
#   ⑥ 失败文案面   门① 处置文案须指到白名单档（reason+date）—— 与③同批
#   另：judge-registry.json 由 `python3 scripts/gates/check-judge-registry.py --emit` 重生成（判据名录，派生面）
# =============================================================================
