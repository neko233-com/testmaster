package main

import (
	"archive/zip"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const sampleHierarchy = `<?xml version='1.0' encoding='UTF-8' standalone='yes' ?>
<hierarchy rotation="0">
  <node index="0" text="" resource-id="" class="android.widget.FrameLayout" package="com.example" content-desc="" clickable="false" enabled="true" bounds="[0,0][1080,2400]">
    <node index="0" text="Sign in" resource-id="com.example:id/signin" class="android.widget.Button" package="com.example" content-desc="" clickable="true" enabled="true" bounds="[80,1800][1000,1920]" />
    <node index="1" text="Email" resource-id="com.example:id/email" class="android.widget.EditText" package="com.example" content-desc="Email field" clickable="true" enabled="true" bounds="[80,900][1000,1000]" />
    <node index="2" text="Email" resource-id="" class="android.widget.TextView" package="com.example" content-desc="" clickable="false" enabled="true" bounds="[80,820][300,880]" />
    <node index="3" text="" resource-id="" class="android.widget.ImageView" package="com.example" content-desc="" clickable="false" enabled="true" bounds="[0,0][1080,2400]" />
  </node>
</hierarchy>`

func TestParseBounds(t *testing.T) {
	r := parseBounds("[80,1800][1000,1920]")
	if r != (Rect{X1: 80, Y1: 1800, X2: 1000, Y2: 1920}) {
		t.Fatalf("rect = %+v", r)
	}
	if !r.Contains(90, 1810) || r.Contains(1000, 1920) {
		t.Fatal("contains is wrong")
	}
	if r.W() != 920 || r.H() != 120 {
		t.Fatalf("size = %d×%d", r.W(), r.H())
	}
}

func TestParseHierarchy(t *testing.T) {
	h, err := parseHierarchy([]byte(sampleHierarchy))
	if err != nil {
		t.Fatal(err)
	}
	if h.Width != 1080 || h.Height != 2400 {
		t.Fatalf("size = %d×%d", h.Width, h.Height)
	}
	if len(h.Elements) != 3 {
		t.Fatalf("elements = %d, want 3 (decorative node filtered): %+v", len(h.Elements), h.Elements)
	}
	// The full-screen decorative image is not meaningful, but the text/click
	// nodes are; the duplicate "Email" label is kept for selector fallback.
	if h.Elements[0].Text != "Sign in" || !h.Elements[0].Clickable {
		t.Fatalf("first element = %+v", h.Elements[0])
	}
	if h.Elements[1].ID != "com.example:id/email" {
		t.Fatalf("email id = %q", h.Elements[1].ID)
	}
}

func TestSelectorForElement(t *testing.T) {
	h, _ := parseHierarchy([]byte(sampleHierarchy))
	sign := h.Elements[0]
	v, byID, point := selectorForElement(sign, h.Elements, h.Width, h.Height)
	if v != "Sign in" || byID || point != "" {
		t.Fatalf("unique text selector = %q %v %q", v, byID, point)
	}

	emailField := h.Elements[1] // duplicate visible text "Email", unique content-desc
	v, byID, point = selectorForElement(emailField, h.Elements, h.Width, h.Height)
	if v != "Email field" || byID || point != "" {
		t.Fatalf("duplicate text should use unique desc, got %q %v %q", v, byID, point)
	}

	dupA := UIElement{Text: "Email", ID: "com.example:id/a", Bounds: Rect{X1: 1, Y1: 1, X2: 10, Y2: 10}}
	dupB := UIElement{Text: "Email", Bounds: Rect{X1: 2, Y1: 2, X2: 12, Y2: 12}}
	v, byID, point = selectorForElement(dupA, []UIElement{dupA, dupB}, 100, 100)
	if v != "com.example:id/a" || !byID || point != "" {
		t.Fatalf("duplicate text without desc should use id, got %q %v %q", v, byID, point)
	}

	onlyText := UIElement{Text: "Continue", Bounds: Rect{X1: 100, Y1: 200, X2: 300, Y2: 280}}
	v, byID, point = selectorForElement(onlyText, []UIElement{onlyText}, 1000, 2000)
	if v != "Continue" || byID || point != "" {
		t.Fatalf("single text = %q %v %q", v, byID, point)
	}

	anonymous := UIElement{Bounds: Rect{X1: 500, Y1: 1000, X2: 600, Y2: 1100}}
	v, byID, point = selectorForElement(anonymous, []UIElement{anonymous}, 1000, 2000)
	if v != "" || byID || point != "55.0%,52.5%" {
		t.Fatalf("anonymous point = %q %v %q", v, byID, point)
	}
}

func TestElementBySelector(t *testing.T) {
	h, _ := parseHierarchy([]byte(sampleHierarchy))
	el := elementBySelector(h.Elements, Step{Kind: stepTap, Value: "Sign in"})
	if el == nil || el.Text != "Sign in" {
		t.Fatalf("text lookup = %+v", el)
	}
	el = elementBySelector(h.Elements, Step{Kind: stepTap, Value: "com.example:id/email", ByID: true})
	if el == nil || el.ID != "com.example:id/email" {
		t.Fatalf("id lookup = %+v", el)
	}
	if el := elementBySelector(h.Elements, Step{Kind: stepTap, Value: "Nope"}); el != nil {
		t.Fatalf("unexpected = %+v", el)
	}
}

func TestParsePoint(t *testing.T) {
	x, y, err := parsePoint("50%,25%", 1000, 2000)
	if err != nil || x != 500 || y != 500 {
		t.Fatalf("point = %d,%d %v", x, y, err)
	}
	x, y, err = parsePoint("120,240", 1000, 2000)
	if err != nil || x != 120 || y != 240 {
		t.Fatalf("pixel point = %d,%d %v", x, y, err)
	}
	x, y, err = parsePoint("0.5,0.5", 1000, 2000)
	if err != nil || x != 500 || y != 1000 {
		t.Fatalf("fraction point = %d,%d %v", x, y, err)
	}
	if _, _, err := parsePoint("oops", 1000, 2000); err == nil {
		t.Fatal("bad point should fail")
	}
}

func TestEscapeADBText(t *testing.T) {
	got := escapeADBText("hello world")
	if got != "hello%sworld" {
		t.Fatalf("spaces = %q", got)
	}
	got = escapeADBText(`a&b;c`)
	if got != `a\&b\;c` {
		t.Fatalf("shell chars = %q", got)
	}
}

func TestSwipeVector(t *testing.T) {
	x1, y1, x2, y2 := swipeVector("UP", 1000, 2000)
	if x1 != 500 || y1 != 1500 || x2 != 500 || y2 != 500 {
		t.Fatalf("up = %d,%d %d,%d", x1, y1, x2, y2)
	}
	x1, y1, x2, y2 = swipeVector("LEFT", 1000, 2000)
	if x1 != 800 || x2 != 200 || y1 != 1000 || y2 != 1000 {
		t.Fatalf("left = %d,%d %d,%d", x1, y1, x2, y2)
	}
}

func TestFitSize(t *testing.T) {
	w, h := fitSize(282, 542, 1080, 2400)
	if h != 542 {
		t.Fatalf("height = %v, want 542", h)
	}
	if w < 243 || w > 245 {
		t.Fatalf("width = %v, want ~243.9", w)
	}
}

func TestParseFlowYAML(t *testing.T) {
	src := `appId: com.example.app
name: Checkout smoke
---
- launchApp
- tapOn: "Email"
- inputText: "qa@example.com"
- tapOn:
    point: "42.0%,73.0%"
- swipe:
    direction: "UP"
    duration: 400
- assertVisible:
    id: "com.example:id/inbox"
- assertNotVisible: "Error"
- eraseText: 12
- pressKey: "ENTER"
- takeScreenshot: "checkout"
`
	f, err := parseFlowYAML([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if f.AppID != "com.example.app" || f.Name != "Checkout smoke" || len(f.Steps) != 10 {
		t.Fatalf("flow = %+v", f)
	}
	if f.Steps[3].Point != "42.0%,73.0%" {
		t.Fatalf("point step = %+v", f.Steps[3])
	}
	if f.Steps[4].Direction != "UP" || f.Steps[4].DurationMS != 400 {
		t.Fatalf("swipe step = %+v", f.Steps[4])
	}
	if !f.Steps[5].ByID || f.Steps[5].Value != "com.example:id/inbox" {
		t.Fatalf("assert id step = %+v", f.Steps[5])
	}
	if f.Steps[7].Count != 12 || f.Steps[8].Value != "ENTER" {
		t.Fatalf("erase/press = %+v %+v", f.Steps[7], f.Steps[8])
	}
}

func TestFlowYAMLRoundTrip(t *testing.T) {
	orig := flow{Name: "Round trip", AppID: "com.example.app", Steps: []Step{
		{Kind: stepLaunch},
		{Kind: stepTap, Value: "Sign in"},
		{Kind: stepTap, Value: "com.example:id/email", ByID: true},
		{Kind: stepTap, Point: "50.0%,25.0%"},
		{Kind: stepInput, Value: "a b"},
		{Kind: stepSwipe, Direction: "LEFT", DurationMS: 250},
		{Kind: stepAssert, Value: "Inbox"},
		{Kind: stepAssertN, Value: "Error"},
		{Kind: stepErase, Count: 3},
		{Kind: stepPress, Value: "BACK"},
	}}
	parsed, err := parseFlowYAML([]byte(orig.yaml()))
	if err != nil {
		t.Fatal(err)
	}
	if parsed.AppID != orig.AppID || parsed.Name != orig.Name || len(parsed.Steps) != len(orig.Steps) {
		t.Fatalf("parsed = %+v", parsed)
	}
	for i := range orig.Steps {
		if parsed.Steps[i].Kind != orig.Steps[i].Kind ||
			parsed.Steps[i].Value != orig.Steps[i].Value ||
			parsed.Steps[i].ByID != orig.Steps[i].ByID ||
			parsed.Steps[i].Point != orig.Steps[i].Point {
			t.Errorf("step %d = %+v, want %+v", i, parsed.Steps[i], orig.Steps[i])
		}
	}
}

func TestInstallPlatformToolsLive(t *testing.T) {
	if os.Getenv("TESTMASTER_INSTALL_ADB") == "" {
		t.Skip("set TESTMASTER_INSTALL_ADB=1 to download Google platform-tools")
	}
	dest := t.TempDir()
	adb, err := installPlatformTools(dest)
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(adb, "version").CombinedOutput()
	if err != nil {
		t.Fatalf("adb version: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "Android Debug Bridge") {
		t.Fatalf("unexpected adb version output: %s", out)
	}
	t.Logf("installed %s: %s", adb, strings.TrimSpace(string(out)))
}

func TestExtractPlatformTools(t *testing.T) {
	tmp := t.TempDir()
	zipPath := filepath.Join(tmp, "pt.zip")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	f, err := zw.Create("platform-tools/adb.exe")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte("fake-adb")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(zipPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(tmp, "out")
	if err := extractPlatformTools(zipPath, dest); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dest, "adb.exe"))
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "fake-adb" {
		t.Fatalf("adb = %q", raw)
	}
}

func TestSanitizeFile(t *testing.T) {
	if got := sanitizeFile("Login smoke / iOS"); got != "Login-smoke---iOS" {
		t.Fatalf("sanitize = %q", got)
	}
	if got := sanitizeFile(""); got != "screenshot" {
		t.Fatalf("empty = %q", got)
	}
}

func TestParseFlowYAMLRejectsUnknown(t *testing.T) {
	_, err := parseFlowYAML([]byte("appId: x\n---\n- runFlow: other.yaml\n"))
	if err == nil || !strings.Contains(err.Error(), "unsupported command") {
		t.Fatalf("err = %v", err)
	}
}
