package webauth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	kweb "github.com/krewire/krewire/web"
	"github.com/krewire/services/auth/audit"
	"github.com/krewire/services/auth/identity"
	"github.com/krewire/services/auth/middleware"
	"github.com/krewire/services/auth/state"
	"github.com/krewire/services/auth/web"
	"github.com/krewire/ui/styles"
)

// MaxTwoFactorAttempts is the number of wrong TOTP codes accepted for one
// password login before the challenge is discarded and the user must sign in
// with their password again.
const MaxTwoFactorAttempts = 5

// twoFactorChallengeTTL bounds how long a password-verified login may wait
// for its second factor.
const twoFactorChallengeTTL = 5 * time.Minute

// PendingChallenge holds state for a user awaiting 2FA completion.
type PendingChallenge struct {
	UserID    string
	ReturnTo  string
	ExpiresAt time.Time
	// Attempts counts rejected codes for this login.
	Attempts int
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
	// CookieDomain is the session cookie's Domain attribute. Empty (the
	// default) issues a host-only cookie; a parent domain shares the session
	// token with every host under it.
	CookieDomain string
	// ClearCookieDomains lists Domain attributes under which previously
	// issued session cookies are expired on sign-in and sign-out. Use it
	// when moving CookieDomain (for example from ".example.com" to
	// host-only) so stale shared cookies do not linger in browsers.
	ClearCookieDomains []string
	SessionDuration    time.Duration
	LoginRedirect      string
	EmailSender        func(toEmail, subject, body string) error
	// Audit records security events (login, register, password reset, MFA).
	// Nil disables audit emission.
	Audit audit.Ledger
	// ClientIPFrom resolves the real client address for a request. When nil,
	// RemoteAddr is used as-is.
	ClientIPFrom func(*http.Request) string
	// SecureFrom reports whether the request reached the server over HTTPS.
	// When nil, the static CookieSecure flag governs cookie attributes.
	SecureFrom func(*http.Request) bool
	// Issuer is the externally reachable origin, published in the OIDC
	// discovery document. When empty it is derived from the request host.
	// Form submissions whose Origin matches it are accepted.
	Issuer string
	// CSRFCookieName names the double-submit CSRF cookie. It defaults to
	// middleware.CSRFCookieName so that products which additionally wrap
	// these routes in middleware.CSRF share a single token.
	CSRFCookieName string
	// TrustedOrigins lists additional origins (scheme://host[:port]) whose
	// pages may submit the sign-in forms. The request host and Issuer are
	// always trusted.
	TrustedOrigins []string
	// ReturnToHosts lists additional hostnames accepted as absolute
	// return_to targets after sign-in. Hosts under krewire.com, krewire.dev,
	// and localhost are always accepted. Use it for self-hosted deployments
	// whose products live on another domain (for example admin.example.com).
	ReturnToHosts []string
	// RateLimit configures attempt limiting (counters in StateStore). The zero value
	// enables it with the documented defaults.
	RateLimit RateLimitConfig
	// DisableSignup turns off self-registration: /register then answers 403
	// and the sign-in page hides its registration link. The zero value keeps
	// open registration.
	DisableSignup bool
	// SignupRoles are the roles given to self-registered users. Nil means
	// []string{"developer"}; an empty non-nil slice grants no roles.
	SignupRoles []string
	// StateStore holds rate-limit counters and pending 2FA challenges.
	// Nil uses an in-memory store private to this handler, which is only
	// correct for a single replica; give every replica the same shared
	// store (state.Redis or state.SQL) when running several.
	StateStore state.Store
	// BackupCodes stores MFA recovery codes. When nil, the UserStore is used
	// if it implements identity.BackupCodeStore; otherwise no recovery codes
	// are issued.
	BackupCodes identity.BackupCodeStore
	// TOTPReplays stores consumed TOTP time steps. When nil, the UserStore is used
	// if it implements identity.TOTPReplayStore.
	TOTPReplays identity.TOTPReplayStore
	// Logger receives operator diagnostics: state, token and recovery-code
	// store outages (requests are refused with 503) and audit events that
	// could not be persisted. *slog.Logger satisfies it. Nil discards them.
	Logger Logger
}

// Logger is the diagnostics sink of a Handler.
type Logger interface {
	Warn(msg string, args ...any)
	Error(msg string, args ...any)
}

// AuditSource is the audit Event.Source of events recorded by this package.
const AuditSource = "webauth"

// Handler handles all authentication web flows and endpoints.
type Handler struct {
	brandName       string
	defaultTenantID string
	userStore       identity.UserStore
	sessionStore    identity.SessionStore
	resetTokenStore identity.ResetTokenStore
	cookieName      string
	cookieSecure    bool
	cookieDomain    string
	clearDomains    []string
	sessionDuration time.Duration
	loginRedirect   string
	emailSender     func(toEmail, subject, body string) error
	auditLedger     audit.Ledger
	clientIPFrom    func(*http.Request) string
	secureFrom      func(*http.Request) bool
	issuer          string
	csrfCookieName  string
	trustedOrigins  map[string]bool
	returnToHosts   map[string]bool
	limits          *rateLimits
	backupCodes     identity.BackupCodeStore
	totpReplays     identity.TOTPReplayStore
	logger          Logger
	disableSignup   bool
	signupRoles     []string
	stateStore      state.Store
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
	if cfg.SignupRoles == nil {
		cfg.SignupRoles = []string{"developer"}
	}
	if cfg.CSRFCookieName == "" {
		cfg.CSRFCookieName = middleware.CSRFCookieName
	}
	if cfg.StateStore == nil {
		cfg.StateStore = state.NewMemory()
	}
	trusted := make(map[string]bool)
	for _, o := range append([]string{cfg.Issuer}, cfg.TrustedOrigins...) {
		if origin, ok := originOf(o); ok {
			trusted[origin] = true
		}
	}
	returnToHosts := make(map[string]bool)
	for _, host := range cfg.ReturnToHosts {
		if host = strings.ToLower(strings.TrimSpace(host)); host != "" {
			returnToHosts[host] = true
		}
	}

	return &Handler{
		brandName:       cfg.BrandName,
		defaultTenantID: cfg.DefaultTenantID,
		userStore:       cfg.UserStore,
		sessionStore:    cfg.SessionStore,
		resetTokenStore: cfg.ResetTokenStore,
		cookieName:      cfg.CookieName,
		cookieSecure:    cfg.CookieSecure,
		cookieDomain:    cfg.CookieDomain,
		clearDomains:    cfg.ClearCookieDomains,
		sessionDuration: cfg.SessionDuration,
		loginRedirect:   cfg.LoginRedirect,
		emailSender:     cfg.EmailSender,
		auditLedger:     cfg.Audit,
		clientIPFrom:    cfg.ClientIPFrom,
		secureFrom:      cfg.SecureFrom,
		issuer:          strings.TrimSuffix(strings.TrimSpace(cfg.Issuer), "/"),
		csrfCookieName:  cfg.CSRFCookieName,
		trustedOrigins:  trusted,
		returnToHosts:   returnToHosts,
		limits:          newRateLimits(cfg.RateLimit, cfg.StateStore),
		backupCodes:     cfg.BackupCodes,
		totpReplays:     cfg.TOTPReplays,
		logger:          audit.NewRedactingWarnErrorLogger(cfg.Logger),
		disableSignup:   cfg.DisableSignup,
		signupRoles:     cfg.SignupRoles,
		stateStore:      cfg.StateStore,
	}
}

// Router abstracts an HTTP route registrar. Both Krewire's native web.Router
// (*kweb.Router) and standard library HTTP multiplexers satisfy this interface.
type Router interface {
	HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request))
}

// RegisterRoutes mounts all authentication routes onto a router.
// Every POST route is CSRF-protected (see csrfProtect); GET routes never
// change state.
func (h *Handler) RegisterRoutes(router Router) {
	// Canonical Krewire UI design system & public assets
	router.HandleFunc("GET /static/krewire.css", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		_, _ = w.Write([]byte(styles.CSS))
	})
	router.HandleFunc("GET /favicon.svg", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		data, _ := web.WebFS.ReadFile("public/favicon.svg")
		_, _ = w.Write(data)
	})
	router.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/x-icon")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		data, _ := web.WebFS.ReadFile("public/favicon.ico")
		_, _ = w.Write(data)
	})

	router.HandleFunc("GET /login", h.handleLoginView)
	router.HandleFunc("POST /login", h.csrfProtect(h.handleLoginSubmit))
	router.HandleFunc("GET /register", h.handleRegisterView)
	router.HandleFunc("POST /register", h.csrfProtect(h.handleRegisterSubmit))
	router.HandleFunc("GET /forgot-password", h.handleForgotPasswordView)
	router.HandleFunc("POST /forgot-password", h.csrfProtect(h.handleForgotPasswordSubmit))
	router.HandleFunc("GET /reset-password", h.handleResetPasswordView)
	router.HandleFunc("POST /reset-password", h.csrfProtect(h.handleResetPasswordSubmit))
	router.HandleFunc("GET /2fa/challenge", h.handle2FAChallengeView)
	router.HandleFunc("POST /2fa/challenge", h.csrfProtect(h.handle2FAChallengeSubmit))
	router.HandleFunc("GET /2fa/setup", h.handle2FASetupView)
	router.HandleFunc("POST /2fa/setup", h.csrfProtect(h.handle2FASetupSubmit))
	router.HandleFunc("GET /logout", h.handleLogoutView)
	router.HandleFunc("POST /logout", h.csrfProtect(h.handleLogout))
	router.HandleFunc("GET /account", h.handleAccount)
	router.HandleFunc("GET /api/userinfo", h.handleUserInfo)
	router.HandleFunc("GET /.well-known/openid-configuration", h.handleOIDCDiscovery)
}

// RegisterKrewire mounts all authentication routes onto a native Krewire web.Router.
func (h *Handler) RegisterKrewire(r *kweb.Router) {
	h.RegisterRoutes(r)
}

// clientIP resolves the real client address for a request.
func (h *Handler) clientIP(r *http.Request) string {
	if h.clientIPFrom != nil {
		return h.clientIPFrom(r)
	}
	return r.RemoteAddr
}

// secure reports whether the request reached the server over HTTPS.
func (h *Handler) secure(r *http.Request) bool {
	if h.secureFrom != nil {
		return h.secureFrom(r)
	}
	return h.cookieSecure
}

// recordAudit emits one audit event when a ledger is configured; failures to
// record are swallowed so auditing never breaks the user-facing flow.
func (h *Handler) recordAudit(r *http.Request, action, status, target string, user *identity.User, metadata map[string]any) {
	if h.auditLedger == nil {
		return
	}
	event := &audit.Event{
		Action:    action,
		Resource:  "auth",
		TargetID:  target,
		Status:    status,
		IPAddress: h.clientIP(r),
		UserAgent: r.UserAgent(),
		Metadata:  audit.SanitizeMetadata(metadata),
		Source:    AuditSource,
	}
	if user != nil {
		event.ActorID = user.ID
		event.TenantID = user.TenantID
	}
	if err := h.auditLedger.Record(r.Context(), event); err != nil && h.logger != nil {
		h.logger.Error("audit event not persisted: audit ledger write failed",
			"action", action, "status", status, "target", target, "error", err,
			"hint", "check the audit database (AUTH_DATABASE_DSN) and run `krewire-auth-server audit verify` once it is back")
	}
}

// isTokenRejection reports a one-time token that is unknown, expired or
// used, as opposed to a store failure.
func isTokenRejection(err error) bool {
	return errors.Is(err, identity.ErrResetTokenInvalid) || errors.Is(err, identity.ErrResetTokenUsed)
}

func (h *Handler) setSessionCookie(w http.ResponseWriter, r *http.Request, sessionID string, expires time.Time) {
	h.expireLegacyCookies(w, r)
	c := &http.Cookie{
		Name:     h.cookieName,
		Value:    sessionID,
		Path:     "/",
		Expires:  expires,
		HttpOnly: true,
		Secure:   h.secure(r),
		SameSite: http.SameSiteLaxMode,
	}
	if h.cookieDomain != "" {
		c.Domain = h.cookieDomain
	}
	http.SetCookie(w, c)
}

// expireLegacyCookies expires session cookies issued under
// ClearCookieDomains, skipping the domain currently in use.
func (h *Handler) expireLegacyCookies(w http.ResponseWriter, r *http.Request) {
	for _, d := range h.clearDomains {
		if strings.EqualFold(strings.TrimPrefix(d, "."), strings.TrimPrefix(h.cookieDomain, ".")) {
			continue
		}
		http.SetCookie(w, &http.Cookie{
			Name:     h.cookieName,
			Value:    "",
			Path:     "/",
			Domain:   d,
			Expires:  time.Unix(0, 0),
			MaxAge:   -1,
			HttpOnly: true,
			Secure:   h.secure(r),
			SameSite: http.SameSiteLaxMode,
		})
	}
}

func (h *Handler) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	h.expireLegacyCookies(w, r)
	c := &http.Cookie{
		Name:     h.cookieName,
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   h.secure(r),
		SameSite: http.SameSiteLaxMode,
	}
	if h.cookieDomain != "" {
		c.Domain = h.cookieDomain
	}
	http.SetCookie(w, c)
}

// --- 1. Login Handlers ---

func (h *Handler) isSafeReturnTo(returnTo string) bool {
	if returnTo == "" {
		return false
	}
	// Reject backslashes anywhere to prevent client-side path normalization bypasses
	if strings.Contains(returnTo, `\`) {
		return false
	}

	u, err := url.Parse(returnTo)
	if err != nil {
		return false
	}

	// 1. Relative redirect: Scheme and Host must be empty
	if u.Scheme == "" && u.Host == "" {
		if !strings.HasPrefix(u.Path, "/") || strings.HasPrefix(u.Path, "//") || strings.HasPrefix(u.Path, `/\`) {
			return false
		}
		return true
	}

	// 2. Absolute redirect to a trusted host.
	if u.Scheme == "https" || (u.Scheme == "http" && isTrustedLocalhost(u.Hostname())) {
		host := strings.ToLower(u.Hostname())
		if isTrustedReturnHost(host) || h.returnToHosts[host] {
			return true
		}
	}

	return false
}

func isTrustedReturnHost(host string) bool {
	if host == "krewire.com" || strings.HasSuffix(host, ".krewire.com") {
		return true
	}
	if host == "krewire.dev" || strings.HasSuffix(host, ".krewire.dev") {
		return true
	}
	return isTrustedLocalhost(host)
}

func isTrustedLocalhost(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

func (h *Handler) handleLoginView(w http.ResponseWriter, r *http.Request) {
	returnTo := r.URL.Query().Get("return_to")
	if !h.isSafeReturnTo(returnTo) {
		returnTo = ""
	}

	data := PageData{
		Title:          "Masuk",
		BrandName:      h.brandName,
		ReturnTo:       returnTo,
		SuccessMessage: "",
	}

	if r.URL.Query().Get("registered") == "1" {
		data.SuccessMessage = "Pendaftaran akun berhasil! Silakan masuk dengan email dan password Anda."
	}
	if r.URL.Query().Get("reset") == "1" {
		data.SuccessMessage = "Password berhasil diubah. Silakan masuk dengan password baru Anda."
	}

	h.render(w, r, tmplLogin, http.StatusOK, data)
}

func (h *Handler) handleLoginSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	email := strings.TrimSpace(r.FormValue("email"))
	password := r.FormValue("password")
	returnTo := r.FormValue("return_to")
	if !h.isSafeReturnTo(returnTo) {
		returnTo = ""
	}

	fail := func(msg string) {
		h.recordAudit(r, "auth.login", "failure", "", nil, map[string]any{"email": email})
		h.render(w, r, tmplLogin, http.StatusUnauthorized, PageData{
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

	ipKey, acctKey := h.rateKeyIP(r), accountKey(email)
	blocked, wait, err := anyBlocked(r.Context(), limitCheck{h.limits.loginIP, ipKey}, limitCheck{h.limits.loginAccount, acctKey})
	if err != nil {
		h.stateUnavailable(w, r, err)
		return
	}
	if blocked {
		h.recordAudit(r, "auth.login", "failure", "", nil, map[string]any{"email": email, "reason": "rate_limited"})
		setRetryAfter(w, wait)
		h.render(w, r, tmplLogin, http.StatusTooManyRequests, PageData{
			Title: "Masuk", Email: email, ReturnTo: returnTo, ErrorMessage: tooManyAttemptsMessage,
		})
		return
	}
	failCredentials := func(msg string) {
		h.limits.loginIP.hit(r.Context(), ipKey)
		h.limits.loginAccount.hit(r.Context(), acctKey)
		fail(msg)
	}

	// Unknown e-mail, wrong password and suspended account all produce the
	// same response, and an unknown e-mail still pays for one password hash,
	// so the form reveals neither which accounts exist nor their status.
	user, err := h.userStore.GetUserByEmail(r.Context(), email)
	if err != nil {
		_, _ = identity.VerifyPassword(password, dummyPasswordHash())
		failCredentials(invalidCredentialsMessage)
		return
	}

	valid, err := identity.VerifyPassword(password, user.PasswordHash)
	if err != nil || !valid {
		failCredentials(invalidCredentialsMessage)
		return
	}
	if identity.NeedsRehash(user.PasswordHash) {
		if newHash, hashErr := identity.HashPassword(password); hashErr == nil {
			_ = h.userStore.UpdatePassword(r.Context(), user.ID, newHash)
		}
	}
	if user.Status == "suspended" {
		h.recordAudit(r, "auth.login", "failure", user.ID, user, map[string]any{"reason": "suspended"})
		failCredentials(invalidCredentialsMessage)
		return
	}
	h.limits.loginAccount.reset(r.Context(), acctKey)

	// If 2FA enabled, redirect to challenge
	if user.MFAEnabled {
		challengeToken := makeToken()
		if err := h.putChallenge(r.Context(), challengeToken, &PendingChallenge{
			UserID:    user.ID,
			ReturnTo:  returnTo,
			ExpiresAt: time.Now().UTC().Add(twoFactorChallengeTTL),
		}); err != nil {
			h.stateUnavailable(w, r, err)
			return
		}

		redir := "/2fa/challenge?token=" + challengeToken
		if returnTo != "" {
			redir += "&return_to=" + url.QueryEscape(returnTo)
		}
		http.Redirect(w, r, redir, http.StatusSeeOther)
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
		IPAddress: h.clientIP(r),
		UserAgent: r.UserAgent(),
	}

	_ = h.sessionStore.Create(r.Context(), session)
	h.setSessionCookie(w, r, session.ID, expiresAt)
	h.recordAudit(r, "auth.login", "success", user.ID, user, map[string]any{
		// A digest prefix, never the bearer token itself.
		"session_ref": identity.HashSessionID(session.ID)[len("sha256:"):][:16],
	})

	target := h.loginRedirect
	if h.isSafeReturnTo(returnTo) {
		target = returnTo
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// --- 2. Register Handlers ---

// signupClosed answers registration requests when self-registration is off.
func (h *Handler) signupClosed(w http.ResponseWriter, r *http.Request) bool {
	if !h.disableSignup {
		return false
	}
	h.render(w, r, tmplRegister, http.StatusForbidden, PageData{
		Title:        "Daftar Akun",
		ErrorMessage: "Pendaftaran akun mandiri dinonaktifkan. Hubungi administrator untuk mendapatkan akses.",
	})
	return true
}

func (h *Handler) handleRegisterView(w http.ResponseWriter, r *http.Request) {
	if h.signupClosed(w, r) {
		return
	}
	h.render(w, r, tmplRegister, http.StatusOK, PageData{
		Title:     "Daftar Akun",
		BrandName: h.brandName,
	})
}

func (h *Handler) handleRegisterSubmit(w http.ResponseWriter, r *http.Request) {
	if h.signupClosed(w, r) {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	name := strings.TrimSpace(r.FormValue("name"))
	email := strings.TrimSpace(r.FormValue("email"))
	password := r.FormValue("password")
	passwordConfirm := r.FormValue("password_confirm")

	fail := func(msg string) {
		h.render(w, r, tmplRegister, http.StatusBadRequest, PageData{
			Title:        "Daftar Akun",
			BrandName:    h.brandName,
			Email:        email,
			ErrorMessage: msg,
		})
	}

	blocked, wait, err := anyBlocked(r.Context(), limitCheck{h.limits.registerIP, h.rateKeyIP(r)})
	if err != nil {
		h.stateUnavailable(w, r, err)
		return
	}
	if blocked {
		setRetryAfter(w, wait)
		h.render(w, r, tmplRegister, http.StatusTooManyRequests, PageData{
			Title: "Daftar Akun", Email: email, ErrorMessage: tooManyAttemptsMessage,
		})
		return
	}
	h.limits.registerIP.hit(r.Context(), h.rateKeyIP(r))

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
		Roles:        append([]string(nil), h.signupRoles...),
		Status:       "active",
	}

	if err := h.userStore.CreateUser(r.Context(), user); err != nil {
		if err == identity.ErrUserAlreadyExists {
			h.recordAudit(r, "auth.register", "failure", "", nil, map[string]any{"email": email, "reason": "email_taken"})
			fail("Alamat email ini sudah terdaftar. Silakan masuk.")
		} else {
			fail("Terjadi kesalahan saat mendaftar. Silakan coba lagi.")
		}
		return
	}

	h.recordAudit(r, "auth.register", "success", user.ID, user, nil)
	http.Redirect(w, r, "/login?registered=1", http.StatusSeeOther)
}

// --- 3. Forgot & Reset Password Handlers ---

func (h *Handler) handleForgotPasswordView(w http.ResponseWriter, r *http.Request) {
	h.render(w, r, tmplForgotPassword, http.StatusOK, PageData{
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
		h.render(w, r, tmplForgotPassword, http.StatusOK, PageData{
			Title:        "Lupa Password",
			BrandName:    h.brandName,
			ErrorMessage: "Silakan masukkan alamat email Anda.",
		})
		return
	}

	ipKey, acctKey := h.rateKeyIP(r), accountKey(email)
	blocked, wait, err := anyBlocked(r.Context(), limitCheck{h.limits.resetIP, ipKey}, limitCheck{h.limits.resetAccount, acctKey})
	if err != nil {
		h.stateUnavailable(w, r, err)
		return
	}
	if blocked {
		setRetryAfter(w, wait)
		h.render(w, r, tmplForgotPassword, http.StatusTooManyRequests, PageData{
			Title: "Lupa Password", Email: email, ErrorMessage: tooManyAttemptsMessage,
		})
		return
	}
	h.limits.resetIP.hit(r.Context(), ipKey)
	h.limits.resetAccount.hit(r.Context(), acctKey)

	// Always respond with success message to prevent user enumeration attacks
	user, err := h.userStore.GetUserByEmail(r.Context(), email)
	if err == nil && user != nil {
		token, tokenErr := h.resetTokenStore.CreateToken(r.Context(), user.ID, user.Email, 30*time.Minute)
		if tokenErr != nil {
			// The page stays generic so it does not reveal the account;
			// no token was issued, and the operator is told why.
			h.recordAudit(r, "auth.password_reset.request", "failure", user.ID, user, map[string]any{"reason": "store_error"})
			h.logStoreOutage(r, "reset token store", tokenErr)
		}
		if tokenErr == nil {
			h.recordAudit(r, "auth.password_reset.request", "success", user.ID, user, nil)
			if h.emailSender != nil {
				// Links in e-mail must be absolute; fall back to a relative path
				// only when no public issuer URL is configured.
				resetURL := h.issuer + "/reset-password?token=" + url.QueryEscape(token)
				subject := fmt.Sprintf("[%s] Petunjuk Reset Password", h.brandName)
				body := fmt.Sprintf("Halo %s,\n\nKami menerima permintaan untuk mereset password akun Anda di %s.\nSilakan klik tautan berikut untuk membuat password baru:\n\n%s\n\nTautan ini hanya berlaku selama 30 menit.\nJika Anda tidak merasa meminta reset password, abaikan email ini.", user.Name, h.brandName, resetURL)
				if sendErr := h.emailSender(user.Email, subject, body); sendErr != nil {
					h.recordAudit(r, "auth.password_reset.dispatch", "failure", user.ID, user, map[string]any{"reason": "delivery_unavailable"})
					if h.logger != nil {
						h.logger.Warn("password reset email dispatch failed", "user_id", user.ID, "error", sendErr)
					}
				} else {
					h.recordAudit(r, "auth.password_reset.dispatch", "success", user.ID, user, nil)
				}
			}
		}
	}

	h.render(w, r, tmplForgotPassword, http.StatusOK, PageData{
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
	if err != nil && !isTokenRejection(err) {
		h.stateUnavailable(w, r, err)
		return
	}
	if err != nil {
		h.render(w, r, tmplForgotPassword, http.StatusOK, PageData{
			Title:        "Lupa Password",
			BrandName:    h.brandName,
			ErrorMessage: "Tautan reset password sudah kadaluarsa atau tidak valid. Silakan ajukan permohonan baru.",
		})
		return
	}

	h.render(w, r, tmplResetPassword, http.StatusOK, PageData{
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
		h.render(w, r, tmplResetPassword, http.StatusBadRequest, PageData{
			Title:        "Setel Ulang Password",
			BrandName:    h.brandName,
			Token:        token,
			ErrorMessage: msg,
		})
	}

	ipKey := h.rateKeyIP(r)
	blocked, wait, err := anyBlocked(r.Context(), limitCheck{h.limits.resetIP, ipKey})
	if err != nil {
		h.stateUnavailable(w, r, err)
		return
	}
	if blocked {
		setRetryAfter(w, wait)
		h.render(w, r, tmplResetPassword, http.StatusTooManyRequests, PageData{
			Title: "Setel Ulang Password", Token: token, ErrorMessage: tooManyAttemptsMessage,
		})
		return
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
	if err != nil && !isTokenRejection(err) {
		h.stateUnavailable(w, r, err)
		return
	}
	if err != nil {
		h.limits.resetIP.hit(r.Context(), ipKey)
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

	h.recordAudit(r, "auth.password_reset", "success", tokRecord.UserID, nil, nil)
	http.Redirect(w, r, "/login?reset=1", http.StatusSeeOther)
}

// --- 4. 2FA Challenge & Setup Handlers ---

func (h *Handler) handle2FAChallengeView(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	returnTo := r.URL.Query().Get("return_to")
	if !h.isSafeReturnTo(returnTo) {
		returnTo = ""
	}

	challenge, err := h.getChallenge(r.Context(), token)
	if err != nil && !errors.Is(err, state.ErrNotFound) {
		h.stateUnavailable(w, r, err)
		return
	}
	if err != nil || time.Now().UTC().After(challenge.ExpiresAt) {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	if returnTo == "" && h.isSafeReturnTo(challenge.ReturnTo) {
		returnTo = challenge.ReturnTo
	}

	h.render(w, r, tmpl2FAChallenge, http.StatusOK, PageData{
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
	if !h.isSafeReturnTo(returnTo) {
		returnTo = ""
	}

	// One-time use: Take removes the challenge atomically, so a token can
	// be submitted once across all replicas sharing the store.
	challenge, err := h.takeChallenge(r.Context(), token)
	if err != nil && !errors.Is(err, state.ErrNotFound) {
		h.stateUnavailable(w, r, err)
		return
	}
	if err != nil || time.Now().UTC().After(challenge.ExpiresAt) {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	user, err := h.userStore.GetUserByID(r.Context(), challenge.UserID)
	if err != nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	ipKey := h.rateKeyIP(r)
	blocked, wait, err := anyBlocked(r.Context(), limitCheck{h.limits.mfaIP, ipKey}, limitCheck{h.limits.mfaAccount, user.ID})
	if err != nil {
		h.stateUnavailable(w, r, err)
		return
	}
	if blocked {
		// The challenge stays consumed: the user signs in again later.
		h.recordAudit(r, "auth.mfa.challenge", "failure", user.ID, user, map[string]any{"reason": "rate_limited"})
		setRetryAfter(w, wait)
		h.render(w, r, tmplLogin, http.StatusTooManyRequests, PageData{
			Title: "Masuk", ReturnTo: returnTo, ErrorMessage: tooManyAttemptsMessage,
		})
		return
	}

	// Validate the TOTP code, or else a one-time recovery code.
	step, valid := identity.VerifyCodeStep(user.MFASecret, code, time.Now().UTC(), 1)
	method := "totp"
	if valid {
		if store := h.totpReplayStore(); store != nil {
			consumed, err := store.ConsumeTOTPStep(r.Context(), user.ID, step)
			if err != nil {
				h.recordAudit(r, "auth.mfa.challenge", "error", user.ID, user, map[string]any{"reason": "store_error"})
				h.render(w, r, tmpl2FAChallenge, http.StatusInternalServerError, PageData{
					Title:        "Verifikasi 2FA",
					BrandName:    h.brandName,
					ReturnTo:     returnTo,
					ErrorMessage: "Terjadi kesalahan sistem. Silakan coba kembali.",
				})
				return
			}
			if !consumed {
				valid = false // Replay detected!
			}
		}
	}
	if !valid && len(code) > 6 {
		if store := h.backupCodeStore(); store != nil {
			used, err := store.ConsumeBackupCode(r.Context(), user.ID, code)
			if err != nil {
				h.stateUnavailable(w, r, err)
				return
			}
			if used {
				valid, method = true, "backup_code"
			}
		}
	}
	if !valid {
		h.limits.mfaIP.hit(r.Context(), ipKey)
		h.limits.mfaAccount.hit(r.Context(), user.ID)
		challenge.Attempts++
		if challenge.Attempts >= MaxTwoFactorAttempts {
			// Too many wrong codes: drop the challenge so the second factor
			// cannot be brute-forced behind a single password check.
			h.recordAudit(r, "auth.mfa.challenge", "failure", user.ID, user, map[string]any{"reason": "too_many_attempts"})
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		h.recordAudit(r, "auth.mfa.challenge", "failure", user.ID, user, map[string]any{"reason": "invalid_code"})
		// re-issue token for retry
		newToken := makeToken()
		if err := h.putChallenge(r.Context(), newToken, challenge); err != nil {
			h.stateUnavailable(w, r, err)
			return
		}

		h.render(w, r, tmpl2FAChallenge, http.StatusUnauthorized, PageData{
			Title:        "Verifikasi 2FA",
			BrandName:    h.brandName,
			Token:        newToken,
			ReturnTo:     returnTo,
			ErrorMessage: "Kode otentikasi salah atau kadaluarsa. Silakan periksa kembali aplikasi Anda.",
		})
		return
	}

	h.limits.mfaAccount.reset(r.Context(), user.ID)
	h.recordAudit(r, "auth.mfa.challenge", "success", user.ID, user, map[string]any{"method": method})
	finalReturnTo := challenge.ReturnTo
	if finalReturnTo == "" {
		finalReturnTo = returnTo
	}
	h.completeLogin(w, r, user, finalReturnTo)
}

// requireSessionUser resolves the signed-in user, redirecting to the login
// page (returning to path afterwards) when there is no live session.
func (h *Handler) requireSessionUser(w http.ResponseWriter, r *http.Request, path string) (*identity.User, bool) {
	sess, ok := h.sessionFromCookie(r)
	if ok {
		if user, err := h.userStore.GetUserByID(r.Context(), sess.UserID); err == nil {
			return user, true
		}
	}
	http.Redirect(w, r, "/login?return_to="+url.QueryEscape(path), http.StatusSeeOther)
	return nil, false
}

// handle2FASetupView starts TOTP enrolment for the signed-in user.
func (h *Handler) handle2FASetupView(w http.ResponseWriter, r *http.Request) {
	user, ok := h.requireSessionUser(w, r, "/2fa/setup")
	if !ok {
		return
	}
	if user.MFAEnabled {
		h.render(w, r, tmpl2FASetup, http.StatusOK, PageData{
			Title: "Setup 2FA", MFAEnabled: true, ReturnTo: h.loginRedirect,
			SuccessMessage: "Otentikasi dua langkah sudah aktif untuk akun ini.",
		})
		return
	}

	secret, err := identity.GenerateTOTPSecret()
	if err != nil {
		http.Error(w, "Failed to generate TOTP secret", http.StatusInternalServerError)
		return
	}
	h.render(w, r, tmpl2FASetup, http.StatusOK, PageData{
		Title:     "Setup 2FA",
		Email:     user.Email,
		MFASecret: secret,
		MFAURI:    identity.ProvisioningURI(secret, user.Email, h.brandName),
		ReturnTo:  h.loginRedirect,
	})
}

// handle2FASetupSubmit enables TOTP for the signed-in user once they prove
// possession of the secret, then shows freshly generated recovery codes
// whose hashes are stored when the user store supports it.
func (h *Handler) handle2FASetupSubmit(w http.ResponseWriter, r *http.Request) {
	user, ok := h.requireSessionUser(w, r, "/2fa/setup")
	if !ok {
		return
	}
	if user.MFAEnabled {
		// Replacing an active secret would let a hijacked session lock the
		// owner out; there is no disable/re-enrol flow yet.
		h.render(w, r, tmpl2FASetup, http.StatusConflict, PageData{
			Title: "Setup 2FA", MFAEnabled: true, ReturnTo: h.loginRedirect,
			ErrorMessage: "Otentikasi dua langkah sudah aktif untuk akun ini.",
		})
		return
	}

	secret := strings.TrimSpace(r.FormValue("secret"))
	code := strings.TrimSpace(r.FormValue("code"))
	if len(secret) < 16 || !identity.VerifyCode(secret, code, time.Now().UTC(), 1) {
		h.render(w, r, tmpl2FASetup, http.StatusBadRequest, PageData{
			Title:        "Setup 2FA",
			Email:        user.Email,
			MFASecret:    secret,
			MFAURI:       identity.ProvisioningURI(secret, user.Email, h.brandName),
			ReturnTo:     h.loginRedirect,
			ErrorMessage: "Kode verifikasi salah. Pastikan waktu pada perangkat Anda tersinkronisasi.",
		})
		return
	}

	if err := h.userStore.SetMFA(r.Context(), user.ID, true, secret); err != nil {
		http.Error(w, "Gagal mengaktifkan 2FA.", http.StatusInternalServerError)
		return
	}
	h.recordAudit(r, "auth.mfa_enabled", "success", user.ID, user, nil)

	var shown []string
	if store := h.backupCodeStore(); store != nil {
		plain, hashes, err := identity.GenerateBackupCodes(8)
		if err == nil && store.SetBackupCodes(r.Context(), user.ID, hashes) == nil {
			shown = plain
		}
	}
	h.render(w, r, tmpl2FASetup, http.StatusOK, PageData{
		Title:          "Setup 2FA",
		MFAEnabled:     true,
		BackupCodes:    shown,
		ReturnTo:       h.loginRedirect,
		SuccessMessage: "Otentikasi dua langkah berhasil diaktifkan.",
	})
}

// backupCodeStore returns the configured recovery-code store, if any.
func (h *Handler) backupCodeStore() identity.BackupCodeStore {
	if h.backupCodes != nil {
		return h.backupCodes
	}
	if bs, ok := h.userStore.(identity.BackupCodeStore); ok {
		return bs
	}
	return nil
}

// totpReplayStore returns the configured TOTP replay-prevention store, if any.
func (h *Handler) totpReplayStore() identity.TOTPReplayStore {
	if h.totpReplays != nil {
		return h.totpReplays
	}
	if trs, ok := h.userStore.(identity.TOTPReplayStore); ok {
		return trs
	}
	return nil
}

// --- 5. Logout Handlers ---

// handleLogoutView never changes state. With a live session it renders a
// confirmation form that POSTs to /logout; without one it simply continues
// to return_to (or the login page).
func (h *Handler) handleLogoutView(w http.ResponseWriter, r *http.Request) {
	returnTo := r.URL.Query().Get("return_to")
	if !h.isSafeReturnTo(returnTo) {
		returnTo = ""
	}
	if _, ok := h.sessionFromCookie(r); !ok {
		target := "/login"
		if returnTo != "" {
			target = returnTo
		}
		http.Redirect(w, r, target, http.StatusSeeOther)
		return
	}
	h.render(w, r, tmplLogout, http.StatusOK, PageData{
		Title:    "Keluar",
		ReturnTo: returnTo,
	})
}

// handleLogout ends the session. It is mounted for POST only, behind CSRF
// protection.
func (h *Handler) handleLogout(w http.ResponseWriter, r *http.Request) {
	// During a cookie-domain migration a browser may present both a
	// host-only and a shared cookie; end every session it presents.
	for _, cookie := range r.Cookies() {
		if cookie.Name != h.cookieName || cookie.Value == "" {
			continue
		}
		if sess, gerr := h.sessionStore.Get(r.Context(), cookie.Value); gerr == nil {
			h.recordAudit(r, "auth.logout", "success", sess.UserID, nil, nil)
		}
		_ = h.sessionStore.Delete(r.Context(), cookie.Value)
	}
	h.clearSessionCookie(w, r)

	returnTo := r.FormValue("return_to")
	if h.isSafeReturnTo(returnTo) {
		http.Redirect(w, r, returnTo, http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// sessionFromCookie resolves a live session from the session cookie only.
func (h *Handler) sessionFromCookie(r *http.Request) (*identity.Session, bool) {
	cookie, err := r.Cookie(h.cookieName)
	if err != nil || cookie.Value == "" {
		return nil, false
	}
	sess, err := h.sessionStore.Get(r.Context(), cookie.Value)
	if err != nil || sess == nil || sess.IsExpired() {
		return nil, false
	}
	return sess, true
}

// handleAccount is a minimal signed-in landing page (who am I, 2FA status,
// sign out). It gives the standalone daemon a sensible post-login target.
func (h *Handler) handleAccount(w http.ResponseWriter, r *http.Request) {
	user, ok := h.requireSessionUser(w, r, "/account")
	if !ok {
		return
	}
	h.render(w, r, tmplAccount, http.StatusOK, PageData{
		Title:      "Akun",
		Email:      user.Email,
		MFAEnabled: user.MFAEnabled,
	})
}

// --- 6. API Endpoints ---

// handleUserInfo serves the authenticated session's OIDC claims so relying
// parties and internal consoles can inspect identity without parsing cookies.
func (h *Handler) handleUserInfo(w http.ResponseWriter, r *http.Request) {
	sess, ok := h.sessionFromRequest(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
		return
	}

	user, err := h.userStore.GetUserByID(r.Context(), sess.UserID)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized: unknown user"})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"sub":         user.ID,
		"email":       user.Email,
		"name":        user.Name,
		"tenant_id":   user.TenantID,
		"roles":       user.Roles,
		"mfa_enabled": user.MFAEnabled,
		"session_id":  sess.ID,
	})
}

// sessionFromRequest resolves the caller's live session from the auth cookie or Authorization Bearer header.
func (h *Handler) sessionFromRequest(r *http.Request) (*identity.Session, bool) {
	var token string
	if cookie, err := r.Cookie(h.cookieName); err == nil && cookie.Value != "" {
		token = cookie.Value
	} else if authHdr := r.Header.Get("Authorization"); authHdr != "" {
		parts := strings.SplitN(authHdr, " ", 2)
		if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
			token = strings.TrimSpace(parts[1])
		}
	}
	if token == "" {
		return nil, false
	}
	sess, err := h.sessionStore.Get(r.Context(), token)
	if err != nil || sess.IsExpired() {
		return nil, false
	}
	return sess, true
}

// handleOIDCDiscovery publishes OpenID Connect discovery metadata describing
// the identity flows this server exposes.
func (h *Handler) handleOIDCDiscovery(w http.ResponseWriter, r *http.Request) {
	base := h.issuer
	if base == "" {
		scheme := "http"
		if h.secure(r) {
			scheme = "https"
		}
		base = scheme + "://" + r.Host
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                base,
		"authorization_endpoint":                base + "/login",
		"userinfo_endpoint":                     base + "/api/userinfo",
		"scopes_supported":                      []string{"openid", "email", "profile"},
		"response_types_supported":              []string{"none"},
		"subject_types_supported":               []string{"public"},
		"claims_supported":                      []string{"sub", "email", "name", "tenant_id", "roles", "mfa_enabled"},
		"grant_types_supported":                 []string{"none"},
		"token_endpoint_auth_methods_supported": []string{"none"},
	})
}

func writeJSON(w http.ResponseWriter, status int, payload map[string]any) {
	body, err := json.Marshal(payload)
	if err != nil {
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// challengeKey is the state-store key of a pending 2FA challenge; the
// bearer token itself is not stored.
func challengeKey(token string) string { return "2fa:" + state.HashKey(token) }

// putChallenge stores a pending 2FA challenge until it expires.
func (h *Handler) putChallenge(ctx context.Context, token string, c *PendingChallenge) error {
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return h.stateStore.Put(ctx, challengeKey(token), string(data), time.Until(c.ExpiresAt))
}

// getChallenge reads a pending challenge without consuming it.
func (h *Handler) getChallenge(ctx context.Context, token string) (*PendingChallenge, error) {
	if token == "" {
		return nil, state.ErrNotFound
	}
	raw, err := h.stateStore.Get(ctx, challengeKey(token))
	if err != nil {
		return nil, err
	}
	return decodeChallenge(raw)
}

// takeChallenge removes and returns a pending challenge.
func (h *Handler) takeChallenge(ctx context.Context, token string) (*PendingChallenge, error) {
	if token == "" {
		return nil, state.ErrNotFound
	}
	raw, err := h.stateStore.Take(ctx, challengeKey(token))
	if err != nil {
		return nil, err
	}
	return decodeChallenge(raw)
}

func decodeChallenge(raw string) (*PendingChallenge, error) {
	var c PendingChallenge
	if err := json.Unmarshal([]byte(raw), &c); err != nil || c.UserID == "" {
		return nil, state.ErrNotFound
	}
	return &c, nil
}

// invalidCredentialsMessage is the single sign-in failure message.
const invalidCredentialsMessage = "Email atau password yang Anda masukkan salah."

var (
	dummyHashOnce sync.Once
	dummyHash     string
)

// dummyPasswordHash returns a valid hash of a random password, used to keep
// the cost of a sign-in for an unknown e-mail equal to a real one.
func dummyPasswordHash() string {
	dummyHashOnce.Do(func() {
		dummyHash, _ = identity.HashPassword(makeToken())
	})
	return dummyHash
}

func makeToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
