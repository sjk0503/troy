package cli

import (
	"os"
	"strconv"
	"testing"

	"golang.org/x/sys/windows/registry"
)

// The Run value runs the command as Windows reads a command line, and only Troy's value counts.
// The test uses a key of its own, not the Run key of the account.
func TestRunValue(t *testing.T) {
	parent := `Software\TroyTest-` + strconv.Itoa(os.Getpid())
	item := loginItem{key: parent + `\Run`}
	defer func() {
		registry.DeleteKey(registry.CURRENT_USER, item.key)
		registry.DeleteKey(registry.CURRENT_USER, parent)
	}()
	if item.enabled() {
		t.Fatal("enabled before anything was written")
	}
	check(t, item.set(false, nil))
	check(t, item.set(true, loginCommand(`C:\Users\me\My Tools\troy.exe`, `C:\Users\me\dev\troy.db`)))
	if !item.enabled() {
		t.Fatal("not enabled")
	}
	value, found := item.read()
	if !found || value != `"C:\Users\me\My Tools\troy.exe" --db C:\Users\me\dev\troy.db app --no-open` {
		t.Fatalf("value %q", value)
	}
	check(t, item.set(false, nil))
	if _, found := item.read(); found {
		t.Fatal("not removed")
	}

	key, _, err := registry.CreateKey(registry.CURRENT_USER, item.key, registry.SET_VALUE)
	check(t, err)
	check(t, key.SetStringValue(loginRunValue, `C:\Other\troy.exe`))
	key.Close()
	if item.enabled() {
		t.Error("someone else's value counts as Troy's")
	}
	for _, enabled := range []bool{true, false} {
		if err := item.set(enabled, []string{"troy.exe"}); err == nil {
			t.Errorf("enabled %v: someone else's value was changed", enabled)
		}
	}
	if value, _ := item.read(); value != `C:\Other\troy.exe` {
		t.Errorf("value %q", value)
	}
}
