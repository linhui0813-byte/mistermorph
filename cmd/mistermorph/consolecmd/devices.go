package consolecmd

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/quailyquaily/mistermorph/internal/agentdb"
	"golang.org/x/crypto/bcrypt"
)

// A device is a client that is logged in to the Console: a browser, the desktop app, a phone. Its
// sessions belong to it, and ending the device ends them. A client that keeps an id for itself
// (sessionDevice.ClientID) is the same device at its next login; one that names none is a new
// device at every login. A device with no session left is forgotten.

const (
	deviceNameMaxLen      = 80
	deviceUserAgentMaxLen = 300
	deviceClientIDMinLen  = 16
	deviceClientIDMaxLen  = 128
	// consolePasswordMarkKey is the meta key of the password the sessions were made under.
	consolePasswordMarkKey = "console_password_mark"
)

// devicePlatforms are the platforms a client may name itself as.
var devicePlatforms = map[string]bool{"web": true, "desktop": true, "android": true, "ios": true}

// sessionDevice is what a login says of the client it comes from.
type sessionDevice struct {
	ClientID  string
	Name      string
	Platform  string
	UserAgent string
	IP        string
}

// deviceRecord is a device with a session, as the Console lists it.
type deviceRecord struct {
	ID         string
	Name       string
	Platform   string
	UserAgent  string
	LastIP     string
	CreatedAt  time.Time
	LastSeenAt time.Time
	// ExpiresAt is when its last session runs out; zero for a trusted device that is logged out.
	ExpiresAt time.Time
	// TrustExpiresAt is when its trust ends; zero for a device that is not trusted.
	TrustExpiresAt time.Time
	// Scoped grants predate client IDs. They have their own proof and no trust deadline.
	Scoped     bool
	Identified bool
}

var errDevicesUnavailable = errors.New("devices are kept only with a state folder")

func cleanDeviceText(value string, limit int) string {
	value = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.TrimSpace(value))
	if runes := []rune(value); len(runes) > limit {
		value = string(runes[:limit])
	}
	return strings.TrimSpace(value)
}

func (d sessionDevice) normalized() sessionDevice {
	d.ClientID = strings.TrimSpace(d.ClientID)
	if len(d.ClientID) < deviceClientIDMinLen || len(d.ClientID) > deviceClientIDMaxLen {
		d.ClientID = ""
	}
	d.Name = cleanDeviceText(d.Name, deviceNameMaxLen)
	d.Platform = strings.ToLower(strings.TrimSpace(d.Platform))
	if !devicePlatforms[d.Platform] {
		d.Platform = ""
	}
	d.UserAgent = cleanDeviceText(d.UserAgent, deviceUserAgentMaxLen)
	d.IP = cleanDeviceText(d.IP, 64)
	return d
}

func (d sessionDevice) clientKey() string {
	if d.ClientID == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("console-device\x00" + d.ClientID))
	return hex.EncodeToString(sum[:])
}

func newDeviceID() (string, error) {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// deviceForLoginTx returns the id of the login's device: the one its client was before, brought up
// to date, or a new one.
func deviceForLoginTx(ctx context.Context, tx *sql.Tx, dev sessionDevice, now time.Time) (string, error) {
	stamp := agentdb.FormatTime(now)
	if key := dev.clientKey(); key != "" {
		var id string
		err := tx.QueryRowContext(ctx, `SELECT id FROM console_clients WHERE client_key = ?`, key).Scan(&id)
		if err == nil {
			_, err = tx.ExecContext(ctx, `UPDATE console_clients SET name = ?, platform = ?, user_agent = ?, last_ip = ?, last_seen_at = ? WHERE id = ?`,
				dev.Name, dev.Platform, dev.UserAgent, dev.IP, stamp, id)
			return id, err
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
	}
	id, err := newDeviceID()
	if err != nil {
		return "", err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO console_clients (id, client_key, name, platform, user_agent, last_ip, created_at, last_seen_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		id, dev.clientKey(), dev.Name, dev.Platform, dev.UserAgent, dev.IP, stamp, stamp)
	return id, err
}

// forgetIdleDevices deletes the devices no session belongs to, but for those that are trusted: they
// log in again without one.
func forgetIdleDevices(ctx context.Context, q interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, now time.Time) error {
	_, err := q.ExecContext(ctx, `DELETE FROM console_clients WHERE id NOT IN (SELECT client_id FROM console_sessions) AND (trust_key = '' OR trust_expires_at <= ?)`,
		agentdb.FormatTime(now))
	return err
}

// Devices lists the devices with a live session and those that are trusted, the one last seen first.
func (s *sessionStore) Devices() ([]deviceRecord, error) {
	if s == nil || s.db == nil {
		return nil, errDevicesUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx := context.Background()
	now := agentdb.FormatTime(s.nowUTC())
	rows, err := s.db.QueryContext(ctx, `
		SELECT d.id AS id, d.name, d.platform, d.user_agent, d.last_ip, d.created_at AS created_at, d.last_seen_at AS last_seen_at,
			COALESCE(MAX(CASE WHEN s.expires_at > ? THEN s.expires_at END), ''),
			CASE WHEN d.trust_key <> '' AND d.trust_expires_at > ? THEN d.trust_expires_at ELSE '' END,
			0, d.client_key <> ''
		FROM console_clients d LEFT JOIN console_sessions s ON s.client_id = d.id
		GROUP BY d.id
		HAVING MAX(CASE WHEN s.expires_at > ? THEN 1 ELSE 0 END) = 1 OR (d.trust_key <> '' AND d.trust_expires_at > ?)
		UNION ALL
		SELECT d.id, '', 'android', '', '', d.created_at, d.last_used,
			COALESCE(MAX(CASE WHEN s.expires_at > ? THEN s.expires_at END), ''), '', 1, 0
		FROM console_devices d LEFT JOIN console_sessions s ON s.device_id = d.id
		GROUP BY d.id
		ORDER BY last_seen_at DESC, created_at DESC, id`, now, now, now, now, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []deviceRecord
	for rows.Next() {
		var rec deviceRecord
		var created, seen, expires, trustExpires string
		if err := rows.Scan(&rec.ID, &rec.Name, &rec.Platform, &rec.UserAgent, &rec.LastIP, &created, &seen, &expires, &trustExpires, &rec.Scoped, &rec.Identified); err != nil {
			return nil, err
		}
		rec.CreatedAt, _ = agentdb.ParseTime(created)
		rec.LastSeenAt, _ = agentdb.ParseTime(seen)
		if expires != "" {
			rec.ExpiresAt, _ = agentdb.ParseTime(expires)
		}
		if trustExpires != "" {
			rec.TrustExpiresAt, _ = agentdb.ParseTime(trustExpires)
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// DeviceOf returns the id of the device a live session belongs to, or "".
func (s *sessionStore) DeviceOf(token string) string {
	if s == nil || s.db == nil || strings.TrimSpace(token) == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var id string
	if err := s.db.QueryRowContext(context.Background(), `SELECT COALESCE(device_id, client_id) FROM console_sessions WHERE token_hash = ? AND expires_at > ?`,
		tokenHash(token), agentdb.FormatTime(s.nowUTC())).Scan(&id); err != nil {
		return ""
	}
	return id
}

// RevokeDevice ends a device's sessions and forgets it. It reports whether there was such a device.
func (s *sessionStore) RevokeDevice(id string) (bool, error) {
	if s == nil || s.db == nil {
		return false, errDevicesUnavailable
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return false, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx := context.Background()
	if deviceValue(id) {
		// The schema-18 trigger also revokes this grant's access token.
		res, err := s.db.ExecContext(ctx, `DELETE FROM console_devices WHERE id = ?`, id)
		if err != nil {
			return false, err
		}
		found, err := res.RowsAffected()
		return found > 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM console_sessions WHERE client_id = ?`, id); err != nil {
		return false, err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM console_clients WHERE id = ?`, id)
	if err != nil {
		return false, err
	}
	found, _ := res.RowsAffected()
	return found > 0, tx.Commit()
}

// RevokeAllExcept ends every session but those of the device keepID (all of them when it is "")
// and forgets the devices left without one. It returns how many devices it ended.
func (s *sessionStore) RevokeAllExcept(keepID string) (int, error) {
	if s == nil {
		return 0, errDevicesUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		ended := len(s.sessions)
		s.sessions = map[string]tokenSession{}
		return ended, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	ended, err := revokeAllExceptTx(tx, strings.TrimSpace(keepID))
	if err != nil {
		return 0, err
	}
	return ended, tx.Commit()
}

func revokeAllExceptTx(tx *sql.Tx, keepID string) (int, error) {
	if _, err := tx.Exec(`DELETE FROM console_sessions WHERE ? = '' OR COALESCE(device_id, client_id) <> ?`, keepID, keepID); err != nil {
		return 0, err
	}
	var ended int64
	for _, stmt := range []string{`DELETE FROM console_clients WHERE id <> ?`, `DELETE FROM console_devices WHERE id <> ?`} {
		res, err := tx.Exec(stmt, keepID)
		if err != nil {
			return 0, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return 0, err
		}
		ended += n
	}
	return int(ended), nil
}

// consolePasswordMark names a password without holding it: sessions made under one password do not
// outlive a change to another. "" is a console without a password.
func consolePasswordMark(plain, hash string) string {
	plain, hash = strings.TrimSpace(plain), strings.TrimSpace(hash)
	kind, value := "hash", hash
	if hash == "" {
		kind, value = "plain", plain
	}
	if value == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("console-password\x00" + kind + "\x00" + value))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// The stock mark is also used to recognize an existing installation, but
// storing it directly would give a fast verifier for a plaintext password.
func savePasswordMark(tx *sql.Tx, mark string) error {
	if mark != "" {
		salted, err := bcrypt.GenerateFromPassword([]byte(mark), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		mark = string(salted)
	}
	_, err := tx.Exec(`INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, consolePasswordMarkKey, mark)
	return err
}

// SyncPasswordMark preserves existing sessions on the first start and when
// upgrading a matching stock mark. A changed password revokes both kinds of
// device in the same transaction as recording the new mark.
func (s *sessionStore) SyncPasswordMark(mark string) (int, error) {
	if s == nil || s.db == nil {
		return 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var saved string
	err = tx.QueryRow(`SELECT value FROM meta WHERE key = ?`, consolePasswordMarkKey).Scan(&saved)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	ended := 0
	if err == nil {
		if saved == "" && mark == "" || bcrypt.CompareHashAndPassword([]byte(saved), []byte(mark)) == nil {
			return 0, nil
		}
		if saved != mark {
			if ended, err = revokeAllExceptTx(tx, ""); err != nil {
				return 0, err
			}
		}
	}
	if err := savePasswordMark(tx, mark); err != nil {
		return 0, err
	}
	return ended, tx.Commit()
}

// userAgentParts names the browser and the system of a User-Agent, each "" when not recognised.
// They are proper names, shown as they are.
func userAgentParts(ua string) (browser, system string) {
	has := func(part string) bool { return strings.Contains(ua, part) }
	switch {
	case has("Android"):
		system = "Android"
	case has("iPhone"), has("iPad"), has("iPod"):
		system = "iOS"
	case has("Windows"):
		system = "Windows"
	case has("Mac OS X"), has("Macintosh"):
		system = "macOS"
	case has("CrOS"):
		system = "ChromeOS"
	case has("Linux"), has("X11"):
		system = "Linux"
	}
	switch {
	case has("Edg/"), has("EdgA/"), has("EdgiOS/"):
		browser = "Edge"
	case has("OPR/"), has("Opera"):
		browser = "Opera"
	case has("Firefox/"), has("FxiOS/"):
		browser = "Firefox"
	case has("Chrome/"), has("CriOS/"), has("Chromium/"):
		browser = "Chrome"
	case has("Safari/"):
		browser = "Safari"
	}
	return browser, system
}

// loginDeviceSaid is what a client says of itself at a login.
type loginDeviceSaid struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
}

func loginDevice(r *http.Request, said loginDeviceSaid) sessionDevice {
	return sessionDevice{
		ClientID:  said.ID,
		Name:      said.Name,
		Platform:  said.Platform,
		UserAgent: r.Header.Get("User-Agent"),
		IP:        clientIP(r.RemoteAddr),
	}.normalized()
}

func deviceJSON(rec deviceRecord, currentID string) map[string]any {
	browser, system := userAgentParts(rec.UserAgent)
	stamp := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.UTC().Format(time.RFC3339)
	}
	return map[string]any{
		"id":           rec.ID,
		"name":         rec.Name,
		"platform":     rec.Platform,
		"browser":      browser,
		"system":       system,
		"last_ip":      rec.LastIP,
		"created_at":   stamp(rec.CreatedAt),
		"last_seen_at": stamp(rec.LastSeenAt),
		"last_used":    stamp(rec.LastSeenAt),
		"expires_at":   stamp(rec.ExpiresAt),
		"current":      rec.ID != "" && rec.ID == currentID,
		// logged_in is false for a trusted device whose sessions have ended.
		"logged_in":        !rec.ExpiresAt.IsZero(),
		"trusted":          rec.Scoped || !rec.TrustExpiresAt.IsZero(),
		"trust_expires_at": stamp(rec.TrustExpiresAt),
	}
}

// handleAuthDevices lists the devices that are logged in. A console without a password has none to
// manage: anyone who reaches it is in.
func (s *server) handleAuthDevices(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if s.authState().disabled() {
		writeJSON(w, http.StatusOK, map[string]any{"managed": false, "items": []any{}})
		return
	}
	records, err := s.sessions.Devices()
	if errors.Is(err, errDevicesUnavailable) {
		writeJSON(w, http.StatusOK, map[string]any{"managed": false, "items": []any{}})
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list devices")
		return
	}
	token, _ := bearerToken(r)
	current := s.sessions.DeviceOf(token)
	// A scoped or legacy (no client ID) caller knows only the original grant
	// list. Identified clients manage both kinds from the same endpoint.
	for _, rec := range records {
		if rec.ID == current && !rec.Identified && s.devices.available() {
			s.deviceList(w, r)
			return
		}
	}
	items := make([]map[string]any, 0, len(records))
	for _, rec := range records {
		items = append(items, deviceJSON(rec, current))
	}
	writeJSON(w, http.StatusOK, map[string]any{"managed": true, "items": items})
}

// handleAuthDevicesRevoke ends one device's sessions ({"id": ...}), or those of every device but
// the caller's ({"others": true}).
func (s *server) handleAuthDevicesRevoke(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if s.authState().disabled() {
		writeError(w, http.StatusConflict, "a console without a password has no devices to log out")
		return
	}
	var req struct {
		ID     string `json:"id"`
		Others bool   `json:"others"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if !s.requestAuthCurrent(r) {
		writeError(w, http.StatusUnauthorized, "console login changed; retry")
		return
	}
	req.ID = strings.TrimSpace(req.ID)
	if (req.ID == "") == !req.Others {
		writeError(w, http.StatusBadRequest, "give id or others, one of them")
		return
	}
	token, _ := bearerToken(r)
	current := s.sessions.DeviceOf(token)
	if req.Others {
		if current == "" {
			writeError(w, http.StatusConflict, "the caller's own device is not known")
			return
		}
		ended, err := s.sessions.RevokeAllExcept(current)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to log out the other devices")
			return
		}
		s.logger().Info("console_devices_revoked", "scope", "others", "count", ended)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "revoked": ended})
		return
	}
	if deviceValue(req.ID) {
		// Scoped revocation is idempotent, including retries after a lost reply.
		s.deviceRevoke(w, req.ID)
		return
	}
	found, err := s.sessions.RevokeDevice(req.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to log out the device")
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "no such device")
		return
	}
	s.logger().Info("console_devices_revoked", "scope", "one", "device", req.ID, "current", req.ID == current)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "revoked": 1})
}
