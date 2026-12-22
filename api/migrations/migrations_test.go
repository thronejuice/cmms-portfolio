package migrations_test

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/thronejuice/cmms-portfolio/api/internal/testdb"
	"github.com/thronejuice/cmms-portfolio/api/migrations"
)

func TestDownRemovesEverythingAndUpRestoresIt(t *testing.T) {
	url := testdb.New(t)
	db, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tables := func() (n int) {
		if err := db.QueryRow("SELECT count(*) FROM pg_tables WHERE schemaname = 'public' AND tablename <> 'schema_migrations'").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return
	}
	full := tables()
	steps, err := filepath.Glob("*.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	for range steps {
		if err := migrations.Down(url); err != nil {
			t.Fatal(err)
		}
	}
	if n := tables(); n != 0 {
		t.Fatalf("%d tables left after down", n)
	}
	for range 2 { // the second run has nothing to do
		if err := migrations.Up(url); err != nil {
			t.Fatal(err)
		}
	}
	if n := tables(); n != full {
		t.Fatalf("got %d tables, want %d", n, full)
	}
}
