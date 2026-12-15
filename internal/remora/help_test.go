package remora

import (
	"bytes"
	"strings"
	"testing"
)

func TestHelpByTask(t *testing.T) {
	help := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		var result object
		root := rootCommand(&result)
		root.SetOut(&out)
		root.SetErr(&out)
		root.SetArgs(append([]string{}, args...))
		if err := root.Execute(); err != nil || result != nil {
			t.Fatalf("%v: err=%v result=%v", args, err, result)
		}
		return out.String()
	}
	names := func(output string) string {
		var list []string
		for _, line := range strings.Split(output, "\n") {
			if strings.HasPrefix(line, "  ") && !strings.HasPrefix(line, "  remora ") {
				list = append(list, strings.Fields(line)[0])
			}
		}
		return strings.Join(list, " ")
	}
	overview := help()
	for _, arg := range []string{"--help", "-h", "help"} {
		if help(arg) != overview {
			t.Errorf("%s differs from the default help", arg)
		}
	}
	if got := names(overview); got != "tabs open snapshot text click fill press wait scroll screenshot" {
		t.Errorf("unexpected default commands: %s", got)
	}

	all := names(help("help", "all"))
	seen := make(map[string]bool)
	for _, topic := range helpTopics {
		if topic.id != "core" && !strings.Contains(overview, "remora help "+topic.id) {
			t.Errorf("missing topic link: %s", topic.id)
		}
		if got := names(help("help", topic.id)); got != topic.names {
			t.Errorf("topic %s lists %q, want %q", topic.id, got, topic.names)
		}
	}
	for _, name := range strings.Fields(all) {
		if seen[name] {
			t.Errorf("duplicate help entry: %s", name)
		}
		seen[name] = true
	}
	var result object
	for _, cmd := range rootCommand(&result).Commands() {
		if cmd.Name() == "help" {
			continue
		}
		if !seen[cmd.Name()] {
			t.Errorf("command missing from help all: %s", cmd.Name())
		}
		if actual := help("help", cmd.Name()); actual != help(cmd.Name(), "--help") || !strings.Contains(actual, cmd.UseLine()) {
			t.Errorf("incorrect command help for %s: %s", cmd.Name(), actual)
		}
	}
	if got := sessionCommand([]byte(`["help","js"]`), "", "default", -1); got["ok"] != true || got["help"] != help("help", "js") {
		t.Errorf("session help: %v", got)
	}
	if got := sessionCommand([]byte(`["help","automation"]`), "", "default", -1); strings.Contains(got["help"].(string), "  session ") {
		t.Error("session help suggests starting a nested session")
	}
}
