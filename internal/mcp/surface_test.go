package mcp

import (
	"strings"
	"testing"
)

// The fixed part of what Troy costs every session cannot creep: each size has a ceiling a
// little above what was achieved (IMPROVEMENTS-SPEC I1). Raise one only on purpose, with the
// reason in the commit.
const (
	ceilingInstructions = 1_100
	ceilingToolsList    = 6_500 // the whole `tools/list` result of the handshake protocol, as sent
	ceilingAlwaysLoaded = 2_600 // the two definitions loaded up front, as a model is given them
	// Codex refuses a tool whose input schema is over 5,000 bytes.
	ceilingSchema = 4_000
	// A server's instructions for a session that told it no folder add one paragraph: every
	// call names its project.
	ceilingRemoteInstructions = 1_200
)

func TestSurfaceStaysSmall(t *testing.T) {
	surface := MeasureSurface()
	expect(t, surface.Instructions.Bytes <= ceilingInstructions, "instructions: %d bytes, ceiling %d", surface.Instructions.Bytes, ceilingInstructions)
	expect(t, len(RemoteInstructions) <= ceilingRemoteInstructions, "remote instructions: %d bytes, ceiling %d", len(RemoteInstructions), ceilingRemoteInstructions)
	whole := JSONObject(map[string]JSON{"tools": ToolListing()}).Text()
	expect(t, len(whole) <= ceilingToolsList, "tools/list: %d bytes, ceiling %d", len(whole), ceilingToolsList)
	expect(t, surface.AlwaysLoaded.Bytes <= ceilingAlwaysLoaded, "always-loaded definitions: %d bytes, ceiling %d", surface.AlwaysLoaded.Bytes, ceilingAlwaysLoaded)
	equal(t, strings.Join(surface.AlwaysLoadedTools, ","), "troy_save,troy_update")
	for _, tool := range Tools() {
		size := len(tool.Schema.Text())
		expect(t, size <= ceilingSchema, "%s: input schema of %d bytes, ceiling %d", tool.Name, size, ceilingSchema)
	}
	// The order is fixed: clients cache the list, and a reordered one reads as a new one.
	var names []string
	for _, tool := range Tools() {
		names = append(names, tool.Name)
	}
	equal(t, strings.Join(names, ","), "troy_context,troy_save,troy_update,troy_link,troy_search,troy_read,troy_projects,troy_new_project")
	var views []JSON
	for _, tool := range Tools() {
		views = append(views, tool.ModelView())
	}
	expect(t, surface.ToolCount == 8 && surface.AllTools.Bytes == len(JSONArray(views).Text()), "every definition is measured")
	// What a model is given is the name, the description and the schema, nothing else.
	view := Tools()[1].ModelView().Text()
	expect(t, strings.Contains(view, `"input_schema"`) && !strings.Contains(view, "annotations") && !strings.Contains(view, "alwaysLoad"), "the model's view of a tool: %s", view)
}

// No em dash and no middle dot in anything the server sends before work starts.
func TestSurfaceHasNoLongDashesOrMiddleDots(t *testing.T) {
	for name, text := range map[string]string{
		"instructions": Instructions, "remote instructions": RemoteInstructions, "tools": ToolListing().Text(),
		"snippet": ProjectSnippet, "session start": SessionStartLine,
	} {
		for _, forbidden := range []string{"—", "·"} {
			if strings.Contains(text, forbidden) {
				t.Errorf("%s contains %q", name, forbidden)
			}
		}
	}
	// The first paragraph, which was measured to make agents use Troy, is unchanged.
	hasPrefix(t, Instructions, "Troy is the project memory every AI session on this machine shares. Use it without being asked: call troy_context when you start work, then troy_save each decision, finding and finished piece of work as it happens.\n\n")
	// A server's variant keeps that rule and fits it in what Codex shows of a server.
	first, _, _ := strings.Cut(RemoteInstructions, "\n")
	hasSuffix(t, first, "Use it without being asked: call troy_context when you start work, then troy_save each decision, finding and finished piece of work as it happens.")
	expect(t, characterCount(first) <= LeadLength-3, "the remote first paragraph is %d characters", characterCount(first))
	hasSuffix(t, RemoteInstructions, strings.SplitN(Instructions, "\n", 2)[1])
}
