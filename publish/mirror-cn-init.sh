#!/usr/bin/env bash
# publish/mirror-cn-init.sh —— 国内镜像：**建仓 + 首次搬运**（Gitee API 版，Mr2109 2026-09-16 定「甲」）
#
# 凭据纪律（硬规矩 ✓）：**绝不接收/回显令牌** ✗
#   · 令牌只从**磁盘**读：$HOME/.gitee-token（600 ✓ 由 Mr2109 自己写入 ✓）
#   · 本脚本**永不**打印令牌内容（只打印长度与前 4 位以外的任何东西都不打 ✗）
#
# 用法：
#   publish/mirror-cn-init.sh --check                 # 只检查令牌文件/网络/账号，不动任何远端
#   publish/mirror-cn-init.sh --create zerg-cocoon-roundtable zerg-cocoon-docs
#   publish/mirror-cn-init.sh --push   <本地镜像目录>  # 逐 ref 快进（禁 --mirror 强推 ✗）
set -uo pipefail

TOKEN_FILE="${ZERG_GITEE_TOKEN_FILE:-$HOME/.gitee-token}"
ORG="A72109"                       # Gitee 空间地址（用户名是 mr2109 ✓ URL 段用 A72109 ✓）
API="https://gitee.com/api/v5"
PORTS="https_proxy=http://127.0.0.1:7895 http_proxy=http://127.0.0.1:7895"

read_token() {
  [ -f "$TOKEN_FILE" ] || { echo "✗ 未找到令牌文件 ${TOKEN_FILE}（请由 Mr2109 自行写入，勿贴聊天）" >&2; return 2; }
  local n; n=$(wc -c < "$TOKEN_FILE" | tr -d ' ')
  [ "$n" -ge 20 ] || { echo "✗ 令牌文件内容过短（$n 字节）⇒ 存疑，先核对" >&2; return 3; }
  # **剥掉所有空白/换行**（防 echo 写入的尾随换行 ⇒ 令牌串被污染 ⇒ 401）
  tr -d '\r\n\t ' < "$TOKEN_FILE"
}

cmd="${1:-}"; shift || true
case "$cmd" in
  --check)
    echo "═══ ① 令牌文件 ═══"
    if [ -f "$TOKEN_FILE" ]; then
      RAW=$(wc -c < "$TOKEN_FILE" | tr -d ' '); CLN=$(tr -d '\r\n\t ' < "$TOKEN_FILE" | wc -c | tr -d ' ')
      echo "  ✓ 存在：$TOKEN_FILE  权限=$(stat -f '%Lp' "$TOKEN_FILE" 2>/dev/null || stat -c '%a' "$TOKEN_FILE")  原始长度=${RAW} 字节 / 剥空白后=${CLN} 字节（**内容不显示** ✗）"
      [ "$RAW" = "$CLN" ] || echo "  ⚠ 含多余空白（${RAW}→${CLN}）⇒ 本脚本已自动剥离 ✓（建议你改用 printf '%s' 写入 ✓）"
    else
      echo "  ✗ 不存在 ⇒ 请先由 Mr2109 自行写入（printf '%s' '<令牌>' > $TOKEN_FILE && chmod 600 ${TOKEN_FILE}）"
    fi
    echo "═══ ② 网络（Gitee API 可达性）═══"
    env $PORTS curl -s -o /dev/null -w '  HTTP %{http_code}\n' --max-time 15 "$API/user" || echo "  ✗ 不可达"
    echo "═══ ③ 账号 ═══"
    # GAP-20260927-133②：**未判 ≠ 绿** —— 无令牌 ⇒ 本项未判，旧写法 `exit 0` 把未判折成绿。现 rc=2。
    T=$(read_token 2>/dev/null) || { echo "  ✗ 无令牌 ⇒ **跳过 API 校验**：本项**未判**，不给结论（rc=2）—— 未判 ≠ 绿（GAP-20260927-133②）" >&2; exit 2; }
    BODY=$(env $PORTS curl -s --max-time 20 "$API/user?access_token=$T")
    printf '%s' "$BODY" | python3 -c "
import sys, json
try: d = json.load(sys.stdin)
except Exception: d = {}
if d.get('login'):
    print('  \u2713 令牌有效，账号 =', d.get('login'), '/', d.get('name'))
else:
    print('  \u2717 令牌**无效**：', (d.get('message') or '无 message')[:120])
    sys.exit(1)
"
    ;;
  --create)
    T=$(read_token) || exit $?
    for N in "$@"; do
      echo "═══ 建仓 $N ═══"
      code=$(env $PORTS curl -s -o /tmp/create-$N.json -w '%{http_code}' --max-time 25 -X POST "$API/user/repos" \
        -d "access_token=$T" -d "name=$N" -d "private=false" -d "auto_init=false" -d "description=Zerg 虫族 · 国内镜像（权威面在 GitHub Mr2109/${N}）")
      echo "  HTTP $code"
      python3 - "$code" "/tmp/create-$N.json" <<'PY'
import sys, json
code, fp = sys.argv[1], sys.argv[2]
try: d = json.load(open(fp, encoding='utf-8'))
except Exception: d = {}
if code in ("201", "200"):
    print("  ✓ 已建：", d.get("full_name") or d.get("name"), "（公开 ✓ 未初始化 ✓）")
elif code == "400" and ("already exists" in json.dumps(d, ensure_ascii=False) or "已存在" in json.dumps(d, ensure_ascii=False)):
    print("  ✓ 已存在 ⇒ 跳过（不重复建 ✓）")
else:
    print("  ✗ 失败：", json.dumps(d, ensure_ascii=False)[:300])
PY
    done
    ;;
  --push)
    D="${1:?用法：--push <本地镜像目录>}"
    git -C "$D" rev-parse --git-dir >/dev/null 2>&1 || { echo "✗ 不是 git 仓：$D" >&2; exit 2; }
    echo "  （仓形态：$( [ "$(git -C "$D" rev-parse --is-bare-repository)" = "true" ] && echo 裸仓/mirror || echo 工作仓 ) ✓）"
    N=$(basename "$D" | sed 's/^cn-//'); R="git@gitee.com:$ORG/$N.git"
    echo "═══ 推送 $N ⇒ $R ═══"
    # GAP-20260927-133① 同类（--push 侧）：远端读不到须 rc=2，不许静默跳过祖先判据。
    BASE=$(git ls-remote "$R" refs/heads/main | cut -f1); LSRC=$?
    NEW=$(git -C "$D" rev-parse refs/heads/main)
    if [ "$LSRC" -ne 0 ]; then echo "  ✗ 远端读不到（git ls-remote rc=${LSRC}）⇒ **不给结论**（rc=2）—— 读不到 ≠ 没坏" >&2; exit 2; fi
    if [ -n "$BASE" ]; then git -C "$D" merge-base --is-ancestor "$BASE" "$NEW" || { echo "  ✗ 非快进 ⇒ 拒绝（只增铁律 ✓）" >&2; exit 3; }; fi
    git -C "$D" push "$R" refs/heads/main:refs/heads/main || { echo "  ✗ 推送失败" >&2; exit 4; }
    for T in $(git -C "$D" for-each-ref --format='%(refname:short)' refs/tags); do
      if git ls-remote "$R" "refs/tags/$T" | grep -q .; then echo "  tag ${T}：远端已有 ⇒ 跳过（只增不移 ✓）"; else
        git -C "$D" push "$R" "refs/tags/$T" >/dev/null 2>&1 && echo "  tag ${T}：新增推送 ✓" || echo "  ✗ tag $T 推送失败"; fi
    done
    ;;
  *) echo "用法：--check | --create <名...> | --push <本地镜像目录>" >&2; exit 2 ;;
esac
