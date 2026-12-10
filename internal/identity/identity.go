// Package identity implements the single-installation owner and persistent sessions.
package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/grejojoby/mindmax/internal/database"
)

const cookieName = "mindmax_session"
const sessionLifetime = 7 * 24 * time.Hour

var ErrConfigured = errors.New("installation already configured")

type User struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
	// Admin may add and remove people. MustChangePassword is set for a one-time password; until it is
	// changed, feature APIs refuse the session.
	Admin              bool `json:"admin"`
	MustChangePassword bool `json:"mustChangePassword"`
}
type Workspace struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type State struct {
	SetupRequired      bool       `json:"setupRequired"`
	User               *User      `json:"user"`
	Workspace          *Workspace `json:"workspace"`
	DefaultNotesFolder string     `json:"defaultNotesFolder,omitempty"`
	NotesInFolder      bool       `json:"notesInFolder,omitempty"`
	LocalFolderPicker  bool       `json:"localFolderPicker,omitempty"`
}
type FolderSetup interface {
	DefaultFolder() string
	LocalPicker() bool
	Configure(context.Context, *database.Tx, string, string, string) error
}
type Handler struct {
	db            *database.DB
	origins       map[string]bool
	hosts         map[string]bool
	secure        bool
	passwordSlots chan struct{}
	folderSetup   FolderSetup
}

func (h *Handler) WithFolderSetup(setup FolderSetup) *Handler { h.folderSetup = setup; return h }

// New accepts one public origin. Plain HTTP is restricted to loopback development.
func New(db *database.DB, publicURL string) (*Handler, error) {
	defaultURL := publicURL == ""
	if defaultURL {
		publicURL = "http://127.0.0.1:9766"
	}
	u, err := url.Parse(publicURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" || u.ForceQuery {
		return nil, errors.New("invalid public origin")
	}
	host := u.Hostname()
	ip := net.ParseIP(host)
	if u.Scheme == "http" && host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return nil, errors.New("HTTPS required outside loopback")
	}
	h := &Handler{db: db, origins: map[string]bool{publicURL: true}, hosts: map[string]bool{u.Host: true}, secure: u.Scheme == "https", passwordSlots: make(chan struct{}, 2)}
	if defaultURL {
		h.origins["http://localhost:9766"] = true
		h.hosts["localhost:9766"] = true
	}
	return h, nil
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !h.browserGuard(w, r) {
		return
	}
	path := r.URL.Path
	if path == "/api/v1/password" || path == "/api/v1/people" || strings.HasPrefix(path, "/api/v1/people/") {
		h.people(w, r)
		return
	}
	if path != "/api/v1/session" && path != "/api/v1/setup" && path != "/api/v1/login" && path != "/api/v1/logout" {
		fail(w, 404, "Not found.")
		return
	}
	if path == "/api/v1/session" {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			fail(w, 405, "Method not allowed.")
			return
		}
	} else {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			fail(w, 405, "Method not allowed.")
			return
		}
		if !h.mutationGuard(w, r) {
			return
		}
	}
	if h.db == nil {
		fail(w, 503, "Account service is unavailable. Try again shortly.")
		return
	}
	timeout := 8 * time.Second
	if path == "/api/v1/setup" && h.folderSetup != nil {
		timeout = time.Minute
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(timeout))
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	switch path {
	case "/api/v1/session":
		state, err := h.state(ctx, r)
		if err != nil {
			unavailable(w)
			return
		}
		respond(w, 200, state)
	case "/api/v1/logout":
		var input struct{}
		if !decode(w, r, &input) {
			return
		}
		if cookie, err := r.Cookie(cookieName); err == nil {
			sum := sha256.Sum256([]byte(cookie.Value))
			if _, err = h.db.Exec(ctx, `DELETE FROM mindmax_sessions WHERE token_hash=$1`, sum[:]); err != nil {
				unavailable(w)
				return
			}
		}
		h.setCookie(w, "", -1)
		respond(w, 200, map[string]bool{"ok": true})
	case "/api/v1/setup", "/api/v1/login":
		h.authenticate(ctx, w, r, path == "/api/v1/setup")
	}
}

func (h *Handler) state(ctx context.Context, r *http.Request) (State, error) {
	var s State
	var configured bool
	// A fresh database has no installation row yet: setup has not run.
	if err := h.db.QueryRow(ctx, `SELECT configured FROM mindmax_installation WHERE singleton=1`).Scan(&configured); err != nil && !errors.Is(err, database.ErrNoRows) {
		return s, err
	}
	s.SetupRequired = !configured
	if s.SetupRequired && h.folderSetup != nil {
		s.DefaultNotesFolder = h.folderSetup.DefaultFolder()
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		s.LocalFolderPicker = h.folderSetup.LocalPicker() && (host == "localhost" || net.ParseIP(host).IsLoopback())
	}
	cookie, err := r.Cookie(cookieName)
	if err != nil || len(cookie.Value) != 43 {
		return s, nil
	}
	sum := sha256.Sum256([]byte(cookie.Value))
	u := &User{}
	ws := &Workspace{}
	err = h.db.QueryRow(ctx, `SELECT u.id,u.name,u.email,u.admin,u.must_change_password,w.id,w.name FROM mindmax_sessions s JOIN mindmax_users u ON u.id=s.user_id JOIN mindmax_workspaces w ON w.id=s.workspace_id JOIN mindmax_memberships m ON m.user_id=s.user_id AND m.workspace_id=s.workspace_id WHERE s.token_hash=$1 AND s.expires_at>mm_now() AND u.disabled_at IS NULL`, sum[:]).Scan(&u.ID, &u.Name, &u.Email, &u.Admin, &u.MustChangePassword, &ws.ID, &ws.Name)
	if errors.Is(err, database.ErrNoRows) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	s.User = u
	s.Workspace = ws
	s.NotesInFolder = h.hasFolder(ctx, u.ID, ws.ID)
	return s, nil
}

type credentials struct {
	Name          string `json:"name"`
	Email         string `json:"email"`
	Password      string `json:"password"`
	WorkspaceName string `json:"workspaceName"`
	NotesFolder   string `json:"notesFolder,omitempty"`
}

type folderSetupError struct{ error }

func (h *Handler) authenticate(ctx context.Context, w http.ResponseWriter, r *http.Request, setup bool) {
	var in credentials
	if !decode(w, r, &in) {
		return
	}
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	in.Name = strings.TrimSpace(in.Name)
	in.WorkspaceName = strings.TrimSpace(in.WorkspaceName)
	email, err := mail.ParseAddress(in.Email)
	if err != nil || email.Address != in.Email || len(in.Email) > 254 || !utf8.ValidString(in.Email) {
		fail(w, 422, "Enter a valid email address.")
		return
	}
	if !validPassword(in.Password) {
		fail(w, 422, "Use a password with 15 to 128 characters.")
		return
	}
	if setup && (!validName(in.Name) || !validName(in.WorkspaceName)) {
		fail(w, 422, "Enter your name and a workspace name, each up to 100 characters.")
		return
	}
	action := "login"
	if setup {
		action = "setup"
	}
	allowed, err := h.allowAttempt(ctx, action)
	if err != nil {
		unavailable(w)
		return
	}
	if !allowed {
		w.Header().Set("Retry-After", "60")
		fail(w, 429, "Too many attempts. Wait a minute and try again.")
		return
	}
	select {
	case h.passwordSlots <- struct{}{}:
		defer func() { <-h.passwordSlots }()
	default:
		fail(w, 429, "Account service is busy. Try again shortly.")
		return
	}
	var state State
	var token string
	if setup {
		state, token, err = h.setup(ctx, in)
	} else {
		state, token, err = h.login(ctx, in)
	}
	if errors.Is(err, ErrConfigured) {
		fail(w, 409, "Mindmax is already set up. Sign in to continue.")
		return
	}
	if errors.Is(err, errCredentials) {
		fail(w, 401, "Email or password is incorrect.")
		return
	}
	var folderErr folderSetupError
	if errors.As(err, &folderErr) {
		fail(w, 422, "Mindmax could not use that folder. Enter a writable folder on the server.")
		return
	}
	if err != nil {
		unavailable(w)
		return
	}
	h.setCookie(w, token, int(sessionLifetime.Seconds()))
	status := 200
	if setup {
		status = 201
	}
	respond(w, status, state)
}

var errCredentials = errors.New("credentials rejected")

func (h *Handler) setup(ctx context.Context, in credentials) (State, string, error) {
	tx, err := h.db.Begin(ctx)
	if err != nil {
		return State{}, "", err
	}
	defer tx.Rollback()
	// The single writer serialises concurrent setups, so no row lock is needed: the second one sees configured.
	if _, err = tx.Exec(ctx, `INSERT OR IGNORE INTO mindmax_installation(singleton) VALUES(1)`); err != nil {
		return State{}, "", err
	}
	var configured bool
	if err = tx.QueryRow(ctx, `SELECT configured FROM mindmax_installation WHERE singleton=1`).Scan(&configured); err != nil {
		return State{}, "", err
	}
	if configured {
		return State{}, "", ErrConfigured
	}
	salt, hash, err := hashPassword(in.Password)
	if err != nil {
		return State{}, "", err
	}
	userID, err := randomToken()
	if err != nil {
		return State{}, "", err
	}
	workspaceID, err := randomToken()
	if err != nil {
		return State{}, "", err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO mindmax_users(id,name,email,password_salt,password_hash,admin) VALUES($1,$2,$3,$4,$5,1)`, userID, in.Name, in.Email, salt, hash); err != nil {
		return State{}, "", err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO mindmax_workspaces(id,name) VALUES($1,$2)`, workspaceID, in.WorkspaceName); err != nil {
		return State{}, "", err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO mindmax_memberships(user_id,workspace_id,role) VALUES($1,$2,'owner')`, userID, workspaceID); err != nil {
		return State{}, "", err
	}
	if h.folderSetup != nil {
		if err := h.folderSetup.Configure(ctx, tx, userID, workspaceID, in.NotesFolder); err != nil {
			return State{}, "", folderSetupError{err}
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE mindmax_installation SET configured=1 WHERE singleton=1`); err != nil {
		return State{}, "", err
	}
	token, err := createSession(ctx, tx, userID, workspaceID)
	if err != nil {
		return State{}, "", err
	}
	if err = tx.Commit(); err != nil {
		return State{}, "", err
	}
	return State{NotesInFolder: h.folderSetup != nil, User: &User{ID: userID, Name: in.Name, Email: in.Email, Admin: true}, Workspace: &Workspace{workspaceID, in.WorkspaceName}}, token, nil
}
func (h *Handler) login(ctx context.Context, in credentials) (State, string, error) {
	var salt, hash []byte
	var iterations int
	u := &User{}
	ws := &Workspace{}
	err := h.db.QueryRow(ctx, `SELECT u.id,u.name,u.email,u.admin,u.must_change_password,u.password_salt,u.password_hash,u.password_iterations,w.id,w.name FROM mindmax_users u JOIN mindmax_memberships m ON m.user_id=u.id JOIN mindmax_workspaces w ON w.id=m.workspace_id WHERE u.email=$1 AND u.disabled_at IS NULL`, in.Email).Scan(&u.ID, &u.Name, &u.Email, &u.Admin, &u.MustChangePassword, &salt, &hash, &iterations, &ws.ID, &ws.Name)
	if errors.Is(err, database.ErrNoRows) {
		checkPassword(in.Password, make([]byte, 16), make([]byte, 32))
		return State{}, "", errCredentials
	}
	if err != nil {
		return State{}, "", err
	}
	if !checkPasswordIterations(in.Password, salt, hash, iterations) {
		return State{}, "", errCredentials
	}
	tx, err := h.db.Begin(ctx)
	if err != nil {
		return State{}, "", err
	}
	defer tx.Rollback()
	token, err := createSession(ctx, tx, u.ID, ws.ID)
	if err != nil {
		return State{}, "", err
	}
	if err = tx.Commit(); err != nil {
		return State{}, "", err
	}
	return State{User: u, Workspace: ws, NotesInFolder: h.hasFolder(ctx, u.ID, ws.ID)}, token, nil
}
func createSession(ctx context.Context, tx *database.Tx, userID, workspaceID string) (string, error) {
	token, err := randomToken()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(token))
	// Each successful login reclaims at most 100 expired sessions, and a user has at most 20 active sessions.
	if _, err = tx.Exec(ctx, `DELETE FROM mindmax_sessions WHERE token_hash IN (SELECT token_hash FROM mindmax_sessions WHERE expires_at<=mm_now() ORDER BY expires_at LIMIT 100)`); err != nil {
		return "", err
	}
	// Per-user session insertion is serialised by the single writer (this used to be a row lock on the user).
	if _, err = tx.Exec(ctx, `DELETE FROM mindmax_sessions WHERE token_hash IN (SELECT token_hash FROM mindmax_sessions WHERE user_id=$1 ORDER BY expires_at DESC LIMIT -1 OFFSET 19)`, userID); err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, `INSERT INTO mindmax_sessions(token_hash,user_id,workspace_id,expires_at) VALUES($1,$2,$3,$4)`, sum[:], userID, workspaceID, database.TS(time.Now().Add(sessionLifetime)))
	return token, err
}
func (h *Handler) allowAttempt(ctx context.Context, action string) (bool, error) {
	var attempts int
	now := time.Now()
	// The counter is written, so it goes through the writer.
	err := h.db.Write(ctx, func(tx *database.Tx) error {
		return tx.QueryRow(ctx, `INSERT INTO mindmax_auth_limits(action,window_start,attempts) VALUES($1,$2,1) ON CONFLICT(action) DO UPDATE SET attempts=CASE WHEN mindmax_auth_limits.window_start<=$3 THEN 1 ELSE min(mindmax_auth_limits.attempts+1,1000) END, window_start=CASE WHEN mindmax_auth_limits.window_start<=$3 THEN $2 ELSE mindmax_auth_limits.window_start END RETURNING attempts`, action, database.TS(now), database.TS(now.Add(-time.Minute))).Scan(&attempts)
	})
	return attempts <= 10, err
}
func validName(s string) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) >= 1 && utf8.RuneCountInString(s) <= 100 && len(s) <= 400 && !strings.ContainsFunc(s, unicode.IsControl)
}
func randomToken() (string, error) {
	b := make([]byte, 32)
	_, err := rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b), err
}
func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		fail(w, 422, "Check the submitted fields and try again.")
		return false
	}
	if d.Decode(&struct{}{}) != io.EOF {
		fail(w, 422, "Send one JSON object.")
		return false
	}
	return true
}
func (h *Handler) setCookie(w http.ResponseWriter, token string, maxAge int) {
	expires := time.Now().Add(sessionLifetime)
	if maxAge < 0 {
		expires = time.Unix(1, 0)
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: token, Path: "/", HttpOnly: true, Secure: h.secure, SameSite: http.SameSiteStrictMode, MaxAge: maxAge, Expires: expires})
}
func respond(w http.ResponseWriter, status int, value any) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func fail(w http.ResponseWriter, status int, message string) {
	respond(w, status, map[string]string{"error": message})
}
func unavailable(w http.ResponseWriter) {
	fail(w, 503, "Account service is unavailable. Check that database migrations are complete and try again.")
}
func sumToken(token string) [32]byte { return sha256.Sum256([]byte(token)) }

func (h *Handler) hasFolder(ctx context.Context, owner, workspace string) bool {
	if h.folderSetup == nil {
		return false
	}
	var exists bool
	_ = h.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM mindmax_vault_config WHERE owner_id=? AND workspace_id=?)`, owner, workspace).Scan(&exists)
	return exists
}
