package webauth

import (
	"fmt"
	"html/template"
	"strings"

	"github.com/krewire/ui/kiw"
	"pkg.krewire.com/go/security/auth/web"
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

func splitAuthPartials(raw string) (head, brand, footer string) {
	afterHead := strings.SplitN(raw, "<!-- PARTIAL:brand -->", 2)
	head = afterHead[0]
	if len(afterHead) == 2 {
		afterBrand := strings.SplitN(afterHead[1], "<!-- PARTIAL:footer -->", 2)
		brand = afterBrand[0]
		if len(afterBrand) == 2 {
			footer = afterBrand[1]
		}
	}
	return head, brand, footer
}

func loadAuthTemplate(filename, tmplName string) *template.Template {
	layoutContent, err := web.WebFS.ReadFile("layouts/AuthLayout.kiw")
	if err != nil {
		panic(fmt.Sprintf("failed to read layouts/AuthLayout.kiw: %v", err))
	}
	head, brand, footer := splitAuthPartials(string(layoutContent))

	pageContent, err := web.WebFS.ReadFile("pages/" + filename)
	if err != nil {
		panic(fmt.Sprintf("failed to read pages/%s: %v", filename, err))
	}
	src := string(pageContent)
	src = strings.ReplaceAll(src, "<AuthHead />", head)
	src = strings.ReplaceAll(src, "<AuthBrand />", brand)
	src = strings.ReplaceAll(src, "<AuthFooter />", footer)
	pageMod, err := kiw.ParseKiw(src)
	if err != nil {
		panic(fmt.Sprintf("failed to parse kiw %s: %v", filename, err))
	}

	t := template.New(tmplName)
	if _, err := t.Parse(pageMod.Body); err != nil {
		panic(fmt.Sprintf("failed to parse page body for %s: %v", filename, err))
	}

	return t
}

var (
	tmplLogin          = loadAuthTemplate("Login.kiw", "login")
	tmplRegister       = loadAuthTemplate("Register.kiw", "register")
	tmplForgotPassword = loadAuthTemplate("ForgotPassword.kiw", "forgot")
	tmplResetPassword  = loadAuthTemplate("ResetPassword.kiw", "reset")
	tmpl2FAChallenge   = loadAuthTemplate("TwoFactorChallenge.kiw", "2fa_challenge")
	tmpl2FASetup       = loadAuthTemplate("TwoFactorSetup.kiw", "2fa_setup")
	tmplLogout         = loadAuthTemplate("Logout.kiw", "logout")
	tmplAccount        = loadAuthTemplate("Account.kiw", "account")
)
