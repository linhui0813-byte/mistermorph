package wecom

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	_ "modernc.org/sqlite"
)

const (
	factoryMaxRows    = 100000
	factoryMaxDetails = 64 << 10
)

type factoryCheckpoint struct {
	Row        int64
	ID, Digest string
}

var (
	factoryRepo    = strings.TrimPrefix(MorphFork, "https://github.com/")
	errFactoryFeed = errors.New("private Factory queue unavailable")
	factoryID      = regexp.MustCompile(`^[0-9a-f]{64}$`)
	factoryItem    = regexp.MustCompile(`^FT[0-9]{1,10}$`)
	factorySlug    = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{0,180}$`)
	factoryRun     = regexp.MustCompile(`^(started|restarted|finished|failed|interrupted|stopped|cancelled|canceled|activity resumed|no longer running|waiting for input|blocked|failure reported|handed off|lock went stale; result unknown)( \(FT[0-9]{1,8}(, FT[0-9]{1,8}){0,5}\))?$`)
	factoryChange  = regexp.MustCompile(`^(edited|renamed|removed|added to (Backlog|New|Review|Ready|Done|Stop)|(Backlog|New|Review|Ready|Done|Stop) to (Backlog|New|Review|Ready|Done|Stop))(, (tests failed|review passed|review requested fixes|question raised|plan updated|failure reported|blocked or awaiting input))?$`)
)

// Titles are optional. Only whole, known labels may appear in the chat.
func factoryTitle(title string) string {
	switch title {
	case "WeCom", "WeCom alerts", "WeCom pairing", "Two-way WeCom", "Factory alerts", "WeCom Factory alerts",
		"Console", "Console settings", "Private chat", "Notifications", "Guard", "Tests", "Documentation":
		return " (" + title + ")"
	default:
		return ""
	}
}

// Only render validated changes. Never interpolate a slug, summary, arbitrary
// title or unknown field, even if it looks like a useful instruction.
func factoryMessage(raw string) (string, error) {
	if len(raw) > factoryMaxDetails || !utf8.ValidString(raw) || checkValue(json.NewDecoder(strings.NewReader(raw)), 0) != nil {
		return "", errFactoryFeed
	}
	var batch map[string]map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &batch) != nil || len(batch) == 0 {
		return "", errFactoryFeed
	}
	var keys, parts []string
	for key := range batch {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	hasAction := false
	for _, key := range keys {
		var title, action string
		var changes []string
		for field, value := range batch[key] {
			var dst any
			switch field {
			case "title":
				dst = &title
			case "action":
				dst = &action
			case "changes":
				dst = &changes
			default:
				return "", errFactoryFeed
			}
			if string(value) == "null" || json.Unmarshal(value, dst) != nil {
				return "", errFactoryFeed
			}
		}
		if len(changes) == 0 {
			return "", errFactoryFeed
		}
		name, grammar := key, factoryChange
		switch {
		case key == "Build" || key == "Review" || key == "Ship":
			grammar = factoryRun
		case factoryItem.MatchString(key):
			name += factoryTitle(title)
		case factorySlug.MatchString(key):
			name = "Unnumbered item" + factoryTitle(title)
		default:
			return "", errFactoryFeed
		}
		for _, change := range changes {
			if !grammar.MatchString(change) {
				return "", errFactoryFeed
			}
			// Do not describe a failure or request for input as needing no action
			// when the collector omitted its optional cue.
			if action == "" {
				switch {
				case strings.Contains(change, "failed"), strings.Contains(change, "failure reported"):
					action = "Check the failure."
				case strings.Contains(change, "blocked"), strings.Contains(change, "waiting for input"), strings.Contains(change, "question raised"), strings.Contains(change, "review requested fixes"):
					action = "Your input is needed."
				case strings.HasPrefix(change, "interrupted"), strings.HasPrefix(change, "lock went stale"):
					action = "Check the run."
				}
			}
		}
		part := name + ": " + strings.Join(changes, "; ") + "."
		switch action {
		case "":
		case "Check before shipping.", "Your input is needed.", "Check why it was parked.", "Check the failure.", "Check the run.":
			part += " " + action
			hasAction = true
		default:
			return "", errFactoryFeed
		}
		parts = append(parts, part)
	}
	if !hasAction {
		parts = append(parts, "No action needed.")
	}
	return "MisterMorph Factory: " + strings.Join(parts, " "), nil
}

func factoryFile(root string) (string, os.FileInfo, error) {
	if !filepath.IsAbs(root) || root != filepath.Clean(root) {
		return "", nil, errFactoryFeed
	}
	dir := filepath.Join(root, "factory-alerts")
	path := filepath.Join(dir, "monitor.sqlite")
	base, err := os.Lstat(root)
	if err != nil || !base.IsDir() {
		return "", nil, errFactoryFeed
	}
	parent, err := os.Lstat(dir)
	if err != nil || !parent.IsDir() || parent.Mode().Perm()&0077 != 0 {
		return "", nil, errFactoryFeed
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0022 != 0 || info.Size() > 64<<20 {
		return "", nil, errFactoryFeed
	}
	// A read-only WAL connection can still create or update shared memory.
	// Require a rollback-mode database between writes, with no sidecars.
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if _, err := os.Lstat(path + suffix); !os.IsNotExist(err) {
			return "", nil, errFactoryFeed
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return "", nil, errFactoryFeed
	}
	defer f.Close()
	var header [20]byte
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return "", nil, errFactoryFeed
	}
	if _, err := io.ReadFull(f, header[:]); err != nil || string(header[:16]) != "SQLite format 3\x00" || header[18] != 1 || header[19] != 1 {
		return "", nil, errFactoryFeed
	}
	return path, info, nil
}

// Reject views, virtual tables, shadowed rowids and missing identity constraints.
func factorySource(ctx context.Context, tx *sql.Tx) bool {
	var valid bool
	return tx.QueryRowContext(ctx, `
		SELECT (SELECT count(*) FROM pragma_table_list WHERE schema='main' AND type='table' AND wr=0 AND
			((name='source' AND ncol=3) OR (name='pending' AND ncol=4))) = 2
		AND (SELECT count(*) FROM pragma_table_xinfo('source') WHERE hidden=0 AND
			((name='repo' AND type='TEXT' AND pk=1) OR (name='branch' AND type='TEXT' AND pk=0 AND "notnull"=1)
			 OR (name='schema_version' AND type='INTEGER' AND pk=0 AND "notnull"=1))) = 3
		AND (SELECT count(*) FROM pragma_table_xinfo('pending') WHERE hidden=0 AND
			((name='id' AND type='TEXT' AND pk=1) OR (name='observed' AND type='INTEGER' AND pk=0)
			 OR (name IN ('summary','details') AND type='TEXT' AND pk=0))) = 4`).Scan(&valid) == nil && valid &&
		tx.QueryRowContext(ctx, `SELECT count(*)=1 AND min(repo COLLATE binary = ? AND branch COLLATE binary = 'factory_board'
			AND schema_version = 1 AND typeof(schema_version)='integer') FROM source`, factoryRepo).Scan(&valid) == nil && valid
}

// A nil cursor establishes the opt-in boundary without reading old messages.
// Hash the ordered, fixed-length IDs through the checkpoint so a rewritten
// prefix cannot replay an old identity under a new row number.
func factoryRead(ctx context.Context, root string, after *factoryCheckpoint) (factoryCheckpoint, string, error) {
	var zero factoryCheckpoint
	path, info, err := factoryFile(root)
	if err != nil {
		return zero, "", errFactoryFeed
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(path), RawQuery: "mode=ro&_pragma=query_only(1)&_pragma=trusted_schema(0)&_pragma=busy_timeout(250)&_pragma=temp_store(2)"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return zero, "", errFactoryFeed
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return zero, "", errFactoryFeed
	}
	defer tx.Rollback()
	if !factorySource(ctx, tx) {
		return zero, "", errFactoryFeed
	}
	limit := int64(factoryMaxRows + 1)
	if after != nil {
		if after.Row < 0 || after.Row > factoryMaxRows {
			return zero, "", errFactoryFeed
		}
		limit = after.Row + 1
	}
	rows, err := tx.QueryContext(ctx, `SELECT rowid, CASE WHEN typeof(id)='text' AND length(CAST(id AS BLOB))=64 THEN id END
		FROM pending NOT INDEXED ORDER BY rowid LIMIT ?`, limit)
	if err != nil {
		return zero, "", errFactoryFeed
	}
	defer rows.Close()
	var next factoryCheckpoint
	h := sha256.New()
	checkpoint := func() factoryCheckpoint {
		return factoryCheckpoint{Row: next.Row, ID: next.ID, Digest: hex.EncodeToString(h.Sum(nil))}
	}
	for rows.Next() {
		if after != nil && next.Row == after.Row && checkpoint() != *after {
			return zero, "", errFactoryFeed
		}
		var row int64
		if rows.Scan(&row, &next.ID) != nil || row != next.Row+1 || row > factoryMaxRows || !factoryID.MatchString(next.ID) {
			return zero, "", errFactoryFeed
		}
		next.Row = row
		io.WriteString(h, next.ID)
	}
	if rows.Err() != nil || rows.Close() != nil {
		return zero, "", errFactoryFeed
	}
	next = checkpoint()
	current, err := os.Lstat(path)
	if err != nil || !os.SameFile(info, current) {
		return zero, "", errFactoryFeed
	}
	if after == nil || next == *after {
		return next, "", nil
	}
	if next.Row != after.Row+1 {
		return zero, "", errFactoryFeed
	}
	var raw string
	if tx.QueryRowContext(ctx, `SELECT details FROM pending WHERE rowid=? AND typeof(details)='text'
		AND length(CAST(details AS BLOB)) BETWEEN 1 AND ?`, next.Row, factoryMaxDetails).Scan(&raw) != nil {
		return zero, "", errFactoryFeed
	}
	msg, err := factoryMessage(raw)
	if err != nil {
		return zero, "", errFactoryFeed
	}
	return next, msg, nil
}
