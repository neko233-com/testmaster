package main

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// StepResult is one executed flow step, in the JSON and JUnit reports.
type StepResult struct {
	Index      int    `json:"index"`
	Kind       string `json:"kind"`
	Value      string `json:"value,omitempty"`
	OK         bool   `json:"ok"`
	Message    string `json:"message"`
	DurationMS int64  `json:"durationMs"`
	Screenshot string `json:"screenshot,omitempty"`
}

// RunReport is written next to screenshots for every real-device run.
type RunReport struct {
	Flow       string       `json:"flow"`
	AppID      string       `json:"appId"`
	Device     string       `json:"device"`
	StartedAt  time.Time    `json:"startedAt"`
	DurationMS int64        `json:"durationMs"`
	Status     string       `json:"status"`
	Passed     int          `json:"passed"`
	Failed     int          `json:"failed"`
	Steps      []StepResult `json:"steps"`
}

type runOptions struct {
	FlowName string
	AppID    string
	Device   string
	ShotDir  string
	Shots    bool
	OnStep   func(i int, res StepResult)
}

func stepValue(st Step) string {
	if st.Point != "" {
		return "point " + st.Point
	}
	return st.Value
}

func sleepStep(d time.Duration) {
	time.Sleep(d)
}

// ocrFindLine takes a screenshot and finds the nth rendered line containing
// want. It is the visual fallback for surfaces with no uiautomator semantics.
func ocrFindLine(c *adbClient, want string, index int) (*OCRLine, error) {
	if strings.TrimSpace(want) == "" || !ocrAvailable() {
		return nil, nil
	}
	png, _, err := c.Screenshot()
	if err != nil {
		return nil, err
	}
	return ocrFindLineInPNG(png, want, index)
}

func compactOCRText(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), ""))
}

func ocrFindLineInPNG(png []byte, want string, index int) (*OCRLine, error) {
	if strings.TrimSpace(want) == "" || !ocrAvailable() {
		return nil, nil
	}
	res, err := runOCR(png)
	if err != nil {
		return nil, err
	}
	lower := compactOCRText(want)
	n := 0
	for i := range res.Lines {
		if strings.Contains(compactOCRText(res.Lines[i].Text), lower) {
			if n == index {
				return &res.Lines[i], nil
			}
			n++
		}
	}
	return nil, nil
}

// execADBStep runs one step against a real device. It blocks; callers keep it
// off the UI thread.
func execADBStep(c *adbClient, appID string, st Step, shotDir string, index int) (bool, string, string) {
	switch st.Kind {
	case stepLaunch:
		pkg := strings.TrimSpace(st.Value)
		if pkg == "" {
			pkg = appID
		}
		if err := c.Launch(pkg); err != nil {
			return false, "launchApp · " + err.Error(), ""
		}
		sleepStep(900 * time.Millisecond)
		return true, "launchApp · " + pkg, ""

	case stepClear:
		pkg := strings.TrimSpace(st.Value)
		if pkg == "" {
			pkg = appID
		}
		if err := c.Clear(pkg); err != nil {
			return false, "clearState · " + err.Error(), ""
		}
		return true, "clearState · " + pkg, ""

	case stepStop:
		pkg := strings.TrimSpace(st.Value)
		if pkg == "" {
			pkg = appID
		}
		if err := c.Stop(pkg); err != nil {
			return false, "stopApp · " + err.Error(), ""
		}
		return true, "stopApp · " + pkg, ""

	case stepHideKbd:
		if err := c.HideKeyboard(); err != nil {
			return false, "hideKeyboard · " + err.Error(), ""
		}
		sleepStep(200 * time.Millisecond)
		return true, "hideKeyboard", ""

	case stepOpenLink:
		if err := c.OpenLink(st.Value); err != nil {
			return false, "openLink · " + err.Error(), ""
		}
		sleepStep(600 * time.Millisecond)
		return true, "openLink " + st.Value, ""

	case stepTap:
		w, h, err := c.ScreenSize()
		if err != nil {
			return false, "tapOn · " + err.Error(), ""
		}
		if st.Point != "" {
			x, y, err := parsePoint(st.Point, w, h)
			if err != nil {
				return false, "tapOn · " + err.Error(), ""
			}
			if err := c.Tap(x, y); err != nil {
				return false, "tapOn · " + err.Error(), ""
			}
			sleepStep(350 * time.Millisecond)
			return true, fmt.Sprintf("tapOn point %s · (%d,%d)", st.Point, x, y), ""
		}
		hier, err := c.Hierarchy()
		if err != nil {
			return false, "tapOn · hierarchy: " + err.Error(), ""
		}
		el := elementBySelector(hier.Elements, st)
		if el == nil {
			// Visual fallback: some surfaces (games, WebViews, canvas, video)
			// expose no accessibility nodes but do render readable text.
			if line, oerr := ocrFindLine(c, st.Value, st.Index); oerr == nil && line != nil {
				x := (line.X1 + line.X2) / 2
				y := (line.Y1 + line.Y2) / 2
				if err := c.Tap(x, y); err != nil {
					return false, "tapOn · " + err.Error(), ""
				}
				sleepStep(350 * time.Millisecond)
				return true, fmt.Sprintf("tapOn %s · OCR (%d,%d)", st.Display(), x, y), ""
			}
			return false, fmt.Sprintf("tapOn %s — element not found", st.Display()), ""
		}
		x, y := el.Bounds.Center()
		if err := c.Tap(x, y); err != nil {
			return false, "tapOn · " + err.Error(), ""
		}
		sleepStep(350 * time.Millisecond)
		return true, fmt.Sprintf("tapOn %s · (%d,%d)", st.Display(), x, y), ""

	case stepInput:
		if st.Value == "" {
			return true, "inputText · empty", ""
		}
		if err := c.InputText(st.Value); err != nil {
			return false, "inputText · " + err.Error(), ""
		}
		sleepStep(150 * time.Millisecond)
		return true, fmt.Sprintf("inputText %q", st.Value), ""

	case stepErase:
		if err := c.Erase(st.Count); err != nil {
			return false, "eraseText · " + err.Error(), ""
		}
		return true, "eraseText", ""

	case stepAssert, stepAssertN:
		deadline := time.Time{}
		if st.TimeoutMS > 0 {
			deadline = time.Now().Add(time.Duration(st.TimeoutMS) * time.Millisecond)
		}
		for {
			found, errMsg := adbAssertOnce(c, st)
			if errMsg != "" {
				return false, st.Kind + " · " + errMsg, ""
			}
			if st.Kind == stepAssertN {
				if !found {
					return true, fmt.Sprintf("assertNotVisible %s", st.Display()), ""
				}
				if deadline.IsZero() || time.Now().After(deadline) {
					return false, fmt.Sprintf("assertNotVisible %s — still visible", st.Display()), ""
				}
			} else {
				if found {
					return true, fmt.Sprintf("assertVisible %s", st.Display()), ""
				}
				if deadline.IsZero() || time.Now().After(deadline) {
					return false, fmt.Sprintf("assertVisible %s — not found", st.Display()), ""
				}
			}
			sleepStep(600 * time.Millisecond)
		}

	case stepBack:
		if err := c.Key("BACK"); err != nil {
			return false, "back · " + err.Error(), ""
		}
		sleepStep(350 * time.Millisecond)
		return true, "back", ""

	case stepPress:
		if err := c.Key(st.Value); err != nil {
			return false, "pressKey · " + err.Error(), ""
		}
		sleepStep(200 * time.Millisecond)
		return true, "pressKey " + st.Value, ""

	case stepWait:
		sleepStep(700 * time.Millisecond)
		return true, "waitForAnimationToEnd", ""

	case stepScrollTo:
		timeout := time.Duration(st.TimeoutMS) * time.Millisecond
		if timeout <= 0 {
			timeout = 10 * time.Second
		}
		deadline := time.Now().Add(timeout)
		for attempt := 0; ; attempt++ {
			if hier, err := c.Hierarchy(); err == nil {
				if st.Point != "" || elementBySelector(hier.Elements, st) != nil {
					return true, "scrollUntilVisible " + st.Display(), ""
				}
			}
			if !st.ByID && attempt%2 == 0 {
				if line, oerr := ocrFindLine(c, st.Value, st.Index); oerr == nil && line != nil {
					return true, "scrollUntilVisible " + st.Display() + " · OCR", ""
				}
			}
			if time.Now().After(deadline) {
				return false, "scrollUntilVisible " + st.Display() + " — not found", ""
			}
			w, h, err := c.ScreenSize()
			if err != nil {
				return false, "scrollUntilVisible · " + err.Error(), ""
			}
			x1, y1, x2, y2 := scrollSwipeVector(st.Direction, w, h)
			if err := c.Swipe(x1, y1, x2, y2, 350); err != nil {
				return false, "scrollUntilVisible · " + err.Error(), ""
			}
			sleepStep(450 * time.Millisecond)
		}

	case stepSwipe, stepScroll:
		w, h, err := c.ScreenSize()
		if err != nil {
			return false, st.Kind + " · " + err.Error(), ""
		}
		dir := strings.ToUpper(st.Direction)
		if st.Kind == stepScroll || dir == "" {
			dir = "UP"
		}
		dur := st.DurationMS
		if dur <= 0 {
			if st.Kind == stepScroll {
				dur = 400
			} else {
				dur = 300
			}
		}
		x1, y1, x2, y2 := swipeVector(dir, w, h)
		if err := c.Swipe(x1, y1, x2, y2, dur); err != nil {
			return false, st.Kind + " · " + err.Error(), ""
		}
		sleepStep(400 * time.Millisecond)
		return true, fmt.Sprintf("%s %s · %d ms", st.Kind, dir, dur), ""

	case stepShot:
		raw, _, err := c.Screenshot()
		if err != nil {
			return false, "takeScreenshot · " + err.Error(), ""
		}
		name := st.Value
		if name == "" {
			name = fmt.Sprintf("step-%02d", index)
		}
		path := ""
		if shotDir != "" {
			path = filepath.Join(shotDir, sanitizeFile(name)+".png")
			if err := os.MkdirAll(shotDir, 0o755); err != nil {
				return false, "takeScreenshot · " + err.Error(), ""
			}
			if err := os.WriteFile(path, raw, 0o644); err != nil {
				return false, "takeScreenshot · " + err.Error(), ""
			}
		}
		return true, "takeScreenshot " + name, path
	}
	return false, "unknown step " + st.Kind, ""
}

func swipeVector(dir string, w, h int) (int, int, int, int) {
	cx, cy := w/2, h/2
	switch strings.ToUpper(dir) {
	case "DOWN":
		return cx, h * 25 / 100, cx, h * 75 / 100
	case "LEFT":
		return w * 80 / 100, cy, w * 20 / 100, cy
	case "RIGHT":
		return w * 20 / 100, cy, w * 80 / 100, cy
	default: // UP
		return cx, h * 75 / 100, cx, h * 25 / 100
	}
}

// scrollSwipeVector maps a content direction to a finger gesture: scrolling
// down the page means swiping up.
func scrollSwipeVector(dir string, w, h int) (int, int, int, int) {
	switch strings.ToUpper(dir) {
	case "DOWN":
		return swipeVector("UP", w, h)
	case "UP":
		return swipeVector("DOWN", w, h)
	case "LEFT":
		return swipeVector("RIGHT", w, h)
	case "RIGHT":
		return swipeVector("LEFT", w, h)
	default:
		return swipeVector("UP", w, h)
	}
}

func adbAssertOnce(c *adbClient, st Step) (bool, string) {
	hier, err := c.Hierarchy()
	if err != nil {
		return false, "hierarchy: " + err.Error()
	}
	if st.Point != "" {
		w, h := hier.Width, hier.Height
		if w == 0 || h == 0 {
			w, h, err = c.ScreenSize()
			if err != nil {
				return false, err.Error()
			}
		}
		x, y, perr := parsePoint(st.Point, w, h)
		if perr != nil {
			return false, perr.Error()
		}
		for _, el := range hier.Elements {
			if el.Bounds.Contains(x, y) {
				return true, ""
			}
		}
		return false, ""
	}
	if elementBySelector(hier.Elements, st) != nil {
		return true, ""
	}
	if !st.ByID {
		if line, oerr := ocrFindLine(c, st.Value, st.Index); oerr == nil && line != nil {
			return true, ""
		}
	}
	return false, ""
}

func runADBFlow(c *adbClient, steps []Step, opts runOptions) RunReport {
	rep := RunReport{
		Flow:      opts.FlowName,
		AppID:     opts.AppID,
		Device:    opts.Device,
		StartedAt: time.Now(),
	}
	if rep.Flow == "" {
		rep.Flow = "flow"
	}
	if err := c.EnsureReady(); err != nil {
		rep.Status = "FAIL"
		rep.Steps = []StepResult{{Index: 1, Kind: "device", OK: false, Message: err.Error()}}
		rep.Failed = 1
		rep.DurationMS = time.Since(rep.StartedAt).Milliseconds()
		return rep
	}
	if rep.Device == "" {
		rep.Device = c.Serial
	}
	if opts.Shots && opts.ShotDir != "" {
		_ = os.MkdirAll(opts.ShotDir, 0o755)
	}
	for i, st := range steps {
		start := time.Now()
		ok, msg, shot := execADBStep(c, opts.AppID, st, opts.ShotDir, i+1)
		res := StepResult{
			Index:      i + 1,
			Kind:       st.Kind,
			Value:      stepValue(st),
			OK:         ok,
			Message:    msg,
			DurationMS: time.Since(start).Milliseconds(),
			Screenshot: shot,
		}
		rep.Steps = append(rep.Steps, res)
		if ok {
			rep.Passed++
		} else {
			rep.Failed++
		}
		if opts.OnStep != nil {
			opts.OnStep(i, res)
		}
		if !ok {
			break
		}
	}
	rep.DurationMS = time.Since(rep.StartedAt).Milliseconds()
	rep.Status = "PASS"
	if rep.Failed > 0 {
		rep.Status = "FAIL"
	}
	return rep
}

func writeRunReport(rep RunReport, dir string) error {
	if dir == "" {
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "report.json"), append(raw, '\n'), 0o644); err != nil {
		return err
	}
	return writeJUnit(rep, filepath.Join(dir, "report.xml"))
}

type junitSuite struct {
	XMLName  xml.Name     `xml:"testsuite"`
	Name     string       `xml:"name,attr"`
	Tests    int          `xml:"tests,attr"`
	Failures int          `xml:"failures,attr"`
	Time     string       `xml:"time,attr"`
	Cases    []junitCases `xml:"testcase"`
}

type junitCases struct {
	Name      string        `xml:"name,attr"`
	Classname string        `xml:"classname,attr"`
	Time      string        `xml:"time,attr"`
	Failure   *junitFailure `xml:"failure,omitempty"`
}

type junitFailure struct {
	Message string `xml:"message,attr"`
	Body    string `xml:",chardata"`
}

func writeJUnit(rep RunReport, path string) error {
	suite := junitSuite{
		Name:     rep.Flow,
		Tests:    len(rep.Steps),
		Failures: rep.Failed,
		Time:     strconv.FormatFloat(float64(rep.DurationMS)/1000, 'f', 3, 64),
	}
	for _, s := range rep.Steps {
		c := junitCases{
			Name:      fmt.Sprintf("%02d %s %s", s.Index, s.Kind, s.Value),
			Classname: rep.Flow,
			Time:      strconv.FormatFloat(float64(s.DurationMS)/1000, 'f', 3, 64),
		}
		if !s.OK {
			c.Failure = &junitFailure{Message: s.Message, Body: s.Message}
		}
		suite.Cases = append(suite.Cases, c)
	}
	raw, err := xml.MarshalIndent(suite, "", "  ")
	if err != nil {
		return err
	}
	raw = append([]byte(xml.Header), raw...)
	return os.WriteFile(path, raw, 0o644)
}

func sanitizeFile(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "screenshot"
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-.")
	if out == "" {
		return "screenshot"
	}
	if len(out) > 80 {
		out = out[:80]
	}
	return out
}

func reportDir(base, flowName string) string {
	stamp := time.Now().Format("20060102-150405")
	name := sanitizeFile(flowName)
	if name == "" || name == "screenshot" {
		name = "flow"
	}
	return filepath.Join(base, name+"-"+stamp)
}
