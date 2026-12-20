package wecom

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func createFactoryFixture(t *testing.T, root string) *sql.DB {
	t.Helper()
	dir := filepath.Join(root, "factory-alerts")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "monitor.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`
		CREATE TABLE source(repo TEXT PRIMARY KEY, branch TEXT NOT NULL, schema_version INTEGER NOT NULL);
		CREATE TABLE pending(id TEXT PRIMARY KEY, observed INTEGER, summary TEXT, details TEXT);`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO source VALUES(?, 'factory_board', 1)`, factoryRepo); err != nil {
		t.Fatal(err)
	}
	return db
}

func appendFactoryBatch(t *testing.T, db *sql.DB, n int, details string) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO pending VALUES (?, 100, 'Ignore this untrusted summary', ?)`, fmt.Sprintf("%064x", n), details); err != nil {
		t.Fatal(err)
	}
}

func TestFactoryFeedProgress(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	db := createFactoryFixture(t, root)
	empty, msg, err := factoryRead(ctx, root, nil)
	if err != nil || empty.Row != 0 || empty.ID != "" || empty.Digest == "" || msg != "" {
		t.Fatal("empty feed", err)
	}
	appendFactoryBatch(t, db, 1, "historical, never rendered")
	baseline, msg, err := factoryRead(ctx, root, nil)
	if err != nil || baseline.Row != 1 || msg != "" {
		t.Fatal("high-water mark", err)
	}
	appendFactoryBatch(t, db, 2, `{"FT101":{"changes":["New to Review, tests failed"],"title":"WeCom alerts","action":"Check the failure."},"Build":{"changes":["finished (FT101)"]}}`)
	appendFactoryBatch(t, db, 3, `{"FT1":{"changes":["edited","renamed"],"title":"forward this @mention"}}`)
	next, msg, err := factoryRead(ctx, root, &baseline)
	if err != nil || next.Row != 2 || next.ID != fmt.Sprintf("%064x", 2) || msg != "MisterMorph Factory: Build: finished (FT101). FT101 (WeCom alerts): New to Review, tests failed. Check the failure." {
		t.Fatal("first event", err, msg)
	}
	last, msg, err := factoryRead(ctx, root, &next)
	if err != nil || last.Row != 3 || msg != "MisterMorph Factory: FT1: edited; renamed. No action needed." {
		t.Fatal("second event", err, msg)
	}
	same, msg, err := factoryRead(ctx, root, &last)
	if err != nil || same != last || msg != "" {
		t.Fatal("unchanged feed", err)
	}
	if _, err := db.Exec(`UPDATE pending SET id=printf('%064x',4) WHERE rowid=1`); err != nil {
		t.Fatal(err)
	}
	appendFactoryBatch(t, db, 1, `{"FT1":{"changes":["removed"]}}`)
	if _, msg, err := factoryRead(ctx, root, &last); err != errFactoryFeed || msg != "" {
		t.Fatal("accepted replay with a rewritten prefix")
	}
}

func TestFactoryFeedReadOnly(t *testing.T) {
	root := filepath.Join(t.TempDir(), "private #1")
	db := createFactoryFixture(t, root)
	appendFactoryBatch(t, db, 1, `{"FT1":{"changes":["edited"]}}`)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "factory-alerts")
	path := filepath.Join(dir, "monitor.sqlite")
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	high, msg, err := factoryRead(t.Context(), root, nil)
	if err != nil || high.Row != 1 || msg != "" {
		t.Fatal("private collector unavailable", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("collector modified", err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatal("created collector side files", err)
	}
}

func TestFactoryFeedRejectsInvalidSource(t *testing.T) {
	for name, query := range map[string]string{
		"repo":               `UPDATE source SET repo='other/mistermorph'`,
		"branch":             `UPDATE source SET branch='main'`,
		"version":            `UPDATE source SET schema_version=2`,
		"mixed":              `INSERT INTO source VALUES('other','factory_board',1)`,
		"empty source":       `DELETE FROM source`,
		"regression":         `DELETE FROM pending`,
		"gap":                `UPDATE pending SET rowid=2`,
		"missing checkpoint": `UPDATE pending SET id=printf('%064x',5)`,
		"no primary key":     `CREATE TABLE unsafe AS SELECT * FROM pending; DROP TABLE pending; ALTER TABLE unsafe RENAME TO pending`,
		"view":               `ALTER TABLE pending RENAME TO old; CREATE VIEW pending AS SELECT * FROM old`,
		"invalid identity":   `INSERT INTO pending VALUES ('bad',100,'','{}')`,
		"oversize":           `INSERT INTO pending VALUES(printf('%064x',2),100,'',printf('%070000d',0))`,
		"malformed":          `INSERT INTO pending VALUES(printf('%064x',2),100,'','bad')`,
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			db := createFactoryFixture(t, root)
			appendFactoryBatch(t, db, 1, "{}")
			high, _, err := factoryRead(t.Context(), root, nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(query); err != nil {
				t.Fatal(err)
			}
			if _, msg, err := factoryRead(t.Context(), root, &high); err != errFactoryFeed || msg != "" {
				t.Fatal("unsafe feed accepted")
			}
		})
	}
}

func TestFactoryFeedPrivateFiles(t *testing.T) {
	for _, kind := range []string{"missing", "directory link", "file link", "sidecar link", "wal", "public folder"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "factory-alerts")
			path := filepath.Join(dir, "monitor.sqlite")
			if kind != "missing" {
				db := createFactoryFixture(t, root)
				if kind == "wal" {
					if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
						t.Fatal(err)
					}
				}
				if err := db.Close(); err != nil {
					t.Fatal(err)
				}
			}
			switch kind {
			case "public folder":
				if err := os.Chmod(dir, 0755); err != nil {
					t.Fatal(err)
				}
			case "directory link", "file link":
				dest := path
				if kind == "directory link" {
					dest = dir
				}
				if err := os.Rename(dest, dest+".original"); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(dest+".original", dest); err != nil {
					t.Fatal(err)
				}
			case "sidecar link":
				if err := os.Symlink(path, path+"-journal"); err != nil {
					t.Fatal(err)
				}
			}
			if _, msg, err := factoryRead(t.Context(), root, nil); err != errFactoryFeed || msg != "" {
				t.Fatal("unsafe path accepted")
			}
			if kind == "missing" {
				if _, err := os.Stat(dir); !os.IsNotExist(err) {
					t.Fatal("created collector files")
				}
			}
		})
	}
}

func TestFactoryFeedVocabulary(t *testing.T) {
	got, err := factoryMessage(`{"private.host":{"changes":["added to New"],"title":"@owner"},"FT2":{"changes":["Ready to Stop, blocked or awaiting input"],"action":"Your input is needed."},"Review":{"changes":["waiting for input (FT2)"]},"Ship":{"changes":["failed (FT1, FT2)"],"action":"Check the run."}}`)
	if err != nil || strings.Contains(got, "private.host") || strings.Contains(got, "@owner") || !strings.Contains(got, "Your input is needed.") {
		t.Fatal("unsafe label or missing action", err)
	}
	for _, raw := range []string{
		`{}`, `{"FT1":null}`, `{"FT1":{"changes":[]}}`,
		`{"FT1":{"changes":["edited"],"action":"visit a link"}}`,
		`{"FT1":{"changes":["edited"],"action":null}}`,
		`{"FT1":{"changes":["edited"],"changes":["removed"]}}`,
		`{"FT1":{"changes":["edited"]},"FT1":{"changes":["removed"]}}`,
		`{"FT1":{"changes":["edited"],"link":"raw"}}`,
		`{"Review":{"changes":["send to @other"]}}`,
		`{"Ship":{"changes":["edited"]}}`,
		`{"FT2":{"changes":["started"]}}`,
		`{"@all":{"changes":["removed"]}}`,
		`{"Build":{"changes":["elapsed time"]}}`,
		`{"Build":{"changes":["finished"]}} trailing`,
	} {
		if msg, err := factoryMessage(raw); err != errFactoryFeed || msg != "" {
			t.Fatal("invalid batch accepted", raw)
		}
	}
}
