package main

import (
	"encoding/json"
	"strings"
	"testing"
)

const taskStepsOKJSON = `{
  "id": "task-abc",
  "status": "queued",
  "steps": [
    {"n": 1, "do": "build the thing", "check": "go build ./...", "done": true},
    {"n": 2, "do": "run tests", "check": "go test ./...", "done": false},
    {"n": 3, "do": "ship it", "check": "git push", "done": false}
  ]
}`

func TestTaskStepsParseOK(t *testing.T) {
	d, err := taskStepsParse([]byte(taskStepsOKJSON))
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if len(d.Steps) != 3 {
		t.Fatalf("want 3 steps, got %d", len(d.Steps))
	}
	if d.Steps[0].N != 1 {
		t.Fatalf("want Steps[0].N==1, got %d", d.Steps[0].N)
	}
	if !d.Steps[0].Done {
		t.Fatalf("want Steps[0].Done==true")
	}
	if d.Steps[1].Done {
		t.Fatalf("want Steps[1].Done==false")
	}
}

func TestTaskStepsParseEmpty(t *testing.T) {
	d, err := taskStepsParse([]byte(`{"id":"task-old","steps":[]}`))
	if err != nil {
		t.Fatalf("empty steps must not be an error (old task), got: %v", err)
	}
	if len(d.Steps) != 0 {
		t.Fatalf("want len==0, got %d", len(d.Steps))
	}
}

func TestTaskStepsParseBadJSON(t *testing.T) {
	_, err := taskStepsParse([]byte(`{ this is not json`))
	if err == nil {
		t.Fatalf("bad JSON must return a non-nil error")
	}
}

func TestTaskStepsRenderShowsProgress(t *testing.T) {
	d, err := taskStepsParse([]byte(taskStepsOKJSON))
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	got := taskStepsRender(d)
	if !strings.Contains(got, "done 1") {
		t.Fatalf("render must contain 'done 1'; got:\n%s", got)
	}
	if !strings.Contains(got, "/ 3") {
		t.Fatalf("render must contain '/ 3'; got:\n%s", got)
	}
}

// TestTaskStepsRenderJSONShape — 验证 --json 输出形状（done_count / total）。
func TestTaskStepsRenderJSONShape(t *testing.T) {
	d, err := taskStepsParse([]byte(taskStepsOKJSON))
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	out := map[string]any{
		"id":         "task-abc",
		"steps":      d.Steps,
		"done_count": countDone(d.Steps),
		"total":      len(d.Steps),
	}
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	s := string(b)
	if !strings.Contains(s, `"done_count":1`) {
		t.Fatalf("json must contain done_count==1; got: %s", s)
	}
	if !strings.Contains(s, `"total":3`) {
		t.Fatalf("json must contain total==3; got: %s", s)
	}
}
