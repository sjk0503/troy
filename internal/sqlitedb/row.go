package sqlitedb

import (
	"database/sql/driver"
	"math"
	"strconv"
	"strings"
	"time"
)

// Row reads the columns of the current result row, left to right. The cursor moves on with
// every call, so the order of the calls must match the order of the selected columns.
//
// The readers convert as SQLite's own column functions do: Int of a NULL is 0 and of a text is
// the number it starts with, Text of a NULL is "" and of a number is its decimal form.
type Row struct {
	values []driver.Value
	column int
}

func (r *Row) next() driver.Value {
	if r.column >= len(r.values) {
		r.column++
		return nil
	}
	value := r.values[r.column]
	r.column++
	return value
}

// Rewind moves the cursor back to the first column.
func (r *Row) Rewind() { r.column = 0 }

// Skip moves the cursor past count columns.
func (r *Row) Skip(count int) { r.column += count }

// Int reads the next column as an integer. NULL reads as 0.
func (r *Row) Int() int64 { return asInteger(r.next()) }

// OptInt reads the next column as an integer, or nil when it is NULL.
func (r *Row) OptInt() *int64 {
	value := r.next()
	if value == nil {
		return nil
	}
	number := asInteger(value)
	return &number
}

// Double reads the next column as a floating point number. NULL reads as 0.
func (r *Row) Double() float64 {
	switch value := r.next().(type) {
	case float64:
		return value
	case int64:
		return float64(value)
	case string:
		return asReal(value)
	case []byte:
		return asReal(string(value))
	}
	return 0
}

// Text reads the next column as text. NULL reads as "".
func (r *Row) Text() string { return asText(r.next()) }

// OptText reads the next column as text, or nil when it is NULL.
func (r *Row) OptText() *string {
	value := r.next()
	if value == nil {
		return nil
	}
	read := asText(value)
	return &read
}

func asInteger(value driver.Value) int64 {
	switch value := value.(type) {
	case int64:
		return value
	case float64:
		switch {
		case value != value: // NaN
			return 0
		case value >= math.MaxInt64:
			return math.MaxInt64
		case value <= math.MinInt64:
			return math.MinInt64
		}
		return int64(value)
	case string:
		return leadingInteger(value)
	case []byte:
		return leadingInteger(string(value))
	case bool:
		if value {
			return 1
		}
	case time.Time:
		return value.UnixMilli()
	}
	return 0
}

// leadingInteger is the integer a text starts with, after white space; 0 when there is none.
func leadingInteger(text string) int64 {
	text = strings.TrimLeft(text, " \t\n\v\f\r")
	end := 0
	if end < len(text) && (text[end] == '-' || text[end] == '+') {
		end++
	}
	digits := end
	for end < len(text) && text[end] >= '0' && text[end] <= '9' {
		end++
	}
	if end == digits {
		return 0
	}
	number, err := strconv.ParseInt(text[:end], 10, 64)
	if err != nil {
		// Out of range: SQLite stops at the nearest end of the range.
		if text[0] == '-' {
			return math.MinInt64
		}
		return math.MaxInt64
	}
	return number
}

func asReal(text string) float64 {
	text = strings.TrimSpace(text)
	if number, err := strconv.ParseFloat(text, 64); err == nil {
		return number
	}
	return float64(leadingInteger(text))
}

func asText(value driver.Value) string {
	switch value := value.(type) {
	case string:
		return value
	case []byte:
		return string(value)
	case int64:
		return strconv.FormatInt(value, 10)
	case float64:
		formatted := strconv.FormatFloat(value, 'g', 15, 64)
		if !strings.ContainsAny(formatted, ".eIN") {
			return formatted + ".0"
		}
		if exponent := strings.IndexByte(formatted, 'e'); exponent >= 0 && !strings.Contains(formatted[:exponent], ".") {
			return formatted[:exponent] + ".0" + formatted[exponent:]
		}
		return formatted
	case bool:
		if value {
			return "1"
		}
		return "0"
	case time.Time:
		return value.Format("2006-01-02 15:04:05.999999999-07:00")
	}
	return ""
}
