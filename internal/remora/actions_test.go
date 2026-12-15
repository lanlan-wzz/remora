package remora

import (
	"bytes"
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestReferenceBindsWholeBatch(t *testing.T) {
	steps := []step{{Op: "fill", Target: "标签", Value: ""}, {Op: "click", Target: "@431.0A1B2C3D4E.27"}}
	task, err := prepare(steps, "")
	if err != nil || task["tab"] != 431 || steps[1].Ref.Node != 27 || steps[1].Ref.Document != "0A1B2C3D4E" {
		t.Fatalf("%+v %v", task, err)
	}
	wire, _ := json.Marshal(task)
	if !strings.Contains(string(wire), `"value":""`) {
		t.Fatal("Empty field value was lost")
	}
}

func TestRejectInvalidActionsLocally(t *testing.T) {
	for _, tc := range []struct {
		name, tab string
		actions   []step
	}{
		{"tab mismatch", "22", []step{{Op: "click", Target: "@23.0123456789.1"}}},
		{"mixed documents", "", []step{{Op: "click", Target: "@23.AAAAAAAAAA.1"}, {Op: "click", Target: "@23.BBBBBBBBBB.2"}}},
		{"invalid ref", "", []step{{Op: "click", Target: "@unknown"}}},
		{"missing value", "", []step{{Op: "click", Target: "first"}, {Op: "fill", Target: "second"}}},
		{"unknown key", "", []step{{Op: "press", Key: "Typo"}}},
		{"bad timeout", "", []step{{Op: "wait", Text: "OK", Timeout: 30001}}},
		{"empty", "", nil},
		{"too many", "", make([]step, 21)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := prepare(tc.actions, tc.tab); err == nil {
				t.Fatal("invalid batch accepted")
			}
		})
	}
}

func TestInstalledExtension(t *testing.T) {
	t.Setenv("REMORA_HOME", t.TempDir())
	t.Setenv("REMORA_PORT", "41234")
	dir, err := install()
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var extension struct {
		Version   string
		ShortName string `json:"short_name"`
		Icons     map[string]string
		Action    struct {
			Icons map[string]string `json:"default_icon"`
		}
	}
	if err := json.Unmarshal(manifest, &extension); err != nil || extension.Version != Version || extension.ShortName != "Remora" {
		t.Fatal("Wrong extension manifest", extension, err)
	}
	for _, icons := range []map[string]string{extension.Icons, extension.Action.Icons} {
		if len(icons) == 0 {
			t.Fatal("Missing icons")
		}
		for size, name := range icons {
			data, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			icon, err := png.DecodeConfig(bytes.NewReader(data))
			if err != nil || icon.Width != icon.Height || strconv.Itoa(icon.Width) != size {
				t.Fatal(name, icon, err)
			}
		}
	}
}

func TestInstallPreservesPairing(t *testing.T) {
	t.Setenv("REMORA_HOME", t.TempDir())
	t.Setenv("REMORA_PORT", "41234")
	dir, err := install()
	if err != nil {
		t.Fatal(err)
	}
	config, err := loadConfig()
	if err != nil || config.Port != 41234 || config.Key == config.BrowserKey {
		t.Fatal("bad config", err)
	}
	pair, err := os.ReadFile(filepath.Join(dir, "pairing.js"))
	if err != nil || strings.Contains(string(pair), config.Key) || !strings.Contains(string(pair), config.BrowserKey) {
		t.Fatal("wrong pairing file", err)
	}
	if _, err := install(); err != nil {
		t.Fatal(err)
	}
	again, err := loadConfig()
	if err != nil || again != config {
		t.Fatal("pairing changed on reinstall")
	}
}

func TestKeepAliveSettings(t *testing.T) {
	for value, want := range map[string]int64{"0": 0, "always": -1, "2m": 120000, "500ms": 500, "1m30s": 90000} {
		if got, err := keepAliveMillis(value); err != nil || got != want {
			t.Fatalf("%s: got %d, %v", value, got, err)
		}
	}
	for _, value := range []string{"", "-2s", "forever", "23", "1us", "1000h"} {
		if _, err := keepAliveMillis(value); err == nil {
			t.Errorf("accepted invalid duration %q", value)
		}
	}
	// Older installs have no keepAlive field. Updating it must preserve both credentials.
	home := t.TempDir()
	t.Setenv("REMORA_HOME", home)
	if err := os.WriteFile(filepath.Join(home, "config.json"), []byte(`{"port":41234,"key":"cli","browserKey":"extension"}`), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := loadConfig()
	if err != nil || c.KeepAlive != defaultKeepAlive {
		t.Fatal(c, err)
	}
	if _, err := configure("invalid", true, -1); err == nil {
		t.Fatal("expected invalid setting")
	}
	if after, err := loadConfig(); err != nil || after != c {
		t.Fatal("invalid setting changed config")
	}
}
