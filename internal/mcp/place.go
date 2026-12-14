package mcp

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"

	"github.com/sjk0503/troy/internal/core"
)

// Place is what a Troy server needs to know about the folder a client works in, worked out on
// the client's own machine (ExaminePlace), because a server must never take its own file
// system for the client's. See docs/REMOTE.md, "No folders on the server".
//
// It holds facts of the file system and git only, never anything from a database: what
// ToolRuntime.folderState asks the disk about the working folder, and what troy_new_project
// asks it without a path. With them a server resolves the working folder, the folder's own
// path and its project root exactly as a local server would; it knows no other folder.
// Paths that the store compares are in the client's canonical spelling (core.CanonicalFolder),
// which a server cannot make.
//
// It travels as the Troy-Place header: EncodePlace and DecodePlace.
type Place struct {
	// Folder is the working folder, as the client's machine spells it.
	Folder string `json:"folder"`
	// Canonical is the one spelling the client's file system has for Folder.
	Canonical string `json:"canonical"`
	// Home is the client's home folder, for a `~` in a tool's arguments.
	Home string `json:"home,omitempty"`
	// System is the client's operating system (a GOOS value), for the texts that say where
	// Troy takes work folders from.
	System string `json:"system,omitempty"`
	// Repository is "root" when Folder is in a git repository whose root is known,
	// "undetermined" when the nearest `.git` is a file whose main folder git could not name,
	// and empty for none. The home folder and the top of a file system are never a root.
	Repository string `json:"repository,omitempty"`
	// Root is the repository's root, canonical: for "root" its main folder, for "undetermined"
	// without a Worktree the folder that holds the `.git` file.
	Root string `json:"root,omitempty"`
	// Enclosing are the canonical roots of the repositories Root is nested in, nearest first.
	Enclosing []string `json:"enclosing,omitempty"`
	// Worktree is the linked git worktree Folder is in, canonical.
	Worktree string `json:"worktree,omitempty"`
	// Undetermined is, spelled as under Folder, the folder that holds the `.git` file of a
	// repository or worktree whose main folder is not known; for messages.
	Undetermined string `json:"undetermined,omitempty"`
	// Refusal is, for a folder in no repository and no worktree, why Troy makes no project
	// for it on its own: "holds-projects" or "not-for-work"; empty when it does.
	Refusal string `json:"refusal,omitempty"`
	// Link is the folder troy_new_project links when it is given no path, canonical. When it
	// links none, Unlinked says why: "home" (the home folder or the top of a file system) or
	// "holder" (Folder holds projects), unless Repository is "undetermined", which refuses.
	Link     string `json:"link,omitempty"`
	Unlinked string `json:"unlinked,omitempty"`
}

// The names of the values of Place.Repository, Place.Refusal and Place.Unlinked.
const (
	placeRoot         = "root"
	placeUndetermined = "undetermined"
	placeHome         = "home"
	placeHolder       = "holder"
)

var refusalNames = map[Refusal]string{NoRefusal: "", HoldsProjects: "holds-projects", NotForWork: "not-for-work"}

// ExaminePlace looks at folder on this machine's file system and returns what a server needs
// to resolve it as a local server would. home is the person's home folder.
func ExaminePlace(folder, home string) Place {
	facts := examineFolder(folder, home)
	place := Place{
		Folder: folder, Canonical: core.CanonicalFolder(folder), Home: home, System: runtime.GOOS,
		Enclosing: facts.enclosing,
	}
	switch facts.repository {
	case repositoryRoot:
		place.Repository = placeRoot
	case repositoryUndetermined:
		place.Repository = placeUndetermined
	}
	if len(facts.roots) > 0 {
		place.Root = facts.roots[0]
	}
	if len(facts.worktree) > 0 {
		place.Worktree = core.CanonicalFolder(facts.worktree[0])
	}
	if facts.repository != repositoryRoot {
		place.Undetermined = facts.undetermined
	}
	if facts.repository == repositoryNone && len(facts.worktree) == 0 {
		refusal, _ := facts.plain()
		place.Refusal = refusalNames[refusal]
	}
	switch chosen := examineProjectDefault(folder, home); {
	case chosen.home:
		place.Unlinked = placeHome
	case chosen.holder != "":
		place.Unlinked = placeHolder
	case chosen.link != "":
		place.Link = core.CanonicalFolder(chosen.link)
	}
	return place
}

// EncodePlace is the Troy-Place header's value: the place as JSON, in base64url without padding.
func EncodePlace(place Place) (string, error) {
	text, err := json.Marshal(place)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(text), nil
}

// DecodePlace reads a Troy-Place header's value. Members it does not know are ignored, so a
// newer bridge can talk to an older server.
func DecodePlace(text string) (Place, error) {
	raw, err := base64.RawURLEncoding.DecodeString(text)
	if err != nil {
		return Place{}, errors.New("the place is not base64url without padding")
	}
	var place Place
	if err := json.Unmarshal(raw, &place); err != nil {
		return Place{}, errors.New("the place is not a JSON object of the expected shape")
	}
	if place.Folder == "" {
		return Place{}, errors.New("the place names no folder")
	}
	if place.Canonical == "" {
		return Place{}, errors.New("the place has no canonical spelling of its folder")
	}
	switch place.Repository {
	case "":
	case placeRoot:
		if place.Root == "" {
			return Place{}, errors.New("the place is in a repository and names no root")
		}
	case placeUndetermined:
		if place.Undetermined == "" {
			return Place{}, errors.New("the place is in an undetermined repository and names no folder for it")
		}
	default:
		return Place{}, errors.New("the place's repository is not root, undetermined or empty")
	}
	if err := place.checkPaths(); err != nil {
		return Place{}, err
	}
	if _, ok := refusalFrom(place.Refusal); !ok {
		return Place{}, errors.New("the place's refusal is not holds-projects, not-for-work or empty")
	}
	if place.Unlinked != "" && place.Unlinked != placeHome && place.Unlinked != placeHolder {
		return Place{}, errors.New("the place's unlinked is not home, holder or empty")
	}
	return place, nil
}

func refusalFrom(name string) (Refusal, bool) {
	for refusal, known := range refusalNames {
		if known == name {
			return refusal, true
		}
	}
	return NoRefusal, false
}

// facts is the working folder as the client's machine examined it, for a call that names no
// project.
func (p *Place) facts() folderFacts {
	facts := folderFacts{folder: p.Folder, lookup: p.Canonical, undetermined: p.Undetermined}
	switch p.Repository {
	case placeRoot:
		facts.repository = repositoryRoot
	case placeUndetermined:
		facts.repository = repositoryUndetermined
	}
	if p.Root != "" {
		facts.roots = []string{p.Root}
		facts.enclosing = p.Enclosing
	} else if facts.repository == repositoryRoot {
		// A place made by hand without its root: nothing to create a project at.
		facts.repository, facts.undetermined = repositoryUndetermined, p.Folder
	}
	if p.Worktree != "" {
		facts.worktree = []string{p.Worktree}
	}
	refusal, _ := refusalFrom(p.Refusal)
	canonical := p.Canonical
	facts.plain = func() (Refusal, string) {
		if refusal != NoRefusal {
			return refusal, ""
		}
		return NoRefusal, canonical
	}
	return facts
}

// named is the facts of the folder a tool's argument names (absolute), when it is the place's
// own folder or its project root: the repository root, or the worktree or repository folder
// whose main folder git could not name. ok is false for any other folder, which a server
// cannot see. A local server resolves such an argument by the file system before it examines
// it, so these are the facts of the canonical spelling, and so is the folder they show.
func (p *Place) named(folder string) (facts folderFacts, ok bool) {
	if folder == "" || strings.HasPrefix(folder, "~") {
		return folderFacts{}, false
	}
	asked := normalized(folder)
	same := func(other string) bool { return other != "" && core.SamePath(normalized(other), asked) }
	here := p.facts()
	// The folder that holds the `.git` file whose main folder git could not name, canonical.
	unknown := ""
	switch {
	case p.Worktree != "" && p.Repository != placeRoot:
		unknown = p.Worktree
	case p.Repository == placeUndetermined:
		unknown = p.Root
	}
	switch {
	case same(p.Folder) || same(p.Canonical):
		here.folder, here.undetermined = p.Canonical, unknown
		return here, true
	case p.Root != "" && (same(p.Root) || (p.Repository == placeUndetermined && same(p.Undetermined))):
		// The root is a repository's main folder: it is in no linked worktree itself.
		here.folder, here.lookup, here.undetermined = p.Root, p.Root, unknown
		if p.Repository == placeRoot {
			here.worktree = nil
		}
		return here, true
	case unknown != "" && (same(unknown) || same(p.Undetermined)):
		here.folder, here.lookup, here.undetermined = unknown, unknown, unknown
		return here, true
	}
	return folderFacts{}, false
}

// absolute is a folder typed in a tool's argument with a leading `~` made the client's home
// folder. Without a known home it keeps its `~`, and named takes it for no folder.
func (p *Place) absolute(text string) string {
	return expandTildeIn(text, p.Home)
}

// expandTildeIn replaces a leading `~` or `~/` (on Windows also `~\`) by home, as
// core.ExpandTilde does with the home folder of this process.
func expandTildeIn(path, home string) string {
	if home == "" || !strings.HasPrefix(path, "~") {
		return path
	}
	if path == "~" {
		return home
	}
	if runtime.GOOS == "windows" {
		if path[1] != '\\' && path[1] != '/' {
			return path
		}
		return strings.TrimRight(home, `\/`) + `\` + path[2:]
	}
	if path[1] != '/' {
		return path
	}
	return strings.TrimRight(home, "/") + path[1:]
}

// projectDefault is what troy_new_project without a path does in the place.
func (p *Place) projectDefault() projectDefault {
	switch {
	case p.Repository == placeUndetermined:
		return projectDefault{undetermined: p.Undetermined}
	case p.Unlinked == placeHome:
		return projectDefault{home: true}
	case p.Unlinked == placeHolder:
		return projectDefault{holder: p.Folder}
	}
	return projectDefault{link: p.Link}
}

// SetPlace sets, for the requests that follow, the place a remote server (ServerOptions.Remote)
// takes for its working folder; nil means the client named none. A local server ignores it.
func (s *Server) SetPlace(place *Place) {
	s.lock.Lock()
	defer s.lock.Unlock()
	if !s.remote {
		return
	}
	s.place = place
}

// MaxAgentOverrides is how many distinct Troy-Agent values one remote session may use. Each
// label a session wrote with stays held in the session registry (one open, locked file) until
// the session ends, so the number is bounded.
const MaxAgentOverrides = 4

// SetAgentOverride sets what replaces a remote server's agent label, as TROY_AGENT does for a
// local one (the Troy-Agent header); "" means none. Setting the value the session already has
// changes nothing. A local server ignores it. It returns false, changing nothing, when the
// session has already used MaxAgentOverrides other values.
func (s *Server) SetAgentOverride(label string) (accepted bool) {
	s.lock.Lock()
	defer s.lock.Unlock()
	if !s.remote || label == s.agentOverride {
		return true
	}
	if label != "" {
		if _, known := s.overrides[label]; !known {
			if len(s.overrides) >= MaxAgentOverrides {
				return false
			}
			if s.overrides == nil {
				s.overrides = map[string]struct{}{}
			}
			s.overrides[label] = struct{}{}
		}
	}
	s.agentOverride = label
	s.agentLabel = AgentLabel(s.clientName, s.tag, label)
	if s.openedStore != nil {
		s.openedStore.SetAgent(s.agentLabel)
	}
	// A label set from outside is final from the start, as TROY_AGENT is for a local server.
	if trimmed(label) != "" {
		s.settle()
	}
	return true
}

// Limits on a place a client sends: a path of a real file system is far shorter.
const (
	maxPlacePath      = 4096
	maxPlaceEnclosing = 64
)

// checkPaths refuses a place whose paths a client's own ExaminePlace could not have made: each
// non-empty path must be absolute and already clean in the style of the client's system, and
// at most 4096 bytes; Enclosing has at most 64 entries; Root and Link are neither the top of a
// file system nor the home folder. An absolute path never starts with the `~` that names a home
// folder, so a `~` left unexpanded is refused with the rest; a `~` inside a name (`a~b`, or a
// Windows short name such as `PROGRA~1`) is part of a real path and is kept.
func (p Place) checkPaths() error {
	check := func(name, path string) error {
		switch {
		case path == "":
			return nil
		case len(path) > maxPlacePath:
			return fmt.Errorf("the place's %s is longer than %d bytes", name, maxPlacePath)
		case !core.IsCleanAbsolutePathFor(p.System, path):
			return fmt.Errorf("the place's %s is not an absolute, clean path", name)
		}
		return nil
	}
	fields := []struct{ name, path string }{
		{"folder", p.Folder}, {"canonical", p.Canonical}, {"root", p.Root}, {"worktree", p.Worktree},
		{"undetermined", p.Undetermined}, {"link", p.Link}, {"home", p.Home},
	}
	for _, field := range fields {
		if err := check(field.name, field.path); err != nil {
			return err
		}
	}
	if len(p.Enclosing) > maxPlaceEnclosing {
		return fmt.Errorf("the place has more than %d enclosing repositories", maxPlaceEnclosing)
	}
	for _, path := range p.Enclosing {
		if err := check("enclosing entry", path); err != nil {
			return err
		}
	}
	for _, field := range []struct{ name, path string }{{"root", p.Root}, {"link", p.Link}} {
		if field.path == "" {
			continue
		}
		if core.IsRootFolderFor(p.System, field.path) {
			return fmt.Errorf("the place's %s is the top of a file system", field.name)
		}
		if p.Home != "" && core.SamePathFor(p.System, field.path, p.Home) {
			return fmt.Errorf("the place's %s is the home folder", field.name)
		}
	}
	return nil
}
