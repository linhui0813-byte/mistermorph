package agentdb

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/quailyquaily/mistermorph/internal/sqlitedb"
)

func TestForkUpgradePreservesRoutesAndWeComTargets(t *testing.T) {
	ctx := context.Background()
	all := migrations()
	if all[13].SQL != wecomJobTargetsSQL || all[14].SQL != openRoutePurposesSQL {
		t.Fatal("released step changed")
	}
	for _, kind := range []string{"release-182", "fork-wecom-14", "upstream-routes-14", "fork-15", "upstream-15", "fork-16", "upstream-16"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "synthetic.sqlite")
			before := append([]sqlitedb.Migration(nil), all[:13]...)
			hasTargets := strings.HasPrefix(kind, "fork-")
			hasRoutes := kind != "release-182" && kind != "fork-wecom-14"
			hasCoder := kind == "upstream-15" || strings.HasSuffix(kind, "-16")
			if hasTargets {
				before = append(before, sqlitedb.Migration{SQL: wecomJobTargetsSQL})
			}
			if hasRoutes {
				before = append(before, sqlitedb.Migration{SQL: openRoutePurposesSQL})
			}
			if hasCoder {
				before = append(before, sqlitedb.Migration{SQL: jobCoderSQL})
			}
			if kind == "upstream-16" {
				before = append(before, sqlitedb.Migration{SQL: roleToolsSQL})
			}
			db, err := sqlitedb.Open(ctx, path, before)
			if err != nil {
				t.Fatal(err)
			}
			exec := func(s string) {
				t.Helper()
				if _, e := db.Exec(s); e != nil {
					t.Fatal(e)
				}
			}
			exec(`INSERT INTO llm_routes(purpose,profile,updated_at) VALUES('main_loop','keep','t1')`)
			exec(`INSERT INTO llm_route_candidates(purpose,position,profile,weight) VALUES('main_loop',0,'fallback',7)`)
			exec(`INSERT INTO jobs(id, position, content, cron, created_at, updated_at) VALUES ('sample', 0, 'saved', '0 6 * * *', 't1', 't1')`)
			exec(`INSERT INTO role_sets(id,position,created_at,updated_at) VALUES ('set',0,'t','t')`)
			exec(`INSERT INTO roles(set_id,id,position,name) VALUES ('set','role',0,'demo')`)
			wantTools := "[]"
			if kind == "upstream-16" {
				wantTools = `["read_file"]`
				exec(`UPDATE roles SET tools='["read_file"]' WHERE id='role'`)
			}
			wantCoder := ""
			if hasCoder {
				exec(`UPDATE jobs SET coder='codex' WHERE id='sample'`)
				wantCoder = "codex"
			}
			const target = `INSERT INTO job_wecom_targets VALUES ('sample','target','rev')`
			const speech = `INSERT INTO llm_routes(purpose,profile,updated_at) VALUES('speech','audio','t2')`
			if hasTargets {
				exec(target)
			}
			if hasRoutes {
				exec(speech)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			// Snapshot only after closing the last SQLite connection (WAL checkpoint).
			snapshot, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			for attempt := 0; attempt < 2; attempt++ {
				db, err = sqlitedb.Open(ctx, path, all)
				if err != nil {
					t.Fatal(err)
				}
				var tools string
				if err := db.QueryRow(`SELECT tools FROM roles WHERE id='role'`).Scan(&tools); err != nil || tools != wantTools {
					t.Fatalf("tools = %q, want %q: %v", tools, wantTools, err)
				}
				var coder string
				if err := db.QueryRow(`SELECT coder FROM jobs WHERE id='sample' AND content='saved' AND cron='0 6 * * *'`).Scan(&coder); err != nil || coder != wantCoder {
					t.Fatalf("coder = %q, want %q: %v", coder, wantCoder, err)
				}
				if attempt == 0 {
					if !hasTargets {
						exec(target)
					}
					if !hasRoutes {
						exec(speech)
					}
				}
				for _, q := range []string{`SELECT COUNT(*) FROM job_wecom_targets WHERE job_id='sample' AND target='target' AND revision='rev'`, `SELECT COUNT(*) FROM llm_routes WHERE purpose='speech' AND profile='audio'`, `SELECT COUNT(*) FROM llm_routes a JOIN llm_route_candidates b ON a.purpose=b.purpose WHERE a.profile='keep' AND b.profile='fallback' AND b.weight=7`, `SELECT NOT EXISTS (SELECT 1 FROM pragma_foreign_key_check)`} {
					var ok int
					if e := db.QueryRow(q).Scan(&ok); e != nil || ok != 1 {
						t.Fatalf("%s: %d %v", q, ok, e)
					}
				}
				if err := db.Close(); err != nil {
					t.Fatal(err)
				}
			}
			// Downgrade requires restoring the snapshot, never just changing user_version.
			if old, err := sqlitedb.Open(ctx, path, before); err == nil {
				old.Close()
				t.Fatal("old build unexpectedly accepted new schema")
			} else if !strings.Contains(err.Error(), "newer than this build") {
				t.Fatal(err)
			}
			restored := filepath.Join(t.TempDir(), "restored.sqlite")
			if err := os.WriteFile(restored, snapshot, 0600); err != nil {
				t.Fatal(err)
			}
			prior, err := sqlitedb.Open(ctx, restored, before)
			if err != nil {
				t.Fatal(err)
			}
			defer prior.Close()
			var got string
			if err := prior.QueryRow(`PRAGMA integrity_check`).Scan(&got); err != nil || got != "ok" {
				t.Fatalf("restore integrity: %q %v", got, err)
			}
			if err := prior.QueryRow(`SELECT content FROM jobs WHERE id='sample'`).Scan(&got); err != nil || got != "saved" {
				t.Fatalf("restore job: %q %v", got, err)
			}
			if hasTargets {
				if err := prior.QueryRow(`SELECT revision FROM job_wecom_targets WHERE job_id='sample'`).Scan(&got); err != nil || got != "rev" {
					t.Fatalf("restore target: %q %v", got, err)
				}
			}
			if hasCoder {
				if err := prior.QueryRow(`SELECT coder FROM jobs WHERE id='sample'`).Scan(&got); err != nil || got != wantCoder {
					t.Fatalf("restore coder: %q %v", got, err)
				}
			}
		})
	}
}

func TestForkJobMigrationRollsBackOnFailure(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "synthetic.sqlite")
	all := migrations()
	before := all[:15]
	old, err := sqlitedb.Open(ctx, path, before)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`INSERT INTO job_wecom_targets VALUES ('keep','recipient','original')`); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	fault := append(append([]sqlitedb.Migration(nil), all[:16]...), sqlitedb.Migration{Name: "simulated failure", SQL: `DROP TABLE job_wecom_targets; SELECT * FROM nonexistent_test_table;`})
	if db, err := sqlitedb.Open(ctx, path, fault); err == nil {
		db.Close()
		t.Fatal("expected migration error")
	} else if !strings.Contains(err.Error(), "simulated failure") {
		t.Fatal(err)
	}
	db, err := sqlitedb.Open(ctx, path, before)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var valid bool
	if err := db.QueryRow(`SELECT NOT EXISTS(SELECT 1 FROM pragma_table_info('jobs') WHERE name='coder') AND EXISTS(SELECT 1 FROM job_wecom_targets WHERE job_id='keep' AND revision='original')`).Scan(&valid); err != nil || !valid {
		t.Fatalf("partial migration after rollback: %v", err)
	}
}
