package mcp

import (
	"strings"
	"time"

	"github.com/sjk0503/troy/internal/core"
)

// The parts of the session trail (`troy trail`, see core/trail.go) that look at the disk: the
// project of the session's folder, and the files changed in its working tree.

// HookProject is the project the session-start hook would show for the working folder:
// `$TROY_PROJECT` when it is set, else the project of the folder by the one rule every caller
// uses (folderState). ok is false when there is none; nothing is ever created.
func (r *ToolRuntime) HookProject() (project core.Project, ok bool, err error) {
	if name := r.named(""); name != "" {
		found, err := r.project(name, true)
		if err != nil {
			return core.Project{}, false, nil
		}
		return found, true, nil
	}
	facts, placed := r.here()
	if !placed {
		return core.Project{}, false, nil
	}
	state, err := r.folderState(facts)
	if err != nil {
		return core.Project{}, false, err
	}
	if state.kind != folderProject {
		return core.Project{}, false, nil
	}
	return state.project, true, nil
}

// ChangedFiles is what `git status` lists as changed in the working tree of the repository
// folder is in: tracked files with changes, staged or not, and untracked files (an untracked
// folder as one entry ending in `/`), as paths relative to the repository root, in git's
// order. ok is false outside a repository, without git, and when git fails or takes longer
// than timeout. Git runs as for the repository rules: no stdin, none of the inherited `GIT_*`
// variables, and no optional locks, so it never rewrites the index under another git.
func ChangedFiles(folder string, timeout time.Duration) (files []string, ok bool) {
	git, found := gitExecutable()
	if !found {
		return nil, false
	}
	output, ran := runProgram(git,
		[]string{"-C", folder, "status", "--porcelain=v1", "-z", "--no-renames", "--untracked-files=normal"},
		timeout, nil)
	if !ran {
		return nil, false
	}
	return porcelainPaths(output), true
}

// porcelainPaths reads `git status --porcelain=v1 -z --no-renames`: entries `XY path` ended
// by NUL. Paths are as git stores them, with `/` on every system.
func porcelainPaths(output string) []string {
	paths := []string{}
	seen := map[string]bool{}
	for _, entry := range strings.Split(output, "\x00") {
		if len(entry) < 4 || entry[2] != ' ' {
			continue
		}
		path := entry[3:]
		if !seen[path] {
			seen[path] = true
			paths = append(paths, path)
		}
	}
	return paths
}
