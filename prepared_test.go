package erp_test

import (
	"crypto/sha256"
	"database/sql"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

type closer interface{ Close() }
type nothingOpen struct{}

func (nothingOpen) Close() {}

// prepared fills the empty database of a test. Most tests start with the same
// definitions and records, and to write them takes longer than the test. When
// BK_PREPARED is the start of a name, the first test that needs them keeps a
// copy of its database under that name, and the next ones begin with the copy.
// The options that make another database make another copy.
func prepared(t *testing.T, o bk.Options) (closer, error) {
	t.Helper()
	prefix := os.Getenv("BK_PREPARED")
	at, e := url.Parse(o.DatabaseURL)
	if prefix == "" || e != nil || !o.InitDatabase {
		return bk.Open(o)
	}
	sum := sha256.New()
	files := os.DirFS(o.Dir)
	if e = fs.WalkDir(files, ".", func(name string, d fs.DirEntry, e error) error {
		// A running application keeps its own files in .data.
		if e != nil || d.IsDir() {
			if e == nil && d.Name() == ".data" {
				return fs.SkipDir
			}
			return e
		}
		b, e := fs.ReadFile(files, name)
		fmt.Fprintf(sum, "%s %d\n%s", name, len(b), b)
		return e
	}); e != nil {
		return nil, e
	}
	if o.Now != nil {
		// The copy is not from later than the test that begins with it.
		hour := o.Now().Truncate(time.Hour)
		o.Now = func() time.Time { return hour }
		fmt.Fprintln(sum, hour)
	}
	v := reflect.ValueOf(o)
	for i := range v.NumField() {
		f, x := v.Type().Field(i), v.Field(i)
		switch f.Name {
		// Where a test keeps its things, and who may sign in with a secret.
		case "Dir", "File", "FileDirectory", "DatabaseURL", "Identities", "Now":
			continue
		}
		if x.IsZero() || !f.IsExported() {
			continue
		}
		switch x.Kind() {
		case reflect.Func, reflect.Pointer, reflect.Interface:
			fmt.Fprintln(sum, f.Name)
		default:
			fmt.Fprintf(sum, "%s %v\n", f.Name, x.Interface())
		}
	}
	mine, kept := strings.TrimPrefix(at.Path, "/"), fmt.Sprintf("%s%x", prefix, sum.Sum(nil)[:6])
	at.Path = "/postgres"
	db, e := sql.Open("pgx", at.String())
	if e != nil {
		return nil, e
	}
	defer db.Close()
	// The lock belongs to a connection, so everything goes over one.
	db.SetMaxOpenConns(1)
	if _, e = db.Exec("SELECT pg_advisory_lock(hashtext($1))", kept); e != nil {
		return nil, e
	}
	var there bool
	if e = db.QueryRow("SELECT EXISTS(SELECT FROM pg_database WHERE datname=$1)", kept).Scan(&there); e != nil {
		return nil, e
	}
	if there {
		for _, q := range []string{"DROP DATABASE " + mine + " WITH (FORCE)", "CREATE DATABASE " + mine + " TEMPLATE " + kept} {
			if _, e = db.Exec(q); e != nil {
				return nil, e
			}
		}
		return nothingOpen{}, nil
	}
	x, e := bk.Open(o)
	if e != nil {
		return nil, e
	}
	x.Close()
	if o.FileDirectory != "" {
		// A copy of the database would miss the files that belong to it.
		if list, _ := os.ReadDir(o.FileDirectory); len(list) > 0 {
			return nothingOpen{}, nil
		}
	}
	_, e = db.Exec("CREATE DATABASE " + kept + " TEMPLATE " + mine)
	return nothingOpen{}, e
}
