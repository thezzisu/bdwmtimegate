// Package vault provides an encrypted SQLite store for bdwmtimegate accounts,
// BBS session cookies, optional vaulted credentials, preferences, and SSH
// authorized public keys.
//
// It uses ncruces' pure-Go Adiantum SQLite VFS (zero CGO) with a random 32-byte
// database key wrapped by XChaCha20-Poly1305 under an Argon2id key derived from
// the vault passphrase and stored in a sibling .unlock file.
package vault

import (
	"bytes"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/ncruces/go-sqlite3"
	"github.com/ncruces/go-sqlite3/driver"
	_ "github.com/ncruces/go-sqlite3/vfs/adiantum"
	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/ssh"
)

const (
	SchemaVersion            = 1
	MaxPassphraseLen         = 1 << 20
	maxUnlockDescriptorBytes = 4096
	unlockAAD                = "bdwmtimegate-vault-v1"
)

var (
	ErrNotFound = errors.New("not found")
	ErrBadKey   = errors.New("invalid SSH public key")
)

// Account holds persisted gateway state for a single SSH username.
type Account struct {
	SSHUser           string
	Contact           string
	UID               int
	Nickname          string
	Encoding          string // "utf-8" or "gb18030"
	SessionCookieName string
	SessionToken      string
	SessionExpiresAt  *time.Time
	StoredPassword    string // optional; empty unless password storage is enabled
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// AuthorizedKey is an SSH public key authorized for an SSH username.
type AuthorizedKey struct {
	ID            int64
	SSHUser       string
	Fingerprint   string
	KeyType       string
	AuthorizedKey string
	Comment       string
	CreatedAt     time.Time
	LastUsedAt    *time.Time
}

// Vault wraps an encrypted SQLite database.
type Vault struct {
	mu  sync.Mutex
	db  *sql.DB
	key []byte
}

type unlockDescriptor struct {
	Version int    `json:"version"`
	Salt    []byte `json:"salt"`
	Nonce   []byte `json:"nonce"`
	Wrapped []byte `json:"wrapped"`
}

func wrapPassphrase(pass, key []byte) ([]byte, error) {
	u := unlockDescriptor{
		Version: 1,
		Salt:    make([]byte, 16),
		Nonce:   make([]byte, chacha20poly1305.NonceSizeX),
	}
	if _, err := rand.Read(u.Salt); err != nil {
		return nil, err
	}
	if _, err := rand.Read(u.Nonce); err != nil {
		return nil, err
	}
	k := argon2.IDKey(pass, u.Salt, 1, 16*1024, 2, 32)
	defer clear(k)
	aead, err := chacha20poly1305.NewX(k)
	if err != nil {
		return nil, err
	}
	u.Wrapped = aead.Seal(nil, u.Nonce, key, []byte(unlockAAD))
	return json.Marshal(u)
}

func unwrapPassphrase(pass, raw []byte) ([]byte, error) {
	var u unlockDescriptor
	if err := json.Unmarshal(raw, &u); err != nil ||
		u.Version != 1 ||
		len(u.Salt) != 16 ||
		len(u.Nonce) != chacha20poly1305.NonceSizeX ||
		len(u.Wrapped) != 32+chacha20poly1305.Overhead {
		return nil, errors.New("invalid vault .unlock descriptor")
	}
	k := argon2.IDKey(pass, u.Salt, 1, 16*1024, 2, 32)
	defer clear(k)
	aead, err := chacha20poly1305.NewX(k)
	if err != nil {
		return nil, err
	}
	key, err := aead.Open(nil, u.Nonce, u.Wrapped, []byte(unlockAAD))
	if err != nil {
		return nil, errors.New("wrong vault passphrase or damaged .unlock descriptor")
	}
	return key, nil
}

func validatePassphrase(pass []byte) error {
	if len(pass) == 0 || len(pass) > MaxPassphraseLen || bytes.IndexByte(pass, 0) >= 0 {
		return errors.New("vault passphrase must be 1 byte to 1 MiB without NUL bytes")
	}
	return nil
}

// WritePrivateFile creates a mode-0600 file exclusively, failing if it exists.
func WritePrivateFile(name string, data []byte) error {
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(name)
	}
	return err
}

// OpenPrivateFile opens a regular non-symlink owner-only file.
func OpenPrivateFile(name string) (*os.File, error) {
	lst, err := os.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !lst.Mode().IsRegular() {
		return nil, fmt.Errorf("%s must be a regular file, not a symlink", name)
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	switch {
	case err != nil:
	case !os.SameFile(lst, st):
		err = fmt.Errorf("%s changed while opening", name)
	case runtime.GOOS != "windows" && st.Mode().Perm()&0077 != 0:
		err = fmt.Errorf("%s must be mode 0600 (owner-only)", name)
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// LoadOrCreatePassFile reads an existing mode-0600 passphrase file or creates
// a random 32-byte hex passphrase file for local unattended operation.
func LoadOrCreatePassFile(path string) ([]byte, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	f, err := OpenPrivateFile(path)
	if err == nil {
		defer f.Close()
		raw, rerr := io.ReadAll(io.LimitReader(f, MaxPassphraseLen+1))
		if rerr != nil {
			return nil, rerr
		}
		raw = bytes.TrimRight(raw, "\r\n")
		if err := validatePassphrase(raw); err != nil {
			return nil, err
		}
		return raw, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return nil, err
	}
	pass := []byte(hex.EncodeToString(buf))
	clear(buf)
	if err := WritePrivateFile(path, append(append([]byte(nil), pass...), '\n')); err != nil {
		clear(pass)
		return nil, err
	}
	return pass, nil
}

// OpenOrCreate opens an existing encrypted vault or creates a new one if absent.
func OpenOrCreate(path string, pass []byte) (*Vault, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0700); err != nil {
		return nil, err
	}
	if _, err := os.Lstat(abs); errors.Is(err, os.ErrNotExist) {
		return Create(abs, pass)
	}
	return Open(abs, pass)
}

// Create creates a new encrypted SQLite vault at path.
func Create(path string, pass []byte) (*Vault, error) {
	if err := validatePassphrase(pass); err != nil {
		return nil, err
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	desc, err := wrapPassphrase(pass, key)
	if err == nil {
		err = WritePrivateFile(path+".unlock", desc)
	}
	if err != nil {
		clear(key)
		return nil, err
	}
	if err := WritePrivateFile(path, nil); err != nil {
		_ = os.Remove(path + ".unlock")
		clear(key)
		return nil, err
	}
	v, err := connect(path, key, true)
	if err != nil {
		for _, suffix := range []string{"", "-wal", "-shm", ".unlock"} {
			_ = os.Remove(path + suffix)
		}
		return nil, err
	}
	return v, nil
}

// Open opens an existing encrypted SQLite vault at path.
func Open(path string, pass []byte) (*Vault, error) {
	if err := validatePassphrase(pass); err != nil {
		return nil, err
	}
	lst, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !lst.Mode().IsRegular() {
		return nil, fmt.Errorf("%s must be a regular file", path)
	}
	f, err := OpenPrivateFile(path + ".unlock")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxUnlockDescriptorBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxUnlockDescriptorBytes {
		return nil, errors.New("vault .unlock descriptor too large")
	}
	key, err := unwrapPassphrase(pass, raw)
	if err != nil {
		return nil, err
	}
	return connect(path, key, false)
}

const schema = `
CREATE TABLE accounts (
	ssh_user TEXT PRIMARY KEY NOT NULL,
	contact TEXT NOT NULL DEFAULT '',
	uid INTEGER NOT NULL DEFAULT 0,
	nickname TEXT NOT NULL DEFAULT '',
	encoding TEXT NOT NULL DEFAULT 'utf-8',
	session_cookie_name TEXT NOT NULL DEFAULT '',
	session_token TEXT NOT NULL DEFAULT '',
	session_expires_at TEXT NOT NULL DEFAULT '',
	stored_password TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE authorized_keys (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	ssh_user TEXT NOT NULL,
	fingerprint TEXT NOT NULL,
	key_type TEXT NOT NULL,
	authorized_key TEXT NOT NULL,
	comment TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	last_used_at TEXT NOT NULL DEFAULT '',
	UNIQUE(ssh_user, fingerprint)
);

CREATE INDEX idx_authorized_keys_user ON authorized_keys(ssh_user);

CREATE TABLE IF NOT EXISTS clipboards (
	ssh_user TEXT NOT NULL,
	slot INTEGER NOT NULL CHECK(slot >= 0 AND slot <= 7),
	content TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL,
	PRIMARY KEY(ssh_user, slot)
);
PRAGMA user_version=1;
`

func connect(path string, key []byte, create bool) (*Vault, error) {
	mode := "rw"
	if create {
		mode = "rwc"
	}
	// OmitHost prevents Go's url.URL from turning Windows drive paths ("C:/...")
	// into UNC-like "file://C:/..." URIs while keeping Unix paths as "file:/...".
	u := url.URL{Scheme: "file", OmitHost: true, Path: filepath.ToSlash(path)}
	u.RawQuery = url.Values{"vfs": {"adiantum"}, "mode": {mode}, "_txlock": {"immediate"}}.Encode()
	db, err := driver.Open(u.String(), func(c *sqlite3.Conn) error {
		return c.Exec("PRAGMA hexkey='" + hex.EncodeToString(key) + "'; PRAGMA busy_timeout=5000; PRAGMA synchronous=FULL; PRAGMA temp_store=MEMORY;")
	})
	if err != nil {
		clear(key)
		return nil, err
	}
	db.SetMaxOpenConns(1)
	v := &Vault{db: db, key: key}
	fail := func(e error) (*Vault, error) { _ = v.Close(); return nil, e }
	if create {
		if _, err := db.Exec("PRAGMA journal_mode=WAL;"); err != nil {
			return fail(err)
		}
		if _, err := db.Exec(schema); err != nil {
			return fail(err)
		}
	} else {
		var version int
		if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
			return fail(errors.New("cannot read vault; wrong key or damaged file"))
		}
		if version != SchemaVersion {
			return fail(fmt.Errorf("unsupported vault schema version %d (expected %d)", version, SchemaVersion))
		}
		// Ensure additive tables exist on vaults created before clipboards were added.
		if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS clipboards (
			ssh_user TEXT NOT NULL,
			slot INTEGER NOT NULL CHECK(slot >= 0 AND slot <= 7),
			content TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL,
			PRIMARY KEY(ssh_user, slot)
		);`); err != nil {
			return fail(err)
		}
	}
	if err := os.Chmod(path, 0600); err != nil {
		return fail(err)
	}
	return v, nil
}

// Close closes the encrypted database and wipes the in-memory database key.
func (v *Vault) Close() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.db == nil {
		return nil
	}
	err := v.db.Close()
	v.db = nil
	clear(v.key)
	v.key = nil
	return err
}

func normalizeUser(user string) string {
	return strings.ToLower(strings.TrimSpace(user))
}

// GetAccount loads an account record by SSH username.
func (v *Vault) GetAccount(sshUser string) (*Account, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	u := normalizeUser(sshUser)
	if u == "" {
		return nil, ErrNotFound
	}
	var a Account
	var exp, created, updated string
	err := v.db.QueryRow(`
		SELECT ssh_user, contact, uid, nickname, encoding,
		       session_cookie_name, session_token, session_expires_at,
		       stored_password, created_at, updated_at
		FROM accounts WHERE ssh_user = ?`, u).Scan(
		&a.SSHUser, &a.Contact, &a.UID, &a.Nickname, &a.Encoding,
		&a.SessionCookieName, &a.SessionToken, &exp,
		&a.StoredPassword, &created, &updated,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if exp != "" {
		if t, err := time.Parse(time.RFC3339Nano, exp); err == nil {
			a.SessionExpiresAt = &t
		}
	}
	if t, err := time.Parse(time.RFC3339Nano, created); err == nil {
		a.CreatedAt = t
	}
	if t, err := time.Parse(time.RFC3339Nano, updated); err == nil {
		a.UpdatedAt = t
	}
	return &a, nil
}

// ListAccounts returns all stored accounts ordered by most recently updated first.
func (v *Vault) ListAccounts() ([]Account, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	rows, err := v.db.Query(`
		SELECT ssh_user, contact, uid, nickname, encoding,
		       session_cookie_name, session_token, session_expires_at,
		       stored_password, created_at, updated_at
		FROM accounts ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Account
	for rows.Next() {
		var a Account
		var exp, created, updated string
		if err := rows.Scan(
			&a.SSHUser, &a.Contact, &a.UID, &a.Nickname, &a.Encoding,
			&a.SessionCookieName, &a.SessionToken, &exp,
			&a.StoredPassword, &created, &updated,
		); err != nil {
			return nil, err
		}
		if exp != "" {
			if t, err := time.Parse(time.RFC3339Nano, exp); err == nil {
				a.SessionExpiresAt = &t
			}
		}
		if t, err := time.Parse(time.RFC3339Nano, created); err == nil {
			a.CreatedAt = t
		}
		if t, err := time.Parse(time.RFC3339Nano, updated); err == nil {
			a.UpdatedAt = t
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// UpsertAccount creates or updates an account record.
func (v *Vault) UpsertAccount(a Account) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	u := normalizeUser(a.SSHUser)
	if u == "" {
		return errors.New("ssh_user is required")
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	enc := a.Encoding
	if enc != "gb18030" {
		enc = "utf-8"
	}
	exp := ""
	if a.SessionExpiresAt != nil && !a.SessionExpiresAt.IsZero() {
		exp = a.SessionExpiresAt.UTC().Format(time.RFC3339Nano)
	}
	_, err := v.db.Exec(`
		INSERT INTO accounts (
			ssh_user, contact, uid, nickname, encoding,
			session_cookie_name, session_token, session_expires_at,
			stored_password, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(ssh_user) DO UPDATE SET
			contact = CASE WHEN excluded.contact != '' THEN excluded.contact ELSE accounts.contact END,
			uid = CASE WHEN excluded.uid > 0 THEN excluded.uid ELSE accounts.uid END,
			nickname = CASE WHEN excluded.nickname != '' THEN excluded.nickname ELSE accounts.nickname END,
			encoding = excluded.encoding,
			session_cookie_name = excluded.session_cookie_name,
			session_token = excluded.session_token,
			session_expires_at = excluded.session_expires_at,
			stored_password = excluded.stored_password,
			updated_at = excluded.updated_at`,
		u, a.Contact, a.UID, a.Nickname, enc,
		a.SessionCookieName, a.SessionToken, exp,
		a.StoredPassword, now, now,
	)
	return err
}

// SaveSession stores the active BBS session cookie for sshUser while preserving
// any stored password and other fields.
func (v *Vault) SaveSession(sshUser, contact string, uid int, nickname, cookieName, token string, expiresAt *time.Time, encoding string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	u := normalizeUser(sshUser)
	if u == "" {
		return errors.New("ssh_user is required")
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if encoding != "gb18030" {
		encoding = "utf-8"
	}
	exp := ""
	if expiresAt != nil && !expiresAt.IsZero() {
		exp = expiresAt.UTC().Format(time.RFC3339Nano)
	}
	_, err := v.db.Exec(`
		INSERT INTO accounts (
			ssh_user, contact, uid, nickname, encoding,
			session_cookie_name, session_token, session_expires_at,
			stored_password, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?)
		ON CONFLICT(ssh_user) DO UPDATE SET
			contact = CASE WHEN excluded.contact != '' THEN excluded.contact ELSE accounts.contact END,
			uid = CASE WHEN excluded.uid > 0 THEN excluded.uid ELSE accounts.uid END,
			nickname = CASE WHEN excluded.nickname != '' THEN excluded.nickname ELSE accounts.nickname END,
			encoding = excluded.encoding,
			session_cookie_name = excluded.session_cookie_name,
			session_token = excluded.session_token,
			session_expires_at = excluded.session_expires_at,
			updated_at = excluded.updated_at`,
		u, contact, uid, nickname, encoding, cookieName, token, exp, now, now,
	)
	return err
}

// ClearSession wipes the saved BBS session token for sshUser.
func (v *Vault) ClearSession(sshUser string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	_, err := v.db.Exec(`
		UPDATE accounts
		SET session_cookie_name = '', session_token = '', session_expires_at = '', updated_at = ?
		WHERE ssh_user = ?`, time.Now().UTC().Format(time.RFC3339Nano), normalizeUser(sshUser))
	return err
}

// SetStoredPassword stores or clears the vaulted BBS password for sshUser.
func (v *Vault) SetStoredPassword(sshUser, contact, password string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	u := normalizeUser(sshUser)
	if u == "" {
		return errors.New("ssh_user is required")
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := v.db.Exec(`
		INSERT INTO accounts (ssh_user, contact, stored_password, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(ssh_user) DO UPDATE SET
			contact = CASE WHEN excluded.contact != '' THEN excluded.contact ELSE accounts.contact END,
			stored_password = excluded.stored_password,
			updated_at = excluded.updated_at`,
		u, contact, password, now, now)
	return err
}

// SetEncoding updates the preferred terminal encoding for sshUser.
func (v *Vault) SetEncoding(sshUser, encoding string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if encoding != "gb18030" {
		encoding = "utf-8"
	}
	_, err := v.db.Exec(`UPDATE accounts SET encoding = ?, updated_at = ? WHERE ssh_user = ?`,
		encoding, time.Now().UTC().Format(time.RFC3339Nano), normalizeUser(sshUser))
	return err
}

// AddAuthorizedKey parses and registers an SSH public key line (OpenSSH format)
// for sshUser. Returns the stored key and whether it was newly inserted.
func (v *Vault) AddAuthorizedKey(sshUser, line string) (*AuthorizedKey, bool, error) {
	u := normalizeUser(sshUser)
	if u == "" {
		return nil, false, errors.New("ssh_user is required")
	}
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return nil, false, ErrBadKey
	}
	pub, comment, _, _, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil {
		return nil, false, fmt.Errorf("%w: %v", ErrBadKey, err)
	}
	fp := ssh.FingerprintSHA256(pub)
	canon := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub)))
	if comment != "" {
		canon += " " + comment
	}

	v.mu.Lock()
	defer v.mu.Unlock()
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339Nano)

	var existingID int64
	err = v.db.QueryRow(`SELECT id FROM authorized_keys WHERE ssh_user = ? AND fingerprint = ?`, u, fp).Scan(&existingID)
	if err == nil {
		_, _ = v.db.Exec(`UPDATE authorized_keys SET comment = ?, authorized_key = ? WHERE id = ?`, comment, canon, existingID)
		return &AuthorizedKey{
			ID:            existingID,
			SSHUser:       u,
			Fingerprint:   fp,
			KeyType:       pub.Type(),
			AuthorizedKey: canon,
			Comment:       comment,
			CreatedAt:     now,
		}, false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, false, err
	}

	res, err := v.db.Exec(`
		INSERT INTO authorized_keys (ssh_user, fingerprint, key_type, authorized_key, comment, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		u, fp, pub.Type(), canon, comment, nowStr,
	)
	if err != nil {
		return nil, false, err
	}
	id, _ := res.LastInsertId()
	return &AuthorizedKey{
		ID:            id,
		SSHUser:       u,
		Fingerprint:   fp,
		KeyType:       pub.Type(),
		AuthorizedKey: canon,
		Comment:       comment,
		CreatedAt:     now,
	}, true, nil
}

// MatchAuthorizedKey checks if pub is authorized for sshUser and updates last_used_at.
func (v *Vault) MatchAuthorizedKey(sshUser string, pub ssh.PublicKey) (*AuthorizedKey, error) {
	u := normalizeUser(sshUser)
	if u == "" || pub == nil {
		return nil, ErrNotFound
	}
	fp := ssh.FingerprintSHA256(pub)
	v.mu.Lock()
	defer v.mu.Unlock()
	var k AuthorizedKey
	var created, lastUsed string
	err := v.db.QueryRow(`
		SELECT id, ssh_user, fingerprint, key_type, authorized_key, comment, created_at, last_used_at
		FROM authorized_keys WHERE ssh_user = ? AND fingerprint = ?`, u, fp).Scan(
		&k.ID, &k.SSHUser, &k.Fingerprint, &k.KeyType, &k.AuthorizedKey, &k.Comment, &created, &lastUsed,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	_, _ = v.db.Exec(`UPDATE authorized_keys SET last_used_at = ? WHERE id = ?`, now.Format(time.RFC3339Nano), k.ID)
	if t, err := time.Parse(time.RFC3339Nano, created); err == nil {
		k.CreatedAt = t
	}
	k.LastUsedAt = &now
	return &k, nil
}

// ListAuthorizedKeys returns all SSH public keys registered for sshUser.
func (v *Vault) ListAuthorizedKeys(sshUser string) ([]AuthorizedKey, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	rows, err := v.db.Query(`
		SELECT id, ssh_user, fingerprint, key_type, authorized_key, comment, created_at, last_used_at
		FROM authorized_keys WHERE ssh_user = ? ORDER BY id ASC`, normalizeUser(sshUser))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuthorizedKey
	for rows.Next() {
		var k AuthorizedKey
		var created, lastUsed string
		if err := rows.Scan(&k.ID, &k.SSHUser, &k.Fingerprint, &k.KeyType, &k.AuthorizedKey, &k.Comment, &created, &lastUsed); err != nil {
			return nil, err
		}
		if t, err := time.Parse(time.RFC3339Nano, created); err == nil {
			k.CreatedAt = t
		}
		if lastUsed != "" {
			if t, err := time.Parse(time.RFC3339Nano, lastUsed); err == nil {
				k.LastUsedAt = &t
			}
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// DeleteAuthorizedKey removes a key by numeric ID or SHA256 fingerprint for sshUser.
func (v *Vault) DeleteAuthorizedKey(sshUser string, id int64, fingerprint string) (bool, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	u := normalizeUser(sshUser)
	var res sql.Result
	var err error
	if id > 0 {
		res, err = v.db.Exec(`DELETE FROM authorized_keys WHERE ssh_user = ? AND id = ?`, u, id)
	} else {
		res, err = v.db.Exec(`DELETE FROM authorized_keys WHERE ssh_user = ? AND fingerprint = ?`, u, strings.TrimSpace(fingerprint))
	}
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// SetClipboard saves encrypted offline clipboard text in slot 0..7 for sshUser.
func (v *Vault) SetClipboard(sshUser string, slot int, content string) error {
	if slot < 0 || slot > 7 {
		return errors.New("clipboard slot must be 0..7")
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	_, err := v.db.Exec(`
		INSERT INTO clipboards (ssh_user, slot, content, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(ssh_user, slot) DO UPDATE SET
			content = excluded.content,
			updated_at = excluded.updated_at`,
		normalizeUser(sshUser), slot, content, time.Now().UTC().Format(time.RFC3339Nano))
	return err
}

// GetClipboard loads offline clipboard text from slot 0..7 for sshUser.
func (v *Vault) GetClipboard(sshUser string, slot int) (string, error) {
	if slot < 0 || slot > 7 {
		return "", errors.New("clipboard slot must be 0..7")
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	var content string
	err := v.db.QueryRow(`SELECT content FROM clipboards WHERE ssh_user = ? AND slot = ?`, normalizeUser(sshUser), slot).Scan(&content)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return content, err
}
