package main

import (
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type logEntry struct {
	at  time.Time
	ok  bool
	msg string
}

type app struct {
	win *mygo.Window
	dev *mockDevice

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
}

func newApp() *app {
	a := &app{
		dev:        newMockDevice(),
		deviceName: "Pixel 8",
		recording:  true,
		active:     0,
		stepSel:    -1,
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

func (a *app) isIPhone() bool { return a.deviceName == "iPhone 15" }

func (a *app) platform() string {
	if a.isIPhone() {
		return "iOS 18.2"
	}
	return "Android 15"
}

func (a *app) screenSize() string {
	if a.isIPhone() {
		return "393 × 852 dp"
	}
	return "412 × 915 dp"
}

func (a *app) flowYAML() string {
	if f := a.activeFlow(); f != nil {
		return f.yaml()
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
			ui.Text(c, "MOBILE UI TEST STUDIO").FontSize(8).Bold().LetterSpacing(1.1).TextColor(t.TextMuted)
		})

		ui.Text(c, "").Grow(1)

		ui.Column(c).Gap(2).Children(func() {
			ui.Text(c, "DEVICE").FontSize(8).Bold().LetterSpacing(0.8).TextColor(t.TextMuted)
			ui.Select(c, &a.deviceName, []string{"Pixel 8", "iPhone 15"}).Width(150)
		})

		a.statusPill(c)

		ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(4, 8).Radius(7).Background(t.SurfacePressed).Children(func() {
			dot := ui.Box(c).Size(6, 6).Radius(3).Background(t.TextMuted)
			if a.recording {
				dot.Background(t.Danger)
			}
			ui.Text(c, "Record").FontSize(10.5).TextColor(t.Text)
			ui.Switch(c, &a.recording)
		})

		run := ui.PrimaryButton(c, "▶  Run flow")
		run.Disabled(a.running || a.stepCount() == 0)
		run.OnClick(func() { a.startRun() })
	})
}

func (a *app) statusPill(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(5, 8).Radius(6).Background(t.SurfacePressed).Children(func() {
		ui.Box(c).Size(6, 6).Radius(3).Background(t.Success)
		ui.Text(c, "Mock online").FontSize(9.5).TextColor(t.TextMuted)
	})
}

func (a *app) sectionLabel(c *ui.Context, s string) {
	ui.Text(c, strings.ToUpper(s)).FontSize(8.5).Bold().LetterSpacing(0.9).TextColor(c.Theme().TextMuted)
}

func (a *app) sidebar(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Width(226).FillHeight().Background(t.Surface).Border(1, t.Border).Padding(12).Gap(7).Children(func() {
		a.sectionLabel(c, "Devices")
		a.deviceRow(c, "Pixel 8", "Android 15 · 1080×2400")
		a.deviceRow(c, "iPhone 15", "iOS 18.2 · 1179×2556")

		ui.Row(c).Padding(6, 8).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(7, 7).Radius(4).Background(t.TextMuted.Alpha(0.4))
			ui.Column(c).Gap(1).Children(func() {
				ui.Text(c, "ADB bridge").FontSize(11).TextColor(t.TextMuted)
				ui.Text(c, "adb not detected").FontSize(9).TextColor(t.TextMuted)
			})
		})

		ui.Divider(c)

		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			a.sectionLabel(c, "Flows")
			ui.Text(c, "").Grow(1)
			add := ui.ButtonBase(c).Size(20, 20).Radius(5).Center()
			if add.Hovered() {
				add.Background(t.SurfaceHover)
			}
			add.OnClick(func() {
				a.flows = append(a.flows, flow{Name: fmt.Sprintf("Flow %d", len(a.flows)+1)})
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

func (a *app) deviceRow(c *ui.Context, name, meta string) {
	t := c.Theme()
	active := a.deviceName == name
	row := ui.ButtonBase(c.Key("device-" + name)).FillWidth().Padding(7, 8).Radius(7).Gap(8).AlignItems(ui.Center)
	if active {
		row.Background(t.Accent.Alpha(0.12))
	} else if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	row.OnClick(func() {
		a.deviceName = name
		a.changed()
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
			ui.Textf(c, "%d steps", len(a.flows[i].Steps)).FontSize(9).TextColor(t.TextMuted)
		})
		if i == a.active {
			ui.Text(c, "●").FontSize(7).TextColor(t.Accent)
		}
	})
}

func (a *app) runtimeCard(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).FillWidth().Padding(9).Gap(3).Radius(8).Background(t.SurfacePressed).Children(func() {
		ui.Text(c, "MOCK RUNTIME").FontSize(8).Bold().LetterSpacing(0.8).TextColor(t.TextMuted)
		ui.Text(c, "Aurora Notes 2.4.0").FontSize(10.5).Bold()
		ui.Text(c, "Flows replay in memory. No emulator needed.").FontSize(9).TextColor(t.TextMuted)
	})
}

func (a *app) workspace(c *ui.Context, root *mockNode) {
	t := c.Theme()
	ui.Column(c).Grow(1).FillHeight().Padding(16).Gap(10).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				ui.Text(c, "Aurora Notes").FontSize(18).Bold()
				ui.Text(c, appID).Font("monospace").FontSize(9.5).TextColor(t.TextMuted)
			})
			ui.Text(c, "").Grow(1)
			a.chip(c, "MOCK · "+strings.ToUpper(a.platform()))
			a.chip(c, a.screenSize())
		})

		ui.Column(c).Grow(1).Center().Children(func() {
			a.phone(c, root)
		})

		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			dot := ui.Box(c).Size(5, 5).Radius(3).Background(t.TextMuted)
			if a.recording {
				dot.Background(t.Danger)
			}
			hint := "Recording — click any element to append a step"
			if !a.recording {
				hint = "Record is off — clicks only drive the mock app"
			}
			ui.Text(c, hint).FontSize(9.5).TextColor(t.TextMuted)
		})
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
		ui.Tabs(c, &a.rightTab, "Flow", "YAML", "Elements").FillWidth()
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
		ui.Text(c, "No flow selected.").FontSize(11).TextColor(t.TextMuted)
		return
	}

	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.EditableText(c, &f.Name).FontSize(13).Bold().Grow(1)
		ui.Textf(c, "%d steps", len(f.Steps)).FontSize(9).Bold().TextColor(t.TextMuted).Padding(2, 6).Radius(4).Background(t.SurfacePressed)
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
		clear.Children(func() { ui.Text(c, "Clear").FontSize(9).TextColor(t.TextMuted) })

		ui.Text(c, "").Grow(1)
		if a.running {
			ui.Textf(c, "step %d/%d", a.runStep+1, a.runTotal).FontSize(9).TextColor(t.Accent)
		}
	})

	if len(f.Steps) == 0 {
		ui.Column(c).Grow(1).Center().Children(func() {
			box := ui.Column(c).Padding(18).Gap(6).Radius(12).Border(1, t.Border).BorderStyle(ui.BorderDashed).AlignItems(ui.Center)
			box.Children(func() {
				ui.Text(c, "No steps yet").FontSize(12).Bold()
				ui.Text(c, "Click any element in the device preview to append a tap step.").FontSize(9.5).TextColor(t.TextMuted)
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
	ui.Row(c).Height(26).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "flow.yaml").Font("monospace").FontSize(10.5).Bold()
		ui.Text(c, "").Grow(1)
		copyBtn := ui.ButtonBase(c).Padding(3, 8).Radius(5).Background(t.SurfacePressed)
		if copyBtn.Hovered() {
			copyBtn.Background(t.SurfaceHover)
		}
		copyBtn.OnClick(func() {
			c.WriteClipboard(a.flowYAML())
			c.Toast("Flow YAML copied")
		})
		copyBtn.Children(func() { ui.Text(c, "Copy YAML").FontSize(9).TextColor(t.Text) })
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

func (a *app) elementsTab(c *ui.Context, root *mockNode) {
	t := c.Theme()
	ui.SearchField(c, &a.elemQuery).Placeholder("Filter elements").FillWidth()

	var flat []flatNode
	collectNodes(root, 0, strings.ToLower(strings.TrimSpace(a.elemQuery)), &flat)

	ui.Scroll(c).Grow(1).Children(func() {
		for _, it := range flat {
			a.elementRow(c, it)
		}
	})

	sel := findNode(root, a.selected)
	if sel == nil {
		ui.Text(c, "Select an element to inspect it.").FontSize(9.5).TextColor(t.TextMuted).Padding(3, 0)
		return
	}
	a.selectedCard(c, sel)
}

func (a *app) elementRow(c *ui.Context, it flatNode) {
	t := c.Theme()
	selected := a.selected == it.n.ID
	row := ui.ButtonBase(c.Key("el-" + it.n.ID)).FillWidth().Padding(3, 5).Radius(5).Gap(5).AlignItems(ui.Center).PaddingStart(5 + float32(it.depth)*11)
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
			ui.Text(c, "SELECTED").FontSize(8).Bold().LetterSpacing(0.8).TextColor(t.TextMuted)
			ui.Text(c, "").Grow(1)
			ui.Text(c, sel.Kind).Font("monospace").FontSize(8.5).TextColor(t.Accent)
		})
		a.kv(c, "id", sel.ID)
		if sel.Text != "" {
			a.kv(c, "text", sel.Text)
		}
		ui.Row(c).Gap(6).Children(func() {
			tap := ui.PrimaryButton(c, "Tap element")
			tap.OnClick(func() {
				a.tapNode(sel)
				c.Toast("tapOn recorded")
			})
			assert := ui.Button(c, "Assert visible")
			assert.OnClick(func() {
				v, byID := a.selectorFor(sel)
				a.addStep(Step{Kind: stepAssert, Value: v, ByID: byID})
				a.changed()
				c.Toast("assertVisible recorded")
			})
		})
	})
}

func (a *app) kv(c *ui.Context, k, v string) {
	t := c.Theme()
	ui.Row(c).Gap(6).Children(func() {
		ui.Text(c, k).FontSize(8.5).TextColor(t.TextMuted).Width(28)
		ui.Text(c, v).Font("monospace").FontSize(9.5).Grow(1)
	})
}

func (a *app) console(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Height(152).FillWidth().Background(t.Surface).Border(1, t.Border).Padding(10).Gap(6).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "Console").FontSize(11.5).Bold()

			status, color := "idle", t.TextMuted
			switch {
			case a.running:
				status, color = "running", t.Accent
			case a.result == "PASS":
				status, color = "pass", t.Success
			case a.result == "FAIL":
				status, color = "fail", t.Danger
			}
			ui.Text(c, strings.ToUpper(status)).FontSize(8.5).Bold().TextColor(color).Padding(2, 6).Radius(4).Background(color.Alpha(0.12))

			if a.runTotal > 0 {
				ui.Textf(c, "%d/%d steps · %d ms", a.runPassed+a.runFailed, a.runTotal, a.runDur.Milliseconds()).FontSize(9).TextColor(t.TextMuted)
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
			clear.Children(func() { ui.Text(c, "Clear").FontSize(9).TextColor(t.TextMuted) })
		})

		if len(a.logs) == 0 {
			ui.Column(c).Grow(1).Center().Children(func() {
				ui.Text(c, "Run a flow to stream tap, input and assertion results here.").FontSize(10).TextColor(t.TextMuted)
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
	a.win.Invalidate()
	go a.runWorker(steps)
}

func (a *app) runWorker(steps []Step) {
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
		a.runDur = time.Since(a.runStart)
		a.result = "PASS"
		ok := true
		if failed {
			a.result = "FAIL"
			ok = false
		}
		a.logs = append(a.logs, logEntry{
			at:  time.Now(),
			ok:  ok,
			msg: fmt.Sprintf("%s · %d/%d steps · %d ms", a.result, a.runPassed, a.runTotal, a.runDur.Milliseconds()),
		})
	})
}

func (a *app) execStep(st Step) (bool, string) {
	switch st.Kind {
	case stepLaunch:
		a.dev.reset()
		return true, "launchApp · " + appID
	case stepTap:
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
	case stepAssert:
		if a.dev.hasText(st.Value) {
			return true, fmt.Sprintf("assertVisible %q", st.Value)
		}
		return false, fmt.Sprintf("assertVisible %q — not found", st.Value)
	case stepBack:
		a.dev.back()
		return true, stepBack
	case stepWait:
		return true, stepWait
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
	case stepWait:
		return "WAIT"
	case stepBack:
		return "BACK"
	case stepShot:
		return "SHOT"
	}
	return strings.ToUpper(kind)
}

func kindColor(t *ui.Theme, kind string) ui.Color {
	switch kind {
	case stepTap:
		return t.Accent
	case stepInput:
		return t.Warning
	case stepAssert:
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
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
