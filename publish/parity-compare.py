#!/usr/bin/env python3
"""parity-compare.py — 「两器产出一致性」比较器（B8，《设计-源码式发布与升级》§十二 B8）。

比什么：把**旧压平发布器**（scripts/build/publish-public.sh）与**逐提交镜像器**
（publish/mirror-public.sh）各自产出的**树内容**做逐路径对比：

  · 路径集合必须相等（多一条、少一条都算差异）
  · 同名路径的 **blob sha 必须相同**（内容寻址 ⇒ sha 相同即内容逐字节相同）
  · 文件模式（100644/100755/120000）必须相同

怎么处理已知差异：差异**不自动放行**。每一条差异都要与一份**显式契约**
（默认 publish/parity-contract.tsv）对账；对不上的差异逐条打印并 **exit 1**。
契约里每行必须写理由。反向保护：契约若被写成 `*`，或解释了过多路径，本工具会拒绝。

用法：
    python3 publish/parity-compare.py --old /tmp/old --new /tmp/mirror
    python3 publish/parity-compare.py --old ... --new ... --contract /dev/null   # 空契约（反例用）
    python3 publish/parity-compare.py --old ... --new ... --repo <私有仓>        # 追加「过滤口径对账」

退出码：0 = 差异集合 ⊆ 契约清单；1 = 存在契约外差异；2 = 参数/环境错误。
"""
from __future__ import annotations

import argparse
import fnmatch
import hashlib
import json
import os
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
REPO_ROOT = os.path.dirname(HERE)
DEFAULT_CONTRACT = os.path.join(HERE, "parity-contract.tsv")
KINDS = ("only_old", "only_new", "content", "mode", "drop_mismatch", "any")
# 契约「过度覆盖」护栏：一条规则最多解释这么多路径，否则视为把契约当许可证用。
MAX_PATHS_PER_RULE = 20


def git(repo, args, text=True):
    r = subprocess.run(["git", "-C", repo] + args, capture_output=True, text=text)
    if r.returncode != 0:
        err = r.stderr if text else (r.stderr or b"").decode("utf-8", "replace")
        raise SystemExit("✗ git %s 失败（%s）：%s" % (" ".join(args), repo, err.strip()))
    return r.stdout


def is_git_repo(d):
    """该目录**自身**是不是 git 仓（`.git` 存在即算 —— 目录 / `gitfile` 两态都含）。

    用来分辨「一侧是 git 仓（走 `ls-tree`）」与「一侧是普通文件树、无 `.git`」（改走
    `fs_tree_map`）：GAP-20261010-01 —— 旧压平发布器在生成压平提交前中止时，产出即后者。
    """
    return os.path.exists(os.path.join(d, ".git"))


REF_USED = {}


def tree_map(repo, ref):
    """{path: (mode, blob_sha)} —— git 仓走 `git ls-tree`；**非 git 仓**走文件系统等价读法。

    用 -z + surrogateescape，中文名不做八进制转义。

    ★ 一侧可能**不是 git 仓**（无 `.git`）：例 —— 旧器 `scripts/build/publish-public.sh`
      在 `5/6 生成压平提交（SQUASH）`（内做 `git init`）**之前**中止 ⇒ 产出只是一棵普通
      文件树，旧码在此抛 `fatal: not a git repository` 并整支退出 ⇒ 比较器对这类输入既报不出
      差异、也认不出「同/异」（GAP-20261010-01）。现改为：该侧**改走 `fs_tree_map`**
      （口径与 `git ls-tree` 逐条对齐 —— 同一套 (mode, blob_sha) 语义），另一侧（镜像器
      产出，git 仓）仍走 `ls-tree` ⇒ 两侧照旧逐路径对拍。
    ★ 该档**显式出声**（✗ 不静默换真源）；真正的 git 错误（坏 ref / 仓损坏）仍由 `git()`
      fail-closed 抛出（✗ 不把「读不了」当成「差异」或「空树」）。
    """
    if not is_git_repo(repo):
        print("  · %s 不是 git 仓（无 .git）⇒ 该侧改走文件系统等价读法（口径与 git ls-tree 对齐）"
              % repo, file=sys.stderr)
        REF_USED[repo] = "（非 git 仓 · 文件系统读法）"
        return fs_tree_map(repo)
    # ★ 2026-10-26（task-1792916009523090000）：`--new-ref` 缺省写死 `refs/heads/main`，
    #   而 `git init` 的默认分支取决于 git 版本/配置（老 git = master）⇒ ls-tree 直接 fatal。
    #   现按「该 ref 在本仓存在则用，否则回退 HEAD」——判的是**树**，不是分支叫什么名字。
    probe = subprocess.run(["git", "-C", repo, "rev-parse", "--verify", "--quiet", ref],
                           capture_output=True, text=True)
    if probe.returncode != 0:
        print("  · %s 里没有 %s ⇒ 回退 HEAD（默认分支名取决于 git 配置，判的是树不是分支名）"
              % (repo, ref), file=sys.stderr)
        ref = "HEAD"
    REF_USED[repo] = ref
    raw = git(repo, ["ls-tree", "-r", "-z", "--full-tree", ref], text=False).decode("utf-8", "surrogateescape")
    out = {}
    for tok in [x for x in raw.split("\0") if x]:
        meta, _, path = tok.partition("\t")
        bits = meta.split()
        if len(bits) >= 3 and bits[1] == "blob":
            out[path] = (bits[0], bits[2])
    return out


def fs_tree_map(root):
    """非 git 仓（普通文件树）的等价树读法：{path: (mode, blob_sha)}。

    口径逐条对齐 `git ls-tree -r --full-tree`（GAP-20261010-01「旧器侧直接走文件系统」）：
      · 模式 100644（普通）/ 100755（任一可执行位）/ 120000（符号链接 · blob = 链接目标串）；
      · blob_sha = git blob 对象名，即 sha1（前缀 "blob <字节数>" + NUL + 内容）——
        与 git 仓侧 `ls-tree` 的值同源（本仓对象格式为 sha1）；
      · `.git` 目录整体跳过（防御：即便存在也不读）。
    """
    out = {}
    for dirpath, dirnames, filenames in os.walk(root):
        dirnames[:] = [d for d in dirnames if d != ".git"]
        for fn in filenames:
            full = os.path.join(dirpath, fn)
            rel = os.path.relpath(full, root).replace(os.sep, "/")
            if os.path.islink(full):
                data = os.readlink(full).encode("utf-8", "surrogateescape")
                out[rel] = ("120000", hashlib.sha1(b"blob %d\0" % len(data) + data).hexdigest())
            elif os.path.isfile(full):
                with open(full, "rb") as fh:
                    data = fh.read()
                mode = "100755" if os.access(full, os.X_OK) else "100644"
                out[rel] = (mode, hashlib.sha1(b"blob %d\0" % len(data) + data).hexdigest())
    return out


def load_contract(path):
    rules = []
    if not path or not os.path.exists(path):
        return rules
    with open(path, encoding="utf-8") as fh:
        for n, raw in enumerate(fh, 1):
            line = raw.rstrip("\n")
            if not line.strip() or line.lstrip().startswith("#"):
                continue
            parts = line.split("\t")
            if len(parts) < 3:
                raise SystemExit("✗ 契约第 %d 行字段不足（需 pattern<TAB>kind<TAB>理由）：%r" % (n, line))
            pat, kind, why = parts[0].strip(), parts[1].strip(), parts[2].strip()
            if not pat or not why:
                raise SystemExit("✗ 契约第 %d 行有空字段（pattern/理由必填）" % n)
            if pat in ("*", "*/*", "**"):
                raise SystemExit("✗ 契约第 %d 行用通配符 %r 放行一切 —— 契约是例外清单，不是许可证" % (n, pat))
            if kind not in KINDS:
                raise SystemExit("✗ 契约第 %d 行 kind=%r 非法（可用：%s）" % (n, kind, "/".join(KINDS)))
            rules.append({"line": n, "pattern": pat, "kind": kind, "why": why})
    return rules


def explain(path, kind, rules):
    for r in rules:
        if r["kind"] in (kind, "any") and fnmatch.fnmatchcase(path, r["pattern"]):
            return r
    return None


def main():
    ap = argparse.ArgumentParser(description="两器产出一致性比较器")
    # 帮助面与 Go 真搬**逐字**对拍（core/cmd/zerg/parity_compare.go · 钉 py 3.9 版式）：
    # argparse ≥3.10 把小节标题印成 `options:`、≤3.9 印 `optional arguments:` ⇒ 显式钉住标题，
    # 帮助面不随解释器版本漂（本机 PATH `python3` 是 3.14，不钉就与 Go 面分叉）。
    ap._optionals.title = "optional arguments"  # 冒号由 argparse 自己加
    ap.add_argument("--old", required=True, help="旧压平发布器的产出目录（git 仓）")
    ap.add_argument("--new", required=True, help="镜像器的产出目录（git 仓）")
    ap.add_argument("--old-ref", default="HEAD")
    ap.add_argument("--new-ref", default="refs/heads/main")
    ap.add_argument("--contract", default=DEFAULT_CONTRACT)
    ap.add_argument("--repo", default=None, help="私有仓路径（给了就追加「过滤口径对账」）")
    ap.add_argument("--private-ref", default="HEAD")
    ap.add_argument("--json", dest="json_out", default=None)
    args = ap.parse_args()

    for d in (args.old, args.new):
        if not os.path.isdir(d):
            print("✗ 目录不存在：%s" % d)
            return 2

    rules = load_contract(args.contract)
    old = tree_map(args.old, args.old_ref)
    new = tree_map(args.new, args.new_ref)

    diffs = []
    for p in sorted(set(old) - set(new)):
        diffs.append((p, "only_old", old[p], None))
    for p in sorted(set(new) - set(old)):
        diffs.append((p, "only_new", None, new[p]))
    for p in sorted(set(old) & set(new)):
        if old[p][0] != new[p][0]:
            diffs.append((p, "mode", old[p], new[p]))
        elif old[p][1] != new[p][1]:
            diffs.append((p, "content", old[p], new[p]))

    explained, unexplained = [], []
    for p, kind, o, n in diffs:
        r = explain(p, kind, rules)
        (explained if r else unexplained).append((p, kind, o, n, r))

    # ── 契约「过度覆盖」护栏（避免把契约写成通行证）───────────────────────────
    over = []
    for r in rules:
        cnt = sum(1 for p, k, _o, _n, rr in explained if rr is r)
        if r["kind"] == "any" and cnt > MAX_PATHS_PER_RULE:
            over.append("契约第 %d 行 kind=any 解释了 %d 个路径（上限 %d）——请收窄 pattern"
                        % (r["line"], cnt, MAX_PATHS_PER_RULE))

    print("旧器树: %s@%s（%d 路径）" % (args.old, REF_USED.get(args.old, args.old_ref), len(old)))
    print("镜像树: %s@%s（%d 路径）" % (args.new, REF_USED.get(args.new, args.new_ref), len(new)))
    print("共同路径: %d · 完全相同: %d · 差异: %d（契约内 %d / 契约外 %d）"
          % (len(set(old) & set(new)), len(set(old) & set(new)) - sum(
              1 for p, k, _o, _n in diffs if k in ("content", "mode")),
             len(diffs), len(explained), len(unexplained)))

    if explained:
        print("\n· 契约内已知差异（逐条给理由，不静默）：")
        for p, kind, o, n, r in explained:
            print("    [%s] %s" % (kind, p))
            print("        理由：%s（契约第 %d 行：pattern=%s kind=%s）" % (r["why"], r["line"], r["pattern"], r["kind"]))

    # ── 过滤口径对账（双方白名单/排除清单的来源与条数，必须显式列出）────────────
    accounting = None
    if args.repo:
        hsec = load_hsec()
        entries = load_whitelist(os.path.join(REPO_ROOT, "publish", "whitelist.txt"))
        excludes_src = os.path.join(REPO_ROOT, "publish", "excludes.txt")
        ex = load_excludes_table(excludes_src)   # 新真源（2026-10-08 切源 · 行式 · GAP-20260926-223 账[3]）
        print("  排除项（excludes.txt 单一真源）：抽到 %d 条（%s）" % (len(ex), excludes_src))
        if not ex:
            print("✗ `publish/excludes.txt` 解析出 0 条活跃条目（%s 读不到 / 全注释）\n"
                  "   ⇒ 过滤口径对账无牙（本该排除的件会被算作「未归因」/静默缩面）—— 拒绝出结论" % excludes_src,
                  file=sys.stderr)
            return 2
        src = tree_map(args.repo, args.private_ref)
        applicable = []
        for p in sorted(src):
            if any(p.startswith(e) for e in entries if e.endswith("/")) or p in entries:
                applicable.append(p)
        drop_old = sorted(set(applicable) - set(old))
        drop_new = sorted(set(applicable) - set(new))

        def why_dropped(p):
            """把「白名单内却不在公开树里」的路径逐条归因 —— 归不了因的就是可疑项。"""
            if hsec.excluded(p, ex):
                return "EXCLUDES/噪声（publish/excludes.txt 的排除项 + *.bak/.orig/.rej/__pycache__）"
            if p.startswith("publish/"):
                return "发布资产（publish/ 下的覆盖映射：规则表/白名单/黑名单本身不入公开面）"
            return "未归因"

        reasons = {}
        for p in set(drop_old) | set(drop_new):
            reasons.setdefault(why_dropped(p), []).append(p)
        unexplained_drops = sorted(reasons.get("未归因", []))
        # 映射进来的公开路径（私有树里没有同名路径 ⇒ 来自 publish/ → 覆盖）
        mapped_in = sorted(p for p in new if p not in src)

        accounting = {"whitelist_entries": len(entries), "excludes": ex,
                      "private_paths": len(src), "applicable": len(applicable),
                      "drop_old": len(drop_old), "drop_new": len(drop_new),
                      "drop_asymmetry": sorted(set(drop_old) ^ set(drop_new)),
                      "drop_reasons": {k: len(v) for k, v in sorted(reasons.items())},
                      "unexplained_drops": unexplained_drops,
                      "mapped_in": len(mapped_in)}
        print("\n· 过滤口径对账（两个发布器读的是**同一份**白名单与同一份 EXCLUDES）：")
        print("    白名单条目: %d 条（publish/whitelist.txt）" % len(entries))
        print("    排除项:     %d 条（publish/excludes.txt —— 镜像器/压平器也解析这一份）" % len(ex))
        print("    私有仓 %s: %d 路径 ⇒ 白名单内 %d 路径" % (args.private_ref, len(src), len(applicable)))
        print("    未入公开面: 旧器 %d · 镜像器 %d · 不对称 %d"
              % (len(drop_old), len(drop_new), len(accounting["drop_asymmetry"])))
        for k, v in sorted(reasons.items()):
            print("       · %-6d %s" % (len(v), k))
        print("    覆盖映射进来（私有树无同名路径）: %d 条（publish/LICENSE→LICENSE 这类）" % len(mapped_in))
        if accounting["drop_asymmetry"]:
            unexplained.extend((p, "drop_mismatch", None, None, None)
                               for p in accounting["drop_asymmetry"])
        if unexplained_drops:
            print("    ✗ 有 %d 条白名单内路径消失了却归不了因（前 10）：" % len(unexplained_drops))
            for p in unexplained_drops[:10]:
                print("        %s" % p)
            unexplained.extend((p, "drop_mismatch", None, None, None) for p in unexplained_drops)

    ok = not unexplained and not over
    if unexplained:
        print("\n✗ 契约外差异 %d 处 —— 两器产出**不一致**（不自动放行）：" % len(unexplained))
        for p, kind, o, n, _r in unexplained[:60]:
            if kind == "only_old":
                print("    - 只有旧器有: %s  mode=%s" % (p, o[0]))
            elif kind == "only_new":
                print("    + 只有镜像器有: %s  mode=%s" % (p, n[0]))
            elif kind == "mode":
                print("    ~ 模式不同: %s  %s ≠ %s" % (p, o[0], n[0]))
            elif kind == "content":
                print("    ~ 内容不同: %s  blob %s ≠ %s" % (p, o[1][:12], n[1][:12]))
            else:
                print("    ! 过滤口径不对称: %s" % p)
        if len(unexplained) > 60:
            print("    …（其余 %d 处省略）" % (len(unexplained) - 60))
    if over:
        print("\n✗ 契约本身不合规：")
        for m in over:
            print("    %s" % m)

    if args.json_out:
        json.dump({"old_paths": len(old), "new_paths": len(new),
                   "explained": [{"path": p, "kind": k, "why": r["why"]} for p, k, _o, _n, r in explained],
                   "unexplained": [{"path": p, "kind": k} for p, k, _o, _n, _r in unexplained],
                   "accounting": accounting},
                  open(args.json_out, "w", encoding="utf-8"), ensure_ascii=False, indent=2)

    if ok:
        print("\n结果: 一致 —— 差异集合 ⊆ 契约清单（契约内 %d 处、契约外 0 处；路径集合逐条相等、blob sha 逐条相同）"
              % len(explained))
        return 0
    return 1


def load_hsec():
    """复用全历史审计脚本的 `excluded()` —— 噪声后缀/目录与 EXCLUDES 判定的**单一真源**。

    ★ 退役容忍（2026-10-07 退役批 · 同族 `scripts/gates/check-publish-face-sync.py` 的
      `load_reusable_asset` 与 `publish/mirror-public-lib.py` 的 Assets）：py 在盘 ⇒ 照旧加载；
      py 退场（不在盘）∧ 其 Go 半（`core/cmd/zerg/check_history_secrets.go`）在盘 ⇒ 用镜像器
      **内化副本** `_InlineHsec`（逐字同构 · 暴露同名 `excluded`/`load_excludes` 判定面）；
      两半皆缺 ⇒ fail-closed（给不出结论 ⇒ 退 2，✗ 不静默跳过）。
    """
    import importlib.util
    path = os.path.join(REPO_ROOT, "scripts", "gates", "check-history-secrets.py")
    if os.path.exists(path):
        spec = importlib.util.spec_from_file_location("parity_hsec", path)
        mod = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(mod)
        return mod
    go_half = os.path.join(REPO_ROOT, "core", "cmd", "zerg", "check_history_secrets.go")
    mirror_lib = os.path.join(REPO_ROOT, "publish", "mirror-public-lib.py")
    if os.path.exists(go_half) and os.path.exists(mirror_lib):
        spec = importlib.util.spec_from_file_location("parity_hsec_inl", mirror_lib)
        mod = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(mod)
        return mod._InlineHsec
    print("✗ 缺少要复用的资产：%s（其 Go 半 %s 亦不在盘 ⇒ 不给结论）" % (path, go_half), file=sys.stderr)
    raise SystemExit(2)


def load_whitelist(path):
    out = []
    with open(path, encoding="utf-8") as fh:
        for raw in fh:
            line = raw.strip()
            if line and not line.startswith("#"):
                out.append(line)
    return out


def load_excludes_table(path):
    """读**新真源** `publish/excludes.txt`（行式 · 2026-10-08 切源 · `GAP-20260926-223` 账[3]）。

    逐行 strip · 空行与 `#` 开头整行跳过（逐字同 `load_whitelist`；命中口径由调用方的
    `hsec.excluded()` 给）。缺件 ⇒ 返回空，调用方据此 **fail-closed rc=2**（✗ 不静默当零排除）。
    """
    if not os.path.exists(path):
        return []
    out = []
    with open(path, encoding="utf-8") as fh:
        for raw in fh:
            line = raw.strip()
            if line and not line.startswith("#"):
                out.append(line)
    return out


if __name__ == "__main__":
    sys.exit(main())
