//go:build windows

package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

//go:embed ocr_windows.ps1
var ocrScript string

func ocrAvailable() bool { return true }

var (
	ocrOnce      sync.Once
	ocrScriptAt  string
	ocrScriptErr error
)

func ensureOCRHelper() (string, error) {
	ocrOnce.Do(func() {
		dir := filepath.Join(os.TempDir(), "testmaster-ocr")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			ocrScriptErr = err
			return
		}
		path := filepath.Join(dir, "ocr.ps1")
		if err := os.WriteFile(path, []byte(ocrScript), 0o644); err != nil {
			ocrScriptErr = err
			return
		}
		ocrScriptAt = path
	})
	return ocrScriptAt, ocrScriptErr
}

func runOCR(pngBytes []byte) (OCRResult, error) {
	if len(pngBytes) == 0 {
		return OCRResult{}, fmt.Errorf("OCR needs a screenshot")
	}
	script, err := ensureOCRHelper()
	if err != nil {
		return OCRResult{}, err
	}
	dir, err := os.MkdirTemp("", "testmaster-ocr-shot-*")
	if err != nil {
		return OCRResult{}, err
	}
	defer os.RemoveAll(dir)
	shot := filepath.Join(dir, "screen.png")
	if err := os.WriteFile(shot, pngBytes, 0o644); err != nil {
		return OCRResult{}, err
	}

	exe := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	if _, err := os.Stat(exe); err != nil {
		exe = "powershell.exe"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", script, "-Path", shot)
	hideConsole(cmd)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	start := time.Now()
	err = cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return OCRResult{}, fmt.Errorf("Windows OCR timed out")
	}
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return OCRResult{}, fmt.Errorf("Windows OCR: %s", truncate(msg, 240))
	}

	raw := stdout.String()
	raw = strings.TrimPrefix(raw, "\ufeff")
	if i, j := strings.Index(raw, "{"), strings.LastIndex(raw, "}"); i >= 0 && j > i {
		raw = raw[i : j+1]
	}
	var parsed struct {
		Width  int    `json:"width"`
		Height int    `json:"height"`
		Engine string `json:"engine"`
		Lines  []struct {
			Text  string `json:"text"`
			Words []struct {
				Text string `json:"text"`
				X    int    `json:"x"`
				Y    int    `json:"y"`
				W    int    `json:"w"`
				H    int    `json:"h"`
			} `json:"words"`
		} `json:"lines"`
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return OCRResult{}, fmt.Errorf("decode Windows OCR: %w", err)
	}
	res := OCRResult{
		Engine:     parsed.Engine,
		Width:      parsed.Width,
		Height:     parsed.Height,
		DurationMS: time.Since(start).Milliseconds(),
	}
	for _, line := range parsed.Lines {
		text := strings.TrimSpace(line.Text)
		if text == "" || len(line.Words) == 0 {
			continue
		}
		x1, y1 := 1<<30, 1<<30
		x2, y2 := -1, -1
		words := make([]OCRWord, 0, len(line.Words))
		for _, w := range line.Words {
			wx2, wy2 := w.X+w.W, w.Y+w.H
			if w.X < x1 {
				x1 = w.X
			}
			if w.Y < y1 {
				y1 = w.Y
			}
			if wx2 > x2 {
				x2 = wx2
			}
			if wy2 > y2 {
				y2 = wy2
			}
			words = append(words, OCRWord{Text: w.Text, X: w.X, Y: w.Y, W: w.W, H: w.H})
		}
		if x2 <= x1 || y2 <= y1 {
			continue
		}
		res.Lines = append(res.Lines, OCRLine{
			Text: text, X1: x1, Y1: y1, X2: x2, Y2: y2, Words: words,
		})
	}
	sort.SliceStable(res.Lines, func(i, j int) bool {
		if res.Lines[i].Y1 != res.Lines[j].Y1 {
			return res.Lines[i].Y1 < res.Lines[j].Y1
		}
		return res.Lines[i].X1 < res.Lines[j].X1
	})
	return res, nil
}
