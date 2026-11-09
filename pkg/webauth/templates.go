package webauth

import (
	"embed"
	"fmt"
	"html/template"
	"strings"

	"github.com/krewire/krewire/pkg/kiw"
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

//go:embed templates/*.kiw
var templatesFS embed.FS

func loadKiwTemplate(filename, tmplName string) *template.Template {
	content, err := templatesFS.ReadFile("templates/" + filename)
	if err != nil {
		panic(fmt.Sprintf("failed to read %s: %v", filename, err))
	}
	mod, err := kiw.ParseKiw(string(content))
	if err != nil {
		panic(fmt.Sprintf("failed to parse kiw %s: %v", filename, err))
	}

	htmlContent := mod.Body
	if len(mod.Styles) > 0 {
		styleTag := "<style>\n" + strings.Join(mod.Styles, "\n") + "\n</style>\n"
		if strings.Contains(htmlContent, "</head>") {
			htmlContent = strings.Replace(htmlContent, "</head>", styleTag+"</head>", 1)
		} else {
			htmlContent = styleTag + htmlContent
		}
	}

	return template.Must(template.New(tmplName).Parse(htmlContent))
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
