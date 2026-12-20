package core

import (
	"runtime"
	"strings"
)

// SecretVariables are the environment variables that hold an owner key (remote mode). A child
// process of Troy (git, a clipboard program, a browser, an AI client's own command) never
// needs them and must not inherit them.
var SecretVariables = []string{"TROY_REMOTE_KEY", "TROY_OWNER_KEY"}

func isSecretVariable(name string) bool {
	for _, secret := range SecretVariables {
		if name == secret || (runtime.GOOS == "windows" && strings.EqualFold(name, secret)) {
			return true
		}
	}
	return false
}

// WithoutSecrets returns the environment as a NAME=value list without the owner-key variables.
func WithoutSecrets(environment []string) []string {
	kept := make([]string, 0, len(environment))
	for _, entry := range environment {
		name, _, _ := strings.Cut(entry, "=")
		if !isSecretVariable(name) {
			kept = append(kept, entry)
		}
	}
	return kept
}

// IsSecretVariable reports whether name is an owner-key variable.
func IsSecretVariable(name string) bool { return isSecretVariable(name) }
