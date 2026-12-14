package mcp

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sjk0503/troy/internal/core"
	"github.com/sjk0503/troy/internal/sessions"
)

// Remote mode: a server resolves the client's folders from the place the client examined on
// its own machine, never from its own disk (docs/REMOTE.md, "No folders on the server").

// newRemoteHarness is one session of a server (ServerOptions.Remote) told place, or no place.
func newRemoteHarness(t *testing.T, store *core.Store, place *Place) *harness {
	t.Helper()
	if store == nil {
		store = memoryStore(t, "")
	}
	server := NewServer(ServerOptions{Store: store, Tag: "abc", Remote: true})
	t.Cleanup(server.Close)
	server.SetPlace(place)
	return &harness{t: t, server: server, store: store, nextID: 1}
}

// overHeader is place as a server receives it: encoded by the client, decoded by the server.
func overHeader(t *testing.T, place Place) *Place {
	t.Helper()
	text := must(EncodePlace(place))(t)
	decoded := must(DecodePlace(text))(t)
	return &decoded
}

// MARK: The header

func TestPlaceTravelsAsBase64URLJSON(t *testing.T) {
	place := Place{
		Folder: "/Users/me/dev/shop/web", Canonical: "/Users/me/dev/shop/web", Home: "/Users/me", System: "darwin",
		Repository: "root", Root: "/Users/me/dev/shop", Enclosing: []string{"/Users/me/dev"},
		Worktree: "/Users/me/dev/shop-feature", Link: "/Users/me/dev/shop",
	}
	text := must(EncodePlace(place))(t)
	expect(t, !strings.ContainsAny(text, "=+/"), "base64url without padding: %s", text)
	decoded := must(DecodePlace(text))(t)
	expect(t, reflect.DeepEqual(decoded, place), "the place comes back as it went: %+v", decoded)

	// Members a newer bridge adds are ignored.
	raw := base64.RawURLEncoding.EncodeToString([]byte(`{"folder":"/a/b","canonical":"/a/b","later":{"x":1}}`))
	equal(t, must(DecodePlace(raw))(t).Folder, "/a/b")

	// What a bridge sends is what ExaminePlace found, and it survives the trip too.
	dir := newRepoDir(t)
	root := dir.folder("app", true)
	examined := ExaminePlace(dir.folder("app/src"), elsewhere(t))
	expect(t, examined.Repository == "root" && examined.Root == root && examined.Link == root && examined.Refusal == "",
		"a folder in a repository: %+v", examined)
	expect(t, reflect.DeepEqual(*overHeader(t, examined), examined), "an examined place survives the header")
}

func TestPlaceThatDoesNotDecodeIsRefused(t *testing.T) {
	encoded := func(text string) string { return base64.RawURLEncoding.EncodeToString([]byte(text)) }
	for _, c := range []struct{ text, want string }{
		{"not base64!", "not base64url"},
		{base64.URLEncoding.EncodeToString([]byte(`{"folder":"/a/b"}`)), "not base64url"},
		{base64.StdEncoding.EncodeToString([]byte(`{"folder":"/a/b/c?d>"}`)), "not base64url"},
		{encoded("[1]"), "not a JSON object"},
		{encoded(`{"folder":1}`), "not a JSON object"},
		{encoded("null"), "names no folder"},
		{encoded("{}"), "names no folder"},
		{encoded(`{"folder":"/a"}`), "no canonical spelling"},
		{encoded(`{"folder":"/a","canonical":"/a","repository":"maybe"}`), "repository is not"},
		{encoded(`{"folder":"/a","canonical":"/a","repository":"root"}`), "names no root"},
		{encoded(`{"folder":"/a","canonical":"/a","repository":"undetermined"}`), "names no folder for it"},
		{encoded(`{"folder":"/a","canonical":"/a","refusal":"sometimes"}`), "refusal is not"},
		{encoded(`{"folder":"/a","canonical":"/a","unlinked":"never"}`), "unlinked is not"},
	} {
		_, err := DecodePlace(c.text)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: got %v, want an error with %q", c.text, err, c.want)
		}
	}
}

// MARK: The same answers as a local server

// placeSetup is a folder tree: a session works in folder; root is the project root an
// argument may name besides the folder ("" when the folder is its own); prepare puts into a
// store what was there before the session.
type placeSetup struct {
	name, folder, home, root string
	prepare                  func(t *testing.T, store *core.Store)
	// remember stands for git's answer about a `.git` file, which is kept for a short while only.
	remember func()
}

func withProject(name, folder string) func(t *testing.T, store *core.Store) {
	return func(t *testing.T, store *core.Store) {
		t.Helper()
		must(store.CreateProject(name, "", []string{folder}))(t)
	}
}

// placeSetups builds the folder trees of the equivalence test.
func placeSetups(t *testing.T) []placeSetup {
	var setups []placeSetup
	add := func(setup placeSetup) { setups = append(setups, setup) }

	linked := newRepoDir(t)
	app := linked.folder("app", true)
	add(placeSetup{name: "a repository with a project", folder: linked.folder("app/src/deep"), home: elsewhere(t), root: app,
		prepare: withProject("App", app)})

	pending := newRepoDir(t)
	add(placeSetup{name: "a repository without a project", folder: pending.folder("shop/web"), home: elsewhere(t),
		root: pending.folder("shop", true)})

	inner := newRepoDir(t)
	site := inner.folder("site", true)
	docs := inner.folder("site/docs")
	add(placeSetup{name: "a link inside the repository", folder: docs, home: elsewhere(t), root: site,
		prepare: func(t *testing.T, store *core.Store) {
			withProject("Site", site)(t, store)
			withProject("Docs", docs)(t, store)
		}})

	// A linked worktree, set up as git leaves it, with git's answer remembered.
	simulated := newRepoDir(t)
	main := simulated.folder("main/app", true)
	simulated.folder("main/app/.git/worktrees/feature")
	simulated.write(filepath.Join(main, ".git", "worktrees", "feature", "commondir"), "../..\n")
	worktree := simulated.folder("trees/feature")
	simulated.gitFile(worktree, filepath.Join(main, ".git", "worktrees", "feature"))
	add(placeSetup{name: "a linked worktree", folder: simulated.folder("trees/feature/src"), home: elsewhere(t), root: main,
		prepare: withProject("Trees", simulated.at("trees")), remember: func() { rememberRepository(worktree, main, true) }})

	nested := newRepoDir(t)
	outer := nested.folder("outer", true)
	library := nested.folder("outer/vendor/library", true)
	add(placeSetup{name: "a repository nested in another", folder: nested.folder("outer/vendor/library/src"), home: elsewhere(t),
		root: library, prepare: withProject("Outer", outer)})

	lost := newRepoDir(t)
	tree := lost.folder("wt")
	lost.gitFile(tree, lost.at("gone/.git/worktrees/wt"))
	add(placeSetup{name: "a worktree git cannot name the main folder of", folder: lost.folder("wt/src"), home: elsewhere(t), root: tree,
		remember: func() { rememberRepository(tree, "", false) }})

	unanswered := newRepoDir(t)
	work := unanswered.folder("dev/work")
	api := unanswered.folder("dev/work/api")
	unanswered.gitFile(api, unanswered.folder("meta/api.git"))
	add(placeSetup{name: "a repository git cannot answer for", folder: api, home: unanswered.path, root: api,
		prepare: withProject("Work", work), remember: func() { rememberRepository(api, "", false) }})

	plain := newRepoDir(t)
	add(placeSetup{name: "a work folder in no repository", folder: plain.folder("dev/notes"), home: plain.path})

	below := newRepoDir(t)
	notes := below.folder("dev/notes")
	add(placeSetup{name: "a folder below a linked work folder", folder: below.folder("dev/notes/cs"), home: below.path,
		prepare: withProject("Notes", notes)})

	holder := newRepoDir(t)
	add(placeSetup{name: "a folder that holds projects", folder: holder.folder("dev"), home: holder.path})

	home := newRepoDir(t)
	add(placeSetup{name: "the home folder", folder: home.path, home: home.path})

	outside := newRepoDir(t)
	if plainFolderRefusal(outside.folder("plain"), elsewhere(t)) != NoRefusal {
		add(placeSetup{name: "a folder Troy takes no project for", folder: outside.at("plain"), home: elsewhere(t)})
	}

	archived := newRepoDir(t)
	old := archived.folder("old", true)
	add(placeSetup{name: "a repository of an archived project", folder: archived.folder("old/src"), home: elsewhere(t), root: old,
		prepare: func(t *testing.T, store *core.Store) {
			project := must(store.CreateProject("Old", "", []string{old}))(t)
			status := core.ProjectArchived
			must(store.UpdateProject(project.ID, core.ProjectPatch{Status: &status}))(t)
		}})

	if _, ok := gitExecutable(); ok {
		real := newRepoDir(t)
		repository := real.repository("main/app")
		feature := real.at("elsewhere/app-feature")
		real.git(repository, "worktree", "add", "-q", "-b", "feature", feature)
		add(placeSetup{name: "a worktree made by git", folder: feature, home: elsewhere(t), root: repository})
	}
	return setups
}

// steppingStore is an in-memory store whose clock moves on by a millisecond at every reading.
func steppingStore(t *testing.T, started time.Time) *core.Store {
	t.Helper()
	readings := 0
	store, err := core.Open(":memory:", core.Options{Now: func() time.Time {
		readings++
		return started.Add(time.Duration(readings) * time.Millisecond)
	}})
	check(t, err)
	t.Cleanup(func() { store.Close() })
	return store
}

// placeCalls are the calls a session makes, in order: reading, saving to the folder and to its
// root, creating projects.
func placeCalls(setup placeSetup) []struct {
	tool      string
	arguments map[string]any
} {
	type call = struct {
		tool      string
		arguments map[string]any
	}
	calls := []call{
		{"troy_context", nil},
		{"troy_context", args{"project": setup.folder}},
		{"troy_projects", nil},
		{"troy_search", args{"query": "note"}},
		{"troy_search", args{"query": "note", "project": setup.folder}},
	}
	if setup.root != "" {
		calls = append(calls, call{"troy_context", args{"project": setup.root}})
	}
	if below, ok := core.PathBelow(setup.home, setup.folder); ok {
		calls = append(calls, call{"troy_context", args{"project": filepath.Join(append([]string{"~"}, below...)...)}})
	}
	calls = append(calls,
		call{"troy_save", args{"project": setup.folder, "kind": "note", "title": "First note"}},
		call{"troy_save", args{"project": setup.folder, "records": list{
			map[string]any{"kind": "task", "title": "A task", "status": "doing"},
			map[string]any{"kind": "note", "title": "Its note", "parent": "@1"},
		}}},
	)
	if setup.root != "" {
		calls = append(calls, call{"troy_save", args{"project": setup.root, "kind": "decision", "title": "Second note"}})
	}
	calls = append(calls,
		call{"troy_context", nil},
		call{"troy_search", args{"query": "note"}},
		call{"troy_projects", nil},
		call{"troy_new_project", args{"name": "Fresh"}},
		call{"troy_new_project", args{"name": "Here", "path": "."}},
		call{"troy_new_project", args{"name": "Again", "path": setup.folder}},
	)
	if setup.root != "" {
		calls = append(calls, call{"troy_new_project", args{"name": "Rooted", "path": setup.root}})
	}
	return append(calls, call{"troy_projects", nil}, call{"troy_context", nil})
}

func TestPlaceRemoteAnswersAsALocalServer(t *testing.T) {
	for _, setup := range placeSetups(t) {
		t.Run(setup.name, func(t *testing.T) {
			// `~` in an argument is the home folder of the process locally, and the place's remotely.
			t.Setenv("HOME", setup.home)
			t.Setenv("USERPROFILE", setup.home)
			if setup.remember != nil {
				setup.remember()
			}
			// Both stores stamp their writes alike, so that lists ordered by time come out alike.
			started := time.Now()
			local := newHarness(t, harnessOptions{store: steppingStore(t, started), workingDirectory: setup.folder, home: setup.home})
			remote := newRemoteHarness(t, steppingStore(t, started), overHeader(t, ExaminePlace(setup.folder, setup.home)))
			if setup.prepare != nil {
				setup.prepare(t, local.store)
				setup.prepare(t, remote.store)
			}
			for _, call := range placeCalls(setup) {
				localText, localError := local.call(call.tool, call.arguments)
				remoteText, remoteError := remote.call(call.tool, call.arguments)
				if localText != remoteText || localError != remoteError {
					t.Errorf("%s %v:\nlocal (error %v):\n%s\nremote (error %v):\n%s",
						call.tool, call.arguments, localError, localText, remoteError, remoteText)
				}
			}
			expect(t, local.projectCount(true) == remote.projectCount(true), "as many projects on both")
		})
	}
}

// MARK: Remote rules

func TestPlaceRemoteRefusesFoldersItCannotSee(t *testing.T) {
	dir := newRepoDir(t)
	root := dir.folder("shop", true)
	folder := dir.folder("shop/web")
	other := dir.folder("other", true)
	h := newRemoteHarness(t, nil, overHeader(t, ExaminePlace(folder, elsewhere(t))))
	h.newProject("Other", other)
	refusal := "This Troy runs on a server and cannot see " + other + ": it knows only the folder this session works in (" + folder +
		") and its project root. Name the project by id or exact name instead. Projects: #1 Other."
	equal(t, h.fails("troy_context", args{"project": other}), refusal)
	equal(t, h.fails("troy_save", args{"project": other, "kind": "note", "title": "x"}), refusal)
	equal(t, h.fails("troy_search", args{"query": "x", "project": other}), refusal)
	// Not even the folder the repository sits in, nor one the place's home leads to.
	contains(t, h.fails("troy_context", args{"project": dir.path}), "cannot see "+dir.path+":")
	contains(t, h.fails("troy_context", args{"project": "~/shop"}), "cannot see ~/shop:")
	equal(t, h.fails("troy_new_project", args{"name": "Elsewhere", "path": other}),
		"This Troy runs on a server and cannot see "+other+", so it cannot link it: it can link only the folder this session works in ("+folder+") or its project root.")
	contains(t, h.fails("troy_new_project", args{"name": "Up", "path": ".." + separator + ".."}), "cannot see .."+separator+"..,")
	expect(t, h.projectCount(true) == 1, "nothing was created")
	// The place's own folder and its root are known, in any spelling.
	hasPrefix(t, h.ok("troy_context", args{"project": folder + separator}), pendingStart(root))
	hasPrefix(t, h.ok("troy_context", args{"project": folder + separator + ".." + separator + "web" + separator + "."}), pendingStart(root))
	contains(t, h.ok("troy_save", args{"project": root, "kind": "note", "title": "x"}), `Created project #2 "shop", linked to `+root+".")
	// A name or an id is never a folder.
	contains(t, h.ok("troy_context", args{"project": "Other"}), `Project #1 "Other"`)
}

func TestPlaceRemoteWithoutAPlaceNeedsTheProjectNamed(t *testing.T) {
	h := newRemoteHarness(t, nil, nil)
	equal(t, h.ok("troy_context", nil),
		"This Troy runs on a server and was told no working folder, so each call names its project. Pass \"project\": an id or the exact name.\n"+
			"No projects yet. Create one with troy_new_project {\"name\":\"…\"}.")
	equal(t, h.fails("troy_save", args{"kind": "note", "title": "x"}),
		`"project" is required: an id or the exact name. This Troy runs on a server and was told no working folder, so each call names its project. There are no projects yet; create one with troy_new_project.`)
	shop := fixedPath("Users", "me", "dev", "shop")
	h.newProject("Shop", shop)
	equal(t, h.fails("troy_save", args{"kind": "note", "title": "x"}),
		`"project" is required: an id or the exact name. This Troy runs on a server and was told no working folder, so each call names its project. Projects: #1 Shop.`)
	context := h.ok("troy_context", nil)
	hasPrefix(t, context, "This Troy runs on a server and was told no working folder, so each call names its project. Pass \"project\": an id or the exact name.\n1 project:\n#1 Shop: 0 records")
	contains(t, context, "folders: "+shop)
	contains(t, h.ok("troy_save", args{"project": "Shop", "kind": "note", "title": "Saved by name"}), "in project #1 Shop.")
	hasPrefix(t, h.ok("troy_context", args{"project": 1}), `Project #1 "Shop"`)
	// Without a place the server knows no folder, not even a linked one.
	contains(t, h.fails("troy_context", args{"project": shop}), "This Troy runs on a server and cannot see "+shop+". Name the project by id or exact name instead.")
	lacks(t, h.ok("troy_projects", nil), "this folder")
	contains(t, h.ok("troy_search", args{"query": "saved"}), "in all projects:")
	equal(t, h.ok("troy_new_project", args{"name": "Cloud"}),
		`Created project #2 "Cloud". It is not linked to a folder: this Troy runs on a server and was told no working folder. Use "project": 2 in troy_save.`)
	contains(t, h.fails("troy_new_project", args{"name": "Linked", "path": shop}), `Leave "path" out to create the project without a folder.`)
	expect(t, h.projectCount(true) == 2, "only what was asked for")
}

func TestPlaceRemoteInstructionsSayToNameTheProject(t *testing.T) {
	instructions := func(h *harness) (handshake, discovered string) {
		h.t.Helper()
		handshake = str(h.rpc("initialize", map[string]any{"protocolVersion": "2025-11-25"}), "result", "instructions")
		discovered = str(h.rpc("server/discover", map[string]any{"_meta": map[string]any{versionKey: ModernVersion}}), "result", "instructions")
		return handshake, discovered
	}
	remote := newRemoteHarness(t, nil, nil)
	handshake, discovered := instructions(remote)
	equal(t, handshake, RemoteInstructions)
	equal(t, discovered, RemoteInstructions)
	contains(t, RemoteInstructions, "on the user's server")
	contains(t, RemoteInstructions, "name the project in every call by id or exact name (troy_projects lists them)")
	// A bridge tells the place: the session is as a local one.
	place := ExaminePlace(newRepoDir(t).folder("app", true), elsewhere(t))
	remote.server.SetPlace(&place)
	handshake, discovered = instructions(remote)
	equal(t, handshake, Instructions)
	equal(t, discovered, Instructions)
	handshake, _ = instructions(newHarness(t, harnessOptions{}))
	equal(t, handshake, Instructions)
}

func TestPlaceRemoteTakesNothingFromItsOwnProcess(t *testing.T) {
	t.Setenv("TROY_AGENT", "from-the-server")
	t.Setenv("TROY_PROJECT", "Shop")
	// A local server takes both from its environment.
	store := memoryStore(t, "")
	local := NewServer(ServerOptions{Store: store, Tag: "abc", WorkingDirectory: nowhere(), Home: elsewhere(t)})
	t.Cleanup(local.Close)
	equal(t, local.AgentLabel(), "from-the-server")

	// The test runs in a folder of this repository: a remote server must not take it either.
	h := newRemoteHarness(t, nil, nil)
	equal(t, h.server.AgentLabel(), "agent/abc")
	h.newProject("Shop")
	hasPrefix(t, h.ok("troy_context", nil), "This Troy runs on a server and was told no working folder")
	contains(t, h.fails("troy_save", args{"kind": "note", "title": "x"}), `"project" is required`)

	initialize := func(client string) {
		h.rpc("initialize", map[string]any{"protocolVersion": "2025-11-25", "clientInfo": map[string]any{"name": client}})
	}
	initialize("Claude Code")
	equal(t, h.server.AgentLabel(), "claude-code/abc")
	// The client's TROY_AGENT replaces the label, also when the client names itself later.
	h.server.SetAgentOverride("pinned/1")
	equal(t, h.server.AgentLabel(), "pinned/1")
	initialize("Codex")
	equal(t, h.server.AgentLabel(), "pinned/1")
	h.rpc("ping", map[string]any{"_meta": map[string]any{versionKey: ModernVersion, infoKey: map[string]any{"name": "Gemini"}}})
	equal(t, h.server.AgentLabel(), "pinned/1")
	id := h.save(1, "task", "Claimed under the client's label", args{"status": "doing"})
	record := must(h.store.Record(id))(t)
	expect(t, record.Source == "pinned/1" && record.Assignee != nil && *record.Assignee == "pinned/1",
		"written as pinned/1: source %s", record.Source)
	h.server.SetAgentOverride("")
	equal(t, h.server.AgentLabel(), "gemini/abc")
}

func TestPlaceLocalServerIgnoresPlaceAndAgentOverride(t *testing.T) {
	dir := newRepoDir(t)
	app := dir.folder("app", true)
	h := newHarness(t, harnessOptions{workingDirectory: app})
	h.newProject("App", app)
	before := h.ok("troy_context", nil)
	hasPrefix(t, before, `Project #1 "App"`)
	other := ExaminePlace(dir.folder("other", true), elsewhere(t))
	h.server.SetPlace(&other)
	h.server.SetAgentOverride("pinned/1")
	equal(t, h.ok("troy_context", nil), before)
	equal(t, h.server.AgentLabel(), "agent/abc")
	equal(t, str(h.rpc("initialize", map[string]any{"protocolVersion": "2025-11-25"}), "result", "instructions"), Instructions)
}

// The texts that say where Troy takes work folders from are the client's system's.
func TestPlaceRemoteSpeaksOfTheClientsSystem(t *testing.T) {
	system := "windows"
	if runtime.GOOS == "windows" {
		system = "darwin"
	}
	dir := newRepoDir(t)
	folder := dir.folder("plain")
	place := ExaminePlace(folder, elsewhere(t))
	if place.Refusal != "not-for-work" {
		t.Skipf("the temporary folder %s is where Troy takes work folders from on this machine", folder)
	}
	place.System = system
	h := newRemoteHarness(t, nil, &place)
	equal(t, h.fails("troy_save", args{"project": folder, "kind": "note", "title": "x"}), saveRefusalFor(system, folder, NotForWork))
}

func TestPlaceWithPathsNoClientCouldSendIsRefused(t *testing.T) {
	encode := func(place Place) string { return must(EncodePlace(place))(t) }
	good := Place{Folder: "/Users/me/dev/shop", Canonical: "/Users/me/dev/shop", Home: "/Users/me", System: "darwin",
		Repository: "root", Root: "/Users/me/dev/shop", Enclosing: []string{"/Users/me/dev"}, Link: "/Users/me/dev/shop"}
	_, err := DecodePlace(encode(good))
	expect(t, err == nil, "a good place decodes: %v", err)

	with := func(change func(p *Place)) string {
		p := good
		p.Enclosing = append([]string(nil), good.Enclosing...)
		change(&p)
		return encode(p)
	}
	long := "/" + strings.Repeat("a", 4096)
	many := make([]string, 65)
	for i := range many {
		many[i] = "/a"
	}
	for name, text := range map[string]string{
		"relative folder":       with(func(p *Place) { p.Folder = "shop" }),
		"relative canonical":    with(func(p *Place) { p.Canonical = "../x" }),
		"dotdot":                with(func(p *Place) { p.Folder = "/Users/me/../you" }),
		"trailing slash":        with(func(p *Place) { p.Folder = "/Users/me/dev/shop/" }),
		"double slash":          with(func(p *Place) { p.Worktree = "/Users//me" }),
		"tilde":                 with(func(p *Place) { p.Home = "~/me" }),
		"tilde folder":          with(func(p *Place) { p.Folder = "~" }),
		"too long":              with(func(p *Place) { p.Folder = long }),
		"too many enclosing":    with(func(p *Place) { p.Enclosing = many }),
		"enclosing relative":    with(func(p *Place) { p.Enclosing = []string{"dev"} }),
		"root is top":           with(func(p *Place) { p.Root = "/" }),
		"link is top":           with(func(p *Place) { p.Link = "/" }),
		"root is home":          with(func(p *Place) { p.Root = "/Users/me" }),
		"link is home":          with(func(p *Place) { p.Link = "/Users/me" }),
		"windows relative":      with(func(p *Place) { p.System = "windows"; p.Folder = `dev\shop` }),
		"windows on posix path": with(func(p *Place) { p.System = "windows" }),
	} {
		if _, err := DecodePlace(text); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}

	windows := Place{Folder: `C:\Users\me\dev\shop`, Canonical: `C:\Users\me\dev\shop`, Home: `C:\Users\me`, System: "windows",
		Repository: "root", Root: `C:\Users\me\dev\shop`, Link: `C:\Users\me\dev\shop`, Worktree: `\\server\share\shop`}
	_, err = DecodePlace(encode(windows))
	expect(t, err == nil, "a Windows place decodes on any system: %v", err)
	// A `~` inside a name is part of a real path: a Windows short name, or a folder `a~b`.
	short := windows
	short.Home, short.Folder, short.Canonical = `C:\Users\RUNNER~1`, `C:\Users\RUNNER~1\dev\shop`, `C:\Users\RUNNER~1\dev\shop`
	_, err = DecodePlace(encode(short))
	expect(t, err == nil, "a Windows short name decodes: %v", err)
	_, err = DecodePlace(with(func(p *Place) { p.Folder, p.Canonical = "/Users/me/dev/a~b", "/Users/me/dev/a~b" }))
	expect(t, err == nil, "a folder with a ~ in its name decodes: %v", err)
	windows.Root = `C:\`
	_, err = DecodePlace(encode(windows))
	expect(t, err != nil, "a Windows drive root is no root")
	windows.Root = `C:\Users\me\dev\shop`
	windows.Link = `C:\Users\me\dev\shop\..\x`
	_, err = DecodePlace(encode(windows))
	expect(t, err != nil, "an unclean Windows path is refused")
}

func openFiles(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir("/dev/fd")
	if err != nil {
		t.Skip("no /dev/fd on this system")
	}
	return len(entries)
}

func TestPlaceAgentOverrideNeverPilesUpOpenFiles(t *testing.T) {
	registry := sessions.OpenFolder(filepath.Join(t.TempDir(), "sessions"))
	server := NewServer(ServerOptions{Store: memoryStore(t, ""), Tag: "abc", Remote: true, Sessions: registry})
	t.Cleanup(server.Close)

	expect(t, server.SetAgentOverride("pinned/1"), "first value")
	expect(t, server.SetAgentOverride("pinned/1"), "the same value again")
	baseline := openFiles(t)
	expect(t, server.SetAgentOverride("pinned/1"), "and again")
	expect(t, openFiles(t) == baseline, "unchanged: %d vs %d", openFiles(t), baseline)
	names := func() int { entries, _ := os.ReadDir(registry.Dir()); return len(entries) }
	filesBefore := names()
	// A client that flips between two labels, many times: nothing is opened a second time.
	expect(t, server.SetAgentOverride("pinned/2"), "second value")
	expect(t, server.SetAgentOverride(""), "no value")
	server.AgentLabel()
	afterFirstRound := openFiles(t)
	files := names()
	for round := 0; round < 20; round++ {
		expect(t, server.SetAgentOverride("pinned/1"), "back")
		expect(t, server.SetAgentOverride("pinned/2"), "and forth")
	}
	expect(t, openFiles(t) == afterFirstRound, "unchanged: %d vs %d", openFiles(t), afterFirstRound)
	expect(t, names() == files, "unchanged: %d vs %d", names(), files)
	expect(t, files >= filesBefore, "registered")

	// The fifth distinct value is refused and changes nothing.
	expect(t, server.SetAgentOverride("pinned/3"), "third")
	expect(t, server.SetAgentOverride("pinned/4"), "fourth")
	expect(t, !server.SetAgentOverride("pinned/5"), "fifth is refused")
	equal(t, server.AgentLabel(), "pinned/4")
	expect(t, server.SetAgentOverride("pinned/1"), "a value it has used is still accepted")
}
