package app

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	sessionCookieName  = "norte_session"
	passwordIterations = 210_000
	defaultMaxAccounts = 50
)

type authPayload struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func configuredMaxAccounts() (int, error) {
	raw := strings.TrimSpace(os.Getenv("NORTE_MAX_ACCOUNTS"))
	if raw == "" {
		return defaultMaxAccounts, nil
	}
	maximum, err := strconv.Atoi(raw)
	if err != nil || maximum < 1 || maximum > 1_000_000 {
		return 0, errors.New("NORTE_MAX_ACCOUNTS deve estar entre 1 e 1000000")
	}
	return maximum, nil
}

func migrateAuth(db *sql.DB) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS accounts (
			id TEXT PRIMARY KEY,
			username TEXT NOT NULL UNIQUE,
			password_hash TEXT NOT NULL,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS auth_sessions (
			token_hash TEXT PRIMARY KEY,
			user_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			expires_at TEXT NOT NULL,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX IF NOT EXISTS idx_auth_sessions_expiry ON auth_sessions(expires_at)`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			return err
		}
	}
	_, err := db.Exec(`DELETE FROM auth_sessions WHERE expires_at <= ?`, time.Now().UTC().Format(time.RFC3339Nano))
	return err
}

func (a *App) ensureDemoAccount(username, password string) error {
	username, err := normalizeUsername(username)
	if err != nil {
		return fmt.Errorf("NORTE_DEMO_USERNAME: %w", err)
	}
	passwordHash, err := hashPassword(password)
	if err != nil {
		return err
	}
	var userID string
	err = a.rootDB.QueryRow(`SELECT id FROM accounts WHERE username=?`, username).Scan(&userID)
	if err == nil {
		_, err = a.tenantDB(userID)
		return err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	userID, err = newRandomID()
	if err != nil {
		return err
	}
	tx, err := a.rootDB.Begin()
	if err != nil {
		return err
	}
	var count int
	if err = tx.QueryRow(`SELECT COUNT(*) FROM accounts`).Scan(&count); err != nil {
		_ = tx.Rollback()
		return err
	}
	if count >= a.maxAccounts {
		_ = tx.Rollback()
		return fmt.Errorf("não foi possível provisionar a conta de demonstração: limite de %d contas atingido", a.maxAccounts)
	}
	if _, err = tx.Exec(`INSERT INTO accounts(id,username,password_hash) VALUES(?,?,?)`, userID, username, passwordHash); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	_, err = a.tenantDB(userID)
	return err
}

func (a *App) register(w http.ResponseWriter, r *http.Request) {
	var input authPayload
	if err := decode(r, &input); err != nil {
		badRequest(w, err)
		return
	}
	username, err := normalizeUsername(input.Username)
	if err != nil {
		badRequest(w, err)
		return
	}
	passwordHash, err := hashPassword(input.Password)
	if err != nil {
		badRequest(w, err)
		return
	}
	userID, err := newRandomID()
	if err != nil {
		serverError(w, err)
		return
	}
	tx, err := a.rootDB.Begin()
	if err != nil {
		serverError(w, err)
		return
	}
	var accountCount int
	if err = tx.QueryRow(`SELECT COUNT(*) FROM accounts`).Scan(&accountCount); err != nil {
		_ = tx.Rollback()
		serverError(w, err)
		return
	}
	if accountCount >= a.maxAccounts {
		_ = tx.Rollback()
		writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("limite de %d contas atingido; novos cadastros estão temporariamente fechados", a.maxAccounts)})
		return
	}
	if _, err = tx.Exec(`INSERT INTO accounts(id,username,password_hash) VALUES(?,?,?)`, userID, username, passwordHash); err != nil {
		_ = tx.Rollback()
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			badRequest(w, errors.New("este nome de usuário já está em uso"))
		} else {
			serverError(w, err)
		}
		return
	}
	if err = tx.Commit(); err != nil {
		serverError(w, err)
		return
	}
	if _, err = a.tenantDB(userID); err != nil {
		serverError(w, err)
		return
	}
	if err = a.createAuthSession(w, r, userID); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"authenticated": true, "username": username})
}

func (a *App) login(w http.ResponseWriter, r *http.Request) {
	var input authPayload
	if err := decode(r, &input); err != nil {
		badRequest(w, err)
		return
	}
	username, err := normalizeUsername(input.Username)
	if err != nil || len(input.Password) > 256 {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "usuário ou senha incorretos"})
		return
	}
	var userID, storedHash string
	err = a.rootDB.QueryRow(`SELECT id,password_hash FROM accounts WHERE username=?`, username).Scan(&userID, &storedHash)
	if err != nil || !verifyPassword(input.Password, storedHash) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "usuário ou senha incorretos"})
		return
	}
	if _, err = a.tenantDB(userID); err != nil {
		serverError(w, err)
		return
	}
	if err = a.createAuthSession(w, r, userID); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"authenticated": true, "username": username})
}

func (a *App) authSession(w http.ResponseWriter, r *http.Request) {
	_, username, ok := a.authenticatedUser(w, r)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"authenticated": false})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"authenticated": true, "username": username})
}

func (a *App) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookieName); err == nil && cookie.Value != "" {
		_, _ = a.rootDB.Exec(`DELETE FROM auth_sessions WHERE token_hash=?`, hashToken(cookie.Value))
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName, Value: "", Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, MaxAge: -1,
		Secure: secureCookie(r),
	})
	writeJSON(w, http.StatusOK, map[string]bool{"logged_out": true})
}

func (a *App) authenticatedUser(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil || cookie.Value == "" {
		return "", "", false
	}
	var userID, username string
	err = a.rootDB.QueryRow(`
		SELECT accounts.id, accounts.username
		FROM auth_sessions JOIN accounts ON accounts.id=auth_sessions.user_id
		WHERE auth_sessions.token_hash=? AND auth_sessions.expires_at > ?
	`, hashToken(cookie.Value), time.Now().UTC().Format(time.RFC3339Nano)).Scan(&userID, &username)
	if err != nil {
		_, _ = a.rootDB.Exec(`DELETE FROM auth_sessions WHERE token_hash=?`, hashToken(cookie.Value))
		return "", "", false
	}
	return userID, username, true
}

func (a *App) createAuthSession(w http.ResponseWriter, r *http.Request, userID string) error {
	raw, err := randomSecret(32)
	if err != nil {
		return err
	}
	expiry := time.Now().UTC().Add(30 * 24 * time.Hour)
	if _, err := a.rootDB.Exec(`INSERT INTO auth_sessions(token_hash,user_id,expires_at) VALUES(?,?,?)`, hashToken(raw), userID, expiry.Format(time.RFC3339Nano)); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName, Value: raw, Path: "/", HttpOnly: true,
		Secure: secureCookie(r), SameSite: http.SameSiteStrictMode,
		Expires: expiry, MaxAge: int((30 * 24 * time.Hour).Seconds()),
	})
	return nil
}

func secureCookie(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(os.Getenv("NORTE_COOKIE_SECURE"), "true")
}

func sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return false
	}
	return strings.EqualFold(parsed.Host, r.Host)
}

func normalizeUsername(username string) (string, error) {
	username = strings.ToLower(strings.TrimSpace(username))
	if len(username) < 3 || len(username) > 32 {
		return "", errors.New("o usuário deve ter entre 3 e 32 caracteres")
	}
	for _, c := range username {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '.' && c != '_' && c != '-' {
			return "", errors.New("use apenas letras sem acento, números, ponto, hífen ou sublinhado no usuário")
		}
	}
	return username, nil
}

func hashPassword(password string) (string, error) {
	if len(password) < 12 || len(password) > 256 {
		return "", errors.New("a senha deve ter entre 12 e 256 caracteres")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key, err := pbkdf2.Key(sha256.New, password, salt, passwordIterations, 32)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s", passwordIterations, base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key)), nil
}

func verifyPassword(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" {
		return false
	}
	iterations, err := strconv.Atoi(parts[1])
	if err != nil || iterations < 100_000 || iterations > 1_000_000 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil {
		return false
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil || len(expected) != 32 {
		return false
	}
	actual, err := pbkdf2.Key(sha256.New, password, salt, iterations, len(expected))
	return err == nil && subtle.ConstantTimeCompare(actual, expected) == 1
}

func randomSecret(length int) (string, error) {
	value := make([]byte, length)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(value), nil
}

func newRandomID() (string, error) {
	value := make([]byte, 16)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}
	return hex.EncodeToString(value), nil
}

func hashToken(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}
