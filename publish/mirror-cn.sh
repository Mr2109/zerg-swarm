#!/usr/bin/env bash
# publish/mirror-cn.sh —— **国内镜像**下发（Mr2109 2026-09-16 定：权威面留 GitHub + 国内镜像）
#
# 设计（不造第二份真相 ✓）：
#   · **复用**同一套过滤/门禁/逐提交镜像（publish/mirror-public.sh + publish/*.tsv|txt）✓
#   · 只在最后换个远端推送 ⇒ 两边是**同一份过滤后的历史** ✓，不是两份真相 ✗
#   · **权威面 = GitHub** ✓（issue/PR/CI 仍在那边 ✓）；
#     ★ 2026-10-25 Mr2109 定（C5）：**Release 附件同步一份到 Gitee**（国内直连拿得到制品）。
#       口径：GitHub 是权威面，Gitee 是**同一批字节的镜像**（v2.5.15 起执行；已核 sha256 一致）；
#       附件列表以 GitHub 那版的产物清单为准，✗ 不为 Gitee 单独造件。
#
# 铁律（Gitee 侧）：**禁止强推**（Gitee 官方对比页明写「禁止 Git 强推」）✗
#   ⇒ 国内镜像**只做新增式发布**：tag **只增不移**（不得重锚）✓、分支**只快进**（非快进即拒 ✓）
#   ⇒ 若某次收版需要重锚 tag ⇒ 只在 GitHub 做 ✓，国内镜像**跳过该 tag** 或**新建**一个（如 v2.5.9-cn）✓
#
# 用法（**首次需你先做两件事**，见下方"前置"）：
#   publish/mirror-cn.sh --out /tmp/zerg-cn-<ts>            # 只演练（不推）
#   publish/mirror-cn.sh --out <已有镜像目录> --push        # 增量 + 推送（快进判据内建 ✓）
#
# 前置（首次一次性，由 Mr2109 亲自完成 ✓ 本脚本**不碰凭据** ✗）：
#   ① 在 Gitee 建同名仓（建议 zerg-swarm ✓ 公开 ✓；勿开"强推保护"之外的额外限制 ✓）
#   ② 在本机为 gitee.com 配好 git 凭据（公私钥或凭据助手 ✓）⇒ 使 `git ls-remote <远端>` 免密可用 ✓
#      验证：git ls-remote git@gitee.com:A72109/zerg-swarm.git refs/heads/main
#      ⚠ 命名注意（2026-09-16 Mr2109 明确）：**用户名 = mr2109**，但 **Gitee 空间地址（URL 段）= A72109**
#        ⇒ 远端地址一律用**空间地址**：git@gitee.com:A72109/zerg-swarm.git ✓（用显示名会 404 ✗ 实测）
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
REMOTE="${ZERG_CN_REMOTE:-}"     # 例：git@gitee.com:A72109/zerg-swarm.git
OUT=""; PUSH=0
while [ $# -gt 0 ]; do
  case "$1" in
    --out)   OUT="$2"; shift 2 ;;
    --remote) REMOTE="$2"; shift 2 ;;
    --push)  PUSH=1; shift ;;
    *) echo "未知参数：$1" >&2; exit 2 ;;
  esac
done

[ -n "$REMOTE" ] || { echo "✗ 需要 --remote 或环境变量 ZERG_CN_REMOTE（国内镜像仓地址）" >&2; exit 2; }
[ -n "$OUT" ]    || { echo "✗ 需要 --out（镜像产出目录；首次给新目录，之后复用同一目录做增量）" >&2; exit 2; }

echo "═══ ① 复用主镜像器（同一套过滤/门禁 ✓）═══"
"${REPO_ROOT}/publish/mirror-public.sh" --out "$OUT" --allow "${REPO_ROOT}/publish/mirror-allow.txt"

echo "═══ ② 快进判据（Gitee 禁强推 ⇒ 非快进一律拒 ✓）═══"
# GAP-20260927-133①：**读不到 ≠ 没坏** —— 旧写法 `… 2>/dev/null | cut -f1 || true` 把 `ls-remote`
#   的失败折成 rc=0、BASE 空 ⇒ 快进判据**整段不跑**却报绿（本仓自己列的反面 #9）。现拆三态、不吞 stderr：
#     远端可达 + 有 main ⇒ 走祖先判据；远端可达 + 无 main（rc=0）⇒ 显式登记为首推新分支；
#     远端**读不到**（rc≠0）⇒ rc=2 不给结论（BLOCKED）。
set +e
BASE=$(git ls-remote "$REMOTE" refs/heads/main | cut -f1)
LSRC=$?
set -e
NEW=$(git -C "$OUT" rev-parse HEAD)
echo "  远端 main=${BASE:-<空>}（ls-remote rc=${LSRC}）"
echo "  待推 HEAD=$NEW"
if [ "$LSRC" -ne 0 ]; then
  echo "✗ 远端读不到（git ls-remote rc=${LSRC}）⇒ **不给结论**（rc=2）—— 读不到 ≠ 没坏（GAP-20260927-133①）" >&2
  exit 2
fi
if [ -n "$BASE" ]; then
  git -C "$OUT" merge-base --is-ancestor "$BASE" "$NEW" || {
    echo "✗ 非快进 ⇒ **拒绝推送**（Gitee 禁强推 ✓ 铁律）——请在 GitHub 侧处理历史，或人工介入" >&2
    exit 3
  }
else
  echo "  ⚠ 远端可达但 refs/heads/main **为空**（rc=0）⇒ 视为**首推新分支**（已显式登记，不静默 ✓）"
fi

if [ "$PUSH" = "1" ]; then
  # GAP-20260927-138：本路 :41 调镜像器**不带 --push** ⇒ 镜像器那处挡不到本路，必须在此再挂一次
  SKIP_BUILD=1 bash "${REPO_ROOT}/publish/mirror-acceptance.sh" || exit 1
  echo "═══ ③ 推送（非 force ✓）═══"
  git -C "$OUT" push "$REMOTE" main
  echo "  main=$(git ls-remote "$REMOTE" refs/heads/main | cut -c1-14)"
  echo "  ⚠ tag 只增不移（本脚本**不**重锚 tag ✗）：需要新 tag 时单独执行"
  echo "     git -C $OUT push $REMOTE refs/tags/<新tag>"
else
  echo "（演练：未推送；确认后加 --push ✓）"
fi
