package web

import (
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/sjk0503/troy/internal/core"
	"github.com/sjk0503/troy/internal/usage"
)

// Usage, setup, the example project and the backup. The functions behind most of these are
// handed to Run by the command line (Deps); one that was left out answers 501.

// GET /api/stats?days=7: what `troy stats --json` prints, also without a log (exists false,
// the log path and the surface); { "exists": false } when the function has nothing to add.
func (c *call) stats() (answer, error) {
	deps := c.server.deps
	if deps.Stats == nil {
		return answer{}, notConnected("the usage summary")
	}
	days, given, err := numberParam(c.request.URL.Query(), "days")
	if err != nil {
		return answer{}, err
	}
	if !given {
		days = 7
	}
	if days < 1 {
		return answer{}, invalid("days must be at least 1, got %d.", days)
	}
	if days > usage.KeepDays {
		return answer{}, invalid("days must be between 1 and %d (the log keeps %d days), got %d.", usage.KeepDays, usage.KeepDays, days)
	}
	value, exists, err := deps.Stats(int(days))
	if err != nil {
		return answer{}, err
	}
	if !exists && value == nil {
		return jsonAnswer(map[string]bool{"exists": false})
	}
	return jsonAnswer(value)
}

// GET /api/clients
func (c *call) clients() (answer, error) {
	deps := c.server.deps
	if deps.Clients == nil {
		return answer{}, notConnected("the list of AI clients")
	}
	clients, err := deps.Clients()
	if err != nil {
		return answer{}, err
	}
	if clients == nil {
		clients = []Client{}
	}
	return jsonAnswer(clients)
}

// POST /api/clients/{id}/connect
func (c *call) connect() (answer, error) {
	return c.clientAction(c.server.deps.Connect)
}

// POST /api/clients/{id}/disconnect
func (c *call) disconnect() (answer, error) {
	return c.clientAction(c.server.deps.Disconnect)
}

func (c *call) clientAction(action func(id string) (string, error)) (answer, error) {
	if action == nil {
		return answer{}, notConnected("the AI client setup")
	}
	message, err := action(c.args[0])
	if err != nil {
		return answer{}, err
	}
	return jsonAnswer(messageJSON{Message: message})
}

// GET /api/guide
func (c *call) guide() (answer, error) {
	deps := c.server.deps
	if deps.Guide == nil {
		return answer{}, notConnected("the agent guide")
	}
	instructions, hook, allowRule := deps.Guide()
	return jsonAnswer(guideJSON{Instructions: instructions, Hook: hook, AllowRule: allowRule})
}

// POST /api/demo: adds the example project in the asked language and returns it; when a
// project of that name is already there, that one is returned.
func (c *call) demo() (answer, error) {
	var body struct {
		Language string `json:"language"`
	}
	if err := readBody(c.writer, c.request, &body); err != nil {
		return answer{}, err
	}
	var language core.DemoLanguage
	switch body.Language {
	case "en":
		language = core.DemoEnglish
	case "ko":
		language = core.DemoKorean
	default:
		return answer{}, invalid("%q is not a language of the example project. Use en or ko.", body.Language)
	}
	project, err := core.SeedDemoData(c.server.store, language)
	if err != nil {
		return answer{}, err
	}
	return jsonAnswer(demoJSON{Project: projectShape(project)})
}

// GET /api/backup: the database as one file, a consistent copy. The copy is written into a
// folder made for this request and removed with it; the client names no path.
func (c *call) backup() (answer, error) {
	s := c.server
	folder, err := os.MkdirTemp("", "troy-backup-")
	if err != nil {
		return answer{}, core.NewError(core.ErrorDatabase, "Cannot make a folder for the backup: "+err.Error())
	}
	keep := false
	defer func() {
		if !keep {
			os.RemoveAll(folder)
		}
	}()
	copyPath := filepath.Join(folder, "troy.db")
	s.gate.RLock()
	err = s.store.Backup(copyPath, false)
	s.gate.RUnlock()
	if err != nil {
		return answer{}, err
	}
	info, err := os.Stat(copyPath)
	if err != nil {
		return answer{}, core.NewError(core.ErrorDatabase, "The backup was not written: "+err.Error())
	}
	keep = true
	// The name the Swift app proposed: the day in the person's time zone.
	disposition := attachment("Troy "+core.AgeDate(s.now()), ".db")
	return answer{send: func(w http.ResponseWriter, r *http.Request) {
		defer os.RemoveAll(folder)
		file, err := os.Open(copyPath)
		if err != nil {
			writeError(w, http.StatusInternalServerError, kindDatabase, "The backup cannot be read: "+err.Error())
			return
		}
		defer file.Close()
		header := w.Header()
		header.Set("Content-Type", "application/octet-stream")
		header.Set("Content-Length", strconv.FormatInt(info.Size(), 10))
		header.Set("Content-Disposition", disposition)
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = io.Copy(w, file)
		}
	}}, nil
}

// MARK: Downloads

// download answers with data as a file the browser saves as stem plus extension.
func download(stem, extension, contentType string, data []byte) (answer, error) {
	disposition := attachment(stem, extension)
	return answer{send: func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("Content-Type", contentType)
		header.Set("Content-Length", strconv.Itoa(len(data)))
		header.Set("Content-Disposition", disposition)
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(data)
		}
	}}, nil
}

// attachment is a Content-Disposition header for a download: a plain name for clients that
// know nothing else, and the real one in the RFC 5987 form, so a Korean project name survives
// as a file name.
func attachment(stem, extension string) string {
	name := fileStem(stem) + extension
	var plain strings.Builder
	for _, character := range name {
		if character < 0x20 || character > 0x7E || character == '"' || character == '\\' {
			plain.WriteByte('_')
		} else {
			plain.WriteRune(character)
		}
	}
	var encoded strings.Builder
	for index := 0; index < len(name); index++ {
		octet := name[index]
		switch {
		case octet >= 'a' && octet <= 'z', octet >= 'A' && octet <= 'Z', octet >= '0' && octet <= '9',
			strings.IndexByte("!#$&+-.^_`|~", octet) >= 0:
			encoded.WriteByte(octet)
		default:
			encoded.WriteString("%" + strings.ToUpper(hex.EncodeToString([]byte{octet})))
		}
	}
	return `attachment; filename="` + plain.String() + `"; filename*=UTF-8''` + encoded.String()
}

// fileStem makes a name every system can save a file under, without its extension: nothing a
// file system reads as a separator or refuses, no dots or spaces at either end, not too long.
func fileStem(name string) string {
	name = strings.ToValidUTF8(name, "_")
	var clean strings.Builder
	for _, character := range name {
		if character < 0x20 || character == 0x7F || strings.ContainsRune(`/\:*?"<>|`, character) {
			clean.WriteByte('_')
		} else {
			clean.WriteRune(character)
		}
	}
	stem := strings.Trim(core.Prefix(strings.Trim(clean.String(), ". "), 120), ". ")
	if stem == "" {
		return "Troy"
	}
	return stem
}
