package llmstats

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// These additions keep older builds able to open the database. Rows they write still have
// the default marker, which tells us that their invocation count is unknown.
const grokRunRecordedColumnSQL = `ALTER TABLE llm_requests ADD COLUMN grok_run_recorded INTEGER NOT NULL DEFAULT 0`

const grokRunsSchemaSQL = `
CREATE TABLE IF NOT EXISTS grok_runs (
	id     INTEGER PRIMARY KEY,
	ts     INTEGER NOT NULL,
	tokens INTEGER
);
CREATE INDEX IF NOT EXISTS grok_runs_by_ts ON grok_runs (ts);
`

// GrokActivity summarizes the selected agent's retained Grok history.
type GrokActivity struct {
	RecordedRuns   int64  `json:"recorded_runs"`
	LegacyUsage    bool   `json:"legacy_usage,omitempty"`
	ReportedTokens *int64 `json:"reported_tokens,omitempty"`
	PartialTokens  bool   `json:"partial_tokens,omitempty"`
}

// ReadGrokActivity counts protocol results, with optional token totals, and detects
// older model rows whose number of invocations is unknown.
func (s *UsageStore) ReadGrokActivity(ctx context.Context, host string) (GrokActivity, error) {
	var activity GrokActivity
	var tokens sql.NullInt64
	var runsWithTokens int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(tokens), SUM(tokens),
		EXISTS (SELECT 1 FROM llm_requests WHERE api_host = ? AND operation = ? AND grok_run_recorded = 0)
		FROM grok_runs`, host, OperationCoder).Scan(&activity.RecordedRuns, &runsWithTokens, &tokens, &activity.LegacyUsage)
	if err != nil {
		return GrokActivity{}, fmt.Errorf("read Grok activity: %w", err)
	}
	if tokens.Valid {
		activity.ReportedTokens = &tokens.Int64
		activity.PartialTokens = runsWithTokens < activity.RecordedRuns || activity.LegacyUsage
	}
	return activity, nil
}

// RecordGrokRun keeps one prompt's activity even when there are no tokens. The count and
// the per-model pricing rows are written together so a partial write cannot change the count.
func (s *UsageSink) RecordGrokRun(ctx context.Context, ts time.Time, tokens *int64, rows []RequestRecord) {
	if s == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx = context.WithoutCancel(ctx)
	store, err := s.open(ctx)
	if err == nil {
		err = store.appendGrokRun(ctx, ts, tokens, rows)
	}
	if err != nil && s.logger != nil {
		s.logger.Warn("grok_run_record_error", "error", err)
	}
}

func (s *UsageStore) appendGrokRun(ctx context.Context, ts time.Time, tokens *int64, rows []RequestRecord) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `INSERT INTO grok_runs (ts, tokens) VALUES (?, ?)`, ts.UnixMilli(), tokens); err != nil {
		return err
	}
	for _, row := range rows {
		if err := s.appendRequest(ctx, tx, row, true); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.applyRetention(ctx)
	return nil
}
