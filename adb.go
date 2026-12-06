package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// adbDevice is one line of `adb devices -l`.
type adbDevice struct {
	Serial  string `json:"serial"`
	State   string `json:"state"`
	Model   string `json:"model"`
	Product string `json:"product"`
	Device  string `json:"device"`
}

func (d adbDevice) Name() string {
	if d.Model != "" {
		return strings.ReplaceAll(d.Model, "_", " ")
	}
	return d.Serial
}

func (d adbDevice) Ready() bool { return d.State == "device" }

// adbClient runs adb commands against one serial. An empty serial lets adb
// choose the only connected device.
type adbClient struct {
	Path   string
	Serial string
}

func (c *adbClient) args(args ...string) []string {
	out := make([]string, 0, len(args)+2)
	if c.Serial != "" {
		out = append(out, "-s", c.Serial)
	}
	return append(out, args...)
}

func (c *adbClient) run(timeout time.Duration, args ...string) ([]byte, error) {
	if c.Path == "" {
		return nil, errors.New("adb not found")
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.Path, c.args(args...)...)
	hideConsole(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return nil, fmt.Errorf("adb %s timed out", strings.Join(args, " "))
	}
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("adb %s: %s", strings.Join(args, " "), truncate(msg, 240))
	}
	return stdout.Bytes(), nil
}

func (c *adbClient) shell(timeout time.Duration, command string, args ...string) ([]byte, error) {
	all := append([]string{"shell", command}, args...)
	return c.run(timeout, all...)
}

// Devices lists every device adb knows about.
func (c *adbClient) Devices() ([]adbDevice, error) {
	out, err := c.run(15*time.Second, "devices", "-l")
	if err != nil {
		return nil, err
	}
	var devices []adbDevice
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "List of devices") || strings.HasPrefix(line, "adb server") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		d := adbDevice{Serial: fields[0], State: fields[1]}
		for _, f := range fields[2:] {
			k, v, ok := strings.Cut(f, ":")
			if !ok {
				continue
			}
			switch k {
			case "model":
				d.Model = v
			case "product":
				d.Product = v
			case "device":
				d.Device = v
			}
		}
		devices = append(devices, d)
	}
	return devices, nil
}

func (c *adbClient) EnsureReady() error {
	if c.Path == "" {
		return errors.New("adb not found — install platform-tools first")
	}
	devices, err := c.Devices()
	if err != nil {
		return err
	}
	if c.Serial == "" {
		for _, d := range devices {
			if d.Ready() {
				c.Serial = d.Serial
				return nil
			}
		}
		return errors.New("no authorized Android device")
	}
	for _, d := range devices {
		if d.Serial == c.Serial {
			if d.State != "device" {
				return fmt.Errorf("device %s is %s", d.Serial, d.State)
			}
			return nil
		}
	}
	return fmt.Errorf("device %s not found", c.Serial)
}

// Screenshot returns the raw PNG bytes and decoded image.
func (c *adbClient) Screenshot() ([]byte, image.Image, error) {
	raw, err := c.run(20*time.Second, "exec-out", "screencap", "-p")
	if err == nil {
		if img, derr := png.Decode(bytes.NewReader(raw)); derr == nil {
			return raw, img, nil
		}
	}
	// Some old devices corrupt binary stdout through the shell. Fall back to
	// writing the PNG on the device and pulling it as a file.
	if _, derr := c.shell(20*time.Second, "screencap", "-p", "/sdcard/testmaster-screen.png"); derr != nil {
		if err != nil {
			return nil, nil, err
		}
		return nil, nil, derr
	}
	raw, err = c.run(20*time.Second, "exec-out", "cat", "/sdcard/testmaster-screen.png")
	if err != nil {
		return nil, nil, err
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, nil, fmt.Errorf("decode screenshot: %w", err)
	}
	_, _ = c.shell(5*time.Second, "rm", "-f", "/sdcard/testmaster-screen.png")
	return raw, img, nil
}

// Rect is a screen rectangle in device pixels.
type Rect struct {
	X1 int `json:"x1"`
	Y1 int `json:"y1"`
	X2 int `json:"x2"`
	Y2 int `json:"y2"`
}

func (r Rect) W() int      { return r.X2 - r.X1 }
func (r Rect) H() int      { return r.Y2 - r.Y1 }
func (r Rect) Area() int   { return r.W() * r.H() }
func (r Rect) Valid() bool { return r.W() > 0 && r.H() > 0 }
func (r Rect) Center() (int, int) {
	return r.X1 + r.W()/2, r.Y1 + r.H()/2
}
func (r Rect) Contains(x, y int) bool {
	return x >= r.X1 && x < r.X2 && y >= r.Y1 && y < r.Y2
}

// UIElement is one meaningful node of a uiautomator hierarchy.
type UIElement struct {
	Key       string `json:"key"`
	Text      string `json:"text"`
	Value     string `json:"value,omitempty"`
	Desc      string `json:"desc"`
	ID        string `json:"id"`
	Class     string `json:"class"`
	Package   string `json:"package"`
	Bounds    Rect   `json:"bounds"`
	Clickable bool   `json:"clickable"`
	Enabled   bool   `json:"enabled"`
	Depth     int    `json:"depth"`
}

func (e UIElement) Label() string {
	switch {
	case e.Text != "":
		return e.Text
	case e.Value != "":
		return e.Value
	case e.Desc != "":
		return e.Desc
	case e.ID != "":
		return e.ID
	}
	return e.Class
}

type Hierarchy struct {
	Width    int         `json:"width"`
	Height   int         `json:"height"`
	Rotation int         `json:"rotation"`
	Elements []UIElement `json:"elements"`
}

type xmlHierarchy struct {
	Rotation string    `xml:"rotation,attr"`
	Nodes    []xmlNode `xml:"node"`
}

type xmlNode struct {
	Text      string    `xml:"text,attr"`
	Desc      string    `xml:"content-desc,attr"`
	ID        string    `xml:"resource-id,attr"`
	Class     string    `xml:"class,attr"`
	Package   string    `xml:"package,attr"`
	Clickable string    `xml:"clickable,attr"`
	Enabled   string    `xml:"enabled,attr"`
	Bounds    string    `xml:"bounds,attr"`
	Nodes     []xmlNode `xml:"node"`
}

func parseBounds(s string) Rect {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "[")
	s = strings.TrimSuffix(s, "]")
	parts := strings.Split(s, "][")
	if len(parts) != 2 {
		return Rect{}
	}
	a := strings.Split(parts[0], ",")
	b := strings.Split(parts[1], ",")
	if len(a) != 2 || len(b) != 2 {
		return Rect{}
	}
	x1, _ := strconv.Atoi(a[0])
	y1, _ := strconv.Atoi(a[1])
	x2, _ := strconv.Atoi(b[0])
	y2, _ := strconv.Atoi(b[1])
	return Rect{X1: x1, Y1: y1, X2: x2, Y2: y2}
}

func parseHierarchy(raw []byte) (Hierarchy, error) {
	var doc xmlHierarchy
	if err := xml.Unmarshal(raw, &doc); err != nil {
		return Hierarchy{}, fmt.Errorf("parse uiautomator XML: %w", err)
	}
	h := Hierarchy{}
	if n, err := strconv.Atoi(doc.Rotation); err == nil {
		h.Rotation = n
	}
	var walk func(n xmlNode, depth int)
	walk = func(n xmlNode, depth int) {
		r := parseBounds(n.Bounds)
		if r.Valid() {
			if r.X2 > h.Width {
				h.Width = r.X2
			}
			if r.Y2 > h.Height {
				h.Height = r.Y2
			}
		}
		clickable := n.Clickable == "true"
		enabled := n.Enabled != "false"
		meaningful := n.Text != "" || n.Desc != "" || n.ID != "" || clickable
		if meaningful && r.Valid() {
			h.Elements = append(h.Elements, UIElement{
				Key:       fmt.Sprintf("%d", len(h.Elements)),
				Text:      n.Text,
				Desc:      n.Desc,
				ID:        n.ID,
				Class:     n.Class,
				Package:   n.Package,
				Bounds:    r,
				Clickable: clickable,
				Enabled:   enabled,
				Depth:     depth,
			})
		}
		for _, k := range n.Nodes {
			walk(k, depth+1)
		}
	}
	for _, n := range doc.Nodes {
		walk(n, 0)
	}
	if len(h.Elements) == 0 {
		return h, errors.New("uiautomator returned no elements")
	}
	return h, nil
}

// Hierarchy dumps and parses the current window hierarchy. During a window
// transition uiautomator can return an empty file for a moment, so retry.
func (c *adbClient) Hierarchy() (Hierarchy, error) {
	const remote = "/sdcard/testmaster-window.xml"
	var last error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			time.Sleep(350 * time.Millisecond)
		}
		if _, err := c.shell(20*time.Second, "uiautomator", "dump", remote); err != nil {
			// Some OEM builds only accept the dump without a path.
			if out, err2 := c.shell(20*time.Second, "uiautomator", "dump"); err2 == nil {
				if i := strings.Index(string(out), "<?xml"); i >= 0 {
					h, perr := parseHierarchy([]byte(string(out)[i:]))
					if perr == nil {
						return h, nil
					}
					last = perr
					continue
				}
			}
			last = err
			continue
		}
		raw, err := c.run(20*time.Second, "exec-out", "cat", remote)
		if err != nil {
			last = err
			continue
		}
		if i := strings.Index(string(raw), "<?xml"); i > 0 {
			raw = raw[i:]
		}
		h, err := parseHierarchy(raw)
		if err == nil {
			_, _ = c.shell(5*time.Second, "rm", "-f", remote)
			return h, nil
		}
		last = err
	}
	_, _ = c.shell(5*time.Second, "rm", "-f", remote)
	if last == nil {
		last = errors.New("uiautomator dump failed")
	}
	return Hierarchy{}, last
}

func (c *adbClient) Tap(x, y int) error {
	_, err := c.shell(10*time.Second, "input", "tap", strconv.Itoa(x), strconv.Itoa(y))
	return err
}

// ScreenSize reads `wm size`, preferring the override size when present.
func (c *adbClient) ScreenSize() (int, int, error) {
	out, err := c.shell(10*time.Second, "wm", "size")
	if err != nil {
		return 0, 0, err
	}
	text := string(out)
	line := ""
	for _, l := range strings.Split(text, "\n") {
		if strings.Contains(l, "Override size") {
			line = l
		}
	}
	if line == "" {
		for _, l := range strings.Split(text, "\n") {
			if strings.Contains(l, "Physical size") {
				line = l
				break
			}
		}
	}
	i := strings.Index(line, ":")
	if i < 0 {
		return 0, 0, fmt.Errorf("unexpected wm size output: %s", truncate(text, 120))
	}
	parts := strings.Split(strings.TrimSpace(line[i+1:]), "x")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("unexpected wm size output: %s", truncate(text, 120))
	}
	w, _ := strconv.Atoi(strings.TrimSpace(parts[0]))
	h, _ := strconv.Atoi(strings.TrimSpace(parts[1]))
	if w <= 0 || h <= 0 {
		return 0, 0, fmt.Errorf("unexpected wm size output: %s", truncate(text, 120))
	}
	return w, h, nil
}

func (c *adbClient) Swipe(x1, y1, x2, y2, durationMS int) error {
	if durationMS <= 0 {
		durationMS = 300
	}
	_, err := c.shell(15*time.Second, "input", "swipe",
		strconv.Itoa(x1), strconv.Itoa(y1), strconv.Itoa(x2), strconv.Itoa(y2), strconv.Itoa(durationMS))
	return err
}

// InputText types through `adb shell input text`, escaping the remote shell's
// metacharacters. Spaces must be %s for Android's input command.
func (c *adbClient) InputText(text string) error {
	escaped := escapeADBText(text)
	_, err := c.shell(15*time.Second, "input", "text", escaped)
	return err
}

func escapeADBText(text string) string {
	return strings.NewReplacer(
		`\`, `\\`,
		`%`, `\%`,
		` `, `%s`,
		`'`, `\'`,
		`"`, `\"`,
		`&`, `\&`,
		`<`, `\<`,
		`>`, `\>`,
		`|`, `\|`,
		`;`, `\;`,
		`(`, `\(`,
		`)`, `\)`,
		`$`, `\$`,
		"`", "\\`",
		`!`, `\!`,
		`*`, `\*`,
		`?`, `\?`,
		`[`, `\[`,
		`]`, `\]`,
		`{`, `\{`,
		`}`, `\}`,
		`#`, `\#`,
		`~`, `\~`,
	).Replace(text)
}

func (c *adbClient) Key(name string) error {
	code := strings.ToUpper(strings.TrimSpace(name))
	switch code {
	case "BACK":
		code = "4"
	case "HOME":
		code = "3"
	case "ENTER", "RETURN":
		code = "66"
	case "TAB":
		code = "61"
	case "DELETE", "DEL":
		code = "67"
	case "POWER":
		code = "26"
	case "ESCAPE", "ESC":
		code = "111"
	case "APP_SWITCH", "RECENTS":
		code = "187"
	case "VOLUME_UP":
		code = "24"
	case "VOLUME_DOWN":
		code = "25"
	default:
		if _, err := strconv.Atoi(code); err != nil {
			return fmt.Errorf("unknown key %q", name)
		}
	}
	_, err := c.shell(10*time.Second, "input", "keyevent", code)
	return err
}

func (c *adbClient) Erase(count int) error {
	if count <= 0 {
		count = 50
	}
	// KEYCODE_DEL, batched to keep the round trips low.
	args := []string{"input", "keyevent"}
	for i := 0; i < count; i++ {
		args = append(args, "67")
	}
	_, err := c.shell(20*time.Second, args[0], args[1:]...)
	return err
}

func (c *adbClient) Launch(pkg string) error {
	if strings.TrimSpace(pkg) == "" {
		return errors.New("app id is empty")
	}
	// Wake and unlock first: a cold device can otherwise launch the app behind
	// the keyguard and every later assertion sees a black screen.
	_, _ = c.shell(5*time.Second, "input", "keyevent", "KEYCODE_WAKEUP")
	_, _ = c.shell(5*time.Second, "wm", "dismiss-keyguard")
	time.Sleep(150 * time.Millisecond)
	// A cold start avoids resuming the activity left over from the previous
	// flow, which is what monkey does by itself.
	_, _ = c.shell(10*time.Second, "am", "force-stop", pkg)
	time.Sleep(250 * time.Millisecond)
	_, err := c.shell(20*time.Second, "monkey", "-p", pkg, "-c", "android.intent.category.LAUNCHER", "1")
	return err
}

func (c *adbClient) Stop(pkg string) error {
	if strings.TrimSpace(pkg) == "" {
		return nil
	}
	_, err := c.shell(15*time.Second, "am", "force-stop", pkg)
	return err
}

// Clear removes all app data. The app must be relaunched afterwards.
func (c *adbClient) Clear(pkg string) error {
	if strings.TrimSpace(pkg) == "" {
		return errors.New("app id is empty")
	}
	_, err := c.shell(20*time.Second, "pm", "clear", pkg)
	return err
}

// HideKeyboard sends BACK, which the IME consumes while it is visible.
func (c *adbClient) HideKeyboard() error {
	return c.Key("BACK")
}

func (c *adbClient) OpenLink(url string) error {
	url = strings.TrimSpace(url)
	if url == "" {
		return errors.New("openLink URL is empty")
	}
	_, err := c.shell(15*time.Second, "am", "start", "-a", "android.intent.action.VIEW", "-d", url)
	return err
}

// findADB looks in PATH, the Android SDK locations and TestMaster's own
// platform-tools download.
func findADB() string {
	if p := os.Getenv("TESTMASTER_ADB"); p != "" {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if p, err := exec.LookPath("adb"); err == nil {
		return p
	}
	var candidates []string
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		candidates = append(candidates,
			filepath.Join(local, "TestMaster", "platform-tools", "adb.exe"),
			filepath.Join(local, "Android", "Sdk", "platform-tools", "adb.exe"),
		)
	}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, filepath.Join(home, "AppData", "Local", "Android", "Sdk", "platform-tools", "adb.exe"))
	}
	candidates = append(candidates,
		`C:\platform-tools\adb.exe`,
		filepath.Join(`C:\Android\platform-tools`, "adb.exe"),
	)
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func platformToolsDir() string {
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		return filepath.Join(local, "TestMaster", "platform-tools")
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "testmaster-platform-tools")
	}
	return filepath.Join(cache, "TestMaster", "platform-tools")
}

const platformToolsURL = "https://dl.google.com/android/repository/platform-tools-latest-windows.zip"

// installPlatformTools downloads Google's platform-tools zip and extracts it
// into dest. It returns the adb path. No binary is stored in the repo.
func installPlatformTools(dest string) (string, error) {
	req, err := http.NewRequest(http.MethodGet, platformToolsURL, nil)
	if err != nil {
		return "", err
	}
	client := &http.Client{Timeout: 10 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("download platform-tools: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download platform-tools: HTTP %s", resp.Status)
	}

	tmp, err := os.CreateTemp("", "testmaster-platform-tools-*.zip")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := io.Copy(tmp, resp.Body); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := extractPlatformTools(tmpName, dest); err != nil {
		return "", err
	}
	adb := filepath.Join(dest, "adb.exe")
	if _, err := os.Stat(adb); err != nil {
		return "", fmt.Errorf("platform-tools zip did not contain adb.exe")
	}
	return adb, nil
}

func extractPlatformTools(zipPath, dest string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("open platform-tools zip: %w", err)
	}
	defer zr.Close()
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}
	const prefix = "platform-tools/"
	for _, f := range zr.File {
		name := filepath.ToSlash(f.Name)
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		rel := strings.TrimPrefix(name, prefix)
		if rel == "" {
			continue
		}
		target := filepath.Join(dest, filepath.FromSlash(rel))
		if !strings.HasPrefix(filepath.Clean(target), filepath.Clean(dest)+string(os.PathSeparator)) && filepath.Clean(target) != filepath.Clean(dest) {
			return fmt.Errorf("zip entry escapes destination: %s", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
		if err != nil {
			rc.Close()
			return err
		}
		_, cErr := io.Copy(out, rc)
		rc.Close()
		cErr2 := out.Close()
		if cErr != nil {
			return cErr
		}
		if cErr2 != nil {
			return cErr2
		}
	}
	return nil
}

// selectorForElement chooses the most stable Maestro selector available:
// unique text, unique content description, resource id, then a visual point.
func selectorForElement(el UIElement, all []UIElement, width, height int) (value string, byID bool, point string) {
	if el.Text != "" && countText(all, el.Text) == 1 {
		return el.Text, false, ""
	}
	if el.Desc != "" && countDesc(all, el.Desc) == 1 {
		return el.Desc, false, ""
	}
	if el.ID != "" {
		return el.ID, true, ""
	}
	if el.Text != "" {
		return el.Text, false, ""
	}
	if el.Desc != "" {
		return el.Desc, false, ""
	}
	if width > 0 && height > 0 {
		cx, cy := el.Bounds.Center()
		return "", false, fmt.Sprintf("%.1f%%,%.1f%%", float64(cx)/float64(width)*100, float64(cy)/float64(height)*100)
	}
	return "", false, ""
}

func countText(all []UIElement, text string) int {
	n := 0
	for _, e := range all {
		if e.Text == text {
			n++
		}
	}
	return n
}

func countDesc(all []UIElement, desc string) int {
	n := 0
	for _, e := range all {
		if e.Desc == desc {
			n++
		}
	}
	return n
}

func stepForElement(kind string, el UIElement, all []UIElement, width, height int) Step {
	v, byID, point := selectorForElement(el, all, width, height)
	return Step{Kind: kind, Value: v, ByID: byID, Point: point}
}

func elementBySelector(all []UIElement, st Step) *UIElement {
	var exact, loose []*UIElement
	for i := range all {
		e := &all[i]
		if st.ByID {
			if e.ID == st.Value {
				exact = append(exact, e)
			}
			continue
		}
		if e.Text == st.Value || e.Value == st.Value || e.Desc == st.Value {
			exact = append(exact, e)
		} else if st.Value != "" &&
			(strings.Contains(strings.ToLower(e.Text), strings.ToLower(st.Value)) ||
				strings.Contains(strings.ToLower(e.Value), strings.ToLower(st.Value)) ||
				strings.Contains(strings.ToLower(e.Desc), strings.ToLower(st.Value))) {
			loose = append(loose, e)
		}
	}
	pick := exact
	if len(pick) == 0 {
		pick = loose
	}
	if len(pick) == 0 {
		return nil
	}
	idx := st.Index
	if idx < 0 {
		idx = 0
	}
	if idx >= len(pick) {
		return nil
	}
	return pick[idx]
}

func parsePoint(s string, width, height int) (int, int, error) {
	parts := strings.Split(strings.TrimSpace(s), ",")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("point %q must look like 50%%,50%%", s)
	}
	parse := func(v string, max int) (float64, error) {
		v = strings.TrimSpace(v)
		if strings.HasSuffix(v, "%") {
			f, err := strconv.ParseFloat(strings.TrimSuffix(v, "%"), 64)
			if err != nil {
				return 0, err
			}
			return f / 100 * float64(max), nil
		}
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return 0, err
		}
		if f >= 0 && f <= 1 {
			return f * float64(max), nil
		}
		return f, nil
	}
	x, err := parse(parts[0], width)
	if err != nil {
		return 0, 0, err
	}
	y, err := parse(parts[1], height)
	if err != nil {
		return 0, 0, err
	}
	return int(x), int(y), nil
}
