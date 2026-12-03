//go:build darwin

package core

import "testing"

// What only macOS has: /tmp and /var behind symlinks into /private, and the file system's own
// spelling of a path (getattrlist).

func TestPaths_SystemTemporaryFolderOnMacOSIsBelowPrivate(t *testing.T) {
	expect(t, CanonicalFolder("/tmp") == "/private/tmp", "%q", CanonicalFolder("/tmp"))
	expect(t, CanonicalFolder("/tmp/troy-none-1/a") == "/private/tmp/troy-none-1/a", "%q", CanonicalFolder("/tmp/troy-none-1/a"))
	spelled, ok := fileSystemSpelling("/private/tmp")
	expect(t, ok && spelled == "/private/tmp", "the file system's own spelling: %q, %v", spelled, ok)
	spelled, ok = fileSystemSpelling("/")
	expect(t, ok && spelled == "/", "the root: %q, %v", spelled, ok)
	_, ok = fileSystemSpelling("/no/such/folder/at/all")
	expect(t, !ok, "a missing path has no spelling")
}

// Tests/TroyCoreTests/ProjectTests.swift, CanonicalPathTests.theDataVolumeSpellingIsTheSameFolder
func TestCanonicalPath_TheDataVolumeSpellingIsTheSameFolder(t *testing.T) {
	base := newTempDir(t).folder
	data := "/System/Volumes/Data" + base
	if !pathExists(data) {
		t.Skip("this Mac does not show its data volume at /System/Volumes/Data")
	}
	expect(t, canonicalFolder(data) == base, "%q", canonicalFolder(data))
	store := memoryStore(t, "")
	first := must(store.SaveCreatingProject(noteDraft("a"), []string{data}, []string{data}, nil, nil, ""))(t)
	expect(t, sameStrings(first.Project.Paths, []string{base}), "linked as %v", first.Project.Paths)
	second := must(store.SaveCreatingProject(noteDraft("b"), []string{base}, []string{base}, nil, nil, ""))(t)
	expect(t, second.Project.ID == first.Project.ID && !second.CreatedProject, "%+v", second.Project)
	expect(t, len(must(store.Projects(false))(t)) == 1, "two projects for one folder")
}
