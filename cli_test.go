package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const fakeADBSource = `package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
)

func main() {
	args := os.Args[1:]
	var cmd []string
	for i := 0; i < len(args); i++ {
		if args[i] == "-s" {
			i++
			continue
		}
		cmd = append(cmd, args[i])
	}
	joined := strings.Join(cmd, " ")
	switch {
	case joined == "devices -l":
		fmt.Println("List of devices attached")
		fmt.Println("fake-1            device usb:1-1 product:fake model:Pixel_8 device:fake transport_id:1")
	case strings.Contains(joined, "wm size"):
		fmt.Println("Physical size: 1080x2400")
	case strings.Contains(joined, "exec-out screencap -p"):
		img := image.NewRGBA(image.Rect(0, 0, 1080, 2400))
		for y := 0; y < 2400; y += 40 {
			for x := 0; x < 1080; x++ {
				img.Set(x, y, color.RGBA{30, 80, 160, 255})
			}
		}
		_ = png.Encode(os.Stdout, img)
	case strings.Contains(joined, "uiautomator dump"):
		// The real command writes the XML to the device; the client cats it next.
	case strings.Contains(joined, "cat /sdcard/testmaster-window.xml"):
		fmt.Print("<?xml version='1.0' encoding='UTF-8'?><hierarchy rotation='0'><node text='' class='android.widget.FrameLayout' package='com.example' clickable='false' enabled='true' bounds='[0,0][1080,2400]'><node text='Sign in' resource-id='com.example:id/signin' class='android.widget.Button' package='com.example' clickable='true' enabled='true' bounds='[80,1800][1000,1920]' /><node text='Inbox' resource-id='com.example:id/inbox' class='android.widget.TextView' package='com.example' clickable='false' enabled='true' bounds='[80,200][600,280]' /></node></hierarchy>")
	}
}
`

func TestCLIWithFakeADB(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a fake adb executable")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "fake_adb.go")
	if err := os.WriteFile(src, []byte(fakeADBSource), 0o644); err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(dir, "fake-adb.exe")
	build := exec.Command("go", "build", "-o", fake, src)
	build.Env = append(os.Environ(), "GOTOOLCHAIN=auto")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build fake adb: %v\n%s", err, out)
	}

	flowPath := filepath.Join(dir, "flow.yaml")
	flowYAML := `appId: com.example
---
- launchApp
- tapOn: "Sign in"
- inputText: "hello world"
- assertVisible: "Inbox"
- takeScreenshot: "final"
`
	if err := os.WriteFile(flowPath, []byte(flowYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "artifacts")
	var stdout, stderr bytes.Buffer
	code := cliMain([]string{"run", "--flow", flowPath, "--adb", fake, "--device", "fake-1", "--app", "com.example", "--out", out}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("cli code = %d\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "PASS") {
		t.Fatalf("stdout missing PASS:\n%s", stdout.String())
	}
	reports, err := filepath.Glob(filepath.Join(out, "*", "report.json"))
	if err != nil || len(reports) != 1 {
		t.Fatalf("reports = %v, %v", reports, err)
	}
	raw, err := os.ReadFile(reports[0])
	if err != nil {
		t.Fatal(err)
	}
	var rep RunReport
	if err := json.Unmarshal(raw, &rep); err != nil {
		t.Fatal(err)
	}
	if rep.Status != "PASS" || rep.Passed != 5 || rep.Failed != 0 {
		t.Fatalf("report = %+v", rep)
	}
	if len(rep.Steps) != 5 || rep.Steps[4].Kind != stepShot || rep.Steps[4].Screenshot == "" {
		t.Fatalf("steps = %+v", rep.Steps)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(reports[0]), "report.xml")); err != nil {
		t.Fatal("report.xml missing:", err)
	}
}

func TestCLIDevicesWithFakeADB(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a fake adb executable")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "fake_adb.go")
	if err := os.WriteFile(src, []byte(fakeADBSource), 0o644); err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(dir, "fake-adb.exe")
	if out, err := exec.Command("go", "build", "-o", fake, src).CombinedOutput(); err != nil {
		t.Fatalf("build fake adb: %v\n%s", err, out)
	}
	var stdout, stderr bytes.Buffer
	if code := cliMain([]string{"--devices", "--adb", fake}, &stdout, &stderr); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "fake-1") || !strings.Contains(stdout.String(), "Pixel 8") {
		t.Fatalf("stdout = %s", stdout.String())
	}
}
