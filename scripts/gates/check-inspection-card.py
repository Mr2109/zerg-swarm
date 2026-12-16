#!/usr/bin/env python3
# check-inspection-card.py —— 体检卡闸（P1-2）
#
# 判据（四格，任一不过即红）：
#   ① anchor 可解析：path 在仓内存在，且行号 ≤ 实际行数
#   ② fingerprint 必须能被**重算**出来并与卡上一致（卡自写的 fp 一律拒）
#   ③ 自称 high/medium/low 的卡必须带 repro（无 repro 只能是 suspicion）
#   ④ 卡里出现「已修复」「diff --git」等写面痕迹 ⇒ 整卡作废（只读纪律）
# 退码：0 全过 / 1 有红（逐条点名）/ 8 读不成（不给结论）
import argparse, hashlib, os, re, sys, tempfile

REPO = os.environ.get('ZERG_MAIN') or os.path.expanduser('~/00Zerg')


def parse_card(p):
    txt = open(p, encoding='utf-8', errors='replace').read()
    fm = {}
    m = re.match(r'^---\n(.*?)\n---\n', txt, re.S)
    if m:
        for line in m.group(1).split('\n'):
            if ':' in line:
                k, v = line.split(':', 1)
                fm[k.strip()] = v.strip()
        body = txt[m.end():]
    else:
        body = txt
    sm = re.search(r'##\s*症状\s*\n(.*?)(?:\n##|\Z)', body, re.S)
    fm['_symptom'] = (sm.group(1).strip() if sm else '')
    rm = re.search(r'##\s*复现\s*\n(.*?)(?:\n##|\Z)', body, re.S)
    fm['_repro'] = (rm.group(1).strip() if rm else '')
    fm['_body'] = body
    return fm


def norm(s):
    return re.sub(r'\s+', ' ', (s or '').strip().lower())


def check_card(p):
    fm = parse_card(p)
    bad = []
    path = fm.get('path', '')
    anchor = fm.get('anchor', '')
    # ① anchor
    if not anchor:
        bad.append('缺 anchor')
    else:
        ap = anchor.split(':')[0]
        line = anchor.split(':')[1] if ':' in anchor else '0'
        full = os.path.join(REPO, ap)
        if not os.path.isfile(full):
            bad.append('anchor 指向的件不存在：%s' % ap)
        else:
            try:
                n = sum(1 for _ in open(full, 'rb'))
            except OSError:
                n = 0
            try:
                ln = int(line)
            except ValueError:
                ln = 0
            if ln < 1 or ln > n:
                bad.append('anchor 行号越界：%s（件共 %d 行）' % (anchor, n))
    # ② fingerprint 重算
    want = hashlib.sha256(('%s\x1f%s\x1f%s' % (
        path, fm.get('lens', ''), norm(fm.get('_symptom')))).encode()).hexdigest()
    got = (fm.get('fingerprint') or '').strip()
    if not got:
        bad.append('缺 fingerprint')
    elif got != want:
        bad.append('fingerprint 与重算不符（卡自写）')
    # ③ repro 与 severity
    sev = (fm.get('proposed_severity') or fm.get('severity') or '').strip()
    if sev in ('high', 'medium', 'low') and not fm.get('_repro'):
        bad.append('%s 级卡缺 repro（应降为 suspicion）' % sev)
    # ④ 写面痕迹
    body = fm.get('_body') or ''
    for mark in ('已修复', 'diff --git', '```diff'):
        if mark in body:
            bad.append('含写面痕迹「%s」⇒ 整卡作废' % mark)
    return bad


def run(cards_dir):
    if not os.path.isdir(cards_dir):
        print('无卡目录 ⇒ 不给结论'); return 8
    cards = sorted(f for f in os.listdir(cards_dir) if f.startswith('C-') and f.endswith('.md'))
    if not cards:
        print('卡目录为空 ⇒ 0 张卡（不是错误，但也不等于"审过"）'); return 0
    red = 0
    for f in cards:
        bad = check_card(os.path.join(cards_dir, f))
        if bad:
            red += 1
            print('  ✗ %s' % f)
            for b in bad:
                print('      · %s' % b)
    print('卡 %d 张 · 红 %d 张' % (len(cards), red))
    return 1 if red else 0


def self_test():
    d = tempfile.mkdtemp()
    src = os.path.join(d, 'src.go')
    open(src, 'w').write('\n'.join('// line %d' % i for i in range(1, 21)) + '\n')
    path = os.path.relpath(src, REPO)  # 用它算 fp；anchor 用绝对路径测越界
    sym = '错误被吞掉'

    def mk(name, anchor, fp, sev='high', repro='', extra=''):
        body = ('---\npath: %s\nunit: X\nlens: L1\nproposed_severity: %s\n'
                'fingerprint: %s\nanchor: %s\n---\n\n## 症状\n%s\n\n## 复现\n%s\n%s'
                % (path, sev, fp, anchor, sym, repro, extra))
        p = os.path.join(d, name)
        open(p, 'w').write(body)
        return p

    good_fp = hashlib.sha256(('%s\x1fL1\x1f%s' % (path, norm(sym))).encode()).hexdigest()
    ok = 0; tot = 0
    # 格1 正控
    os.makedirs(os.path.join(d, 'c1'), exist_ok=True)
    mk('c1/C-ok.md', '%s:3' % src, good_fp, repro='go test ./x -run T -v | grep -- --- PASS')
    tot += 1; r = run(os.path.join(d, 'c1')); ok += (r == 0); print('格1 正控 rc=%d %s' % (r, 'PASS' if r == 0 else 'FAIL'))
    # 格2 负控：假 anchor（行号越界）
    os.makedirs(os.path.join(d, 'c2'), exist_ok=True)
    mk('c2/C-badanchor.md', '%s:99999' % src, good_fp, repro='x')
    tot += 1; r = run(os.path.join(d, 'c2')); ok += (r == 1); print('格2 负控(anchor 越界) rc=%d %s' % (r, 'PASS' if r == 1 else 'FAIL'))
    # 格3 负控：fp 自写
    os.makedirs(os.path.join(d, 'c3'), exist_ok=True)
    mk('c3/C-badfp.md', '%s:3' % src, 'f' * 64, repro='x')
    tot += 1; r = run(os.path.join(d, 'c3')); ok += (r == 1); print('格3 负控(fp 自写) rc=%d %s' % (r, 'PASS' if r == 1 else 'FAIL'))
    # 格4 负控：high 但无 repro
    os.makedirs(os.path.join(d, 'c4'), exist_ok=True)
    mk('c4/C-norepro.md', '%s:3' % src, good_fp, repro='')
    tot += 1; r = run(os.path.join(d, 'c4')); ok += (r == 1); print('格4 负控(无 repro) rc=%d %s' % (r, 'PASS' if r == 1 else 'FAIL'))
    # 格5 负控：写面痕迹
    os.makedirs(os.path.join(d, 'c5'), exist_ok=True)
    mk('c5/C-diff.md', '%s:3' % src, good_fp, repro='x', extra='\n已修复\n')
    tot += 1; r = run(os.path.join(d, 'c5')); ok += (r == 1); print('格5 负控(写面痕迹) rc=%d %s' % (r, 'PASS' if r == 1 else 'FAIL'))
    print('自检 %d/%d' % (ok, tot))
    return 0 if ok == tot else 1


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('--cards')
    ap.add_argument('--self-test', action='store_true')
    a = ap.parse_args()
    if a.self_test:
        return self_test()
    st = os.environ.get('ZERG_STATE_DIR') or os.path.expanduser('~/.zerg/state')
    return run(a.cards or os.path.join(st, 'code-audit', 'cards'))


if __name__ == '__main__':
    sys.exit(main())
