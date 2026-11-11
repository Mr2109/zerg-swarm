package main

import (
	"strings"
	"testing"
)

func validStepsDoc() taskStepsDoc {
	return taskStepsDoc{
		Acceptance: []string{"acceptance-1", "acceptance-2"},
		Steps: []taskStep{
			{N: 1, Do: "do one", Check: "check one", Done: false},
			{N: 2, Do: "do two", Check: "check two", Done: false},
			{N: 3, Do: "do three", Check: "check three", Done: false},
		},
		SplitAllowed: true,
		MaxDepth:     2,
		Depth:        0,
		Mapping: map[int][]int{
			0: {1, 2},
			1: {2, 3},
		},
	}
}

func TestTaskStepsValidateOK(t *testing.T) {
	if err := taskStepsValidate(validStepsDoc()); err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
}

func TestTaskStepsNoShrinkRejects(t *testing.T) {
	parent := validStepsDoc()
	child := validStepsDoc()
	child.Acceptance = []string{"acceptance-1"} // dropped acceptance-2
	err := taskStepsNoShrink(parent, child)
	if err == nil {
		t.Fatal("expected non-nil error, got nil")
	}
	if !strings.Contains(err.Error(), "acceptance-2") {
		t.Fatalf("error must name the dropped acceptance, got %v", err)
	}
}

func TestTaskStepDepthCap(t *testing.T) {
	d := validStepsDoc()
	d.Depth = 3
	d.MaxDepth = 2
	if err := taskStepsValidate(d); err == nil {
		t.Fatal("expected non-nil error for depth cap, got nil")
	}
}

func TestTaskStepsCoverageRejects(t *testing.T) {
	d := validStepsDoc()
	d.Mapping = map[int][]int{
		0: {1},
		// index 1 uncovered
	}
	err := taskStepsCoverage(d)
	if err == nil {
		t.Fatal("expected non-nil error, got nil")
	}
	if !strings.Contains(err.Error(), "acceptance-2") {
		t.Fatalf("error must name the uncovered acceptance, got %v", err)
	}
}
