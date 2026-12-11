package main

import (
	"strings"
	"testing"
)

// noStepsDoc —— 无步清单（老任务）。
func noStepsDoc() taskStepsDoc {
	return taskStepsDoc{Steps: nil}
}

// allDoneDoc —— 有步且全部 done。
func allDoneDoc() taskStepsDoc {
	return taskStepsDoc{
		Steps: []taskStep{
			{N: 1, Do: "do one", Check: "check one", Done: true},
			{N: 2, Do: "do two", Check: "check two", Done: true},
			{N: 3, Do: "do three", Check: "check three", Done: true},
		},
	}
}

// someUndoneDoc —— 第 2、3 步未 done。
func someUndoneDoc() taskStepsDoc {
	return taskStepsDoc{
		Steps: []taskStep{
			{N: 1, Do: "do one", Check: "check one", Done: true},
			{N: 2, Do: "do two", Check: "check two", Done: false},
			{N: 3, Do: "do three", Check: "check three", Done: false},
		},
	}
}

// singleUndoneDoc —— 只有第 1 步未 done。
func singleUndoneDoc() taskStepsDoc {
	return taskStepsDoc{
		Steps: []taskStep{
			{N: 1, Do: "do one", Check: "check one", Done: false},
			{N: 2, Do: "do two", Check: "check two", Done: true},
			{N: 3, Do: "do three", Check: "check three", Done: true},
		},
	}
}

func TestTaskStepsDoneGateNoSteps(t *testing.T) {
	if err := taskStepsDoneGate(noStepsDoc()); err != nil {
		t.Fatalf("expected nil (old task, no step list), got %v", err)
	}
}

func TestTaskStepsDoneGateAllDone(t *testing.T) {
	if err := taskStepsDoneGate(allDoneDoc()); err != nil {
		t.Fatalf("expected nil (all steps done), got %v", err)
	}
}

func TestTaskStepsDoneGateSomeUndone(t *testing.T) {
	err := taskStepsDoneGate(someUndoneDoc())
	if err == nil {
		t.Fatal("expected non-nil error, got nil")
	}
	msg := err.Error()
	if !strings.Contains(msg, "N=2") {
		t.Fatalf("error must name N=2, got %q", msg)
	}
	if !strings.Contains(msg, "N=3") {
		t.Fatalf("error must name N=3, got %q", msg)
	}
}

func TestTaskStepsDoneGateSingleUndone(t *testing.T) {
	err := taskStepsDoneGate(singleUndoneDoc())
	if err == nil {
		t.Fatal("expected non-nil error, got nil")
	}
	if !strings.Contains(err.Error(), "N=1") {
		t.Fatalf("error must name N=1, got %q", err.Error())
	}
}
