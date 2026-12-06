package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func windowsAssertOnce(c *windowsClient, st Step) (bool, string) {
	w, err := c.Window()
	if err != nil {
		return false, err.Error()
	}
	if st.Point != "" {
		x, y, perr := parsePoint(st.Point, w.Width, w.Height)
		if perr != nil {
			return false, perr.Error()
		}
		for _, el := range w.Elements {
			if el.Bounds.Contains(x, y) {
				return true, ""
			}
		}
		return false, ""
	}
	if elementBySelector(w.Elements, st) != nil {
		return true, ""
	}
	if !st.ByID {
		if png, _, serr := c.Screenshot(); serr == nil {
			if line, oerr := ocrFindLineInPNG(png, st.Value, st.Index); oerr == nil && line != nil {
				return true, ""
			}
		}
	}
	return false, ""
}

// runWindowsFlow executes a flow against a desktop window. It is engine
// agnostic: UI Automation is an accelerator, the screenshot is ground truth.
func runWindowsFlow(c *windowsClient, steps []Step, opts runOptions) RunReport {
	rep := RunReport{
		Flow:      opts.FlowName,
		AppID:     opts.AppID,
		Device:    opts.Device,
		StartedAt: time.Now(),
	}
	if rep.Flow == "" {
		rep.Flow = "flow"
	}
	if rep.Device == "" {
		rep.Device = c.Process
	}
	if rep.AppID == "" {
		rep.AppID = c.Process
	}
	if err := c.EnsureReady(); err != nil {
		rep.Status = "FAIL"
		rep.Steps = []StepResult{{Index: 1, Kind: "window", OK: false, Message: err.Error()}}
		rep.Failed = 1
		rep.DurationMS = time.Since(rep.StartedAt).Milliseconds()
		return rep
	}
	if opts.Shots && opts.ShotDir != "" {
		_ = os.MkdirAll(opts.ShotDir, 0o755)
	}
	for i, st := range steps {
		start := time.Now()
		ok, msg, shot := execWindowsStep(c, opts.AppID, st, opts.ShotDir, i+1)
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

func windowsFind(c *windowsClient, st Step) (*UIElement, error) {
	if st.Point != "" {
		return nil, nil
	}
	hier, err := c.Hierarchy()
	if err != nil {
		return nil, err
	}
	el := elementBySelector(hier.Elements, st)
	if el == nil {
		return nil, fmt.Errorf("%s not found", st.Display())
	}
	return el, nil
}

func windowsPressKeys(name string) string {
	switch strings.ToUpper(strings.TrimSpace(name)) {
	case "ENTER", "RETURN":
		return "{ENTER}"
	case "TAB":
		return "{TAB}"
	case "BACK", "BACKSPACE", "DELETE", "DEL":
		return "{BACKSPACE}"
	case "ESC", "ESCAPE":
		return "{ESC}"
	case "UP":
		return "{UP}"
	case "DOWN":
		return "{DOWN}"
	case "LEFT":
		return "{LEFT}"
	case "RIGHT":
		return "{RIGHT}"
	case "HOME":
		return "{HOME}"
	case "END":
		return "{END}"
	case "SPACE":
		return " "
	default:
		return name
	}
}

func execWindowsStep(c *windowsClient, appID string, st Step, shotDir string, index int) (bool, string, string) {
	switch st.Kind {
	case stepLaunch:
		if err := c.Launch(); err != nil {
			return false, "launchApp · " + err.Error(), ""
		}
		sleepStep(1200 * time.Millisecond)
		return true, "launchApp · " + firstNonEmpty(c.Path, c.Process, appID), ""

	case stepTap:
		w, err := c.Window()
		if err != nil {
			return false, "tapOn · " + err.Error(), ""
		}
		var x, y int
		label := st.Display()
		if st.Point != "" {
			x, y, err = parsePoint(st.Point, w.Width, w.Height)
			if err != nil {
				return false, "tapOn · " + err.Error(), ""
			}
		} else {
			el, ferr := windowsFind(c, st)
			if ferr != nil {
				// Visual fallback for canvas / game surfaces.
				if png, _, serr := c.Screenshot(); serr == nil {
					if line, oerr := ocrFindLineInPNG(png, st.Value, st.Index); oerr == nil && line != nil {
						x = (line.X1 + line.X2) / 2
						y = (line.Y1 + line.Y2) / 2
						label += " · OCR"
					}
				}
				if x == 0 && y == 0 {
					return false, "tapOn · " + ferr.Error(), ""
				}
			} else {
				x, y = el.Bounds.Center()
			}
		}
		// UI Automation bounds and screenshot pixels are window-relative;
		// the click driver expects absolute desktop coordinates.
		if err := c.Tap(w.X+x, w.Y+y); err != nil {
			return false, "tapOn · " + err.Error(), ""
		}
		sleepStep(300 * time.Millisecond)
		return true, fmt.Sprintf("tapOn %s · (%d,%d)", label, x, y), ""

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
		if err := c.Key("^a"); err != nil {
			return false, "eraseText · " + err.Error(), ""
		}
		if err := c.Key("{BACKSPACE}"); err != nil {
			return false, "eraseText · " + err.Error(), ""
		}
		return true, "eraseText", ""

	case stepAssert, stepAssertN:
		deadline := time.Time{}
		if st.TimeoutMS > 0 {
			deadline = time.Now().Add(time.Duration(st.TimeoutMS) * time.Millisecond)
		}
		for {
			found, errMsg := windowsAssertOnce(c, st)
			if errMsg != "" {
				return false, st.Kind + " · " + errMsg, ""
			}
			if st.Kind == stepAssertN {
				if !found {
					return true, "assertNotVisible " + st.Display(), ""
				}
				if deadline.IsZero() || time.Now().After(deadline) {
					return false, fmt.Sprintf("assertNotVisible %s — still visible", st.Display()), ""
				}
			} else {
				if found {
					return true, "assertVisible " + st.Display(), ""
				}
				if deadline.IsZero() || time.Now().After(deadline) {
					return false, fmt.Sprintf("assertVisible %s — not found", st.Display()), ""
				}
			}
			sleepStep(700 * time.Millisecond)
		}

	case stepBack:
		if err := c.Back(); err != nil {
			return false, "back · " + err.Error(), ""
		}
		sleepStep(250 * time.Millisecond)
		return true, "back", ""

	case stepPress:
		if err := c.Key(windowsPressKeys(st.Value)); err != nil {
			return false, "pressKey · " + err.Error(), ""
		}
		sleepStep(200 * time.Millisecond)
		return true, "pressKey " + st.Value, ""

	case stepWait:
		sleepStep(700 * time.Millisecond)
		return true, "waitForAnimationToEnd", ""

	case stepHideKbd:
		if err := c.HideKeyboard(); err != nil {
			return false, "hideKeyboard · " + err.Error(), ""
		}
		return true, "hideKeyboard", ""

	case stepClear:
		// Generic desktop apps have no data sandbox; restart is the closest
		// universal reset.
		if err := c.Stop(); err != nil {
			return false, "clearState · " + err.Error(), ""
		}
		if err := c.Launch(); err != nil {
			return false, "clearState · " + err.Error(), ""
		}
		sleepStep(900 * time.Millisecond)
		return true, "clearState · restart " + firstNonEmpty(c.Path, c.Process, appID), ""

	case stepStop:
		if err := c.Stop(); err != nil {
			return false, "stopApp · " + err.Error(), ""
		}
		return true, "stopApp", ""

	case stepOpenLink:
		if err := openExternalURL(st.Value); err != nil {
			return false, "openLink · " + err.Error(), ""
		}
		return true, "openLink " + st.Value, ""

	case stepSwipe, stepScroll:
		w, err := c.Window()
		if err != nil {
			return false, st.Kind + " · " + err.Error(), ""
		}
		dir := strings.ToUpper(st.Direction)
		if st.Kind == stepScroll || dir == "" {
			dir = "UP"
		}
		dur := st.DurationMS
		if dur <= 0 {
			dur = 350
		}
		x1, y1, x2, y2 := swipeVector(dir, w.Width, w.Height)
		if err := c.Drag(w.X+x1, w.Y+y1, w.X+x2, w.Y+y2, dur); err != nil {
			return false, st.Kind + " · " + err.Error(), ""
		}
		sleepStep(300 * time.Millisecond)
		return true, fmt.Sprintf("%s %s · %d ms", st.Kind, dir, dur), ""

	case stepScrollTo:
		timeout := time.Duration(st.TimeoutMS) * time.Millisecond
		if timeout <= 0 {
			timeout = 10 * time.Second
		}
		deadline := time.Now().Add(timeout)
		for attempt := 0; ; attempt++ {
			if _, err := windowsFind(c, st); err == nil {
				return true, "scrollUntilVisible " + st.Display(), ""
			}
			if attempt%2 == 0 && !st.ByID {
				if png, _, serr := c.Screenshot(); serr == nil {
					if line, oerr := ocrFindLineInPNG(png, st.Value, st.Index); oerr == nil && line != nil {
						return true, "scrollUntilVisible " + st.Display() + " · OCR", ""
					}
				}
			}
			if time.Now().After(deadline) {
				return false, "scrollUntilVisible " + st.Display() + " — not found", ""
			}
			w, err := c.Window()
			if err != nil {
				return false, "scrollUntilVisible · " + err.Error(), ""
			}
			x1, y1, x2, y2 := scrollSwipeVector(st.Direction, w.Width, w.Height)
			if err := c.Drag(w.X+x1, w.Y+y1, w.X+x2, w.Y+y2, 350); err != nil {
				return false, "scrollUntilVisible · " + err.Error(), ""
			}
			sleepStep(400 * time.Millisecond)
		}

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

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
