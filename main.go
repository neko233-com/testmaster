package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/neko233-com/testmaster/locales"
)

type logEntry struct {
	at  time.Time
	ok  bool
	msg string
}

type app struct {
	win *mygo.Window
	dev *mockDevice

	mode       string // "mock" or "adb"
	deviceName string
	recording  bool

	flows   []flow
	active  int
	stepSel int

	rightTab  int
	selected  string
	elemQuery string

	logs      []logEntry
	logState  ui.ListState
	running   bool
	runStep   int
	runTotal  int
	runPassed int
	runFailed int
	runDur    time.Duration
	runStart  time.Time
	result    string
	lastDir   string

	// ADB bridge and the live visual surface.
	adbPath        string
	adbDevices     []adbDevice
	adbErr         string
	adbLoading     bool
	adbInstallMsg  string
	adbInstallBusy bool
	adbSerial      string
	adbModel       string
	targetPkg      string

	shotBmp     *ui.Bitmap
	shotW       int
	shotH       int
	shotAt      time.Time
	shotErr     string
	hierErr     string
	shotLoading bool
	live        bool
	overlay     bool

	elems   []UIElement
	realSel string

	ocrOn      bool
	ocrLoading bool
	ocrErr     string
	ocrAt      time.Time
	ocrLines   []OCRLine
	ocrW       int
	ocrH       int

	api *apiHandle
}

func newApp() *app {
	a := &app{
		dev:        newMockDevice(),
		mode:       "mock",
		deviceName: "Pixel 8",
		recording:  true,
		active:     0,
		stepSel:    -1,
		live:       true,
		overlay:    true,
		realSel:    "",
		adbPath:    findADB(),
	}
	a.flows = []flow{
		{Name: "Login smoke", Steps: []Step{
			{Kind: stepLaunch},
			{Kind: stepTap, Value: "Email"},
			{Kind: stepInput, Value: "qa@testmaster.dev"},
			{Kind: stepTap, Value: "Password"},
			{Kind: stepInput, Value: "mygo-rocks"},
			{Kind: stepTap, Value: "Sign in"},
			{Kind: stepAssert, Value: "Inbox"},
		}},
		{Name: "Create a note", Steps: []Step{
			{Kind: stepLaunch},
			{Kind: stepTap, Value: "Email"},
			{Kind: stepInput, Value: "demo@testmaster.dev"},
			{Kind: stepTap, Value: "Password"},
			{Kind: stepInput, Value: "hunter2"},
			{Kind: stepTap, Value: "Sign in"},
			{Kind: stepTap, Value: "New note"},
			{Kind: stepAssert, Value: "Untitled note"},
		}},
		{Name: "Empty flow"},
	}
	a.logState.FollowEnd = true
	a.logState.Key = func(i int) any { return i }
	return a
}

func (a *app) activeFlow() *flow {
	if a.active < 0 || a.active >= len(a.flows) {
		return nil
	}
	return &a.flows[a.active]
}

func (a *app) stepCount() int {
	if f := a.activeFlow(); f != nil {
		return len(f.Steps)
	}
	return 0
}

func (a *app) changed() {
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *app) isADB() bool { return a.mode == "adb" && a.adbSerial != "" }

func (a *app) adbClient() *adbClient {
	return &adbClient{Path: a.adbPath, Serial: a.adbSerial}
}

func (a *app) targetAppID() string {
	if a.isADB() {
		return strings.TrimSpace(a.targetPkg)
	}
	return appID
}

func (a *app) isIPhone() bool { return !a.isADB() && a.deviceName == "iPhone 15" }

func (a *app) platform() string {
	if a.isADB() {
		return "Android · ADB"
	}
	if a.isIPhone() {
		return "iOS 18.2"
	}
	return "Android 15"
}

func (a *app) screenSize() string {
	if a.isADB() {
		if a.shotW > 0 && a.shotH > 0 {
			return fmt.Sprintf("%d × %d px", a.shotW, a.shotH)
		}
		return "waiting for device"
	}
	if a.isIPhone() {
		return "393 × 852 dp"
	}
	return "412 × 915 dp"
}

func (a *app) flowYAML() string {
	if f := a.activeFlow(); f != nil {
		return f.yamlWithApp(a.targetAppID())
	}
	return ""
}

func (a *app) view(c *ui.Context) {
	root := a.dev.tree()
	t := c.Theme()
	ui.Column(c).Fill().Background(t.Background).Children(func() {
		a.topBar(c)
		ui.Divider(c)
		ui.Column(c).Grow(1).Children(func() {
			ui.Row(c).Grow(1).AlignItems(ui.Stretch).Children(func() {
				a.sidebar(c)
				a.workspace(c, root)
				a.rightPanel(c, root)
			})
			ui.Divider(c)
			a.console(c)
		})
	})
}

func (a *app) topBar(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Height(58).FillWidth().PaddingX(16).Gap(12).AlignItems(ui.Center).Background(t.Surface).Children(func() {
		mark := ui.Box(c).Size(30, 30).Radius(9).Background(t.Accent).Center()
		mark.Children(func() { ui.Text(c, "T").FontSize(16).Bold().TextColor(t.AccentText) })

		ui.Column(c).Gap(1).Children(func() {
			ui.Text(c, "TestMaster").FontSize(15).Bold()
			ui.Text(c, locales.AppTagline()).FontSize(8).Bold().LetterSpacing(1.1).TextColor(t.TextMuted)
		})

		ui.Text(c, "").Grow(1)

		ui.Column(c).Gap(2).Children(func() {
			ui.Text(c, strings.ToUpper(locales.Device())).FontSize(8).Bold().LetterSpacing(0.8).TextColor(t.TextMuted)
			if a.isADB() {
				ui.Text(c, truncate(a.adbModel+" · "+a.adbSerial, 24)).Font("monospace").FontSize(10.5).TextColor(t.Accent)
			} else {
				ui.Select(c, &a.deviceName, []string{"Pixel 8", "iPhone 15"}).Width(150)
			}
		})

		a.statusPill(c)

		langLabel := "EN"
		if strings.HasPrefix(strings.ToLower(i18n.Locale()), "en") {
			langLabel = "中文"
		}
		lang := ui.ButtonBase(c).Padding(3, 8).Radius(6)
		lang.OnClick(func() {
			if strings.HasPrefix(strings.ToLower(i18n.Locale()), "en") {
				mygo.App.SetLocale("zh-Hans")
			} else {
				mygo.App.SetLocale("en")
			}
		})
		lang.Children(func() { ui.Text(c, langLabel).FontSize(9.5).TextColor(t.TextMuted) })

		ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(4, 8).Radius(7).Background(t.SurfacePressed).Children(func() {
			dot := ui.Box(c).Size(6, 6).Radius(3).Background(t.TextMuted)
			if a.recording {
				dot.Background(t.Danger)
			}
			ui.Text(c, locales.Record()).FontSize(10.5).TextColor(t.Text)
			ui.Switch(c, &a.recording)
		})

		run := ui.PrimaryButton(c, locales.RunFlow())
		run.Disabled(a.running || a.stepCount() == 0)
		run.OnClick(func() { a.startRun() })
	})
}

func (a *app) statusPill(c *ui.Context) {
	t := c.Theme()
	label, color := locales.MockOnline(), t.Success
	if a.isADB() {
		label = "ADB · " + truncate(a.adbSerial, 14)
		color = t.Accent
		if a.shotErr != "" {
			label = locales.AdbOffline()
			color = t.Danger
		}
	} else if a.adbLoading {
		label = locales.AdbScanning()
		color = t.Warning
	}
	ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(5, 8).Radius(6).Background(t.SurfacePressed).Children(func() {
		ui.Box(c).Size(6, 6).Radius(3).Background(color)
		ui.Text(c, label).FontSize(9.5).TextColor(t.TextMuted)
	})
}

func (a *app) sectionLabel(c *ui.Context, s string) {
	ui.Text(c, strings.ToUpper(s)).FontSize(8.5).Bold().LetterSpacing(0.9).TextColor(c.Theme().TextMuted)
}

func (a *app) sidebar(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Width(226).FillHeight().Background(t.Surface).Border(1, t.Border).Padding(12).Gap(7).Children(func() {
		a.sectionLabel(c, locales.MockDevices())
		a.mockDeviceRow(c, "Pixel 8", "Android 15 · 1080×2400")
		a.mockDeviceRow(c, "iPhone 15", "iOS 18.2 · 1179×2556")

		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			a.sectionLabel(c, "ADB")
			ui.Text(c, "").Grow(1)
			refresh := ui.ButtonBase(c).Padding(1, 4).Radius(4)
			if refresh.Hovered() {
				refresh.Background(t.SurfaceHover)
			}
			refresh.OnClick(func() { a.refreshDevices() })
			refresh.Children(func() { ui.Text(c, "↻").FontSize(12).TextColor(t.TextMuted) })
		})
		a.adbPanel(c)

		ui.Divider(c)

		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			a.sectionLabel(c, locales.Flows())
			ui.Text(c, "").Grow(1)
			add := ui.ButtonBase(c).Size(20, 20).Radius(5).Center()
			if add.Hovered() {
				add.Background(t.SurfaceHover)
			}
			add.OnClick(func() {
				a.flows = append(a.flows, flow{Name: fmt.Sprintf("%s %d", locales.FlowName(), len(a.flows)+1)})
				a.active = len(a.flows) - 1
				a.stepSel = -1
				a.changed()
			})
			add.Children(func() { ui.Text(c, "+").FontSize(13).Bold().TextColor(t.TextMuted) })
		})

		ui.Scroll(c).Grow(1).Children(func() {
			for i := range a.flows {
				a.flowRow(c, i)
			}
		})

		a.runtimeCard(c)
	})
}

func (a *app) adbPanel(c *ui.Context) {
	t := c.Theme()
	if a.adbPath == "" {
		ui.Column(c).FillWidth().Padding(7, 8).Gap(5).Radius(7).Background(t.SurfacePressed).Children(func() {
			ui.Text(c, locales.PlatformToolsMissing()).FontSize(10.5).Bold()
			ui.Text(c, locales.DownloadADB()).FontSize(8.5).TextColor(t.TextMuted)
			if a.adbInstallBusy {
				ui.Text(c, a.adbInstallMsg).FontSize(8.5).TextColor(t.Accent)
				return
			}
			btn := ui.PrimaryButton(c, locales.InstallADB())
			btn.OnClick(func() { a.installADB() })
			if a.adbInstallMsg != "" {
				ui.Text(c, a.adbInstallMsg).FontSize(8.5).TextColor(t.Danger)
			}
		})
		return
	}

	ui.Row(c).Padding(1, 4).AlignItems(ui.Center).Children(func() {
		ui.Text(c, truncate(a.adbPath, 29)).Font("monospace").FontSize(7.5).TextColor(t.TextMuted).Grow(1)
		if a.adbLoading {
			ui.Text(c, locales.Scanning()).FontSize(8).TextColor(t.Warning)
		}
	})
	if a.adbErr != "" {
		ui.Text(c, truncate(a.adbErr, 38)).FontSize(8.5).TextColor(t.Danger)
	}
	if len(a.adbDevices) == 0 && !a.adbLoading {
		ui.Column(c).Padding(5, 7).Gap(2).Radius(6).Background(t.SurfacePressed).Children(func() {
			ui.Text(c, locales.NoAndroidDevice()).FontSize(10).Bold()
			ui.Text(c, locales.UsbDebugHint()).FontSize(8.5).TextColor(t.TextMuted)
		})
	}
	for _, d := range a.adbDevices {
		a.adbDeviceRow(c, d)
	}
}

func (a *app) mockDeviceRow(c *ui.Context, name, meta string) {
	t := c.Theme()
	active := !a.isADB() && a.deviceName == name
	row := ui.ButtonBase(c.Key("device-"+name)).FillWidth().Padding(6, 7).Radius(7).Gap(8).AlignItems(ui.Center)
	if active {
		row.Background(t.Accent.Alpha(0.12))
	} else if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	row.OnClick(func() {
		a.selectMock(name)
	})
	row.Children(func() {
		dot := ui.Box(c).Size(7, 7).Radius(4).Background(t.TextMuted.Alpha(0.45))
		if active {
			dot.Background(t.Success)
		}
		ui.Column(c).Grow(1).Gap(1).Children(func() {
			ui.Text(c, name).FontSize(11.5)
			ui.Text(c, meta).FontSize(9).TextColor(t.TextMuted)
		})
		ui.Text(c, "›").FontSize(12).TextColor(t.TextMuted)
	})
}

func (a *app) adbDeviceRow(c *ui.Context, d adbDevice) {
	t := c.Theme()
	active := a.isADB() && a.adbSerial == d.Serial
	row := ui.ButtonBase(c.Key("adb-"+d.Serial)).FillWidth().Padding(6, 7).Radius(7).Gap(8).AlignItems(ui.Center)
	if active {
		row.Background(t.Accent.Alpha(0.12))
	} else if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	row.OnClick(func() { a.selectADB(d) })
	row.Children(func() {
		color := t.Success
		if !d.Ready() {
			color = t.Warning
		}
		ui.Box(c).Size(7, 7).Radius(4).Background(color)
		ui.Column(c).Grow(1).Gap(1).Children(func() {
			ui.Text(c, truncate(d.Name(), 19)).FontSize(11)
			ui.Text(c, truncate(d.Serial+" · "+d.State, 28)).Font("monospace").FontSize(8).TextColor(t.TextMuted)
		})
	})
}

func (a *app) flowRow(c *ui.Context, i int) {
	t := c.Theme()
	row := ui.ButtonBase(c.Key(fmt.Sprintf("flow-%d", i))).FillWidth().Padding(7, 8).Radius(7).Gap(8).AlignItems(ui.Center)
	if i == a.active {
		row.Background(t.SurfacePressed)
	} else if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	row.OnClick(func() {
		a.active = i
		a.stepSel = -1
		a.changed()
	})
	row.Children(func() {
		ui.Column(c).Grow(1).Gap(1).Children(func() {
			ui.Text(c, truncate(a.flows[i].Name, 20)).FontSize(11.5)
			ui.Textf(c, "%d %s", len(a.flows[i].Steps), locales.StepsSuffix()).FontSize(9).TextColor(t.TextMuted)
		})
		if i == a.active {
			ui.Text(c, "●").FontSize(7).TextColor(t.Accent)
		}
	})
}

func (a *app) runtimeCard(c *ui.Context) {
	t := c.Theme()
	title, app, desc := strings.ToUpper(locales.MockRuntime()), "Aurora Notes 2.4.0", locales.MockRuntimeDesc()
	if a.isADB() {
		title = strings.ToUpper(locales.AdbRuntime())
		app = a.targetAppID()
		desc = locales.AdbRuntimeDesc()
	}
	ui.Column(c).FillWidth().Padding(9).Gap(3).Radius(8).Background(t.SurfacePressed).Children(func() {
		ui.Text(c, title).FontSize(8).Bold().LetterSpacing(0.8).TextColor(t.TextMuted)
		ui.Text(c, truncate(app, 26)).Font("monospace").FontSize(9.5).Bold()
		ui.Text(c, desc).FontSize(8.5).TextColor(t.TextMuted)
		if a.api != nil && a.api.Err == nil {
			ui.Text(c, "API  "+a.api.Addr).Font("monospace").FontSize(8).TextColor(t.Accent)
		}
	})
}

func (a *app) workspace(c *ui.Context, root *mockNode) {
	t := c.Theme()
	ui.Column(c).Grow(1).FillHeight().Padding(16).Gap(10).Children(func() {
		title, sub := "Aurora Notes", appID
		if a.isADB() {
			title = a.adbModel
			if title == "" {
				title = locales.AndroidDevice()
			}
			sub = a.targetAppID()
			if sub == "" {
				sub = locales.SetAppIDHint()
			}
		}
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				ui.Text(c, title).FontSize(18).Bold()
				ui.Text(c, sub).Font("monospace").FontSize(9.5).TextColor(t.TextMuted)
			})
			ui.Text(c, "").Grow(1)
			a.chip(c, strings.ToUpper(a.platform()))
			a.chip(c, a.screenSize())
		})

		if a.isADB() {
			a.liveToolbar(c)
		}

		ui.Column(c).Grow(1).Center().Children(func() {
			if a.isADB() {
				a.phoneLive(c)
			} else {
				a.phone(c, root)
			}
		})

		if a.isADB() && a.shotErr != "" {
			ui.Row(c).FillWidth().Padding(6, 8).Gap(8).Radius(7).Background(t.Danger.Alpha(0.10)).AlignItems(ui.Center).Children(func() {
				ui.Text(c, truncate(a.shotErr, 90)).FontSize(9).TextColor(t.Danger).Grow(1)
				retry := ui.ButtonBase(c).Padding(2, 6).Radius(4).Background(t.Danger.Alpha(0.14))
				retry.OnClick(func() { a.refreshADB() })
				retry.Children(func() { ui.Text(c, locales.Retry()).FontSize(9).TextColor(t.Danger) })
			})
		}

		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			dot := ui.Box(c).Size(5, 5).Radius(3).Background(t.TextMuted)
			if a.recording {
				dot.Background(t.Danger)
			}
			hint := locales.RecordOnHint()
			if !a.recording {
				hint = locales.RecordOffHint()
			}
			if a.isADB() {
				if a.recording {
					hint = locales.VisionRecordHint()
				} else {
					hint = locales.VisionHint()
				}
			}
			ui.Text(c, hint).FontSize(9.5).TextColor(t.TextMuted)
		})
	})
}

func (a *app) liveToolbar(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		a.toggle(c, locales.Live(), &a.live)
		a.toggle(c, locales.Vision(), &a.overlay)

		ocr := ui.Button(c, "OCR")
		ocr.OnClick(func() { a.toggleOCR() })
		if a.ocrOn {
			ocr.Background(t.Accent.Alpha(0.16)).TextColor(t.Accent)
		}
		if a.ocrLoading {
			ui.Text(c, locales.ReadingText()).FontSize(8.5).TextColor(t.Warning)
		} else if a.ocrErr != "" {
			ui.Text(c, truncate(a.ocrErr, 30)).FontSize(8.5).TextColor(t.Danger)
		}

		refresh := ui.Button(c, locales.Refresh())
		refresh.Disabled(a.shotLoading)
		refresh.OnClick(func() { a.refreshADB() })
		if a.shotLoading {
			ui.Text(c, locales.Capturing()).FontSize(8.5).TextColor(t.Warning)
		} else if !a.shotAt.IsZero() {
			ui.Text(c, a.shotAt.Format("15:04:05")).Font("monospace").FontSize(8.5).TextColor(t.TextMuted)
		}

		ui.Text(c, "").Grow(1)
		ui.TextInput(c, &a.targetPkg).Placeholder("com.example.app").Width(168)
		launch := ui.Button(c, locales.Launch())
		launch.Disabled(strings.TrimSpace(a.targetPkg) == "")
		launch.OnClick(func() { a.launchReal() })
	})
}

func (a *app) toggle(c *ui.Context, label string, v *bool) {
	t := c.Theme()
	row := ui.Row(c).Gap(5).AlignItems(ui.Center).Padding(3, 7).Radius(6).Background(t.SurfacePressed)
	row.Children(func() {
		ui.Text(c, label).FontSize(9).TextColor(t.TextMuted)
		ui.Switch(c, v)
	})
}

func (a *app) chip(c *ui.Context, s string) {
	t := c.Theme()
	ui.Text(c, s).FontSize(8.5).Bold().LetterSpacing(0.4).TextColor(t.TextMuted).Padding(3, 6).Radius(4).Background(t.SurfacePressed)
}

// phone draws the simulated handset. hardware is the bezel and notch color:
// a physical color, deliberately constant across light and dark themes.
func (a *app) phone(c *ui.Context, root *mockNode) {
	t := c.Theme()
	hardware := ui.RGBA(12, 12, 14, 1)

	outer := ui.Column(c).Width(300).Height(560).Padding(9).Radius(34).Background(hardware).Border(1, t.Border)
	outer.Children(func() {
		ui.Column(c).Fill().Radius(26).Clip().Background(t.Background).Children(func() {
			a.statusBar(c, hardware)
			if a.isIPhone() {
				ui.Row(c).FillWidth().Height(22).Center().Children(func() {
					ui.Box(c).Size(82, 20).Radius(10).Background(hardware)
				})
			}
			ui.Column(c).Grow(1).Children(func() { a.renderMock(c, root) })
			if a.dev.toast != "" {
				ui.Row(c).FillWidth().Padding(6, 10).Center().Children(func() {
					ui.Text(c, a.dev.toast).FontSize(9).TextColor(t.InverseText).Padding(5, 9).Radius(7).Background(t.Inverse)
				})
			}
			ui.Column(c).FillWidth().Height(16).Center().Children(func() {
				ui.Box(c).Size(88, 4).Radius(2).Background(t.TextMuted.Alpha(0.45))
			})
		})
	})
}

// fitSize fits an image of iw×ih into aw×ah without distortion.
func fitSize(aw, ah, iw, ih float32) (float32, float32) {
	if iw <= 0 || ih <= 0 {
		return aw, ah
	}
	scale := aw / iw
	if h := ih * scale; h > ah {
		scale = ah / ih
	}
	return iw * scale, ih * scale
}

// phoneLive is the visual-control surface: a live screenshot, click-to-tap
// mapping and uiautomator node boxes drawn on top.
func (a *app) phoneLive(c *ui.Context) {
	t := c.Theme()
	hardware := ui.RGBA(12, 12, 14, 1)
	outer := ui.Column(c).Width(300).Height(560).Padding(9).Radius(34).Background(hardware).Border(1, t.Border)
	outer.Children(func() {
		ui.Box(c).Fill().Radius(26).Clip().Background(ui.RGBA(0, 0, 0, 1)).Center().Children(func() {
			if a.shotBmp == nil || a.shotW == 0 || a.shotH == 0 {
				ui.Column(c).Gap(6).AlignItems(ui.Center).Children(func() {
					if a.shotLoading {
						ui.Text(c, locales.CapturingDevice()).FontSize(10).TextColor(t.TextMuted)
					} else if a.shotErr != "" {
						ui.Text(c, locales.NoSignal()).FontSize(12).Bold().TextColor(t.Danger)
						ui.Text(c, truncate(a.shotErr, 42)).FontSize(8.5).TextColor(t.TextMuted)
					} else {
						ui.Text(c, locales.WaitingScreenshot()).FontSize(10).TextColor(t.TextMuted)
					}
				})
				return
			}
			dw, dh := fitSize(282, 542, float32(a.shotW), float32(a.shotH))
			ui.Box(c).Size(dw, dh).Clip().Label("device-screen").Children(func() {
				ui.Image(c, a.shotBmp).Fill().Fit(ui.FillBox)
				hit := ui.ButtonBase(c.Key("screen-hit")).Absolute().Fill().Background(ui.RGBA(0, 0, 0, 0.001)).Cursor(ui.CursorCrosshair)
				px, py, over := hit.PointerPosition()
				if hit.Clicked() && over {
					a.onScreenTap(px, py, dw, dh)
				}
				if a.overlay || a.realSel != "" {
					for _, el := range a.elems {
						if !a.overlay && el.Key != a.realSel {
							continue
						}
						if !el.Bounds.Valid() || a.shotW == 0 || a.shotH == 0 {
							continue
						}
						area := float64(el.Bounds.Area()) / float64(a.shotW*a.shotH)
						if area > 0.92 {
							continue
						}
						x := float32(el.Bounds.X1) / float32(a.shotW) * dw
						y := float32(el.Bounds.Y1) / float32(a.shotH) * dh
						w := float32(el.Bounds.W()) / float32(a.shotW) * dw
						h := float32(el.Bounds.H()) / float32(a.shotH) * dh
						if w < 2 || h < 2 {
							continue
						}
						box := ui.Box(c.Key("vis-" + el.Key)).Absolute().Left(x).Top(y).Width(w).Height(h).IgnoreInput(true)
						if el.Key == a.realSel {
							box.Border(2, t.Accent).Background(t.Accent.Alpha(0.12)).Radius(2)
						} else {
							box.Border(0.8, t.Accent.Alpha(0.45)).Radius(1)
						}
					}
				}
				if a.ocrOn {
					for i, line := range a.ocrLines {
						if i >= 80 || line.X2 <= line.X1 || line.Y2 <= line.Y1 {
							continue
						}
						x := float32(line.X1) / float32(a.shotW) * dw
						y := float32(line.Y1) / float32(a.shotH) * dh
						w := float32(line.X2-line.X1) / float32(a.shotW) * dw
						h := float32(line.Y2-line.Y1) / float32(a.shotH) * dh
						if w < 2 || h < 2 {
							continue
						}
						ui.Box(c.Key(fmt.Sprintf("ocr-%d", i))).Absolute().Left(x).Top(y).Width(w).Height(h).IgnoreInput(true).Border(0.8, t.Warning.Alpha(0.65)).Radius(1)
					}
				}
				if sel := a.selectedReal(); sel != nil {
					x := float32(sel.Bounds.X1) / float32(a.shotW) * dw
					y := float32(sel.Bounds.Y1) / float32(a.shotH) * dh
					ly := y - 15
					if ly < 0 {
						ly = y + 2
					}
					ui.Text(c, truncate(sel.Label(), 24)).FontSize(8).TextColor(t.AccentText).Padding(2, 4).Radius(3).Background(t.Accent).Absolute().Left(x).Top(ly).IgnoreInput(true)
				}
			})
		})
	})
}

func (a *app) selectedReal() *UIElement {
	for i := range a.elems {
		if a.elems[i].Key == a.realSel {
			return &a.elems[i]
		}
	}
	return nil
}

func ocrLineAt(lines []OCRLine, x, y int) *OCRLine {
	var best *OCRLine
	area := 1 << 30
	for i := range lines {
		line := &lines[i]
		if x < line.X1 || x > line.X2 || y < line.Y1 || y > line.Y2 {
			continue
		}
		a := (line.X2 - line.X1) * (line.Y2 - line.Y1)
		if a > 0 && a < area {
			best = line
			area = a
		}
	}
	return best
}

func (a *app) statusBar(c *ui.Context, hardware ui.Color) {
	t := c.Theme()
	ui.Row(c).FillWidth().Height(24).PaddingX(13).AlignItems(ui.Center).Children(func() {
		ui.Row(c).Width(64).Children(func() {
			ui.Text(c, "9:41").FontSize(9.5).Bold()
		})

		mid := ui.Row(c).Grow(1).Center()
		if !a.isIPhone() {
			mid.Children(func() { ui.Box(c).Size(5, 5).Radius(3).Background(hardware) })
		}

		ui.Row(c).Width(64).Justify(ui.End).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "5G").FontSize(8).Bold().TextColor(t.TextMuted)
			ui.Text(c, "  ▮▮▮").FontSize(7).TextColor(t.Text)
		})
	})
}

func (a *app) renderMock(c *ui.Context, n *mockNode) ui.Element {
	t := c.Theme()
	var e ui.Element

	switch n.Kind {
	case "screen":
		col := ui.Column(c.Key("screen-" + n.ID)).FillWidth().Grow(1).Padding(16).Gap(12).Background(t.Background)
		if n.Center {
			col.Justify(ui.Center)
		}
		kids := n.Kids
		col.Children(func() {
			for _, k := range kids {
				a.renderMock(c, k)
			}
		})
		e = col
	case "scroll":
		sc := ui.Scroll(c.Key(n.ID)).Grow(1).FillWidth()
		kids := n.Kids
		sc.Children(func() {
			for _, k := range kids {
				a.renderMock(c, k)
			}
		})
		e = sc
	case "column":
		col := ui.Column(c.Key(n.ID)).FillWidth().Gap(8)
		kids := n.Kids
		col.Children(func() {
			for _, k := range kids {
				a.renderMock(c, k)
			}
		})
		e = col
	case "row":
		row := ui.Row(c.Key(n.ID)).FillWidth().Gap(8).AlignItems(ui.Center)
		kids := n.Kids
		row.Children(func() {
			for _, k := range kids {
				a.renderMock(c, k)
			}
		})
		e = row
	case "logo":
		logo := ui.Box(c.Key(n.ID)).Size(48, 48).Radius(14).Background(t.Accent).Center()
		logo.Children(func() { ui.Text(c, n.Text).FontSize(22).Bold().TextColor(t.AccentText) })
		e = logo
	case "avatar":
		avatar := ui.Box(c.Key(n.ID)).Size(28, 28).Radius(14).Background(t.Accent).Center()
		avatar.Children(func() { ui.Text(c, n.Text).FontSize(11).Bold().TextColor(t.AccentText) })
		e = avatar
	case "title":
		e = ui.Text(c.Key(n.ID), n.Text).FontSize(23).Bold()
	case "subtitle":
		e = ui.Text(c.Key(n.ID), n.Text).FontSize(11.5).TextColor(t.TextMuted)
	case "muted":
		e = ui.Text(c.Key(n.ID), n.Text).FontSize(9.5).TextColor(t.TextMuted)
	case "text":
		e = ui.Text(c.Key(n.ID), n.Text).FontSize(12.5).LineHeight(1.5)
	case "field":
		p := a.dev.fieldPtr(n.ID)
		inp := ui.TextInput(c.Key(n.ID), p).Label(n.Text).Placeholder(n.Placeholder).FillWidth()
		if n.ID == "password" {
			inp.Password()
		}
		inp.OnSubmit(func() { a.onFieldSubmit(n) })
		e = inp
	case "search":
		sf := ui.SearchField(c.Key(n.ID), &a.dev.search).Placeholder(n.Placeholder).FillWidth()
		sf.OnSubmit(func() { a.onFieldSubmit(n) })
		e = sf
	case "primary":
		btn := ui.PrimaryButton(c.Key(n.ID), n.Text).FillWidth()
		btn.OnClick(func() { a.tapNode(n) })
		e = btn
	case "button":
		btn := ui.Button(c.Key(n.ID), n.Text).FillWidth()
		btn.OnClick(func() { a.tapNode(n) })
		e = btn
	case "danger":
		btn := ui.Button(c.Key(n.ID), n.Text).FillWidth().TextColor(t.Danger)
		btn.OnClick(func() { a.tapNode(n) })
		e = btn
	case "link":
		link := ui.ButtonBase(c.Key(n.ID)).Padding(0).Radius(4)
		link.OnClick(func() { a.tapNode(n) })
		link.Children(func() { ui.Text(c, n.Text).FontSize(11).TextColor(t.Accent) })
		e = link
	case "back":
		back := ui.ButtonBase(c.Key(n.ID)).Padding(0).Radius(4)
		back.OnClick(func() { a.tapNode(n) })
		back.Children(func() { ui.Text(c, n.Text).FontSize(11).TextColor(t.Accent) })
		e = back
	case "banner":
		row := ui.Row(c.Key(n.ID)).FillWidth().Padding(8, 9).Radius(7).Background(t.Danger.Alpha(0.12)).AlignItems(ui.Center)
		row.Children(func() { ui.Text(c, n.Text).FontSize(10).TextColor(t.Danger) })
		e = row
	case "note":
		card := ui.Column(c.Key(n.ID)).FillWidth().Padding(10).Gap(3).Radius(9).Background(t.Surface).Border(1, t.Border)
		if card.Hovered() {
			card.Background(t.SurfaceHover)
		}
		card.OnClick(func() { a.tapNode(n) })
		card.Children(func() {
			ui.Text(c, n.Text).FontSize(12.5).Bold()
			ui.Text(c, n.Sub).FontSize(10).TextColor(t.TextMuted)
		})
		e = card
	case "fab":
		fab := ui.ButtonBase(c.Key(n.ID)).Size(42, 42).Radius(21).Background(t.Accent).Center()
		fab.Label(n.Text)
		fab.OnClick(func() { a.tapNode(n) })
		fab.Children(func() { ui.Text(c, "+").FontSize(20).Bold().TextColor(t.AccentText) })
		e = fab
	case "tabs":
		row := ui.Row(c.Key(n.ID)).FillWidth().Gap(2).AlignItems(ui.Center)
		kids := n.Kids
		row.Children(func() {
			for _, k := range kids {
				a.renderMock(c, k)
			}
		})
		e = row
	case "tab":
		tab := ui.ButtonBase(c.Key(n.ID)).Grow(1).Padding(4, 2).Radius(6).Center()
		tab.OnClick(func() { a.tapNode(n) })
		tab.Children(func() {
			bar := ui.Box(c).Size(14, 2).Radius(1).Background(ui.Transparent)
			if n.Active {
				bar.Background(t.Accent)
			}
			color := t.TextMuted
			if n.Active {
				color = t.Accent
			}
			ui.Text(c, n.Text).FontSize(9).Bold().TextColor(color)
		})
		e = tab
	case "spring":
		e = ui.Box(c.Key(n.ID)).Grow(1)
	case "spacer":
		h := n.Size
		if h == 0 {
			h = 7
		}
		e = ui.Box(c.Key(n.ID)).Height(h)
	case "divider":
		e = ui.Divider(c)
	default:
		e = ui.Text(c.Key(n.ID), n.Text).FontSize(11)
	}

	if n.ID != "" && a.selected == n.ID {
		e = e.Border(1.5, t.Text).Radius(6)
	}
	return e
}

func (a *app) rightPanel(c *ui.Context, root *mockNode) {
	t := c.Theme()
	ui.Column(c).Width(372).FillHeight().Background(t.Surface).Border(1, t.Border).Padding(12).Gap(8).Children(func() {
		ui.Tabs(c, &a.rightTab, locales.TabFlow(), "YAML", locales.TabElements()).FillWidth()
		switch a.rightTab {
		case 0:
			a.flowTab(c)
		case 1:
			a.yamlTab(c)
		case 2:
			a.elementsTab(c, root)
		}
	})
}

func (a *app) flowTab(c *ui.Context) {
	t := c.Theme()
	f := a.activeFlow()
	if f == nil {
		ui.Text(c, locales.FlowNoSelection()).FontSize(11).TextColor(t.TextMuted)
		return
	}

	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.EditableText(c, &f.Name).FontSize(13).Bold().Grow(1)
		ui.Textf(c, "%d %s", len(f.Steps), locales.StepsSuffix()).FontSize(9).Bold().TextColor(t.TextMuted).Padding(2, 6).Radius(4).Background(t.SurfacePressed)
	})

	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		add := ui.ButtonBase(c).Padding(3, 7).Radius(5).Background(t.SurfacePressed)
		if add.Hovered() {
			add.Background(t.SurfaceHover)
		}
		add.OnClick(func() {
			a.addStep(Step{Kind: stepLaunch})
			a.changed()
		})
		add.Children(func() { ui.Text(c, "+ launchApp").FontSize(9).TextColor(t.TextMuted) })

		clear := ui.ButtonBase(c).Padding(3, 7).Radius(5)
		if clear.Hovered() {
			clear.Background(t.SurfaceHover)
		}
		clear.OnClick(func() {
			f.Steps = nil
			a.stepSel = -1
			a.changed()
		})
		clear.Children(func() { ui.Text(c, locales.Clear()).FontSize(9).TextColor(t.TextMuted) })

		ui.Text(c, "").Grow(1)
		if a.running {
			ui.Textf(c, "step %d/%d", a.runStep+1, a.runTotal).FontSize(9).TextColor(t.Accent)
		}
	})

	if len(f.Steps) == 0 {
		ui.Column(c).Grow(1).Center().Children(func() {
			box := ui.Column(c).Padding(18).Gap(6).Radius(12).Border(1, t.Border).BorderStyle(ui.BorderDashed).AlignItems(ui.Center)
			box.Children(func() {
				ui.Text(c, locales.NoSteps()).FontSize(12).Bold()
				ui.Text(c, locales.NoStepsHint()).FontSize(9.5).TextColor(t.TextMuted)
			})
		})
		return
	}

	ui.Scroll(c).Grow(1).Children(func() {
		for i := range f.Steps {
			a.stepRow(c, i, f.Steps[i])
		}
	})
}

func (a *app) stepRow(c *ui.Context, i int, st Step) {
	t := c.Theme()
	row := ui.Row(c.Key(fmt.Sprintf("step-%d", i))).FillWidth().Padding(6, 7).Radius(7).Gap(7).AlignItems(ui.Center)
	switch {
	case a.runningStep(i):
		row.Background(t.Accent.Alpha(0.14)).Border(1, t.Accent)
	case a.stepSel == i:
		row.Background(t.SurfacePressed)
	case row.Hovered():
		row.Background(t.SurfaceHover)
	}
	row.OnClick(func() {
		a.stepSel = i
		a.changed()
	})
	row.Children(func() {
		ui.Textf(c, "%02d", i+1).Font("monospace").FontSize(9).TextColor(t.TextMuted).Width(18)
		ui.Text(c, kindLabel(st.Kind)).FontSize(8).Bold().TextColor(kindColor(t, st.Kind)).Width(48)
		ui.Text(c, truncate(st.Display(), 30)).FontSize(10.5).Grow(1)
		del := ui.ButtonBase(c).Size(18, 18).Radius(4).Center()
		if del.Hovered() {
			del.Background(t.SurfaceHover)
		}
		del.OnClick(func() {
			a.removeStep(i)
			a.changed()
		})
		del.Children(func() { ui.Text(c, "×").FontSize(12).TextColor(t.TextMuted) })
	})
}

func (a *app) runningStep(i int) bool {
	return a.running && a.runStep == i
}

func (a *app) yamlTab(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Height(26).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "flow.yaml").Font("monospace").FontSize(10.5).Bold()
		ui.Text(c, "").Grow(1)
		importBtn := ui.ButtonBase(c).Padding(3, 7).Radius(5)
		if importBtn.Hovered() {
			importBtn.Background(t.SurfaceHover)
		}
		importBtn.OnClick(func() { a.importFlowDialog(c) })
		importBtn.Children(func() { ui.Text(c, locales.Import()).FontSize(9).TextColor(t.TextMuted) })

		saveBtn := ui.ButtonBase(c).Padding(3, 7).Radius(5)
		if saveBtn.Hovered() {
			saveBtn.Background(t.SurfaceHover)
		}
		saveBtn.OnClick(func() { a.saveFlowDialog(c) })
		saveBtn.Children(func() { ui.Text(c, locales.Save()).FontSize(9).TextColor(t.TextMuted) })

		copyBtn := ui.ButtonBase(c).Padding(3, 8).Radius(5).Background(t.SurfacePressed)
		if copyBtn.Hovered() {
			copyBtn.Background(t.SurfaceHover)
		}
		copyBtn.OnClick(func() {
			c.WriteClipboard(a.flowYAML())
			c.Toast(locales.CopyDone())
		})
		copyBtn.Children(func() { ui.Text(c, locales.Copy()).FontSize(9).TextColor(t.Text) })
	})
	ui.Divider(c)

	lines := strings.Split(a.flowYAML(), "\n")
	ui.ScrollBoth(c).Grow(1).Children(func() {
		for i, line := range lines {
			if line == "" {
				line = " "
			}
			ui.Row(c.Key(i)).Gap(8).Children(func() {
				ui.Textf(c, "%02d", i+1).Font("monospace").FontSize(9).TextColor(t.TextMuted).Width(18)
				ui.Text(c, line).Font("monospace").FontSize(10.5)
			})
		}
	})
}

func (a *app) importFlowDialog(c *ui.Context) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: a.win,
		Title:  locales.ImportTitle(),
		Filters: []mygo.FileFilter{
			{Name: "YAML flow", Extensions: []string{"yaml", "yml"}},
			{Name: "All files", Extensions: []string{"*"}},
		},
	})
	if err != nil || len(paths) == 0 {
		return
	}
	f, err := parseFlowFile(paths[0])
	if err != nil {
		c.Toast("YAML: " + err.Error())
		return
	}
	if f.Name == "" || f.Name == "Imported flow" {
		f.Name = strings.TrimSuffix(filepath.Base(paths[0]), filepath.Ext(paths[0]))
	}
	a.flows = append(a.flows, f)
	a.active = len(a.flows) - 1
	a.stepSel = -1
	a.changed()
	c.Toast(locales.ImportDone())
}

func (a *app) saveFlowDialog(c *ui.Context) {
	f := a.activeFlow()
	if f == nil {
		return
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      a.win,
		Title:       locales.SaveTitle(),
		DefaultPath: sanitizeFile(f.Name) + ".yaml",
		Filters:     []mygo.FileFilter{{Name: "YAML flow", Extensions: []string{"yaml", "yml"}}},
	})
	if err != nil || path == "" {
		return
	}
	if err := os.WriteFile(path, []byte(a.flowYAML()), 0o644); err != nil {
		c.Toast(locales.SaveFailed() + ": " + err.Error())
		return
	}
	c.Toast(locales.Saved() + " " + filepath.Base(path))
}

func (a *app) elementsTab(c *ui.Context, root *mockNode) {
	t := c.Theme()
	ui.SearchField(c, &a.elemQuery).Placeholder(locales.FilterElements()).FillWidth()

	if a.isADB() {
		a.elementsTabReal(c)
		return
	}

	var flat []flatNode
	collectNodes(root, 0, strings.ToLower(strings.TrimSpace(a.elemQuery)), &flat)

	ui.Scroll(c).Grow(1).Children(func() {
		for _, it := range flat {
			a.elementRow(c, it)
		}
	})

	sel := findNode(root, a.selected)
	if sel == nil {
		ui.Text(c, locales.SelectElement()).FontSize(9.5).TextColor(t.TextMuted).Padding(3, 0)
		return
	}
	a.selectedCard(c, sel)
}

func (a *app) elementsTabReal(c *ui.Context) {
	t := c.Theme()
	q := strings.ToLower(strings.TrimSpace(a.elemQuery))
	var list []UIElement
	for _, el := range a.elems {
		if q != "" && !strings.Contains(strings.ToLower(el.Text+" "+el.Desc+" "+el.ID+" "+el.Class), q) {
			continue
		}
		list = append(list, el)
	}

	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Textf(c, "%d %s", len(list), locales.NodesSuffix()).FontSize(8.5).TextColor(t.TextMuted)
		ui.Text(c, "").Grow(1)
		if a.hierErr != "" {
			ui.Text(c, locales.HierarchyError()).FontSize(8.5).TextColor(t.Danger)
		}
	})
	if len(list) == 0 {
		ui.Column(c).Grow(1).Center().Children(func() {
			ui.Text(c, locales.NoHierarchy()).FontSize(11).Bold()
			ui.Text(c, locales.ConnectDeviceHint()).FontSize(9).TextColor(t.TextMuted)
		})
	} else {
		ui.Scroll(c).Grow(1).Children(func() {
			for _, el := range list {
				a.realElementRow(c, el)
			}
		})
	}

	sel := a.selectedReal()
	if sel == nil {
		ui.Text(c, locales.SelectNodeHint()).FontSize(9).TextColor(t.TextMuted).Padding(3, 0)
		return
	}
	a.realSelectedCard(c, *sel)
}

func (a *app) realElementRow(c *ui.Context, el UIElement) {
	t := c.Theme()
	selected := a.realSel == el.Key
	row := ui.ButtonBase(c.Key("real-el-"+el.Key)).FillWidth().Padding(3, 4).Radius(5).Gap(5).AlignItems(ui.Center).PaddingStart(5 + float32(el.Depth)*9)
	if selected {
		row.Background(t.Accent.Alpha(0.14))
	} else if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	row.OnClick(func() {
		a.realSel = el.Key
		a.changed()
	})
	row.Children(func() {
		ui.Text(c, "·").FontSize(8).TextColor(t.TextMuted).Width(8)
		ui.Text(c, shortClass(el.Class)).Font("monospace").FontSize(8).TextColor(t.TextMuted).Width(58)
		ui.Text(c, truncate(el.Label(), 28)).FontSize(10).Grow(1)
		if el.Clickable {
			ui.Text(c, "tap").FontSize(7).TextColor(t.Accent)
		}
	})
}

func (a *app) realSelectedCard(c *ui.Context, sel UIElement) {
	t := c.Theme()
	ui.Column(c).FillWidth().Padding(9).Gap(4).Radius(8).Background(t.SurfacePressed).Children(func() {
		ui.Row(c).Gap(6).Children(func() {
			ui.Text(c, locales.VisionNode()).FontSize(8).Bold().LetterSpacing(0.8).TextColor(t.TextMuted)
			ui.Text(c, "").Grow(1)
			ui.Text(c, shortClass(sel.Class)).Font("monospace").FontSize(8.5).TextColor(t.Accent)
		})
		if sel.Text != "" {
			a.kv(c, "text", truncate(sel.Text, 46))
		}
		if sel.Desc != "" {
			a.kv(c, "desc", truncate(sel.Desc, 46))
		}
		if sel.ID != "" {
			a.kv(c, "id", truncate(sel.ID, 46))
		}
		a.kv(c, "bounds", fmt.Sprintf("%d,%d → %d,%d", sel.Bounds.X1, sel.Bounds.Y1, sel.Bounds.X2, sel.Bounds.Y2))
		a.kv(c, "hint", truncate(selectorHint(sel, a.elems, a.shotW, a.shotH), 46))

		ui.Row(c).Gap(6).Children(func() {
			tap := ui.PrimaryButton(c, locales.TapElement())
			tap.OnClick(func() {
				a.tapRealElement(sel)
				if a.recording {
					c.Toast(locales.TapRecorded())
				} else {
					c.Toast(locales.TappedDevice())
				}
			})
			assert := ui.Button(c, locales.AssertVisible())
			assert.OnClick(func() {
				st := stepForElement(stepAssert, sel, a.elems, a.shotW, a.shotH)
				a.addStep(st)
				a.changed()
				c.Toast(locales.AssertRecorded())
			})
		})
	})
}

func selectorHint(el UIElement, all []UIElement, w, h int) string {
	v, byID, point := selectorForElement(el, all, w, h)
	if point != "" {
		return "point " + point
	}
	if byID {
		return "id " + v
	}
	return "text " + v
}

func shortClass(s string) string {
	if i := strings.LastIndex(s, "."); i >= 0 {
		s = s[i+1:]
	}
	return truncate(s, 12)
}

func (a *app) elementRow(c *ui.Context, it flatNode) {
	t := c.Theme()
	selected := a.selected == it.n.ID
	row := ui.ButtonBase(c.Key("el-"+it.n.ID)).FillWidth().Padding(3, 5).Radius(5).Gap(5).AlignItems(ui.Center).PaddingStart(5 + float32(it.depth)*11)
	if selected {
		row.Background(t.Accent.Alpha(0.14))
	} else if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	row.OnClick(func() {
		a.selected = it.n.ID
		a.changed()
	})
	row.Children(func() {
		branch := "·"
		if len(it.n.Kids) > 0 {
			branch = "▾"
		}
		ui.Text(c, branch).FontSize(8).TextColor(t.TextMuted).Width(9)
		ui.Text(c, it.n.Kind).Font("monospace").FontSize(8).TextColor(t.TextMuted).Width(62)
		label := it.n.Text
		if label == "" {
			label = it.n.ID
		}
		ui.Text(c, truncate(label, 26)).FontSize(10.5).Grow(1)
	})
}

func (a *app) selectedCard(c *ui.Context, sel *mockNode) {
	t := c.Theme()
	ui.Column(c).FillWidth().Padding(9).Gap(5).Radius(8).Background(t.SurfacePressed).Children(func() {
		ui.Row(c).Gap(6).Children(func() {
			ui.Text(c, locales.Selected()).FontSize(8).Bold().LetterSpacing(0.8).TextColor(t.TextMuted)
			ui.Text(c, "").Grow(1)
			ui.Text(c, sel.Kind).Font("monospace").FontSize(8.5).TextColor(t.Accent)
		})
		a.kv(c, "id", sel.ID)
		if sel.Text != "" {
			a.kv(c, "text", sel.Text)
		}
		ui.Row(c).Gap(6).Children(func() {
			tap := ui.PrimaryButton(c, locales.TapElement())
			tap.OnClick(func() {
				a.tapNode(sel)
				if a.recording {
					c.Toast(locales.TapRecorded())
				} else {
					c.Toast(locales.TappedElement())
				}
			})
			assert := ui.Button(c, locales.AssertVisible())
			assert.OnClick(func() {
				v, byID := a.selectorFor(sel)
				a.addStep(Step{Kind: stepAssert, Value: v, ByID: byID})
				a.changed()
				c.Toast(locales.AssertRecorded())
			})
		})
	})
}

func (a *app) kv(c *ui.Context, k, v string) {
	t := c.Theme()
	ui.Row(c).Gap(6).Children(func() {
		ui.Text(c, k).FontSize(8.5).TextColor(t.TextMuted).Width(40)
		ui.Text(c, v).Font("monospace").FontSize(9.5).Grow(1)
	})
}

func (a *app) console(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Height(152).FillWidth().Background(t.Surface).Border(1, t.Border).Padding(10).Gap(6).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, locales.Console()).FontSize(11.5).Bold()

			status, color := locales.StatusIdle(), t.TextMuted
			switch {
			case a.running:
				status, color = locales.StatusRunning(), t.Accent
			case a.result == "PASS":
				status, color = locales.StatusPass(), t.Success
			case a.result == "FAIL":
				status, color = locales.StatusFail(), t.Danger
			}
			ui.Text(c, strings.ToUpper(status)).FontSize(8.5).Bold().TextColor(color).Padding(2, 6).Radius(4).Background(color.Alpha(0.12))

			if a.runTotal > 0 {
				ui.Textf(c, "%d/%d %s · %d ms", a.runPassed+a.runFailed, a.runTotal, locales.StepsSuffix(), a.runDur.Milliseconds()).FontSize(9).TextColor(t.TextMuted)
			}

			ui.Text(c, "").Grow(1)

			clear := ui.ButtonBase(c).Padding(2, 7).Radius(4)
			if clear.Hovered() {
				clear.Background(t.SurfaceHover)
			}
			clear.OnClick(func() {
				a.logs = nil
				a.result = ""
				a.runTotal = 0
				a.runPassed = 0
				a.runFailed = 0
				a.changed()
			})
			clear.Children(func() { ui.Text(c, locales.Clear()).FontSize(9).TextColor(t.TextMuted) })
		})

		if len(a.logs) == 0 {
			ui.Column(c).Grow(1).Center().Children(func() {
				ui.Text(c, locales.ConsoleEmpty()).FontSize(10).TextColor(t.TextMuted)
			})
			return
		}
		ui.List(c, &a.logState, len(a.logs), func(i int) {
			le := a.logs[i]
			color, mark := t.Success, "✓"
			if !le.ok {
				color, mark = t.Danger, "✗"
			}
			ui.Row(c.Key(i)).FillWidth().Gap(8).AlignItems(ui.Center).Padding(1, 0).Children(func() {
				ui.Text(c, le.at.Format("15:04:05")).Font("monospace").FontSize(9).TextColor(t.TextMuted).Width(54)
				ui.Text(c, mark).FontSize(9).Bold().TextColor(color).Width(9)
				ui.Text(c, le.msg).Font("monospace").FontSize(9.5).TextColor(t.Text).Grow(1)
			})
		}).Grow(1)
	})
}

// --- adb bridge ---

func (a *app) selectMock(name string) {
	a.mode = "mock"
	a.deviceName = name
	a.realSel = ""
	a.changed()
}

func (a *app) selectADB(d adbDevice) {
	a.mode = "adb"
	a.adbSerial = d.Serial
	a.adbModel = d.Name()
	a.realSel = ""
	a.elems = nil
	a.shotBmp = nil
	a.shotW = 0
	a.shotH = 0
	a.shotAt = time.Time{}
	a.shotErr = ""
	a.hierErr = ""
	if !d.Ready() {
		a.shotErr = "device is " + d.State + " — authorize USB debugging"
		a.changed()
		return
	}
	a.refreshADB()
}

func (a *app) refreshDevices() {
	if a.adbPath == "" || a.win == nil {
		return
	}
	a.adbLoading = true
	a.adbErr = ""
	path := a.adbPath
	a.changed()
	go func() {
		list, err := (&adbClient{Path: path}).Devices()
		a.win.Update(func() {
			a.adbLoading = false
			if err != nil {
				a.adbErr = err.Error()
			} else {
				a.adbDevices = list
				a.adbErr = ""
				if a.adbSerial != "" {
					found := false
					for _, d := range list {
						if d.Serial == a.adbSerial {
							found = true
							a.adbModel = d.Name()
						}
					}
					if !found {
						a.adbErr = "device " + a.adbSerial + " disconnected"
					}
				}
			}
			a.changed()
		})
	}()
}

func (a *app) installADB() {
	if a.adbInstallBusy {
		return
	}
	a.adbInstallBusy = true
	a.adbInstallMsg = "Downloading platform-tools…"
	a.changed()
	go func() {
		path, err := installPlatformTools(platformToolsDir())
		a.win.Update(func() {
			a.adbInstallBusy = false
			if err != nil {
				a.adbInstallMsg = "Install failed: " + err.Error()
			} else {
				a.adbPath = path
				a.adbInstallMsg = "ADB installed"
				a.adbErr = ""
				if a.api != nil {
					_ = a.api.Close()
				}
				a.api = startAPIAuto(a.adbPath)
			}
			a.changed()
		})
		if err == nil {
			a.refreshDevices()
		}
	}()
}

func (a *app) toggleOCR() {
	if !a.isADB() {
		return
	}
	a.ocrOn = !a.ocrOn
	if !a.ocrOn {
		a.ocrLines = nil
		a.ocrErr = ""
		a.changed()
		return
	}
	a.scanOCR()
}

func (a *app) scanOCR() {
	if !a.isADB() || a.ocrLoading || a.win == nil {
		return
	}
	client := a.adbClient()
	serial := a.adbSerial
	a.ocrLoading = true
	a.ocrErr = ""
	a.changed()
	go func() {
		raw, _, err := client.Screenshot()
		var res OCRResult
		if err == nil {
			res, err = runOCR(raw)
		}
		a.win.Update(func() {
			if a.adbSerial != serial {
				return
			}
			a.ocrLoading = false
			if err != nil {
				a.ocrErr = err.Error()
				a.ocrLines = nil
			} else {
				a.ocrLines = res.Lines
				a.ocrW = res.Width
				a.ocrH = res.Height
				a.ocrAt = time.Now()
				a.ocrErr = ""
			}
			a.changed()
		})
	}()
}

func (a *app) refreshADB() {
	if !a.isADB() || a.shotLoading || a.adbPath == "" || a.win == nil {
		return
	}
	client := a.adbClient()
	serial := a.adbSerial
	a.shotLoading = true
	a.shotErr = ""
	a.changed()
	go func() {
		raw, img, shotErr := client.Screenshot()
		var hier Hierarchy
		var hierErr error
		if shotErr == nil {
			hier, hierErr = client.Hierarchy()
		}
		a.win.Update(func() {
			if a.adbSerial != serial {
				return
			}
			a.shotLoading = false
			if shotErr != nil {
				a.shotErr = shotErr.Error()
				a.changed()
				return
			}
			a.shotW = img.Bounds().Dx()
			a.shotH = img.Bounds().Dy()
			if a.shotBmp == nil {
				bmp, err := ui.DecodeBitmapScaled(raw, 1100)
				if err != nil {
					a.shotErr = "decode screenshot: " + err.Error()
					a.changed()
					return
				}
				a.shotBmp = bmp
			} else {
				a.shotBmp.Update(img)
			}
			a.shotAt = time.Now()
			a.shotErr = ""
			if hierErr != nil {
				a.hierErr = hierErr.Error()
			} else {
				a.hierErr = ""
				a.elems = hier.Elements
				if a.realSel != "" && a.selectedReal() == nil {
					a.realSel = ""
				}
			}
			a.changed()
		})
	}()
}

func (a *app) startLiveLoop() {
	go func() {
		t := time.NewTicker(1800 * time.Millisecond)
		defer t.Stop()
		for range t.C {
			if a.win == nil {
				continue
			}
			a.win.Update(func() {
				if a.isADB() && a.live && !a.shotLoading {
					a.refreshADB()
				}
			})
		}
	}()
}

func (a *app) onScreenTap(localX, localY, dw, dh float32) {
	if a.running || a.shotW == 0 || a.shotH == 0 || dw <= 0 || dh <= 0 {
		return
	}
	ix := int(float64(localX) / float64(dw) * float64(a.shotW))
	iy := int(float64(localY) / float64(dh) * float64(a.shotH))
	if ix < 0 {
		ix = 0
	}
	if iy < 0 {
		iy = 0
	}
	if ix >= a.shotW {
		ix = a.shotW - 1
	}
	if iy >= a.shotH {
		iy = a.shotH - 1
	}

	var best *UIElement
	bestArea := a.shotW * a.shotH
	for i := range a.elems {
		el := &a.elems[i]
		if !el.Bounds.Contains(ix, iy) {
			continue
		}
		if !el.Clickable && el.Text == "" && el.Desc == "" && el.ID == "" {
			continue
		}
		if el.Bounds.Area() < bestArea {
			best = el
			bestArea = el.Bounds.Area()
		}
	}
	if best != nil {
		a.realSel = best.Key
		a.tapRealElement(*best)
		return
	}

	if a.ocrOn {
		if line := ocrLineAt(a.ocrLines, ix, iy); line != nil {
			cx := (line.X1 + line.X2) / 2
			cy := (line.Y1 + line.Y2) / 2
			point := fmt.Sprintf("%.1f%%,%.1f%%", float64(cx)/float64(a.shotW)*100, float64(cy)/float64(a.shotH)*100)
			if a.recording {
				a.addStep(Step{Kind: stepTap, Point: point})
			}
			a.tapDevice(cx, cy)
			return
		}
	}

	a.realSel = ""
	if a.recording {
		point := fmt.Sprintf("%.1f%%,%.1f%%", float64(ix)/float64(a.shotW)*100, float64(iy)/float64(a.shotH)*100)
		a.addStep(Step{Kind: stepTap, Point: point})
	}
	a.tapDevice(ix, iy)
	a.changed()
}

func (a *app) tapRealElement(el UIElement) {
	if a.running {
		return
	}
	a.realSel = el.Key
	if a.recording {
		a.addStep(stepForElement(stepTap, el, a.elems, a.shotW, a.shotH))
	}
	x, y := el.Bounds.Center()
	a.tapDevice(x, y)
	a.changed()
}

func (a *app) tapDevice(x, y int) {
	if !a.isADB() || a.win == nil {
		return
	}
	client := a.adbClient()
	serial := a.adbSerial
	go func() {
		err := client.Tap(x, y)
		time.Sleep(220 * time.Millisecond)
		a.win.Update(func() {
			if a.adbSerial != serial {
				return
			}
			if err != nil {
				a.logs = append(a.logs, logEntry{at: time.Now(), ok: false, msg: "tap · " + err.Error()})
			}
			a.refreshADB()
			a.changed()
		})
	}()
}

func (a *app) launchReal() {
	pkg := strings.TrimSpace(a.targetPkg)
	if pkg == "" || !a.isADB() {
		return
	}
	client := a.adbClient()
	serial := a.adbSerial
	go func() {
		err := client.Launch(pkg)
		time.Sleep(900 * time.Millisecond)
		a.win.Update(func() {
			if a.adbSerial != serial {
				return
			}
			if err != nil {
				a.logs = append(a.logs, logEntry{at: time.Now(), ok: false, msg: "launchApp · " + err.Error()})
			} else {
				a.logs = append(a.logs, logEntry{at: time.Now(), ok: true, msg: "launchApp · " + pkg})
			}
			a.refreshADB()
			a.changed()
		})
	}()
}

// --- recording and flow editing ---

func (a *app) selectorFor(n *mockNode) (string, bool) {
	if n.Text == "" {
		return n.ID, true
	}
	count := 0
	var walk func(x *mockNode)
	walk = func(x *mockNode) {
		if x.Text == n.Text {
			count++
		}
		for _, k := range x.Kids {
			walk(k)
		}
	}
	walk(a.dev.tree())
	if count == 1 {
		return n.Text, false
	}
	return n.ID, true
}

func (a *app) tapNode(n *mockNode) {
	if a.running {
		return
	}
	v, byID := a.selectorFor(n)
	a.dev.tap(n.ID)
	a.selected = n.ID
	if a.recording {
		a.addStep(Step{Kind: stepTap, Value: v, ByID: byID})
	}
	a.changed()
}

func (a *app) onFieldSubmit(n *mockNode) {
	if !a.recording || a.running {
		return
	}
	p := a.dev.fieldPtr(n.ID)
	if p == nil || strings.TrimSpace(*p) == "" {
		return
	}
	f := a.activeFlow()
	if f == nil {
		return
	}
	last := Step{}
	if len(f.Steps) > 0 {
		last = f.Steps[len(f.Steps)-1]
	}
	if last.Kind != stepTap || last.Value != n.Text {
		v, byID := a.selectorFor(n)
		f.Steps = append(f.Steps, Step{Kind: stepTap, Value: v, ByID: byID})
	}
	f.Steps = append(f.Steps, Step{Kind: stepInput, Value: *p})
	a.stepSel = len(f.Steps) - 1
	a.changed()
}

func (a *app) addStep(s Step) {
	f := a.activeFlow()
	if f == nil {
		return
	}
	f.Steps = append(f.Steps, s)
	a.stepSel = len(f.Steps) - 1
}

func (a *app) removeStep(i int) {
	f := a.activeFlow()
	if f == nil || i < 0 || i >= len(f.Steps) {
		return
	}
	f.Steps = append(f.Steps[:i], f.Steps[i+1:]...)
	a.stepSel = -1
}

// --- flow runner ---

func (a *app) startRun() {
	f := a.activeFlow()
	if f == nil || len(f.Steps) == 0 || a.running || a.win == nil {
		return
	}
	steps := append([]Step(nil), f.Steps...)
	a.running = true
	a.result = ""
	a.logs = nil
	a.runStep = -1
	a.runTotal = len(steps)
	a.runPassed = 0
	a.runFailed = 0
	a.runStart = time.Now()
	a.runDur = 0
	a.lastDir = ""
	a.win.Invalidate()
	started := a.runStart
	if a.isADB() {
		client := a.adbClient()
		app := a.targetAppID()
		serial := a.adbSerial
		dir := reportDir("artifacts", f.Name)
		go a.runWorkerADB(steps, client, app, serial, dir, f.Name, started)
		return
	}
	go a.runWorker(steps, started)
}

func (a *app) runWorker(steps []Step, started time.Time) {
	time.Sleep(180 * time.Millisecond)
	failed := false

	for i, st := range steps {
		a.win.Update(func() { a.runStep = i })
		time.Sleep(120 * time.Millisecond)

		done := make(chan bool, 1)
		a.win.Update(func() {
			ok, msg := a.execStep(st)
			if ok {
				a.runPassed++
			} else {
				a.runFailed++
			}
			a.logs = append(a.logs, logEntry{at: time.Now(), ok: ok, msg: msg})
			done <- ok
		})

		select {
		case ok := <-done:
			if !ok {
				failed = true
			}
		case <-time.After(3 * time.Second):
			failed = true
		}
		if failed {
			break
		}
	}

	a.win.Update(func() {
		a.running = false
		a.runStep = -1
		a.runDur = time.Since(started)
		a.result = "PASS"
		ok := true
		if failed {
			a.result = "FAIL"
			ok = false
		}
		a.logs = append(a.logs, logEntry{
			at:  time.Now(),
			ok:  ok,
			msg: fmt.Sprintf("%s · %d/%d %s · %d ms", a.result, a.runPassed, a.runTotal, locales.StepsSuffix(), a.runDur.Milliseconds()),
		})
	})
}

func (a *app) runWorkerADB(steps []Step, client *adbClient, appID, serial, dir, flowName string, started time.Time) {
	time.Sleep(180 * time.Millisecond)
	failed := false
	var results []StepResult

	for i, st := range steps {
		a.win.Update(func() { a.runStep = i })
		stepStart := time.Now()
		ok, msg, shot := execADBStep(client, appID, st, dir, i+1)
		dur := time.Since(stepStart)
		res := StepResult{
			Index: i + 1, Kind: st.Kind, Value: stepValue(st), OK: ok,
			Message: msg, DurationMS: dur.Milliseconds(), Screenshot: shot,
		}
		results = append(results, res)

		if !ok && a.win != nil {
			if raw, _, err := client.Screenshot(); err == nil && dir != "" {
				_ = os.MkdirAll(dir, 0o755)
				failPath := filepath.Join(dir, fmt.Sprintf("failure-%02d.png", i+1))
				if os.WriteFile(failPath, raw, 0o644) == nil {
					results[len(results)-1].Screenshot = failPath
				}
			}
		}

		a.win.Update(func() {
			if ok {
				a.runPassed++
			} else {
				a.runFailed++
			}
			a.logs = append(a.logs, logEntry{at: time.Now(), ok: ok, msg: msg})
		})
		if !ok {
			failed = true
			break
		}
	}

	rep := RunReport{
		Flow:       flowName,
		AppID:      appID,
		Device:     serial,
		StartedAt:  started,
		Status:     "PASS",
		Passed:     a.runPassedCount(results),
		Failed:     a.runFailedCount(results),
		Steps:      results,
		DurationMS: time.Since(started).Milliseconds(),
	}
	if failed || rep.Failed > 0 {
		rep.Status = "FAIL"
	}
	if dir != "" {
		_ = writeRunReport(rep, dir)
	}

	a.win.Update(func() {
		a.running = false
		a.runStep = -1
		a.runDur = time.Since(started)
		a.result = rep.Status
		if dir != "" {
			a.lastDir = dir
		}
		a.logs = append(a.logs, logEntry{
			at:  time.Now(),
			ok:  rep.Status == "PASS",
			msg: fmt.Sprintf("%s · %d/%d %s · %d ms", rep.Status, rep.Passed+rep.Failed, a.runTotal, locales.StepsSuffix(), rep.DurationMS),
		})
		if dir != "" {
			a.logs = append(a.logs, logEntry{at: time.Now(), ok: rep.Status == "PASS", msg: "report · " + filepath.Join(dir, "report.json")})
		}
		a.refreshADB()
	})
}

func (a *app) runPassedCount(results []StepResult) int {
	n := 0
	for _, r := range results {
		if r.OK {
			n++
		}
	}
	return n
}

func (a *app) runFailedCount(results []StepResult) int {
	n := 0
	for _, r := range results {
		if !r.OK {
			n++
		}
	}
	return n
}

func (a *app) execStep(st Step) (bool, string) {
	switch st.Kind {
	case stepLaunch:
		a.dev.reset()
		return true, "launchApp · " + appID
	case stepTap:
		if st.Point != "" {
			return false, "tapOn point — visual points need a real device"
		}
		n := a.dev.resolve(st)
		if n == nil {
			return false, fmt.Sprintf("tapOn %s — element not found", st.Display())
		}
		ok, detail := a.dev.tap(n.ID)
		if !ok {
			return false, fmt.Sprintf("tapOn %s — %s", st.Display(), detail)
		}
		return true, fmt.Sprintf("tapOn %s · %s", st.Display(), detail)
	case stepInput:
		if a.dev.focus == "" {
			return false, "inputText — no field is focused"
		}
		p := a.dev.fieldPtr(a.dev.focus)
		if p == nil {
			return false, "inputText — focused element is not a field"
		}
		*p = st.Value
		return true, fmt.Sprintf("inputText %q → %s", st.Value, a.dev.fieldLabel(a.dev.focus))
	case stepErase:
		if a.dev.focus != "" {
			if p := a.dev.fieldPtr(a.dev.focus); p != nil {
				*p = ""
			}
		}
		return true, "eraseText (mock)"
	case stepAssert:
		if a.dev.hasText(st.Value) {
			return true, fmt.Sprintf("assertVisible %q", st.Value)
		}
		return false, fmt.Sprintf("assertVisible %q — not found", st.Value)
	case stepAssertN:
		if !a.dev.hasText(st.Value) {
			return true, fmt.Sprintf("assertNotVisible %q", st.Value)
		}
		return false, fmt.Sprintf("assertNotVisible %q — still visible", st.Value)
	case stepBack:
		a.dev.back()
		return true, stepBack
	case stepWait:
		return true, stepWait
	case stepSwipe, stepScroll:
		return true, st.Kind + " (mock: no scroll surface)"
	case stepPress:
		return true, "pressKey " + st.Value + " (mock)"
	case stepShot:
		return true, fmt.Sprintf("takeScreenshot %q (mock)", st.Value)
	}
	return false, "unknown step " + st.Kind
}

// --- small helpers ---

type flatNode struct {
	n     *mockNode
	depth int
}

func collectNodes(n *mockNode, depth int, q string, out *[]flatNode) bool {
	if n == nil {
		return false
	}
	var kids []flatNode
	childMatch := false
	for _, k := range n.Kids {
		var sub []flatNode
		if collectNodes(k, depth+1, q, &sub) {
			childMatch = true
		}
		kids = append(kids, sub...)
	}
	self := q == "" || strings.Contains(strings.ToLower(n.Text+" "+n.ID+" "+n.Kind), q)
	if !self && !childMatch {
		return false
	}
	*out = append(*out, flatNode{n: n, depth: depth})
	*out = append(*out, kids...)
	return true
}

func kindLabel(kind string) string {
	switch kind {
	case stepLaunch:
		return "LAUNCH"
	case stepTap:
		return "TAP"
	case stepInput:
		return "INPUT"
	case stepAssert:
		return "ASSERT"
	case stepAssertN:
		return "NOT"
	case stepWait:
		return "WAIT"
	case stepBack:
		return "BACK"
	case stepShot:
		return "SHOT"
	case stepSwipe:
		return "SWIPE"
	case stepScroll:
		return "SCROLL"
	case stepErase:
		return "ERASE"
	case stepPress:
		return "KEY"
	}
	return strings.ToUpper(kind)
}

func kindColor(t *ui.Theme, kind string) ui.Color {
	switch kind {
	case stepTap:
		return t.Accent
	case stepInput, stepErase:
		return t.Warning
	case stepAssert, stepAssertN:
		return t.Success
	case stepLaunch:
		return t.Text
	}
	return t.TextMuted
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n <= 1 {
		return string(r[:n])
	}
	return string(r[:n-1]) + "…"
}

func main() {
	if shouldRunCLI(os.Args[1:]) {
		os.Exit(cliMain(os.Args[1:], os.Stdout, os.Stderr))
	}
	a := newApp()
	mygo.App.WhenReady(func() {
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title:     "TestMaster Studio",
			Width:     1440,
			Height:    920,
			MinWidth:  1180,
			MinHeight: 860,
			StateKey:  "main",
			Content:   ui.View(a.view),
		})
		a.startLiveLoop()
		a.api = startAPIAuto(a.adbPath)
		a.refreshDevices()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
