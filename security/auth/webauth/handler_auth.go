package webauth

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"pkg.krewire.com/go/security/auth/identity"
)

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
