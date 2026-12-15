package remora

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

type ref struct {
	Document string `json:"document"`
	Node     int    `json:"node"`
}

type step struct {
	Op            string  `json:"op"`
	Target        string  `json:"target,omitempty"`
	Value         any     `json:"value,omitempty"`
	Key           string  `json:"key,omitempty"`
	Text          string  `json:"text,omitempty"`
	JS            string  `json:"js,omitempty"`
	Limit         int     `json:"limit,omitempty"`
	Offset        int     `json:"offset,omitempty"`
	Filter        string  `json:"filter,omitempty"`
	Timeout       int     `json:"timeout,omitempty"`
	AutoWait      int     `json:"autoWait,omitempty"`
	Compact       bool    `json:"compact,omitempty"`
	FullPage      bool    `json:"fullPage,omitempty"`
	Within        string  `json:"within,omitempty"`
	Context       string  `json:"context,omitempty"`
	SharedContext bool    `json:"sharedContext,omitempty"`
	Attrs         bool    `json:"attrs,omitempty"`
	Verify        *string `json:"verify,omitempty"`
	State         string  `json:"state,omitempty"`
	URL           string  `json:"url,omitempty"`
	Exact         bool    `json:"exact,omitempty"`
	Idle          int     `json:"idle,omitempty"`
	DeltaX        float64 `json:"deltaX,omitempty"`
	Ref           *ref    `json:"ref,omitempty"`
	KeyCode       int     `json:"keyCode,omitempty"`
	Modifiers     int     `json:"modifiers,omitempty"`
}

func (s step) canAutoWait() bool {
	switch s.Op {
	case "click", "fill", "select", "hover", "focus", "check", "uncheck", "upload":
		return true
	case "press":
		return s.Target != "" || s.Ref != nil
	}
	return false
}

var reference = regexp.MustCompile(`^@([0-9]+)\.([a-fA-F0-9]{10})\.([0-9]+)$`)
var targetName = regexp.MustCompile(`^[\p{L}_][\p{L}\p{N}_-]{0,63}$`)
var scopeName = regexp.MustCompile(`^[\p{L}\p{N}_][\p{L}\p{N}_.-]{0,95}$`)
var keys = map[string]int{
	"Enter": 13, "Tab": 9, "Escape": 27, "Backspace": 8, "Delete": 46, "Space": 32,
	"ArrowLeft": 37, "ArrowUp": 38, "ArrowRight": 39, "ArrowDown": 40, "Home": 36, "End": 35,
	"PageUp": 33, "PageDown": 34,
}
var modifiers = map[string]int{"alt": 1, "control": 2, "ctrl": 2, "meta": 4, "shift": 8}

func setTab(task object, tab string) error {
	if tab == "" {
		return nil
	}
	if targetName.MatchString(tab) {
		task["binding"] = tab
		return nil
	}
	id, err := strconv.Atoi(tab)
	if err != nil || id < 0 {
		return errors.New("Invalid --tab id or name")
	}
	task["tab"] = id
	return nil
}

// Validate the entire batch before sending the first action. A ref binds the
// whole batch to a tab, even when it appears after a name-based locator.
func prepare(steps []step, tabID string) (object, error) {
	if len(steps) == 0 || len(steps) > 20 {
		return nil, errors.New("Expected 1–20 steps")
	}
	task := object{"actions": steps}
	if err := setTab(task, tabID); err != nil {
		return nil, err
	}
	var document string
	var jsWait bool
	budget := 50000
	for i := range steps {
		s := &steps[i]
		if s.Ref != nil || s.KeyCode != 0 || s.Modifiers != 0 {
			return nil, fmt.Errorf("Step %d: use target for a ref and key for a key name", i+1)
		}
		if s.AutoWait != 0 && (s.AutoWait < 0 || s.AutoWait > 30000 || !s.canAutoWait()) {
			return nil, fmt.Errorf("Step %d: autoWait needs a targeted input action and 0–30000 ms", i+1)
		}
		if s.Compact && s.Op != "snapshot" {
			return nil, fmt.Errorf("Step %d: compact only applies to snapshot", i+1)
		}
		if s.FullPage && s.Op != "screenshot" {
			return nil, fmt.Errorf("Step %d: fullPage only applies to screenshot", i+1)
		}
		isRef := strings.HasPrefix(s.Target, "@")
		if s.Within != "" && s.Op != "snapshot" {
			s.Within = strings.TrimSpace(strings.TrimPrefix(s.Within, "css="))
			if s.Op != "click" || s.Verify == nil || !isRef || s.Within == "" {
				return nil, fmt.Errorf("Step %d: within needs a snapshot or a verified click on a ref with a row selector", i+1)
			}
		}
		if s.Context != "" {
			s.Context = strings.TrimSpace(strings.TrimPrefix(s.Context, "css="))
			if s.Op != "snapshot" || s.Context == "" || s.Limit > 100 {
				return nil, fmt.Errorf("Step %d: use snapshot --context with a row selector and a limit up to 100", i+1)
			}
		}
		if s.SharedContext {
			if s.Context == "" {
				return nil, fmt.Errorf("Step %d: --shared-context requires --context with a row selector", i+1)
			}
			s.Compact = true
		}
		if s.Attrs && (s.Op != "snapshot" || s.Limit > 100) {
			return nil, fmt.Errorf("Step %d: use snapshot --attrs with a limit up to 100", i+1)
		}
		if s.Verify != nil {
			selector := strings.TrimSpace(strings.TrimPrefix(*s.Verify, "css="))
			if s.Op != "click" || selector == "" || !(isRef || strings.HasPrefix(s.Target, "css=") || strings.HasPrefix(s.Target, "testid=")) {
				return nil, fmt.Errorf("Step %d: verify needs a click with a fresh @ref or stable css= or testid= target and a CSS state selector", i+1)
			}
			if s.Timeout < 0 || s.Timeout > 30000 {
				return nil, fmt.Errorf("Step %d: verify timeout must be up to 30000 ms", i+1)
			}
			s.Verify = &selector
		}
		if s.JS != "" && s.Op != "wait" {
			return nil, fmt.Errorf("Step %d: js only applies to wait", i+1)
		}
		switch s.Op {
		case "fill", "select":
			if _, ok := s.Value.(string); !ok {
				return nil, fmt.Errorf("Step %d: %s needs a string value", i+1, s.Op)
			}
		case "click", "hover", "focus", "upload", "check", "uncheck":
		case "press":
			parts := strings.Split(s.Key, "+")
			for _, name := range parts[:len(parts)-1] {
				bit := modifiers[strings.ToLower(name)]
				if bit == 0 || s.Modifiers&bit != 0 {
					return nil, fmt.Errorf("Unsupported or duplicate modifier %q", name)
				}
				s.Modifiers |= bit
			}
			s.Key = parts[len(parts)-1]
			s.KeyCode = keys[s.Key]
			if s.Modifiers != 0 && len(s.Key) == 1 {
				s.Key = strings.ToLower(s.Key)
				if s.Key[0] >= 'a' && s.Key[0] <= 'z' {
					s.KeyCode = int(s.Key[0] - 'a' + 'A')
				}
			}
			if s.KeyCode == 0 {
				return nil, fmt.Errorf("Unsupported key %q", s.Key)
			}
			if s.Target == "" {
				continue
			}
		case "scroll":
			if _, ok := s.Value.(float64); !ok {
				return nil, errors.New("scroll needs a pixel count")
			}
			if s.Target == "" {
				continue
			}
		case "wait":
			if s.JS != "" {
				if strings.TrimSpace(s.JS) == "" || s.Text != "" || s.Target != "" || s.URL != "" || s.State != "" || s.Exact || s.Idle != 0 {
					return nil, errors.New("Use wait --js with one JavaScript expression and no other condition")
				}
				if s.Timeout < 0 || s.Timeout > 120000 {
					return nil, errors.New("wait --js timeout must be up to 120000 ms")
				}
				jsWait = true
				budget = max(budget, s.Timeout+20000)
				continue
			}
			if s.Timeout < 0 || s.Timeout > 30000 {
				return nil, errors.New("wait timeout must be up to 30000 ms")
			}
			if s.Idle != 0 {
				if s.Idle < 100 || s.Idle > 10000 || s.Text != "" || s.Target != "" || s.URL != "" || s.State != "" || s.Exact {
					return nil, errors.New("Use wait --idle 100–10000 without another condition")
				}
				continue
			}
			if s.URL != "" {
				if s.Text != "" || s.Target != "" || s.State != "" {
					return nil, errors.New("Use wait --url alone with optional --exact")
				}
				continue
			}
			if s.Exact || (s.Text == "") == (s.Target == "") {
				return nil, errors.New("wait needs either text or a target, or --url with optional --exact")
			}
			switch s.State {
			case "":
			case "visible", "hidden", "attached", "detached", "enabled":
				if s.Target == "" {
					return nil, errors.New("wait --state requires --target")
				}
			default:
				return nil, errors.New("Unknown wait state. Use visible, hidden, attached, detached or enabled")
			}
			if s.Target == "" {
				continue
			}
		case "snapshot", "text", "html":
			if s.Limit < 0 || s.Limit > 50000 || s.Offset < 0 {
				return nil, errors.New("Use a non-negative offset and a limit up to 50000")
			}
			if s.Op == "snapshot" || s.Target == "" {
				continue
			}
		case "screenshot":
			if s.Target == "" {
				continue
			}
		default:
			return nil, fmt.Errorf("Unknown action %q", s.Op)
		}
		if strings.TrimSpace(s.Target) == "" {
			return nil, fmt.Errorf("Step %d: %s needs a target", i+1, s.Op)
		}
		if !isRef {
			continue
		}
		m := reference.FindStringSubmatch(s.Target)
		if m == nil {
			return nil, errors.New("Invalid ref. Use a ref from remora snapshot")
		}
		id, err := strconv.Atoi(m[1])
		if err != nil {
			return nil, errors.New("Invalid tab in ref")
		}
		if current, ok := task["tab"]; ok && current != id {
			return nil, errors.New("Ref and tab refer to different tabs")
		}
		if document != "" && document != m[2] {
			return nil, errors.New("Refs refer to different documents")
		}
		node, err := strconv.Atoi(m[3])
		if err != nil {
			return nil, errors.New("Invalid node in ref")
		}
		task["tab"] = id
		document = m[2]
		s.Ref = &ref{Document: document, Node: node}
		s.Target = ""
	}
	if jsWait && tabID == "" && document == "" {
		return nil, errors.New("Select a tab with --tab ID/NAME for wait --js")
	}
	if budget > 50000 {
		task["budgetMs"] = budget
	}
	return task, nil
}
