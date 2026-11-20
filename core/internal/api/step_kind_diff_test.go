package api

import "testing"

// TestCheckStepNeedsNoDiff —— D18 判据②：声明为 check/doc 的步不要求仓库改动；
// 声明为 code 的步必须真改动。实测背景：只读验证步（test -f …）被判改码步 ⇒ 要求 diff ⇒ 永远无产物。
func TestCheckStepNeedsNoDiff(t *testing.T) {
	before := map[string]string{"a.go": "h1"}

	// ① 声明 check ⇒ 不需要 diff，直接算有产物
	stCheck := TaskStep{N: 1, Kind: "check", Do: "test -f .zerg-tree.json", Check: "test -f .zerg-tree.json", OutputKind: "check"}
	if ok, _ := stepCodeArtifactOK(stCheck, before); !ok {
		t.Fatalf("声明 check 的步不该要求仓库改动（实测误杀源头）")
	}

	// ② 声明 doc ⇒ 同样放行
	stDoc := TaskStep{N: 2, Do: "写报告", OutputKind: "doc"}
	if ok, _ := stepCodeArtifactOK(stDoc, before); !ok {
		t.Fatalf("声明 doc 的步不该要求仓库改动")
	}

	// ③ 声明 code ⇒ 不许走「文档步短路」。
	// 注意：这里**不能**断言 stepCodeArtifactOK==false —— 它在取不到 git 状态时按设计返回 true
	//（G17：「宁可放行也不误杀」，真正的拦截交给判据）。所以本条只钉判定函数本身，
	// 「声明 code 且仓库真无改动 ⇒ 判无产物」要等 G17 修好、在真 git 夹具里验。
	stCode := TaskStep{N: 3, Do: "改 core/x.go", OutputKind: "code"}
	if stepIsDocStepFor(stCode) {
		t.Fatalf("声明 code 的步不能被判成文档步（否则无 diff 也算交付）")
	}

	// ④ 未声明 + do 文本是只读词 ⇒ 走关键词兜底，也应放行
	stGuess := TaskStep{N: 4, Do: "核对判据读数"}
	if ok, _ := stepCodeArtifactOK(stGuess, before); !ok {
		t.Fatalf("未声明但 do 是核对类，应走兜底放行")
	}
}
