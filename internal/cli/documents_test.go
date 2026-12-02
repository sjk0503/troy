package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The documents name files of this repository: pictures and other documents. A link to a file
// that is not there shows as a broken picture on the project's page, and a picture no document
// shows is left over from an earlier app (the review of 0.3 found both: the README named
// twelve pictures of which ten were missing, beside eight that nothing used).
func TestTheDocumentsLinkToFilesThatExist(t *testing.T) {
	root := filepath.Join("..", "..")
	link := regexp.MustCompile(`\]\(([^)\s]+)\)`)
	shown := map[string]bool{}
	for _, name := range []string{
		"README.md", "README.ko.md", "CONTRIBUTING.md", "CLAUDE.md",
		"docs/ARCHITECTURE.md", "docs/HTTP-API.md", "docs/RESEARCH.md",
	} {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		check(t, err)
		for _, match := range link.FindAllStringSubmatch(string(data), -1) {
			target, _, _ := strings.Cut(match[1], "#")
			if target == "" || strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") {
				continue
			}
			path := filepath.Join(root, filepath.Dir(filepath.FromSlash(name)), filepath.FromSlash(target))
			if _, err := os.Stat(path); err != nil {
				t.Errorf("%s links to %s, which is not there", name, match[1])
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
