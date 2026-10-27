package webauth

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/krewire/auth/pkg/identity"
)

// PendingChallenge holds state for a user awaiting 2FA completion.
type PendingChallenge struct {
	UserID    string
	ReturnTo  string
	ExpiresAt time.Time
}

// Config configures the webauth HTTP handler.
type Config struct {
	BrandName       string
	DefaultTenantID string
	UserStore       identity.UserStore
	SessionStore    identity.SessionStore
	ResetTokenStore identity.ResetTokenStore
	CookieName      string
	CookieSecure    bool
	SessionDuration time.Duration
	LoginRedirect   string
	EmailSender     func(toEmail, subject, body string) error
}

// Handler handles all authentication web flows and endpoints.
type Handler struct {
	brandName       string
	defaultTenantID string
	userStore       identity.UserStore
	sessionStore    identity.SessionStore
	resetTokenStore identity.ResetTokenStore
	cookieName      string
	cookieSecure    bool
	sessionDuration time.Duration
	loginRedirect   string
	emailSender     func(toEmail, subject, body string) error

	mu         sync.RWMutex
	pending2FA map[string]*PendingChallenge
}

// NewHandler creates a new web authentication handler.
func NewHandler(cfg Config) *Handler {
	if cfg.BrandName == "" {
		cfg.BrandName = "Krewire"
	}
	if cfg.DefaultTenantID == "" {
		cfg.DefaultTenantID = "ten_default"
	}
	if cfg.CookieName == "" {
		cfg.CookieName = "krewire_session"
	}
	if cfg.SessionDuration <= 0 {
		cfg.SessionDuration = 7 * 24 * time.Hour // 7 days
	}
	if cfg.LoginRedirect == "" {
		cfg.LoginRedirect = "/dashboard"
	}

	return &Handler{
		brandName:       cfg.BrandName,
		defaultTenantID: cfg.DefaultTenantID,
		userStore:       cfg.UserStore,
		sessionStore:    cfg.SessionStore,
		resetTokenStore: cfg.ResetTokenStore,
		cookieName:      cfg.CookieName,
		cookieSecure:    cfg.CookieSecure,
		sessionDuration: cfg.SessionDuration,
		loginRedirect:   cfg.LoginRedirect,
		emailSender:     cfg.EmailSender,
		pending2FA:      make(map[string]*PendingChallenge),
	}
}

// RegisterRoutes mounts all authentication routes onto an http.ServeMux or Router.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /login", h.handleLoginView)
	mux.HandleFunc("POST /login", h.handleLoginSubmit)
	mux.HandleFunc("GET /register", h.handleRegisterView)
	mux.HandleFunc("POST /register", h.handleRegisterSubmit)
	mux.HandleFunc("GET /forgot-password", h.handleForgotPasswordView)
	mux.HandleFunc("POST /forgot-password", h.handleForgotPasswordSubmit)
	mux.HandleFunc("GET /reset-password", h.handleResetPasswordView)
	mux.HandleFunc("POST /reset-password", h.handleResetPasswordSubmit)
	mux.HandleFunc("GET /2fa/challenge", h.handle2FAChallengeView)
	mux.HandleFunc("POST /2fa/challenge", h.handle2FAChallengeSubmit)
	mux.HandleFunc("GET /2fa/setup", h.handle2FASetupView)
	mux.HandleFunc("POST /2fa/setup", h.handle2FASetupSubmit)
	mux.HandleFunc("GET /logout", h.handleLogout)
	mux.HandleFunc("POST /logout", h.handleLogout)
}

func (h *Handler) setSessionCookie(w http.ResponseWriter, sessionID string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     h.cookieName,
		Value:    sessionID,
		Path:     "/",
		Expires:  expires,
		HttpOnly: true,
		Secure:   h.cookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (h *Handler) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     h.cookieName,
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   h.cookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

// --- 1. Login Handlers ---

func (h *Handler) handleLoginView(w http.ResponseWriter, r *http.Request) {
	data := PageData{
		Title:          "Masuk",
		BrandName:      h.brandName,
		ReturnTo:       r.URL.Query().Get("return_to"),
		SuccessMessage: "",
	}

	if r.URL.Query().Get("registered") == "1" {
		data.SuccessMessage = "Pendaftaran akun berhasil! Silakan masuk dengan email dan password Anda."
	}
	if r.URL.Query().Get("reset") == "1" {
		data.SuccessMessage = "Password berhasil diubah. Silakan masuk dengan password baru Anda."
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = tmplLogin.Execute(w, data)
}

func (h *Handler) handleLoginSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	email := strings.TrimSpace(r.FormValue("email"))
	password := r.FormValue("password")
	returnTo := r.FormValue("return_to")

	fail := func(msg string) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusUnauthorized)
		_ = tmplLogin.Execute(w, PageData{
			Title:        "Masuk",
			BrandName:    h.brandName,
			Email:        email,
			ReturnTo:     returnTo,
			ErrorMessage: msg,
		})
	}

	if email == "" || password == "" {
		fail("Email dan password wajib diisi.")
		return
	}

	user, err := h.userStore.GetUserByEmail(r.Context(), email)
	if err != nil {
		fail("Email atau password yang Anda masukkan salah.")
		return
	}

	if user.Status == "suspended" {
		fail("Akun Anda sedang dinonaktifkan. Hubungi administrator.")
		return
	}

	valid, err := identity.VerifyPassword(password, user.PasswordHash)
	if err != nil || !valid {
		fail("Email atau password yang Anda masukkan salah.")
		return
	}

	// If 2FA enabled, redirect to challenge
	if user.MFAEnabled {
		challengeToken := makeToken()
		h.mu.Lock()
		h.pending2FA[challengeToken] = &PendingChallenge{
			UserID:    user.ID,
			ReturnTo:  returnTo,
			ExpiresAt: time.Now().UTC().Add(5 * time.Minute),
		}
		h.mu.Unlock()

		http.Redirect(w, r, "/2fa/challenge?token="+challengeToken, http.StatusSeeOther)
		return
	}

	// Complete login
	h.completeLogin(w, r, user, returnTo)
}

func (h *Handler) completeLogin(w http.ResponseWriter, r *http.Request, user *identity.User, returnTo string) {
	expiresAt := time.Now().UTC().Add(h.sessionDuration)
	session := &identity.Session{
		ID:        identity.NewSessionID(),
		UserID:    user.ID,
		TenantID:  user.TenantID,
		Roles:     user.Roles,
		ExpiresAt: expiresAt,
		IPAddress: r.RemoteAddr,
		UserAgent: r.UserAgent(),
	}

	_ = h.sessionStore.Create(r.Context(), session)
	h.setSessionCookie(w, session.ID, expiresAt)

	target := h.loginRedirect
	if returnTo != "" && strings.HasPrefix(returnTo, "/") && !strings.HasPrefix(returnTo, "//") {
		target = returnTo
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// --- 2. Register Handlers ---

func (h *Handler) handleRegisterView(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = tmplRegister.Execute(w, PageData{
		Title:     "Daftar Akun",
		BrandName: h.brandName,
	})
}

func (h *Handler) handleRegisterSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	name := strings.TrimSpace(r.FormValue("name"))
	email := strings.TrimSpace(r.FormValue("email"))
	password := r.FormValue("password")
	passwordConfirm := r.FormValue("password_confirm")

	fail := func(msg string) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusBadRequest)
		_ = tmplRegister.Execute(w, PageData{
			Title:        "Daftar Akun",
			BrandName:    h.brandName,
			Email:        email,
			ErrorMessage: msg,
		})
	}

	if name == "" || email == "" || password == "" {
		fail("Semua kolom formulir wajib diisi.")
		return
	}

	if len(password) < 8 {
		fail("Password minimal 8 karakter.")
		return
	}

	if password != passwordConfirm {
		fail("Konfirmasi password tidak cocok.")
		return
	}

	hash, err := identity.HashPassword(password)
	if err != nil {
		fail("Gagal memproses keamanan password.")
		return
	}

	user := &identity.User{
		TenantID:     h.defaultTenantID,
		Email:        email,
		Name:         name,
		PasswordHash: hash,
		Roles:        []string{"developer"},
		Status:       "active",
	}

	if err := h.userStore.CreateUser(r.Context(), user); err != nil {
		if err == identity.ErrUserAlreadyExists {
			fail("Alamat email ini sudah terdaftar. Silakan masuk.")
		} else {
			fail("Terjadi kesalahan saat mendaftar. Silakan coba lagi.")
		}
		return
	}

	http.Redirect(w, r, "/login?registered=1", http.StatusSeeOther)
}

// --- 3. Forgot & Reset Password Handlers ---

func (h *Handler) handleForgotPasswordView(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = tmplForgotPassword.Execute(w, PageData{
		Title:     "Lupa Password",
		BrandName: h.brandName,
	})
}

func (h *Handler) handleForgotPasswordSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	email := strings.TrimSpace(r.FormValue("email"))
	if email == "" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = tmplForgotPassword.Execute(w, PageData{
			Title:        "Lupa Password",
			BrandName:    h.brandName,
			ErrorMessage: "Silakan masukkan alamat email Anda.",
		})
		return
	}

	// Always respond with success message to prevent user enumeration attacks
	user, err := h.userStore.GetUserByEmail(r.Context(), email)
	if err == nil && user != nil {
		token, tokenErr := h.resetTokenStore.CreateToken(r.Context(), user.ID, user.Email, 30*time.Minute)
		if tokenErr == nil && h.emailSender != nil {
			resetURL := fmt.Sprintf("/reset-password?token=%s", url.QueryEscape(token))
			subject := fmt.Sprintf("[%s] Petunjuk Reset Password", h.brandName)
			body := fmt.Sprintf("Halo %s,\n\nKami menerima permintaan untuk mereset password akun Anda di %s.\nSilakan klik tautan berikut untuk membuat password baru:\n\n%s\n\nTautan ini hanya berlaku selama 30 menit.\nJika Anda tidak merasa meminta reset password, abaikan email ini.", user.Name, h.brandName, resetURL)
			_ = h.emailSender(user.Email, subject, body)
		}
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = tmplForgotPassword.Execute(w, PageData{
		Title:          "Lupa Password",
		BrandName:      h.brandName,
		Email:          email,
		SuccessMessage: "Jika email Anda terdaftar, kami telah mengirimkan instruksi untuk menyetel ulang password.",
	})
}

func (h *Handler) handleResetPasswordView(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" {
		http.Redirect(w, r, "/forgot-password", http.StatusSeeOther)
		return
	}

	_, err := h.resetTokenStore.VerifyToken(r.Context(), token)
	if err != nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = tmplForgotPassword.Execute(w, PageData{
			Title:        "Lupa Password",
			BrandName:    h.brandName,
			ErrorMessage: "Tautan reset password sudah kadaluarsa atau tidak valid. Silakan ajukan permohonan baru.",
		})
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = tmplResetPassword.Execute(w, PageData{
		Title:     "Setel Ulang Password",
		BrandName: h.brandName,
		Token:     token,
	})
}

func (h *Handler) handleResetPasswordSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	token := r.FormValue("token")
	password := r.FormValue("password")
	passwordConfirm := r.FormValue("password_confirm")

	fail := func(msg string) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusBadRequest)
		_ = tmplResetPassword.Execute(w, PageData{
			Title:        "Setel Ulang Password",
			BrandName:    h.brandName,
			Token:        token,
			ErrorMessage: msg,
		})
	}

	if len(password) < 8 {
		fail("Password baru minimal 8 karakter.")
		return
	}

	if password != passwordConfirm {
		fail("Konfirmasi password baru tidak cocok.")
		return
	}

	tokRecord, err := h.resetTokenStore.ConsumeToken(r.Context(), token)
	if err != nil {
		fail("Tautan reset password sudah kadaluarsa atau telah digunakan.")
		return
	}

	newHash, err := identity.HashPassword(password)
	if err != nil {
		fail("Gagal memproses keamanan password.")
		return
	}

	if err := h.userStore.UpdatePassword(r.Context(), tokRecord.UserID, newHash); err != nil {
		fail("Gagal memperbarui password di sistem.")
		return
	}

	// Security: invalidate all prior sessions for this user upon password reset
	_ = h.sessionStore.DeleteUserSessions(r.Context(), tokRecord.UserID)

	http.Redirect(w, r, "/login?reset=1", http.StatusSeeOther)
}

// --- 4. 2FA Challenge & Setup Handlers ---

func (h *Handler) handle2FAChallengeView(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	returnTo := r.URL.Query().Get("return_to")

	h.mu.RLock()
	challenge, ok := h.pending2FA[token]
	h.mu.RUnlock()

	if !ok || time.Now().UTC().After(challenge.ExpiresAt) {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = tmpl2FAChallenge.Execute(w, PageData{
		Title:     "Verifikasi 2FA",
		BrandName: h.brandName,
		Token:     token,
		ReturnTo:  returnTo,
	})
}

func (h *Handler) handle2FAChallengeSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	token := r.FormValue("token")
	code := strings.TrimSpace(r.FormValue("code"))
	returnTo := r.FormValue("return_to")

	h.mu.Lock()
	challenge, ok := h.pending2FA[token]
	if ok {
		delete(h.pending2FA, token) // one-time use
	}
	h.mu.Unlock()

	if !ok || time.Now().UTC().After(challenge.ExpiresAt) {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	user, err := h.userStore.GetUserByID(r.Context(), challenge.UserID)
	if err != nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	// Validate TOTP code
	valid := identity.VerifyCode(user.MFASecret, code, time.Now().UTC(), 1)
	if !valid {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusUnauthorized)
		// re-issue token for retry
		newToken := makeToken()
		h.mu.Lock()
		h.pending2FA[newToken] = challenge
		h.mu.Unlock()

		_ = tmpl2FAChallenge.Execute(w, PageData{
			Title:        "Verifikasi 2FA",
			BrandName:    h.brandName,
			Token:        newToken,
			ReturnTo:     returnTo,
			ErrorMessage: "Kode otentikasi salah atau kadaluarsa. Silakan periksa kembali aplikasi Anda.",
		})
		return
	}

	h.completeLogin(w, r, user, challenge.ReturnTo)
}

func (h *Handler) handle2FASetupView(w http.ResponseWriter, r *http.Request) {
	secret, err := identity.GenerateTOTPSecret()
	if err != nil {
		http.Error(w, "Failed to generate TOTP secret", http.StatusInternalServerError)
		return
	}

	backupCodes, _, _ := identity.GenerateBackupCodes(8)
	uri := identity.ProvisioningURI(secret, "user@example.com", h.brandName)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = tmpl2FASetup.Execute(w, PageData{
		Title:       "Setup 2FA",
		BrandName:   h.brandName,
		MFASecret:   secret,
		MFAURI:      uri,
		BackupCodes: backupCodes,
	})
}

func (h *Handler) handle2FASetupSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	secret := r.FormValue("secret")
	code := strings.TrimSpace(r.FormValue("code"))

	valid := identity.VerifyCode(secret, code, time.Now().UTC(), 1)
	if !valid {
		backupCodes, _, _ := identity.GenerateBackupCodes(8)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusBadRequest)
		_ = tmpl2FASetup.Execute(w, PageData{
			Title:        "Setup 2FA",
			BrandName:    h.brandName,
			MFASecret:    secret,
			BackupCodes:  backupCodes,
			ErrorMessage: "Kode verifikasi salah. Pastikan waktu pada perangkat Anda tersinkronisasi.",
		})
		return
	}

	// In production, user would be identified via session
	cookie, err := r.Cookie(h.cookieName)
	if err == nil && cookie.Value != "" {
		sess, err := h.sessionStore.Get(r.Context(), cookie.Value)
		if err == nil {
			_ = h.userStore.SetMFA(r.Context(), sess.UserID, true, secret)
		}
	}

	http.Redirect(w, r, h.loginRedirect+"?mfa_enabled=1", http.StatusSeeOther)
}

// --- 5. Logout Handler ---

func (h *Handler) handleLogout(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(h.cookieName)
	if err == nil && cookie.Value != "" {
		_ = h.sessionStore.Delete(r.Context(), cookie.Value)
	}
	h.clearSessionCookie(w)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func makeToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
