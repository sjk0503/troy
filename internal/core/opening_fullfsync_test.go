package core

import (
	"runtime"
	"testing"
)

// On macOS a checkpoint syncs with F_FULLFSYNC, as Apple's SQLite did by default for the Swift
// version (SQLITE_DEFAULT_CKPTFULLFSYNC); plain fsync there leaves the data in the drive's
// cache. Elsewhere the setting is left at SQLite's default, which is off.
func TestOpening_CheckpointsSyncFullyOnMacOS(t *testing.T) {
	want := 0
	if runtime.GOOS == "darwin" {
		want = 1
	}
	dir := newTempDir(t)
	for _, store := range []*Store{dir.store("tester/1"), dir.plainStore("tester/2")} {
		got := countSQL(t, store, "PRAGMA checkpoint_fullfsync")
		expect(t, got == want, "checkpoint_fullfsync is %d on %s, want %d", got, runtime.GOOS, want)
	}
}
