package main

import (
	"bytes"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

//go:embed extension/*.js extension/manifest.json extension/icon*.png skills/remora
var assets embed.FS

func skill(args []string, base string, force bool) (object, error) {
	const src = "skills/remora/"
	if len(args) == 0 && base == "" && !force {
		markdown, _ := assets.ReadFile(src + "SKILL.md")
		return object{"ok": true, "markdown": string(markdown)}, nil
	}
	if len(args) == 0 || args[0] != "install" {
		return nil, errors.New("Use remora skill or remora skill install")
	}
	if base == "" {
		home := os.Getenv("CODEX_HOME")
		if home == "" {
			user, err := os.UserHomeDir()
			if err != nil {
				return nil, err
			}
			home = filepath.Join(user, ".codex")
		}
		base = filepath.Join(home, "skills")
	}
	dir := filepath.Join(base, "remora")
	updates := map[string][]byte{}
	for _, name := range []string{"SKILL.md", "agents/openai.yaml", "assets/remora.svg", "assets/remora.png"} {
		path := filepath.Join(dir, name)
		data, err := assets.ReadFile(src + name)
		if err != nil {
			return nil, err
		}
		existing, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		if bytes.Equal(existing, data) {
			continue
		}
		if err == nil && !force {
			return nil, fmt.Errorf("Existing file differs at %s. Compare it before using --force", path)
		}
		updates[path] = data
	}
	for path, data := range updates {
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(path, data, 0644); err != nil {
			return nil, err
		}
	}
	return object{"ok": true, "path": dir, "installed": len(updates) > 0}, nil
}

type config struct {
	Port       int    `json:"port"`
	Key        string `json:"key"`
	BrowserKey string `json:"browserKey"`
	KeepAlive  string `json:"keepAlive"`
	AutoWait   int    `json:"autoWait,omitempty"`
}

const defaultKeepAlive = "2m"

func keepAliveMillis(value string) (int64, error) {
	if value == "always" {
		return -1, nil
	}
	d, err := time.ParseDuration(value)
	// Chrome timers take a signed 32-bit millisecond delay.
	if err != nil || d < 0 || d%time.Millisecond != 0 || d.Milliseconds() > 1<<31-1 {
		return 0, errors.New("Use 0, always, or a duration in whole milliseconds up to 2147483647ms (e.g. 2m)")
	}
	return d.Milliseconds(), nil
}

func homeDir() (string, error) {
	if dir := os.Getenv("REMORA_HOME"); dir != "" {
		return filepath.Abs(dir)
	}
	dir, err := os.UserHomeDir()
	return filepath.Join(dir, ".remora"), err
}

func loadConfig() (config, error) {
	c := config{KeepAlive: defaultKeepAlive}
	home, err := homeDir()
	if err != nil {
		return c, err
	}
	b, err := os.ReadFile(filepath.Join(home, "config.json"))
	if errors.Is(err, os.ErrNotExist) {
		return c, errors.New("Run remora setup first")
	}
	if err != nil {
		return c, err
	}
	if json.Unmarshal(b, &c) != nil || c.Port < 1024 || c.Port > 65535 || c.Key == "" || c.BrowserKey == "" || c.AutoWait < 0 || c.AutoWait > 30000 {
		return c, errors.New("Invalid remora config")
	}
	return c, nil
}

func install() (string, error) {
	home, err := homeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, "extension")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	configFile := filepath.Join(home, "config.json")
	if _, err := os.Stat(configFile); errors.Is(err, os.ErrNotExist) {
		port := 43127
		if v := os.Getenv("REMORA_PORT"); v != "" {
			port, err = strconv.Atoi(v)
			if err != nil || port < 1024 || port > 65535 {
				return "", errors.New("Invalid REMORA_PORT")
			}
		}
		secret := make([]byte, 64)
		if _, err := rand.Read(secret); err != nil {
			return "", err
		}
		data, _ := json.Marshal(config{Port: port, Key: hex.EncodeToString(secret[:32]), BrowserKey: hex.EncodeToString(secret[32:]), KeepAlive: defaultKeepAlive})
		if err := os.WriteFile(configFile, data, 0600); err != nil {
			return "", err
		}
	}
	c, err := loadConfig()
	if err != nil {
		return "", err
	}
	files, _ := assets.ReadDir("extension")
	for _, f := range files {
		b, err := assets.ReadFile("extension/" + f.Name())
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(dir, f.Name()), b, 0600); err != nil {
			return "", err
		}
	}
	pair, _ := json.Marshal(object{"port": c.Port, "key": c.BrowserKey})
	return dir, os.WriteFile(filepath.Join(dir, "pairing.js"), append([]byte("export default "), pair...), 0600)
}

func (c config) addr() string { return "127.0.0.1:" + strconv.Itoa(c.Port) }

func request(route string, payload object) (object, error) {
	c, err := loadConfig()
	if err != nil {
		return nil, err
	}
	if route == "run" {
		ms, err := keepAliveMillis(c.KeepAlive)
		if err != nil {
			return nil, err
		}
		payload["keepAliveMs"] = ms
		wait, specified := payload["autoWait"].(int)
		if !specified {
			wait = c.AutoWait
		}
		delete(payload, "autoWait")
		steps, _ := payload["actions"].([]step)
		for i := range steps {
			if steps[i].AutoWait == 0 && steps[i].canAutoWait() {
				steps[i].AutoWait = wait
			}
		}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest("POST", "http://"+c.addr()+"/"+route, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Key)
	req.Close = route == "stop"
	client := http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if route == "run" {
		budget, _ := payload["budgetMs"].(int)
		client.Timeout = relayTimeout(budget) + 5*time.Second
	}
	response, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return nil, fmt.Errorf("Local service rejected request: %s", response.Status)
	}
	var result object
	err = json.NewDecoder(response.Body).Decode(&result)
	if err == nil && route == "stop" {
		// Older relays flushed the JSON before closing the listener and could exit mid-chunk.
		// Wait for the end of the response or disconnect once the acknowledgement is valid.
		_, _ = io.Copy(io.Discard, response.Body)
	}
	if err == nil && route == "status" {
		result["cliVersion"] = version
		result["keepAlive"] = c.KeepAlive
		result["autoWait"] = c.AutoWait
		if result["serviceVersion"] != version {
			result["next"] = "Run remora setup --reload"
		}
	}
	return result, err
}

func debuggerStatus() (object, error) {
	state, err := request("status", nil)
	if err != nil || state["connected"] != true || state["extensionVersion"] != version {
		return state, err
	}
	info, err := request("run", object{"op": "debuggerStatus"})
	if err != nil || info["ok"] != true {
		return info, err
	}
	state["debugger"] = info["debugger"]
	return state, nil
}

func reloadExtension() (object, error) {
	state, err := request("status", nil)
	if err != nil {
		return nil, err
	}
	if state["canReload"] != true {
		return nil, errors.New("Reload Remora in chrome://extensions, then check remora status")
	}
	previous := state["connection"]
	reply, err := request("run", object{"op": "reloadExtension"})
	if err != nil || reply["ok"] != true {
		return reply, err
	}
	for range 50 {
		time.Sleep(200 * time.Millisecond)
		state, err = request("status", nil)
		if err != nil {
			return nil, err
		}
		if state["connected"] == true && state["connection"] != previous && state["extensionVersion"] == version {
			return state, nil
		}
	}
	return nil, errors.New("Extension did not reconnect with the expected version. Check remora status")
}

func configure(value string, change bool, wait int) (object, error) {
	c, err := loadConfig()
	if err != nil {
		return nil, err
	}
	if !change && wait < 0 {
		return object{"ok": true, "keepAlive": c.KeepAlive, "autoWait": c.AutoWait}, nil
	}
	if change {
		if _, err := keepAliveMillis(value); err != nil {
			return nil, err
		}
		c.KeepAlive = value
	}
	if wait >= 0 {
		c.AutoWait = wait
	}
	home, err := homeDir()
	if err != nil {
		return nil, err
	}
	data, _ := json.Marshal(c)
	if err := os.WriteFile(filepath.Join(home, "config.json"), data, 0600); err != nil {
		return nil, err
	}
	// Apply to already attached tabs too, without restarting the relay or Chrome.
	state, err := debuggerStatus()
	if errors.Is(err, connectionRefused) {
		return object{"ok": true, "keepAlive": c.KeepAlive, "autoWait": c.AutoWait, "connected": false}, nil
	}
	return state, err
}

func start() (object, error) {
	result, err := request("status", nil)
	if !errors.Is(err, connectionRefused) {
		return result, err
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	home, err := homeDir()
	if err != nil {
		return nil, err
	}
	logPath := filepath.Join(home, "relay.log")
	mode := os.O_CREATE | os.O_APPEND | os.O_WRONLY
	if info, err := os.Stat(logPath); err == nil && info.Size() >= 1<<20 {
		mode = os.O_CREATE | os.O_TRUNC | os.O_WRONLY
	}
	log, err := os.OpenFile(logPath, mode, 0600)
	if err != nil {
		return nil, err
	}
	defer log.Close()
	child := exec.Command(exe, "_serve")
	child.Stderr = log
	detach(child)
	pipe, err := child.StdoutPipe()
	if err != nil {
		return nil, err
	}
	defer pipe.Close()
	if err := child.Start(); err != nil {
		return nil, err
	}
	defer child.Process.Release()
	// The child reports readiness only after binding the loopback listener.
	timer := time.AfterFunc(5*time.Second, func() { pipe.Close() })
	err = json.NewDecoder(pipe).Decode(&result)
	if !timer.Stop() && err != nil {
		child.Process.Kill()
		return nil, fmt.Errorf("Service startup timed out. Check %s", logPath)
	}
	if err != nil {
		return nil, fmt.Errorf("Service startup failed. Check %s: %w", logPath, err)
	}
	return result, nil
}

func setup(reload bool) (object, error) {
	dir, err := install()
	if err != nil {
		return nil, err
	}
	status, err := start()
	if err != nil {
		return nil, err
	}
	if reload && status["ok"] == true {
		if status["serviceVersion"] != version {
			if _, err = request("stop", nil); err != nil {
				return nil, err
			}
			status, err = start()
			if err != nil || status["ok"] != true {
				return status, err
			}
		}
		for i := 0; i < 50 && status["connected"] != true; i++ {
			time.Sleep(200 * time.Millisecond)
			status, err = request("status", nil)
			if err != nil {
				return nil, err
			}
		}
		if status["canReload"] != true {
			return nil, fmt.Errorf("Extension installed at %s. Enable or reload Remora in chrome://extensions", dir)
		}
		status, err = reloadExtension()
		if err != nil || status["ok"] != true {
			return status, err
		}
		status["extension"] = dir
		return status, nil
	}
	status["extension"] = dir
	if os.Getenv("WSL_DISTRO_NAME") != "" {
		if out, err := exec.Command("wslpath", "-w", dir).Output(); err == nil {
			status["windowsPath"] = strings.TrimSpace(string(out))
		}
	}
	if status["canReload"] == true {
		status["next"] = "Run remora reload-extension to load the installed files"
	} else if status["connected"] == true {
		status["next"] = "Reload Remora in chrome://extensions"
	} else {
		status["next"] = "Load or reload Remora in chrome://extensions, then check remora status"
	}
	return status, nil
}
