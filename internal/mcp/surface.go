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
	// (`anthropic/alwaysLoad`), as a JSON list; AlwaysLoadedTools names them.
	AlwaysLoaded      TextSize
	AlwaysLoadedTools []string
	// AllTools is every definition, as the `tools` list of `tools/list`, which clients
	// without tool search load whole.
	AllTools  TextSize
	ToolCount int
}

// MeasureSurface measures the surface of this build.
func MeasureSurface() Surface {
	tools := Tools()
	var always []JSON
	var names []string
	for _, tool := range tools {
		if tool.AlwaysLoad {
			always = append(always, tool.Listing())
			names = append(names, tool.Name)
		}
	}
	return Surface{
		Instructions:      SizeOf(Instructions),
		AlwaysLoaded:      SizeOf(JSONArray(always).Text()),
		AlwaysLoadedTools: names,
		AllTools:          SizeOf(ToolListing().Text()),
		ToolCount:         len(tools),
	}
}
