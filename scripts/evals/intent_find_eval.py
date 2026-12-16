#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""意图评测：用一组「人话说法」考 `zerg help --find` 能不能把命令找对。

口径（样本在跑之前定，跑完不按结果改题面）：
  · 首条命中 top1  —— 返回的第 1 条 ∈ accept
  · 前五命中 top5  —— 返回的前 5 条中有 ∈ accept
  · 前三命中 top3  / 总命中 any —— 前 3 条 / 全部（--limit 条）中有 ∈ accept
  · strict_top1     —— 第 1 条恰好 == expect（诊断用；动作档因同名动作跨族，只看 top1/top5/any）
  · 平均 tokens    —— 按仓内唯一估算器 compress.EstimateTokens（ASCII/4 + 非ASCII 1字=1）
  · 95% CI         —— Wilson 区间（不依赖 scipy）
  · 泄漏分层       —— path（查询逐字带期望路径）/ token（只带族或动作词）/ none
四类样本各 15 条：命令名 / 动作 / 描述 / 模糊（口语 5 · 错别字 5 · 多意图 5）。
动作档的 accept = 命令树里「动作段 == 查询词」的全部命令（用户只记得动作，不记得族）。

输出：结果 JSON（稳定排序、无时间戳 ⇒ 同输入同输出）+ 一行人读摘要。
用法：
  python3 scripts/evals/intent_find_eval.py
  python3 scripts/evals/intent_find_eval.py --set ~/.zerg/state/intent-find-eval/intent-set.json \
      --out /tmp/result.json --bin ./core/zerg --limit 30
"""

import argparse
import hashlib
import json
import math
import os
import re
import subprocess
import sys

SCHEMA = "zerg/intent-find-eval/v1"
LINE_RE = re.compile(r"^zerg\s+(.+?)\s+——\s")
INDEX_RE = re.compile(r"(\d+)\s*族\s*·\s*(\d+)\s*条命令")


def sha256_file(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def sha256_text(text):
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


def run_find(binary, query, limit):
    """跑一次 help --find，返回 (命令路径列表, rc)。stderr 不计分（未找到时它才有一行）。"""
    try:
        p = subprocess.run(
            [binary, "help", "--find", query, "--limit", str(limit)],
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            text=True,
            timeout=60,
        )
    except (OSError, subprocess.TimeoutExpired) as e:
        return [], 127, str(e)
    hits = []
    for line in p.stdout.splitlines():
        m = LINE_RE.match(line)
        if m:
            hits.append(m.group(1).strip())
    return hits, p.returncode, p.stderr.strip()


def supports_find(binary):
    """先确认这个二进制真的有 help --find（旧构建只有 help 本体，会把全部样本误判成 0 命中）。"""
    try:
        p = subprocess.run(
            [binary, "help", "--help"],
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            text=True,
            timeout=30,
        )
    except (OSError, subprocess.TimeoutExpired):
        return False
    return "--find" in p.stdout


def catalog_meta(binary):
    """从 help --index 头取族数/条数（只作溯源，不参与判分）。"""
    try:
        p = subprocess.run(
            [binary, "help", "--index"],
            stdout=subprocess.PIPE,
            stderr=subprocess.DEVNULL,
            text=True,
            timeout=60,
        )
        m = INDEX_RE.search(p.stdout)
        if m:
            return {"families": int(m.group(1)), "commands": int(m.group(2))}
    except (OSError, subprocess.TimeoutExpired):
        pass
    return {"families": None, "commands": None}


def estimate_tokens(text):
    """与仓内唯一估算器 compress.EstimateTokens 同式：ASCII/4 + 非 ASCII 1 字 1 token。"""
    ascii_n = sum(1 for ch in text if ord(ch) < 128)
    other = len(text) - ascii_n
    n = ascii_n // 4 + other
    if n < 1 and text:
        n = 1
    return n


def rate(hits, n):
    """命中率 + Wilson 95% 置信区间（不依赖 scipy）。"""
    p = hits / n if n else 0.0
    z = 1.959963984540054
    den = 1 + z * z / n if n else 1
    center = (p + z * z / (2 * n)) / den if n else 0.0
    half = z * math.sqrt(p * (1 - p) / n + z * z / (4 * n * n)) / den if n else 0.0
    return {
        "hits": hits,
        "n": n,
        "rate": round(p, 4),
        "ci95": [round(max(0.0, center - half), 4), round(min(1.0, center + half), 4)],
        "ci95_pp": round(half * 100, 1),
    }


def main():
    repo = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
    default_set = os.path.expanduser("~/.zerg/state/intent-find-eval/intent-set.json")
    default_out = os.path.expanduser("~/.zerg/state/intent-find-eval/result.json")

    ap = argparse.ArgumentParser(description="zerg help --find 意图评测")
    ap.add_argument("--set", default=default_set, help="意图集 JSON（默认 %(default)s）")
    ap.add_argument("--out", default=default_out, help="结果 JSON（默认 %(default)s）")
    ap.add_argument("--bin", default="", help="zerg 二进制（默认 <repo>/core/zerg）")
    ap.add_argument("--limit", type=int, default=30, help="每次检索取前 N 条（默认 30）")
    ap.add_argument("--quiet", action="store_true", help="只写 JSON，不打印摘要")
    args = ap.parse_args()

    binary = args.bin
    if not binary:
        for cand in (os.path.join(repo, "core", "zerg"), os.path.join(repo, "bin", "zerg")):
            if os.path.isfile(cand) and os.access(cand, os.X_OK):
                binary = cand
                break
    if not binary or not os.path.isfile(binary):
        print("intent-find: 找不到 zerg 二进制（用 --bin 指定）", file=sys.stderr)
        return 2
    binary = os.path.abspath(binary)
    if not supports_find(binary):
        print(f"intent-find: {binary} 不支持 `help --find`（旧构建？换 --bin 指向 core/zerg）", file=sys.stderr)
        return 2

    with open(args.set, "r", encoding="utf-8") as f:
        samples = json.load(f)
    samples.sort(key=lambda s: s["id"])
    for s in samples:
        s.setdefault("accept", [s["expect"]])

    rows = []
    for s in samples:
        hits, rc, err = run_find(binary, s["query"], args.limit)
        accept = set(s["accept"])
        rank = next((i + 1 for i, h in enumerate(hits) if h in accept), None)
        ql, el = s["query"].lower(), s["expect"].lower()
        leak = "path" if el in ql else ("token" if any(t in ql for t in el.split()) else "none")
        rows.append(
            {
                "id": s["id"],
                "type": s["type"],
                "subtype": s.get("subtype"),
                "query": s["query"],
                "expect": s["expect"],
                "accept": s["accept"],
                "actual": hits,
                "actual_top1": hits[0] if hits else None,
                "rank": rank,
                "rc": rc,
                "top1_hit": bool(hits) and hits[0] in accept,
                "top3_hit": any(h in accept for h in hits[:3]),
                "any_hit": rank is not None,
                "strict_top1": bool(hits) and hits[0] == s["expect"],
                "leak": leak,
                "out_bytes": len("\n".join(hits).encode("utf-8")) if hits else 0,
                "out_tokens": estimate_tokens("\n".join(hits)) if hits else 0,
                "_err": err,
            }
        )

    n = len(rows)
    types = ["命令名", "动作", "描述", "模糊"]
    by_type = {}
    for t in types:
        sub = [r for r in rows if r["type"] == t]
        by_type[t] = {
            "n": len(sub),
            "top1": rate(sum(r["top1_hit"] for r in sub), len(sub)),
            "top3": rate(sum(r["top3_hit"] for r in sub), len(sub)),
            "top5": rate(sum(r["rank"] is not None and r["rank"] <= 5 for r in sub), len(sub)),
            "any": rate(sum(r["any_hit"] for r in sub), len(sub)),
            "strict_top1": rate(sum(r["strict_top1"] for r in sub), len(sub)),
        }

    metrics = {
        "n": n,
        "top1": rate(sum(r["top1_hit"] for r in rows), n),
        "top3": rate(sum(r["top3_hit"] for r in rows), n),
        "top5": rate(sum(r["rank"] is not None and r["rank"] <= 5 for r in rows), n),
        "any": rate(sum(r["any_hit"] for r in rows), n),
        "strict_top1": rate(sum(r["strict_top1"] for r in rows), n),
        "tokens": {
            "estimator": "compress.EstimateTokens (ASCII/4 + 非ASCII 1字=1)",
            "avg_all": round(sum(r["out_tokens"] for r in rows) / n, 1) if n else 0.0,
            "avg_hit": round(
                sum(r["out_tokens"] for r in rows if r["any_hit"]) / max(1, sum(r["any_hit"] for r in rows)), 1
            ),
            "max": max((r["out_tokens"] for r in rows), default=0),
        },
        "by_type": by_type,
        "by_leak": {},
    }
    for lv in ("path", "token", "none"):
        sub = [r for r in rows if r["leak"] == lv]
        metrics["by_leak"][lv] = {
            "n": len(sub),
            "top1": rate(sum(r["top1_hit"] for r in sub), len(sub)),
            "top5": rate(sum(r["rank"] is not None and r["rank"] <= 5 for r in sub), len(sub)),
            "any": rate(sum(r["any_hit"] for r in sub), len(sub)),
        }
    by_id = {r["id"]: r for r in rows}
    miss_top1 = [
        {
            "id": r["id"],
            "type": r["type"],
            "query": r["query"],
            "expect": r["expect"],
            "actual_top1": r["actual_top1"],
            "rank": r["rank"],
        }
        for r in rows
        if not r["top1_hit"]
    ]
    miss_any = [
        {"id": r["id"], "type": r["type"], "query": r["query"], "expect": r["expect"]}
        for r in rows
        if not r["any_hit"]
    ]

    result = {
        "schema": SCHEMA,
        "meta": {
            "bin": binary,
            "bin_sha256": sha256_file(binary),
            "set": os.path.abspath(args.set),
            "set_sha256": sha256_file(args.set),
            "limit": args.limit,
            "catalog": catalog_meta(binary),
            "quota": {t: by_type[t]["n"] for t in types},
        },
        "metrics": metrics,
        "miss_top1": miss_top1,
        "miss_any": miss_any,
        "results": rows,
    }
    # 去掉不稳定的运行期 stderr，再落盘（确定性：同输入同输出）
    for r in result["results"]:
        r.pop("_err", None)

    os.makedirs(os.path.dirname(os.path.abspath(args.out)), exist_ok=True)
    with open(args.out, "w", encoding="utf-8") as f:
        json.dump(result, f, ensure_ascii=False, indent=2, sort_keys=True)
        f.write("\n")

    if not args.quiet:
        def pct(x):
            return f"{100.0 * x['rate']:.1f}%"

        parts = [
            f"n={n}",
            f"top1={pct(metrics['top1'])}±{metrics['top1']['ci95_pp']}",
            f"top5={pct(metrics['top5'])}±{metrics['top5']['ci95_pp']}",
            f"top3={pct(metrics['top3'])}",
            f"any={pct(metrics['any'])}",
            f"avg_tok={metrics['tokens']['avg_all']}",
        ]
        for t in types:
            parts.append(f"{t} {pct(by_type[t]['top1'])}/{pct(by_type[t]['any'])}")
        nl = metrics["by_leak"]["none"]
        parts.append(f"无命令名泄漏 top1={pct(nl['top1'])}({nl['top1']['hits']}/{nl['n']})")
        parts.append(f"miss_top1={len(miss_top1)} miss_any={len(miss_any)}")
        print("intent-find: " + " | ".join(parts))
        print(f"result: {os.path.abspath(args.out)}", file=sys.stderr)
        if miss_top1:
            print("未命中前 10（说法 → 实际首条 → 期望）:", file=sys.stderr)
            for m in miss_top1[:10]:
                print(f"  {m['id']} {m['query']} → {m['actual_top1'] or '(空)'} → {m['expect']}", file=sys.stderr)
    return 0


if __name__ == "__main__":
    sys.exit(main())
