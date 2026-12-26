package erp_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var liveMain = regexp.MustCompile(`<main[^>]* live[ >]`)

// The keys, such as C and the search box, work on every page with the menu.
func TestKeysWorkOnEveryPage(t *testing.T) {
	filepath.WalkDir("app/pages", func(path string, d fs.DirEntry, e error) error {
		if e != nil || d.IsDir() {
			return e
		}
		b, e := os.ReadFile(path)
		if text := string(b); strings.Contains(text, "<workspace-nav>") && !liveMain.MatchString(text) {
			t.Errorf("%s has the menu and no live part", path)
		}
		return e
	})
}
