package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppiumFlowWithFakeServer(t *testing.T) {
	var closed bool
	mux := http.NewServeMux()
	element := func(w http.ResponseWriter) {
		_ = json.NewEncoder(w).Encode(map[string]any{"value": map[string]any{"element-6066-11e4-a52e-4f735466cecf": "e1"}})
	}
	mux.HandleFunc("/session", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("session method = %s", r.Method)
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		caps := body["capabilities"].(map[string]any)["alwaysMatch"].(map[string]any)
		if caps["platformName"] != "ios" || caps["appium:automationName"] != "XCUITest" || caps["appium:bundleId"] != "com.example.notes" {
			t.Errorf("caps = %#v", caps)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"value": map[string]any{"sessionId": "s1", "capabilities": map[string]any{}}})
	})
	mux.HandleFunc("/session/s1/elements", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["using"] == "" || body["value"] == "" {
			t.Errorf("bad find body = %#v", body)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"value": []any{map[string]any{"element-6066-11e4-a52e-4f735466cecf": "e1"}}})
	})
	mux.HandleFunc("/session/s1/element/e1/click", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"value": nil})
	})
	mux.HandleFunc("/session/s1/element/active", func(w http.ResponseWriter, r *http.Request) { element(w) })
	mux.HandleFunc("/session/s1/element/e1/value", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["text"] != "qa@testmaster.dev" {
			t.Errorf("text = %#v", body)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"value": nil})
	})
	mux.HandleFunc("/session/s1/window/rect", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"value": map[string]any{"width": 390, "height": 844}})
	})
	mux.HandleFunc("/session/s1/screenshot", func(w http.ResponseWriter, r *http.Request) {
		img := image.NewRGBA(image.Rect(0, 0, 2, 2))
		img.Set(0, 0, color.RGBA{10, 20, 30, 255})
		var buf bytes.Buffer
		_ = png.Encode(&buf, img)
		_ = json.NewEncoder(w).Encode(map[string]any{"value": base64.StdEncoding.EncodeToString(buf.Bytes())})
	})
	mux.HandleFunc("/session/s1/appium/device/activate_app", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"value": nil})
	})
	mux.HandleFunc("/session/s1", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			t.Errorf("session method = %s", r.Method)
		}
		closed = true
		_ = json.NewEncoder(w).Encode(map[string]any{"value": nil})
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	dir := t.TempDir()
	flowPath := filepath.Join(dir, "ios.yaml")
	body := `appId: com.example.notes
---
- launchApp
- tapOn: "Email"
- inputText: "qa@testmaster.dev"
- assertVisible: "Inbox"
- takeScreenshot: "final"
`
	if err := os.WriteFile(flowPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := cliMain([]string{
		"run", "--flow", flowPath, "--driver", "appium", "--appium", server.URL,
		"--platform", "ios", "--app", "com.example.notes", "--device", "SIM-1",
		"--out", filepath.Join(dir, "out"),
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("code = %d\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "PASS") || !strings.Contains(stdout.String(), "ios") {
		t.Fatalf("stdout = %s", stdout.String())
	}
	reports, _ := filepath.Glob(filepath.Join(dir, "out", "*", "report.json"))
	if len(reports) != 1 {
		t.Fatalf("reports = %v", reports)
	}
	raw, _ := os.ReadFile(reports[0])
	var rep RunReport
	if err := json.Unmarshal(raw, &rep); err != nil {
		t.Fatal(err)
	}
	if rep.Status != "PASS" || rep.Passed != 5 {
		t.Fatalf("report = %+v", rep)
	}
	if !closed {
		t.Fatal("appium session was not deleted")
	}
}

func TestParsePointPercentAppium(t *testing.T) {
	x, y, err := parsePointPercent("50%,25%", 1000, 800)
	if err != nil || x != 500 || y != 200 {
		t.Fatalf("point = %d,%d,%v", x, y, err)
	}
	if _, _, err := parsePointPercent("50", 100, 100); err == nil {
		t.Fatal("expected malformed point error")
	}
}

func TestAppiumXPath(t *testing.T) {
	st := Step{Kind: stepTap, Value: "O'Reilly"}
	got := appiumXPath(st)
	if !strings.Contains(got, "@text") || !strings.Contains(got, `O'Reilly`) {
		t.Fatalf("xpath = %s", got)
	}
}
