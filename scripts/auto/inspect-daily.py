#!/usr/bin/env python3
# inspect-daily.py —— 体检日报（P0-6）：所有数字从真源现算，✗ 不缓存、不手改
#
# 真源：
#   已审/剩余  ← <状态>/code-audit/coverage.jsonl（末行终态）+ manifest.jsonl
#   新增卡     ← <状态>/code-audit/cards/*.md 的 proposed_severity（按今日 mtime 分）
#   入缺口     ← <状态>/zerg-cli-gaps.jsonl 里 note 含该卡 fingerprint 的条数（读不到就写 unknown）
#   剩余天数   ← 未终态单元数 ÷ 近 7 天日均实审（从 coverage 的 at 现算）
import json, os, re, sys, time, glob

ST = os.environ.get('ZERG_STATE_DIR') or os.path.expanduser('~/.zerg/state')
AUD = os.path.join(ST, 'code-audit')
MAN, COV, CARDS = (os.path.join(AUD, x) for x in ('manifest.jsonl', 'coverage.jsonl', 'cards'))
GAPS = os.path.join(ST, 'zerg-cli-gaps.jsonl')
TERM = {'verified', 'finding', 'waived', 'blocked'}


def load_jsonl(p):
    out = []
    if os.path.isfile(p):
        for line in open(p, encoding='utf-8', errors='replace'):
            line = line.strip()
            if not line:
                continue
            try:
                out.append(json.loads(line))
            except Exception:
                pass
    return out


def main():
    man = load_jsonl(MAN)
    total = len(man)
    if not total:
        print('体检日报：manifest 空（先跑 inspect.py manifest）')
        return 8
    def uk(r):
        base = '%s@%s' % (r['path'], r['sha256'][:16])
        return base + ('#' + r['unit'] if r.get('unit') else '')
    keys = {uk(r) for r in man}
    last = {}
    for row in load_jsonl(COV):
        if row.get('unit_key'):
            last[row['unit_key']] = row
    done = sum(1 for k in keys if last.get(k, {}).get('state') in TERM)
    states = {}
    for k in keys:
        s = last.get(k, {}).get('state')
        if s:
            states[s] = states.get(s, 0) + 1

    today = time.strftime('%Y-%m-%d')
    cards = sorted(glob.glob(os.path.join(CARDS, 'C-*.md')))
    sev_today = {'high': 0, 'medium': 0, 'low': 0, 'suspicion': 0}
    for c in cards:
        if time.strftime('%Y-%m-%d', time.localtime(os.path.getmtime(c))) != today:
            continue
        try:
            head = open(c, encoding='utf-8', errors='replace').read(600)
        except OSError:
            continue
        m = re.search(r'^proposed_severity:\s*(\w+)', head, re.M)
        if m and m.group(1) in sev_today:
            sev_today[m.group(1)] += 1

    # 入缺口：note 里出现卡 fingerprint 的条数（读不到真源就 unknown，不猜 0）
    fps = set()
    for c in cards:
        try:
            head = open(c, encoding='utf-8', errors='replace').read(600)
        except OSError:
            continue
        m = re.search(r'^fingerprint:\s*([0-9a-f]{16,})', head, re.M)
        if m:
            fps.add(m.group(1))
    if os.path.isfile(GAPS):
        blob = open(GAPS, encoding='utf-8', errors='replace').read()
        in_gap = sum(1 for fp in fps if fp in blob)
        gap_note = str(in_gap)
    else:
        gap_note = 'unknown（缺口账读不到）'

    # 剩余天数：近 7 天日均（按 coverage 的 at 分日去重 unit_key）
    by_day = {}
    for k, row in last.items():
        if row.get('state') not in TERM:
            continue
        at = (row.get('at') or '')[:10]
        if at:
            by_day.setdefault(at, set()).add(k)
    recent = sorted(by_day)[-7:]
    per_day = (sum(len(by_day[d]) for d in recent) / len(recent)) if recent else 0
    remain = total - done
    eta = ('%.0f 天' % (remain / per_day)) if per_day > 0 else 'unknown（近 7 天无实审）'

    line = {
        'at': time.strftime('%Y-%m-%dT%H:%M:%S%z'),
        'total': total, 'done': done, 'remain': remain,
        'states': states,
        'cards_today': sev_today,
        'in_gap': gap_note,
        'per_day': round(per_day, 1),
        'eta': eta,
    }
    with open(os.path.join(AUD, 'daily.jsonl'), 'a') as f:
        f.write(json.dumps(line, ensure_ascii=False) + '\n')
    print('体检日报 %s · 已审 %d/%d（剩 %d）· 状态 %s · 今日新增卡 高%d/中%d/低%d/疑似%d · 入缺口 %s · 日均 %.1f · 预计 %s'
          % (today, done, total, remain, json.dumps(states, ensure_ascii=False),
             sev_today['high'], sev_today['medium'], sev_today['low'], sev_today['suspicion'],
             gap_note, per_day, eta))
    return 0


if __name__ == '__main__':
    sys.exit(main())
