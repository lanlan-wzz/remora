package remora

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

// Session stdin is the command stream. A nested "fill -" must not consume
// the next command or silently clear the field.
type sessionInput struct{}

func (sessionInput) Read([]byte) (int, error) {
	return 0, errors.New("Session stdin is reserved. Pass the value or run JSON as an argument")
}

func runSession(input io.Reader, output io.Writer, tab, scope string, wait int) error {
	reader := bufio.NewReader(input)
	encoder := json.NewEncoder(output)
	encoder.SetEscapeHTML(false)
	for {
		line, err := reader.ReadBytes('\n')
		if err != nil && err != io.EOF {
			return err
		}
		if len(bytes.TrimSpace(line)) != 0 {
			if e := encoder.Encode(sessionCommand(line, tab, scope, wait)); e != nil {
				return e
			}
		}
		if err == io.EOF {
			return nil
		}
	}
}

func sessionCommand(line []byte, tab, scope string, wait int) object {
	var args []string
	if err := json.Unmarshal(line, &args); err != nil || len(args) == 0 {
		return failure(errors.New(`Expected an argument array such as ["snapshot","--text"]`))
	}
	// Recreate only the parser so one line's flags never leak into the next.
	var result object
	var help bytes.Buffer
	cmd := commands(&result, wait)
	cmd.PersistentFlags().Lookup("tab").Value.Set(tab)
	cmd.PersistentFlags().Lookup("scope").Value.Set(scope)
	cmd.SetArgs(args)
	cmd.SetIn(sessionInput{})
	cmd.SetOut(&help)
	if err := cmd.Execute(); err != nil {
		return failure(err)
	}
	if result == nil {
		return object{"ok": true, "help": help.String()}
	}
	return result
}
