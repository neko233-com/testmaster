package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/websocket"
)

// webClient controls a Chromium page through the DevTools Protocol. It makes
// no assumption about the framework behind the page: DOM is an accelerator,
// the screenshot is ground truth for canvas, WebGL, Unity WebGL, Cocos and
// Godot HTML5 builds.
type webClient struct {
	DebugURL    string
	URL         string
	ChromePath  string
	Headless    bool
	UserDataDir string

	mu     sync.Mutex
	ws     *websocket.Conn
	nextID int
	width  int
	height int
	last   *webElement
}

type cdpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type cdpResponse struct {
	ID     int             `json:"id"`
	Method string          `json:"method"`
	Result json.RawMessage `json:"result"`
	Error  *cdpError       `json:"error"`
}

type webElement struct {
	Text string  `json:"text"`
	Tag  string  `json:"tag"`
	ID   string  `json:"id"`
	Role string  `json:"role"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	W    float64 `json:"w"`
	H    float64 `json:"h"`
}

func newWebClient(debugURL, pageURL, chromePath string, headless bool) *webClient {
	if strings.TrimSpace(debugURL) == "" {
		debugURL = "http://127.0.0.1:9222"
	}
	return &webClient{
		DebugURL:   strings.TrimRight(strings.TrimSpace(debugURL), "/"),
		URL:        strings.TrimSpace(pageURL),
		ChromePath: strings.TrimSpace(chromePath),
		Headless:   headless,
	}
}

func chromePath() string {
	if p := strings.TrimSpace(os.Getenv("TESTMASTER_CHROME")); p != "" {
		return p
	}
	candidates := []string{
		`C:\Program Files\Google\Chrome\Application\chrome.exe`,
		`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`,
		`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
		`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"/usr/bin/google-chrome",
		"/usr/bin/chromium",
		"/usr/bin/chromium-browser",
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func (c *webClient) debugAlive() bool {
	client := &http.Client{Timeout: 700 * time.Millisecond}
	resp, err := client.Get(c.DebugURL + "/json/version")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func (c *webClient) launchBrowser() error {
	exe := c.ChromePath
	if exe == "" {
		exe = chromePath()
	}
	if exe == "" {
		return errors.New("Chrome/Edge not found; set TESTMASTER_CHROME or --chrome")
	}
	u, err := url.Parse(c.DebugURL)
	if err != nil {
		return fmt.Errorf("web debug URL: %w", err)
	}
	port := u.Port()
	if port == "" {
		port = "9222"
	}
	dir := c.UserDataDir
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "testmaster-chrome")
	}
	_ = os.MkdirAll(dir, 0o755)
	args := []string{
		"--remote-debugging-port=" + port,
		"--remote-allow-origins=*",
		"--user-data-dir=" + dir,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-extensions",
		"--window-size=1440,1000",
		"--enable-unsafe-swiftshader",
	}
	if c.Headless {
		args = append(args, "--headless=new", "--hide-scrollbars")
	}
	if c.URL != "" {
		args = append(args, c.URL)
	} else {
		args = append(args, "about:blank")
	}
	cmd := exec.Command(exe, args...)
	hideConsole(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start Chrome: %w", err)
	}
	for i := 0; i < 60; i++ {
		if c.debugAlive() {
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return errors.New("Chrome DevTools endpoint did not start")
}

func (c *webClient) targets() ([]struct {
	ID                   string `json:"id"`
	Type                 string `json:"type"`
	URL                  string `json:"url"`
	WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
}, error) {
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(c.DebugURL + "/json/list")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	var list []struct {
		ID                   string `json:"id"`
		Type                 string `json:"type"`
		URL                  string `json:"url"`
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("decode Chrome targets: %w", err)
	}
	return list, nil
}

func (c *webClient) Ensure() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ws != nil {
		return nil
	}
	if !c.debugAlive() {
		if err := c.launchBrowser(); err != nil {
			return err
		}
	}
	list, err := c.targets()
	if err != nil {
		return fmt.Errorf("Chrome targets: %w", err)
	}
	var target string
	for _, t := range list {
		if t.Type == "page" && t.WebSocketDebuggerURL != "" {
			target = t.WebSocketDebuggerURL
			if c.URL == "" || strings.Contains(t.URL, c.URL) {
				break
			}
		}
	}
	if target == "" {
		return errors.New("no Chrome page target; pass --web-url")
	}
	ws, err := websocket.Dial(target, "", "http://localhost/")
	if err != nil {
		return fmt.Errorf("Chrome CDP websocket: %w", err)
	}
	c.ws = ws
	if _, err := c.callLocked("Page.enable", map[string]any{}); err != nil {
		return err
	}
	if _, err := c.callLocked("Runtime.enable", map[string]any{}); err != nil {
		return err
	}
	_, _ = c.callLocked("Page.bringToFront", map[string]any{})
	// Chrome throttles DOM input for background tabs; emulating focus makes
	// CDP mouse/keyboard events behave like a real foreground tab.
	_, _ = c.callLocked("Emulation.setFocusEmulationEnabled", map[string]any{"enabled": true})
	if c.URL != "" {
		if err := c.navigateLocked(c.URL); err != nil {
			return err
		}
	}
	return nil
}

func (c *webClient) callLocked(method string, params any) (json.RawMessage, error) {
	if c.ws == nil {
		return nil, errors.New("CDP is not connected")
	}
	c.nextID++
	id := c.nextID
	payload, err := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
	if err != nil {
		return nil, err
	}
	if err := websocket.Message.Send(c.ws, string(payload)); err != nil {
		return nil, err
	}
	for {
		var raw []byte
		if err := websocket.Message.Receive(c.ws, &raw); err != nil {
			return nil, fmt.Errorf("CDP receive: %w", err)
		}
		var resp cdpResponse
		if err := json.Unmarshal(raw, &resp); err != nil {
			continue
		}
		if resp.ID != id {
			continue
		}
		if resp.Error != nil {
			return nil, fmt.Errorf("CDP %s: %s", method, resp.Error.Message)
		}
		return resp.Result, nil
	}
}

func (c *webClient) call(method string, params any) (json.RawMessage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ensureLocked(); err != nil {
		return nil, err
	}
	return c.callLocked(method, params)
}

func (c *webClient) ensureLocked() error {
	if c.ws != nil {
		return nil
	}
	// Ensure takes the lock itself; this path is only called from call().
	c.mu.Unlock()
	err := c.Ensure()
	c.mu.Lock()
	return err
}

func (c *webClient) navigateLocked(pageURL string) error {
	_, err := c.callLocked("Page.navigate", map[string]any{"url": pageURL})
	if err != nil {
		return err
	}
	time.Sleep(650 * time.Millisecond)
	return nil
}

func (c *webClient) Navigate(pageURL string) error {
	c.URL = strings.TrimSpace(pageURL)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ensureLocked(); err != nil {
		return err
	}
	return c.navigateLocked(c.URL)
}

func (c *webClient) evalRaw(expression string) (json.RawMessage, error) {
	return c.call("Runtime.evaluate", map[string]any{
		"expression":    expression,
		"returnByValue": true,
		"awaitPromise":  true,
	})
}

func (c *webClient) Eval(expression string) (json.RawMessage, error) {
	raw, err := c.evalRaw(expression)
	if err != nil {
		return nil, err
	}
	var out struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	if out.ExceptionDetails != nil {
		return nil, fmt.Errorf("page JS: %s", out.ExceptionDetails.Text)
	}
	return out.Result.Value, nil
}

func (c *webClient) EvalString(expression string) (string, error) {
	raw, err := c.Eval(expression)
	if err != nil {
		return "", err
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", err
	}
	return s, nil
}

func (c *webClient) Elements() ([]webElement, error) {
	const js = `(() => {
  const all = Array.from(document.querySelectorAll('a,button,input,textarea,select,[role],canvas,div,span,p,h1,h2,h3,h4,li,img'));
  const out = [];
  for (const el of all) {
    const r = el.getBoundingClientRect();
    if (r.width < 1 || r.height < 1) continue;
    const s = getComputedStyle(el);
    if (s.visibility === 'hidden' || s.display === 'none' || Number(s.opacity) === 0) continue;
    const text = String(el.innerText || el.value || el.getAttribute('aria-label') || el.getAttribute('title') || el.id || '').trim();
    if (!text) continue;
    out.push({text, tag: el.tagName.toLowerCase(), id: el.id || '', role: el.getAttribute('role') || '',
      x: r.x, y: r.y, w: r.width, h: r.height});
    if (out.length >= 2000) break;
  }
  return JSON.stringify(out);
})()`
	s, err := c.EvalString(js)
	if err != nil {
		return nil, err
	}
	var out []webElement
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		return nil, fmt.Errorf("decode web elements: %w", err)
	}
	return out, nil
}

func jsLiteral(s string) string {
	raw, _ := json.Marshal(s)
	return string(raw)
}

func (c *webClient) Find(st Step) (*webElement, error) {
	els, err := c.Elements()
	if err != nil {
		return nil, err
	}
	var exact, loose []*webElement
	for i := range els {
		e := &els[i]
		if st.ByID && !strings.EqualFold(e.ID, st.Value) && !strings.Contains(e.ID, st.Value) {
			continue
		}
		if !st.ByID {
			if e.Text == st.Value || e.ID == st.Value {
				exact = append(exact, e)
			} else if st.Value != "" && strings.Contains(strings.ToLower(e.Text), strings.ToLower(st.Value)) {
				loose = append(loose, e)
			}
		}
	}
	pick := exact
	if len(pick) == 0 {
		pick = loose
	}
	if len(pick) == 0 {
		return nil, fmt.Errorf("%s not found", st.Display())
	}
	idx := st.Index
	if idx < 0 {
		idx = 0
	}
	if idx >= len(pick) {
		return nil, fmt.Errorf("%s index %d exceeds %d matches", st.Display(), idx, len(pick))
	}
	return pick[idx], nil
}

func (c *webClient) Click(e *webElement) error {
	c.last = e
	x, y := e.X+e.W/2, e.Y+e.H/2
	for _, ev := range []struct {
		typ     string
		buttons int
	}{{"mousePressed", 1}, {"mouseReleased", 0}} {
		if _, err := c.call("Input.dispatchMouseEvent", map[string]any{
			"type": ev.typ, "x": x, "y": y, "button": "left", "buttons": ev.buttons,
			"clickCount": 1, "pointerType": "mouse",
		}); err != nil {
			return err
		}
		time.Sleep(40 * time.Millisecond)
	}
	time.Sleep(140 * time.Millisecond)
	return nil
}

func (c *webClient) TapPoint(x, y float64) error {
	for _, ev := range []struct {
		typ     string
		buttons int
	}{{"mousePressed", 1}, {"mouseReleased", 0}} {
		if _, err := c.call("Input.dispatchMouseEvent", map[string]any{
			"type": ev.typ, "x": x, "y": y, "button": "left", "buttons": ev.buttons,
			"clickCount": 1, "pointerType": "mouse",
		}); err != nil {
			return err
		}
		time.Sleep(40 * time.Millisecond)
	}
	time.Sleep(140 * time.Millisecond)
	return nil
}

func (c *webClient) InputText(text string) error {
	// If focus is not already in an editable control, click the last element
	// the flow tapped. This mirrors a person clicking a field and typing.
	if active, err := c.EvalString(`(() => {
  const a = document.activeElement;
  return a ? (a.tagName || '').toLowerCase() : '';
})()`); err == nil {
		if active != "input" && active != "textarea" && active != "select" && active != "iframe" {
			if c.last != nil {
				_ = c.Click(c.last)
			}
		}
	}
	if _, err := c.call("Input.insertText", map[string]any{"text": text}); err != nil {
		return err
	}
	time.Sleep(100 * time.Millisecond)
	return nil
}

func (c *webClient) Erase() error {
	_, err := c.EvalString(`(() => {
  const a = document.activeElement;
  if (!a) return 'no-focus';
  if ('value' in a) {
    a.value = '';
    a.dispatchEvent(new Event('input', {bubbles: true}));
    a.dispatchEvent(new Event('change', {bubbles: true}));
    return 'ok';
  }
  if (a.isContentEditable) { a.textContent = ''; return 'ok'; }
  return 'no-editable';
})()`)
	return err
}

func (c *webClient) PressKey(key string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return errors.New("empty key")
	}
	special := map[string]struct {
		key  string
		code string
		vk   int
	}{
		"ENTER":  {"Enter", "Enter", 13},
		"RETURN": {"Enter", "Enter", 13},
		"TAB":    {"Tab", "Tab", 9},
		"BACK":   {"Backspace", "Backspace", 8},
		"DELETE": {"Delete", "Delete", 46},
		"ESC":    {"Escape", "Escape", 27},
		"ESCAPE": {"Escape", "Escape", 27},
		"UP":     {"ArrowUp", "ArrowUp", 38},
		"DOWN":   {"ArrowDown", "ArrowDown", 40},
		"LEFT":   {"ArrowLeft", "ArrowLeft", 37},
		"RIGHT":  {"ArrowRight", "ArrowRight", 39},
	}
	if s, ok := special[strings.ToUpper(key)]; ok {
		_, err := c.call("Input.dispatchKeyEvent", map[string]any{
			"type": "keyDown", "key": s.key, "code": s.code, "windowsVirtualKeyCode": s.vk,
		})
		if err != nil {
			return err
		}
		_, err = c.call("Input.dispatchKeyEvent", map[string]any{
			"type": "keyUp", "key": s.key, "code": s.code, "windowsVirtualKeyCode": s.vk,
		})
		return err
	}
	if len([]rune(key)) == 1 {
		if _, err := c.call("Input.insertText", map[string]any{"text": key}); err != nil {
			return err
		}
		return nil
	}
	return fmt.Errorf("unsupported web key %q", key)
}

func (c *webClient) Back() error {
	_, err := c.EvalString("history.back(); 'ok'")
	time.Sleep(350 * time.Millisecond)
	return err
}

func (c *webClient) Scroll(deltaY float64) error {
	_, err := c.call("Input.dispatchMouseEvent", map[string]any{
		"type": "mouseWheel", "x": 100, "y": 100, "deltaX": 0, "deltaY": deltaY,
	})
	time.Sleep(250 * time.Millisecond)
	return err
}

func (c *webClient) Swipe(x1, y1, x2, y2, durationMS int) error {
	if durationMS <= 0 {
		durationMS = 350
	}
	steps := 12
	if _, err := c.call("Input.dispatchMouseEvent", map[string]any{
		"type": "mousePressed", "x": x1, "y": y1, "button": "left", "clickCount": 1,
	}); err != nil {
		return err
	}
	for i := 1; i <= steps; i++ {
		x := x1 + (x2-x1)*i/steps
		y := y1 + (y2-y1)*i/steps
		_, _ = c.call("Input.dispatchMouseEvent", map[string]any{
			"type": "mouseMoved", "x": x, "y": y, "button": "left",
		})
		time.Sleep(time.Duration(durationMS/steps) * time.Millisecond)
	}
	_, err := c.call("Input.dispatchMouseEvent", map[string]any{
		"type": "mouseReleased", "x": x2, "y": y2, "button": "left", "clickCount": 1,
	})
	return err
}

func (c *webClient) Screenshot() ([]byte, image.Image, error) {
	raw, err := c.call("Page.captureScreenshot", map[string]any{"format": "png", "fromSurface": true})
	if err != nil {
		return nil, nil, err
	}
	var result struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, nil, err
	}
	pngBytes, err := base64.StdEncoding.DecodeString(result.Data)
	if err != nil {
		return nil, nil, err
	}
	img, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		return nil, nil, err
	}
	c.width, c.height = img.Bounds().Dx(), img.Bounds().Dy()
	return pngBytes, img, nil
}

func (c *webClient) Viewport() (int, int, error) {
	raw, err := c.call("Page.getLayoutMetrics", map[string]any{})
	if err != nil {
		return 0, 0, err
	}
	var metrics struct {
		CSSLayoutViewport struct {
			ClientWidth  int `json:"clientWidth"`
			ClientHeight int `json:"clientHeight"`
		} `json:"cssLayoutViewport"`
	}
	if err := json.Unmarshal(raw, &metrics); err != nil {
		return 0, 0, err
	}
	return metrics.CSSLayoutViewport.ClientWidth, metrics.CSSLayoutViewport.ClientHeight, nil
}

func (c *webClient) Hierarchy() (Hierarchy, error) {
	els, err := c.Elements()
	if err != nil {
		return Hierarchy{}, err
	}
	w, h, _ := c.Viewport()
	if w == 0 || h == 0 {
		if _, img, serr := c.Screenshot(); serr == nil {
			w, h = img.Bounds().Dx(), img.Bounds().Dy()
		}
	}
	hier := Hierarchy{Width: w, Height: h}
	for i, e := range els {
		hier.Elements = append(hier.Elements, UIElement{
			Key:       fmt.Sprintf("web%d", i),
			Text:      e.Text,
			ID:        e.ID,
			Class:     e.Tag,
			Package:   "web",
			Bounds:    Rect{X1: int(e.X), Y1: int(e.Y), X2: int(e.X + e.W), Y2: int(e.Y + e.H)},
			Clickable: true,
			Enabled:   true,
		})
	}
	return hier, nil
}

func (c *webClient) Launch() error {
	if strings.TrimSpace(c.URL) == "" {
		return errors.New("web launch needs a URL")
	}
	return c.Navigate(c.URL)
}

func (c *webClient) ClearState() error {
	u, err := url.Parse(c.URL)
	if err == nil && u.Scheme != "" && u.Host != "" {
		_, _ = c.call("Storage.clearDataForOrigin", map[string]any{
			"origin": u.Scheme + "://" + u.Host, "storageTypes": "all",
		})
	}
	return c.Navigate(c.URL)
}

func (c *webClient) Stop() error {
	return c.Navigate("about:blank")
}

func (c *webClient) EnsureReady() error {
	if err := c.Ensure(); err != nil {
		return err
	}
	_, _, err := c.Viewport()
	return err
}
