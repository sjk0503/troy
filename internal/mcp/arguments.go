package mcp

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// ToolError is a tool call that cannot proceed. The message is what the agent reads.
type ToolError struct {
	Message string
}

func (e *ToolError) Error() string { return e.Message }

func toolError(format string, values ...any) *ToolError {
	if len(values) == 0 {
		return &ToolError{Message: format}
	}
	return &ToolError{Message: fmt.Sprintf(format, values...)}
}

// Arguments reads tool arguments forgivingly: ids may be numbers, floats, "42" or "#42";
// lists may be one comma-separated string. Every failure names the argument and shows a
// valid example.
type Arguments struct {
	Tool   string
	Values map[string]JSON
}

// NewArguments are the arguments one call of tool was given.
func NewArguments(tool string, values map[string]JSON) Arguments {
	if values == nil {
		values = map[string]JSON{}
	}
	return Arguments{Tool: tool, Values: values}
}

// allow rejects names the tool does not take, so a misspelled `body` is not silently dropped.
func (a Arguments) allow(names ...string) error {
	var unknown []string
	for key := range a.Values {
		if !containsString(names, key) {
			unknown = append(unknown, key)
		}
	}
	if len(unknown) == 0 {
		return nil
	}
	sort.Strings(unknown)
	for index, key := range unknown {
		unknown[index] = `"` + key + `"`
	}
	return toolError("%s does not take %s. Arguments: %s.", a.Tool, strings.Join(unknown, ", "), strings.Join(names, ", "))
}

func containsString(list []string, wanted string) bool {
	for _, item := range list {
		if item == wanted {
			return true
		}
	}
	return false
}

// has reports whether the argument is there and is not null.
func (a Arguments) has(key string) bool {
	value, ok := a.Values[key]
	return ok && !value.IsNull()
}

// given returns the argument when it is there and not null.
func (a Arguments) given(key string) (JSON, bool) {
	value, ok := a.Values[key]
	if !ok || value.IsNull() {
		return JSON{}, false
	}
	return value, true
}

// MARK: Scalars

// The example a string argument's error shows when the caller names none.
const textExample = `"text"`

// str returns a string argument, or nil when it is absent. A number is taken as its digits.
func (a Arguments) str(key, example string) (*string, error) {
	value, ok := a.given(key)
	if !ok {
		return nil, nil
	}
	switch value.kind {
	case jsonString:
		return &value.text, nil
	case jsonInt:
		text := strconv.FormatInt(value.integer, 10)
		return &text, nil
	case jsonDouble:
		// A whole number outside the 64-bit range must not stop the server.
		text := doubleText(value.number)
		if integer, ok := exactInt64(value.number); ok {
			text = strconv.FormatInt(integer, 10)
		}
		return &text, nil
	}
	return nil, toolError(`"%s" must be a string, for example %s: %s.`, key, key, example)
}

// exactInt64 is the whole number a double stands for, when it is one and 64 bits hold it.
func exactInt64(number float64) (int64, bool) {
	if math.IsNaN(number) || math.IsInf(number, 0) || number != math.Trunc(number) {
		return 0, false
	}
	// -2^63 fits and 2^63 does not.
	if number < -9223372036854775808.0 || number >= 9223372036854775808.0 {
		return 0, false
	}
	return int64(number), true
}

func (a Arguments) requiredString(key, example string) (string, error) {
	text, err := a.str(key, example)
	if err != nil {
		return "", err
	}
	if text == nil {
		return "", toolError(`"%s" is required, for example %s: %s.`, key, key, example)
	}
	return *text, nil
}

// boolean returns a true-or-false argument, or nil when it is absent.
func (a Arguments) boolean(key string) (*bool, error) {
	value, ok := a.given(key)
	if !ok {
		return nil, nil
	}
	yes, no := true, false
	switch value.kind {
	case jsonBool:
		return &value.boolean, nil
	case jsonString:
		switch strings.ToLower(value.text) {
		case "true", "yes", "1":
			return &yes, nil
		case "false", "no", "0":
			return &no, nil
		}
	}
	return nil, toolError(`"%s" must be true or false.`, key)
}

// flag is boolean with false for an absent argument.
func (a Arguments) flag(key string) (bool, error) {
	value, err := a.boolean(key)
	if err != nil || value == nil {
		return false, err
	}
	return *value, nil
}

// integer returns a whole-number argument, or nil when it is absent.
func (a Arguments) integer(key string) (*int, error) {
	value, ok := a.given(key)
	if !ok {
		return nil, nil
	}
	number, ok := integerFrom(value)
	if !ok {
		return nil, toolError(`"%s" must be a whole number, for example %s: 10.`, key, key)
	}
	result := int(number)
	return &result, nil
}

// integerIn is integer with bounds. With clamp a number outside them is moved to the nearest
// bound; without, it is refused.
func (a Arguments) integerIn(key string, lower, upper int, clamp bool) (*int, error) {
	value, err := a.integer(key)
	if err != nil || value == nil {
		return nil, err
	}
	number := *value
	if number >= lower && number <= upper {
		return &number, nil
	}
	if clamp {
		clipped := min(max(number, lower), upper)
		return &clipped, nil
	}
	return nil, toolError(`"%s" must be between %d and %d, got %d.`, key, lower, upper, number)
}

// MARK: Ids

// integerFrom reads `42`, `42.0`, `"42"`, `"#42"`.
func integerFrom(value JSON) (int64, bool) {
	switch value.kind {
	case jsonInt:
		return value.integer, true
	case jsonDouble:
		if value.number == math.Trunc(value.number) && math.Abs(value.number) < 9e15 {
			return int64(value.number), true
		}
	case jsonString:
		clean := trimmed(value.text)
		clean = strings.TrimPrefix(clean, "#")
		clean = strings.TrimSuffix(clean, ".0")
		if clean == "" || strings.IndexFunc(clean, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
			return 0, false
		}
		number, err := strconv.ParseInt(clean, 10, 64)
		return number, err == nil
	}
	return 0, false
}

func recordIDFrom(value JSON, key string) (int64, error) {
	number, ok := integerFrom(value)
	if !ok || number <= 0 {
		return 0, toolError(`"%s" must be a record number such as 42 or "#42"; got %s.`, key, value.Text())
	}
	return number, nil
}

// recordID returns a record number argument, or nil when it is absent.
func (a Arguments) recordID(key string) (*int64, error) {
	value, ok := a.given(key)
	if !ok {
		return nil, nil
	}
	id, err := recordIDFrom(value, key)
	if err != nil {
		return nil, err
	}
	return &id, nil
}

func (a Arguments) requiredRecordID(key string) (int64, error) {
	id, err := a.recordID(key)
	if err != nil {
		return 0, err
	}
	if id == nil {
		return 0, toolError(`"%s" is required: a record number such as 42 or "#42".`, key)
	}
	return *id, nil
}

// recordIDs returns one id or a list of ids; also a string such as "12, 13" or "#12 #13".
// ok is false when the argument is absent.
func (a Arguments) recordIDs(key string, max int) (ids []int64, ok bool, err error) {
	value, ok := a.given(key)
	if !ok {
		return nil, false, nil
	}
	ids, err = recordIDsFrom(value, key, max)
	return ids, err == nil, err
}

func recordIDsFrom(value JSON, key string, max int) ([]int64, error) {
	var items []JSON
	switch value.kind {
	case jsonArray:
		items = value.items
	case jsonString:
		for _, part := range splitAt(value.text, ", ;") {
			items = append(items, JSONString(part))
		}
	default:
		items = []JSON{value}
	}
	if len(items) == 0 {
		return nil, toolError(`"%s" needs at least one record number, for example %s: [42, 43].`, key, key)
	}
	if len(items) > max {
		return nil, toolError(`"%s" takes at most %d records; got %d.`, key, max, len(items))
	}
	seen := map[int64]bool{}
	ids := []int64{}
	for _, item := range items {
		id, err := recordIDFrom(item, key)
		if err != nil {
			return nil, err
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// MARK: Lists and enums

// list returns a list of strings, or one string split at separators; nil when it is absent.
func (a Arguments) list(key, separators, example string) (*[]string, error) {
	value, ok := a.given(key)
	if !ok {
		return nil, nil
	}
	refused := toolError(`"%s" must be a list of strings, for example %s: %s.`, key, key, example)
	switch value.kind {
	case jsonArray:
		list := make([]string, len(value.items))
		for index, item := range value.items {
			text, ok := item.StringValue()
			if !ok {
				return nil, refused
			}
			list[index] = text
		}
		return &list, nil
	case jsonString:
		list := splitAt(value.text, separators)
		for index, item := range list {
			list[index] = trimmedBlanks(item)
		}
		return &list, nil
	}
	return nil, refused
}

func (a Arguments) tags() (*[]string, error) {
	return a.list("tags", ",", `["core", "swift"]`)
}

func (a Arguments) paths() (*[]string, error) {
	return a.list("paths", ",\n", `["Sources/TroyCore"]`)
}

// choice returns the argument as one of the names in all, or nil when it is absent.
func choice[T ~string](a Arguments, key string, all []T) (*T, error) {
	text, err := a.str(key, textExample)
	if err != nil || text == nil {
		return nil, err
	}
	found, err := choiceFrom(*text, key, all, "")
	if err != nil {
		return nil, err
	}
	return &found, nil
}

// choiceFrom finds text among the names in all. Case, spaces and hyphens are forgiven:
// "Depends on" is depends_on.
func choiceFrom[T ~string](text, key string, all []T, hint string) (T, error) {
	normalized := strings.ToLower(trimmed(text))
	normalized = strings.ReplaceAll(strings.ReplaceAll(normalized, " ", "_"), "-", "_")
	names := make([]string, len(all))
	for index, item := range all {
		if string(item) == normalized {
			return item, nil
		}
		names[index] = string(item)
	}
	if hint != "" {
		hint = " " + hint
	}
	var none T
	return none, toolError(`"%s" must be one of: %s; got "%s".%s`, key, strings.Join(names, ", "), text, hint)
}

// project returns a project reference: an id (number, "3", "#3"), a name or a folder.
// Empty when the argument is absent or blank.
func (a Arguments) project() (string, error) {
	const key = "project"
	value, ok := a.given(key)
	if !ok {
		return "", nil
	}
	switch value.kind {
	case jsonString:
		clean := trimmed(value.text)
		if rest, ok := strings.CutPrefix(clean, "#"); ok {
			if _, err := strconv.ParseInt(rest, 10, 64); err == nil {
				return rest, nil
			}
		}
		return clean, nil
	case jsonInt, jsonDouble:
		if number, ok := integerFrom(value); ok {
			return strconv.FormatInt(number, 10), nil
		}
	}
	return "", toolError(`"%s" must be a project id or name, for example %s: 3 or %s: "troy".`, key, key, key)
}
