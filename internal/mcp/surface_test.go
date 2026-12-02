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
	ceilingToolsList    = 6_500 // the whole `tools/list` result of the handshake protocol
	ceilingAlwaysLoaded = 2_950
	// Codex refuses a tool whose input schema is over 5,000 bytes.
	ceilingSchema = 4_000
)

func TestSurfaceStaysSmall(t *testing.T) {
	surface := MeasureSurface()
	expect(t, surface.Instructions.Bytes <= ceilingInstructions, "instructions: %d bytes, ceiling %d", surface.Instructions.Bytes, ceilingInstructions)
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
	expect(t, surface.ToolCount == 8 && surface.AllTools.Bytes == len(ToolListing().Text()), "every definition is measured")
}

// No em dash and no middle dot in anything the server sends before work starts.
func TestSurfaceHasNoLongDashesOrMiddleDots(t *testing.T) {
	for name, text := range map[string]string{
		"instructions": Instructions, "tools": ToolListing().Text(), "snippet": ProjectSnippet, "session start": SessionStartLine,
	} {
		for _, forbidden := range []string{"—", "·"} {
			if strings.Contains(text, forbidden) {
				t.Errorf("%s contains %q", name, forbidden)
			}
		}
	}
	// The first paragraph, which was measured to make agents use Troy, is unchanged.
	hasPrefix(t, Instructions, "Troy is the project memory every AI session on this machine shares. Use it without being asked: call troy_context when you start work, then troy_save each decision, finding and finished piece of work as it happens.\n\n")
}
