package erp_test

import (
	"os"
	"path/filepath"
	"testing"
)

// demo is the app with a small, fixed set of records, so that the data people
// see in the demo can grow without changing the amounts these tests expect.
func demo(t *testing.T) string { t.Helper(); return copied(t, "testdata/seed.json") }

// copied is the app with the records of a file.
func copied(t *testing.T, seed string) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"components", "pages", "public"} {
		if e := os.CopyFS(filepath.Join(dir, name), os.DirFS(filepath.Join("app", name))); e != nil {
			t.Fatal(e)
		}
	}
	for to, from := range map[string]string{"app.json": "app/app.json", "registry.json": "app/registry.json", "seed.json": seed} {
		b, e := os.ReadFile(from)
		if e == nil {
			e = os.WriteFile(filepath.Join(dir, to), b, 0o600)
		}
		if e != nil {
			t.Fatal(e)
		}
	}
	return dir
}
