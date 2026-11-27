package identity

// People (P2.4): the installation's administrator adds accounts, each with its own personal workspace, and
// hands each person a one-time password that must be changed at first sign-in. Removing a person ends
// their sessions and their shares; their notes stay in the database.

import (
	"context"
	"crypto/rand"
	"errors"
	"math/big"
	"net/http"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Person is an account as the administrator sees it.
type Person struct {
	ID                 string     `json:"id"`
	Name               string     `json:"name"`
	Email              string     `json:"email"`
	Admin              bool       `json:"admin"`
	MustChangePassword bool       `json:"mustChangePassword"`
	DisabledAt         *time.Time `json:"disabledAt"`
	CreatedAt          time.Time  `json:"createdAt"`
}

// Contact is what any signed-in person may see of another active account, to share a note with them.
type Contact struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

// oneTimePassword is 20 characters from an unambiguous alphabet (about 100 bits).
func oneTimePassword() (string, error) {
	const alphabet = "abcdefghjkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	var sb strings.Builder
	for i := 0; i < 20; i++ {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			return "", err
		}
		sb.WriteByte(alphabet[n.Int64()])
	}
	return sb.String(), nil
}

func (h *Handler) people(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		if !h.mutationGuard(w, r) {
			return
		}
	}
	if h.pool == nil {
		unavailable(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	state, err := h.state(ctx, r)
	if err != nil {
		unavailable(w)
		return
	}
	if state.User == nil {
		fail(w, 401, "Your session has expired. Sign in again.")
		return
	}
	me := state.User
	path := r.URL.Path
	switch {
	case path == "/api/v1/password" && r.Method == http.MethodPost:
		h.changePassword(ctx, w, r, me)
		return
	case me.MustChangePassword:
		fail(w, 403, "Choose a new password to continue.")
		return
	case path == "/api/v1/people/directory" && r.Method == http.MethodGet:
		rows, err := h.pool.Query(ctx, `SELECT id,name,email FROM public.mindmax_users WHERE disabled_at IS NULL AND id<>$1 ORDER BY lower(name), id LIMIT 500`, me.ID)
		if err != nil {
			unavailable(w)
			return
		}
		defer rows.Close()
		out := []Contact{}
		for rows.Next() {
			var c Contact
			if rows.Scan(&c.ID, &c.Name, &c.Email) == nil {
				out = append(out, c)
			}
		}
		respond(w, 200, map[string]any{"people": out})
		return
	case !me.Admin:
		fail(w, 403, "Only the administrator can manage people.")
		return
	case path == "/api/v1/people" && r.Method == http.MethodGet:
		rows, err := h.pool.Query(ctx, `SELECT id,name,email,admin,must_change_password,disabled_at,created_at FROM public.mindmax_users ORDER BY created_at, id`)
		if err != nil {
			unavailable(w)
			return
		}
		defer rows.Close()
		out := []Person{}
		for rows.Next() {
			var p Person
			if rows.Scan(&p.ID, &p.Name, &p.Email, &p.Admin, &p.MustChangePassword, &p.DisabledAt, &p.CreatedAt) == nil {
				out = append(out, p)
			}
		}
		respond(w, 200, map[string]any{"people": out})
	case path == "/api/v1/people" && r.Method == http.MethodPost:
		var in struct {
			Name  string `json:"name"`
			Email string `json:"email"`
		}
		if !decode(w, r, &in) {
			return
		}
		in.Name, in.Email = strings.TrimSpace(in.Name), strings.ToLower(strings.TrimSpace(in.Email))
		if addr, err := mail.ParseAddress(in.Email); err != nil || addr.Address != in.Email || len(in.Email) > 254 || !utf8.ValidString(in.Email) {
			fail(w, 422, "Enter a valid email address.")
			return
		}
		if !validName(in.Name) {
			fail(w, 422, "Enter a name of up to 100 characters.")
			return
		}
		p, password, err := h.addPerson(ctx, in.Name, in.Email)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			fail(w, 409, "An account with this email already exists.")
			return
		}
		if err != nil {
			unavailable(w)
			return
		}
		respond(w, 201, map[string]any{"person": p, "oneTimePassword": password})
	case strings.HasPrefix(path, "/api/v1/people/") && r.Method == http.MethodPost:
		rest := strings.Split(strings.TrimPrefix(path, "/api/v1/people/"), "/")
		if len(rest) != 2 || (rest[1] != "reset" && rest[1] != "remove") {
			fail(w, 404, "Not found.")
			return
		}
		var in struct{}
		if !decode(w, r, &in) {
			return
		}
		if rest[0] == me.ID {
			fail(w, 422, "You cannot reset or remove your own account here.")
			return
		}
		password, err := h.changePerson(ctx, rest[0], rest[1])
		if errors.Is(err, pgx.ErrNoRows) {
			fail(w, 404, "That person was not found.")
			return
		}
		if err != nil {
			unavailable(w)
			return
		}
		if rest[1] == "reset" {
			respond(w, 200, map[string]any{"oneTimePassword": password})
		} else {
			respond(w, 200, map[string]bool{"ok": true})
		}
	default:
		fail(w, 405, "Method not allowed.")
	}
}

func (h *Handler) addPerson(ctx context.Context, name, email string) (Person, string, error) {
	password, err := oneTimePassword()
	if err != nil {
		return Person{}, "", err
	}
	salt, hash, err := hashPassword(password)
	if err != nil {
		return Person{}, "", err
	}
	userID, err := randomToken()
	if err != nil {
		return Person{}, "", err
	}
	workspaceID, err := randomToken()
	if err != nil {
		return Person{}, "", err
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return Person{}, "", err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	p := Person{ID: userID, Name: name, Email: email, MustChangePassword: true}
	if err = tx.QueryRow(ctx, `INSERT INTO public.mindmax_users(id,name,email,password_salt,password_hash,must_change_password) VALUES($1,$2,$3,$4,$5,true) RETURNING created_at`, userID, name, email, salt, hash).Scan(&p.CreatedAt); err != nil {
		return Person{}, "", err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO public.mindmax_workspaces(id,name) VALUES($1,$2)`, workspaceID, truncateName(name+"'s notes")); err != nil {
		return Person{}, "", err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO public.mindmax_memberships(user_id,workspace_id,role) VALUES($1,$2,'owner')`, userID, workspaceID); err != nil {
		return Person{}, "", err
	}
	return p, password, tx.Commit(ctx)
}

func truncateName(s string) string {
	if r := []rune(s); len(r) > 100 {
		return string(r[:100])
	}
	return s
}

// changePerson resets a password (returning the new one-time password) or removes access. Either way the
// person's sessions end; removal also revokes every share they made or received.
func (h *Handler) changePerson(ctx context.Context, id, action string) (string, error) {
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	var exists string
	if err = tx.QueryRow(ctx, `SELECT id FROM public.mindmax_users WHERE id=$1 AND NOT admin FOR UPDATE`, id).Scan(&exists); err != nil {
		return "", err
	}
	password := ""
	if action == "reset" {
		if password, err = oneTimePassword(); err != nil {
			return "", err
		}
		salt, hash, err := hashPassword(password)
		if err != nil {
			return "", err
		}
		if _, err = tx.Exec(ctx, `UPDATE public.mindmax_users SET password_salt=$2,password_hash=$3,password_iterations=600000,must_change_password=true,disabled_at=NULL WHERE id=$1`, id, salt, hash); err != nil {
			return "", err
		}
	} else {
		if _, err = tx.Exec(ctx, `UPDATE public.mindmax_users SET disabled_at=CURRENT_TIMESTAMP WHERE id=$1`, id); err != nil {
			return "", err
		}
		if _, err = tx.Exec(ctx, `UPDATE public.mindmax_shares SET revoked_at=CURRENT_TIMESTAMP WHERE revoked_at IS NULL AND (owner_id=$1 OR recipient_id=$1)`, id); err != nil {
			return "", err
		}
	}
	if _, err = tx.Exec(ctx, `DELETE FROM public.mindmax_sessions WHERE user_id=$1`, id); err != nil {
		return "", err
	}
	return password, tx.Commit(ctx)
}

// changePassword checks the current password, stores the new one, clears the one-time flag and ends
// every other session of the account.
func (h *Handler) changePassword(ctx context.Context, w http.ResponseWriter, r *http.Request, me *User) {
	var in struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !validPassword(in.NewPassword) {
		fail(w, 422, "Use a new password with 15 to 128 characters.")
		return
	}
	if in.NewPassword == in.CurrentPassword {
		fail(w, 422, "Choose a password different from the current one.")
		return
	}
	allowed, err := h.allowAttempt(ctx, "login")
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
	var salt, hash []byte
	var iterations int
	if err := h.pool.QueryRow(ctx, `SELECT password_salt,password_hash,password_iterations FROM public.mindmax_users WHERE id=$1`, me.ID).Scan(&salt, &hash, &iterations); err != nil {
		unavailable(w)
		return
	}
	if !checkPasswordIterations(in.CurrentPassword, salt, hash, iterations) {
		fail(w, 401, "The current password is incorrect.")
		return
	}
	newSalt, newHash, err := hashPassword(in.NewPassword)
	if err != nil {
		unavailable(w)
		return
	}
	cookie, _ := r.Cookie(cookieName)
	keep := []byte{}
	if cookie != nil {
		sum := sumToken(cookie.Value)
		keep = sum[:]
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		unavailable(w)
		return
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if _, err = tx.Exec(ctx, `UPDATE public.mindmax_users SET password_salt=$2,password_hash=$3,password_iterations=600000,must_change_password=false WHERE id=$1`, me.ID, newSalt, newHash); err != nil {
		unavailable(w)
		return
	}
	if _, err = tx.Exec(ctx, `DELETE FROM public.mindmax_sessions WHERE user_id=$1 AND token_hash<>$2`, me.ID, keep); err != nil {
		unavailable(w)
		return
	}
	if err = tx.Commit(ctx); err != nil {
		unavailable(w)
		return
	}
	state, err := h.state(ctx, r)
	if err != nil {
		unavailable(w)
		return
	}
	respond(w, 200, state)
}

// ErrNoAccount is returned by ResetPassword for an address with no account.
var ErrNoAccount = errors.New("no account with that email address")

// ResetPassword gives any account, an administrator included, a new one-time password and ends its sessions; the
// person must choose a new password at the next sign-in. It is the recovery path for someone with access to the
// server (`mindmax reset-password`), for example when the only administrator has lost their password.
func ResetPassword(ctx context.Context, pool *pgxpool.Pool, email string) (string, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	var id string
	err = tx.QueryRow(ctx, `SELECT id FROM public.mindmax_users WHERE lower(email)=lower($1) FOR UPDATE`, strings.TrimSpace(email)).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNoAccount
	}
	if err != nil {
		return "", err
	}
	password, err := oneTimePassword()
	if err != nil {
		return "", err
	}
	salt, hash, err := hashPassword(password)
	if err != nil {
		return "", err
	}
	if _, err = tx.Exec(ctx, `UPDATE public.mindmax_users SET password_salt=$2,password_hash=$3,password_iterations=600000,must_change_password=true,disabled_at=NULL WHERE id=$1`, id, salt, hash); err != nil {
		return "", err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM public.mindmax_sessions WHERE user_id=$1`, id); err != nil {
		return "", err
	}
	return password, tx.Commit(ctx)
}
