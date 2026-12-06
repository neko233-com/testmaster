package main

import (
	"os"
	"runtime"
	"testing"
)

func TestWindowsOCRPreview(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows OCR only")
	}
	if os.Getenv("TESTMASTER_OCR") == "" {
		t.Skip("set TESTMASTER_OCR=1 to run the Windows OCR engine")
	}
	raw, err := os.ReadFile("docs/preview.png")
	if err != nil {
		t.Fatal(err)
	}
	res, err := runOCR(raw)
	if err != nil {
		t.Fatal(err)
	}
	if res.Width != 1440 || res.Height != 920 {
		t.Fatalf("size = %dx%d", res.Width, res.Height)
	}
	if len(res.Lines) < 5 {
		t.Fatalf("lines = %d, want at least 5", len(res.Lines))
	}
	found := false
	for _, line := range res.Lines {
		if line.Text == "Sign in" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("OCR did not find the Sign in label: %+v", res.Lines)
	}
}
