package web

import (
	"errors"
	"github.com/sjk0503/troy/internal/core"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// Opening the app in a browser. A Chromium-family browser can show one address in a window of
// its own, without tabs or an address bar (`--app=`), which is what an app opened from a
// launcher should look like; when none is installed the address goes to the default browser.
// Nothing here can fail the server: `troy ui` prints the address either way.

// errNoBrowser is returned when there is nothing to open an address with.
var errNoBrowser = errors.New("no browser could be opened")

// How long a started program is watched. One that is still running then is the browser itself;
// one that has ended either handed the address to a running browser or failed, and says which.
const launchSettle = 1500 * time.Millisecond

// OpenBrowser shows address in a browser on this machine: in a chromeless app window when a
// Chromium-family browser is installed (Edge on Windows; Chrome, Edge, Brave or Chromium on
// macOS and Linux), otherwise in the default browser. It returns an error when nothing could be
// started, and never waits for the browser to close.
func OpenBrowser(address string) error {
	return runPlan(browserPlan(runtime.GOOS, os.Getenv, isProgram, address), start)
}

// browserPlan lists the commands that show address in a browser on a system, best first:
// an app window for each Chromium-family browser found, then the default browser. It is a pure
// function of the system's name, its environment and which files exist, so every system's
// table is tested on every system.
func browserPlan(goos string, getenv func(string) string, exists func(path string) bool, address string) [][]string {
	var plan [][]string
	appWindow := func(browser string) {
		if browser != "" {
			plan = append(plan, []string{browser, "--app=" + address})
		}
	}
	switch goos {
	case "windows":
		appWindow(firstExisting(exists, windowsPlaces(getenv, `Microsoft\Edge\Application\msedge.exe`)...))
		if len(plan) == 0 {
			appWindow(onPath(goos, getenv, exists, "msedge.exe"))
		}
		// The default browser, without a shell in between that would read `&` in an address.
		rundll := "rundll32"
		if root := getenv("SystemRoot"); root != "" {
			if candidate := strings.TrimRight(root, `\`) + `\System32\rundll32.exe`; exists(candidate) {
				rundll = candidate
			}
		}
		plan = append(plan, []string{rundll, "url.dll,FileProtocolHandler", address})

	case "darwin":
		home := strings.TrimRight(getenv("HOME"), "/")
		for _, browser := range []struct{ app, binary string }{
			{"Google Chrome", "Google Chrome"},
			{"Microsoft Edge", "Microsoft Edge"},
			{"Brave Browser", "Brave Browser"},
			{"Chromium", "Chromium"},
		} {
			inside := "/" + browser.app + ".app/Contents/MacOS/" + browser.binary
			places := []string{"/Applications" + inside}
			if home != "" {
				places = append(places, home+"/Applications"+inside)
			}
			appWindow(firstExisting(exists, places...))
		}
		plan = append(plan, []string{"/usr/bin/open", address})

	default: // Linux and the other Unix systems
		// Without a display there is nowhere to put a window (a remote shell, a container).
		if getenv("DISPLAY") == "" && getenv("WAYLAND_DISPLAY") == "" {
			return nil
		}
		for _, browser := range []struct{ names, places []string }{
			{[]string{"google-chrome", "google-chrome-stable"}, []string{"/opt/google/chrome/chrome"}},
			{[]string{"microsoft-edge", "microsoft-edge-stable"}, []string{"/opt/microsoft/msedge/msedge"}},
			{[]string{"brave-browser", "brave"}, []string{"/opt/brave.com/brave/brave"}},
			{[]string{"chromium", "chromium-browser"}, []string{"/snap/bin/chromium"}},
		} {
			found := onPath(goos, getenv, exists, browser.names...)
			if found == "" {
				found = firstExisting(exists, browser.places...)
			}
			appWindow(found)
		}
		opener := onPath(goos, getenv, exists, "xdg-open")
		if opener == "" {
			opener = firstExisting(exists, "/usr/bin/xdg-open")
		}
		if opener != "" {
			plan = append(plan, []string{opener, address})
		}
	}
	return plan
}

// windowsPlaces is where a program installed for every user or for this one lies on Windows.
func windowsPlaces(getenv func(string) string, below string) []string {
	var places []string
	for _, variable := range []string{"ProgramFiles(x86)", "ProgramFiles", "LocalAppData"} {
		if base := strings.TrimRight(getenv(variable), `\`); base != "" {
			places = append(places, base+`\`+below)
		}
	}
	return places
}

func firstExisting(exists func(string) bool, places ...string) string {
	for _, place := range places {
		if exists(place) {
			return place
		}
	}
	return ""
}

// onPath finds the first of names in the folders of PATH, by the rules of the named system.
// Folders that are not absolute are skipped: a program is never taken from wherever the
// command happened to be started.
func onPath(goos string, getenv func(string) string, exists func(string) bool, names ...string) string {
	listSeparator, separator, separators := ":", "/", "/"
	if goos == "windows" {
		listSeparator, separator, separators = ";", `\`, `\/`
	}
	var folders []string
	for _, folder := range strings.Split(getenv("PATH"), listSeparator) {
		folder = strings.Trim(folder, `"`)
		absolute := strings.HasPrefix(folder, "/")
		if goos == "windows" {
			absolute = strings.HasPrefix(folder, `\\`) || (len(folder) >= 3 && folder[1] == ':' && (folder[2] == '\\' || folder[2] == '/'))
		}
		if absolute {
			folders = append(folders, strings.TrimRight(folder, separators))
		}
	}
	for _, name := range names {
		for _, folder := range folders {
			if candidate := folder + separator + name; exists(candidate) {
				return candidate
			}
		}
	}
	return ""
}

// runPlan starts the first command of the plan that works.
func runPlan(plan [][]string, start func(argv []string) error) error {
	if len(plan) == 0 {
		return errNoBrowser
	}
	var last error
	for _, argv := range plan {
		if last = start(argv); last == nil {
			return nil
		}
	}
	return errors.Join(errNoBrowser, last)
}

// isProgram reports whether path is a file that can be run.
func isProgram(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	return runtime.GOOS == "windows" || info.Mode()&0o111 != 0
}

// start runs a command apart from this process (its own session, no terminal), so the browser
// outlives `troy ui` and is not stopped by Ctrl+C in the terminal Troy runs in. It reports a
// program that cannot be started, or that gives up within a moment.
func start(argv []string) error {
	command := exec.Command(argv[0], argv[1:]...)
	command.Env = core.WithoutSecrets(os.Environ())
	detach(command)
	if err := command.Start(); err != nil {
		return err
	}
	ended := make(chan error, 1)
	go func() { ended <- command.Wait() }()
	select {
	case err := <-ended:
		return err
	case <-time.After(launchSettle):
		return nil
	}
}
