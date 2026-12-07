package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"

	"github.com/sjk0503/troy/internal/core"
)

// Answers, errors and input: what every endpoint shares.

// The error kinds of docs/HTTP-API.md.
const (
	kindNotFound     = "notFound"
	kindInvalid      = "invalid"
	kindConflict     = "conflict"
	kindDatabase     = "database"
	kindUnauthorized = "unauthorized"
	kindForbidden    = "forbidden"
)

// The most a request body may hold.
const maxBodyBytes = 2 << 20

// apiError is a failure with its own status, for the cases core has no kind for.
type apiError struct {
	status  int
	kind    string
	message string
}

func (e *apiError) Error() string { return e.message }

func invalid(format string, args ...any) error {
	return core.NewError(core.ErrorInvalid, fmt.Sprintf(format, args...))
}

func notFound(format string, args ...any) error {
	return core.NewError(core.ErrorNotFound, fmt.Sprintf(format, args...))
}

// notConnected is the answer of an endpoint whose function the caller of Run left out.
func notConnected(what string) error {
	return &apiError{
		status:  http.StatusNotImplemented,
		kind:    kindDatabase,
		message: "This Troy server was started without " + what + ", so it cannot answer this.",
	}
}

// failure is the status, kind and message an error is answered with: a Troy error by its kind,
// anything else as a failure of the server.
func failure(err error) (status int, kind, message string) {
	var own *apiError
	if errors.As(err, &own) {
		return own.status, own.kind, own.message
	}
	switch core.KindOf(err) {
	case core.ErrorNotFound:
		return http.StatusNotFound, kindNotFound, err.Error()
	case core.ErrorInvalid:
		return http.StatusBadRequest, kindInvalid, err.Error()
	case core.ErrorConflict:
		return http.StatusConflict, kindConflict, err.Error()
	}
	return http.StatusInternalServerError, kindDatabase, err.Error()
}

// writeJSON sends value as the whole answer.
func writeJSON(w http.ResponseWriter, status int, value any) {
	data, err := json.Marshal(value)
	if err != nil {
		writeError(w, http.StatusInternalServerError, kindDatabase, "The answer could not be written as JSON: "+err.Error())
		return
	}
	header := w.Header()
	header.Set("Content-Type", "application/json; charset=utf-8")
	header.Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

// writeError sends the one shape every answer that is not 2xx has.
func writeError(w http.ResponseWriter, status int, kind, message string) {
	data, _ := json.Marshal(errorJSON{Error: errorBodyJSON{Kind: kind, Message: message}})
	header := w.Header()
	// An error is never a download, whatever the endpoint had prepared.
	header.Del("Content-Disposition")
	header.Set("Content-Type", "application/json; charset=utf-8")
	header.Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

func writeFailure(w http.ResponseWriter, err error) {
	status, kind, message := failure(err)
	writeError(w, status, kind, message)
}

// MARK: Request bodies

// readBody decodes the request body, a JSON object, into target. An empty body is an empty
// object. Unknown members are ignored; a member of the wrong type is an error that names it.
func readBody(w http.ResponseWriter, r *http.Request, target any) error {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return invalid("The request is too large: its body may hold at most %d bytes.", maxBodyBytes)
		}
		return invalid("The request body could not be read: %s", err.Error())
	}
	text := strings.TrimSpace(string(data))
	if text == "" {
		return nil
	}
	if !strings.HasPrefix(text, "{") {
		return invalid("The request body is not a JSON object.")
	}
	if err := json.Unmarshal([]byte(text), target); err != nil {
		var mismatch *json.UnmarshalTypeError
		if errors.As(err, &mismatch) {
			if field := memberPath(mismatch.Field); field != "" {
				return invalid("%q must be %s.", field, typeInWords(mismatch.Type))
			}
		}
		return invalid("The request body is not a JSON object.")
	}
	return nil
}

// memberPath names the member a decoding error points at by its object keys alone, as
// "links.to". Go 1.27's encoding/json also puts the index of a list item into the path
// ("links.0.to") where earlier releases did not, so an all-digit segment is left out. No
// request body has a map, the one place a key could be all digits.
func memberPath(field string) string {
	var kept []string
	for _, segment := range strings.Split(field, ".") {
		if segment != "" && strings.Trim(segment, "0123456789") != "" {
			kept = append(kept, segment)
		}
	}
	return strings.Join(kept, ".")
}

// typeInWords names a Go type the way the person who wrote the JSON thinks of it.
func typeInWords(kind reflect.Type) string {
	if kind == nil {
		return "of another type"
	}
	for kind.Kind() == reflect.Pointer {
		kind = kind.Elem()
	}
	switch kind.Kind() {
	case reflect.String:
		return "text"
	case reflect.Bool:
		return "true or false"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return "a whole number"
	case reflect.Float32, reflect.Float64:
		return "a number"
	case reflect.Slice, reflect.Array:
		return "a list of " + plural(typeInWords(kind.Elem()))
	case reflect.Struct, reflect.Map:
		return "an object"
	}
	return "of another type"
}

func plural(words string) string {
	switch words {
	case "text":
		return "text"
	case "a whole number":
		return "whole numbers"
	case "a number":
		return "numbers"
	case "an object":
		return "objects"
	}
	return "values"
}

// MARK: Query parameters and path values

// The digits of an id or a count. Fifteen keep the number exact in JavaScript too.
func parseNumber(text string) (int64, bool) {
	if text == "" || len(text) > 15 {
		return 0, false
	}
	for index := 0; index < len(text); index++ {
		if text[index] < '0' || text[index] > '9' {
			return 0, false
		}
	}
	value, err := strconv.ParseInt(text, 10, 64)
	return value, err == nil
}

// numberParam reads a whole number. given is false when the parameter is missing or empty.
func numberParam(query url.Values, name string) (value int64, given bool, err error) {
	text := strings.TrimSpace(query.Get(name))
	if text == "" {
		return 0, false, nil
	}
	value, ok := parseNumber(text)
	if !ok {
		return 0, false, invalid("%q is not a number for %s.", text, name)
	}
	return value, true, nil
}

// idParam reads an id, nil when the parameter is missing or empty.
func idParam(query url.Values, name string) (*int64, error) {
	value, given, err := numberParam(query, name)
	if err != nil || !given {
		return nil, err
	}
	return &value, nil
}

// listParam splits a comma-separated parameter, dropping empty items.
func listParam(query url.Values, name string) []string {
	var items []string
	for _, item := range strings.Split(query.Get(name), ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	return items
}

// flagParam is true for 1 and true.
func flagParam(query url.Values, name string) bool {
	switch strings.TrimSpace(query.Get(name)) {
	case "1", "true":
		return true
	}
	return false
}

// kindsParam reads a comma-separated list of record kinds. The message for a name that is not
// a kind is the one the store gives.
func kindsParam(query url.Values, name string) ([]core.RecordKind, error) {
	var kinds []core.RecordKind
	for _, item := range listParam(query, name) {
		kind, ok := core.ParseRecordKind(item)
		if !ok {
			return nil, invalid("%q is not a record kind. Use task, decision, note, result or prompt.", item)
		}
		kinds = append(kinds, kind)
	}
	return kinds, nil
}

func statusesParam(query url.Values, name string) ([]core.RecordStatus, error) {
	var statuses []core.RecordStatus
	for _, item := range listParam(query, name) {
		status, ok := core.ParseRecordStatus(item)
		if !ok {
			return nil, invalid("%q is not a status. Use open, doing, done or dropped.", item)
		}
		statuses = append(statuses, status)
	}
	return statuses, nil
}

// limitParam reads `limit` for a store query, where 0 means the default and a negative number
// means the least the store returns: a limit of 0 that was asked for is passed as -1.
func limitParam(query url.Values) (int, error) {
	value, given, err := numberParam(query, "limit")
	if err != nil || !given {
		return 0, err
	}
	if value == 0 {
		return -1, nil
	}
	return int(min(value, 1_000_000)), nil
}
