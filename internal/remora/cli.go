package remora

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

type object map[string]any

const Version = "0.12.5"

func failure(err error) object {
	if errors.Is(err, connectionRefused) {
		err = errors.New("Service offline. Run remora start")
	}
	return object{"ok": false, "error": err.Error()}
}

func Main() {
	if len(os.Args) == 2 && os.Args[1] == "_serve" {
		if err := serve(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			json.NewEncoder(os.Stdout).Encode(failure(err))
			os.Exit(1)
		}
		return
	}
	var result object
	if err := rootCommand(&result).Execute(); err != nil {
		result = failure(err)
	}
	if result != nil {
		out := json.NewEncoder(os.Stdout)
		out.SetEscapeHTML(false)
		out.Encode(result)
		if result["ok"] != true {
			os.Exit(1)
		}
	}
}

func rootCommand(result *object) *cobra.Command {
	root := commands(result, -1)
	session := &cobra.Command{
		Use: "session", Short: "Keep one CLI process open. Read one JSON array of arguments per line",
		Args: cobra.NoArgs, Example: `  remora session --tab 123
  ["snapshot","--filter","查询"]
  ["click","查询","--wait","结果"]
  ["text"]`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			tab, _ := cmd.Flags().GetString("tab")
			wait, _ := cmd.Flags().GetInt("auto-wait")
			if cmd.Flags().Changed("auto-wait") && (wait < 0 || wait > 30000) {
				return errors.New("Use --auto-wait 0–30000")
			}
			scope, _ := cmd.Flags().GetString("scope")
			return runSession(cmd.InOrStdin(), cmd.OutOrStdout(), tab, scope, wait)
		},
	}
	session.Flags().Int("auto-wait", -1, "Default target wait in ms (0–30000). Omit to use config")
	root.AddCommand(session)
	return root
}

func commands(result *object, sessionWait int) *cobra.Command {
	root := &cobra.Command{Use: "remora", Short: "Let AI drive the Chrome you already use. One JSON result per command.",
		Version: Version, SilenceUsage: true, SilenceErrors: true}
	root.CompletionOptions.DisableDefaultCmd = true
	root.PersistentFlags().StringP("tab", "t", os.Getenv("REMORA_TAB"), "Tab ID or name (default REMORA_TAB). Only UI actions fall back to the active tab")
	scope := os.Getenv("REMORA_SCOPE")
	if scope == "" {
		scope = os.Getenv("CODEX_THREAD_ID")
	}
	if scope == "" {
		scope = "default"
	}
	root.PersistentFlags().String("scope", scope, "Tab name namespace (REMORA_SCOPE, CODEX_THREAD_ID, or default)")
	root.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		name, _ := cmd.Flags().GetString("scope")
		if !scopeName.MatchString(name) {
			return errors.New("Use --scope with 1–96 letters, digits, underscores, dots or hyphens, starting with a letter, digit or underscore")
		}
		return nil
	}
	add := func(use, desc string, min, max int) *cobra.Command {
		c := &cobra.Command{Use: use, Short: desc, Args: cobra.RangeArgs(min, max), RunE: func(cmd *cobra.Command, args []string) error {
			data, err := execute(cmd, args, sessionWait)
			*result = data
			return err
		}}
		root.AddCommand(c)
		return c
	}
	add("setup", "Install paired extension files and start the local service", 0, 0).
		Flags().Bool("reload", false, "Restart an outdated service and reload the paired Chrome extension")
	add("reload-extension", "Reload Remora from disk in Chrome and wait for reconnection", 0, 0)
	add("start", "Start the local service", 0, 0)
	add("status", "Check the Chrome connection", 0, 0)
	add("stop", "Stop the local service", 0, 0)
	configCmd := add("config", "Show or set debugger retention and automatic input waits", 0, 0)
	configCmd.Flags().String("keep-alive", "", "0 to detach after each command, a duration (default 2m), or always")
	configCmd.Flags().Int("auto-wait", 0, "Default target wait in ms (0–30000)")
	add("detach", "Release the debugger for --tab ID/NAME or --all without stopping the service", 0, 0).
		Flags().Bool("all", false, "Release all debugger connections last used in this scope")
	add("tabs", "List web tabs, omitting query strings and fragments", 0, 0).
		Flags().String("filter", "", "Match part of a title or visible URL")
	add("bind <name>", "Name a tab for --tab NAME. Defaults to the active tab", 1, 1)
	add("unbind <name>", "Remove a tab name without closing the page", 1, 1)
	add("targets", "List named tabs for the current connection", 0, 0)
	add("close", "Close one web tab. Requires an explicit --tab ID/NAME", 0, 0)
	add("frames", "List frame IDs, names and origins for --tab", 0, 0)
	add("perf", "Read page load, rendering and resource metrics for --tab", 0, 0)
	scripts := add("scripts", "List JavaScript already parsed in the main page of --tab", 0, 0)
	scripts.Flags().Int("offset", 0, "Skip this many matching scripts")
	search := add("search <text>", "Find literal, case-sensitive text in loaded JavaScript for --tab", 1, 1)
	source := add("source <id>", "Read loaded JavaScript by ID from scripts or search, without fetching it again", 1, 1)
	source.Flags().String("output", "", "Save the complete UTF-8 source to a new local file (up to 16 MiB)")
	source.Flags().String("compare", "", "Compare the loaded UTF-8 source with a local build file by SHA-256")
	source.Flags().Int("max-bytes", 16384, "Maximum source preview bytes (1–1048576)")
	source.MarkFlagsMutuallyExclusive("output", "compare", "max-bytes")
	js := add("eval <expression>", "Run a trusted JavaScript expression in --tab and await its result. Use - for stdin", 1, 1)
	js.Flags().Int("timeout", 10000, "Timeout in milliseconds (1–30000)")
	js.Flags().Int("max-bytes", 16384, "Maximum serialized result bytes (1–1048576)")
	download := add("download <url> <file>", "Save a same-origin response from --tab to a new local file (up to 16 MiB)", 2, 2)
	download.Flags().Int("timeout", 30000, "Timeout in milliseconds (1–30000)")
	add("watch [start|status|clear|stop]", "Manage in-memory network and error recording for --tab", 0, 1).
		Flags().Bool("sse", false, "With start, count SSE event types on new streams without storing messages")
	route := add("route [status|set URL|clear]", "Temporarily override a custom X- header on matching fetch/XHR requests from --tab", 0, 2)
	route.Flags().String("header", "", "Non-secret routing header, e.g. 'X-Service-Group: staging'")
	route.Flags().Duration("ttl", 15*time.Minute, "Rule lifetime (1s–24h), also cleared on debugger detach")
	route.Example = "  remora route set https://api.example.com/chat --header 'X-Service-Group: staging' --tab app\n  remora route clear --tab app"
	network := add("network [id]", "List recorded requests or inspect one by ID for --tab", 0, 1)
	network.Flags().Bool("sse", false, "Only list streams recorded with watch start --sse")
	network.Flags().Bool("failed", false, "Only network failures and HTTP status 400 or higher")
	network.Flags().String("method", "", "Filter by HTTP method, e.g. POST")
	network.Flags().Int("status", 0, "Filter by HTTP status code (100–599)")
	network.Flags().String("type", "", "Filter by Chrome resource type, e.g. Fetch, XHR or Document")
	network.Flags().Bool("body", false, "Include the same-origin text response for one request ID")
	errs := add("errors", "List console warnings, errors, exceptions and failed requests for --tab", 0, 0)
	for _, c := range []*cobra.Command{network, errs, scripts, search} {
		c.Flags().Int("limit", 20, "Maximum number of entries (1–200)")
		c.Flags().String("filter", "", "Filter by URL or message substring")
	}
	api := add("request <url>", "Fetch a same-origin URL using the session of --tab ID/NAME", 1, 1)
	api.Flags().StringP("method", "X", "", "GET (default), HEAD, POST (default with --json), PUT, PATCH or DELETE")
	api.Flags().String("json", "", "Send a JSON body. Use - for stdin")
	api.Flags().Int("timeout", 10000, "Timeout in milliseconds (1–30000)")
	for _, c := range []*cobra.Command{network, api} {
		c.Flags().Int("max-bytes", 16384, "Maximum response body bytes (1–1048576)")
	}
	for _, nav := range []*cobra.Command{
		add("open <url>", "Open an HTTP(S) page in a background tab", 1, 1),
		add("goto <url>", "Navigate --tab to an HTTP(S) URL", 1, 1),
		add("reload", "Reload --tab", 0, 0),
		add("back", "Go back in the history of --tab", 0, 0),
		add("forward", "Go forward in the history of --tab", 0, 0),
	} {
		nav.Flags().String("wait", "", "Wait for text on the destination page")
		nav.Flags().Int("timeout", 10000, "Navigation and text wait timeout in milliseconds (1–30000)")
		nav.Flags().Bool("snapshot", false, "Return controls on the destination page")
	}
	snap := add("snapshot", "List controls, names and actionable refs", 0, 0)
	snap.Flags().Int("limit", 40, "Maximum controls")
	snap.Flags().Int("offset", 0, "Skip this many matching controls")
	snap.Flags().String("filter", "", "Match part of a control name or role")
	snap.Flags().Bool("text", false, "Include page text")
	snap.Flags().String("within", "", "Only list controls inside a unique CSS selector, e.g. css=[role=dialog]")
	snap.Flags().String("context", "", "Include the nearest matching row's IDs, short text and links per control, e.g. article or tr (limit up to 100)")
	snap.Flags().Bool("shared-context", false, "With --context, return compact controls whose ctx indexes the shared contexts array")
	snap.Flags().Bool("attrs", false, "Include class, title, aria-pressed and data-testid on controls (limit up to 100)")
	for _, c := range []*cobra.Command{
		add("text", "Read rendered text from the page or one element", 0, 0),
		add("html", "Read outer HTML from the page or one element. May contain private data", 0, 0),
	} {
		c.Flags().Int("limit", 4000, "Maximum characters")
		c.Flags().Int("offset", 0, "Skip this many Unicode characters")
		c.Flags().String("target", "", "Read just one matching element")
	}
	shot := add("screenshot <file>", "Save the viewport, full page or one element as a new PNG", 1, 1)
	shot.Flags().Bool("full-page", false, "Capture the full document, including content outside the viewport")
	shot.Flags().String("target", "", "Crop to a single element using a locator or snapshot ref")
	shot.MarkFlagsMutuallyExclusive("full-page", "target")
	wait := add("wait [text]", "Wait for page text, an element, a URL, network idle or a JavaScript condition", 0, 1)
	wait.Flags().String("js", "", "Poll a trusted read-only JavaScript expression in --tab until truthy. Use - for stdin")
	wait.Flags().String("target", "", "Wait for a single matching element")
	wait.Flags().String("state", "", "Element state: enabled (default), visible, hidden, attached or detached")
	wait.Flags().String("url", "", "Wait for the URL to contain this string, including query or fragment")
	wait.Flags().Bool("exact", false, "Match the entire URL with --url")
	wait.Flags().Int("idle", 0, "Wait for this many quiet milliseconds after watch start (100–10000)")
	wait.Flags().Int("timeout", 10000, "Timeout in milliseconds (1–30000, up to 120000 with --js)")
	wait.Flags().Bool("snapshot", false, "Include controls after waiting")
	scroll := add("scroll <pixels>", "Scroll vertically. Use scroll --tab 123 -- -500 to scroll up", 1, 1)
	scroll.Flags().String("target", "", "Scroll over a specific element")
	scroll.Flags().Float64("x", 0, "Horizontal scroll in pixels")
	for _, cmd := range []*cobra.Command{
		add("hover <target>", "Move the mouse over one element", 1, 1),
		add("focus <target>", "Focus one control without clicking", 1, 1),
		add("click <target>", "Click one control", 1, 1),
		add("check <target>", "Check a checkbox or switch unless already checked", 1, 1),
		add("uncheck <target>", "Clear a checkbox or switch unless already unchecked", 1, 1),
		add("fill <target> <value>", "Replace field text. Use - for stdin", 2, 2),
		add("upload <target> <file> [files...]", "Select local files in a file input on --tab (up to 16 MiB total)", 2, math.MaxInt),
		add("select <target> <option>", "Choose a native select option by value or exact label", 2, 2),
		add("press <key> [target]", "Press a key, e.g. Enter, PageUp, Shift+Tab, Control+Enter or Meta+a", 1, 2),
		scroll,
		add("run <json>", "Run an array of actions. Use - for stdin", 1, 1),
	} {
		cmd.Flags().String("wait", "", "Wait for visible text after the action")
		cmd.Flags().Bool("snapshot", false, "Return updated controls")
		cmd.Long = cmd.Short + ". Targets accept a snapshot ref, exact accessible name, role=button:Search, css=#q, testid=, label=, placeholder= or text=."
		if cmd.Name() == "run" {
			cmd.Flags().Bool("results", false, "Return an ordered array of step results instead of merging them")
			cmd.Long += "\nFor click, verify is a CSS selector for the desired state of the control. Skip if already matched, otherwise click once and wait. A ref tracks the original node only. Add within to check its row before and after clicking. Use a unique css= or testid= target if the page replaces it."
			cmd.Example = `  remora run --tab 123 --results '[{"op":"click","target":"@123.abcdef0123.57","verify":"[aria-pressed=false]"}]'
  remora run --tab 123 --results '[{"op":"click","target":"css=[data-id=\"42\"] button","verify":"[aria-pressed=false]","timeout":5000}]'
  remora run --tab 123 --snapshot - <<'JSON'
  [
    {"op":"fill","target":"搜索","value":"自行车"},
    {"op":"click","target":"role=button:查询"},
    {"op":"wait","text":"查询结果","timeout":5000}
  ]
JSON`
		}
	}
	for _, c := range root.Commands() {
		if c == snap || c.Flags().Lookup("snapshot") != nil {
			c.Flags().Bool("compact", false, "Return a snapshot as [node,role,name,states?] rows sharing refPrefix")
		}
		switch c.Name() {
		case "click", "fill", "select", "hover", "focus", "press", "run", "check", "uncheck", "upload":
			c.Flags().Int("auto-wait", 0, "Wait up to this many ms for each input target before acting once (0–30000)")
		}
		switch c.Name() {
		case "snapshot", "text", "html", "screenshot", "wait", "scroll", "hover", "focus", "click", "check", "uncheck", "fill", "select", "press", "upload", "eval", "run":
			c.Flags().String("frame", "", "Use a same-origin iframe ID or unique name from remora frames")
		}
	}
	configureHelp(root)
	return root
}

func input(cmd *cobra.Command, arg string) (string, error) {
	if arg != "-" {
		return arg, nil
	}
	b, err := io.ReadAll(cmd.InOrStdin())
	return string(b), err
}

func runBrowser(cmd *cobra.Command, task object) (object, error) {
	task["scope"], _ = cmd.Flags().GetString("scope")
	return request("run", task)
}

func runBrowserToFile(cmd *cobra.Command, task object, dest string) (object, error) {
	// Skip the transfer if the path is taken. saveBinary still uses O_EXCL at creation.
	if _, err := os.Lstat(dest); err == nil {
		return nil, errors.New("Destination already exists. Choose a new file")
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	result, err := runBrowser(cmd, task)
	if err != nil || result["ok"] != true {
		return result, err
	}
	return saveBinary(result, dest)
}

func execute(cmd *cobra.Command, args []string, sessionWait int) (object, error) {
	op := cmd.Name()
	flags := cmd.Flags()
	s := step{Op: op}
	var steps []step
	var openURL string
	tab, _ := flags.GetString("tab")
	frame, _ := flags.GetString("frame")
	if flags.Changed("frame") && strings.TrimSpace(frame) == "" {
		return nil, errors.New("Use a frame ID or name from remora frames")
	}
	switch op {
	case "setup":
		reload, _ := flags.GetBool("reload")
		return setup(reload)
	case "reload-extension":
		return reloadExtension()
	case "start":
		return start()
	case "status":
		state, err := debuggerStatus()
		if err == nil {
			state["scope"], _ = flags.GetString("scope")
		}
		return state, err
	case "stop":
		return request(op, nil)
	case "config":
		value, _ := flags.GetString("keep-alive")
		wait, _ := flags.GetInt("auto-wait")
		if wait < 0 || wait > 30000 {
			return nil, errors.New("Use --auto-wait 0–30000")
		}
		if !flags.Changed("auto-wait") {
			wait = -1
		}
		return configure(value, flags.Changed("keep-alive"), wait)
	case "watch", "network", "errors", "request", "download", "frames", "perf", "eval", "route", "scripts", "source", "search":
		return diagnostics(cmd, args)
	case "detach", "close", "bind":
		all, _ := flags.GetBool("all")
		if all && !flags.Changed("tab") {
			return runBrowser(cmd, object{"op": op})
		}
		if all || (op == "detach" && tab == "") {
			return nil, errors.New("Use detach --tab ID/NAME or detach --all")
		}
		if op == "close" && (!flags.Changed("tab") || tab == "") {
			return nil, errors.New("Use close --tab ID/NAME explicitly")
		}
		task := object{"op": op}
		if op == "bind" {
			if !targetName.MatchString(args[0]) {
				return nil, errors.New("Use a name starting with a letter or underscore, up to 64 letters, digits, underscores or hyphens")
			}
			task["name"] = args[0]
		}
		if err := setTab(task, tab); err != nil {
			return nil, err
		}
		return runBrowser(cmd, task)
	case "unbind":
		return runBrowser(cmd, object{"op": op, "name": args[0]})
	case "tabs", "targets":
		filter, _ := flags.GetString("filter")
		return runBrowser(cmd, object{"op": op, "filter": filter})
	case "open", "goto", "back", "forward", "reload":
		if op == "open" && flags.Changed("tab") {
			return nil, errors.New("open creates a new tab. Omit --tab")
		}
		if op != "open" && tab == "" {
			return nil, errors.New("Select a tab with --tab ID/NAME")
		}
		if len(args) == 1 {
			u, err := url.Parse(args[0])
			if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
				return nil, errors.New("Use an HTTP(S) URL without credentials")
			}
			openURL = u.String()
		}
		s.Timeout, _ = flags.GetInt("timeout")
		if s.Timeout < 1 || s.Timeout > 30000 {
			return nil, errors.New("Use --timeout 1–30000")
		}
	case "screenshot":
		s.FullPage, _ = flags.GetBool("full-page")
		s.Target, _ = flags.GetString("target")
		if (flags.Changed("target") || frame != "") && strings.TrimSpace(s.Target) == "" {
			return nil, errors.New("Use screenshot --target with a locator or snapshot ref")
		}
	case "snapshot", "text", "html":
		s.Within, _ = flags.GetString("within")
		if flags.Changed("within") && strings.TrimSpace(strings.TrimPrefix(s.Within, "css=")) == "" {
			return nil, errors.New("Use --within with a CSS selector")
		}
		s.Context, _ = flags.GetString("context")
		s.SharedContext, _ = flags.GetBool("shared-context")
		s.Attrs, _ = flags.GetBool("attrs")
		if flags.Changed("context") && s.Context == "" {
			return nil, errors.New("Use --context with a row selector")
		}
		s.Target, _ = flags.GetString("target")
		s.Limit, _ = flags.GetInt("limit")
		s.Offset, _ = flags.GetInt("offset")
		s.Filter, _ = flags.GetString("filter")
		if s.Limit <= 0 {
			return nil, errors.New("Use a positive --limit")
		}
	case "click", "hover", "focus", "check", "uncheck":
		s.Target = args[0]
	case "select":
		s.Target, s.Value = args[0], args[1]
	case "upload":
		if tab == "" && !strings.HasPrefix(args[0], "@") {
			return nil, errors.New("Use upload with --tab ID/NAME or a snapshot ref")
		}
		files, err := readUploads(args[1:])
		if err != nil {
			return nil, err
		}
		s.Target, s.Value = args[0], files
	case "fill":
		s.Target = args[0]
		value, err := input(cmd, args[1])
		if err != nil {
			return nil, err
		}
		s.Value = value
	case "press":
		s.Key = args[0]
		if len(args) > 1 {
			s.Target = args[1]
		}
	case "scroll":
		n, err := strconv.ParseFloat(args[0], 64)
		if err != nil {
			return nil, err
		}
		s.Value = n
		s.DeltaX, _ = flags.GetFloat64("x")
		if math.IsNaN(n) || math.IsInf(n, 0) || math.IsNaN(s.DeltaX) || math.IsInf(s.DeltaX, 0) {
			return nil, errors.New("Use finite scroll distances")
		}
		s.Target, _ = flags.GetString("target")
	case "wait":
		if flags.Changed("js") {
			js, _ := flags.GetString("js")
			expression, err := input(cmd, js)
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(expression) == "" {
				return nil, errors.New("Use --js with a JavaScript expression")
			}
			s.JS = expression
		}
		if len(args) != 0 {
			s.Text = args[0]
		}
		s.Target, _ = flags.GetString("target")
		s.State, _ = flags.GetString("state")
		s.URL, _ = flags.GetString("url")
		s.Exact, _ = flags.GetBool("exact")
		s.Idle, _ = flags.GetInt("idle")
		if flags.Changed("idle") && s.Idle == 0 {
			return nil, errors.New("Use --idle 100–10000")
		}
		s.Timeout, _ = flags.GetInt("timeout")
		if s.Timeout < 1 {
			return nil, errors.New("Use a positive --timeout")
		}
	case "run":
		raw, err := input(cmd, args[0])
		if err != nil {
			return nil, err
		}
		decoder := json.NewDecoder(strings.NewReader(raw))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&steps); err != nil {
			return nil, fmt.Errorf("Invalid steps: %w", err)
		}
		if decoder.Decode(new(any)) != io.EOF {
			return nil, errors.New("Expected one JSON array")
		}
		if len(steps) == 0 {
			return nil, errors.New("Expected an array of actions")
		}
		for _, s := range steps {
			if s.Op == "screenshot" {
				return nil, errors.New("Use remora screenshot <file> separately")
			}
			if s.Op == "upload" {
				return nil, errors.New("Use remora upload <target> <file> separately")
			}
		}
	}
	navigation := op == "open" || op == "goto" || op == "reload" || op == "back" || op == "forward"
	if op != "run" && !navigation {
		steps = []step{s}
	}
	compact, _ := flags.GetBool("compact")
	autoWait, _ := flags.GetInt("auto-wait")
	if autoWait < 0 || autoWait > 30000 {
		return nil, errors.New("Use --auto-wait 0–30000")
	}
	if op == "press" && autoWait > 0 && s.Target == "" {
		return nil, errors.New("Use press --auto-wait with a target")
	}
	for i := range steps {
		if steps[i].Op == "snapshot" && compact {
			steps[i].Compact = true
		}
	}
	if include, _ := flags.GetBool("text"); include {
		read := step{Op: "text"}
		if s.Within != "" {
			read.Target = "css=" + strings.TrimPrefix(s.Within, "css=")
		}
		steps = append(steps, read)
	}
	if wait, _ := flags.GetString("wait"); wait != "" {
		steps = append(steps, step{Op: "wait", Text: wait, Timeout: s.Timeout})
	}
	snap, _ := flags.GetBool("snapshot")
	endsWithSnapshot := len(steps) > 0 && steps[len(steps)-1].Op == "snapshot"
	if (snap || compact) && op != "snapshot" && !endsWithSnapshot {
		steps = append(steps, step{Op: "snapshot", Compact: compact})
	}
	if navigation {
		task := object{"op": op, "url": openURL, "timeout": s.Timeout, "actions": steps}
		if op != "open" {
			if err := setTab(task, tab); err != nil {
				return nil, err
			}
		}
		return runBrowser(cmd, task)
	}
	task, err := prepare(steps, tab)
	if err != nil {
		return nil, err
	}
	// A still-running older relay and extension would silently treat verify as a plain click.
	if slices.ContainsFunc(steps, func(s step) bool { return s.Verify != nil }) {
		state, err := request("status", nil)
		if err != nil {
			return nil, err
		}
		if state["serviceVersion"] != Version {
			return nil, errors.New("Update the service with remora setup --reload before using verify")
		}
	}
	if frame != "" {
		task["frame"] = frame
	}
	if flags.Changed("auto-wait") {
		task["autoWait"] = autoWait
	} else if sessionWait >= 0 {
		task["autoWait"] = sessionWait
	}
	if results, _ := flags.GetBool("results"); results {
		task["results"] = true
	}
	if op == "screenshot" {
		return runBrowserToFile(cmd, task, args[0])
	}
	return runBrowser(cmd, task)
}
