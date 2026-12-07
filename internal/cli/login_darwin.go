package cli

import (
	"bytes"
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"

	"github.com/sjk0503/troy/internal/core"
)

// loginAgentLabel names the launch agent.
const loginAgentLabel = "dev.troy.app"

// loginMark is in every launch agent Troy writes.
const loginMark = "<!-- Written by troy: Open at login. -->"

// loginItem is the launch agent that starts `troy app` at login.
type loginItem struct {
	// The agent's file.
	path string
}

func systemLoginItem() (loginItem, error) {
	home := core.HomeDir()
	if home == "" {
		return loginItem{}, errLoginUnsupported
	}
	return loginItem{path: filepath.Join(home, "Library", "LaunchAgents", loginAgentLabel+".plist")}, nil
}

// enabled reports whether Troy's launch agent is in place.
func (l loginItem) enabled() bool {
	data, err := os.ReadFile(l.path)
	return err == nil && bytes.Contains(data, []byte(loginMark))
}

// where is what a message names: the agent's file.
func (l loginItem) where() string { return l.path }

// set puts the agent in place to run command, or removes it. launchd reads it at the next
// login; the agent of a running app is not loaded now, so no second icon starts.
func (l loginItem) set(enabled bool, command []string) error {
	return setLoginFile(l.path, enabled, loginMark, launchAgent(command))
}

// launchAgent is the property list of the agent: it runs command once at login, in the
// person's graphical session only, and does not start it again when it quits.
func launchAgent(command []string) []byte {
	var text strings.Builder
	text.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
` + loginMark + `
<plist version="1.0">
<dict>
  <key>Label</key><string>` + loginAgentLabel + `</string>
  <key>ProgramArguments</key>
  <array>
`)
	for _, argument := range command {
		text.WriteString("    <string>")
		_ = xml.EscapeText(&text, []byte(argument))
		text.WriteString("</string>\n")
	}
	text.WriteString(`  </array>
  <key>RunAtLoad</key><true/>
  <key>LimitLoadToSessionType</key><string>Aqua</string>
  <key>ProcessType</key><string>Interactive</string>
</dict>
</plist>
`)
	return []byte(text.String())
}
