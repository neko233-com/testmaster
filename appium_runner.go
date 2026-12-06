package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func appiumAssertOnce(c *appiumClient, st Step) (bool, string) {
	if st.Point != "" {
		return false, "point assertions need the ADB hierarchy or OCR"
	}
	_, err := appiumFind(c, st)
	return err == nil, ""
}

// runAppiumFlow executes a flow against a real iOS device (XCUITest) or an
// Android device through Appium/UiAutomator2.
func runAppiumFlow(c *appiumClient, steps []Step, opts runOptions) RunReport {
	rep := RunReport{
		Flow:      opts.FlowName,
		AppID:     opts.AppID,
		Device:    opts.Device,
		StartedAt: time.Now(),
	}
	if rep.Flow == "" {
		rep.Flow = "flow"
	}
	if c.SessionID == "" {
		rep.Status = "FAIL"
		rep.Steps = []StepResult{{Index: 1, Kind: "session", OK: false, Message: "appium session is not ready"}}
		rep.Failed = 1
		rep.DurationMS = time.Since(rep.StartedAt).Milliseconds()
		return rep
	}
	if opts.Shots && opts.ShotDir != "" {
		_ = os.MkdirAll(opts.ShotDir, 0o755)
	}
	var lastElement string
	for i, st := range steps {
		start := time.Now()
		ok, msg, shot, elem := execAppiumStep(c, opts.AppID, st, lastElement, opts.ShotDir, i+1)
		if elem != "" {
			lastElement = elem
		}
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

func appiumFind(c *appiumClient, st Step) (string, error) {
	if st.Point != "" {
		return "", fmt.Errorf("point selectors are tapped, not resolved")
	}
	if strings.TrimSpace(st.Value) == "" {
		return "", fmt.Errorf("empty selector")
	}
	var ids []string
	if !st.ByID {
		if found, err := c.FindElements("accessibility id", st.Value); err == nil {
			ids = append(ids, found...)
		}
	}
	found, err := c.FindElements("xpath", appiumXPath(st))
	if err != nil && len(ids) == 0 {
		return "", err
	}
	ids = append(ids, found...)
	if len(ids) == 0 {
		return "", fmt.Errorf("%s not found", st.Display())
	}
	idx := st.Index
	if idx < 0 {
		idx = 0
	}
	if idx >= len(ids) {
		return "", fmt.Errorf("%s index %d exceeds %d matches", st.Display(), idx, len(ids))
	}
	return ids[idx], nil
}

func execAppiumStep(c *appiumClient, appID string, st Step, lastElement, shotDir string, index int) (bool, string, string, string) {
	switch st.Kind {
	case stepLaunch:
		pkg := strings.TrimSpace(st.Value)
		if pkg == "" {
			pkg = appID
		}
		if pkg == "" {
			return false, "launchApp · no app id", "", ""
		}
		if err := c.ActivateApp(pkg); err != nil {
			return false, "launchApp · " + err.Error(), "", ""
		}
		sleepStep(900 * time.Millisecond)
		return true, "launchApp · " + pkg, "", ""

	case stepClear:
		pkg := strings.TrimSpace(st.Value)
		if pkg == "" {
			pkg = appID
		}
		if pkg == "" {
			return false, "clearState · no app id", "", ""
		}
		if err := c.ClearApp(pkg); err != nil {
			return false, "clearState · " + err.Error(), "", ""
		}
		return true, "clearState · " + pkg, "", ""

	case stepStop:
		pkg := strings.TrimSpace(st.Value)
		if pkg == "" {
			pkg = appID
		}
		if pkg == "" {
			return false, "stopApp · no app id", "", ""
		}
		if err := c.TerminateApp(pkg); err != nil {
			return false, "stopApp · " + err.Error(), "", ""
		}
		return true, "stopApp · " + pkg, "", ""

	case stepHideKbd:
		if err := c.HideKeyboard(); err != nil {
			return false, "hideKeyboard · " + err.Error(), "", ""
		}
		sleepStep(200 * time.Millisecond)
		return true, "hideKeyboard", "", ""

	case stepOpenLink:
		return false, "openLink is currently implemented by the ADB driver only", "", ""

	case stepScrollTo:
		timeout := time.Duration(st.TimeoutMS) * time.Millisecond
		if timeout <= 0 {
			timeout = 10 * time.Second
		}
		deadline := time.Now().Add(timeout)
		for {
			if _, err := appiumFind(c, st); err == nil {
				return true, "scrollUntilVisible " + st.Display(), "", ""
			}
			if time.Now().After(deadline) {
				return false, "scrollUntilVisible " + st.Display() + " — not found", "", ""
			}
			w, h, err := c.WindowSize()
			if err != nil {
				return false, "scrollUntilVisible · " + err.Error(), "", ""
			}
			x1, y1, x2, y2 := scrollSwipeVector(st.Direction, w, h)
			if err := c.Swipe(x1, y1, x2, y2, 350); err != nil {
				return false, "scrollUntilVisible · " + err.Error(), "", ""
			}
			sleepStep(450 * time.Millisecond)
		}

	case stepTap:
		if st.Point != "" {
			w, h, err := c.WindowSize()
			if err != nil {
				return false, "tapOn · " + err.Error(), "", ""
			}
			x, y, err := parsePointPercent(st.Point, w, h)
			if err != nil {
				return false, "tapOn · " + err.Error(), "", ""
			}
			if err := c.Tap(x, y); err != nil {
				return false, "tapOn · " + err.Error(), "", ""
			}
			sleepStep(350 * time.Millisecond)
			return true, fmt.Sprintf("tapOn point %s · (%d,%d)", st.Point, x, y), "", ""
		}
		id, err := appiumFind(c, st)
		if err != nil {
			return false, "tapOn · " + err.Error(), "", ""
		}
		if err := c.Click(id); err != nil {
			return false, "tapOn · " + err.Error(), "", ""
		}
		sleepStep(350 * time.Millisecond)
		return true, "tapOn " + st.Display(), "", id

	case stepInput:
		if st.Value == "" {
			return true, "inputText · empty", "", ""
		}
		id, err := c.ActiveElement()
		if err != nil {
			id = lastElement
		}
		if id == "" {
			return false, "inputText · no focused element (tap a field first)", "", ""
		}
		if err := c.SendKeys(id, st.Value); err != nil {
			return false, "inputText · " + err.Error(), "", id
		}
		sleepStep(150 * time.Millisecond)
		return true, fmt.Sprintf("inputText %q", st.Value), "", id

	case stepErase:
		id, err := c.ActiveElement()
		if err != nil {
			id = lastElement
		}
		if id == "" {
			return false, "eraseText · no focused element", "", ""
		}
		if err := c.Clear(id); err != nil {
			return false, "eraseText · " + err.Error(), "", id
		}
		return true, "eraseText", "", id

	case stepAssert, stepAssertN:
		deadline := time.Time{}
		if st.TimeoutMS > 0 {
			deadline = time.Now().Add(time.Duration(st.TimeoutMS) * time.Millisecond)
		}
		for {
			found, errMsg := appiumAssertOnce(c, st)
			if errMsg != "" {
				return false, st.Kind + " · " + errMsg, "", ""
			}
			if st.Kind == stepAssertN {
				if !found {
					return true, "assertNotVisible " + st.Display(), "", ""
				}
				if deadline.IsZero() || time.Now().After(deadline) {
					return false, fmt.Sprintf("assertNotVisible %s — still visible", st.Display()), "", ""
				}
			} else {
				if found {
					return true, "assertVisible " + st.Display(), "", ""
				}
				if deadline.IsZero() || time.Now().After(deadline) {
					return false, fmt.Sprintf("assertVisible %s — not found", st.Display()), "", ""
				}
			}
			sleepStep(700 * time.Millisecond)
		}

	case stepBack:
		if err := c.Back(); err != nil {
			return false, "back · " + err.Error(), "", ""
		}
		sleepStep(350 * time.Millisecond)
		return true, "back", "", ""

	case stepPress:
		name := strings.ToUpper(strings.TrimSpace(st.Value))
		if c.Platform == "ios" && (name == "BACK" || name == "HOME") {
			var err error
			if name == "HOME" {
				_, err = c.Execute("mobile: pressButton", []any{map[string]any{"name": "home"}})
			} else {
				err = c.Back()
			}
			if err != nil {
				return false, "pressKey · " + err.Error(), "", ""
			}
			return true, "pressKey " + name, "", ""
		}
		code := keycodeFor(name)
		if code == 0 {
			return false, "pressKey · unsupported key " + name, "", ""
		}
		if err := c.PressKeycode(code); err != nil {
			return false, "pressKey · " + err.Error(), "", ""
		}
		sleepStep(200 * time.Millisecond)
		return true, "pressKey " + name, "", ""

	case stepWait:
		sleepStep(700 * time.Millisecond)
		return true, "waitForAnimationToEnd", "", ""

	case stepSwipe, stepScroll:
		w, h, err := c.WindowSize()
		if err != nil {
			return false, st.Kind + " · " + err.Error(), "", ""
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
			return false, st.Kind + " · " + err.Error(), "", ""
		}
		sleepStep(400 * time.Millisecond)
		return true, fmt.Sprintf("%s %s · %d ms", st.Kind, dir, dur), "", ""

	case stepShot:
		raw, err := c.Screenshot()
		if err != nil {
			return false, "takeScreenshot · " + err.Error(), "", ""
		}
		name := st.Value
		if name == "" {
			name = fmt.Sprintf("step-%02d", index)
		}
		path := ""
		if shotDir != "" {
			path = filepath.Join(shotDir, sanitizeFile(name)+".png")
			if err := os.MkdirAll(shotDir, 0o755); err != nil {
				return false, "takeScreenshot · " + err.Error(), "", ""
			}
			if err := os.WriteFile(path, raw, 0o644); err != nil {
				return false, "takeScreenshot · " + err.Error(), "", ""
			}
		}
		return true, "takeScreenshot " + name, path, ""
	}
	return false, "unknown step " + st.Kind, "", ""
}
