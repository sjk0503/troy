package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestServeRefusesToStartWithoutAGoodOwnerKey(t *testing.T) {
	db := filepath.Join(t.TempDir(), "troy.db")
	for _, key := range []string{"", "too-short", strings.Repeat("k", 31)} {
		t.Setenv("TROY_OWNER_KEY", key)
		message := failed(t, troy(t, "--db", db, "serve", "--listen", "127.0.0.1:0"), 1)
		expect(t, strings.Contains(message, "TROY_OWNER_KEY must be at least 32 characters"), "message: %q", message)
		expect(t, key == "" || !strings.Contains(message, key), "the message repeats the key: %q", message)
	}
	expect(t, !fileExists(db), "refusing to start created the database")
}

func TestServeTakesNoArguments(t *testing.T) {
	t.Setenv("TROY_OWNER_KEY", strings.Repeat("k", 40))
	failed(t, troy(t, "--db", filepath.Join(t.TempDir(), "troy.db"), "serve", "extra"), 2)
}

func TestServeDefaultAddress(t *testing.T) {
	equal(t, defaultListenAddress(""), ":8080")
	equal(t, defaultListenAddress("9000"), ":9000")
}
