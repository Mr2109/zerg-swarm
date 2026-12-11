// check_freshness_full.go —— 判据 `check-freshness-full`（**收版门** · 2026-10-28 两档制的第二档）。
//
// 为什么有这一件（Mr2109 2026-10-28 拍板逐字）：
//
//	「开发过程中肯定会有很多 bug，**全量只有结束版本时才跑**，而**提交，则尽量节约时间**。」
//
// 所以判据拆两档（口径唯一真源 = `gate_freshness.go` 的 `gateStageCommit` / `gateStageFull`）：
//
//	提交档（`stage=commit`）：`repo commit` 三模式只认它 —— 快速档**阻断步**全 PASS + 指纹相符；
//	全量档（`stage=full`）：**本件只认它** —— 全链步集全在场 + 单测步全 PASS + 指纹逐字相符。
//
// ★ 全量档的判据**一个字没改**（还是原来那三条）：本件只是把「原来塞在提交门里那一套」搬成一道
// 独立可跑的收版门 ⇒ 提交变快，而收版这一档的红线一寸未松。
//
// ★ 收版档：**未过不得标版本** —— 人面逐字打这一句（退码见 `gateFreshnessFullGate` 的注释：
// 0 过 / 1 有全量档记录但红 / 2 没有全量档记录或判不了）。
//
// 纯只读：只算工作树指纹、只读趟目录里的 `results.tsv` + `freshness.json`、只现读门件的步骤表；
// 不跑门、不写盘、不改任何退码。
package main

import (
	"fmt"
	"io"
	"strings"
)

const cffUsage = `check-freshness-full —— 收版门（只认全量档 stage=full）
用法: zerg gate check check-freshness-full [--self-test]
判据: 全链步集全在场 + 单测步全 PASS + 工作树指纹逐字相符（**收版口径，与改前一字不差**）
退码: 0 合格 · 1 有全量档记录但不合格（红）· 2 没有全量档记录 / 判不了（**不得标版本**）
`

// checkFreshnessFullGateMain —— `zerg gate check check-freshness-full` 的判据体（inproc）。
func checkFreshnessFullGateMain(stdout, stderr io.Writer, argv []string) int {
	for _, a := range argv {
		switch strings.TrimSpace(a) {
		case "":
			// 空参不管
		case "--self-test":
			return cffSelfTest(stdout)
		case "-h", "--help":
			fmt.Fprint(stdout, cffUsage)
			return 0
		default:
			fmt.Fprintf(stderr, "check-freshness-full: 不认识参数 %q —— 本判据无旗标（除 `--self-test`）\n%s", a, cffUsage)
			return 2
		}
	}
	return gateFreshnessFullGate(stdout, stderr)
}

// cffCandidate —— 合成一趟（自检用）：步名 ⇒ 状态，外加随件三格。
func cffCandidate(stage, fp string, statuses [][2]string) gateFreshnessCandidate {
	rows := make([]gateResultsRow, 0, len(statuses))
	for _, kv := range statuses {
		rows = append(rows, gateResultsRow{Status: kv[1], Name: kv[0], RC: "0", Secs: "0.00", Log: ""})
	}
	return gateFreshnessCandidate{
		Dir:   "/合成趟/" + stage,
		Rows:  rows,
		Rec:   gateFreshnessRecord{Head: "deadbee", Fingerprint: fp, At: "2026-10-28T00:00:00Z", Stage: stage},
		HasFP: true,
	}
}

// cffSelfTest —— 成对自检（**正控 + 反例探针**）：13 格。
//
// 这一组就是「这个改动会不会让真红的提交档静默通过」的探针：
// 同一套判定函数下，正控（全 PASS + 指纹符）必过，而**任一**红线（FAIL / BLOCKED / 缺步 / 指纹差一字节）
// 必拒且点名到那一格 —— 收版档同理（单测步 BLOCKED 必拒）。
func cffSelfTest(stdout io.Writer) int {
	n, bad := 0, 0
	check := func(name string, ok bool) {
		n++
		st := "✓"
		if !ok {
			st, bad = "✗", bad+1
		}
		fmt.Fprintf(stdout, "  %s %s\n", st, name)
	}
	fp := strings.Repeat("a", 64)
	other := strings.Repeat("a", 63) + "b" // 只差一字节
	fastReq := [][2]string{
		{"gofmt -l core", "PASS"},
		{"core: darwin build ./...", "PASS"},
		{"门① 覆盖：构建清单目录 + 脚本接线（阻断）", "PASS"},
	}
	req := []string{"gofmt -l core", "core: darwin build ./...", "门① 覆盖：构建清单目录 + 脚本接线（阻断）"}
	unit := []string{"core: go test ./... -count=1"}

	// ① 正控：提交档 3 步全 PASS + 指纹符 ⇒ 过（**只需要快速档那批，不需要全链**）
	ok, ds := gateFreshnessVerdict(cffCandidate("commit", fp, fastReq), gateStageCommit, req, nil, fp)
	check("① 提交档正控：必需集全 PASS + 指纹符 ⇒ 过（不要求全链 223 步）", ok && len(ds) == 0)

	// ② 负控：某条阻断步 FAIL ⇒ **拒且点名该步**
	mut := append([][2]string{}, fastReq...)
	mut[1][1] = "FAIL"
	ok, ds = gateFreshnessVerdict(cffCandidate("commit", fp, mut), gateStageCommit, req, nil, fp)
	check("② 负控：阻断步 FAIL ⇒ 拒 + 点名「core: darwin build ./...」",
		!ok && strings.Contains(strings.Join(ds, " "), "core: darwin build ./..."))

	// ③ 负控：某条阻断步 BLOCKED ⇒ **拒且点名**（不给结论 ≠ 绿）
	mut = append([][2]string{}, fastReq...)
	mut[0][1] = "BLOCKED"
	ok, ds = gateFreshnessVerdict(cffCandidate("commit", fp, mut), gateStageCommit, req, nil, fp)
	check("③ 负控：阻断步 BLOCKED ⇒ 拒 + 点名「gofmt -l core」且写明不给结论 ≠ 绿",
		!ok && strings.Contains(strings.Join(ds, " "), "gofmt -l core") && strings.Contains(strings.Join(ds, " "), "BLOCKED"))

	// ④ 负控：必需集缺步 ⇒ **拒且点名缺哪一步**
	ok, ds = gateFreshnessVerdict(cffCandidate("commit", fp, fastReq[:2]), gateStageCommit, req, nil, fp)
	check("④ 负控：必需集缺步 ⇒ 拒 + 点名缺的那一步",
		!ok && strings.Contains(strings.Join(ds, " "), "门① 覆盖"))

	// ⑤ 负控：指纹只差一字节 ⇒ 拒
	ok, ds = gateFreshnessVerdict(cffCandidate("commit", other, fastReq), gateStageCommit, req, nil, fp)
	check("⑤ 负控：指纹差一字节 ⇒ 拒", !ok && strings.Contains(strings.Join(ds, " "), "指纹不符"))

	// ⑥ 旧记录（无 stage 格）⇒ 按全量档读
	legacy := cffCandidate("", fp, fastReq)
	check("⑥ 旧记录无 `stage` 格 ⇒ 按全量档读（stage() == full）", legacy.stage() == gateStageFull)

	// ⑦ 未知档名（拼错）⇒ 也按全量档读（取严）
	weird := cffCandidate("comit", fp, fastReq)
	check("⑦ 档名拼错（未知值）⇒ 按全量档读（取严，不放宽）", weird.stage() == gateStageFull)

	// ⑧ 档位归属：只有显式 `--fast` 记提交档
	check("⑧ `gate run --fast` ⇒ 记提交档；无 `--fast` ⇒ 记全量档",
		gateStageOfRunTail([]string{"--fast"}) == gateStageCommit &&
			gateStageOfRunTail([]string{"--outdir", "/tmp/x"}) == gateStageFull &&
			gateStageOfRunTail([]string{"--no-fast"}) == gateStageFull)

	// ⑨ 只报告步 FAIL **不进**必需集 ⇒ 提交档仍过（必需集只取阻断档）
	withReport := append([][2]string{}, fastReq...)
	withReport = append(withReport, [2]string{"docs: glossary 术语表 zh+en（只报告）", "FAIL"})
	ok, _ = gateFreshnessVerdict(cffCandidate("commit", fp, withReport), gateStageCommit, req, nil, fp)
	check("⑨ 只报告步 FAIL 不入必需集 ⇒ 提交档仍过（判据只收阻断档）", ok)

	// ⑩ 全量档正控：全链三步 + 单测步全 PASS + 指纹符 ⇒ 过
	fullReq := [][2]string{
		{"gofmt -l core", "PASS"},
		{"core: darwin build ./...", "PASS"},
		{"门① 覆盖：构建清单目录 + 脚本接线（阻断）", "PASS"},
		{"core: go test ./... -count=1", "PASS"},
	}
	ok, ds = gateFreshnessVerdict(cffCandidate("full", fp, fullReq), gateStageFull,
		append(append([]string{}, req...), "core: go test ./... -count=1"), unit, fp)
	check("⑩ 全量档正控：全链在场 + 单测 PASS + 指纹符 ⇒ 过", ok && len(ds) == 0)

	// ⑪ 全量档负控：单测步 BLOCKED ⇒ 拒且点名
	mut = append([][2]string{}, fullReq...)
	mut[3][1] = "BLOCKED"
	ok, ds = gateFreshnessVerdict(cffCandidate("full", fp, mut), gateStageFull,
		append(append([]string{}, req...), "core: go test ./... -count=1"), unit, fp)
	check("⑪ 全量档负控：单测步 BLOCKED ⇒ 拒 + 点名单测步",
		!ok && strings.Contains(strings.Join(ds, " "), "单测步未全通过"))

	// ⑫ 全量档负控：提交档那一趟（只有快速档批）**不许**冒充全量档
	ok, ds = gateFreshnessVerdict(cffCandidate("commit", fp, fastReq), gateStageFull,
		append(append([]string{}, req...), "core: go test ./... -count=1"), unit, fp)
	check("⑫ 全量档：只跑了快速档的趟 ⇒ 拒（缺步点名）", !ok && strings.Contains(strings.Join(ds, " "), "全量档缺步"))

	// ⑬ 模式闭集：表外模式 ⇒ known=false（不静默按 rc 处理）
	if b, known := gateStepModeBlocking("tri-report"); b || !known {
		bad++
	}
	if b, known := gateStepModeBlocking("rc"); !b || !known {
		bad++
	}
	if _, known := gateStepModeBlocking("rc-report"); known {
		bad++
	}
	check("⑬ 模式闭集：tri-report 不入必需集 · rc 阻断 · 表外模式响亮失败", bad == 0)

	if bad == 0 {
		fmt.Fprintf(stdout, "自检结论: 全过（%d 格成对正负控）\n", n)
		return 0
	}
	fmt.Fprintf(stdout, "自检结论: 不过（%d 格 · %d 格红）\n", n, bad)
	return 1
}
