package webauth

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"pkg.krewire.com/go/security/auth/identity"
)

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
