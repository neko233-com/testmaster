package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"
)

func shouldRunCLI(args []string) bool {
	for _, a := range args {
		switch a {
		case "run", "--flow", "-flow", "--devices", "-devices", "--serve", "-serve", "--install-adb", "-install-adb":
			return true
		}
	}
	return false
}

// cliMain is the headless entry point used by CI:
//
//	TestMaster Studio.exe run --flow flows/login.yaml --device R58M123
func cliMain(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "run" {
		args = args[1:]
	}
	fs := flag.NewFlagSet("testmaster", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		flowPath = fs.String("flow", "", "Maestro-style YAML flow to run")
		device   = fs.String("device", "", "adb serial; default is the first authorized device")
		adbPath  = fs.String("adb", "", "path to adb; default is auto-detected")
		app      = fs.String("app", "", "app id to launch (defaults to the flow's appId)")
		out      = fs.String("out", "artifacts", "directory for screenshots and reports")
		shots    = fs.Bool("shots", true, "save a screenshot after every step")
		list     = fs.Bool("devices", false, "list adb devices and exit")
		install  = fs.Bool("install-adb", false, "download Android platform-tools into the user cache and exit")
		serve    = fs.String("serve", "", "serve the local control API on this address, e.g. 127.0.0.1:8765")
		include  = fs.String("include-tags", "", "comma-separated tags required to run the flow")
		exclude  = fs.String("exclude-tags", "", "comma-separated tags that skip the flow")
		driver   = fs.String("driver", "adb", "runtime: adb, appium, windows or web")
		appium   = fs.String("appium", "", "Appium 2 server URL, e.g. http://127.0.0.1:4723 (implies --driver appium)")
		platform = fs.String("platform", "", "Appium platform: ios or android (default ios for appium)")
		activity = fs.String("app-activity", "", "Android activity for Appium UiAutomator2")
		capsJSON = fs.String("appium-caps", "", "JSON object merged into Appium alwaysMatch capabilities")
		winProc  = fs.String("win-process", "", "Windows process name, e.g. notepad.exe")
		winTitle = fs.String("win-title", "", "optional Windows window title substring")
		winPath  = fs.String("win-path", "", "optional Windows executable to launch")
		winArgs  = fs.String("win-args", "", "optional arguments for --win-path")
		webURL   = fs.String("web-url", "", "web game URL for --driver web")
		webDebug = fs.String("web-debug", "http://127.0.0.1:9222", "Chrome DevTools endpoint for --driver web")
		chrome   = fs.String("chrome", "", "Chrome/Edge executable for --driver web")
		headless = fs.Bool("web-headless", false, "run the Chrome target headless")
	)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *install {
		path, err := installPlatformTools(platformToolsDir())
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		fmt.Fprintln(stdout, path)
		return 0
	}
	adb := *adbPath
	if adb == "" {
		adb = findADB()
	}
	if *list {
		if adb == "" {
			fmt.Fprintln(stderr, "adb not found — install Android platform-tools or pass --adb")
			return 1
		}
		devices, err := (&adbClient{Path: adb}).Devices()
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		if len(devices) == 0 {
			fmt.Fprintln(stdout, "No devices. Enable USB debugging and authorize this computer.")
			return 0
		}
		for _, d := range devices {
			state := d.State
			if state == "device" {
				state = "online"
			}
			fmt.Fprintf(stdout, "%-22s %-10s %s\n", d.Serial, state, d.Name())
		}
		return 0
	}
	if *serve != "" {
		if adb == "" {
			fmt.Fprintln(stderr, "adb not found — install Android platform-tools or pass --adb")
			return 1
		}
		if err := serveAPI(*serve, adb); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	}
	if *flowPath == "" {
		fmt.Fprintln(stderr, "usage: testmaster run --flow flows/login.yaml [--device SERIAL] [--app com.example]")
		return 2
	}
	f, err := parseFlowFile(*flowPath)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", *flowPath, err)
		return 1
	}
	if !flowMatchesTags(f, splitTagList(*include), splitTagList(*exclude)) {
		fmt.Fprintf(stdout, "SKIP %s · tags %v\n", f.Name, f.Tags)
		return 0
	}
	if *app == "" {
		*app = f.AppID
	}
	if *appium != "" {
		*driver = "appium"
	}
	if *webURL != "" {
		*driver = "web"
	}
	if *winProc != "" || *winPath != "" {
		*driver = "windows"
	}
	if *driver == "web" {
		pageURL := *webURL
		if pageURL == "" {
			pageURL = *app
		}
		if pageURL == "" {
			pageURL = f.AppID
		}
		if !strings.HasPrefix(pageURL, "http://") && !strings.HasPrefix(pageURL, "https://") && !strings.HasPrefix(pageURL, "file://") {
			fmt.Fprintln(stderr, "--driver web needs an http(s) or file URL in --web-url or appId")
			return 2
		}
		client := newWebClient(*webDebug, pageURL, *chrome, *headless)
		dir := reportDir(*out, f.Name)
		rep := runWebFlow(client, f.Steps, runOptions{
			FlowName: f.Name,
			AppID:    pageURL,
			Device:   "chrome",
			ShotDir:  dir,
			Shots:    *shots,
			OnStep:   cliStepPrinter(stdout),
		})
		if err := writeRunReport(rep, dir); err != nil {
			fmt.Fprintln(stderr, "report:", err)
		}
		fmt.Fprintf(stdout, "\n%s · web · %d passed · %d failed · %d ms\nreport: %s\n",
			rep.Status, rep.Passed, rep.Failed, rep.DurationMS, filepath.Join(dir, "report.json"))
		if rep.Status != "PASS" {
			return 1
		}
		return 0
	}
	if *driver == "windows" {
		proc := *winProc
		if proc == "" {
			proc = *app
		}
		if proc == "" {
			proc = f.AppID
		}
		client := newWindowsClient(proc, *winTitle, *winPath, *winArgs)
		dir := reportDir(*out, f.Name)
		rep := runWindowsFlow(client, f.Steps, runOptions{
			FlowName: f.Name,
			AppID:    proc,
			Device:   firstNonEmpty(*winTitle, proc, "windows"),
			ShotDir:  dir,
			Shots:    *shots,
			OnStep:   cliStepPrinter(stdout),
		})
		if err := writeRunReport(rep, dir); err != nil {
			fmt.Fprintln(stderr, "report:", err)
		}
		fmt.Fprintf(stdout, "\n%s · windows · %d passed · %d failed · %d ms\nreport: %s\n",
			rep.Status, rep.Passed, rep.Failed, rep.DurationMS, filepath.Join(dir, "report.json"))
		if rep.Status != "PASS" {
			return 1
		}
		return 0
	}
	if *driver == "appium" {
		if *appium == "" {
			fmt.Fprintln(stderr, "--driver appium needs --appium http://host:4723")
			return 2
		}
		plat := strings.ToLower(strings.TrimSpace(*platform))
		if plat == "" {
			plat = "ios"
		}
		if plat != "ios" && plat != "android" {
			fmt.Fprintln(stderr, "--platform must be ios or android")
			return 2
		}
		caps, err := appiumCaps(plat, *device, *app, *activity, *capsJSON)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		client := newAppiumClient(*appium, plat)
		if err := client.CreateSession(caps); err != nil {
			fmt.Fprintln(stderr, "appium session:", err)
			return 1
		}
		defer client.DeleteSession()
		dir := reportDir(*out, f.Name)
		rep := runAppiumFlow(client, f.Steps, runOptions{
			FlowName: f.Name,
			AppID:    *app,
			Device:   *device,
			ShotDir:  dir,
			Shots:    *shots,
			OnStep: func(i int, res StepResult) {
				mark := "PASS"
				if !res.OK {
					mark = "FAIL"
				}
				fmt.Fprintf(stdout, "%s  %02d  %-11s %-34s %4d ms  %s\n",
					mark, res.Index, res.Kind, truncate(res.Value, 34), res.DurationMS, res.Message)
			},
		})
		if err := writeRunReport(rep, dir); err != nil {
			fmt.Fprintln(stderr, "report:", err)
		}
		fmt.Fprintf(stdout, "\n%s · %s · %d passed · %d failed · %d ms\nreport: %s\n",
			rep.Status, plat, rep.Passed, rep.Failed, rep.DurationMS, filepath.Join(dir, "report.json"))
		if rep.Status != "PASS" {
			return 1
		}
		return 0
	}
	if *driver != "adb" {
		fmt.Fprintln(stderr, "--driver must be adb, appium, windows or web")
		return 2
	}
	if adb == "" {
		fmt.Fprintln(stderr, "adb not found — install Android platform-tools or pass --adb")
		return 1
	}
	client := &adbClient{Path: adb, Serial: *device}
	dir := reportDir(*out, f.Name)
	rep := runADBFlow(client, f.Steps, runOptions{
		FlowName: f.Name,
		AppID:    *app,
		Device:   *device,
		ShotDir:  dir,
		Shots:    *shots,
		OnStep: func(i int, res StepResult) {
			mark := "PASS"
			if !res.OK {
				mark = "FAIL"
			}
			fmt.Fprintf(stdout, "%s  %02d  %-11s %-34s %4d ms  %s\n",
				mark, res.Index, res.Kind, truncate(res.Value, 34), res.DurationMS, res.Message)
		},
	})
	if err := writeRunReport(rep, dir); err != nil {
		fmt.Fprintln(stderr, "report:", err)
	}
	fmt.Fprintf(stdout, "\n%s · %d passed · %d failed · %d ms\nreport: %s\n",
		rep.Status, rep.Passed, rep.Failed, rep.DurationMS, filepath.Join(dir, "report.json"))
	if rep.Status != "PASS" {
		return 1
	}
	return 0
}

func cliStepPrinter(stdout io.Writer) func(int, StepResult) {
	return func(i int, res StepResult) {
		mark := "PASS"
		if !res.OK {
			mark = "FAIL"
		}
		fmt.Fprintf(stdout, "%s  %02d  %-11s %-34s %4d ms  %s\n",
			mark, res.Index, res.Kind, truncate(res.Value, 34), res.DurationMS, res.Message)
	}
}

func appiumCaps(platform, device, app, activity, extraJSON string) (map[string]any, error) {
	automation := "XCUITest"
	if platform == "android" {
		automation = "UiAutomator2"
	}
	caps := map[string]any{
		"platformName":             platform,
		"appium:automationName":    automation,
		"appium:noReset":           true,
		"appium:newCommandTimeout": 300,
		"appium:autoAcceptAlerts":  true,
	}
	if device != "" {
		caps["appium:udid"] = device
		caps["appium:deviceName"] = device
	}
	if app != "" {
		if platform == "ios" {
			caps["appium:bundleId"] = app
		} else {
			caps["appium:appPackage"] = app
		}
	}
	if platform == "android" && activity != "" {
		caps["appium:appActivity"] = activity
	}
	if strings.TrimSpace(extraJSON) != "" {
		var extra map[string]any
		if err := json.Unmarshal([]byte(extraJSON), &extra); err != nil {
			return nil, fmt.Errorf("--appium-caps: %w", err)
		}
		for k, v := range extra {
			caps[k] = v
		}
	}
	return caps, nil
}
