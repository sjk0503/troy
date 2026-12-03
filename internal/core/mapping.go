package core

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/sjk0503/troy/internal/sqlitedb"
)

// Conversions between SQLite rows and the public model types.

// Timestamps are stored as integer milliseconds since 1970.

func clockDate(millis int64) time.Time { return time.UnixMilli(millis) }

func clockMillis(moment time.Time) int64 { return moment.UnixMilli() }

func optionalDate(millis *int64) *time.Time {
	if millis == nil {
		return nil
	}
	moment := clockDate(*millis)
	return &moment
}

// decodeStrings reads a JSON array of strings as it is stored in `tags` and `paths`.
// Anything else reads as no strings. The result is never nil.
func decodeStrings(text string) []string {
	if text == "[]" || text == "" {
		return []string{}
	}
	var values []string
	if err := json.Unmarshal([]byte(text), &values); err != nil || values == nil {
		return []string{}
	}
	return values
}

// encodeStrings writes a JSON array of strings exactly as the Swift version's JSONEncoder does
// (with slashes left alone): no spaces, `"` and `\` escaped, control characters as \b \f \n \r \t
// or \u00xx, and everything else as it is. Go's own encoder would also escape `<`, `>` and `&`,
// and the stored text is indexed and compared as text.
func encodeStrings(values []string) string {
	if len(values) == 0 {
		return "[]"
	}
	var text strings.Builder
	text.WriteByte('[')
	for index, value := range values {
		if index > 0 {
			text.WriteByte(',')
		}
		text.WriteByte('"')
		for position := 0; position < len(value); position++ {
			switch character := value[position]; character {
			case '"':
				text.WriteString(`\"`)
			case '\\':
				text.WriteString(`\\`)
			case '\b':
				text.WriteString(`\b`)
			case '\f':
				text.WriteString(`\f`)
			case '\n':
				text.WriteString(`\n`)
			case '\r':
				text.WriteString(`\r`)
			case '\t':
				text.WriteString(`\t`)
			default:
				if character < 0x20 {
					text.WriteString(`\u00`)
					if character < 0x10 {
						text.WriteByte('0')
					}
					text.WriteString(strconv.FormatUint(uint64(character), 16))
				} else {
					text.WriteByte(character)
				}
			}
		}
		text.WriteByte('"')
	}
	text.WriteByte(']')
	return text.String()
}

// summaryColumns are the columns readSummary consumes, in order, for the records table aliased as alias.
func summaryColumns(alias string) string {
	a := alias
	return a + ".id, " + a + ".project_id, " + a + ".kind, " + a + ".status, " + a + ".title, " +
		"substr(" + a + ".body, 1, " + strconv.Itoa(LimitPreviewChars) + "), " + a + ".tags, " + a + ".paths, " + a + ".source, " +
		a + ".assignee, " + a + ".claimed_at, " +
		"EXISTS (SELECT 1 FROM links WHERE target_id = " + a + ".id AND relation = 'supersedes'), " +
		"(SELECT count(*) FROM links WHERE source_id = " + a + ".id) + (SELECT count(*) FROM links WHERE target_id = " + a + ".id), " +
		a + ".created_at, " + a + ".updated_at"
}

const (
	linkColumns    = "l.id, l.source_id, l.target_id, l.relation, l.note, l.created_by, l.created_at"
	projectColumns = "id, name, summary, status, created_at, updated_at"
)

func collapseWhitespace(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

func readSummary(row *sqlitedb.Row) RecordSummary {
	var summary RecordSummary
	summary.ID = row.Int()
	summary.ProjectID = row.Int()
	summary.Kind = KindNote
	if kind, ok := ParseRecordKind(row.Text()); ok {
		summary.Kind = kind
	}
	summary.Status = StatusOpen
	if status, ok := ParseRecordStatus(row.Text()); ok {
		summary.Status = status
	}
	summary.Title = row.Text()
	summary.Preview = collapseWhitespace(row.Text())
	summary.Tags = decodeStrings(row.Text())
	summary.Paths = decodeStrings(row.Text())
	summary.Source = row.Text()
	summary.Assignee = row.OptText()
	summary.ClaimedAt = optionalDate(row.OptInt())
	summary.IsSuperseded = row.Int() != 0
	summary.LinkCount = int(row.Int())
	summary.CreatedAt = clockDate(row.Int())
	summary.UpdatedAt = clockDate(row.Int())
	return summary
}

func readRecord(row *sqlitedb.Row) Record {
	summary := readSummary(row)
	return Record{RecordSummary: summary, Body: row.Text(), Rev: int(row.Int())}
}

func readLink(row *sqlitedb.Row) RecordLink {
	var link RecordLink
	link.ID = row.Int()
	link.SourceID = row.Int()
	link.TargetID = row.Int()
	link.Relation = RelatesTo
	if relation, ok := ParseRelation(row.Text()); ok {
		link.Relation = relation
	}
	link.Note = row.Text()
	link.CreatedBy = row.Text()
	link.CreatedAt = clockDate(row.Int())
	return link
}

func placeholders(count int) string {
	if count <= 0 {
		return ""
	}
	return strings.Repeat("?, ", count-1) + "?"
}

func int64Values(ids []int64) []any {
	values := make([]any, len(ids))
	for index, id := range ids {
		values[index] = id
	}
	return values
}
