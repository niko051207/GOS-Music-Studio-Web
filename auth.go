package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/mail"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/bcrypt"
)

// Register, login, logout, session, dan akun admin. Lihat docs/DESAIN.md bagian 6.

const (
	sessionCookie  = "session"
	sessionTTL     = 24 * time.Hour
	minPasswordLen = 8
	maxPasswordLen = 72 // bcrypt hanya memakai 72 byte pertama

	msgWrongLogin = "Email atau password salah."
	msgEmailTaken = "Email sudah terdaftar."
)

var errWrongLogin = errors.New("wrong email or password")

func (a *App) registerAuthRoutes(mux *http.ServeMux) {
	// Satu limiter untuk login web dan API, supaya batasnya tidak bisa digandakan.
	loginLimit := newLimiter(5, time.Minute)

	mux.HandleFunc("GET /register", showForm("register"))
	mux.HandleFunc("POST /register", rateLimit(10, time.Minute, a.register))
	mux.HandleFunc("GET /login", showForm("login"))
	mux.HandleFunc("POST /login", loginLimit.wrap(a.login))
	mux.HandleFunc("POST /logout", a.logout)
	mux.HandleFunc("POST /api/login", loginLimit.wrap(a.apiLogin))
}

type authForm struct {
	Name, Email, Error string
}

func showForm(page string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if currentUser(r) != nil {
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		render(w, r, page, authForm{})
	}
}

func (a *App) register(w http.ResponseWriter, r *http.Request) {
	form := authForm{
		Name:  strings.TrimSpace(r.FormValue("name")),
		Email: normalizeEmail(r.FormValue("email")),
	}
	password := r.FormValue("password")

	if msg := validateRegister(form.Name, form.Email, password); msg != "" {
		form.Error = msg
		renderStatus(w, r, http.StatusBadRequest, "register", form)
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		serverError(w, r, err)
		return
	}

	// Role tidak diambil dari form: register selalu membuat customer.
	res, err := a.db.ExecContext(r.Context(),
		"INSERT INTO users (name, email, password_hash, role) VALUES (?, ?, ?, 'customer')",
		form.Name, form.Email, hash)
	if isDuplicate(err) {
		form.Error = msgEmailTaken
		renderStatus(w, r, http.StatusConflict, "register", form)
		return
	}
	if err != nil {
		serverError(w, r, err)
		return
	}

	userID, err := res.LastInsertId()
	if err != nil {
		serverError(w, r, err)
		return
	}
	a.startSession(w, r, int(userID))
}

func (a *App) login(w http.ResponseWriter, r *http.Request) {
	form := authForm{Email: normalizeEmail(r.FormValue("email"))}

	user, err := a.authenticate(r.Context(), form.Email, r.FormValue("password"))
	if errors.Is(err, errWrongLogin) {
		form.Error = msgWrongLogin
		renderStatus(w, r, http.StatusUnauthorized, "login", form)
		return
	}
	if err != nil {
		serverError(w, r, err)
		return
	}
	a.startSession(w, r, user.ID)
}

// startSession membuat session baru, menyimpannya di cookie, lalu kembali ke halaman awal.
func (a *App) startSession(w http.ResponseWriter, r *http.Request, userID int) {
	token, expires, err := a.createSession(r.Context(), userID)
	if err != nil {
		serverError(w, r, err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		HttpOnly: true,
		Secure:   r.TLS != nil,
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *App) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		_, err := a.db.ExecContext(r.Context(), "DELETE FROM sessions WHERE token_hash = ?", hashToken(c.Value))
		if err != nil {
			serverError(w, r, err)
			return
		}
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Path: "/", MaxAge: -1, HttpOnly: true})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *App) apiLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := readJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	user, err := a.authenticate(r.Context(), normalizeEmail(in.Email), in.Password)
	if errors.Is(err, errWrongLogin) {
		writeError(w, http.StatusUnauthorized, msgWrongLogin)
		return
	}
	if err != nil {
		serverError(w, r, err)
		return
	}

	token, expires, err := a.createSession(r.Context(), user.ID)
	if err != nil {
		serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": token, "expires_at": expires})
}

// authenticate mengembalikan errWrongLogin untuk email tidak terdaftar maupun password salah,
// supaya penyerang tidak bisa menebak email mana yang terdaftar.
func (a *App) authenticate(ctx context.Context, email, password string) (*User, error) {
	var u User
	var hash []byte
	err := a.db.QueryRowContext(ctx,
		"SELECT id, name, email, role, password_hash FROM users WHERE email = ?", email,
	).Scan(&u.ID, &u.Name, &u.Email, &u.Role, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		// Tetap menjalankan bcrypt agar waktu respons sama dengan email yang terdaftar.
		bcrypt.CompareHashAndPassword(dummyHash(), []byte(password))
		return nil, errWrongLogin
	}
	if err != nil {
		return nil, err
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(password)) != nil {
		return nil, errWrongLogin
	}
	return &u, nil
}

var dummyHash = sync.OnceValue(func() []byte {
	hash, _ := bcrypt.GenerateFromPassword([]byte("dummy-password"), bcrypt.DefaultCost)
	return hash
})

// createSession membuat token acak. Database hanya menyimpan hash-nya,
// jadi isi tabel sessions yang bocor tidak bisa dipakai untuk login.
func (a *App) createSession(ctx context.Context, userID int) (string, time.Time, error) {
	if _, err := a.db.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at < ?", time.Now()); err != nil {
		return "", time.Time{}, err
	}

	token := rand.Text()
	expires := time.Now().Add(sessionTTL)
	_, err := a.db.ExecContext(ctx,
		"INSERT INTO sessions (token_hash, user_id, expires_at) VALUES (?, ?, ?)",
		hashToken(token), userID, expires)
	return token, expires, err
}

// userByToken mengembalikan user pemilik session yang masih berlaku, atau nil.
func (a *App) userByToken(ctx context.Context, token string) (*User, error) {
	var u User
	err := a.db.QueryRowContext(ctx, `
		SELECT u.id, u.name, u.email, u.role
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = ? AND s.expires_at > ?`,
		hashToken(token), time.Now(),
	).Scan(&u.ID, &u.Name, &u.Email, &u.Role)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// ensureAdmin membuat akun admin dari ADMIN_EMAIL dan ADMIN_PASSWORD kalau belum ada.
// Akun yang sudah ada tidak diubah.
func (a *App) ensureAdmin(ctx context.Context) error {
	email := normalizeEmail(os.Getenv("ADMIN_EMAIL"))
	password := os.Getenv("ADMIN_PASSWORD")
	if email == "" || password == "" {
		log.Print("ADMIN_EMAIL atau ADMIN_PASSWORD kosong, akun admin tidak dibuat")
		return nil
	}
	if msg := validateRegister("Admin", email, password); msg != "" {
		return fmt.Errorf("akun admin: %s", msg)
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	_, err = a.db.ExecContext(ctx, `
		INSERT INTO users (name, email, password_hash, role) VALUES ('Admin', ?, ?, 'admin')
		ON DUPLICATE KEY UPDATE id = id`,
		email, hash)
	return err
}

// validateRegister mengembalikan pesan untuk user, atau "" kalau input valid.
func validateRegister(name, email, password string) string {
	switch {
	case name == "" || utf8.RuneCountInString(name) > 100:
		return "Nama wajib diisi, maksimal 100 karakter."
	case !utf8.ValidString(name):
		return "Nama berisi karakter yang tidak valid."
	case !validEmail(email):
		return "Format email tidak valid."
	case len(password) < minPasswordLen:
		return fmt.Sprintf("Password minimal %d karakter.", minPasswordLen)
	case len(password) > maxPasswordLen:
		return fmt.Sprintf("Password maksimal %d karakter.", maxPasswordLen)
	}
	return ""
}

func validEmail(email string) bool {
	if len(email) > 150 {
		return false
	}
	addr, err := mail.ParseAddress(email)
	return err == nil && addr.Address == email
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func isDuplicate(err error) bool {
	var mysqlErr *mysql.MySQLError
	return errors.As(err, &mysqlErr) && mysqlErr.Number == 1062
}
