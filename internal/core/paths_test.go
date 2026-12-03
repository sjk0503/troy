package core

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The folder path rules of each system, tested on every system through pathStyle, and the
// canonical spelling of real folders on the system the tests run on.

func TestPaths_WindowsNormalize(t *testing.T) {
	cases := map[string]string{
		`C:\Users\me\dev\shop`:             `C:\Users\me\dev\shop`,
		`C:\Users\me\dev\shop\`:            `C:\Users\me\dev\shop`,
		`c:\users\me`:                      `C:\users\me`,
		`C:/Users/me/dev/shop/`:            `C:\Users\me\dev\shop`,
		`C:\Users\\me\.\dev\..\notes`:      `C:\Users\me\notes`,
		`C:\`:                              `C:\`,
		`C:/`:                              `C:\`,
		`C:\..\..`:                         `C:\`,
		`C:\a\..\..\b`:                     `C:\b`,
		`d:\work\..\app\src`:               `D:\app\src`,
		`\\server\share`:                   `\\server\share`,
		`\\server\share\`:                  `\\server\share`,
		`\\server\share\team\app\`:         `\\server\share\team\app`,
		`//server/share/team/../app`:       `\\server\share\app`,
		`\\server\share\..\..`:             `\\server\share`,
		`\\?\C:\Users\me\very\long`:        `C:\Users\me\very\long`,
		`\\?\UNC\server\share\team`:        `\\server\share\team`,
		`\\?\unc\server\share`:             `\\server\share`,
		`C:\Users\me\한글 폴더\notes`:          `C:\Users\me\한글 폴더\notes`,
		`C:\Program Files (x86)\App\.\bin`: `C:\Program Files (x86)\App\bin`,
	}
	for path, want := range cases {
		got, ok := windowsPaths.normalize(path)
		if !ok || got != want {
			t.Errorf("normalize(%q) = %q, %v; want %q", path, got, ok, want)
		}
		// Cleaning a clean path changes nothing.
		if again, ok := windowsPaths.normalize(want); !ok || again != want {
			t.Errorf("normalize(%q) = %q, %v; want it unchanged", want, again, ok)
		}
	}
	for _, path := range []string{
		"", "relative", `relative\dir`, "relative/dir", `.\here`, `..\up`, "C:", "C:relative", `C:relative\dir`,
		`\rooted\without\drive`, "/Users/me/dev", "/c/Users/me", `\\server`, `\\server\`, `\\`, `\\.\C:\device`, `\\?\Volume{12345678}\x`,
		"1:\\digits", "ab:\\two", "~", `~\dev`,
	} {
		if got, ok := windowsPaths.normalize(path); ok {
			t.Errorf("normalize(%q) = %q, but it is not an absolute Windows path", path, got)
		}
	}
}

func TestPaths_WindowsContainsComparesComponentsWithoutCase(t *testing.T) {
	yes := [][2]string{
		{`C:\Users\me\dev`, `C:\Users\me\dev`},
		{`C:\Users\me\dev`, `C:\Users\me\dev\shop`},
		{`C:\Users\me\dev`, `c:\users\ME\Dev\Shop\src`},
		{`C:\`, `C:\Users`},
		{`C:\`, `C:\`},
		{`C:\`, `c:\`},
		{`C:/Users/me`, `C:\Users\me\dev`},
		{`\\server\share`, `\\server\share`},
		{`\\server\share`, `\\SERVER\Share\team\app`},
		{`\\server\share\team`, `//server/share/team/app`},
		{`C:\Users\me\Süd`, `C:\Users\me\SÜD\x`},
		{`C:\Users\me\한글`, `C:\Users\me\한글\하위`},
	}
	for _, pair := range yes {
		if !windowsPaths.contains(pair[0], pair[1]) {
			t.Errorf("%q should contain %q", pair[0], pair[1])
		}
	}
	no := [][2]string{
		{`C:\Users\me\dev`, `C:\Users\me\develop`},
		{`C:\Users\me\dev`, `C:\Users\me`},
		{`C:\Users\me\dev`, `D:\Users\me\dev`},
		{`C:\`, `D:\`},
		{`C:\`, `\\server\share`},
		{`\\server\share`, `\\server\shared\x`},
		{`\\server\share`, `\\other\share\x`},
		{`\\server\share\team`, `\\server\share`},
		{`C:\Users\me`, `relative\Users\me`},
		{`C:\a`, `C:\ab`},
		{``, `C:\a`},
	}
	for _, pair := range no {
		if windowsPaths.contains(pair[0], pair[1]) {
			t.Errorf("%q should not contain %q", pair[0], pair[1])
		}
	}
	expect(t, windowsPaths.same(`C:\Users\Me`, `c:\users\me`), "the same folder in another case")
	expect(t, windowsPaths.same(`C:\Users\me`, `C:/Users/me/`), "the same folder with other separators")
	expect(t, windowsPaths.same(`\\Server\Share`, `\\server\share`), "the same share")
	expect(t, !windowsPaths.same(`C:\Users\me`, `C:\Users\me\x`), "a folder and one below it")
	expect(t, !windowsPaths.same(`C:\Users\me`, `D:\Users\me`), "two drives")
	// POSIX compares the text as it is.
	expect(t, posixPaths.same("/Users/me", "/Users/me") && !posixPaths.same("/Users/me", "/users/me"), "POSIX same")
	expect(t, !posixPaths.contains("/Users/me", "/users/me/dev"), "POSIX contains is exact")
}

func TestPaths_ComponentsBelow(t *testing.T) {
	type result struct {
		components []string
		ok         bool
	}
	windows := []struct {
		ancestor, path string
		want           result
	}{
		{`C:\Users\me`, `C:\Users\me`, result{[]string{}, true}},
		{`C:\Users\me`, `c:\users\ME\dev\Shop`, result{[]string{"dev", "Shop"}, true}},
		{`C:\`, `C:\Users\me`, result{[]string{"Users", "me"}, true}},
		{`\\server\share`, `\\server\share\team\app`, result{[]string{"team", "app"}, true}},
		{`C:\Users\me`, `C:\Users\other`, result{nil, false}},
		{`C:\Users\me`, `D:\Users\me\dev`, result{nil, false}},
		{`C:\Users\me\dev`, `C:\Users\me`, result{nil, false}},
	}
	for _, c := range windows {
		components, ok := windowsPaths.below(c.ancestor, c.path)
		if ok != c.want.ok || !sameStrings(components, c.want.components) {
			t.Errorf("windows below(%q, %q) = %q, %v; want %q, %v", c.ancestor, c.path, components, ok, c.want.components, c.want.ok)
		}
	}
	posix := []struct {
		ancestor, path string
		want           result
	}{
		{"/Users/me", "/Users/me", result{[]string{}, true}},
		{"/Users/me", "/Users/me/dev/shop", result{[]string{"dev", "shop"}, true}},
		{"/", "/Users/me", result{[]string{"Users", "me"}, true}},
		{"/", "/", result{[]string{}, true}},
		{"/Volumes", "/Volumes/Disk/work/app", result{[]string{"Disk", "work", "app"}, true}},
		{"/Users/me", "/Users/meg/dev", result{nil, false}},
		{"/Users/me", "/users/me/dev", result{nil, false}},
		{"/Users/me/dev", "/Users/me", result{nil, false}},
	}
	for _, c := range posix {
		components, ok := posixPaths.below(c.ancestor, c.path)
		if ok != c.want.ok || !sameStrings(components, c.want.components) {
			t.Errorf("posix below(%q, %q) = %q, %v; want %q, %v", c.ancestor, c.path, components, ok, c.want.components, c.want.ok)
		}
	}
}

func TestPaths_RootsParentsAndNames(t *testing.T) {
	windows := []struct {
		path, name, parent string
		root               bool
	}{
		{`C:\`, `C:\`, `C:\`, true},
		{`C:\app`, "app", `C:\`, false},
		{`C:\Users\me\dev\shop`, "shop", `C:\Users\me\dev`, false},
		{`\\server\share`, `\\server\share`, `\\server\share`, true},
		{`\\server\share\team`, "team", `\\server\share`, false},
		{`\\server\share\team\app`, "app", `\\server\share\team`, false},
		{`D:\한글\폴더`, "폴더", `D:\한글`, false},
	}
	for _, c := range windows {
		expect(t, windowsPaths.lastComponent(c.path) == c.name, "windows lastComponent(%q) = %q", c.path, windowsPaths.lastComponent(c.path))
		expect(t, windowsPaths.parent(c.path) == c.parent, "windows parent(%q) = %q", c.path, windowsPaths.parent(c.path))
		expect(t, windowsPaths.isRoot(c.path) == c.root, "windows isRoot(%q)", c.path)
	}
	posix := []struct {
		path, name, parent string
		root               bool
	}{
		{"/", "/", "/", true},
		{"/top", "top", "/", false},
		{"/Users/me/dev/shop", "shop", "/Users/me/dev", false},
		{"/a/b/", "b", "/a", false},
		{"relative", "relative", "", false},
		{"", "", "", false},
	}
	for _, c := range posix {
		expect(t, posixPaths.lastComponent(c.path) == c.name, "posix lastComponent(%q) = %q", c.path, posixPaths.lastComponent(c.path))
		expect(t, posixPaths.parent(c.path) == c.parent, "posix parent(%q) = %q", c.path, posixPaths.parent(c.path))
		expect(t, posixPaths.isRoot(c.path) == c.root, "posix isRoot(%q)", c.path)
	}
	expect(t, windowsPaths.join(`C:\`, []string{"a", "b"}) == `C:\a\b`, "join below a drive root")
	expect(t, windowsPaths.join(`\\server\share`, []string{"a"}) == `\\server\share\a`, "join below a share")
	expect(t, windowsPaths.join(`C:\x`, nil) == `C:\x`, "join nothing")
	expect(t, posixPaths.join("/", []string{"a", "b"}) == "/a/b", "join below /")
	expect(t, posixPaths.join("/x", []string{"a"}) == "/x/a", "join below /x")
}

func TestPaths_FolderReferences(t *testing.T) {
	both := []string{"/Users/me/dev/shop", "/", "~", "~/dev/shop", "~other"}
	windowsOnly := []string{`C:\Users\me`, `c:\`, `C:/Users/me`, `\\server\share`, `\\server\share\team`}
	neither := []string{"", "shop", "42", "#42", "billing-api", "dev/shop", `dev\shop`, "C:", "C:relative", "a:b", ".", "./here", "..", "-1", "한글 프로젝트"}
	for _, value := range both {
		expect(t, posixPaths.isFolderReference(value) && windowsPaths.isFolderReference(value), "%q names a folder on every system", value)
	}
	for _, value := range windowsOnly {
		expect(t, windowsPaths.isFolderReference(value), "%q names a folder on Windows", value)
		expect(t, !posixPaths.isFolderReference(value), "%q is a name elsewhere", value)
	}
	for _, value := range neither {
		expect(t, !posixPaths.isFolderReference(value) && !windowsPaths.isFolderReference(value), "%q is an id or a name", value)
	}
	expect(t, IsFolderReference("/x") && IsFolderReference("~/x") && !IsFolderReference("x"), "the exported form")
}

func TestPaths_TildeIsTheHomeFolder(t *testing.T) {
	posix := map[string]string{
		"~": "/Users/me", "~/": "/Users/me/", "~/dev/shop": "/Users/me/dev/shop", "~other/dev": "~other/dev",
		"/abs/~/x": "/abs/~/x", "relative": "relative", "": "", "~~": "~~",
	}
	for path, want := range posix {
		expect(t, posixPaths.expandTilde(path, "/Users/me") == want, "posix expandTilde(%q) = %q", path, posixPaths.expandTilde(path, "/Users/me"))
	}
	expect(t, posixPaths.expandTilde("~/x", "/") == "/x", "home at the root")
	expect(t, posixPaths.expandTilde("~/x", "") == "~/x", "no home folder known")
	// A backslash is an ordinary character in a POSIX name.
	expect(t, posixPaths.expandTilde(`~\x`, "/Users/me") == `~\x`, `posix ~\x`)

	windows := map[string]string{
		"~": `C:\Users\me`, `~\dev\shop`: `C:\Users\me\dev\shop`, "~/dev/shop": `C:\Users\me\dev/shop`, "~other": "~other",
		`C:\x\~`: `C:\x\~`,
	}
	for path, want := range windows {
		expect(t, windowsPaths.expandTilde(path, `C:\Users\me`) == want, "windows expandTilde(%q) = %q", path, windowsPaths.expandTilde(path, `C:\Users\me`))
	}
	expect(t, windowsPaths.expandTilde(`~\x`, `C:\`) == `C:\x`, "home at a drive root")
	normalized, ok := windowsPaths.normalize(windowsPaths.expandTilde("~/dev/shop", `C:\Users\me`))
	expect(t, ok && normalized == `C:\Users\me\dev\shop`, "after cleaning: %q", normalized)

	// The exported form uses the home folder of this system.
	dir := newTempDir(t)
	homeOverride = func() string { return dir.folder }
	t.Cleanup(func() { homeOverride = nil })
	expect(t, HomeDir() == dir.folder && ExpandTilde("~") == dir.folder, "ExpandTilde(~) = %q", ExpandTilde("~"))
	expect(t, CanonicalFolder("~") == dir.folder, "CanonicalFolder(~) = %q", CanonicalFolder("~"))
	expect(t, ExpandTilde("plain") == "plain", "a name is left alone")
}

func TestPaths_RecordPathsOnWindowsUseSlashes(t *testing.T) {
	cases := map[string]string{
		`src\core\store.go`:      "src/core/store.go",
		`.\src\`:                 "src",
		`src\\core\/a.go`:        "src/core/a.go",
		`src\**\*.ts`:            "src",
		`src\app\ab*`:            `src/app`,
		`*.md`:                   "",
		`internal/web/assets`:    "internal/web/assets",
		`C:\Users\me\dev\x.go`:   "C:/Users/me/dev/x.go",
		`  docs\한글 문서.md  `:      "docs/한글 문서.md",
		`\rooted\dir\`:           "/rooted/dir",
		`\*.md`:                  "",
		`mixed/separators\in\it`: "mixed/separators/in/it",
	}
	for raw, want := range cases {
		if got := windowsPaths.recordPath(raw); got != want {
			t.Errorf("windows recordPath(%q) = %q, want %q", raw, got, want)
		}
	}
	// Elsewhere a backslash is part of a name and stays.
	expect(t, posixPaths.recordPath(`src\core\store.go`) == `src\core\store.go`, "posix keeps backslashes")
	// The record paths of two systems overlap as they should once both are written with slashes.
	expect(t, pathsOverlap(windowsPaths.recordPath(`src\core`), posixPaths.recordPath("src/core/store.go")), "the same folder from two systems")
}

func TestPaths_DefaultDatabasePathOfEverySystem(t *testing.T) {
	environment := func(values map[string]string) func(string) string {
		return func(name string) string { return values[name] }
	}
	none := environment(nil)
	expect(t, databasePathMacOS("/Users/me") == "/Users/me/Library/Application Support/Troy/troy.db", "macOS: %s", databasePathMacOS("/Users/me"))

	expect(t, databasePathWindows(environment(map[string]string{"LOCALAPPDATA": `C:\Users\me\AppData\Local`}), `C:\Users\me`) ==
		`C:\Users\me\AppData\Local\Troy\troy.db`, "Windows with LOCALAPPDATA")
	expect(t, databasePathWindows(environment(map[string]string{"LOCALAPPDATA": `D:\Profiles\me\Local\`}), `C:\Users\me`) ==
		`D:\Profiles\me\Local\Troy\troy.db`, "Windows with a moved profile")
	expect(t, databasePathWindows(none, `C:\Users\me`) == `C:\Users\me\AppData\Local\Troy\troy.db`, "Windows without LOCALAPPDATA")

	expect(t, databasePathXDG(none, "/home/me") == "/home/me/.local/share/troy/troy.db", "Linux default: %s", databasePathXDG(none, "/home/me"))
	expect(t, databasePathXDG(environment(map[string]string{"XDG_DATA_HOME": "/data/me"}), "/home/me") == "/data/me/troy/troy.db", "Linux with XDG_DATA_HOME")
	expect(t, databasePathXDG(environment(map[string]string{"XDG_DATA_HOME": "/data/me/"}), "/home/me") == "/data/me/troy/troy.db", "a trailing slash")
	// The specification says a relative value is to be ignored.
	expect(t, databasePathXDG(environment(map[string]string{"XDG_DATA_HOME": "relative/data"}), "/home/me") == "/home/me/.local/share/troy/troy.db", "a relative XDG_DATA_HOME")

	expect(t, defaultDatabasePath("darwin", none, "/Users/me") == databasePathMacOS("/Users/me"), "the rule for darwin")
	expect(t, defaultDatabasePath("windows", none, `C:\Users\me`) == databasePathWindows(none, `C:\Users\me`), "the rule for windows")
	expect(t, defaultDatabasePath("linux", none, "/home/me") == databasePathXDG(none, "/home/me"), "the rule for linux")
	expect(t, defaultDatabasePath("freebsd", none, "/home/me") == databasePathXDG(none, "/home/me"), "the rule for the other Unix systems")

	// The exported form: $TROY_DB wins, with a tilde expanded.
	dir := newTempDir(t)
	homeOverride = func() string { return dir.folder }
	t.Cleanup(func() { homeOverride = nil })
	t.Setenv("TROY_DB", dir.path("custom.db"))
	expect(t, DefaultPath() == dir.path("custom.db"), "TROY_DB: %s", DefaultPath())
	t.Setenv("TROY_DB", "~/custom.db")
	expect(t, DefaultPath() == ExpandTilde("~/custom.db") && strings.HasPrefix(DefaultPath(), dir.folder), "TROY_DB with a tilde: %s", DefaultPath())
	t.Setenv("TROY_DB", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("LOCALAPPDATA", "")
	path := DefaultPath()
	expect(t, strings.HasPrefix(path, dir.folder) && strings.HasSuffix(path, "troy.db"), "the default lies below the home folder: %s", path)
	switch runtime.GOOS {
	case "darwin":
		expect(t, path == dir.folder+"/Library/Application Support/Troy/troy.db", "macOS default: %s", path)
	case "windows":
		expect(t, path == dir.folder+`\AppData\Local\Troy\troy.db`, "Windows default: %s", path)
	default:
		expect(t, path == dir.folder+"/.local/share/troy/troy.db", "Linux default: %s", path)
	}
}

// MARK: The canonical spelling, on real folders

func TestPaths_CanonicalFolderOfAMissingPathKeepsWhatWasTyped(t *testing.T) {
	dir := newTempDir(t)
	missing := filepath.Join(dir.folder, "none", "At All", "x")
	expect(t, CanonicalFolder(missing) == missing, "%q", CanonicalFolder(missing))
	expect(t, CanonicalFolder(missing+string(os.PathSeparator)) == missing, "a trailing separator goes")
	expect(t, CanonicalFolder(filepath.Join(dir.folder, "none", "..", "other", ".", "x")) == filepath.Join(dir.folder, "other", "x"), "dots are resolved as text")
	expect(t, CanonicalFolder(dir.folder) == dir.folder, "an existing folder that is canonical already")
	// What is not an absolute path comes back as it is.
	for _, path := range []string{"relative/dir", "", "name"} {
		expect(t, CanonicalFolder(path) == path, "CanonicalFolder(%q) = %q", path, CanonicalFolder(path))
	}
	// Canonical is canonical: doing it again changes nothing.
	expect(t, CanonicalFolder(CanonicalFolder(missing)) == CanonicalFolder(missing), "not stable")
}

func TestPaths_CanonicalFolderResolvesSymlinks(t *testing.T) {
	dir := newTempDir(t)
	real := filepath.Join(dir.folder, "real")
	check(t, os.MkdirAll(filepath.Join(real, "inner"), 0o755))
	link := filepath.Join(dir.folder, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("this system does not let the test make a symlink: %v", err)
	}
	expect(t, CanonicalFolder(link) == real, "the link itself: %q", CanonicalFolder(link))
	expect(t, CanonicalFolder(filepath.Join(link, "inner")) == filepath.Join(real, "inner"), "a folder below the link")
	expect(t, CanonicalFolder(filepath.Join(link, "missing", "sub")) == filepath.Join(real, "missing", "sub"), "a missing folder below the link")
	// A link that leads nowhere does not exist: its name is kept as typed.
	dangling := filepath.Join(dir.folder, "dangling")
	check(t, os.Symlink(filepath.Join(dir.folder, "gone"), dangling))
	expect(t, CanonicalFolder(filepath.Join(dangling, "x")) == filepath.Join(dangling, "x"), "a dangling link: %q", CanonicalFolder(filepath.Join(dangling, "x")))
	if runtime.GOOS != "windows" {
		// `..` right after a symlink leaves the link's target, not the folder the link sits in.
		elsewhere := filepath.Join(dir.folder, "elsewhere", "deep")
		check(t, os.MkdirAll(elsewhere, 0o755))
		check(t, os.MkdirAll(filepath.Join(dir.folder, "elsewhere", "sibling"), 0o755))
		jump := filepath.Join(dir.folder, "jump")
		check(t, os.Symlink(elsewhere, jump))
		typed := jump + "/../sibling"
		expect(t, CanonicalFolder(typed) == filepath.Join(dir.folder, "elsewhere", "sibling"), "dot-dot after a link: %q", CanonicalFolder(typed))
	}
}

func TestPaths_CanonicalFolderHasTheNamesAsStoredOnACaseInsensitiveVolume(t *testing.T) {
	dir := newTempDir(t)
	upper := filepath.Join(dir.folder, "TROY Folder")
	check(t, os.MkdirAll(upper, 0o755))
	lower := filepath.Join(dir.folder, "troy folder")
	if _, err := os.Stat(lower); err != nil {
		t.Skip("this volume tells names apart by case, so there is no second spelling to resolve")
	}
	expect(t, CanonicalFolder(lower) == upper, "%q", CanonicalFolder(lower))
	expect(t, CanonicalFolder(filepath.Join(lower, "missing")) == filepath.Join(upper, "missing"), "below it: %q", CanonicalFolder(filepath.Join(lower, "missing")))
}

// A process whose HOME was pointed somewhere else, a test or a sandbox, stays there: the
// database it finds by default is never the person's real one.
func TestPaths_TheHomeFolderIsWhereHOMEPoints(t *testing.T) {
	dir := newTempDir(t)
	variable := "HOME"
	if runtime.GOOS == "windows" {
		variable = "USERPROFILE"
	}
	t.Setenv(variable, dir.folder)
	t.Setenv("TROY_DB", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("LOCALAPPDATA", "")
	expect(t, HomeDir() == dir.folder, "HomeDir() = %q", HomeDir())
	expect(t, ExpandTilde("~") == dir.folder, "ExpandTilde(~) = %q", ExpandTilde("~"))
	expect(t, strings.HasPrefix(DefaultPath(), dir.folder), "the default database is outside the home folder it was given: %s", DefaultPath())
	store := openStore(t, "~/sub/troy.db", Options{})
	expect(t, strings.HasPrefix(store.Path(), dir.folder) && pathExists(filepath.Join(dir.folder, "sub", "troy.db")), "opened %q", store.Path())
}
