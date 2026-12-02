package web

import (
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestAppFilesAreServedWithTheirTypes(t *testing.T) {
	h := newHarness(t)
	assets := testAssets()
	for path, want := range map[string]struct{ file, kind string }{
		"/":                   {"index.html", "text/html; charset=utf-8"},
		"/index.html":         {"index.html", "text/html; charset=utf-8"},
		"/js/main.js":         {"js/main.js", "text/javascript; charset=utf-8"},
		"/js/worker.mjs":      {"js/worker.mjs", "text/javascript; charset=utf-8"},
		"/css/app.css":        {"css/app.css", "text/css; charset=utf-8"},
		"/favicon.svg":        {"favicon.svg", "image/svg+xml"},
		"/js/data/kinds.json": {"js/data/kinds.json", "application/json; charset=utf-8"},
		// A kind of file the server has no type for is still not guessed at.
		"/notes.xyz": {"notes.xyz", "application/octet-stream"},
		// A query changes nothing.
		"/js/main.js?v=3": {"js/main.js", "text/javascript; charset=utf-8"},
	} {
		got := h.get(path, without("Authorization")).ok()
		if kind := got.header.Get("Content-Type"); kind != want.kind {
			t.Errorf("%s: Content-Type %q, want %q", path, kind, want.kind)
		}
		if string(got.body) != string(assets[want.file].Data) {
			t.Errorf("%s: got %q, want the file %s", path, got.body, want.file)
		}
		if got.header.Get("Content-Length") != strconv.Itoa(len(got.body)) {
			t.Errorf("%s: Content-Length %q for %d bytes", path, got.header.Get("Content-Length"), len(got.body))
		}
		head := h.request(http.MethodHead, path, nil)
		if head.status != http.StatusOK || len(head.body) != 0 || head.header.Get("Content-Type") != want.kind {
			t.Errorf("HEAD %s: status %d, %d bytes, type %q", path, head.status, len(head.body), head.header.Get("Content-Type"))
		}
	}
}

func TestOnlyFilesOfTheAppAreServed(t *testing.T) {
	h := newHarness(t)
	for _, path := range []string{
		// Folders are not listed, with or without the slash.
		"/js", "/js/", "/css", "/css/", "/js/data", "/js/data/",
		// Nothing that is not there, and no page for the app's own routes (it uses the hash).
		"/missing.js", "/js/missing.js", "/index", "/p/3/now", "/favicon.ico", "/.git/config",
		// No way out of the folder, however it is spelled.
		"/../web.go", "/js/../../web.go", "/%2e%2e/web.go", "/js/%2e%2e/%2e%2e/web.go", "/..%2fweb.go",
		"/js/..", "/./index.html", "//index.html", "/js//main.js", "/js/./main.js",
		`/js\main.js`, `/..\web.go`, "/C:/Windows/win.ini", "/js/main.js/", "/index.html/extra",
		"/js/main.js%00.css",
	} {
		got := h.get(path)
		message := got.wantError(http.StatusNotFound, kindNotFound)
		if strings.Contains(string(got.body), "package web") || message == "" {
			t.Errorf("%s: served something it should not: %s", path, got.body)
		}
	}
}

func TestAssetNameAcceptsOneSpellingPerFile(t *testing.T) {
	for path, want := range map[string]string{
		"/":                    "index.html",
		"/index.html":          "index.html",
		"/js/graph/index.js":   "js/graph/index.js",
		"/a b.txt":             "a b.txt",
		"/한글.svg":              "한글.svg",
		"":                     "",
		"/..":                  "",
		"/a/../b":              "",
		"/a//b":                "",
		"/a/./b":               "",
		"/a/":                  "",
		"//a":                  "",
		`/a\b`:                 "",
		"/c:/x":                "",
		"/a\x00b":              "",
		"/js/main.js:stream":   "",
		"/.":                   "",
		"/...":                 "...",
		"/.hidden/config.json": ".hidden/config.json",
	} {
		if got := assetName(path); got != want {
			t.Errorf("assetName(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestEmbeddedAppHasItsPage(t *testing.T) {
	files := embeddedAssets()
	page, err := fs.ReadFile(files, "index.html")
	if err != nil {
		t.Fatalf("the embedded app has no index.html: %v", err)
	}
	if !strings.Contains(strings.ToLower(string(page)), "<!doctype html>") {
		t.Errorf("index.html does not look like a page: %q", string(page[:min(len(page), 60)]))
	}
	// What is not part of the app is not embedded with it.
	for _, outside := range []string{"web.go", "dev", "jstest", "assets"} {
		if _, err := fs.Stat(files, outside); err == nil {
			t.Errorf("%s is embedded with the app", outside)
		}
	}

	// And it is what a server serves when nothing else is asked for.
	h := newHarness(t, withAssets(files))
	got := h.get("/", without("Authorization")).ok()
	if string(got.body) != string(page) || got.header.Get("Content-Type") != "text/html; charset=utf-8" {
		t.Errorf("/ is not the embedded index.html")
	}
}

func TestAssetsCanBeServedFromAFolder(t *testing.T) {
	folder := t.TempDir()
	if err := os.MkdirAll(filepath.Join(folder, "js"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(folder, filepath.FromSlash(name)), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("index.html", "<!doctype html><p>from the folder</p>")
	write("js/main.js", "export const from = 'disk';")

	env := map[string]string{AssetsEnv: "  " + folder + "  "}
	files, used, err := chooseAssets(func(name string) string { return env[name] })
	if err != nil || used != folder {
		t.Fatalf("chooseAssets: folder %q, error %v; want %q", used, err, folder)
	}
	h := newHarness(t, withAssets(files))
	if got := h.get("/").ok(); !strings.Contains(string(got.body), "from the folder") {
		t.Errorf("/ is not the folder's index.html: %s", got.body)
	}
	// A file changed on disk is served as it is now: nothing is kept.
	write("js/main.js", "export const from = 'disk, edited';")
	if got := h.get("/js/main.js").ok(); !strings.Contains(string(got.body), "disk, edited") {
		t.Errorf("/js/main.js is not the file as edited: %s", got.body)
	}
	h.get("/js").wantError(http.StatusNotFound, kindNotFound)
	h.get("/../"+filepath.Base(folder)+"/index.html").wantError(http.StatusNotFound, kindNotFound)

	// Without the variable it is the embedded copy; a folder that is not there is said so.
	if _, used, err := chooseAssets(func(string) string { return "" }); err != nil || used != "" {
		t.Errorf("no variable: folder %q, error %v; want the embedded copy", used, err)
	}
	missing := filepath.Join(folder, "nowhere")
	if _, _, err := chooseAssets(func(string) string { return missing }); err == nil || !strings.Contains(err.Error(), AssetsEnv) || !strings.Contains(err.Error(), missing) {
		t.Errorf("a missing folder: error %v, want one that names the variable and the folder", err)
	}
	if _, _, err := chooseAssets(func(string) string { return filepath.Join(folder, "index.html") }); err == nil {
		t.Error("a file is not a folder to serve from")
	}
}
