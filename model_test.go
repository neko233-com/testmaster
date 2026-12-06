package main

import (
	"strings"
	"testing"
)

func TestLoginSmokeFlow(t *testing.T) {
	a := newApp()
	for i, st := range a.flows[0].Steps {
		ok, msg := a.execStep(st)
		if !ok {
			t.Fatalf("step %d %s: %s", i+1, st.Kind, msg)
		}
	}
	if a.dev.route != "inbox" {
		t.Fatalf("route = %q, want inbox", a.dev.route)
	}
	if !a.dev.hasText("Inbox") {
		t.Fatal("inbox title missing")
	}
}

func TestCreateNoteFlow(t *testing.T) {
	a := newApp()
	for i, st := range a.flows[1].Steps {
		ok, msg := a.execStep(st)
		if !ok {
			t.Fatalf("step %d %s: %s", i+1, st.Kind, msg)
		}
	}
	if len(a.dev.notes) != 4 {
		t.Fatalf("notes = %d, want 4", len(a.dev.notes))
	}
	if a.dev.notes[0].Title != "Untitled note" {
		t.Fatalf("first note = %q", a.dev.notes[0].Title)
	}
}

func TestAssertMissing(t *testing.T) {
	a := newApp()
	ok, msg := a.execStep(Step{Kind: stepAssert, Value: "Checkout"})
	if ok {
		t.Fatal("assert should fail")
	}
	if !strings.Contains(msg, "not found") {
		t.Fatalf("message = %q", msg)
	}
}

func TestInputRequiresFocus(t *testing.T) {
	a := newApp()
	ok, _ := a.execStep(Step{Kind: stepInput, Value: "orphan"})
	if ok {
		t.Fatal("input without focus should fail")
	}
}

func TestTapByID(t *testing.T) {
	a := newApp()
	ok, _ := a.execStep(Step{Kind: stepTap, Value: "signin", ByID: true})
	if ok {
		t.Fatal("sign in with empty fields should fail validation")
	}
	a.dev.email = "a@b.c"
	a.dev.password = "secret"
	ok, msg := a.execStep(Step{Kind: stepTap, Value: "signin", ByID: true})
	if !ok {
		t.Fatalf("tap by id failed: %s", msg)
	}
	if a.dev.route != "inbox" {
		t.Fatalf("route = %q", a.dev.route)
	}
}

func TestYAMLIDSelector(t *testing.T) {
	y := (flow{Name: "ids", Steps: []Step{
		{Kind: stepTap, Value: "signin", ByID: true},
		{Kind: stepAssert, Value: "inbox", ByID: true},
	}}).yaml()
	for _, want := range []string{"- tapOn:\n    id: \"signin\"", "- assertVisible:\n    id: \"inbox\""} {
		if !strings.Contains(y, want) {
			t.Errorf("yaml missing %q:\n%s", want, y)
		}
	}
}

func TestNodeByTextPrefersExact(t *testing.T) {
	d := newMockDevice()
	if n := d.nodeByText("Inbox"); n != nil {
		t.Fatal("Inbox should not exist on the login screen")
	}
	d.route = "inbox"
	d.search = "Q4"
	n := d.nodeByText("Q4 roadmap")
	if n == nil || n.ID != "note-1" {
		t.Fatalf("got %+v", n)
	}
}
