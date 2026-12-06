package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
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
	raw, err := os.ReadFile(*flowPath)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	f, err := parseFlowYAML(raw)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", *flowPath, err)
		return 1
	}
	if *app == "" {
		*app = f.AppID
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
