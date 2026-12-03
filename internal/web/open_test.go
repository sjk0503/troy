package web

import (
	"errors"
	"reflect"
	"testing"
)

const address = "http://127.0.0.1:4780/?t=abc"

// A system described by hand: its environment and the files that exist on it.
type machine struct {
	env   map[string]string
	files []string
}

func (m machine) getenv(name string) string { return m.env[name] }

func (m machine) exists(path string) bool {
	for _, file := range m.files {
		if file == path {
			return true
		}
	}
	return false
}

func TestBrowserPlanPerSystem(t *testing.T) {
	const (
		edge86     = `C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`
		edge64     = `C:\Program Files\Microsoft\Edge\Application\msedge.exe`
		edgeUser   = `C:\Users\me\AppData\Local\Microsoft\Edge\Application\msedge.exe`
		rundll     = `C:\Windows\System32\rundll32.exe`
		macChrome  = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
		macEdge    = "/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge"
		macBrave   = "/Applications/Brave Browser.app/Contents/MacOS/Brave Browser"
		macChromia = "/Applications/Chromium.app/Contents/MacOS/Chromium"
		homeChrome = "/Users/me/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
	)
	windowsEnv := map[string]string{
		"ProgramFiles(x86)": `C:\Program Files (x86)`,
		"ProgramFiles":      `C:\Program Files`,
		"LocalAppData":      `C:\Users\me\AppData\Local`,
		"SystemRoot":        `C:\Windows`,
		"PATH":              `C:\Windows\System32;C:\Tools\`,
	}
	app := func(browser string) []string { return []string{browser, "--app=" + address} }

	cases := []struct {
		name string
		goos string
		on   machine
		want [][]string
	}{
		{
			name: "windows: Edge where every user has it, then the default browser",
			goos: "windows",
			on:   machine{env: windowsEnv, files: []string{edge86, edge64, rundll}},
			want: [][]string{app(edge86), {rundll, "url.dll,FileProtocolHandler", address}},
		},
		{
			name: "windows: Edge installed for this user only",
			goos: "windows",
			on:   machine{env: windowsEnv, files: []string{edgeUser, rundll}},
			want: [][]string{app(edgeUser), {rundll, "url.dll,FileProtocolHandler", address}},
		},
		{
			name: "windows: Edge only on PATH",
			goos: "windows",
			on:   machine{env: windowsEnv, files: []string{`C:\Tools\msedge.exe`, rundll}},
			want: [][]string{app(`C:\Tools\msedge.exe`), {rundll, "url.dll,FileProtocolHandler", address}},
		},
		{
			name: "windows: no Edge, and nothing known about the system folder",
			goos: "windows",
			on:   machine{env: map[string]string{}},
			want: [][]string{{"rundll32", "url.dll,FileProtocolHandler", address}},
		},
		{
			name: "windows: Chrome is not asked for an app window",
			goos: "windows",
			on:   machine{env: windowsEnv, files: []string{`C:\Program Files\Google\Chrome\Application\chrome.exe`, rundll}},
			want: [][]string{{rundll, "url.dll,FileProtocolHandler", address}},
		},
		{
			name: "macOS: every Chromium-family browser in order of preference, then open",
			goos: "darwin",
			on:   machine{env: map[string]string{"HOME": "/Users/me"}, files: []string{macChromia, macBrave, macEdge, macChrome}},
			want: [][]string{app(macChrome), app(macEdge), app(macBrave), app(macChromia), {"/usr/bin/open", address}},
		},
		{
			name: "macOS: a browser in the person's own Applications folder",
			goos: "darwin",
			on:   machine{env: map[string]string{"HOME": "/Users/me/"}, files: []string{homeChrome}},
			want: [][]string{app(homeChrome), {"/usr/bin/open", address}},
		},
		{
			name: "macOS: none of them, so the default browser",
			goos: "darwin",
			on:   machine{env: map[string]string{"HOME": "/Users/me"}, files: []string{"/Applications/Firefox.app/Contents/MacOS/firefox"}},
			want: [][]string{{"/usr/bin/open", address}},
		},
		{
			name: "linux: browsers on PATH in order of preference, then xdg-open",
			goos: "linux",
			on: machine{
				env:   map[string]string{"DISPLAY": ":0", "PATH": "/usr/local/bin:/usr/bin"},
				files: []string{"/usr/bin/chromium-browser", "/usr/bin/brave-browser", "/usr/local/bin/google-chrome-stable", "/usr/bin/xdg-open"},
			},
			want: [][]string{app("/usr/local/bin/google-chrome-stable"), app("/usr/bin/brave-browser"), app("/usr/bin/chromium-browser"), {"/usr/bin/xdg-open", address}},
		},
		{
			name: "linux: the name asked first wins over the folder that comes first",
			goos: "linux",
			on: machine{
				env:   map[string]string{"WAYLAND_DISPLAY": "wayland-0", "PATH": "/usr/local/bin:/usr/bin"},
				files: []string{"/usr/local/bin/google-chrome-stable", "/usr/bin/google-chrome"},
			},
			want: [][]string{app("/usr/bin/google-chrome")},
		},
		{
			name: "linux: a browser in its usual folder though not on PATH",
			goos: "linux",
			on: machine{
				env:   map[string]string{"DISPLAY": ":1", "PATH": "/usr/bin"},
				files: []string{"/opt/google/chrome/chrome", "/opt/microsoft/msedge/msedge", "/snap/bin/chromium", "/usr/bin/xdg-open"},
			},
			want: [][]string{app("/opt/google/chrome/chrome"), app("/opt/microsoft/msedge/msedge"), app("/snap/bin/chromium"), {"/usr/bin/xdg-open", address}},
		},
		{
			name: "linux: a folder of PATH that is not absolute is never searched",
			goos: "linux",
			on: machine{
				env:   map[string]string{"DISPLAY": ":0", "PATH": ".:bin::/usr/bin"},
				files: []string{"./google-chrome", "bin/google-chrome", "/google-chrome", "/usr/bin/xdg-open"},
			},
			want: [][]string{{"/usr/bin/xdg-open", address}},
		},
		{
			name: "linux: no display, so nothing to open a window on",
			goos: "linux",
			on:   machine{env: map[string]string{"PATH": "/usr/bin"}, files: []string{"/usr/bin/google-chrome", "/usr/bin/xdg-open"}},
			want: nil,
		},
		{
			name: "linux: nothing installed",
			goos: "linux",
			on:   machine{env: map[string]string{"DISPLAY": ":0", "PATH": "/usr/bin"}},
			want: nil,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got := browserPlan(test.goos, test.on.getenv, test.on.exists, address)
			if !reflect.DeepEqual(got, test.want) {
				t.Errorf("plan\n got  %q\n want %q", got, test.want)
			}
		})
	}
}

func TestRunPlanStartsTheFirstCommandThatWorks(t *testing.T) {
	plan := [][]string{{"first", "a"}, {"second", "b"}, {"third", "c"}}
	var tried []string
	err := runPlan(plan, func(argv []string) error {
		tried = append(tried, argv[0])
		if argv[0] == "first" {
			return errors.New("not there")
		}
		return nil
	})
	if err != nil {
		t.Errorf("the second command worked, got %v", err)
	}
	if !reflect.DeepEqual(tried, []string{"first", "second"}) {
		t.Errorf("tried %v, want the first two only", tried)
	}
}

func TestRunPlanReportsWhenNothingCouldBeOpened(t *testing.T) {
	if err := runPlan(nil, func([]string) error { return nil }); !errors.Is(err, errNoBrowser) {
		t.Errorf("an empty plan: got %v, want errNoBrowser", err)
	}
	broken := errors.New("exit status 3")
	err := runPlan([][]string{{"xdg-open", address}}, func([]string) error { return broken })
	if !errors.Is(err, errNoBrowser) || !errors.Is(err, broken) {
		t.Errorf("every command failed: got %v, want errNoBrowser with the last failure", err)
	}
}

func TestOnPathKnowsTheListAndFolderSeparatorsOfEachSystem(t *testing.T) {
	windows := machine{
		env:   map[string]string{"PATH": `"C:\Program Files\Tools";relative\bin;\\server\share\bin;D:/apps/`},
		files: []string{`C:\Program Files\Tools\msedge.exe`, `\\server\share\bin\other.exe`, `D:/apps\third.exe`, `relative\bin\msedge.exe`},
	}
	for name, want := range map[string]string{
		"msedge.exe": `C:\Program Files\Tools\msedge.exe`,
		"other.exe":  `\\server\share\bin\other.exe`,
		"third.exe":  `D:/apps\third.exe`,
		"none.exe":   "",
	} {
		if got := onPath("windows", windows.getenv, windows.exists, name); got != want {
			t.Errorf("windows: onPath(%s) = %q, want %q", name, got, want)
		}
	}
	unix := machine{env: map[string]string{"PATH": "/opt/bin/:/usr/bin"}, files: []string{"/opt/bin/tool", "/usr/bin/tool"}}
	if got := onPath("linux", unix.getenv, unix.exists, "missing", "tool"); got != "/opt/bin/tool" {
		t.Errorf("linux: onPath = %q, want /opt/bin/tool", got)
	}
}
