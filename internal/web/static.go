package web

import (
	"embed"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
)

// The web app: plain HTML, CSS and ES modules, embedded in the binary and served at `/`.
// The files hold no data, so they are served without the session cookie.

//go:embed all:assets
var embeddedFiles embed.FS

// AssetsEnv names a folder to serve the app from instead of the embedded copy, for working on
// the app without rebuilding the binary.
const AssetsEnv = "TROY_UI_ASSETS"

// What a page of the app may load: its own files and nothing else. No inline scripts; inline
// styles are allowed because the app sets them through the DOM.
const appPolicy = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self'; " +
	"font-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

// What an API answer may load if a browser ever shows it as a page: nothing.
const lockedPolicy = "default-src 'none'; frame-ancestors 'none'"

// The types the app's files are served as. Fixed here rather than asked from the system,
// whose table differs from machine to machine (on Windows it comes from the registry).
var contentTypes = map[string]string{
	".html":        "text/html; charset=utf-8",
	".js":          "text/javascript; charset=utf-8",
	".mjs":         "text/javascript; charset=utf-8",
	".css":         "text/css; charset=utf-8",
	".json":        "application/json; charset=utf-8",
	".map":         "application/json; charset=utf-8",
	".webmanifest": "application/manifest+json; charset=utf-8",
	".svg":         "image/svg+xml",
	".png":         "image/png",
	".jpg":         "image/jpeg",
	".jpeg":        "image/jpeg",
	".gif":         "image/gif",
	".webp":        "image/webp",
	".ico":         "image/x-icon",
	".woff":        "font/woff",
	".woff2":       "font/woff2",
	".ttf":         "font/ttf",
	".txt":         "text/plain; charset=utf-8",
}

// embeddedAssets is the app as built into the binary.
func embeddedAssets() fs.FS {
	files, err := fs.Sub(embeddedFiles, "assets")
	if err != nil {
		panic(err) // the folder is named in the embed directive above
	}
	return files
}

// chooseAssets is the app's files: the folder TROY_UI_ASSETS names when it is set, otherwise the
// embedded copy. folder is empty for the embedded copy.
func chooseAssets(getenv func(string) string) (files fs.FS, folder string, err error) {
	folder = strings.TrimSpace(getenv(AssetsEnv))
	if folder == "" {
		return embeddedAssets(), "", nil
	}
	info, err := os.Stat(folder)
	if err != nil || !info.IsDir() {
		return nil, "", fmt.Errorf("%s names %s, which is not a folder", AssetsEnv, folder)
	}
	return os.DirFS(folder), folder, nil
}

// assetName is the file a request path asks for, or "" when the path can name none.
func assetName(requestPath string) string {
	if requestPath == "/" {
		return "index.html"
	}
	name := strings.TrimPrefix(requestPath, "/")
	// One spelling per file: no "..", no empty or dot elements, and nothing a Windows disk
	// would read as a separator, a drive or a stream.
	if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\:\x00") {
		return ""
	}
	return name
}

// serveStatic answers GET and HEAD for the app's files. A folder is not listed, and anything
// that is not a file of the app is 404.
func (s *server) serveStatic(w http.ResponseWriter, r *http.Request) {
	missing := func() {
		writeError(w, http.StatusNotFound, kindNotFound, "No such file: "+r.URL.Path+".")
	}
	name := assetName(r.URL.Path)
	if name == "" {
		missing()
		return
	}
	info, err := fs.Stat(s.assets, name)
	if err != nil || !info.Mode().IsRegular() {
		missing()
		return
	}
	data, err := fs.ReadFile(s.assets, name)
	if err != nil {
		missing()
		return
	}
	kind, known := contentTypes[strings.ToLower(path.Ext(name))]
	if !known {
		kind = "application/octet-stream"
	}
	header := w.Header()
	header.Set("Content-Type", kind)
	header.Set("Content-Length", strconv.Itoa(len(data)))
	header.Set("Content-Security-Policy", appPolicy)
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}
