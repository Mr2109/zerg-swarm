#!/usr/bin/env python3
"""对话效率四指标 · 只读诊断脚本（不改产品代码）

数据源
  · ~/.zerg-chat/chat.db 的 messages 表
      字段: id, session_id, role, content, pruned_content, reasoning,
            tool_calls, tool_name, tool_call_id, model, token_count,
            active, compacted, image_path, parent_message_id, step_index,
            timestamp (REAL，Unix 纪元秒)
  · ~/.zerg/state/zerg-runs.jsonl （一行一条执行事实：task_id/slice_id/attempt/status/exit_kind/delivered/first_round_wrote/duration_s/ts）

四个指标（按 --since YYYY-MM-DD 过滤，缺省今天）
  1. 单任务平均工具回执长度: role=tool 的 content 字符数，按 session 分组先
     求该 session 均值，再跨 session 求均值。
  2. 探索轮数: 单 session 内，第一条 assistant 消息的 tool_calls 里首次出现
     写类工具（函数名含 write/patch/edit）之前，role=tool 的条数；按 session 求均值。
  3. 首次落盘时间: 单 session 第一条 user 消息 → 第一条写类工具消息（分钟）；
     没写盘记 None。
  4. 一次成率: zerg-runs.jsonl 里 status=done 且 attempt<=1 的行 / 总行；另输出重试分布（attempt 1/2/3+）。

缺数据如实写 n/a，绝不编。
"""
import argparse
import datetime as dt
import json
import os
import re
import sqlite3
import sys

WRITE_TOOL = re.compile(r"\b(write|write_file|append_edit|patch|edit|create_file|web_search|web_fetch|web_fetch_page)\b")

# 写类函数名的字面清单（tool_calls 里 function.name 用）
WRITE_FN_NAMES = {"write", "write_file", "append_edit", "edit", "patch", "create_file",
                  "web_search", "web_fetch", "web_fetch_page"}


def load_messages(db_path, since):
    """返回按 session_id 分组的有序消息列表（按 timestamp 升序）。"""
    conn = sqlite3.connect(db_path)
    conn.row_factory = sqlite3.Row
    cur = conn.cursor()
    since_ts = dt.datetime(since.year, since.month, since.day).timestamp()
    try:
        cur.execute(
            """SELECT id, session_id, role, content, tool_name, tool_call_id,
                      tool_calls, timestamp
               FROM messages
               WHERE ? <= timestamp
               ORDER BY session_id, timestamp""",
            (since_ts,),
        )
        rows = cur.fetchall()
    except sqlite3.OperationalError as e:
        # messages 表不存在或列缺失 ⇒ 直接判缺数据
        conn.close()
        raise NoData(f"messages 表读不到: {e}") from e

    sessions = {}
    for r in rows:
        sid = r["session_id"]
        sessions.setdefault(sid, []).append(dict(r))
    conn.close()
    return sessions


def tool_calls_is_write(msg):
    """assistant 消息的 tool_calls 是否含写类工具。"""
    tc = msg.get("tool_calls") or ""
    try:
        arr = json.loads(tc)
    except (ValueError, TypeError):
        arr = None
    if isinstance(arr, list):
        for item in arr:
            if not isinstance(item, dict):
                continue
            fn = item.get("function")
            name = None
            if isinstance(fn, dict):
                name = fn.get("name")
            elif isinstance(fn, str):
                name = fn
            if name in WRITE_FN_NAMES:
                return True
        return False
    # 解析失败 ⇒ 退回到字面搜索（function.name 里出现写类名）
    return bool(WRITE_TOOL.search(tc))


def tool_msg_is_write(msg):
    """role=tool 的消息是否对应写类工具（看 tool_name 列）。"""
    name = (msg.get("tool_name") or "").lower()
    return name in {x.lower() for x in WRITE_FN_NAMES} or bool(WRITE_TOOL.search(name))


def first_write_index(msgs):
    """返回第一条写类工具消息的下标（assistant 的 tool_calls 或 tool 消息），否则 None。"""
    for i, m in enumerate(msgs):
        role = (m.get("role") or "").lower()
        if role == "assistant" and tool_calls_is_write(m):
            return i
        if role == "tool" and tool_msg_is_write(m):
            return i
    return None


def metric_tool_reply_len(sessions):
    """指标 1：单任务平均工具回执长度。"""
    per_session = []
    for sid, msgs in sessions.items():
        tool_msgs = [m for m in msgs if (m.get("role") or "").lower() == "tool"]
        if not tool_msgs:
            continue
        lens = [len((m.get("content") or "") or "") for m in tool_msgs]
        per_session.append(sum(lens) / len(lens))
    if not per_session:
        return None, 0
    return sum(per_session) / len(per_session), len(per_session)


def metric_exploration(sessions):
    """指标 2：探索轮数（每 session 首次写盘前的 tool 条数，跨 session 均值）。"""
    per_session = []
    for sid, msgs in sessions.items():
        wi = first_write_index(msgs)
        if wi is None:
            continue
        tool_before = sum(1 for i, m in enumerate(msgs) if i < wi and (m.get("role") or "").lower() == "tool")
        per_session.append(tool_before)
    if not per_session:
        return None, 0
    return sum(per_session) / len(per_session), len(per_session)


def metric_first_write(sessions):
    """指标 3：首次落盘时间（分钟）。无 user 起始或无写盘 ⇒ None。"""
    values = []
    for sid, msgs in sessions.items():
        if not msgs:
            continue
        first_user = next((m for m in msgs if (m.get("role") or "").lower() == "user"), None)
        if first_user is None:
            continue
        wi = first_write_index(msgs)
        if wi is None:
            values.append(None)
            continue
        t0 = first_user["timestamp"]
        t1 = msgs[wi]["timestamp"]
        values.append((t1 - t0) / 60.0)
    valid = [v for v in values if v is not None]
    if not valid:
        return None, len(values)
    return sum(valid) / len(valid), len(values)


def load_runs():
    """读 zerg-runs.jsonl（一行一条执行事实）。
    返回解析行列表；文件不存在时返回 None（区别于空列表）。"""
    p = os.environ.get("ZERG_RUNS_PATH")
    if not p:
        home = os.path.expanduser("~")
        p = os.path.join(home, ".zerg", "state", "zerg-runs.jsonl")
    if not os.path.exists(p):
        return None
    runs = []
    try:
        with open(p, "r", encoding="utf-8") as f:
            for line in f:
                line = line.strip()
                if not line:
                    continue
                try:
                    runs.append(json.loads(line))
                except ValueError:
                    continue
    except OSError as e:
        raise NoData(f"读不到执行账 {p}: {e}") from e
    return runs


def metric_first_success_runs(runs):
    """指标 4：一次成率（status=done 且 attempt<=1 / 总行数）。
    返回 (value, total, retry_dist)；无数据（文件缺/空）时 value=None。
    retry_dist={"1":n,"2":n,"3+":n}，attempt<=1 归入 "1"（与一次成率口径一致）。"""
    if not runs:
        return None, 0, {}
    total = len(runs)
    good = sum(1 for r in runs if r.get("status") == "done" and (r.get("attempt") or 0) <= 1)
    retry_dist = {"1": 0, "2": 0, "3+": 0}
    for r in runs:
        a = r.get("attempt") or 0
        if a <= 1:
            retry_dist["1"] += 1
        elif a == 2:
            retry_dist["2"] += 1
        else:
            retry_dist["3+"] += 1
    return good / total, total, retry_dist


class NoData(Exception):
    pass


def fmt_metric(name, value, sample):
    """格式化一行：值 + 样本数。"""
    if value is None:
        if name == "一次成率":
            return "n/a（zerg-runs.jsonl 尚未产生数据）", sample
        return f"n/a (样本 {sample})", sample
    if name == "一次成率":
        return f"{value * 100:.2f}% ({value:.4f}) · 样本 {sample}", sample
    if name == "首次落盘时间":
        return f"{value:.2f} 分钟 · 样本 {sample}", sample
    if name == "单任务平均工具回执长度":
        return f"{value:.2f} 字符 · 样本 {sample}", sample
    if name == "探索轮数":
        return f"{value:.2f} 条 · 样本 {sample}", sample
    return f"{value} · 样本 {sample}", sample


def render_table(metrics):
    """metrics = [(name, value, sample), ...]，返回表格字符串。"""
    cols = [("指标", 14), ("值", 40), ("样本数", 10)]
    rows = []
    for name, value, sample in metrics:
        disp, _ = fmt_metric(name, value, sample)
        rows.append((name, disp, str(sample)))
    widths = [v for _, v in cols]
    lines = []
    header = "  ".join(ljust(k, widths[i]) for i, (k, _) in enumerate(cols))
    lines.append(header)
    lines.append("  ".join("-" * widths[i] for i, _ in enumerate(cols)))
    for r in rows:
        lines.append("  ".join(ljust(r[i], widths[i]) for i in range(3)))
    return "\n".join(lines)


def ljust(s, w):
    s = str(s)
    return s + " " * max(0, w - len(s))


def main():
    ap = argparse.ArgumentParser(description="对话效率四指标（只读诊断）")
    ap.add_argument("--since", help="起始日期 YYYY-MM-DD（缺省今天）")
    ap.add_argument("--json", action="store_true", help="以 JSON 输出")
    ap.add_argument("--db", help="覆盖 chat.db 路径（默认 ZERG_CHAT_DB_PATH 或 ~/.zerg-chat/chat.db）")
    args = ap.parse_args()

    if args.since:
        try:
            since = dt.datetime.strptime(args.since, "%Y-%m-%d").date()
        except ValueError:
            print(f"--since 格式错: {args.since}（要 YYYY-MM-DD）", file=sys.stderr)
            sys.exit(64)
    else:
        since = dt.date.today()

    db_path = args.db or os.environ.get("ZERG_CHAT_DB_PATH") or os.path.join(
        os.path.expanduser("~"), ".zerg-chat", "chat.db"
    )
    if not os.path.exists(db_path):
        if args.json:
            print(json.dumps({"error": f"chat.db 不存在: {db_path}", "since": str(since)}, ensure_ascii=False))
        else:
            print(f"缺数据: chat.db 不存在 → {db_path}", file=sys.stderr)
        sys.exit(8)

    try:
        sessions = load_messages(db_path, since)
    except NoData as e:
        if args.json:
            print(json.dumps({"error": str(e), "since": str(since)}, ensure_ascii=False))
        else:
            print(f"缺数据: {e}", file=sys.stderr)
        sys.exit(8)

    runs = load_runs()
    tool_len_v, tool_len_n = metric_tool_reply_len(sessions)
    explore_v, explore_n = metric_exploration(sessions)
    first_write_v, first_write_n = metric_first_write(sessions)
    success_v, success_n, retry_dist = metric_first_success_runs(runs)

    metrics = [
        ("单任务平均工具回执长度", tool_len_v, tool_len_n),
        ("探索轮数", explore_v, explore_n),
        ("首次落盘时间", first_write_v, first_write_n),
        ("一次成率", success_v, success_n),
    ]

    if args.json:
        out = {
            "since": str(since),
            "db": db_path,
            "sessions": len(sessions),
            "metrics": {
                "tool_reply_len": {
                    "name": "单任务平均工具回执长度",
                    "value": (round(tool_len_v, 4) if tool_len_v is not None else None),
                    "sample": tool_len_n,
                },
                "exploration": {
                    "name": "探索轮数",
                    "value": (round(explore_v, 4) if explore_v is not None else None),
                    "sample": explore_n,
                },
                "first_write": {
                    "name": "首次落盘时间",
                    "value": (round(first_write_v, 4) if first_write_v is not None else None),
                    "sample": first_write_n,
                },
                "first_success": {
                    "name": "一次成率",
                    "value": (round(success_v, 4) if success_v is not None else None),
                    "sample": success_n,
                    "retry_dist": retry_dist if retry_dist else None,
                },
            },
        }
        print(json.dumps(out, ensure_ascii=False, indent=2))
    else:
        print(f"对话效率指标 · since={since} · chat.db={db_path} · 命中 session 数={len(sessions)}")
        print()
        print(render_table(metrics))
        if retry_dist:
            print(
                f"重试分布 (attempt): 1={retry_dist['1']}  "
                f"2={retry_dist['2']}  "
                f"3+={retry_dist['3+']}"
            )


if __name__ == "__main__":
    main()

