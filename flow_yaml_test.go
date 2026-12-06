package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseFlowTagsAndRepeat(t *testing.T) {
	raw := []byte(`# Tagged flow
appId: com.example
tags: [smoke, "ci"]
---
- repeat:
    times: 3
    commands:
      - tapOn: "Email"
      - inputText: "x"
- assertVisible: "Inbox"
`)
	f, err := parseFlowYAML(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Tags) != 2 || f.Tags[0] != "smoke" || f.Tags[1] != "ci" {
		t.Fatalf("tags = %v", f.Tags)
	}
	if len(f.Steps) != 7 {
		t.Fatalf("steps = %d, want 7: %+v", len(f.Steps), f.Steps)
	}
	if f.Steps[0].Kind != stepTap || f.Steps[1].Kind != stepInput {
		t.Fatalf("repeat order = %+v", f.Steps)
	}
}

func TestParseRunFlowSubflow(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub", "login.yaml")
	if err := os.MkdirAll(filepath.Dir(sub), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sub, []byte("appId: com.example\n---\n- tapOn: \"Email\"\n- inputText: \"a\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	main := filepath.Join(dir, "main.yaml")
	body := `appId: com.example
tags: [regression]
---
- launchApp
- runFlow: sub/login.yaml
- assertVisible: "Inbox"
`
	if err := os.WriteFile(main, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := parseFlowFile(main)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Steps) != 4 || f.Steps[1].Kind != stepTap || f.Steps[2].Kind != stepInput || f.Steps[3].Kind != stepAssert {
		t.Fatalf("steps = %+v", f.Steps)
	}
	if !flowMatchesTags(f, []string{"regression"}, nil) {
		t.Fatal("include tag did not match")
	}
	if flowMatchesTags(f, []string{"smoke"}, nil) {
		t.Fatal("missing tag matched")
	}
	if flowMatchesTags(f, nil, []string{"regression"}) {
		t.Fatal("excluded tag still matched")
	}
}

func TestParseLifecycleCommands(t *testing.T) {
	raw := []byte(`appId: com.example
---
- clearState
- stopApp
- hideKeyboard
- openLink: "https://example.com"
- scrollUntilVisible:
    element:
      text: "Terms"
    direction: DOWN
    timeout: 8000
`)
	f, err := parseFlowYAML(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Steps) != 5 {
		t.Fatalf("steps = %d: %+v", len(f.Steps), f.Steps)
	}
	if f.Steps[0].Kind != stepClear || f.Steps[1].Kind != stepStop || f.Steps[2].Kind != stepHideKbd {
		t.Fatalf("lifecycle order = %+v", f.Steps)
	}
	if f.Steps[3].Kind != stepOpenLink || f.Steps[3].Value != "https://example.com" {
		t.Fatalf("openLink = %+v", f.Steps[3])
	}
	last := f.Steps[4]
	if last.Kind != stepScrollTo || last.Value != "Terms" || last.Direction != "DOWN" || last.TimeoutMS != 8000 {
		t.Fatalf("scrollUntilVisible = %+v", last)
	}
}

func TestParseAssertTimeout(t *testing.T) {
	raw := []byte(`appId: com.example
---
- assertVisible:
    text: "Credits"
    timeout: 45000
- assertNotVisible:
    text: "Credits"
    timeout: 15000
`)
	f, err := parseFlowYAML(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Steps) != 2 {
		t.Fatalf("steps = %+v", f.Steps)
	}
	if f.Steps[0].Kind != stepAssert || f.Steps[0].Value != "Credits" || f.Steps[0].TimeoutMS != 45000 {
		t.Fatalf("assertVisible = %+v", f.Steps[0])
	}
	if f.Steps[1].Kind != stepAssertN || f.Steps[1].Value != "Credits" || f.Steps[1].TimeoutMS != 15000 {
		t.Fatalf("assertNotVisible = %+v", f.Steps[1])
	}
}

func TestParseRunFlowCycle(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.yaml")
	b := filepath.Join(dir, "b.yaml")
	if err := os.WriteFile(a, []byte("- runFlow: b.yaml\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b, []byte("- runFlow: a.yaml\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := parseFlowFile(a); err == nil {
		t.Fatal("expected a runFlow cycle error")
	}
}
