package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// parseFlowYAML reads Maestro-compatible flow YAML. Subflows and repeat blocks
// are expanded into a flat step list so the same engine drives the mock and
// real-device runtimes.
func parseFlowYAML(data []byte) (flow, error) {
	return parseFlowYAMLAt(data, ".")
}

func parseFlowYAMLAt(data []byte, baseDir string) (flow, error) {
	ctx := &parseContext{baseDir: baseDir, stack: map[string]bool{}}
	return ctx.parseAt(data, baseDir, 0)
}

func parseFlowFile(path string) (flow, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return flow{}, err
	}
	raw, err := os.ReadFile(abs)
	if err != nil {
		return flow{}, err
	}
	ctx := &parseContext{baseDir: filepath.Dir(abs), stack: map[string]bool{abs: true}}
	f, err := ctx.parseAt(raw, filepath.Dir(abs), 0)
	if err != nil {
		return f, err
	}
	if f.Name == "" || f.Name == "Imported flow" {
		f.Name = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	return f, nil
}

type parseContext struct {
	baseDir string
	stack   map[string]bool
}

func (ctx *parseContext) parseAt(data []byte, baseDir string, depth int) (flow, error) {
	if depth > 16 {
		return flow{}, errors.New("flow nesting is deeper than 16 levels")
	}
	var f flow
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var docs []*yaml.Node
	for {
		var n yaml.Node
		err := dec.Decode(&n)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return f, fmt.Errorf("parse YAML: %w", err)
		}
		docs = append(docs, &n)
	}
	if len(docs) == 0 {
		return f, errors.New("empty flow")
	}

	var steps []*yaml.Node
	for _, doc := range docs {
		n := unwrapDoc(doc)
		if n == nil {
			continue
		}
		if f.Name == "" {
			comment := doc.HeadComment
			if comment == "" && n != nil {
				comment = n.HeadComment
			}
			if comment == "" && n != nil && n.Kind == yaml.MappingNode {
				for i := 0; i+1 < len(n.Content); i += 2 {
					if c := n.Content[i].HeadComment; c != "" {
						comment = c
						break
					}
				}
			}
			for _, line := range strings.Split(comment, "\n") {
				line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "#"))
				if line != "" {
					f.Name = line
					break
				}
			}
		}
		switch n.Kind {
		case yaml.MappingNode:
			m := mapping(n)
			if v, ok := m["appId"]; ok {
				f.AppID = strings.TrimSpace(v.Value)
			}
			if v, ok := m["name"]; ok && f.Name == "" {
				f.Name = strings.TrimSpace(v.Value)
			}
			if v, ok := m["tags"]; ok {
				f.Tags = parseTags(v)
			}
			if v, ok := m["steps"]; ok && v.Kind == yaml.SequenceNode {
				steps = append(steps, v.Content...)
			}
			for _, key := range []string{"launchApp", "tapOn", "inputText", "assertVisible", "assertNotVisible", "takeScreenshot", "eraseText", "pressKey", "swipe", "scroll", "back", "waitForAnimationToEnd", "clearState", "stopApp", "hideKeyboard", "openLink", "scrollUntilVisible"} {
				if v, ok := m[key]; ok && len(m) <= 3 {
					item := &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{{Kind: yaml.ScalarNode, Value: key}, v}}
					steps = append(steps, item)
				}
			}
		case yaml.SequenceNode:
			steps = append(steps, n.Content...)
		}
	}
	if len(steps) == 0 {
		return f, errors.New("flow has no steps")
	}
	for _, item := range steps {
		if err := ctx.expand(item, &f.Steps, baseDir, depth); err != nil {
			return f, err
		}
	}
	if f.Name == "" {
		f.Name = "Imported flow"
	}
	return f, nil
}

func (ctx *parseContext) expand(item *yaml.Node, out *[]Step, baseDir string, depth int) error {
	n := unwrapDoc(item)
	if n == nil {
		return errors.New("empty step")
	}
	if n.Kind == yaml.MappingNode && len(n.Content) >= 2 {
		key := n.Content[0].Value
		switch key {
		case "runFlow":
			return ctx.expandRunFlow(n.Content[1], out, baseDir, depth)
		case "repeat":
			return ctx.expandRepeat(n.Content[1], out, baseDir, depth)
		}
	}
	st, err := parseStepNode(n)
	if err != nil {
		return err
	}
	*out = append(*out, st)
	return nil
}

func (ctx *parseContext) expandRunFlow(val *yaml.Node, out *[]Step, baseDir string, depth int) error {
	if depth >= 16 {
		return errors.New("runFlow nesting is deeper than 16 levels")
	}
	if val.Kind == yaml.ScalarNode {
		return ctx.appendSubflow(strings.TrimSpace(val.Value), out, baseDir, depth)
	}
	if val.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: runFlow needs a file or commands", val.Line)
	}
	m := mapping(val)
	if file, ok := m["file"]; ok {
		return ctx.appendSubflow(strings.TrimSpace(scalarString(file)), out, baseDir, depth)
	}
	if cmds, ok := m["commands"]; ok {
		if cmds.Kind != yaml.SequenceNode {
			return fmt.Errorf("line %d: runFlow.commands must be a list", cmds.Line)
		}
		for _, cmd := range cmds.Content {
			if err := ctx.expand(cmd, out, baseDir, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	return fmt.Errorf("line %d: runFlow needs file or commands", val.Line)
}

func (ctx *parseContext) appendSubflow(path string, out *[]Step, baseDir string, depth int) error {
	if path == "" {
		return errors.New("runFlow has an empty file path")
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(baseDir, path)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if ctx.stack[abs] {
		return fmt.Errorf("runFlow cycle at %s", abs)
	}
	raw, err := os.ReadFile(abs)
	if err != nil {
		return fmt.Errorf("runFlow: %w", err)
	}
	ctx.stack[abs] = true
	defer delete(ctx.stack, abs)
	sub, err := ctx.parseAt(raw, filepath.Dir(abs), depth+1)
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(abs), err)
	}
	*out = append(*out, sub.Steps...)
	return nil
}

func (ctx *parseContext) expandRepeat(val *yaml.Node, out *[]Step, baseDir string, depth int) error {
	if val.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: repeat needs times and commands", val.Line)
	}
	m := mapping(val)
	times := 1
	if v, ok := m["times"]; ok {
		times, _ = strconv.Atoi(strings.TrimSpace(scalarString(v)))
	}
	if times <= 0 {
		times = 1
	}
	if times > 1000 {
		return errors.New("repeat.times is limited to 1000")
	}
	cmds, ok := m["commands"]
	if !ok || cmds.Kind != yaml.SequenceNode {
		return fmt.Errorf("line %d: repeat.commands must be a list", val.Line)
	}
	for i := 0; i < times; i++ {
		for _, cmd := range cmds.Content {
			if err := ctx.expand(cmd, out, baseDir, depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}

func parseTags(n *yaml.Node) []string {
	var tags []string
	seen := map[string]bool{}
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			return
		}
		seen[s] = true
		tags = append(tags, s)
	}
	switch n.Kind {
	case yaml.SequenceNode:
		for _, item := range n.Content {
			add(scalarString(item))
		}
	case yaml.ScalarNode:
		for _, item := range strings.Split(n.Value, ",") {
			add(item)
		}
	}
	return tags
}

func splitTagList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func flowMatchesTags(f flow, include, exclude []string) bool {
	has := func(tag string) bool {
		for _, t := range f.Tags {
			if strings.EqualFold(t, tag) {
				return true
			}
		}
		return false
	}
	if len(include) > 0 {
		matched := false
		for _, tag := range include {
			if has(tag) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	for _, tag := range exclude {
		if has(tag) {
			return false
		}
	}
	return true
}

func unwrapDoc(n *yaml.Node) *yaml.Node {
	if n == nil {
		return nil
	}
	if n.Kind == yaml.DocumentNode && len(n.Content) > 0 {
		return n.Content[0]
	}
	return n
}

func mapping(n *yaml.Node) map[string]*yaml.Node {
	out := map[string]*yaml.Node{}
	if n == nil || n.Kind != yaml.MappingNode {
		return out
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		out[n.Content[i].Value] = n.Content[i+1]
	}
	return out
}

func parseStepNode(n *yaml.Node) (Step, error) {
	n = unwrapDoc(n)
	if n == nil {
		return Step{}, errors.New("empty step")
	}
	if n.Kind == yaml.ScalarNode {
		kind := strings.TrimSpace(n.Value)
		switch kind {
		case stepLaunch, stepBack, stepWait, stepScroll, stepHideKbd, stepClear, stepStop:
			return Step{Kind: kind}, nil
		}
		return Step{}, fmt.Errorf("line %d: unsupported step %q", n.Line, kind)
	}
	if n.Kind != yaml.MappingNode || len(n.Content) < 2 {
		return Step{}, fmt.Errorf("line %d: step must be a scalar or a one-key mapping", n.Line)
	}
	if len(n.Content) > 2 {
		// Allow appId inside a launchApp mapping but not multiple commands.
		m := mapping(n)
		if len(m) != 1 {
			return Step{}, fmt.Errorf("line %d: one command per step", n.Line)
		}
	}
	key := n.Content[0].Value
	val := n.Content[1]
	switch key {
	case stepLaunch:
		st := Step{Kind: stepLaunch}
		if val.Kind == yaml.MappingNode {
			if app, ok := mapping(val)["appId"]; ok {
				st.Value = strings.TrimSpace(app.Value)
			}
		}
		return st, nil
	case stepBack, stepWait, stepHideKbd:
		return Step{Kind: key}, nil
	case stepClear, stepStop:
		st := Step{Kind: key}
		if val.Kind == yaml.MappingNode {
			if app, ok := mapping(val)["appId"]; ok {
				st.Value = strings.TrimSpace(scalarString(app))
			}
		}
		return st, nil
	case stepOpenLink:
		return Step{Kind: key, Value: strings.TrimSpace(scalarString(val))}, nil
	case stepScrollTo:
		st := Step{Kind: key, Direction: "DOWN", TimeoutMS: 10000}
		if val.Kind != yaml.MappingNode {
			return Step{}, fmt.Errorf("line %d: scrollUntilVisible needs element", val.Line)
		}
		m := mapping(val)
		if d, ok := m["direction"]; ok {
			st.Direction = strings.ToUpper(strings.TrimSpace(scalarString(d)))
		}
		if t, ok := m["timeout"]; ok {
			st.TimeoutMS, _ = strconv.Atoi(strings.TrimSpace(scalarString(t)))
		}
		el, ok := m["element"]
		if !ok {
			return Step{}, fmt.Errorf("line %d: scrollUntilVisible needs element", val.Line)
		}
		sel, err := parseSelectorStep(stepTap, el)
		if err != nil {
			return Step{}, err
		}
		st.Value, st.ByID, st.Index, st.Point = sel.Value, sel.ByID, sel.Index, sel.Point
		return st, nil
	case stepScroll:
		st := Step{Kind: key}
		if val.Kind == yaml.MappingNode {
			if d, ok := mapping(val)["direction"]; ok {
				st.Direction = strings.ToUpper(strings.TrimSpace(d.Value))
			}
		}
		return st, nil
	case stepTap:
		return parseSelectorStep(key, val)
	case stepAssert, stepAssertN:
		return parseSelectorStep(key, val)
	case stepInput:
		return Step{Kind: key, Value: scalarString(val)}, nil
	case stepShot:
		return Step{Kind: key, Value: scalarString(val)}, nil
	case stepErase:
		st := Step{Kind: key}
		if val.Kind == yaml.ScalarNode {
			st.Count, _ = strconv.Atoi(strings.TrimSpace(val.Value))
		}
		return st, nil
	case stepPress:
		return Step{Kind: key, Value: scalarString(val)}, nil
	case stepSwipe:
		st := Step{Kind: key}
		if val.Kind == yaml.MappingNode {
			m := mapping(val)
			st.Direction = strings.ToUpper(strings.TrimSpace(scalarString(m["direction"])))
			if d, ok := m["duration"]; ok {
				st.DurationMS, _ = strconv.Atoi(strings.TrimSpace(d.Value))
			}
		} else {
			st.Direction = strings.ToUpper(strings.TrimSpace(scalarString(val)))
		}
		if st.Direction == "" {
			st.Direction = "UP"
		}
		return st, nil
	}
	return Step{}, fmt.Errorf("line %d: unsupported command %q", n.Line, key)
}

func parseSelectorStep(kind string, val *yaml.Node) (Step, error) {
	st := Step{Kind: kind}
	if val.Kind == yaml.ScalarNode {
		st.Value = scalarString(val)
		return st, nil
	}
	if val.Kind != yaml.MappingNode {
		return Step{}, fmt.Errorf("line %d: %s needs text, id or point", val.Line, kind)
	}
	m := mapping(val)
	if t, ok := m["timeout"]; ok {
		st.TimeoutMS, _ = strconv.Atoi(strings.TrimSpace(scalarString(t)))
	}
	if v, ok := m["point"]; ok {
		st.Point = strings.TrimSpace(scalarString(v))
		return st, nil
	}
	if v, ok := m["id"]; ok {
		st.Value = strings.TrimSpace(scalarString(v))
		st.ByID = true
		if idx, ok := m["index"]; ok {
			st.Index, _ = strconv.Atoi(strings.TrimSpace(scalarString(idx)))
		}
		return st, nil
	}
	if v, ok := m["text"]; ok {
		st.Value = strings.TrimSpace(scalarString(v))
		if idx, ok := m["index"]; ok {
			st.Index, _ = strconv.Atoi(strings.TrimSpace(scalarString(idx)))
		}
		return st, nil
	}
	return Step{}, fmt.Errorf("line %d: %s needs text, id or point", val.Line, kind)
}

func scalarString(n *yaml.Node) string {
	if n == nil {
		return ""
	}
	if n.Kind == yaml.ScalarNode {
		return n.Value
	}
	return ""
}
