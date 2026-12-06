package main

import (
	"image/png"
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestViewRenders(t *testing.T) {
	a := newApp()
	a.active = 2 // empty flow: one "Sign in" on screen, none in the step list
	tt := ui.NewTester(a.view, 1440, 920)

	for _, s := range []string{"TestMaster", "Aurora Notes", "Sign in", "Login smoke", "Console"} {
		if !tt.HasText(s) {
			t.Errorf("missing %q", s)
		}
	}
}

func TestLoginByClicking(t *testing.T) {
	a := newApp()
	a.active = 2
	tt := ui.NewTester(a.view, 1440, 920)

	if err := tt.Click("Email"); err != nil {
		t.Fatal(err)
	}
	if !tt.Focused("Email") {
		t.Fatal("email field did not take focus")
	}
	tt.Type("qa@testmaster.dev")

	if err := tt.Click("Password"); err != nil {
		t.Fatal(err)
	}
	if !tt.Focused("Password") {
		t.Fatal("password field did not take focus")
	}
	tt.Type("mygo-rocks")

	if err := tt.Click("Sign in"); err != nil {
		t.Fatal(err)
	}
	if a.dev.route != "inbox" {
		t.Fatalf("route = %q, want inbox (email=%q password=%q)", a.dev.route, a.dev.email, a.dev.password)
	}
	if !tt.HasText("Inbox") {
		t.Error("inbox not shown after sign in")
	}
	if len(a.flows[2].Steps) == 0 || a.flows[2].Steps[len(a.flows[2].Steps)-1].Value != "Sign in" {
		t.Errorf("tap not recorded: %+v", a.flows[2].Steps)
	}
}

func TestSubmitRecordsInput(t *testing.T) {
	a := newApp()
	a.active = 2
	tt := ui.NewTester(a.view, 1440, 920)

	if err := tt.Click("Email"); err != nil {
		t.Fatal(err)
	}
	tt.Type("qa@testmaster.dev")
	tt.Key(0, ui.KeyEnter)

	steps := a.flows[2].Steps
	if len(steps) < 2 {
		t.Fatalf("want tap + input steps, got %+v", steps)
	}
	if steps[len(steps)-1].Kind != stepInput || steps[len(steps)-1].Value != "qa@testmaster.dev" {
		t.Errorf("last step = %+v", steps[len(steps)-1])
	}
	if steps[len(steps)-2].Kind != stepTap {
		t.Errorf("input not preceded by a tap: %+v", steps)
	}
}

func TestSwitchDeviceChrome(t *testing.T) {
	a := newApp()
	a.active = 2
	tt := ui.NewTester(a.view, 1440, 920)

	if err := tt.Click("iPhone 15"); err != nil {
		t.Fatal(err)
	}
	if !a.isIPhone() {
		t.Fatal("device did not switch")
	}
	if !tt.HasText("iOS 18.2") {
		t.Error("iOS metadata not shown")
	}
}

func TestScreenshot(t *testing.T) {
	if os.Getenv("TESTMASTER_SHOT") == "" {
		t.Skip("set TESTMASTER_SHOT=1 to write build/preview*.png")
	}
	a := newApp()
	tt := ui.NewTester(a.view, 1440, 920)
	tt.Frame()
	saveShot(t, tt, "build/preview.png")

	a.rightTab = 1
	tt.Frame()
	saveShot(t, tt, "build/preview-yaml.png")

	a.rightTab = 2
	a.selected = "signin"
	tt.Frame()
	saveShot(t, tt, "build/preview-elements.png")

	a.rightTab = 0
	a.selected = ""
	for _, st := range a.flows[0].Steps {
		if ok, msg := a.execStep(st); !ok {
			t.Fatalf("%s: %s", st.Kind, msg)
		}
	}
	a.logs = []logEntry{
		{at: tt.Now(), ok: true, msg: "launchApp · " + appID},
		{at: tt.Now(), ok: true, msg: `tapOn "Email" · Email focused`},
		{at: tt.Now(), ok: true, msg: `inputText "qa@testmaster.dev" → Email`},
		{at: tt.Now(), ok: true, msg: `tapOn "Sign in" · signed in`},
		{at: tt.Now(), ok: true, msg: "PASS · 7/7 steps · 842 ms"},
	}
	a.result = "PASS"
	a.runTotal, a.runPassed = 7, 7
	a.runDur = 842e6
	tt.Frame()
	saveShot(t, tt, "build/preview-inbox.png")
}

func saveShot(t *testing.T, tt *ui.Tester, path string) {
	t.Helper()
	if err := os.MkdirAll("build", 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestYAMLContainsFlow(t *testing.T) {
	a := newApp()
	y := a.flowYAML()
	for _, want := range []string{"appId: " + appID, "- launchApp", `- tapOn: "Email"`, `- inputText: "qa@testmaster.dev"`, `- assertVisible: "Inbox"`} {
		if !strings.Contains(y, want) {
			t.Errorf("yaml missing %q:\n%s", want, y)
		}
	}
}
