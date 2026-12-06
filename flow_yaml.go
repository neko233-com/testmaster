package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// parseFlowYAML reads the subset of Maestro flow YAML TestMaster records and
// replays: appId header, a steps document, and the common tap/input/assert,
// swipe, scroll, key and screenshot commands.
func parseFlowYAML(data []byte) (flow, error) {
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
			if v, ok := m["steps"]; ok && v.Kind == yaml.SequenceNode {
				steps = append(steps, v.Content...)
			}
			for _, key := range []string{"launchApp", "tapOn", "inputText", "assertVisible", "assertNotVisible", "takeScreenshot", "eraseText", "pressKey", "swipe", "scroll", "back", "waitForAnimationToEnd"} {
				if v, ok := m[key]; ok && len(m) <= 2 {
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
		st, err := parseStepNode(item)
		if err != nil {
			return f, err
		}
		f.Steps = append(f.Steps, st)
	}
	if f.Name == "" {
		f.Name = "Imported flow"
	}
	return f, nil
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
		case stepLaunch, stepBack, stepWait, stepScroll:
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
	case stepBack, stepWait:
		return Step{Kind: key}, nil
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
	if v, ok := m["point"]; ok {
		st.Point = strings.TrimSpace(scalarString(v))
		return st, nil
	}
	if v, ok := m["id"]; ok {
		st.Value = strings.TrimSpace(scalarString(v))
		st.ByID = true
		return st, nil
	}
	if v, ok := m["text"]; ok {
		st.Value = strings.TrimSpace(scalarString(v))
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
