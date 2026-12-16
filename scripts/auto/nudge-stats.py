#!/usr/bin/env python3
"""nudge-stats.py —— 软引导（只读不收口）效果的一周样本账。

背景（2026-12-13 定 · commit 57388ade3）：零写盘到 6 轮/12 次调用时注入一句
「先出落点清单 → 立刻 fs write」。判据：`first_write` 的**轮次中位数**从 20 降到 <8
才算有效；降不下来就上硬约束。

本脚本只读 `~/.zerg/state/task-trace/*.jsonl`，把**当天**每任务的 first_write 轮次
汇总成一行（样本数 n + 中位数），追加到 `~/.zerg/state/nudge-week.jsonl`。
同一天重复跑不写第二行（幂等），方便每天 cron 一次。

用法：
  nudge-stats.py            # 统计今天
  nudge-stats.py --date 2026-12-15
  nudge-stats.py --dry-run  # 只打印，不落盘
"""
import argparse
import datetime as dt
import json
import os
import statistics
import sys

STATE = os.path.expanduser("~/.zerg/state")
TRACE = os.path.join(STATE, "task-trace")
OUT = os.path.join(STATE, "nudge-week.jsonl")


def collect(day: str) -> dict:
    rounds, nudged = [], 0
    if not os.path.isdir(TRACE):
        return {"date": day, "n": 0, "median_round": None, "nudged": 0}
    for name in os.listdir(TRACE):
        if not name.endswith(".jsonl"):
            continue
        path = os.path.join(TRACE, name)
        try:
            with open(path, "r", errors="replace") as f:
                rows = [json.loads(l) for l in f if l.strip()]
        except Exception:
            continue
        fw_round = None
        hit_nudge = False
        for r in rows:
            ev = r.get("event") or r.get("tool") or ""
            if ev == "read_only_nudge":
                hit_nudge = True
            if ev == "first_write":
                rd = r.get("round")
                if isinstance(rd, (int, float)):
                    fw_round = rd if fw_round is None else min(fw_round, rd)
        if hit_nudge:
            nudged += 1
        if fw_round is not None:
            # 只统计落在当天的（trace 里的 at 若是 RFC3339 就按日期过滤）
            at = ""
            for r in rows:
                if (r.get("event") or "") == "first_write" and r.get("at"):
                    at = str(r.get("at"))
                    break
            if at and not at.startswith(day):
                continue
            rounds.append(fw_round)
    med = statistics.median(rounds) if rounds else None
    return {"date": day, "n": len(rounds), "median_round": med, "nudged": nudged}


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--date", default=dt.date.today().isoformat())
    ap.add_argument("--dry-run", action="store_true")
    a = ap.parse_args()

    row = collect(a.date)
    row["at"] = dt.datetime.now().astimezone().isoformat(timespec="seconds")

    if a.dry_run:
        print(json.dumps(row, ensure_ascii=False))
        return 0

    seen = False
    if os.path.isfile(OUT):
        with open(OUT, "r", errors="replace") as f:
            for l in f:
                if l.strip() and json.loads(l).get("date") == a.date:
                    seen = True
                    break
    if seen:
        print("已存在当天行，跳过:", a.date)
        return 0

    os.makedirs(STATE, exist_ok=True)
    with open(OUT, "a") as f:
        f.write(json.dumps(row, ensure_ascii=False) + "\n")
    print(json.dumps(row, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    sys.exit(main())
