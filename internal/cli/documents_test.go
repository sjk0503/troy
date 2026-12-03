package cli

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	// [text](target), ![alt](target), with the target bare or in angle brackets and an
	// optional title after it.
	inlineLink = regexp.MustCompile(`\]\(\s*(<[^>\n]*>|[^)\s]+)(?:\s+(?:"[^"]*"|'[^']*'|\([^)]*\)))?\s*\)`)
	// [label]: target
	referenceLink = regexp.MustCompile(`(?m)^ {0,3}\[[^\]\n]+\]:[ \t]*(<[^>\n]*>|\S+)`)
	htmlTag       = regexp.MustCompile(`<[A-Za-z][^>]*>`)
	htmlTarget    = regexp.MustCompile(`(?i)\s(?:src|href)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
)

// linkTargets lists what a Markdown text links to, as written but without angle brackets and
// percent escapes: inline links and pictures, reference definitions, and the src and href of
// HTML tags.
func linkTargets(text string) []string {
	var targets []string
	add := func(target string) {
		target = strings.TrimSuffix(strings.TrimPrefix(target, "<"), ">")
		if decoded, err := url.PathUnescape(target); err == nil {
			target = decoded
		}
		targets = append(targets, target)
	}
	for _, match := range inlineLink.FindAllStringSubmatch(text, -1) {
		add(match[1])
	}
	for _, match := range referenceLink.FindAllStringSubmatch(text, -1) {
		add(match[1])
	}
	for _, tag := range htmlTag.FindAllString(text, -1) {
		for _, match := range htmlTarget.FindAllStringSubmatch(tag, -1) {
			add(match[1] + match[2])
		}
	}
	return targets
}

func TestLinkTargets(t *testing.T) {
	cases := []struct{ text, want string }{
		{"see [the rules](docs/ARCHITECTURE.md) first", "docs/ARCHITECTURE.md"},
		{"![Now](docs/images/now.png)", "docs/images/now.png"},
		{`![Now](docs/images/now.png "What is in progress")`, "docs/images/now.png"},
		{"![Now](docs/images/now.png 'In progress')", "docs/images/now.png"},
		{"![Now](docs/images/now.png (In progress))", "docs/images/now.png"},
		{"[a](<docs/My File.md>)", "docs/My File.md"},
		{"[a](docs/My%20File.md)", "docs/My File.md"},
		{"[a]( docs/HTTP-API.md#sign-in )", "docs/HTTP-API.md#sign-in"},
		{"| a | [b](CONTRIBUTING.md) |", "CONTRIBUTING.md"},
		{"[a][rules]\n\n[rules]: docs/ARCHITECTURE.md", "docs/ARCHITECTURE.md"},
		{"   [rules]: <docs/ARCHITECTURE.md> \"The rules\"", "docs/ARCHITECTURE.md"},
		{`<img src="docs/images/now.png" width="600">`, "docs/images/now.png"},
		{"<a href='README.ko.md'>한국어</a>", "README.ko.md"},
		{`<img alt="x" width="10" SRC = "a.png"><a href="b.md">`, "a.png b.md"},
		{"plain text, a [checkbox] and (brackets) link to nothing", ""},
		{"    [not]: indented four spaces is code", ""},
	}
	for _, c := range cases {
		equal(t, strings.Join(linkTargets(c.text), " "), c.want)
	}
}

// The documents name files of this repository: pictures and other documents. A link to a file
// that is not there shows as a broken picture on the project's page, and a picture no document
// shows is left over from an earlier app (the review of 0.3 found both: the README named
// twelve pictures of which ten were missing, beside eight that nothing used).
func TestTheDocumentsLinkToFilesThatExist(t *testing.T) {
	root := filepath.Join("..", "..")
	shown := map[string]bool{}
	for _, name := range []string{
		"README.md", "README.ko.md", "CONTRIBUTING.md", "CLAUDE.md",
		"docs/ARCHITECTURE.md", "docs/HTTP-API.md", "docs/RESEARCH.md",
		"bench/handoff/README.md",
	} {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		check(t, err)
		for _, written := range linkTargets(string(data)) {
			target, _, _ := strings.Cut(written, "#")
			if target == "" || strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") {
				continue
			}
			path := filepath.Join(root, filepath.Dir(filepath.FromSlash(name)), filepath.FromSlash(target))
			if _, err := os.Stat(path); err != nil {
				t.Errorf("%s links to %s, which is not there", name, written)
			}
			if strings.HasPrefix(filepath.ToSlash(filepath.Clean(path)), "../../docs/images/") {
				shown[filepath.Base(path)] = true
			}
		}
	}
	pictures, err := os.ReadDir(filepath.Join(root, "docs", "images"))
	check(t, err)
	expect(t, len(pictures) > 0, "docs/images is empty")
	for _, picture := range pictures {
		expect(t, shown[picture.Name()], "docs/images/%s is in no document", picture.Name())
	}
}
