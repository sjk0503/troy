package clients

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The tests never run a real claude, codex, code or gemini. A fake tool is this test binary,
// copied under the tool's name into a folder that is the only one on the test System's PATH.
// Started with TROY_CLIENTS_FAKE_TOOL=1 it writes its arguments to TROY_CLIENTS_FAKE_LOG (one
// JSON list per line) and exits with 0 when its name starts with "succeed" or is "troy" (a fake
// troy for the hook commands), 1 otherwise.

var fakeTools string

func TestMain(m *testing.M) {
	if os.Getenv("TROY_CLIENTS_FAKE_TOOL") == "1" {
		name := strings.TrimSuffix(strings.ToLower(filepath.Base(os.Args[0])), ".exe")
		if log := os.Getenv("TROY_CLIENTS_FAKE_LOG"); log != "" {
			line, _ := json.Marshal(os.Args[1:])
			if file, err := os.OpenFile(log, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600); err == nil {
				_, _ = file.Write(append(line, '\n'))
				_ = file.Close()
			}
		}
		if strings.HasPrefix(name, "succeed") || name == "troy" {
			os.Exit(0)
		}
		fmt.Fprintln(os.Stderr, "fake tool failed")
		os.Exit(1)
	}
	folder, err := os.MkdirTemp("", "troy-clients-tools-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	for _, name := range []string{"succeed", "fail"} {
		if err := copyExecutable(os.Args[0], filepath.Join(folder, name+exeSuffix())); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
	}
	fakeTools = folder
	code := m.Run()
	_ = os.RemoveAll(folder)
	os.Exit(code)
}

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

func copyExecutable(from, to string) error {
	source, err := os.Open(from)
	if err != nil {
		return err
	}
	defer source.Close()
	target, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(target, source); err != nil {
		_ = target.Close()
		return err
	}
	return target.Close()
}

// testSystem is a System for this machine's OS with a home folder of its own, no login shell,
// and only the fake tools on PATH.
func testSystem(t *testing.T) *System {
	t.Helper()
	env := map[string]string{"PATH": fakeTools, "TROY_CLIENTS_FAKE_TOOL": "1"}
	for _, name := range []string{"SystemRoot", "ComSpec", "PATHEXT", "TEMP", "TMP"} {
		if value := os.Getenv(name); value != "" {
			env[name] = value
		}
	}
	return &System{OS: runtime.GOOS, Home: t.TempDir(), Env: env}
}

// testBinary is a made-up absolute path of a troy binary in folder: /<folder>/troy, or
// C:\<folder>\troy.exe on Windows.
func testBinary(folder string) string {
	if runtime.GOOS == "windows" {
		return `C:\` + strings.ReplaceAll(folder, "/", `\`) + `\troy.exe`
	}
	return "/" + folder + "/troy"
}

// hookCommand is the string-form hook command the System writes for binary.
func hookCommand(t *testing.T, s *System, binary string) string {
	t.Helper()
	hook, err := s.HookFor(binary, "", false)
	if err != nil {
		t.Fatal(err)
	}
	return hook.Command
}

func readText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func writeText(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func isFailure(err error) bool {
	_, ok := err.(*Failure)
	return ok
}
