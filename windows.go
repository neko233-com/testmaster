package main

import (
	"bytes"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// windowsClient drives any Windows desktop window through UI Automation and
// synthesized input. It makes no assumption about the toolkit or game engine:
// Win32, WinUI/UWP, Unity, Cocos, Godot, Electron and canvas surfaces all
// expose the same window and screenshot surface. Games with no UIA nodes use
// screenshot + OCR + coordinates.

//go:embed windows_driver.ps1
var windowsDriverScript string

var (
	windowsDriverOnce sync.Once
	windowsDriverAt   string
	windowsDriverErr  error
)

type windowsClient struct {
	Process string
	Title   string
	Path    string
	Args    string
}

type windowsWindow struct {
	Title    string
	Process  string
	PID      int
	Hwnd     int64
	X, Y     int
	Width    int
	Height   int
	Elements []UIElement
}

func newWindowsClient(process, title, path, args string) *windowsClient {
	return &windowsClient{
		Process: strings.TrimSpace(process),
		Title:   strings.TrimSpace(title),
		Path:    strings.TrimSpace(path),
		Args:    strings.TrimSpace(args),
	}
}

func windowsDriverPath() (string, error) {
	windowsDriverOnce.Do(func() {
		dir := filepath.Join(os.TempDir(), "testmaster-windows")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			windowsDriverErr = err
			return
		}
		path := filepath.Join(dir, "windows_driver.ps1")
		if err := os.WriteFile(path, []byte(windowsDriverScript), 0o644); err != nil {
			windowsDriverErr = err
			return
		}
		windowsDriverAt = path
	})
	return windowsDriverAt, windowsDriverErr
}

func (c *windowsClient) run(mode string, extra ...string) ([]byte, error) {
	script, err := windowsDriverPath()
	if err != nil {
		return nil, err
	}
	exe := "powershell.exe"
	args := []string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", script, "-Mode", mode}
	if c.Process != "" {
		args = append(args, "-Process", c.Process)
	}
	if c.Title != "" {
		args = append(args, "-Title", c.Title)
	}
	if c.Path != "" {
		args = append(args, "-Path", c.Path)
	}
	if c.Args != "" {
		args = append(args, "-Arguments", c.Args)
	}
	args = append(args, extra...)
	cmd := exec.Command(exe, args...)
	hideConsole(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("windows driver: %s", truncate(msg, 400))
	}
	raw := bytes.TrimPrefix(stdout.Bytes(), []byte{0xEF, 0xBB, 0xBF})
	return raw, nil
}

func (c *windowsClient) Window() (windowsWindow, error) {
	raw, err := c.run("tree")
	if err != nil {
		return windowsWindow{}, err
	}
	var doc struct {
		Title    string `json:"title"`
		Process  string `json:"process"`
		PID      int    `json:"pid"`
		Hwnd     int64  `json:"hwnd"`
		X        int    `json:"x"`
		Y        int    `json:"y"`
		Width    int    `json:"width"`
		Height   int    `json:"height"`
		Elements []struct {
			Name      string `json:"name"`
			Value     string `json:"value"`
			ID        string `json:"id"`
			Type      string `json:"type"`
			X         int    `json:"x"`
			Y         int    `json:"y"`
			W         int    `json:"w"`
			H         int    `json:"h"`
			Enabled   bool   `json:"enabled"`
			Focusable bool   `json:"focusable"`
			Depth     int    `json:"depth"`
		} `json:"elements"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return windowsWindow{}, fmt.Errorf("decode windows tree: %w", err)
	}
	w := windowsWindow{
		Title: doc.Title, Process: doc.Process, PID: doc.PID, Hwnd: doc.Hwnd,
		X: doc.X, Y: doc.Y, Width: doc.Width, Height: doc.Height,
	}
	for i, e := range doc.Elements {
		text := e.Name
		if text == "" && e.Value != "" {
			text = e.Value
		}
		w.Elements = append(w.Elements, UIElement{
			Key:       fmt.Sprintf("w%d", i),
			Text:      e.Name,
			Value:     e.Value,
			ID:        e.ID,
			Class:     e.Type,
			Package:   doc.Process,
			Bounds:    Rect{X1: e.X - doc.X, Y1: e.Y - doc.Y, X2: e.X + e.W - doc.X, Y2: e.Y + e.H - doc.Y},
			Clickable: e.Enabled && (e.Focusable || strings.Contains(strings.ToLower(e.Type), "button") || strings.Contains(strings.ToLower(e.Type), "document")),
			Enabled:   e.Enabled,
			Depth:     e.Depth,
		})
	}
	if w.Width <= 0 || w.Height <= 0 {
		return w, errors.New("window has no visible area")
	}
	return w, nil
}

func (c *windowsClient) Hierarchy() (Hierarchy, error) {
	w, err := c.Window()
	if err != nil {
		return Hierarchy{}, err
	}
	return Hierarchy{Width: w.Width, Height: w.Height, Elements: w.Elements}, nil
}

func (c *windowsClient) Screenshot() ([]byte, image.Image, error) {
	dir, err := os.MkdirTemp("", "testmaster-win-shot-*")
	if err != nil {
		return nil, nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "window.png")
	raw, err := c.run("shot", "-Out", path)
	if err != nil {
		return nil, nil, err
	}
	if len(raw) == 0 {
		return nil, nil, errors.New("windows screenshot returned no metadata")
	}
	pngBytes, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	img, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		return nil, nil, fmt.Errorf("decode windows screenshot: %w", err)
	}
	return pngBytes, img, nil
}

func (c *windowsClient) Tap(x, y int) error {
	_, err := c.run("click", "-X", fmt.Sprint(x), "-Y", fmt.Sprint(y))
	return err
}

func (c *windowsClient) Drag(x1, y1, x2, y2, durationMS int) error {
	if durationMS <= 0 {
		durationMS = 350
	}
	_, err := c.run("drag", "-X", fmt.Sprint(x1), "-Y", fmt.Sprint(y1), "-X2", fmt.Sprint(x2), "-Y2", fmt.Sprint(y2), "-DurationMs", fmt.Sprint(durationMS))
	return err
}

func (c *windowsClient) InputText(text string) error {
	b64 := base64.StdEncoding.EncodeToString([]byte(text))
	_, err := c.run("type", "-TextB64", b64)
	return err
}

func (c *windowsClient) Key(keys string) error {
	_, err := c.run("key", "-Keys", keys)
	return err
}

func (c *windowsClient) Back() error {
	return c.Key("{ESC}")
}

func (c *windowsClient) HideKeyboard() error {
	return c.Key("{ESC}")
}

func (c *windowsClient) Launch() error {
	path := c.Path
	if path == "" {
		path = c.Process
	}
	if path == "" {
		return errors.New("windows launch needs --win-path or --win-process")
	}
	_, err := c.run("launch", "-Path", path)
	return err
}

func (c *windowsClient) Stop() error {
	_, err := c.run("stop")
	return err
}

func (c *windowsClient) Focus() error {
	_, err := c.run("focus")
	return err
}

func (c *windowsClient) EnsureReady() error {
	if runtime.GOOS != "windows" {
		return errors.New("Windows app validation requires Windows")
	}
	_, err := c.Window()
	return err
}

func (c *windowsClient) Wait(ms int) { time.Sleep(time.Duration(ms) * time.Millisecond) }

func openExternalURL(url string) error {
	url = strings.TrimSpace(url)
	if url == "" {
		return errors.New("URL is empty")
	}
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	hideConsole(cmd)
	return cmd.Start()
}
