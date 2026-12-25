package agentdb

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/quailyquaily/mistermorph/internal/sqlitedb"
)

func TestExact17To18(t *testing.T) {
	ctx := context.Background()
	p := filepath.Join(t.TempDir(), "example.sqlite")
	if got := len(migrations()); got != 19 {
		t.Fatalf("migration count = %d, want 19", got)
	}
	all := migrations()[:18]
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
	bad[17].Apply = func(ctx context.Context, tx *sql.Tx) error {
		if err := all[17].Apply(ctx, tx); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO nonexistent_table VALUES(1)`)
		return err
	}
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

	// A shipped 18 can have active and idle grants as well as ordinary sessions.
	open(p, all)
	run(`INSERT INTO console_device_identity VALUES(1,X'0102',X'0304')`)
	run(`INSERT INTO console_devices VALUES ('active',X'05','scope','t1','t2'), ('idle',X'06','scope','t1','t2')`)
	run(`INSERT INTO console_sessions (token_hash,created_at,expires_at,device_id) VALUES ('linked','t1','t3','active')`)
	run(`INSERT INTO job_wecom_targets VALUES('keep','target','revision')`)
	stop()
	broken := migrations()
	broken[18].Apply = func(ctx context.Context, tx *sql.Tx) error {
		if err := reconcileConsoleClients(ctx, tx); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO nonexistent_table VALUES(1)`)
		return err
	}
	if db, err := sqlitedb.Open(ctx, p, broken); err == nil {
		db.Close()
		t.Fatal("accepted a partial upgrade")
	}
	open(p, all)
	count("PRAGMA user_version", 18)
	count(`SELECT count(*) FROM pragma_table_info('console_sessions') WHERE name='client_id'`, 0)
	count(`SELECT count(*) FROM console_sessions`, 2)
	stop()
	for range 2 {
		open(p, migrations())
		count("PRAGMA user_version", 19)
		count(`SELECT count(*) FROM console_device_identity WHERE signing_key=X'0102' AND password_epoch=X'0304'`, 1)
		count(`SELECT count(*) FROM console_devices WHERE id='idle' AND public_key=X'06' AND scope='scope' AND last_used='t2'`, 1)
		count(`SELECT count(*) FROM console_devices d JOIN console_sessions s ON s.device_id=d.id WHERE s.token_hash='linked' AND s.expires_at='t3' AND s.client_id='' AND d.id='active' AND d.public_key=X'05'`, 1)
		count(`SELECT count(*) FROM console_clients c JOIN console_sessions s ON s.client_id=c.id WHERE s.token_hash='ordinary' AND s.expires_at='t2' AND s.device_id IS NULL AND length(c.id)=24`, 1)
		count(`SELECT count(*) FROM console_clients`, 1)
		count(`SELECT count(*) FROM job_wecom_targets WHERE revision='revision'`, 1)
		stop()
	}
	if db, err := sqlitedb.Open(ctx, p, all); err == nil {
		db.Close()
		t.Fatal("schema 18 unexpectedly opened schema 19")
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

// Stock gave steps 17 and 18 different meanings. Use its actual schema,
// including the NOT NULL binding, not a version number on a fork database.
func TestConsoleClientsUpgradeFromStock(t *testing.T) {
	const stockDevices = `
CREATE TABLE console_devices (
	id           TEXT PRIMARY KEY,
	client_key   TEXT NOT NULL DEFAULT '',
	name         TEXT NOT NULL DEFAULT '',
	platform     TEXT NOT NULL DEFAULT '',
	user_agent   TEXT NOT NULL DEFAULT '',
	last_ip      TEXT NOT NULL DEFAULT '',
	created_at   TEXT NOT NULL,
	last_seen_at TEXT NOT NULL
);
CREATE UNIQUE INDEX console_devices_by_client_key ON console_devices (client_key) WHERE client_key <> '';

ALTER TABLE console_sessions ADD COLUMN device_id TEXT NOT NULL DEFAULT '';
UPDATE console_sessions SET device_id = lower(hex(randomblob(12)));
INSERT INTO console_devices (id, created_at, last_seen_at)
	SELECT device_id, created_at, created_at FROM console_sessions;
CREATE INDEX console_sessions_by_device ON console_sessions (device_id);
`
	const stockTrust = `
ALTER TABLE console_devices ADD COLUMN trust_key TEXT NOT NULL DEFAULT '';
ALTER TABLE console_devices ADD COLUMN trusted_at TEXT NOT NULL DEFAULT '';
ALTER TABLE console_devices ADD COLUMN trust_expires_at TEXT NOT NULL DEFAULT '';
`
	for _, version := range []int{17, 18} {
		ctx := context.Background()
		path := filepath.Join(t.TempDir(), "stock.sqlite")
		before := append(migrations()[:13:13],
			sqlitedb.Migration{SQL: openRoutePurposesSQL}, sqlitedb.Migration{SQL: jobCoderSQL},
			sqlitedb.Migration{SQL: roleToolsSQL}, sqlitedb.Migration{SQL: stockDevices}, sqlitedb.Migration{SQL: stockTrust})
		db, err := sqlitedb.Open(ctx, path, before[:version])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO console_devices(id,client_key,created_at,last_seen_at) VALUES ('stock','known','t1','t2');
INSERT INTO console_sessions(token_hash,created_at,expires_at,device_id) VALUES ('ordinary','t1','t3','stock');`); err != nil {
			t.Fatal(err)
		}
		want := ""
		if version == 18 {
			if _, err := db.Exec(`UPDATE console_devices SET trust_key='key', trusted_at='t1', trust_expires_at='t4'`); err != nil {
				t.Fatal(err)
			}
			want = "keyt1t4"
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		db, err = sqlitedb.Open(ctx, path, migrations())
		if err != nil {
			t.Fatalf("upgrade stock %d: %v", version, err)
		}
		if _, err := db.Exec(`INSERT INTO job_wecom_targets VALUES ('job','target','revision');
INSERT INTO console_devices VALUES ('grant',X'01','scope','t1','t2');
INSERT INTO console_sessions(token_hash,created_at,expires_at,device_id) VALUES ('signed','t1','t2','grant');
DELETE FROM console_devices WHERE id='grant';`); err != nil {
			t.Fatal(err)
		}
		var got string
		if err := db.QueryRow(`SELECT c.trust_key || c.trusted_at || c.trust_expires_at FROM console_clients c JOIN console_sessions s ON c.id=s.client_id
WHERE c.client_key='known' AND s.token_hash='ordinary' AND s.expires_at='t3' AND s.device_id IS NULL AND (SELECT count(*) FROM console_sessions)=1`).Scan(&got); err != nil || got != want {
			t.Fatalf("stock %d session/trust: %q, %v", version, got, err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
