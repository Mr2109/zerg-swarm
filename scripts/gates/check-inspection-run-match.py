#!/usr/bin/env python3
# check-inspection-run-match.py —— 「repro 真跑过」的判据（P1-3）
#
# 口径：卡上自写的 rc **不算证据**。证据只认 `scripts/gates/judge-run-ledger.jsonl`
#       里由系统真跑出来的 raw_rc（该账由判官层写入，模型写不进来）。
#
# 匹配规则：
#   · 卡的 check 必须是**在册判据名**（scripts/gates/<名>.py|sh），才可能与 ledger 对上
#   · ledger 取该 gate 的**最后一条**记录；卡的 check_rc 必须与之相等
# 退码：0 全对得上 / 1 不符或卡不合格 / 2 判不了（无 check / 账里没这条 / 卡写的是裸命令）/ 8 读不成
import argparse, json, os, re, sys, tempfile

REPO = os.environ.get('ZERG_MAIN') or os.path.expanduser('~/00Zerg')
LEDGER = os.path.join(REPO, 'scripts', 'gates', 'judge-run-ledger.jsonl')
GATEDIR = os.path.join(REPO, 'scripts', 'gates')


def parse(p):
    txt = open(p, encoding='utf-8', errors='replace').read()
    m = re.match(r'^---\n(.*?)\n---\n', txt, re.S)
    fm = {}
    if m:
        for line in m.group(1).split('\n'):
            if ':' in line:
                k, v = line.split(':', 1)
                fm[k.strip()] = v.strip()
        body = txt[m.end():]
    else:
        body = txt
    cm = re.search(r'##\s*判据\s*\n(.*?)(?:\n##|\Z)', body, re.S)
    fm['_check_body'] = (cm.group(1).strip() if cm else '')
    return fm


def load_ledger(path):
    last = {}
    if not os.path.isfile(path):
        return None
    for line in open(path, encoding='utf-8', errors='replace'):
        line = line.strip()
        if not line:
            continue
        try:
            d = json.loads(line)
        except Exception:
            return 'CORRUPT'
        g = d.get('gate')
        if g:
            last[g] = d
    return last


def in_registry(name):
    return any(os.path.isfile(os.path.join(GATEDIR, name + ext)) for ext in ('.py', '.sh'))


def check_one(card_path, ledger):
    fm = parse(card_path)
    chk = (fm.get('check') or fm.get('_check_body') or '').strip()
    claim = (fm.get('check_rc') or '').strip()
    if not chk:
        return 1, '缺 check'
    name = chk.split()[0]
    if not in_registry(name):
        # 裸命令（go test / zerg …）没有系统存证 ⇒ 判不了，不许当"真跑过"
        return 2, 'check 不是在册判据名（%s）⇒ 无系统存证，判不了' % name
    if name not in ledger:
        return 2, '判据 %s 在账里没有运行记录 ⇒ 判不了' % name
    real = str(ledger[name].get('raw_rc'))
    if claim == '':
        return 1, '卡没写 check_rc（声称 rc 才算证据）'
    if claim != real:
        return 1, 'rc 不符：卡称 %s · 实跑 %s' % (claim, real)
    return 0, 'rc=%s 与存证一致' % real


def run(cards_dir):
    ledger = load_ledger(LEDGER)
    if ledger is None:
        print('缺存证账 %s ⇒ 不给结论' % LEDGER); return 8
    if ledger == 'CORRUPT':
        print('存证账有坏行 ⇒ 不给结论'); return 8
    if not os.path.isdir(cards_dir):
        print('无卡目录 ⇒ 不给结论'); return 8
    cards = sorted(f for f in os.listdir(cards_dir) if f.startswith('C-') and f.endswith('.md'))
    if not cards:
        print('卡 0 张 ⇒ 无事可判'); return 0
    n_red = n_unk = 0
    for f in cards:
        rc, why = check_one(os.path.join(cards_dir, f), ledger)
        if rc == 1:
            n_red += 1; print('  ✗ %s · %s' % (f, why))
        elif rc == 2:
            n_unk += 1; print('  ? %s · %s' % (f, why))
    print('卡 %d · 红 %d · 判不了 %d' % (len(cards), n_red, n_unk))
    return 1 if n_red else (2 if n_unk else 0)


def self_test():
    d = tempfile.mkdtemp()
    led = os.path.join(d, 'ledger.jsonl')
    open(led, 'w').write(json.dumps({'gate': 'check-inspection-coverage', 'raw_rc': 1}) + '\n')
    globals()['LEDGER'] = led
    ok = tot = 0

    def mk(name, check, claim):
        os.makedirs(os.path.join(d, name), exist_ok=True)
        p = os.path.join(d, name, 'C-x.md')
        open(p, 'w').write('---\npath: a.go\nlens: L1\nproposed_severity: high\nfingerprint: %s\nanchor: a.go:1\ncheck: %s\ncheck_rc: %s\n---\n## 症状\nx\n## 复现\ny\n'
                           % ('a' * 64, check, claim))
        return os.path.join(d, name)

    # 格1 正控：check 在册 + rc 与存证一致
    tot += 1; r = run(mk('c1', 'check-inspection-coverage', '1')); ok += (r == 0); print('格1 正控 rc=%d %s' % (r, 'PASS' if r == 0 else 'FAIL'))
    # 格2 负控：rc 不符（卡称 0，实跑 1）
    tot += 1; r = run(mk('c2', 'check-inspection-coverage', '0')); ok += (r == 1); print('格2 负控(rc 不符) rc=%d %s' % (r, 'PASS' if r == 1 else 'FAIL'))
    # 格3 负控：在册但账里无记录 ⇒ 判不了
    tot += 1; r = run(mk('c3', 'check-doc-freshness', '0')); ok += (r == 2); print('格3 负控(无存证) rc=%d %s' % (r, 'PASS' if r == 2 else 'FAIL'))
    # 格4 负控：裸命令 ⇒ 判不了
    tot += 1; r = run(mk('c4', 'go test ./x -run T', '1')); ok += (r == 2); print('格4 负控(裸命令) rc=%d %s' % (r, 'PASS' if r == 2 else 'FAIL'))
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
