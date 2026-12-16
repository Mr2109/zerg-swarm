#!/usr/bin/env python3
"""BFCL 计分器 — 提取代码并执行验证"""

import argparse, json, os, sys, subprocess

def extract_code(generated_code):
    """提取纯代码（去掉 ```python 包裹）"""
    code = generated_code.strip()
    if code.startswith("```python"):
        code = code[len("```python"):]
    if code.startswith("```"):
        code = code[len("```"):]
    if code.endswith("```"):
        code = code[:-len("```")]
    return code.strip()

def execute_test(code, test_input, expected_output_str, timeout=10):
    """执行生成的代码并检查结果"""
    test_script = f"""
{code}

try:
    inputs = {test_input}
    expected = {expected_output_str}
    result = call_add_multiply(*inputs)
    if result == expected:
        print("PASS")
    else:
        print(f"FAIL: 期望 {{expected}}, 得到 {{result}}")
except Exception as e:
    print(f"RUNTIME_ERROR: {{e}}")
"""
    try:
        proc = subprocess.run(
            [sys.executable, "-c", test_script],
            capture_output=True, text=True, timeout=timeout
        )
        output = proc.stdout.strip()
        if "PASS" in output:
            return "PASS", output
        elif "FAIL:" in output:
            return "FAIL", output
        elif "RUNTIME_ERROR:" in output:
            return "RUNTIME_ERROR", output
        elif proc.returncode != 0:
            return "RUNTIME_ERROR", f"{output}\n{proc.stderr.strip()}"
        else:
            return "ERROR_TYPE", output
    except subprocess.TimeoutExpired:
        return "TIMEOUT", "执行超时"
    except Exception as e:
        return "ERROR_TYPE", f"执行异常: {e}"

def score_task(task_dir, cases, result_dir):
    """对单个任务打分"""
    total = len(cases)
    results = []
    stats = {"PASS": 0, "FAIL": 0, "RUNTIME_ERROR": 0, "ERROR_TYPE": 0, "TIMEOUT": 0}

    for case in cases:
        test_id = case.get("test_id", case.get("id", ""))
        test_input = case.get("test_input", "[]")
        expected = case.get("expected_output_str", "[]")
        if not test_input.startswith("["):
            test_input = f"[{test_input}]"

        result_file = os.path.join(task_dir, f"{test_id}.json")
        if not os.path.exists(result_file):
            status = "MISSING"
            detail = "结果文件不存在"
            code_len = 0
        else:
            with open(result_file) as f:
                result = json.load(f)
            generated = result.get("generated_code", "")
            code = extract_code(generated)
            code_len = len(code)

            status, detail = execute_test(code, test_input, expected)
            stats[status] = stats.get(status, 0) + 1

        scored = {
            "test_id": test_id,
            "status": status,
            "detail": detail,
            "generated_code_len": code_len,
        }
        results.append(scored)
        print(f"  [{test_id}] {status} | {detail}")

    accuracy = stats["PASS"] / total * 100 if total > 0 else 0
    print("\n===== 计分结果 =====")
    print(f"总分: {stats['PASS']}/{total} ({accuracy:.1f}%)")
    print(f"PASS: {stats['PASS']}")
    for k, v in stats.items():
        if k != "PASS":
            print(f"  {k}: {v}")

    score_file = os.path.join(result_dir, f"{task_dir.split('/')[-1]}_score.json")
    score_data = {
        "task_id": task_dir.split("/")[-1],
        "total": total,
        "pass_count": stats["PASS"],
        "accuracy": round(accuracy, 1),
        "stats": stats,
        "details": results,
    }
    with open(score_file, "w") as f:
        json.dump(score_data, f, ensure_ascii=False, indent=2)
    print(f"\n计分文件: {score_file}")

def main():
    parser = argparse.ArgumentParser(description="BFCL 计分器")
    # 帮助面与 Go 真搬**逐字**对拍（core/cmd/zerg/bfcl_scorer.go · 钉 py 3.9 版式）：
    # argparse ≥3.10 把小节标题印成 `options:`、≤3.9 印 `optional arguments:` ⇒ 显式钉住标题，
    # 帮助面不随解释器版本漂（本机 PATH `python3` 是 3.14，不钉就与 Go 面分叉）。
    parser._optionals.title = "optional arguments"  # 冒号由 argparse 自己加
    parser.add_argument("--category", required=True)
    parser.add_argument("--cases", required=True)
    parser.add_argument("--result-dir", default="data/results")
    parser.add_argument("--task-id", required=True)
    args = parser.parse_args()

    cases = []
    with open(args.cases) as f:
        for line in f:
            line = line.strip()
            if line:
                cases.append(json.loads(line))

    task_dir = os.path.join(args.result_dir, args.task_id)
    os.makedirs(args.result_dir, exist_ok=True)
    score_task(task_dir, cases, args.result_dir)

if __name__ == "__main__":
    main()
