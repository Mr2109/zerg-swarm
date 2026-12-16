#!/usr/bin/env python3
"""mirror-verify-tree.py — 校对镜像末树 == 「直接导出」的结果。

为什么需要：逐提交镜像是**差分驱动**的（只处理每笔改动的路径，累加进索引），
一旦差分/改名/删除的累加有偏差，末树就会悄悄与「从零全量导出」不同。
本脚本用**同一个白名单 + 同一套替换规则**（复用 mirror-public-lib 的 Assets，避免两处规则漂移）
对一个私有提交做一次**直接导出**，与镜像里对应提交的树逐路径逐字节比对：

  · 路径集合必须相等（多一条、少一条都算失败）
  · 每个路径的 blob 内容必须逐字节相同
  · 文件模式（100644/100755/120000）必须相同

用法：
    python3 publish/mirror-verify-tree.py --mirror /tmp/zerg-mirror --commit <私有 sha>
    python3 publish/mirror-verify-tree.py --mirror /tmp/zerg-mirror --commit HEAD --mirror-ref refs/heads/main

退出码：0 = 完全一致；1 = 有差异（逐条打印）；2 = 参数/环境错误。
"""
from __future__ import annotations

import argparse
import importlib.util
import os
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
REPO_ROOT = os.path.dirname(HERE)
LIB = os.path.join(HERE, "mirror-public-lib.py")


def load_lib():
    spec = importlib.util.spec_from_file_location("mirror_lib", LIB)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


def git(repo, args, text=True, check=True):
    r = subprocess.run(["git", "-C", repo] + args, capture_output=True, text=text, check=check)
    return r.stdout


def tree_map(repo, rev):
    """{path: (mode, blob_sha)}"""
    raw = git(repo, ["ls-tree", "-r", "-z", rev], text=False).decode("utf-8", "surrogateescape")
    res = {}
    for t in [x for x in raw.split("\0") if x]:
        meta, _, path = t.partition("\t")
        bits = meta.split()
        if len(bits) == 3 and bits[1] == "blob":
            res[path] = (bits[0], bits[2])
    return res


def blob(repo, sha):
    return git(repo, ["cat-file", "blob", sha], text=False)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--repo", default=REPO_ROOT, help="私有仓（只读）")
    ap.add_argument("--mirror", required=True, help="镜像产出目录")
    ap.add_argument("--commit", default="HEAD", help="要与镜像末树比对的**私有**提交（默认 HEAD）")
    ap.add_argument("--mirror-ref", default="refs/heads/main")
    args = ap.parse_args()

    lib = load_lib()
    priv = args.repo
    private_sha = git(priv, ["rev-parse", args.commit]).strip()
    assets = lib.Assets(priv)

    # ① 直接导出（参考实现）：白名单 → 映射 → 排除 → 替换规则 → 内容
    ref = {}
    src = tree_map(priv, private_sha)
    dropped = 0
    for path, (mode, osha) in src.items():
        if not assets.published(path) or assets.excluded(path):
            dropped += 1
            continue
        mp = lib.map_path(path)
        if mp is None or mode not in lib.TEXT_MODES:
            dropped += 1
            continue
        data = blob(priv, osha)
        if not path.lower().endswith(lib.BINARY_SUFFIX):
            try:
                data = assets.transform(path, data.decode("utf-8")).encode("utf-8")
            except UnicodeDecodeError:
                pass
        ref[mp] = (mode, data)

    # ② 镜像末树
    mir = {p: (m, blob(args.mirror, s)) for p, (m, s) in tree_map(args.mirror, args.mirror_ref).items()}
    state = mir.pop(lib.STATE_NAME, None)
    if state is None:
        print("  ⚠ 镜像末树里没有 %s（本工具预期它随镜像落盘）" % lib.STATE_NAME)

    missing = sorted(set(ref) - set(mir))
    extra = sorted(set(mir) - set(ref))
    differ = sorted(p for p in set(ref) & set(mir) if ref[p] != mir[p])
    print("私有提交 %s（直接导出的文件 %d 个；未入公开面 %d 条）" % (private_sha[:12], len(ref), dropped))
    print("镜像末树: %s（%d 个，含 %s）" % (args.mirror, len(mir) + (1 if state else 0), lib.STATE_NAME))
    if missing:
        print("✗ 镜像里少了 %d 个路径（前 10）：" % len(missing))
        for p in missing[:10]:
            print("    - %s" % p)
    if extra:
        print("✗ 镜像里多了 %d 个路径（前 10）：" % len(extra))
        for p in extra[:10]:
            print("    + %s" % p)
    if differ:
        print("✗ 内容/模式不同 %d 个（前 10）：" % len(differ))
        for p in differ[:10]:
            why = "模式 %s≠%s" % (ref[p][0], mir[p][0]) if ref[p][0] != mir[p][0] else "内容不同（%d vs %d 字节）" % (
                len(ref[p][1]), len(mir[p][1]))
            print("    ~ %s  %s" % (p, why))
    if missing or extra or differ:
        print("结果: 不一致 —— 差分累加与直接导出不等价（%d 少 / %d 多 / %d 不同）"
              % (len(missing), len(extra), len(differ)))
        return 1
    print("结果: 完全一致 —— 差分累加出来的末树与「直接导出」逐字节相同（%d 个路径）" % len(ref))
    return 0


if __name__ == "__main__":
    sys.exit(main())
