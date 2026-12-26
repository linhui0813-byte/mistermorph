package consolecmd

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/quailyquaily/mistermorph/internal/agentdb"
	"golang.org/x/crypto/bcrypt"
)

// An enrollment is a public key, not another bearer token. Only a password
// login may add one. The phone pins this installation's public key at login;
// it verifies a fresh, signed challenge before using its Keystore key. Scope
// is the exact client API root, not the host seen behind a tunnel or proxy.
const deviceDomain = "MorphHui/v1/console/"

var b64device = base64.RawURLEncoding.Strict()

type deviceAuthority struct {
	mu      sync.Mutex
	once    sync.Once
	fenced  bool // deny issuance until revocation and policy installation both succeed
	key     *ecdsa.PrivateKey
	pending map[string]deviceFlight
}

func (a *deviceAuthority) available() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.key != nil
}

// Called with the authority locked. Both protocols share the same password policy.
func (a *deviceAuthority) fence() {
	a.fenced = true
	a.key = nil
	a.pending = nil
}

func devicePasswordChanged(before, after []byte) bool {
	for _, name := range []string{"console.password", "console.password_hash"} {
		a, _ := yamlScalarAtPath(before, name)
		b, _ := yamlScalarAtPath(after, name)
		if a != b {
			return true
		}
	}
	return false
}

// The effective password may also have changed outside the settings UI. Store
// a slow, salted change detector, not a plaintext password or a fast verifier.
func (s *server) initDevices() {
	a := &s.devices
	a.once.Do(func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		if s.trustChallenges == nil {
			s.trustChallenges = newTrustChallenges()
		}
		s.initDevicesLocked(s.authState())
	})
}

// Called under devices.mu on startup and after a password save. Never reuse
// an old key for a new verifier or rotate it on an unrelated settings save.
func (s *server) initDevicesLocked(auth consoleAuthState) {
	a := &s.devices
	// An unreadable configuration is not a password removal. Keep the
	// identity and grants at rest, but never activate them while locked.
	if a.fenced || auth.locked() || s.sessions == nil || s.sessions.db == nil {
		return
	}
	db := s.sessions.db
	tx, err := db.Begin()
	if err != nil {
		return
	}
	defer tx.Rollback()
	var der, epoch []byte
	err = tx.QueryRow(`SELECT signing_key,password_epoch FROM console_device_identity WHERE singleton=1`).Scan(&der, &epoch)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return
	}
	if auth.disabled() {
		if err = clearDeviceTrust(tx); err == nil {
			_ = tx.Commit()
		}
		return
	}
	if auth.verifier == nil {
		return
	}
	verifier := sha256.Sum256([]byte(deviceDomain + "epoch\x00" + auth.verifier.hash + "\x00" + auth.verifier.plain))
	if len(der) == 0 || bcrypt.CompareHashAndPassword(epoch, verifier[:]) != nil {
		if _, err = tx.Exec(`DELETE FROM console_devices`); err != nil {
			return
		}
		epoch, err = bcrypt.GenerateFromPassword(verifier[:], bcrypt.DefaultCost)
		if err != nil {
			return
		}
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return
		}
		der, err = x509.MarshalECPrivateKey(key)
		if err != nil {
			return
		}
		if _, err = tx.Exec(`INSERT OR REPLACE INTO console_device_identity VALUES(1,?,?)`, der, epoch); err != nil {
			return
		}
	}
	key, err := x509.ParseECPrivateKey(der)
	if err != nil || key.Curve != elliptic.P256() || tx.Commit() != nil {
		return
	}
	a.pending = make(map[string]deviceFlight)
	a.key = key
}

// A password edited outside Settings has not been installed in the console.
// Keep issuance fenced even if persistent revocation fails.
func (s *server) disableDevices() error {
	a := &s.devices
	a.mu.Lock()
	defer a.mu.Unlock()
	a.fence()
	if s.sessions == nil || s.sessions.db == nil {
		return nil
	}
	tx, err := s.sessions.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := clearDeviceTrust(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func clearDeviceTrust(tx *sql.Tx) error {
	if _, err := tx.Exec(`DELETE FROM console_devices`); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE console_clients SET trust_key = '', trusted_at = '', trust_expires_at = '' WHERE trust_key <> ''`); err != nil {
		return err
	}
	var remaining bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM console_devices) OR EXISTS(SELECT 1 FROM console_clients WHERE trust_key <> '')`).Scan(&remaining); err != nil {
		return err
	}
	if remaining {
		return errors.New("device revocation incomplete")
	}
	return nil
}

func deviceKey(b []byte) *ecdsa.PublicKey {
	raw, err := x509.ParsePKIXPublicKey(b)
	if err != nil {
		return nil
	}
	key, ok := raw.(*ecdsa.PublicKey)
	if !ok || key.Curve != elliptic.P256() {
		return nil
	}
	return key
}

func deviceRandom() string {
	var b [32]byte
	rand.Read(b[:])
	return b64device.EncodeToString(b[:])
}

func deviceValue(v string) bool {
	b, err := b64device.DecodeString(v)
	return len(v) == 43 && err == nil && len(b) == 32
}

func deviceScope(v string) bool {
	// Compare the literal API root used in the proof. Never silently clean or
	// decode one path into another, including empty query/fragment delimiters.
	if len(v) >= 1024 || strings.ContainsAny(v, `%?#\`) {
		return false
	}
	u, err := url.Parse(v)
	if err != nil || u.Hostname() == "" || u.User != nil || u.String() != v || strings.HasSuffix(u.Host, ":") || path.Clean(u.Path) != u.Path || !strings.HasSuffix(u.Path, "/api") {
		return false
	}
	if p := u.Port(); p != "" {
		port, err := strconv.ParseUint(p, 10, 16)
		if err != nil || port == 0 {
			return false
		}
	}
	return u.Scheme == "https" || u.Scheme == "http" && u.Hostname() == "127.0.0.1"
}

func deviceUnavailable(w http.ResponseWriter) {
	writeError(w, 503, "device authentication unavailable")
}

func deviceRejected(w http.ResponseWriter) { writeError(w, 401, "device rejected") }

func (s *server) enrollDevice(w http.ResponseWriter, r *http.Request, encoded, scope string, auth consoleAuthState) {
	a := &s.devices
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.key == nil || auth != s.authState() {
		deviceUnavailable(w)
		return
	}
	key, err := b64device.DecodeString(encoded)
	if err != nil || deviceKey(key) == nil || !deviceScope(scope) {
		writeError(w, 400, "invalid device")
		return
	}
	tx, err := s.sessions.db.BeginTx(r.Context(), nil)
	if err != nil {
		deviceUnavailable(w)
		return
	}
	defer tx.Rollback()
	id := deviceRandom()
	now := agentdb.FormatTime(s.sessions.nowUTC())
	if _, err = tx.Exec(`INSERT INTO console_devices VALUES(?,?,?,?,?)`, id, key, scope, now, now); err != nil {
		deviceUnavailable(w)
		return
	}
	pub, _ := x509.MarshalPKIXPublicKey(&a.key.PublicKey)
	s.deviceSession(w, tx, id, nil, scope, map[string]any{"device_id": id, "server_key": b64device.EncodeToString(pub)})
}

func (s *server) deviceSession(w http.ResponseWriter, tx *sql.Tx, id string, proof *deviceRequest, scope string, result map[string]any) {
	now := s.sessions.nowUTC()
	// A disconnected phone cannot promise immediate remote removal. Bound
	// that risk without changing ordinary sessions or lengthening short TTLs.
	expires := sessionExpiresAt(now, min(15*time.Minute, normalizeSessionTTL(s.cfg.sessionTTL)))
	token := deviceRandom()
	if proof != nil {
		if !s.deviceReceipt(result, *proof, scope, token, expires.Format(time.RFC3339)) {
			deviceUnavailable(w)
			return
		}
	}
	// At most one live access session for this key. No unlinked session is
	// created, even if the response or process disappears during enrollment.
	if _, err := tx.Exec(`DELETE FROM console_sessions WHERE device_id=?`, id); err != nil {
		deviceUnavailable(w)
		return
	}
	if _, err := tx.Exec(`INSERT INTO console_sessions(token_hash,created_at,expires_at,device_id) VALUES (?,?,?,?)`, tokenHash(token), agentdb.FormatTime(now), agentdb.FormatTime(expires), id); err != nil || tx.Commit() != nil {
		deviceUnavailable(w)
		return
	}
	result["access_token"] = token
	result["expires_at"] = expires.Format(time.RFC3339)
	result["account"] = "console"
	result["ok"] = true
	result["token_type"] = "Bearer"
	writeJSON(w, 200, result)
}

type deviceFlight struct {
	id, nonce string
	until     time.Time
}
type deviceRequest struct {
	Forget    bool   `json:"forget"`
	ID        string `json:"id"`
	Nonce     string `json:"nonce"`
	Challenge string `json:"challenge"`
	Signature string `json:"signature"`
}

func (d deviceRequest) digest(purpose, scope string) [32]byte {
	return sha256.Sum256([]byte(deviceDomain + purpose + "\n" + d.ID + "\n" + d.Nonce + "\n" + d.Challenge + "\n" + scope))
}

// Authenticate the result of the second leg too. A tunnel can change targets
// between requests. A receipt binds the operation, fresh exchange, server and
// (when issued) exact session. Only send it after a successful commit.
func (s *server) deviceReceipt(result map[string]any, d deviceRequest, scope, access, expiry string) bool {
	purpose := "renewed"
	if d.Forget {
		purpose = "forgotten"
	}
	sum := d.digest(purpose, scope+"\n"+access+"\n"+expiry)
	sig, err := ecdsa.SignASN1(rand.Reader, s.devices.key, sum[:])
	if err != nil {
		return false
	}
	result["receipt"] = b64device.EncodeToString(sig)
	return true
}

func readDevice(w http.ResponseWriter, r *http.Request, d *deviceRequest) bool {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != "POST" {
		writeError(w, 405, "method not allowed")
		return false
	}
	if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(d) != nil || !deviceValue(d.ID) {
		writeError(w, 400, "invalid device")
		return false
	}
	return true
}

func (s *server) deviceChallenge(w http.ResponseWriter, r *http.Request) {
	var d deviceRequest
	if !readDevice(w, r, &d) {
		return
	}
	a := &s.devices
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.key == nil {
		deviceUnavailable(w)
		return
	}
	if !deviceValue(d.Nonce) {
		deviceRejected(w)
		return
	}
	var scope string
	err := s.sessions.db.QueryRowContext(r.Context(), `SELECT scope FROM console_devices WHERE id=?`, d.ID).Scan(&scope)
	if errors.Is(err, sql.ErrNoRows) {
		deviceRejected(w)
		return
	}
	if err != nil {
		deviceUnavailable(w)
		return
	}
	now := s.sessions.nowUTC()
	for k, v := range a.pending {
		if !now.Before(v.until) {
			delete(a.pending, k)
		}
	}
	if len(a.pending) >= 512 {
		writeError(w, 429, "try later")
		return
	}
	d.Challenge = deviceRandom()
	sum := d.digest("server", scope)
	sig, err := ecdsa.SignASN1(rand.Reader, a.key, sum[:])
	if err != nil {
		deviceUnavailable(w)
		return
	}
	a.pending[d.Challenge] = deviceFlight{d.ID, d.Nonce, now.Add(time.Minute)}
	writeJSON(w, 200, map[string]string{"challenge": d.Challenge, "signature": b64device.EncodeToString(sig)})
}

func (s *server) deviceRenew(w http.ResponseWriter, r *http.Request) {
	var d deviceRequest
	if !readDevice(w, r, &d) {
		return
	}
	a := &s.devices
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.key == nil {
		deviceUnavailable(w)
		return
	}
	now := s.sessions.nowUTC()
	until := a.pending[d.Challenge]
	delete(a.pending, d.Challenge)
	// In-memory challenges disappear on restart and are single-use. A stale
	// proof must never authenticate, but a fresh challenge can still succeed.
	if !now.Before(until.until) {
		writeError(w, http.StatusConflict, "request a fresh challenge")
		return
	}
	if !deviceValue(d.Nonce) || d.ID != until.id || d.Nonce != until.nonce {
		deviceRejected(w)
		return
	}
	tx, err := s.sessions.db.BeginTx(r.Context(), nil)
	if err != nil {
		deviceUnavailable(w)
		return
	}
	defer tx.Rollback()
	var scope string
	var pub []byte
	err = tx.QueryRow(`SELECT public_key,scope FROM console_devices WHERE id=?`, d.ID).Scan(&pub, &scope)
	if errors.Is(err, sql.ErrNoRows) {
		deviceRejected(w)
		return
	}
	if err != nil {
		deviceUnavailable(w)
		return
	}
	key := deviceKey(pub)
	purpose := "renew"
	if d.Forget {
		purpose = "forget"
	}
	digest := d.digest(purpose, scope)
	sig, err := b64device.DecodeString(d.Signature)
	if key == nil || err != nil || !ecdsa.VerifyASN1(key, digest[:], sig) {
		deviceRejected(w)
		return
	}
	if d.Forget {
		deleted, err := tx.Exec(`DELETE FROM console_devices WHERE id=?`, d.ID)
		if err != nil {
			deviceUnavailable(w)
			return
		}
		if n, err := deleted.RowsAffected(); err != nil || n != 1 || tx.Commit() != nil {
			deviceUnavailable(w)
			return
		}
		// A removal receipt attests to a committed deletion. Never even
		// create one if the grant (or its linked session) could remain.
		result := map[string]any{"ok": true}
		if !s.deviceReceipt(result, d, scope, "", "") {
			deviceUnavailable(w)
			return
		}
		writeJSON(w, 200, result)
		return
	}
	if _, err = tx.Exec(`UPDATE console_devices SET last_used=? WHERE id=?`, agentdb.FormatTime(now), d.ID); err != nil {
		deviceUnavailable(w)
		return
	}
	s.deviceSession(w, tx, d.ID, &d, scope, map[string]any{})
}

func (s *server) deviceList(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != "GET" {
		writeError(w, 405, "method not allowed")
		return
	}
	if !s.devices.available() {
		deviceUnavailable(w)
		return
	}
	token, _ := bearerToken(r)
	rows, err := s.sessions.db.QueryContext(r.Context(), `SELECT id,d.created_at,last_used,EXISTS(SELECT 1 FROM console_sessions WHERE token_hash=? AND device_id=d.id) FROM console_devices d ORDER BY d.created_at DESC`, tokenHash(token))
	if err != nil {
		deviceUnavailable(w)
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, created, used string
		var current bool
		if rows.Scan(&id, &created, &used, &current) != nil {
			deviceUnavailable(w)
			return
		}
		items = append(items, map[string]any{"id": id, "created_at": created, "last_used": used, "current": current})
	}
	if rows.Err() != nil {
		deviceUnavailable(w)
		return
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

func (s *server) deviceRevoke(w http.ResponseWriter, id string) {
	a := &s.devices
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.key == nil {
		deviceUnavailable(w)
		return
	}
	if _, err := s.sessions.RevokeDevice(id); err != nil {
		deviceUnavailable(w)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *server) logoutDevice(token string) bool {
	if s.sessions == nil || s.sessions.db == nil {
		s.sessions.Delete(token)
		return true
	}
	a := &s.devices
	a.mu.Lock()
	defer a.mu.Unlock()
	s.sessions.mu.Lock()
	defer s.sessions.mu.Unlock()
	tx, err := s.sessions.db.Begin()
	if err != nil {
		return false
	}
	defer tx.Rollback()
	if _, err = tx.Exec(`DELETE FROM console_devices WHERE id=(SELECT device_id FROM console_sessions WHERE token_hash=?)`, tokenHash(token)); err != nil {
		return false
	}
	// Ordinary logout ends client trust but not the client's other sessions.
	if _, err = tx.Exec(`UPDATE console_clients SET trust_key='',trusted_at='',trust_expires_at='' WHERE id=(SELECT client_id FROM console_sessions WHERE token_hash=?)`, tokenHash(token)); err != nil {
		return false
	}
	if _, err = tx.Exec(`DELETE FROM console_sessions WHERE token_hash=?`, tokenHash(token)); err != nil {
		return false
	}
	return forgetIdleDevices(context.Background(), tx, s.sessions.nowUTC()) == nil && tx.Commit() == nil
}

// Bind derived permissions to the issuing session, without retaining its bearer.
func (s *server) ticketParent(r *http.Request) string {
	if t, ok := bearerToken(r); ok && !s.authState().disabled() {
		return tokenHash(t)
	}
	return ""
}

// Runtime streams use server.auth_token, independently of console login.
const runtimeStreamParent = "runtime"

func (s *server) parentActive(hash string) bool {
	switch hash {
	case runtimeStreamParent:
		return true
	case "":
		// A ticket issued on an open console is not an authenticated session.
		return s.authState().disabled()
	}
	if s.sessions == nil || s.authState().blockSessions {
		return false
	}
	_, ok, _ := s.sessions.checkHash(hash, s.devices.available())
	return ok && !s.authState().blockSessions
}

func (s *server) consumeTicket(ticket string) (string, bool) {
	store := s.streamTickets
	hash := tokenHash(ticket)
	store.mu.Lock()
	row, ok := store.sessions[hash]
	delete(store.sessions, hash)
	store.mu.Unlock()
	return row.Parent, ok && store.nowUTC().Before(row.ExpiresAt) && s.parentActive(row.Parent)
}
