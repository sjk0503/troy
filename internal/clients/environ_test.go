package clients

import (
	"strings"
	"testing"
)

func TestChildProcessesGetNoOwnerKeys(t *testing.T) {
	system := &System{Env: map[string]string{"PATH": "/bin", "TROY_REMOTE_KEY": "a", "TROY_OWNER_KEY": "b"}}
	joined := strings.Join(system.environ(), "\n")
	if strings.Contains(joined, "TROY_REMOTE_KEY") || strings.Contains(joined, "TROY_OWNER_KEY") || !strings.Contains(joined, "PATH=/bin") {
		t.Fatalf("environment: %q", joined)
	}
}
