package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func webAssertOnce(c *webClient, st Step) (bool, string) {
	if st.Point != "" {
		return true, "" // a point assertion on web means "the page is alive"
	}
	if _, err := c.Find(st); err == nil {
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

// runWebFlow executes a flow in a Chromium page. DOM selectors are used when
// present; canvas/WebGL games fall back to coordinates, OCR and screenshots.
func runWebFlow(c *webClient, steps []Step, opts runOptions) RunReport {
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
		rep.Device = "chrome"
	}
	if rep.AppID == "" {
		rep.AppID = c.URL
	}
	if err := c.EnsureReady(); err != nil {
		rep.Status = "FAIL"
		rep.Steps = []StepResult{{Index: 1, Kind: "browser", OK: false, Message: err.Error()}}
		rep.Failed = 1
		rep.DurationMS = time.Since(rep.StartedAt).Milliseconds()
		return rep
	}
	if opts.Shots && opts.ShotDir != "" {
		_ = os.MkdirAll(opts.ShotDir, 0o755)
	}
	for i, st := range steps {
		start := time.Now()
		ok, msg, shot := execWebStep(c, opts.AppID, st, opts.ShotDir, i+1)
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

func webTapPointFromOCR(c *webClient, line *OCRLine) (float64, float64) {
	if line == nil {
		return 0, 0
	}
	x := float64(line.X1+line.X2) / 2
	y := float64(line.Y1+line.Y2) / 2
	if c.width > 0 && c.height > 0 {
		if vw, vh, err := c.Viewport(); err == nil && vw > 0 && vh > 0 {
			x *= float64(vw) / float64(c.width)
			y *= float64(vh) / float64(c.height)
		}
	}
	return x, y
}

func execWebStep(c *webClient, appURL string, st Step, shotDir string, index int) (bool, string, string) {
	switch st.Kind {
	case stepLaunch:
		target := strings.TrimSpace(st.Value)
		if target == "" {
			target = strings.TrimSpace(appURL)
		}
		if target == "" {
			target = c.URL
		}
		if target == "" {
			return false, "launchApp · no URL", ""
		}
		if err := c.Navigate(target); err != nil {
			return false, "launchApp · " + err.Error(), ""
		}
		sleepStep(500 * time.Millisecond)
		return true, "launchApp · " + target, ""

	case stepTap:
		if st.Point != "" {
			vw, vh, err := c.Viewport()
			if err != nil {
				return false, "tapOn · " + err.Error(), ""
			}
			x, y, err := parsePoint(st.Point, vw, vh)
			if err != nil {
				return false, "tapOn · " + err.Error(), ""
			}
			if err := c.TapPoint(float64(x), float64(y)); err != nil {
				return false, "tapOn · " + err.Error(), ""
			}
			return true, fmt.Sprintf("tapOn point %s · (%d,%d)", st.Point, x, y), ""
		}
		el, err := c.Find(st)
		if err != nil {
			if png, _, serr := c.Screenshot(); serr == nil {
				if line, oerr := ocrFindLineInPNG(png, st.Value, st.Index); oerr == nil && line != nil {
					x, y := webTapPointFromOCR(c, line)
					if err := c.TapPoint(x, y); err != nil {
						return false, "tapOn · " + err.Error(), ""
					}
					return true, fmt.Sprintf("tapOn %s · OCR (%d,%d)", st.Display(), int(x), int(y)), ""
				}
			}
			return false, "tapOn · " + err.Error(), ""
		}
		if err := c.Click(el); err != nil {
			return false, "tapOn · " + err.Error(), ""
		}
		return true, fmt.Sprintf("tapOn %s · (%.0f,%.0f)", st.Display(), el.X+el.W/2, el.Y+el.H/2), ""

	case stepInput:
		if st.Value == "" {
			return true, "inputText · empty", ""
		}
		if err := c.InputText(st.Value); err != nil {
			return false, "inputText · " + err.Error(), ""
		}
		return true, fmt.Sprintf("inputText %q", st.Value), ""

	case stepErase:
		if err := c.Erase(); err != nil {
			return false, "eraseText · " + err.Error(), ""
		}
		return true, "eraseText", ""

	case stepAssert, stepAssertN:
		deadline := time.Time{}
		if st.TimeoutMS > 0 {
			deadline = time.Now().Add(time.Duration(st.TimeoutMS) * time.Millisecond)
		}
		for {
			found, errMsg := webAssertOnce(c, st)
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
		return true, "back", ""

	case stepPress:
		if err := c.PressKey(st.Value); err != nil {
			return false, "pressKey · " + err.Error(), ""
		}
		return true, "pressKey " + st.Value, ""

	case stepWait:
		sleepStep(700 * time.Millisecond)
		return true, "waitForAnimationToEnd", ""

	case stepHideKbd:
		if err := c.PressKey("ESC"); err != nil {
			return false, "hideKeyboard · " + err.Error(), ""
		}
		return true, "hideKeyboard", ""

	case stepClear:
		if err := c.ClearState(); err != nil {
			return false, "clearState · " + err.Error(), ""
		}
		return true, "clearState · " + c.URL, ""

	case stepStop:
		if err := c.Stop(); err != nil {
			return false, "stopApp · " + err.Error(), ""
		}
		return true, "stopApp", ""

	case stepOpenLink:
		if err := c.Navigate(st.Value); err != nil {
			return false, "openLink · " + err.Error(), ""
		}
		return true, "openLink " + st.Value, ""

	case stepSwipe, stepScroll:
		vw, vh, err := c.Viewport()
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
		x1, y1, x2, y2 := swipeVector(dir, vw, vh)
		if err := c.Swipe(x1, y1, x2, y2, dur); err != nil {
			return false, st.Kind + " · " + err.Error(), ""
		}
		return true, fmt.Sprintf("%s %s · %d ms", st.Kind, dir, dur), ""

	case stepScrollTo:
		timeout := time.Duration(st.TimeoutMS) * time.Millisecond
		if timeout <= 0 {
			timeout = 10 * time.Second
		}
		deadline := time.Now().Add(timeout)
		for attempt := 0; ; attempt++ {
			if _, err := c.Find(st); err == nil {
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
			vw, vh, err := c.Viewport()
			if err != nil {
				return false, "scrollUntilVisible · " + err.Error(), ""
			}
			x1, y1, x2, y2 := scrollSwipeVector(st.Direction, vw, vh)
			if err := c.Swipe(x1, y1, x2, y2, 350); err != nil {
				return false, "scrollUntilVisible · " + err.Error(), ""
			}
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
