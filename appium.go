package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// appiumClient is a small W3C WebDriver client for Appium 2. It is the real
// iOS path (XCUITest over WebDriverAgent) and also works with UiAutomator2.
type appiumClient struct {
	BaseURL   string
	SessionID string
	Platform  string
	HTTP      *http.Client
	// Scale maps flow percentage points to device points. iOS Appium reports
	// logical points, Android UiAutomator reports pixels; both use the window
	// rectangle returned by Appium, so the default is 1.
	Scale float64
}

func newAppiumClient(baseURL, platform string) *appiumClient {
	return &appiumClient{
		BaseURL:  strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		Platform: strings.ToLower(strings.TrimSpace(platform)),
		HTTP:     &http.Client{Timeout: 90 * time.Second},
		Scale:    1,
	}
}

func (c *appiumClient) endpoint(path string) string {
	if strings.HasSuffix(c.BaseURL, "/wd/hub") && strings.HasPrefix(path, "/wd/hub") {
		return c.BaseURL + strings.TrimPrefix(path, "/wd/hub")
	}
	if strings.HasPrefix(path, "/wd/hub") {
		return c.BaseURL + strings.TrimPrefix(path, "/wd/hub")
	}
	return c.BaseURL + path
}

type appiumEnvelope struct {
	Value     json.RawMessage `json:"value"`
	SessionID string          `json:"sessionId"`
	Status    int             `json:"status"`
}

func (c *appiumClient) call(method, path string, body any) (json.RawMessage, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, c.endpoint(path), reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	var env appiumEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("appium %s %s: HTTP %d: %s", method, path, resp.StatusCode, truncate(string(raw), 200))
	}
	if resp.StatusCode >= 400 || env.Status != 0 {
		msg := strings.TrimSpace(string(env.Value))
		var e struct {
			Error   string `json:"error"`
			Message string `json:"message"`
		}
		if json.Unmarshal(env.Value, &e) == nil && e.Message != "" {
			msg = e.Error + ": " + e.Message
		}
		return nil, fmt.Errorf("appium %s: %s", method, truncate(msg, 300))
	}
	return env.Value, nil
}

func (c *appiumClient) CreateSession(caps map[string]any) error {
	if c.BaseURL == "" {
		return fmt.Errorf("appium URL is empty")
	}
	body := map[string]any{
		"capabilities": map[string]any{
			"alwaysMatch": caps,
			"firstMatch":  []any{map[string]any{}},
		},
	}
	raw, err := c.call(http.MethodPost, "/session", body)
	if err != nil {
		return err
	}
	var v struct {
		SessionID    string         `json:"sessionId"`
		Capabilities map[string]any `json:"capabilities"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return err
	}
	if v.SessionID == "" {
		var legacy struct {
			SessionID string `json:"sessionId"`
		}
		if json.Unmarshal(raw, &legacy) == nil {
			v.SessionID = legacy.SessionID
		}
	}
	if v.SessionID == "" {
		return fmt.Errorf("appium did not return a session id")
	}
	c.SessionID = v.SessionID
	return nil
}

func (c *appiumClient) DeleteSession() {
	if c.SessionID == "" {
		return
	}
	_, _ = c.call(http.MethodDelete, "/session/"+url.PathEscape(c.SessionID), nil)
	c.SessionID = ""
}

func (c *appiumClient) sessionPath(suffix string) string {
	return "/session/" + url.PathEscape(c.SessionID) + suffix
}

func (c *appiumClient) FindElements(using, value string) ([]string, error) {
	body := map[string]any{"using": using, "value": value}
	raw, err := c.call(http.MethodPost, c.sessionPath("/elements"), body)
	if err != nil {
		return nil, err
	}
	var items []map[string]any
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, err
	}
	var out []string
	for _, item := range items {
		if id := elementID(item); id != "" {
			out = append(out, id)
		}
	}
	return out, nil
}

func (c *appiumClient) FindElement(using, value string) (string, error) {
	body := map[string]any{"using": using, "value": value}
	raw, err := c.call(http.MethodPost, c.sessionPath("/element"), body)
	if err != nil {
		return "", err
	}
	var item map[string]any
	if err := json.Unmarshal(raw, &item); err != nil {
		return "", err
	}
	id := elementID(item)
	if id == "" {
		return "", fmt.Errorf("appium element is missing its id")
	}
	return id, nil
}

func elementID(item map[string]any) string {
	for _, key := range []string{"element-6066-11e4-a52e-4f735466cecf", "ELEMENT"} {
		if v, ok := item[key].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

func (c *appiumClient) Click(id string) error {
	_, err := c.call(http.MethodPost, c.sessionPath("/element/"+url.PathEscape(id)+"/click"), map[string]any{})
	return err
}

func (c *appiumClient) SendKeys(id, text string) error {
	chars := make([]string, 0, len([]rune(text)))
	for _, r := range text {
		chars = append(chars, string(r))
	}
	body := map[string]any{"text": text, "value": chars}
	_, err := c.call(http.MethodPost, c.sessionPath("/element/"+url.PathEscape(id)+"/value"), body)
	return err
}

func (c *appiumClient) Clear(id string) error {
	_, err := c.call(http.MethodPost, c.sessionPath("/element/"+url.PathEscape(id)+"/clear"), map[string]any{})
	return err
}

func (c *appiumClient) ActiveElement() (string, error) {
	raw, err := c.call(http.MethodGet, c.sessionPath("/element/active"), nil)
	if err != nil {
		return "", err
	}
	var item map[string]any
	if err := json.Unmarshal(raw, &item); err != nil {
		return "", err
	}
	id := elementID(item)
	if id == "" {
		return "", fmt.Errorf("no focused element")
	}
	return id, nil
}

func (c *appiumClient) ElementRect(id string) (Rect, error) {
	raw, err := c.call(http.MethodGet, c.sessionPath("/element/"+url.PathEscape(id)+"/rect"), nil)
	if err != nil {
		return Rect{}, err
	}
	var r struct {
		X      float64 `json:"x"`
		Y      float64 `json:"y"`
		Width  float64 `json:"width"`
		Height float64 `json:"height"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return Rect{}, err
	}
	return Rect{X1: int(r.X), Y1: int(r.Y), X2: int(r.X + r.Width), Y2: int(r.Y + r.Height)}, nil
}

func (c *appiumClient) WindowSize() (int, int, error) {
	raw, err := c.call(http.MethodGet, c.sessionPath("/window/rect"), nil)
	if err != nil {
		return 0, 0, err
	}
	var r struct {
		Width  int `json:"width"`
		Height int `json:"height"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return 0, 0, err
	}
	if r.Width <= 0 || r.Height <= 0 {
		return 0, 0, fmt.Errorf("appium returned an empty window")
	}
	return r.Width, r.Height, nil
}

func (c *appiumClient) Screenshot() ([]byte, error) {
	raw, err := c.call(http.MethodGet, c.sessionPath("/screenshot"), nil)
	if err != nil {
		return nil, err
	}
	var b64 string
	if err := json.Unmarshal(raw, &b64); err != nil {
		return nil, err
	}
	png, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, err
	}
	if len(png) == 0 {
		return nil, fmt.Errorf("appium returned an empty screenshot")
	}
	return png, nil
}

func (c *appiumClient) Source() (string, error) {
	raw, err := c.call(http.MethodGet, c.sessionPath("/source"), nil)
	if err != nil {
		return "", err
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", err
	}
	return s, nil
}

func (c *appiumClient) Execute(script string, args []any) (json.RawMessage, error) {
	body := map[string]any{"script": script, "args": args}
	return c.call(http.MethodPost, c.sessionPath("/execute/sync"), body)
}

func (c *appiumClient) Tap(x, y int) error {
	_, err := c.Execute("mobile: tap", []any{map[string]any{"x": x, "y": y}})
	if err == nil {
		return nil
	}
	// W3C actions are the fallback for drivers without mobile: tap.
	actions := map[string]any{
		"actions": []any{map[string]any{
			"type": "pointer", "id": "finger",
			"parameters": map[string]any{"pointerType": "touch"},
			"actions": []any{
				map[string]any{"type": "pointerMove", "duration": 0, "x": x, "y": y, "origin": "viewport"},
				map[string]any{"type": "pointerDown", "button": 0},
				map[string]any{"type": "pointerUp", "button": 0},
			},
		}},
	}
	_, err = c.call(http.MethodPost, c.sessionPath("/actions"), actions)
	return err
}

func (c *appiumClient) Swipe(x1, y1, x2, y2, durationMS int) error {
	if durationMS <= 0 {
		durationMS = 300
	}
	actions := map[string]any{
		"actions": []any{map[string]any{
			"type": "pointer", "id": "finger",
			"parameters": map[string]any{"pointerType": "touch"},
			"actions": []any{
				map[string]any{"type": "pointerMove", "duration": 0, "x": x1, "y": y1, "origin": "viewport"},
				map[string]any{"type": "pointerDown", "button": 0},
				map[string]any{"type": "pointerMove", "duration": durationMS, "x": x2, "y": y2, "origin": "viewport"},
				map[string]any{"type": "pointerUp", "button": 0},
			},
		}},
	}
	_, err := c.call(http.MethodPost, c.sessionPath("/actions"), actions)
	return err
}

func (c *appiumClient) Back() error {
	_, err := c.call(http.MethodPost, c.sessionPath("/back"), map[string]any{})
	return err
}

func (c *appiumClient) HideKeyboard() error {
	_, err := c.call(http.MethodPost, c.sessionPath("/appium/device/hide_keyboard"), map[string]any{})
	return err
}

func (c *appiumClient) ActivateApp(appID string) error {
	body := map[string]any{"appId": appID, "bundleId": appID}
	_, err := c.call(http.MethodPost, c.sessionPath("/appium/device/activate_app"), body)
	return err
}

func (c *appiumClient) TerminateApp(appID string) error {
	body := map[string]any{"appId": appID, "bundleId": appID}
	_, err := c.call(http.MethodPost, c.sessionPath("/appium/device/terminate_app"), body)
	return err
}

// ClearApp erases app data through Appium's mobile extension.
func (c *appiumClient) ClearApp(appID string) error {
	_, err := c.Execute("mobile: clearApp", []any{map[string]any{"appId": appID, "bundleId": appID}})
	return err
}

func (c *appiumClient) PressKeycode(code int) error {
	body := map[string]any{"keycode": code}
	_, err := c.call(http.MethodPost, c.sessionPath("/appium/device/press_keycode"), body)
	return err
}

func appiumXPath(st Step) string {
	if st.ByID {
		value := xpathLiteral(st.Value)
		return "//*[@resource-id=" + value + " or @name=" + value + "]"
	}
	value := xpathLiteral(st.Value)
	return "//*[@text=" + value + " or @label=" + value + " or @name=" + value + " or @content-desc=" + value + "]"
}

func xpathLiteral(s string) string {
	if !strings.Contains(s, "'") {
		return "'" + s + "'"
	}
	if !strings.Contains(s, `"`) {
		return `"` + s + `"`
	}
	parts := strings.Split(s, "'")
	var b strings.Builder
	b.WriteString("concat(")
	for i, part := range parts {
		if i > 0 {
			b.WriteString(", \"'\", ")
		}
		b.WriteString("'" + part + "'")
	}
	b.WriteString(")")
	return b.String()
}

func parsePointPercent(s string, w, h int) (int, int, error) {
	parts := strings.Split(strings.TrimSpace(s), ",")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("point %q must look like 50%%,50%%", s)
	}
	parse := func(part string, max int) (int, error) {
		part = strings.TrimSpace(part)
		percent := strings.HasSuffix(part, "%")
		part = strings.TrimSuffix(part, "%")
		v, err := strconv.ParseFloat(part, 64)
		if err != nil {
			return 0, err
		}
		if percent {
			v = v / 100 * float64(max)
		}
		return int(v), nil
	}
	x, err := parse(parts[0], w)
	if err != nil {
		return 0, 0, err
	}
	y, err := parse(parts[1], h)
	if err != nil {
		return 0, 0, err
	}
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	if x >= w {
		x = w - 1
	}
	if y >= h {
		y = h - 1
	}
	return x, y, nil
}

func keycodeFor(name string) int {
	switch strings.ToUpper(strings.TrimSpace(name)) {
	case "BACK":
		return 4
	case "HOME":
		return 3
	case "ENTER":
		return 66
	case "TAB":
		return 61
	case "ESCAPE", "ESC":
		return 111
	case "DELETE", "BACKSPACE":
		return 67
	case "VOLUMEUP":
		return 24
	case "VOLUMEDOWN":
		return 25
	case "POWER":
		return 26
	}
	return 0
}
