package api

import "testing"

func TestStepIsDocStepFor(t *testing.T) {
	cases := []struct {
		name string
		st   TaskStep
		want bool
	}{
		{"doc优先压过code", TaskStep{Doc: true, OutputKind: "code"}, true},
		{"check声明", TaskStep{OutputKind: "check"}, true},
		{"code声明压过do文本", TaskStep{OutputKind: "code", Do: "写文档说明"}, false},
		{"空声明加非文档措辞", TaskStep{OutputKind: "", Do: "改一件"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := stepIsDocStepFor(c.st); got != c.want {
				t.Errorf("stepIsDocStepFor(%+v) = %v, want %v", c.st, got, c.want)
			}
		})
	}
}
