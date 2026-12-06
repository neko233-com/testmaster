package main

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
)

func testBitmap(t *testing.T) *ui.Bitmap {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 400, 800))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: color.RGBA{32, 36, 44, 255}}, image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	bmp, err := ui.DecodeBitmap(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return bmp
}

func adbTestApp(t *testing.T) *app {
	t.Helper()
	a := newApp()
	a.mode = "adb"
	a.adbSerial = "emulator-5554"
	a.adbModel = "Pixel 8"
	a.targetPkg = "com.example.notes"
	a.shotW = 400
	a.shotH = 800
	a.shotBmp = testBitmap(t)
	a.elems = []UIElement{
		{Key: "0", Text: "Sign in", ID: "com.example:id/signin", Class: "android.widget.Button", Bounds: Rect{X1: 40, Y1: 500, X2: 360, Y2: 580}, Clickable: true, Enabled: true},
		{Key: "1", Text: "Email", ID: "com.example:id/email", Class: "android.widget.EditText", Bounds: Rect{X1: 40, Y1: 300, X2: 360, Y2: 380}, Clickable: true, Enabled: true},
	}
	a.active = 2 // empty flow, so recording is easy to inspect
	return a
}

func TestADBViewRenders(t *testing.T) {
	a := adbTestApp(t)
	tt := ui.NewTester(a.view, 1440, 920)
	tt.Frame()
	for _, s := range []string{"Pixel 8", "com.example.notes", "Vision", "Live", "Refresh"} {
		if !tt.HasText(s) {
			t.Errorf("missing %q", s)
		}
	}

	a.rightTab = 2
	a.realSel = "0"
	tt.Frame()
	for _, s := range []string{"Sign in", "VISION NODE", "Tap element", "Assert visible"} {
		if !tt.HasText(s) {
			t.Errorf("elements tab missing %q", s)
		}
	}
}

func TestADBVisionTapRecords(t *testing.T) {
	a := adbTestApp(t)
	a.onScreenTap(200, 340, 400, 800) // inside "Email"
	steps := a.flows[2].Steps
	if len(steps) != 1 || steps[0].Kind != stepTap {
		t.Fatalf("steps = %+v", steps)
	}
	if steps[0].Value != "Email" || steps[0].ByID {
		t.Fatalf("union selector = %+v, want text Email", steps[0])
	}
	if a.realSel != "1" {
		t.Fatalf("selection = %q", a.realSel)
	}
}

func TestADBVisionPointRecords(t *testing.T) {
	a := adbTestApp(t)
	a.onScreenTap(380, 700, 400, 800)
	steps := a.flows[2].Steps
	if len(steps) != 1 || steps[0].Kind != stepTap {
		t.Fatalf("steps = %+v", steps)
	}
	if steps[0].Point == "" || steps[0].Value != "" {
		t.Fatalf("point selector = %+v", steps[0])
	}
}

func TestADBScreenClick(t *testing.T) {
	a := adbTestApp(t)
	tt := ui.NewTester(a.view, 1440, 920)
	tt.Frame()
	r, ok := tt.Find("device-screen")
	if !ok {
		t.Fatal("live screen not found")
	}
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	steps := a.flows[2].Steps
	if len(steps) != 1 || steps[0].Kind != stepTap || steps[0].Point == "" {
		t.Fatalf("screen click did not record a point: %+v", steps)
	}
}

func TestADBScreenshot(t *testing.T) {
	if os.Getenv("TESTMASTER_SHOT") == "" {
		t.Skip("set TESTMASTER_SHOT=1 to write build/preview-adb*.png")
	}
	a := adbTestApp(t)
	a.realSel = "0"
	a.logs = []logEntry{
		{at: a.runStart, ok: true, msg: "launchApp · com.example.notes"},
		{at: a.runStart, ok: true, msg: "tapOn Email · (200,340)"},
		{at: a.runStart, ok: true, msg: "inputText \"qa@example.com\""},
		{at: a.runStart, ok: true, msg: "assertVisible Inbox"},
	}
	a.result, a.runTotal, a.runPassed = "PASS", 4, 4
	tt := ui.NewTester(a.view, 1440, 920)
	tt.Frame()
	if err := os.MkdirAll("build", 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create("build/preview-adb.png")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}

	a.rightTab = 2
	tt.Frame()
	f2, err := os.Create("build/preview-adb-elements.png")
	if err != nil {
		t.Fatal(err)
	}
	defer f2.Close()
	if err := png.Encode(f2, tt.Image()); err != nil {
		t.Fatal(err)
	}
}
