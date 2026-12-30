package erp_test

import (
	"testing"

	"github.com/ckluis/binnenkern/tests/listed"
)

// Every test that can use PostgreSQL runs with it in postgres.sh, or is in
// files-only.txt because it needs only files. The one that needs a browser too
// is in the workflow.
func TestEveryTestIsListed(t *testing.T) {
	// The function apart only asks whether tests can run next to each other.
	wrong, e := listed.Check([]string{"."}, []string{"postgres.sh", ".github/workflows/tests.yml"}, "files-only.txt", "apart")
	if e != nil {
		t.Fatal(e)
	}
	for _, x := range wrong {
		t.Error(x)
	}
}
