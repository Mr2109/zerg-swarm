#!/usr/bin/env bash
# =============================================================================
# 虫族文档站 · 导出 + 构建（W1 站点骨架 · §8.4④ 形态 B「独立导出树」）
# -----------------------------------------------------------------------------
# 它做什么（四步，全部**在 /tmp 里做**，不改仓、不 git、不发布）：
#   1. 建/复用 venv（/tmp/zerg-site-venv），按 tools/site-requirements.txt 装 pin 版本
#   2. 按 docs/site/mkdocs.yml 的 **nav 即白名单**，把正式面的 md **拷**进导出树
#      （过程档案一条不拷；nav 未列的 md 也不会出现在导出树里）
#   3. `mkdocs build [--strict]`
#   4. 断言：index 语言 == zh、索引含 U+200B（jieba 生效过），并报页数/体积/退码
#
# 为什么是「导出树」而不是 exclude_docs：exclude_docs 把跨面链降成 INFO
#   （不红，但产物里那条 <a href> 仍然写着 ⇒ 读者 404、门禁给绿）。导出树让跨面链
#   **硬失败**。依据 Zerg-docs/调研/调研-文档分块落地-分面与规范.md A2.1/A2.2。
#
# 用法：
#   docs/site/export-and-build.sh              # 构建（跨面链/断链只告警；rc = mkdocs 的 rc）
#   docs/site/export-and-build.sh --strict     # P1 验收形态：WARNING 即失败
#   docs/site/export-and-build.sh --serve      # 构建后起本地服务 127.0.0.1:8000
#   退码：0 全绿 · 1 构建有失败项 · 2 不给结论（缺件 / 空转 / 自检不过）
#
# 仓外取源根（路线 (c) · 2026-09-19「项目文档」二次分家）
# -----------------------------------------------------------------------------
# nav 里那 22 条 `项目文档/现行/**` 的**源**已随二次分家整目录移出工作树
# （`Zerg-docs/项目文档/`，与 Zerg 同级、在工作树之外）。本脚本：
#   ✓ **不动 `mkdocs.yml` 的 nav 一行**（站点页数与 URL 一字不变）
#   ✓ **不改仓内 `docs/` 任何内容**、**不把仓外内容拷进仓内** —— 只在 `/tmp` 的导出树里拼
#   ✓ 逐页取源 = **先仓内 `docs/`、缺则仓外根**；两处都没有 = 缺件 ⇒ 打印缺件路径并 **rc=2**
# 仓外根 = `${ZERG_DOCS_ALT:-$REPO_ROOT/../Zerg-docs}`。公开树 / 别的机器上没有它时，
# 缺的那些页**不许静默降级**（同「缺件即不给结论」A 方案口径：rc=2 ≠ 绿 ≠ 红）。
# =============================================================================
set -uo pipefail

STRICT=0
SERVE=0
for a in "$@"; do
  case "$a" in
    --strict) STRICT=1 ;;
    --serve)  SERVE=1 ;;
    -h|--help) sed -n '2,20p' "$0"; exit 0 ;;
    *) echo "未知参数：${a}（支持 --strict / --serve）" >&2; exit 2 ;;
  esac
done

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
DOCS_SRC="$REPO_ROOT/docs"
DOCS_ALT="${ZERG_DOCS_ALT:-$REPO_ROOT/../Zerg-docs}"   # 仓外取源根（路线 (c)：nav 指向的 项目文档/ 分家后在此）
CONF_SRC="$SCRIPT_DIR/mkdocs.yml"
REQ="$REPO_ROOT/tools/site-requirements.txt"
VENV="${ZERG_SITE_VENV:-/tmp/zerg-site-venv}"
BUILD="${ZERG_SITE_BUILD_DIR:-/tmp/zerg-site-build}"
EXPORT="$BUILD/export"          # 导出树根（mkdocs.yml + docs/ + site/）
LOG="$BUILD/build.log"

fail() { echo "✗ $*" >&2; exit 2; }   # 2 = 不给结论（缺件 / 用法错 / 自检不过）

[ -f "$CONF_SRC" ] || fail "缺配置：$CONF_SRC"
[ -f "$REQ" ]      || fail "缺依赖清单：$REQ"
[ -d "$DOCS_SRC" ] || fail "缺文档源：$DOCS_SRC"

# --- 找 python（venv 用 >=3.8）-----------------------------------------------
PY=""
for c in "${ZERG_PYTHON:-}" /opt/homebrew/bin/python3.13 /opt/homebrew/bin/python3.12 python3; do
  [ -n "$c" ] || continue
  p="$(command -v "$c" 2>/dev/null || true)"
  [ -n "$p" ] || continue
  if "$p" -c 'import sys; raise SystemExit(0 if sys.version_info >= (3,8) else 1)' 2>/dev/null; then PY="$p"; break; fi
done
[ -n "$PY" ] || fail "找不到 python>=3.8（可用 ZERG_PYTHON=/path/to/python3 指定）"

echo "=== 0/4 环境 ==="
echo "仓根     : $REPO_ROOT"
echo "python   : $PY ($("$PY" -V 2>&1))"
echo "venv     : $VENV"
echo "构建目录 : $BUILD"
echo "文档源   : $DOCS_SRC"
if [ -d "$DOCS_ALT" ]; then
  if [ -d "$DOCS_ALT/项目文档" ]; then
    echo "仓外取源 : ${DOCS_ALT}（在位——分家件 项目文档/ 也在）"
  else
    echo "仓外取源 : ${DOCS_ALT}（根在、但 项目文档/ 不在——分家未落盘时走仓内；两侧都缺 ⇒ rc=2）"
  fi
else
  echo "仓外取源 : ${DOCS_ALT}（不存在——公开树/别的机器侧；仓内缺的页会 rc=2）"
fi

# --- 1/4 venv + pin 依赖 ------------------------------------------------------
echo
echo "=== 1/4 venv + pin 依赖（tools/site-requirements.txt）==="
if [ ! -x "$VENV/bin/python" ]; then
  "$PY" -m venv "$VENV" || fail "venv 创建失败（${VENV}）"
fi
"$VENV/bin/python" -m pip install --quiet --disable-pip-version-check --upgrade pip >/dev/null 2>&1
"$VENV/bin/python" -m pip install --quiet --disable-pip-version-check -r "$REQ" \
  || fail "装依赖失败（见 ${REQ}；jieba 装不上 = §9.2 P1 的停手条件）"
echo "venv 实测版本："
"$VENV/bin/python" - <<'PY'
import importlib.metadata as md
for p in ("mkdocs", "mkdocs-material", "mike", "jieba", "pymdown-extensions", "lunr"):
    try:
        print(f"  {p}=={md.version(p)}")
    except Exception as e:
        print(f"  {p}==? ({e})")
PY

# --- 2/4 产出导出树（nav 即白名单）-------------------------------------------
echo
echo "=== 2/4 产出导出树（只拷 nav 列出的正式面）==="
rm -rf "$EXPORT"
mkdir -p "$EXPORT"
cp "$CONF_SRC" "$EXPORT/mkdocs.yml"

"$VENV/bin/python" - "$EXPORT" "$DOCS_SRC" "$DOCS_ALT" <<'PY'
# 三件事：读 nav、按 nav 拷文件（先仓内、缺则仓外取源根）、生成临时首页。任何缺失即 rc=2（不给结论）。
import os, shutil, sys, yaml

export, docs_src, docs_alt = sys.argv[1:4]

def strip_tags(path):
    """把 mkdocs 专有标签换成安全值，好让 yaml.safe_load 能读 nav。只影响本次解析。"""
    out = []
    for line in open(path, encoding="utf-8"):
        s = line.strip()
        if s.startswith("docs_dir:"):
            out.append("docs_dir: docs\n")
        elif s.startswith("site_dir:"):
            out.append("site_dir: site\n")
        elif "!!python/object/apply" in line:
            out.append("      slugify: null\n")
        else:
            out.append(line)
    return "".join(out)

cfg = yaml.safe_load(strip_tags(os.path.join(export, "mkdocs.yml")))
pages = []

def walk(node):
    if isinstance(node, list):
        for it in node:
            walk(it)
    elif isinstance(node, dict):
        for v in node.values():
            walk(v)
    elif isinstance(node, str):
        pages.append(node)

walk(cfg["nav"])
pages = [p for p in pages if p.endswith(".md")]
if not pages:
    print("✗ nav 解析出 0 个页面（白名单为空 ⇒ 空转，不许绿）")
    raise SystemExit(2)

copied, missing, generated = [], [], []
from_alt = []
for rel in pages:
    if rel == "index.md":
        generated.append(rel)
        continue
    src = os.path.join(docs_src, rel)
    if not os.path.isfile(src):
        # 仓内没有 ⇒ 试仓外取源根（路线 (c)：nav 指向的 项目文档/ 二次分家后在此）。
        alt = os.path.join(docs_alt, rel)
        if os.path.isfile(alt):
            src = alt
            from_alt.append(rel)
        else:
            missing.append((rel, os.path.join(docs_src, rel), alt))
            continue
    dst = os.path.join(export, "docs", rel)
    os.makedirs(os.path.dirname(dst), exist_ok=True)
    shutil.copy2(src, dst)
    copied.append(rel)

# 临时首页（生成物，不是正式面内容）：正式面真首页 index.md 是 W5 的产物。
home = os.path.join(export, "docs", "index.md")
os.makedirs(os.path.dirname(home), exist_ok=True)
lines = [
    "# 虫族文档（正式面）",
    "",
    "> **本页是构建期生成的临时首页**（W1 站点骨架的占位，勿手改）。",
    "> 正式面的真 `index.md` 是 W5 的产物：产出后把本段生成逻辑从",
    "> `docs/site/export-and-build.sh` 里去掉，改为拷入真首页即可。",
    "",
    f"正式面共 **{len(copied)}** 篇（过程档案一条不进站）：",
    "",
]
for rel in copied:
    lines.append(f"- [{os.path.splitext(os.path.basename(rel))[0]}]({rel})")
lines.append("")
open(home, "w", encoding="utf-8").write("\n".join(lines))

# 非 UTF-8 检查（A3⑤ 实测：一处非 UTF-8 字节 = 全站构建失败、0 产物）
bad = []
for root, _, fs in os.walk(os.path.join(export, "docs")):
    for f in fs:
        if not f.endswith(".md"):
            continue
        p = os.path.join(root, f)
        try:
            open(p, encoding="utf-8").read()
        except UnicodeDecodeError as e:
            bad.append(f"{p}: {e}")

print(f"  取源根            : {docs_src}")
_alt_state = ("不存在" if not os.path.isdir(docs_alt)
              else ("项目文档/ 在位" if os.path.isdir(os.path.join(docs_alt, "项目文档"))
                    else "根在 · 无 项目文档/"))
print(f"  仓外取源          : {docs_alt}（{_alt_state}）")
print(f"  正文（nav 白名单）: {len(copied)} 篇"
      + (f"（其中仓外取源 {len(from_alt)} 篇）" if from_alt else ""))
print(f"  生成首页（占位）  : {len(generated)} 篇")
print(f"  导出树 md 合计    : {len(copied) + len(generated)} 篇")
if missing:
    print("✗ nav 列了、但两处取源根都没有（缺件 ⇒ rc=2 不给结论）：")
    for rel, in_repo, alt_path in missing:
        print(f"    {rel}")
        print(f"      仓内：{in_repo}")
        print(f"      仓外：{alt_path}")
if bad:
    print("✗ 非 UTF-8（会导致整站构建失败）：")
    for b in bad:
        print("   ", b)
if missing or bad:
    raise SystemExit(2)
print("  ✓ 导出树 == nav（表外 md 一个都没进）")
PY
RC_EXPORT=$?
[ "$RC_EXPORT" -eq 0 ] || fail "导出树产出失败（rc=${RC_EXPORT}）"

echo
echo "导出树一级内容："
(cd "$EXPORT" && find . -maxdepth 1 -mindepth 1 | sort | sed 's/^/  /')

# --- 3/4 构建 -----------------------------------------------------------------
echo
if [ "$STRICT" -eq 1 ]; then MODE="--strict"; else MODE="（非 strict）"; fi
echo "=== 3/4 mkdocs build $MODE ==="
ARGS=(build --config-file "$EXPORT/mkdocs.yml")
if [ "$STRICT" -eq 1 ]; then ARGS+=(--strict); fi
START=$(date +%s)
(cd "$EXPORT" && "$VENV/bin/mkdocs" "${ARGS[@]}") >"$LOG" 2>&1
RC_BUILD=$?
END=$(date +%s)
echo "mkdocs 原始输出（${LOG}）："
sed 's/^/  | /' "$LOG"
echo "墙钟耗时（含 mkdocs 自报）：$((END-START)) s"

# --- 4/4 断言与计数 ------------------------------------------------------------
echo
echo "=== 4/4 断言与计数 ==="
SITE="$EXPORT/site"
IDX="$SITE/search/search_index.json"
"$VENV/bin/python" - "$SITE" "$IDX" <<'PY'
import json, os, sys

site, idx = sys.argv[1:3]
rc = 0
html = [os.path.join(r, f) for r, _, fs in os.walk(site) for f in fs if f.endswith(".html")]
mdsrc = os.path.join(site, os.pardir, "docs")
mds = [os.path.join(r, f) for r, _, fs in os.walk(mdsrc) for f in fs if f.endswith(".md")]
site_bytes = sum(os.path.getsize(os.path.join(r, f)) for r, _, fs in os.walk(site) for f in fs)
print(f"  输入 md 页数   : {len(mds)}")
print(f"  产物 HTML 页数 : {len(html)}（含 404.html）")
print(f"  产物体积       : {site_bytes:,} B（{site_bytes / 1048576:.1f} MiB）")
if not os.path.isfile(idx):
    print(f"  ✗ 缺 {idx}（搜索索引未生成）")
    raise SystemExit(2)
blob = open(idx, encoding="utf-8").read()
d = json.loads(blob)
n_zwsp = sum(1 for x in d.get("docs", []) if "\u200b" in (x.get("text") or ""))
print(f"  索引体积       : {os.path.getsize(idx):,} B")
print(f"  索引条目       : {len(d.get('docs', []))}")
print(f"  config.lang    : {d.get('config', {}).get('lang')}")
if d.get("config", {}).get("lang") != ["zh"]:
    print("  ✗ 断言失败：config.lang != ['zh']（中文站必配 1/2，§5.3）")
    rc = 2
else:
    print("  ✓ 断言通过：config.lang == ['zh']（必配 1/2）")
# ⚠ 实测坑：mkdocs-material 写索引时 ensure_ascii=True ⇒ U+200B 在**文件字节**里
#   是 6 个 ASCII 字符 `\u200b`，直接用「文件内容是否含 U+200B」判会**假红**。
#   正确判法 = 解析 JSON 后看条目 text（下面这条）。
if n_zwsp:
    print(f"  ✓ 断言通过：{n_zwsp}/{len(d.get('docs', []))} 条索引文本含 U+200B（jieba 生效，必配 2/2）")
else:
    print("  ✗ 断言失败：解析后无任何条目含 U+200B（jieba 没生效 = 必配 2/2）")
    rc = 2
raise SystemExit(rc)
PY
RC_ASSERT=$?

echo
echo "=== 结果 ==="
echo "  导出 rc  : $RC_EXPORT"
echo "  构建 rc  : $RC_BUILD   （1 = 有失败项：断链/跨面链 --strict 即红）"
echo "  断言 rc  : $RC_ASSERT  （2 = 不给结论）"
echo "  导出的树 : $EXPORT"
echo "  产物目录 : $SITE"
echo "  构建日志 : $LOG"

if [ "$SERVE" -eq 1 ]; then
  echo
  echo "=== 起本地服务（Ctrl-C 停）：http://127.0.0.1:8000 ==="
  cd "$EXPORT" && exec "$VENV/bin/mkdocs" serve --config-file "$EXPORT/mkdocs.yml"
fi

if [ "$RC_BUILD" -ne 0 ]; then exit "$RC_BUILD"; fi
exit "$RC_ASSERT"
