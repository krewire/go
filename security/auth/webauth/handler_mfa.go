package webauth

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"pkg.krewire.com/go/security/auth/identity"
	"pkg.krewire.com/go/security/auth/state"
)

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
