package remora

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

// Topics organize discovery only. All commands keep their original names and flags.
var helpTopics = []struct{ id, title, names string }{
	{"core", "Everyday actions", "tabs open snapshot text click fill press wait scroll screenshot"},
	{"automation", "Navigation, forms, frames, files, JS evaluation and batches", "goto reload back forward close frames hover focus select check uncheck upload download html eval run session"},
	{"diagnostics", "Network requests, errors and performance", "watch network errors perf request route"},
	{"js", "Loaded JavaScript and release checks", "scripts search source"},
	{"management", "Connection, tab names and settings", "status setup start stop reload-extension config bind targets unbind detach"},
}

func configureHelp(root *cobra.Command) {
	standard := root.UsageFunc()
	root.SetUsageFunc(func(cmd *cobra.Command) error {
		if cmd != root {
			return standard(cmd)
		}
		out := cmd.OutOrStdout()
		fmt.Fprintln(out, "Usage: remora <command> [flags]")
		fmt.Fprintln(out)
		printTopic(root, "core")
		fmt.Fprintln(out, `
Examples
  remora tabs --filter example.com
  remora snapshot --tab 123 --compact
  remora click 'role=button:Search' --tab 123 --auto-wait 3000 --wait Results

More help`)
		for _, topic := range helpTopics[1:] {
			fmt.Fprintf(out, "  remora help %-13s %s\n", topic.id, topic.title)
		}
		fmt.Fprintln(out, "  remora help all           All commands grouped by task")
		fmt.Fprintln(out, "  remora <command> --help   Usage and flags for one command")
		fmt.Fprintln(out, "\nGlobal flags: -t, --tab <ID|name>    --scope <name>    -h, --help    -v, --version")
		return nil
	})

	// Extend Cobra's help command so help <command> and shell completion still work.
	root.InitDefaultHelpCmd()
	help, _, _ := root.Find([]string{"help"})
	help.Use = "help [command|topic]"
	help.Long = "Use remora help all to list commands by task, or remora help <command> for its flags."
	original := help.Run
	help.Run = func(cmd *cobra.Command, args []string) {
		if len(args) == 1 && printTopic(root, args[0]) {
			fmt.Fprintln(cmd.OutOrStdout(), "\nUse remora <command> --help for flags and examples.")
			return
		}
		original(cmd, args)
	}
}

func printTopic(root *cobra.Command, id string) bool {
	out := root.OutOrStdout()
	found := false
	for _, topic := range helpTopics {
		if id != topic.id && id != "all" {
			continue
		}
		if found {
			fmt.Fprintln(out)
		}
		found = true
		fmt.Fprintln(out, topic.title)
		for _, name := range strings.Fields(topic.names) {
			cmd, _, err := root.Find([]string{name})
			if err == nil { // A session cannot start a nested session.
				fmt.Fprintf(out, "  %-16s %s\n", cmd.Name(), cmd.Short)
			}
		}
	}
	return found
}
