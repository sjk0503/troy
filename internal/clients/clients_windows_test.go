package clients

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
	// What cannot be passed safely is not run; the person gets the command.
	err := s.run([]string{"shimmed", `{"name":"troy"}`})
	if err == nil || !strings.Contains(err.Error(), "Run this yourself:\nshimmed '{\"name\":\"troy\"}'") {
		t.Errorf("unsafe %v", err)
	}
}

// With troy on PATH, a path that needs quoting gives the bare name in the hook.
func TestWindowsHookUsesTroyOnPath(t *testing.T) {
	s := testSystem(t)
	folder := filepath.Join(t.TempDir(), "My Tools")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(folder, "troy.exe")
	writeText(t, binary, "")
	hook, err := s.HookFor(binary, "", false)
	if err != nil || !strings.HasPrefix(hook.Command, `"`) || hook.Note == "" {
		t.Errorf("without PATH %+v %v", hook, err)
	}
	s.Env["PATH"] = folder
	hook, err = s.HookFor(binary, "", false)
	if err != nil || hook.Command != "troy context --quiet" || hook.Note != "" {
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
	if strings.Count(string(before), "(R)") != strings.Count(string(after), "(R)") || !strings.Contains(string(after), "(R)") {
		t.Errorf("access list changed:\n%s\n%s", before, after)
	}
	if !strings.Contains(readText(t, file), "C:/x/troy.exe context --quiet") {
		t.Errorf("hook %s", readText(t, file))
	}
}
