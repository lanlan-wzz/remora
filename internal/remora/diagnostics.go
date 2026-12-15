package remora

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

var routeHeader = regexp.MustCompile(`(?i)^x-[a-z0-9-]{1,63}$`)
var routeValue = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,128}$`)

func diagnostics(cmd *cobra.Command, args []string) (object, error) {
	flags := cmd.Flags()
	tab, _ := flags.GetString("tab")
	if tab == "" {
		return nil, errors.New("Select a tab with --tab ID/NAME, REMORA_TAB or session --tab")
	}
	op := cmd.Name()
	task := object{"op": op}
	if err := setTab(task, tab); err != nil {
		return nil, err
	}
	if flags.Lookup("max-bytes") != nil {
		maxBytes, _ := flags.GetInt("max-bytes")
		if maxBytes < 1 || maxBytes > 1<<20 {
			return nil, errors.New("Use --max-bytes 1–1048576")
		}
		task["maxBytes"] = maxBytes
	}
	if flags.Lookup("timeout") != nil {
		timeout, _ := flags.GetInt("timeout")
		if timeout < 1 || timeout > 30000 {
			return nil, errors.New("Use --timeout 1–30000")
		}
		task["timeout"] = timeout
	}
	switch op {
	case "route":
		action := "status"
		if len(args) > 0 {
			action = args[0]
		}
		task["action"] = action
		if action == "set" && len(args) == 2 {
			u, err := url.Parse(args[1])
			if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") ||
				strings.ContainsAny(args[1], "?#*\\") || strings.Contains(u.Host, "%") {
				return nil, errors.New("Use an absolute HTTP(S) URL without wildcards, credentials, query or fragment")
			}
			header, _ := flags.GetString("header")
			name, value, _ := strings.Cut(header, ":")
			value = strings.TrimSpace(value)
			if !routeHeader.MatchString(name) || !routeValue.MatchString(value) {
				return nil, errors.New("Use --header 'X-Service-Group: staging' with a non-secret routing value")
			}
			ttl, _ := flags.GetDuration("ttl")
			if ttl < time.Second || ttl > 24*time.Hour {
				return nil, errors.New("Use --ttl 1s–24h")
			}
			task["url"], task["header"], task["value"], task["ttlMs"] = u.String(), name, value, ttl.Milliseconds()
		} else if (action != "status" && action != "clear") || len(args) > 1 || flags.Changed("header") || flags.Changed("ttl") {
			return nil, errors.New("Use route status, route set URL --header 'X-Service-Group: staging', or route clear")
		}
	case "eval":
		expression, err := input(cmd, args[0])
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(expression) == "" {
			return nil, errors.New("Provide a JavaScript expression or - for stdin")
		}
		task["expression"] = expression
		task["frame"], _ = flags.GetString("frame")
	case "watch":
		action := "status"
		if len(args) > 0 {
			action = args[0]
		}
		switch action {
		case "start", "status", "clear", "stop":
			task["action"] = action
		default:
			return nil, errors.New("Use watch start, status, clear or stop")
		}
		if flags.Changed("sse") && action != "start" {
			return nil, errors.New("Use watch start --sse to count streaming events")
		}
		task["sse"], _ = flags.GetBool("sse")
	case "source":
		if _, err := strconv.ParseUint(args[0], 10, 64); err != nil {
			return nil, errors.New("Use a numeric script ID from remora scripts or search")
		}
		task["id"] = args[0]
		output, _ := flags.GetString("output")
		compare, _ := flags.GetString("compare")
		if (flags.Changed("output") && output == "") || (flags.Changed("compare") && compare == "") {
			return nil, errors.New("Provide a file path with --output or --compare")
		}
		if output != "" {
			task["action"], task["maxBytes"] = "output", maxFileBytes
			return runBrowserToFile(cmd, task, output)
		}
		if compare != "" {
			file, err := os.Open(compare)
			if err != nil {
				return nil, err
			}
			defer file.Close()
			hash := sha256.New()
			if _, err := io.Copy(hash, file); err != nil {
				return nil, err
			}
			task["action"] = "compare"
			result, err := runBrowser(cmd, task)
			if err == nil && result["ok"] == true {
				result["localSha256"] = fmt.Sprintf("%x", hash.Sum(nil))
				result["same"] = result["localSha256"] == result["sha256"]
			}
			return result, err
		}
	case "network", "errors", "scripts", "search":
		limit, _ := flags.GetInt("limit")
		if limit < 1 || limit > 200 {
			return nil, errors.New("Use --limit 1–200")
		}
		task["limit"] = limit
		task["filter"], _ = flags.GetString("filter")
		if op == "scripts" {
			offset, _ := flags.GetInt("offset")
			if offset < 0 {
				return nil, errors.New("Use a non-negative --offset")
			}
			task["offset"] = offset
		}
		if op == "search" {
			if strings.TrimSpace(args[0]) == "" || strings.ContainsAny(args[0], "\r\n") {
				return nil, errors.New("Search for non-empty text on one line")
			}
			task["query"] = args[0]
		}
		if op != "network" {
			break
		}
		body, _ := flags.GetBool("body")
		if len(args) != 0 {
			id, err := strconv.Atoi(args[0])
			if err != nil || id < 1 {
				return nil, errors.New("Use a positive request ID")
			}
			for _, key := range []string{"filter", "failed", "limit", "sse", "method", "status", "type"} {
				if flags.Changed(key) {
					return nil, errors.New("Use network ID without list filters")
				}
			}
			if !body && flags.Changed("max-bytes") {
				return nil, errors.New("--max-bytes requires --body")
			}
			task["id"], task["body"] = id, body
			break
		}
		if body || flags.Changed("max-bytes") {
			return nil, errors.New("Use network ID --body to read a response")
		}
		task["failed"], _ = flags.GetBool("failed")
		task["sse"], _ = flags.GetBool("sse")
		if flags.Changed("status") {
			status, _ := flags.GetInt("status")
			if status < 100 || status > 599 {
				return nil, errors.New("Use --status 100–599")
			}
			task["status"] = status
		}
		for _, key := range []string{"method", "type"} {
			if flags.Changed(key) {
				value, _ := flags.GetString(key)
				value = strings.TrimSpace(value)
				if value == "" {
					return nil, errors.New("Provide a value for --" + key)
				}
				task[key] = strings.ToUpper(value)
			}
		}
	case "request", "download":
		if strings.TrimSpace(args[0]) == "" {
			return nil, errors.New("Use a same-origin URL or path")
		}
		task["url"] = args[0]
		if op == "download" {
			task["method"], task["maxBytes"] = "GET", maxFileBytes
			return runBrowserToFile(cmd, task, args[1])
		}
		method, _ := flags.GetString("method")
		method = strings.ToUpper(method)
		if method == "" {
			method = "GET"
			if flags.Changed("json") {
				method = "POST"
			}
		}
		switch method {
		case "GET", "HEAD":
			if flags.Changed("json") {
				return nil, errors.New("GET and HEAD cannot send a JSON body")
			}
		case "POST", "PUT", "PATCH", "DELETE":
		default:
			return nil, errors.New("Unsupported request method")
		}
		if flags.Changed("json") {
			value, _ := flags.GetString("json")
			body, err := input(cmd, value)
			if err != nil {
				return nil, err
			}
			if !json.Valid([]byte(body)) {
				return nil, errors.New("Invalid --json body")
			}
			task["json"] = body
		}
		task["method"] = method
	}
	return runBrowser(cmd, task)
}
