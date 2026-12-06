package main

import (
	"fmt"
	"strconv"
	"strings"
)

// appID is the bundle id of the mock app under test.
const appID = "com.neko233.auroranotes"

// Step is one command of a Maestro-style flow. Value is a text selector
// unless ByID is set, in which case it is an element id. Point is a visual
// selector such as "42.5%,73%" used when no stable text or id exists.
type Step struct {
	Kind       string
	Value      string
	ByID       bool
	Point      string
	Direction  string
	DurationMS int
	Count      int
	Index      int
	TimeoutMS  int
}

const (
	stepLaunch   = "launchApp"
	stepTap      = "tapOn"
	stepInput    = "inputText"
	stepAssert   = "assertVisible"
	stepAssertN  = "assertNotVisible"
	stepWait     = "waitForAnimationToEnd"
	stepBack     = "back"
	stepShot     = "takeScreenshot"
	stepSwipe    = "swipe"
	stepScroll   = "scroll"
	stepErase    = "eraseText"
	stepPress    = "pressKey"
	stepClear    = "clearState"
	stepStop     = "stopApp"
	stepHideKbd  = "hideKeyboard"
	stepOpenLink = "openLink"
	stepScrollTo = "scrollUntilVisible"
)

func (s Step) Display() string {
	switch s.Kind {
	case stepLaunch, stepWait, stepBack, stepScroll, stepHideKbd:
		return s.Kind
	case stepClear, stepStop:
		return s.Kind
	case stepOpenLink:
		return s.Value
	case stepScrollTo:
		return s.Value
	case stepInput, stepShot:
		return strconv.Quote(s.Value)
	case stepSwipe:
		if s.DurationMS > 0 {
			return fmt.Sprintf("%s · %d ms", s.Direction, s.DurationMS)
		}
		return s.Direction
	case stepErase:
		if s.Count > 0 {
			return fmt.Sprintf("%d chars", s.Count)
		}
		return s.Kind
	case stepPress:
		return s.Value
	}
	if s.Point != "" {
		return "point " + s.Point
	}
	if s.ByID {
		return "#" + s.Value
	}
	return s.Value
}

func (s Step) yamlLines() []string {
	q := strconv.Quote(s.Value)
	switch s.Kind {
	case stepLaunch, stepWait, stepBack, stepScroll:
		return []string{"- " + s.Kind}
	case stepClear, stepStop:
		if s.Value == "" {
			return []string{"- " + s.Kind}
		}
		return []string{"- " + s.Kind + ":", "    appId: " + q}
	case stepHideKbd:
		return []string{"- " + s.Kind}
	case stepOpenLink:
		return []string{"- openLink: " + q}
	case stepScrollTo:
		lines := []string{"- scrollUntilVisible:", "    element:"}
		if s.ByID {
			lines = append(lines, "      id: "+q)
		} else {
			lines = append(lines, "      text: "+q)
		}
		if s.Direction != "" {
			lines = append(lines, "    direction: "+strconv.Quote(s.Direction))
		}
		if s.TimeoutMS > 0 {
			lines = append(lines, fmt.Sprintf("    timeout: %d", s.TimeoutMS))
		}
		return lines
	case stepTap:
		if s.Point != "" {
			return []string{"- tapOn:", "    point: " + strconv.Quote(s.Point)}
		}
		if s.ByID {
			lines := []string{"- tapOn:", "    id: " + q}
			if s.Index > 0 {
				lines = append(lines, fmt.Sprintf("    index: %d", s.Index))
			}
			return lines
		}
		lines := []string{"- tapOn: " + q}
		if s.Index > 0 {
			lines = []string{"- tapOn:", "    text: " + q, fmt.Sprintf("    index: %d", s.Index)}
		}
		return lines
	case stepAssert, stepAssertN:
		if s.Point != "" {
			return []string{"- " + s.Kind + ":", "    point: " + strconv.Quote(s.Point)}
		}
		if s.ByID {
			lines := []string{"- " + s.Kind + ":", "    id: " + q}
			if s.Index > 0 {
				lines = append(lines, fmt.Sprintf("    index: %d", s.Index))
			}
			return lines
		}
		lines := []string{"- " + s.Kind + ": " + q}
		if s.Index > 0 {
			lines = []string{"- " + s.Kind + ":", "    text: " + q, fmt.Sprintf("    index: %d", s.Index)}
		}
		return lines
	case stepInput:
		return []string{"- inputText: " + q}
	case stepShot:
		return []string{"- takeScreenshot: " + q}
	case stepSwipe:
		lines := []string{"- swipe:", "    direction: " + strconv.Quote(s.Direction)}
		if s.DurationMS > 0 {
			lines = append(lines, fmt.Sprintf("    duration: %d", s.DurationMS))
		}
		return lines
	case stepErase:
		if s.Count > 0 {
			return []string{fmt.Sprintf("- eraseText: %d", s.Count)}
		}
		return []string{"- eraseText"}
	case stepPress:
		return []string{"- pressKey: " + q}
	}
	return []string{"- " + s.Kind}
}

type flow struct {
	Name  string
	AppID string
	Tags  []string
	Steps []Step
}

func (f flow) yaml() string {
	return f.yamlWithApp(appID)
}

func (f flow) yamlWithApp(id string) string {
	app := id
	if f.AppID != "" {
		app = f.AppID
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n", f.Name)
	if app == "" {
		b.WriteString("appId: \"\"\n")
	} else {
		fmt.Fprintf(&b, "appId: %s\n", app)
	}
	if len(f.Tags) > 0 {
		b.WriteString("tags:\n")
		for _, tag := range f.Tags {
			fmt.Fprintf(&b, "  - %s\n", strconv.Quote(tag))
		}
	}
	b.WriteString("---\n")
	if len(f.Steps) == 0 {
		b.WriteString("# No steps yet — click an element in the device preview.\n")
	}
	for _, s := range f.Steps {
		for _, line := range s.yamlLines() {
			b.WriteString(line)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// mockNode is one node of the fake app's view hierarchy. The same tree
// drives the phone preview and the element inspector.
type mockNode struct {
	ID          string
	Kind        string
	Text        string
	Sub         string
	Placeholder string
	Size        float32
	Active      bool
	Center      bool
	Kids        []*mockNode
}

func node(id, kind, text string, kids ...*mockNode) *mockNode {
	return &mockNode{ID: id, Kind: kind, Text: text, Kids: kids}
}

func parent(id, kind string, kids ...*mockNode) *mockNode {
	return &mockNode{ID: id, Kind: kind, Kids: kids}
}

type note struct {
	Title string
	Body  string
}

type mockDevice struct {
	route    string
	email    string
	password string
	search   string
	focus    string
	err      string
	toast    string
	notes    []note
	current  int
}

func newMockDevice() *mockDevice {
	d := &mockDevice{}
	d.reset()
	return d
}

func (d *mockDevice) reset() {
	d.route = "login"
	d.email = ""
	d.password = ""
	d.search = ""
	d.focus = ""
	d.err = ""
	d.toast = ""
	d.current = -1
	d.notes = []note{
		{"Sprint notes", "Recorder v2, YAML export and replay are in."},
		{"Q4 roadmap", "Maestro parity: subflows, tags and CI runs."},
		{"Groceries", "Oat milk, espresso beans, blueberries."},
	}
}

func (d *mockDevice) fieldPtr(id string) *string {
	switch id {
	case "email":
		return &d.email
	case "password":
		return &d.password
	case "search":
		return &d.search
	}
	return nil
}

func (d *mockDevice) fieldLabel(id string) string {
	switch id {
	case "email":
		return "Email"
	case "password":
		return "Password"
	case "search":
		return "Search notes"
	}
	return id
}

func (d *mockDevice) tap(id string) (bool, string) {
	d.toast = ""
	switch id {
	case "email", "password", "search":
		d.focus = id
		d.err = ""
		return true, d.fieldLabel(id) + " focused"
	case "signin":
		if strings.TrimSpace(d.email) == "" || strings.TrimSpace(d.password) == "" {
			d.err = "Enter your email and password."
			d.focus = ""
			return false, "validation failed: email or password is empty"
		}
		d.err = ""
		d.focus = ""
		d.route = "inbox"
		d.toast = "Signed in to Aurora Notes"
		return true, "signed in"
	case "forgot":
		d.toast = "Password reset link sent"
		return true, "reset link queued"
	case "sso":
		d.toast = "SSO is not configured in the mock"
		return true, "SSO tapped"
	case "avatar":
		d.toast = "Signed in as " + d.email
		return true, "account popover"
	case "fab":
		d.notes = append([]note{{"Untitled note", "Start writing…"}}, d.notes...)
		d.toast = "Note created"
		return true, "note created"
	case "back":
		d.route = "inbox"
		d.focus = ""
		return true, "back to inbox"
	case "delete":
		if d.current >= 0 && d.current < len(d.notes) {
			d.notes = append(d.notes[:d.current], d.notes[d.current+1:]...)
		}
		d.current = -1
		d.route = "inbox"
		d.toast = "Note deleted"
		return true, "note deleted"
	case "tab-notes":
		d.route = "inbox"
		return true, "notes tab"
	case "tab-search":
		d.focus = "search"
		return true, "search tab"
	case "tab-settings":
		d.toast = "Settings are outside the mock"
		return true, "settings tab"
	}
	if strings.HasPrefix(id, "note-") {
		idx, err := strconv.Atoi(strings.TrimPrefix(id, "note-"))
		if err != nil || idx < 0 || idx >= len(d.notes) {
			return false, "note not found"
		}
		d.current = idx
		d.route = "note"
		d.focus = ""
		return true, "opened " + strconv.Quote(d.notes[idx].Title)
	}
	return false, "element not found"
}

func (d *mockDevice) back() {
	switch d.route {
	case "note":
		d.route = "inbox"
	case "inbox":
		d.route = "login"
		d.focus = ""
	}
}

func findNode(n *mockNode, id string) *mockNode {
	if n == nil {
		return nil
	}
	if n.ID == id {
		return n
	}
	for _, k := range n.Kids {
		if got := findNode(k, id); got != nil {
			return got
		}
	}
	return nil
}

func (d *mockDevice) nodeByText(s string) *mockNode {
	var exact, loose *mockNode
	lower := strings.ToLower(s)
	var walk func(n *mockNode)
	walk = func(n *mockNode) {
		if exact == nil && n.Text == s {
			exact = n
		}
		if loose == nil && n.Text != "" && strings.Contains(strings.ToLower(n.Text), lower) {
			loose = n
		}
		for _, k := range n.Kids {
			walk(k)
		}
	}
	walk(d.tree())
	if exact != nil {
		return exact
	}
	return loose
}

func (d *mockDevice) resolve(s Step) *mockNode {
	if s.ByID {
		return findNode(d.tree(), s.Value)
	}
	return d.nodeByText(s.Value)
}

func (d *mockDevice) hasText(s string) bool {
	lower := strings.ToLower(s)
	var walk func(n *mockNode) bool
	walk = func(n *mockNode) bool {
		if n.Text != "" && strings.Contains(strings.ToLower(n.Text), lower) {
			return true
		}
		for _, k := range n.Kids {
			if walk(k) {
				return true
			}
		}
		return false
	}
	return walk(d.tree())
}

func (d *mockDevice) tree() *mockNode {
	switch d.route {
	case "inbox":
		return d.inboxTree()
	case "note":
		return d.noteTree()
	}
	return d.loginTree()
}

func (d *mockDevice) loginTree() *mockNode {
	hero := parent("hero", "column",
		node("logo", "logo", "A"),
		node("title", "title", "Aurora Notes"),
		node("subtitle", "subtitle", "Sign in to sync your notes"),
	)
	formKids := []*mockNode{
		&mockNode{ID: "email", Kind: "field", Text: "Email", Placeholder: "you@studio.dev"},
		&mockNode{ID: "password", Kind: "field", Text: "Password", Placeholder: "••••••••"},
	}
	if d.err != "" {
		formKids = append(formKids, node("error", "banner", d.err))
	}
	formKids = append(formKids, node("signin", "primary", "Sign in"))
	formKids = append(formKids, node("sso", "button", "Continue with SSO"))
	form := parent("form", "column", formKids...)

	login := parent("login", "screen",
		hero,
		form,
		node("forgot", "link", "Forgot password?"),
		node("gap", "spacer", ""),
		node("version", "muted", "v2.4.0 · 1,284 notes synced"),
	)
	login.Center = true
	return login
}

func (d *mockDevice) inboxTree() *mockNode {
	header := parent("header", "row",
		parent("titles", "column",
			node("inbox-title", "title", "Inbox"),
			node("inbox-sub", "muted", fmt.Sprintf("%d notes · synced", len(d.notes))),
		),
		node("header-spring", "spring", ""),
		node("avatar", "avatar", "N"),
	)

	notes := parent("notes", "column")
	q := strings.ToLower(strings.TrimSpace(d.search))
	for i, nt := range d.notes {
		if q != "" && !strings.Contains(strings.ToLower(nt.Title+" "+nt.Body), q) {
			continue
		}
		n := node(fmt.Sprintf("note-%d", i), "note", nt.Title)
		n.Sub = nt.Body
		notes.Kids = append(notes.Kids, n)
	}
	if len(notes.Kids) == 0 {
		notes.Kids = append(notes.Kids, node("empty", "muted", fmt.Sprintf("No notes match %q", d.search)))
	}

	fabRow := parent("fab-row", "row",
		node("fab-spring", "spring", ""),
		node("fab", "fab", "New note"),
	)

	tabs := parent("tabs", "tabs",
		node("tab-notes", "tab", "Notes"),
		node("tab-search", "tab", "Search"),
		node("tab-settings", "tab", "Settings"),
	)
	tabs.Kids[0].Active = d.focus != "search"
	tabs.Kids[1].Active = d.focus == "search"

	search := node("search", "search", "Search notes")
	search.Placeholder = "Search notes"

	notesScroll := parent("notes-scroll", "scroll", notes)
	return parent("inbox", "screen", header, search, notesScroll, fabRow, tabs)
}

func (d *mockDevice) noteTree() *mockNode {
	if d.current < 0 || d.current >= len(d.notes) {
		return d.inboxTree()
	}
	nt := d.notes[d.current]
	return parent("note-detail", "screen",
		parent("note-top", "row",
			node("back", "back", "‹ Inbox"),
			node("note-top-spring", "spring", ""),
			node("edited", "muted", "Edited just now"),
		),
		node("note-title", "title", nt.Title),
		node("note-divider", "divider", ""),
		node("note-body", "text", nt.Body),
		node("note-spacer", "spring", ""),
		node("delete", "danger", "Delete note"),
	)
}
