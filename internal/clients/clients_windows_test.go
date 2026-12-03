package clients

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// An npm .cmd shim gets its arguments through cmd.exe intact, spaces, parentheses and & included.
func TestWindowsBatchShimGetsItsArguments(t *testing.T) {
	s := testSystem(t)
	folder := t.TempDir()
	log := filepath.Join(folder, "args.log")
	s.Env["TROY_CLIENTS_FAKE_LOG"] = log
	// Like npm's shim: run the program with every argument as given.
	shim := "@echo off\r\n\"" + filepath.Join(fakeTools, "succeed.exe") + "\" %*\r\n"
	if err := os.WriteFile(filepath.Join(folder, "shimmed.cmd"), []byte(shim), 0o644); err != nil {
		t.Fatal(err)
	}
	s.Env["PATH"] = folder + ";" + fakeTools
	if found := s.Locate("shimmed"); !strings.EqualFold(found, filepath.Join(folder, "shimmed.cmd")) {
		t.Fatalf("locate %q", found)
	}
	args := []string{"shimmed", "mcp", "add", "--", `C:\Program Files (x86)\Troy\troy.exe`, "a&b", `C:\dir\`, "mcp"}
	if err := s.run(args); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(readText(t, log)); got != `["mcp","add","--","C:\\Program Files (x86)\\Troy\\troy.exe","a\u0026b","C:\\dir\\","mcp"]` {
		t.Errorf("arguments %s", got)
	}
	// What cannot be passed safely is not run; the person gets the command, for PowerShell.
	err := s.run([]string{"shimmed", `{"name":"troy"}`})
	if err == nil || !strings.Contains(err.Error(), "Run this yourself in PowerShell:\nshimmed '{\"name\":\"troy\"}'") {
		t.Errorf("unsafe %v", err)
	}
}

// With troy on PATH, a path no shell takes in quotes gives the bare name in the hook, with a note.
func TestWindowsHookUsesTroyOnPath(t *testing.T) {
	s := testSystem(t)
	s.shortNames = func(string) string { return "" }
	folder := filepath.Join(t.TempDir(), "Tom & Jerry")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(folder, "troy.exe")
	writeText(t, binary, "")
	if hook, err := s.HookFor(binary, "", false); !isFailure(err) {
		t.Errorf("without PATH %+v %v", hook, err)
	}
	s.Env["PATH"] = folder
	hook, err := s.HookFor(binary, "", false)
	if err != nil || hook.Command != "troy context --quiet" || hook.Note != windowsBareNameNote {
		t.Errorf("with PATH %+v %v", hook, err)
	}
}

// ReplaceFileW keeps an access rule set on the file itself.
func TestWindowsTheFilesAccessRulesAreKept(t *testing.T) {
	s := testSystem(t)
	file := filepath.Join(t.TempDir(), "hooks.json")
	writeText(t, file, "{}")
	if output, err := exec.Command("icacls", file, "/grant", "*S-1-5-32-545:(R)").CombinedOutput(); err != nil {
		t.Skip("icacls:", err, string(output))
	}
	before, _ := exec.Command("icacls", file).CombinedOutput()
	if change, _, err := s.AddHook(HooksPlace{File: file, Exec: true}, testBinary("x")); err != nil || change != HookAdded {
		t.Fatal(change, err)
	}
	after, _ := exec.Command("icacls", file).CombinedOutput()
	if string(before) != string(after) {
		t.Errorf("access list changed:\n%s\n%s", before, after)
	}
	if !strings.Contains(readText(t, file), "C:/x/troy.exe context --quiet") {
		t.Errorf("hook %s", readText(t, file))
	}
}

// A file that takes no rules from its folder (inheritance turned off) keeps it that way: a rule
// the folder hands to new files does not reach the replacement.
func TestWindowsAFolderRuleDoesNotReachAProtectedFile(t *testing.T) {
	s := testSystem(t)
	home := t.TempDir()
	file := filepath.Join(home, "hooks.json")
	writeText(t, file, "{}")
	if output, err := exec.Command("icacls", file, "/inheritance:d").CombinedOutput(); err != nil {
		t.Skip("icacls:", err, string(output))
	}
	if output, err := exec.Command("icacls", home, "/grant", "*S-1-5-32-545:(OI)(R)").CombinedOutput(); err != nil {
		t.Skip("icacls:", err, string(output))
	}
	before, _ := exec.Command("icacls", file).CombinedOutput()
	if change, _, err := s.AddHook(HooksPlace{File: file}, testBinary("x")); err != nil || change != HookAdded {
		t.Fatal(change, err)
	}
	after, _ := exec.Command("icacls", file).CombinedOutput()
	if string(before) != string(after) {
		t.Errorf("access list changed:\n%s\n%s", before, after)
	}
}

// Every form HookFor writes for Codex runs where its note says, through cmd /c (as Codex
// runs a hook), PowerShell and Git Bash, with a fake troy.exe at paths that need quoting. The
// table of what each shell does with each spelling is logged.
func TestWindowsHookFormsRunInTheShells(t *testing.T) {
	base := t.TempDir()
	log := filepath.Join(base, "troy.log")
	bash := `C:\Program Files\Git\bin\bash.exe`
	if !isRegularFile(bash) {
		bash = ""
	}
	comspec := os.Getenv("ComSpec")
	env := append(os.Environ(), "TROY_CLIENTS_FAKE_TOOL=1", "TROY_CLIENTS_FAKE_LOG="+log)
	runs := func(shell, line string) bool {
		_ = os.Remove(log)
		var cmd *exec.Cmd
		switch shell {
		case "cmd":
			cmd = exec.Command(comspec)
			cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd.exe /c ` + line}
		case "powershell":
			cmd = exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", line)
		case "bash":
			cmd = exec.Command(bash, "-c", line)
		}
		cmd.Env = env
		cmd.Dir = base
		output, err := cmd.CombinedOutput()
		data, _ := os.ReadFile(log)
		ok := err == nil && strings.Contains(string(data), `["context","--quiet"]`)
		text := strings.ReplaceAll(strings.TrimSpace(string(output)), "\r\n", " ")
		if len(text) > 160 {
			text = text[:160]
		}
		t.Logf("%-10s %-5v %s | %s", shell, ok, line, text)
		return ok
	}
	shells := []string{"cmd", "powershell"}
	if bash != "" {
		shells = append(shells, "bash")
	}
	for _, name := range []string{"plain", "Program Files", "Program Files (x86)", "Tom & Jerry"} {
		folder := filepath.Join(base, name, "Troy")
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
		binary := filepath.Join(folder, "troy.exe")
		if err := copyExecutable(filepath.Join(fakeTools, "succeed.exe"), binary); err != nil {
			t.Fatal(err)
		}
		forward := toForward(binary)
		candidates := []string{
			forward + " context --quiet",
			`"` + forward + `" context --quiet`,
			forward[:3] + `"` + forward[3:] + `" context --quiet`,
			"& \"" + forward + "\" context --quiet",
		}
		if short := shortPathName(binary); short != "" {
			candidates = append(candidates, toForward(short)+" context --quiet")
		}
		for _, line := range candidates {
			for _, shell := range shells {
				runs(shell, line)
			}
		}
		// What HookFor writes runs in the shells its note promises.
		s := testSystem(t)
		hook, err := s.HookFor(binary, "", false)
		if err != nil {
			t.Logf("%s: no hook: %v", name, err)
			continue
		}
		for _, shell := range shells {
			promised := hook.Note == "" || (hook.Note == windowsQuotedNote && shell != "powershell")
			if promised && !runs(shell, hook.Command) {
				t.Errorf("%s: %s does not run %s", name, shell, hook.Command)
			}
		}
	}
}
