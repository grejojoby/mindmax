// Package identity implements the single-installation owner and persistent sessions.
package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const cookieName = "mindmax_session"
const sessionLifetime = 7 * 24 * time.Hour

var ErrConfigured = errors.New("installation already configured")

type User struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}
type Workspace struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type State struct {
	SetupRequired bool       `json:"setupRequired"`
	User          *User      `json:"user"`
	Workspace     *Workspace `json:"workspace"`
}
type Handler struct {
	pool          *pgxpool.Pool
	origins       map[string]bool
	hosts         map[string]bool
	secure        bool
	passwordSlots chan struct{}
}

// New accepts one public origin. Plain HTTP is restricted to loopback development.
func New(pool *pgxpool.Pool, publicURL string) (*Handler, error) {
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
	h := &Handler{pool: pool, origins: map[string]bool{publicURL: true}, hosts: map[string]bool{u.Host: true}, secure: u.Scheme == "https", passwordSlots: make(chan struct{}, 2)}
	if defaultURL {
		h.origins["http://localhost:9766"] = true
		h.hosts["localhost:9766"] = true
	}
	return h, nil
}

// RotateSetupKey requires a migrated, unconfigured installation. Only the explicit
// CLI caller receives the plaintext key; the database stores its digest.
func RotateSetupKey(ctx context.Context, pool *pgxpool.Pool) (string, error) {
	keyBytes := make([]byte, 32)
	_, err := rand.Read(keyBytes)
	if err != nil {
		return "", err
	}
	key := hex.EncodeToString(keyBytes)
	tx, err := pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	var configured bool
	if err = tx.QueryRow(ctx, `SELECT configured FROM public.mindmax_installation WHERE singleton FOR UPDATE`).Scan(&configured); err != nil {
		return "", err
	}
	if configured {
		return "", ErrConfigured
	}
	sum := sha256.Sum256([]byte(key))
	if _, err = tx.Exec(ctx, `UPDATE public.mindmax_installation SET setup_key_hash=$1,setup_key_expires_at=CURRENT_TIMESTAMP+INTERVAL '24 hours' WHERE singleton`, sum[:]); err != nil {
		return "", err
	}
	if err = tx.Commit(ctx); err != nil {
		return "", err
	}
	return key, nil
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.secure {
		w.Header().Set("Strict-Transport-Security", "max-age=31536000")
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if !h.hosts[r.Host] {
		fail(w, 403, "Use the configured Mindmax address.")
		return
	}
	path := r.URL.Path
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
		origin := r.Header.Get("Origin")
		if !h.origins[origin] || (r.Header.Get("Sec-Fetch-Site") != "" && r.Header.Get("Sec-Fetch-Site") != "same-origin" && r.Header.Get("Sec-Fetch-Site") != "none") {
			fail(w, 403, "Reload Mindmax at its configured address and try again.")
			return
		}
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/json" {
			fail(w, 415, "Send application/json.")
			return
		}
	}
	if h.pool == nil {
		fail(w, 503, "Account service is unavailable. Try again shortly.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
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
			if _, err = h.pool.Exec(ctx, `DELETE FROM public.mindmax_sessions WHERE token_hash=$1`, sum[:]); err != nil {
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
	if err := h.pool.QueryRow(ctx, `SELECT configured FROM public.mindmax_installation WHERE singleton`).Scan(&configured); err != nil {
		return s, err
	}
	s.SetupRequired = !configured
	cookie, err := r.Cookie(cookieName)
	if err != nil || len(cookie.Value) != 43 {
		return s, nil
	}
	sum := sha256.Sum256([]byte(cookie.Value))
	u := &User{}
	ws := &Workspace{}
	err = h.pool.QueryRow(ctx, `SELECT u.id,u.name,u.email,w.id,w.name FROM public.mindmax_sessions s JOIN public.mindmax_users u ON u.id=s.user_id JOIN public.mindmax_workspaces w ON w.id=s.workspace_id JOIN public.mindmax_memberships m ON m.user_id=s.user_id AND m.workspace_id=s.workspace_id WHERE s.token_hash=$1 AND s.expires_at>CURRENT_TIMESTAMP`, sum[:]).Scan(&u.ID, &u.Name, &u.Email, &ws.ID, &ws.Name)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	s.User = u
	s.Workspace = ws
	return s, nil
}

type credentials struct {
	SetupKey      string `json:"setupKey"`
	Name          string `json:"name"`
	Email         string `json:"email"`
	Password      string `json:"password"`
	WorkspaceName string `json:"workspaceName"`
}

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
		message := "Email or password is incorrect."
		if setup {
			message = "Setup key is incorrect. Generate a new key on the server if needed."
		}
		fail(w, 401, message)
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
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return State{}, "", err
	}
	defer tx.Rollback(ctx)
	var configured bool
	var keyHash []byte
	var keyValid bool
	if err = tx.QueryRow(ctx, `SELECT configured,setup_key_hash,COALESCE(setup_key_expires_at>CURRENT_TIMESTAMP,false) FROM public.mindmax_installation WHERE singleton FOR UPDATE`).Scan(&configured, &keyHash, &keyValid); err != nil {
		return State{}, "", err
	}
	if configured {
		return State{}, "", ErrConfigured
	}
	sum := sha256.Sum256([]byte(in.SetupKey))
	if subtle.ConstantTimeCompare(sum[:], keyHash) != 1 || len(in.SetupKey) != 64 || !keyValid {
		return State{}, "", errCredentials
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
	if _, err = tx.Exec(ctx, `INSERT INTO public.mindmax_users(id,name,email,password_salt,password_hash) VALUES($1,$2,$3,$4,$5)`, userID, in.Name, in.Email, salt, hash); err != nil {
		return State{}, "", err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO public.mindmax_workspaces(id,name) VALUES($1,$2)`, workspaceID, in.WorkspaceName); err != nil {
		return State{}, "", err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO public.mindmax_memberships(user_id,workspace_id,role) VALUES($1,$2,'owner')`, userID, workspaceID); err != nil {
		return State{}, "", err
	}
	if _, err = tx.Exec(ctx, `UPDATE public.mindmax_installation SET configured=true,setup_key_hash=NULL,setup_key_expires_at=NULL WHERE singleton`); err != nil {
		return State{}, "", err
	}
	token, err := createSession(ctx, tx, userID, workspaceID)
	if err != nil {
		return State{}, "", err
	}
	if err = tx.Commit(ctx); err != nil {
		return State{}, "", err
	}
	return State{User: &User{userID, in.Name, in.Email}, Workspace: &Workspace{workspaceID, in.WorkspaceName}}, token, nil
}
func (h *Handler) login(ctx context.Context, in credentials) (State, string, error) {
	var salt, hash []byte
	var iterations int
	u := &User{}
	ws := &Workspace{}
	err := h.pool.QueryRow(ctx, `SELECT u.id,u.name,u.email,u.password_salt,u.password_hash,u.password_iterations,w.id,w.name FROM public.mindmax_users u JOIN public.mindmax_memberships m ON m.user_id=u.id JOIN public.mindmax_workspaces w ON w.id=m.workspace_id WHERE u.email=$1`, in.Email).Scan(&u.ID, &u.Name, &u.Email, &salt, &hash, &iterations, &ws.ID, &ws.Name)
	if errors.Is(err, pgx.ErrNoRows) {
		checkPassword(in.Password, make([]byte, 16), make([]byte, 32))
		return State{}, "", errCredentials
	}
	if err != nil {
		return State{}, "", err
	}
	if !checkPasswordIterations(in.Password, salt, hash, iterations) {
		return State{}, "", errCredentials
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return State{}, "", err
	}
	defer tx.Rollback(ctx)
	token, err := createSession(ctx, tx, u.ID, ws.ID)
	if err != nil {
		return State{}, "", err
	}
	if err = tx.Commit(ctx); err != nil {
		return State{}, "", err
	}
	return State{User: u, Workspace: ws}, token, nil
}
func createSession(ctx context.Context, tx pgx.Tx, userID, workspaceID string) (string, error) {
	token, err := randomToken()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(token))
	// Each successful login reclaims at most 100 expired sessions, and a user has at most 20 active sessions.
	if _, err = tx.Exec(ctx, `DELETE FROM public.mindmax_sessions WHERE token_hash IN (SELECT token_hash FROM public.mindmax_sessions WHERE expires_at<=CURRENT_TIMESTAMP ORDER BY expires_at LIMIT 100)`); err != nil {
		return "", err
	}
	// Serialize per-user session insertion across application processes.
	if _, err = tx.Exec(ctx, `SELECT id FROM public.mindmax_users WHERE id=$1 FOR UPDATE`, userID); err != nil {
		return "", err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM public.mindmax_sessions WHERE token_hash IN (SELECT token_hash FROM public.mindmax_sessions WHERE user_id=$1 ORDER BY expires_at DESC OFFSET 19)`, userID); err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, `INSERT INTO public.mindmax_sessions(token_hash,user_id,workspace_id,expires_at) VALUES($1,$2,$3,CURRENT_TIMESTAMP+INTERVAL '7 days')`, sum[:], userID, workspaceID)
	return token, err
}
func (h *Handler) allowAttempt(ctx context.Context, action string) (bool, error) {
	var attempts int
	err := h.pool.QueryRow(ctx, `INSERT INTO public.mindmax_auth_limits(action,window_start,attempts) VALUES($1,CURRENT_TIMESTAMP,1) ON CONFLICT(action) DO UPDATE SET attempts=CASE WHEN public.mindmax_auth_limits.window_start<=CURRENT_TIMESTAMP-INTERVAL '1 minute' THEN 1 ELSE LEAST(public.mindmax_auth_limits.attempts+1,1000) END, window_start=CASE WHEN public.mindmax_auth_limits.window_start<=CURRENT_TIMESTAMP-INTERVAL '1 minute' THEN CURRENT_TIMESTAMP ELSE public.mindmax_auth_limits.window_start END RETURNING attempts`, action).Scan(&attempts)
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
