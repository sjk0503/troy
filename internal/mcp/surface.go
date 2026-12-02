package mcp

import "github.com/sjk0503/troy/internal/usage"

// What this build adds to every session of an agent before any work is done: the server
// instructions and the tool definitions. `troy stats` and the app show it, and
// surface_test.go holds it under its ceilings.

// TextSize is the size of a text: its characters (code points), its bytes in UTF-8, and its
// estimated tokens (usage.EstimateTokens).
type TextSize struct {
	Chars  int
	Bytes  int
	Tokens float64
}

// SizeOf measures text.
func SizeOf(text string) TextSize {
	return TextSize{Chars: characterCount(text), Bytes: len(text), Tokens: usage.EstimateTokens(text)}
}

// Surface is the fixed part of what Troy costs a session.
type Surface struct {
	// Instructions is the server instructions, sent once per session.
	Instructions TextSize
	// AlwaysLoaded is the definitions a client with tool search loads up front
	// (`anthropic/alwaysLoad`), as a model is given them; AlwaysLoadedTools names them.
	AlwaysLoaded      TextSize
	AlwaysLoadedTools []string
	// AllTools is every definition as a model is given it, which is what a client without
	// tool search puts into every session.
	AllTools  TextSize
	ToolCount int
}

// ModelView is the tool as a model is given it: its name, its description and its input
// schema. The title, the annotations and `_meta` of the listing are for the client and never
// reach the model, so they are not part of what a session pays for.
func (t ToolSpec) ModelView() JSON {
	return JSONObject(map[string]JSON{
		"name":         JSONString(t.Name),
		"description":  JSONString(t.Description),
		"input_schema": t.Schema,
	})
}

// MeasureSurface measures the surface of this build.
func MeasureSurface() Surface {
	tools := Tools()
	var all, always []JSON
	var names []string
	for _, tool := range tools {
		all = append(all, tool.ModelView())
		if tool.AlwaysLoad {
			always = append(always, tool.ModelView())
			names = append(names, tool.Name)
		}
	}
	return Surface{
		Instructions:      SizeOf(Instructions),
		AlwaysLoaded:      SizeOf(JSONArray(always).Text()),
		AlwaysLoadedTools: names,
		AllTools:          SizeOf(JSONArray(all).Text()),
		ToolCount:         len(tools),
	}
}
