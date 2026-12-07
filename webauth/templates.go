package webauth

import (
	"fmt"
	"html/template"

	"github.com/krewire/services/auth/web"
	"github.com/krewire/ui/kiw"
)

// PageData contains the view-model passed to HTML templates.
type PageData struct {
	Title          string
	BrandName      string
	ErrorMessage   string
	SuccessMessage string
	Email          string
	Token          string
	ReturnTo       string
	MFASecret      string
	MFAURI         string
	BackupCodes    []string
	// CSRFToken is rendered into every form as the csrf_token field.
	CSRFToken string
	// MFAEnabled switches the 2FA setup page to its completed state.
	MFAEnabled bool
	// SignupDisabled hides the registration form and links.
	SignupDisabled bool
}

func loadKiwTemplate(filename, tmplName string) *template.Template {
	layoutContent, err := web.WebFS.ReadFile("layouts/AuthLayout.kiw")
	if err != nil {
		panic(fmt.Sprintf("failed to read layouts/AuthLayout.kiw: %v", err))
	}
	layoutMod, err := kiw.ParseKiw(string(layoutContent))
	if err != nil {
		panic(fmt.Sprintf("failed to parse layout kiw: %v", err))
	}

	pageContent, err := web.WebFS.ReadFile("pages/" + filename)
	if err != nil {
		panic(fmt.Sprintf("failed to read pages/%s: %v", filename, err))
	}
	pageMod, err := kiw.ParseKiw(string(pageContent))
	if err != nil {
		panic(fmt.Sprintf("failed to parse kiw %s: %v", filename, err))
	}

	t := template.New(tmplName)
	if _, err := t.New("layout").Parse(layoutMod.Body); err != nil {
		panic(fmt.Sprintf("failed to parse layout body for %s: %v", filename, err))
	}
	if _, err := t.Parse(pageMod.Body); err != nil {
		panic(fmt.Sprintf("failed to parse page body for %s: %v", filename, err))
	}

	return t
}

var (
	tmplLogin          = loadKiwTemplate("Login.kiw", "login")
	tmplRegister       = loadKiwTemplate("Register.kiw", "register")
	tmplForgotPassword = loadKiwTemplate("ForgotPassword.kiw", "forgot")
	tmplResetPassword  = loadKiwTemplate("ResetPassword.kiw", "reset")
	tmpl2FAChallenge   = loadKiwTemplate("TwoFactorChallenge.kiw", "2fa_challenge")
	tmpl2FASetup       = loadKiwTemplate("TwoFactorSetup.kiw", "2fa_setup")
	tmplLogout         = loadKiwTemplate("Logout.kiw", "logout")
	tmplAccount        = loadKiwTemplate("Account.kiw", "account")
)
