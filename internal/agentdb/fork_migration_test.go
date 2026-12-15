package agentdb

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/quailyquaily/mistermorph/internal/sqlitedb"
)

func TestForkUpgradePreservesRoutesAndWeComTargets(t *testing.T) {
	ctx := context.Background()
	all := migrations()
	if all[13].SQL != wecomJobTargetsSQL || all[14].SQL != openRoutePurposesSQL {
		t.Fatal("released step changed")
	}
	for _, kind := range []string{"release-182", "fork-wecom-14", "upstream-routes-14"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "synthetic.sqlite")
			before := append([]sqlitedb.Migration(nil), all[:13]...)
			if kind == "fork-wecom-14" {
				before = append(before, sqlitedb.Migration{SQL: wecomJobTargetsSQL})
			}
			if kind == "upstream-routes-14" {
				before = append(before, sqlitedb.Migration{SQL: openRoutePurposesSQL})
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
			const target = `INSERT INTO job_wecom_targets VALUES ('sample','target','rev')`
			const speech = `INSERT INTO llm_routes(purpose,profile,updated_at) VALUES('speech','audio','t2')`
			if kind == "fork-wecom-14" {
				exec(target)
			}
			if kind == "upstream-routes-14" {
				exec(speech)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			for attempt := 0; attempt < 2; attempt++ {
				db, err = sqlitedb.Open(ctx, path, all)
				if err != nil {
					t.Fatal(err)
				}
				if attempt == 0 {
					if kind != "fork-wecom-14" {
						exec(target)
					}
					if kind != "upstream-routes-14" {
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
		})
	}
}
