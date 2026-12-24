package agentdb

import (
	"context"
	"github.com/quailyquaily/mistermorph/internal/sqlitedb"
	"os"
	"path/filepath"
	"testing"
)

func TestExact17To18(t *testing.T) {
	ctx := context.Background()
	p := filepath.Join(t.TempDir(), "example.sqlite")
	all := migrations()
	if len(all) != 18 {
		t.Fatal(len(all))
	}
	before := all[:17]
	db, e := sqlitedb.Open(ctx, p, before)
	if e != nil {
		t.Fatal(e)
	}
	run := func(s string) {
		t.Helper()
		if _, e := db.Exec(s); e != nil {
			t.Fatal(e)
		}
	}
	count := func(q string, want int) {
		t.Helper()
		var v int
		if e := db.QueryRow(q).Scan(&v); e != nil || v != want {
			t.Fatal(e, v, want)
		}
	}
	stop := func() {
		if e := db.Close(); e != nil {
			t.Fatal(e)
		}
	}
	open := func(path string, m []sqlitedb.Migration) {
		db, e = sqlitedb.Open(ctx, path, m)
		if e != nil {
			t.Fatal(e)
		}
	}
	run(`INSERT INTO console_sessions(token_hash,created_at,expires_at) VALUES ('ordinary','t1','t2')`)
	stop()
	snap, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	bad := append([]sqlitedb.Migration{}, all...)
	bad[17].SQL += "; INSERT INTO nonexistent_table VALUES(1)"
	if v, err := sqlitedb.Open(ctx, p, bad); err == nil {
		v.Close()
		t.Fatal("accepted broken migration")
	}
	open(p, before)
	count("PRAGMA user_version", 17)
	count("SELECT count(*) FROM sqlite_master WHERE name='console_devices'", 0)
	stop()
	open(p, all)
	count("PRAGMA user_version", 18)
	count("SELECT count(*) FROM console_sessions WHERE device_id IS NULL", 1)
	run(`INSERT INTO console_devices VALUES ('demo',X'01','local','t1','t2')`)
	run(`INSERT INTO console_sessions(token_hash,created_at,expires_at,device_id) VALUES ('linked','t1','t2','demo')`)
	stop()
	open(p, all)
	count("SELECT count(*) FROM console_sessions", 2)
	run(`DELETE FROM console_devices`)
	count("SELECT count(*) FROM console_sessions", 1)
	count("SELECT count(*) FROM console_sessions WHERE token_hash='ordinary'", 1)
	stop()
	if v, err := sqlitedb.Open(ctx, p, before); err == nil {
		v.Close()
		t.Fatal("accepted unsafe downgrade")
	}
	q := p + ".copy"
	if err := os.WriteFile(q, snap, 0600); err != nil {
		t.Fatal(err)
	}
	open(q, before)
	count("PRAGMA user_version", 17)
	count("SELECT count(*) FROM console_sessions WHERE token_hash='ordinary'", 1)
	stop()
}
