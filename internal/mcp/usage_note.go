package mcp

// UsageNote is what one tool call reports about itself for the usage log: the project it
// worked in, counts and record numbers. Never titles, bodies, search words or folder paths.
//
// The server hands a fresh note to each call and writes it to the log afterwards, also when
// the call fails. On the command line the note is filled and dropped.
type UsageNote struct {
	// ProjectID is the project the call worked in; nil when it worked in none.
	ProjectID *int64
	fields    map[string]JSON
}

// NewUsageNote returns an empty note.
func NewUsageNote() *UsageNote { return &UsageNote{fields: map[string]JSON{}} }

// Set notes one field.
func (n *UsageNote) Set(key string, value JSON) {
	if n.fields == nil {
		n.fields = map[string]JSON{}
	}
	n.fields[key] = value
}

// setProject notes the project the call worked in.
func (n *UsageNote) setProject(id int64) { n.ProjectID = &id }

// Field returns one noted field; ok is false when it was not set.
func (n *UsageNote) Field(key string) (value JSON, ok bool) {
	value, ok = n.fields[key]
	return value, ok
}

// Fields returns what was noted so far.
func (n *UsageNote) Fields() map[string]JSON { return n.fields }

// Detail is the fields as the text of a JSON object.
func (n *UsageNote) Detail() string { return JSONObject(n.fields).Text() }
