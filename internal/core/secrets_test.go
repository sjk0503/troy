package core

import (
	"reflect"
	"testing"
)

func TestWithoutSecretsDropsTheOwnerKeys(t *testing.T) {
	got := WithoutSecrets([]string{"PATH=/bin", "TROY_REMOTE_KEY=a", "TROY_OWNER_KEY=b", "TROY_REMOTE=https://x.example", "TROY_OWNER_KEY_X=c"})
	want := []string{"PATH=/bin", "TROY_REMOTE=https://x.example", "TROY_OWNER_KEY_X=c"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
