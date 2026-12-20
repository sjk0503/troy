package remote

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/sjk0503/troy/internal/core"
)

// FileName is the settings file's name in Troy's data folder.
const FileName = "remote.json"

// Environment variables that override the file.
const (
	AddressVariable = "TROY_REMOTE"
	KeyVariable     = "TROY_REMOTE_KEY"
)

// Settings say which Troy server this machine uses and the owner key it signs in with.
type Settings struct {
	URL string `json:"url,omitempty"`
	Key string `json:"key,omitempty"`
	// Off keeps the address and the key while Troy uses the local database (`troy remote off`,
	// or the app's settings): `troy remote on` uses them again. Only the file has it.
	Off bool `json:"off,omitempty"`
}

// Folder is Troy's data folder: the folder of the default database.
func Folder() string { return filepath.Dir(core.DefaultPath()) }

// Path is where the settings file is.
func Path() string { return filepath.Join(Folder(), FileName) }

// ReadFile reads the settings file alone, without the environment. A missing file is empty
// settings, not an error.
func ReadFile() (Settings, error) {
	file, err := os.Open(Path())
	if errors.Is(err, os.ErrNotExist) {
		return Settings{}, nil
	}
	if err != nil {
		return Settings{}, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 64<<10))
	if err != nil {
		return Settings{}, err
	}
	var settings Settings
	if err := json.Unmarshal(data, &settings); err != nil {
		return Settings{}, fmt.Errorf("%s is not a settings file: %w", Path(), err)
	}
	settings.Key = strings.TrimSpace(settings.Key)
	return settings, nil
}

// Load is the settings in force: the file, with TROY_REMOTE and TROY_REMOTE_KEY over it. The
// address is checked and put in its plain form. A machine with no address, or whose file is
// turned off (and no TROY_REMOTE), has no remote: Active is false and the error is nil.
func Load() (settings Settings, err error) {
	settings, err = ReadFile()
	if err != nil {
		return Settings{}, err
	}
	saved := settings.URL
	if settings.Off {
		settings.URL = ""
	}
	settings.Off = false
	if address := strings.TrimSpace(os.Getenv(AddressVariable)); address != "" {
		// The saved key belongs to the saved address: an address from the environment gets
		// only a key from the environment (unless it is the saved address itself).
		if !sameAddress(address, saved) {
			settings.Key = ""
		}
		settings.URL = address
	}
	if key := strings.TrimSpace(os.Getenv(KeyVariable)); key != "" {
		settings.Key = key
	}
	if strings.TrimSpace(settings.URL) == "" {
		settings.URL = ""
		return settings, nil
	}
	settings.URL, err = NormalizeURL(settings.URL)
	return settings, err
}

// sameAddress reports whether two addresses are valid and the same server.
func sameAddress(a, b string) bool {
	first, err := NormalizeURL(a)
	if err != nil {
		return false
	}
	second, err := NormalizeURL(b)
	return err == nil && strings.EqualFold(first, second)
}

// Active reports whether a remote is set.
func (s Settings) Active() bool { return s.URL != "" }

// Host is the server's host name, for messages.
func (s Settings) Host() string {
	if parsed, err := url.Parse(s.URL); err == nil && parsed.Host != "" {
		return parsed.Host
	}
	return s.URL
}

// NormalizeURL checks a server's address and returns it without a trailing slash. Only https
// is accepted, except http for this machine itself (127.0.0.1, localhost, [::1]), for
// development. An address carries no account, query or fragment.
func NormalizeURL(address string) (string, error) {
	address = strings.TrimSpace(address)
	parsed, err := url.Parse(address)
	if err != nil || parsed.Host == "" || parsed.Hostname() == "" {
		return "", fmt.Errorf("%q is not a server address; use one like https://troy.example.com.", address)
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || strings.Contains(address, "?") || strings.Contains(address, "#") {
		return "", errors.New("the server address has no account, query or fragment; use one like https://troy.example.com.")
	}
	switch strings.ToLower(parsed.Scheme) {
	case "https":
	case "http":
		switch strings.ToLower(parsed.Hostname()) {
		case "127.0.0.1", "localhost", "::1":
		default:
			return "", errors.New("the server address must start with https:// (http is accepted only for 127.0.0.1, localhost and [::1]).")
		}
	default:
		return "", errors.New("the server address must start with https:// (http is accepted only for 127.0.0.1, localhost and [::1]).")
	}
	parsed.Scheme = strings.ToLower(parsed.Scheme)
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	parsed.RawPath = ""
	return parsed.String(), nil
}

// NewKey is a new owner key: 32 random bytes as 64 hexadecimal characters.
func NewKey() (string, error) {
	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	return hex.EncodeToString(random), nil
}

// Save writes the settings file whole, readable by its owner only: it is written under another
// name first, with its access set before the key is in it, and then renamed into place.
func Save(settings Settings) error {
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	return WriteOwnerOnly(Path(), append(data, '\n'))
}

// WriteOwnerOnly puts a file in place whole with access for its owner only.
func WriteOwnerOnly(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	// CreateTemp makes the file with mode 0600; restrictToOwner sets the access on Windows,
	// and only then does the secret go in.
	file, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	partial := file.Name()
	placed := false
	defer func() {
		if !placed {
			os.Remove(partial)
		}
	}()
	if err := file.Close(); err != nil {
		return err
	}
	if err := restrictToOwner(partial); err != nil {
		return err
	}
	if err := os.WriteFile(partial, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(partial, path); err != nil {
		return err
	}
	placed = true
	return nil
}

// Remove deletes the settings file; there being none is not an error.
func Remove() error {
	err := os.Remove(Path())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
