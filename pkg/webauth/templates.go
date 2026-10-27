package webauth

import (
	"html/template"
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
}

const baseStyles = `
<style>
  :root {
    --bg-page: #0f172a;
    --bg-card: #1e293b;
    --border-card: #334155;
    --text-primary: #f8fafc;
    --text-secondary: #94a3b8;
    --primary: #3b82f6;
    --primary-hover: #2563eb;
    --danger-bg: #451a1a;
    --danger-border: #7f1d1d;
    --danger-text: #fca5a5;
    --success-bg: #143520;
    --success-border: #14532d;
    --success-text: #86efac;
    --input-bg: #0f172a;
    --input-border: #334155;
  }
  * { box-sizing: border-box; margin: 0; padding: 0; font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, Helvetica, Arial, sans-serif; }
  body { background-color: var(--bg-page); color: var(--text-primary); display: flex; align-items: center; justify-content: center; min-height: 100vh; padding: 1.5rem; }
  .auth-card { background-color: var(--bg-card); border: 1px solid var(--border-card); border-radius: 1rem; width: 100%; max-width: 440px; padding: 2.5rem; box-shadow: 0 20px 25px -5px rgba(0, 0, 0, 0.5), 0 8px 10px -6px rgba(0, 0, 0, 0.5); }
  .auth-header { text-align: center; margin-bottom: 2rem; }
  .brand-logo { font-size: 1.5rem; font-weight: 800; color: #60a5fa; letter-spacing: -0.025em; text-decoration: none; display: inline-block; margin-bottom: 0.5rem; }
  .auth-title { font-size: 1.25rem; font-weight: 600; color: var(--text-primary); margin-bottom: 0.25rem; }
  .auth-subtitle { font-size: 0.875rem; color: var(--text-secondary); }
  .alert { padding: 0.75rem 1rem; border-radius: 0.5rem; font-size: 0.875rem; margin-bottom: 1.25rem; }
  .alert-danger { background-color: var(--danger-bg); border: 1px solid var(--danger-border); color: var(--danger-text); }
  .alert-success { background-color: var(--success-bg); border: 1px solid var(--success-border); color: var(--success-text); }
  .form-group { margin-bottom: 1.25rem; }
  .form-label { display: block; font-size: 0.875rem; font-weight: 500; color: var(--text-primary); margin-bottom: 0.5rem; }
  .form-input { width: 100%; padding: 0.75rem 1rem; font-size: 0.925rem; background-color: var(--input-bg); border: 1px solid var(--input-border); border-radius: 0.5rem; color: var(--text-primary); outline: none; transition: border-color 0.15s ease; }
  .form-input:focus { border-color: var(--primary); }
  .form-options { display: flex; justify-content: space-between; align-items: center; font-size: 0.875rem; margin-bottom: 1.5rem; }
  .form-link { color: #60a5fa; text-decoration: none; font-size: 0.875rem; }
  .form-link:hover { text-decoration: underline; }
  .btn-primary { width: 100%; padding: 0.75rem 1.25rem; background-color: var(--primary); color: #ffffff; font-weight: 600; font-size: 0.95rem; border: none; border-radius: 0.5rem; cursor: pointer; transition: background-color 0.15s ease; }
  .btn-primary:hover { background-color: var(--primary-hover); }
  .divider { display: flex; align-items: center; text-align: center; margin: 1.5rem 0; color: var(--text-secondary); font-size: 0.75rem; text-transform: uppercase; letter-spacing: 0.05em; }
  .divider::before, .divider::after { content: ''; flex: 1; border-bottom: 1px solid var(--border-card); }
  .divider span { padding: 0 0.75rem; }
  .sso-buttons { display: flex; flex-direction: column; gap: 0.75rem; }
  .btn-sso { width: 100%; display: flex; align-items: center; justify-content: center; gap: 0.75rem; padding: 0.65rem 1rem; background-color: var(--input-bg); border: 1px solid var(--border-card); border-radius: 0.5rem; color: var(--text-primary); font-size: 0.875rem; font-weight: 500; cursor: pointer; text-decoration: none; transition: background-color 0.15s ease; }
  .btn-sso:hover { background-color: #1e293b; }
  .auth-footer { text-align: center; margin-top: 1.75rem; font-size: 0.875rem; color: var(--text-secondary); }
  .auth-footer a { color: #60a5fa; text-decoration: none; font-weight: 500; }
  .code-block { background: #0b1120; padding: 1rem; border-radius: 0.5rem; font-family: monospace; font-size: 1.1rem; letter-spacing: 0.1em; text-align: center; margin-bottom: 1rem; border: 1px dashed #334155; }
  .backup-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 0.5rem; background: #0b1120; padding: 1rem; border-radius: 0.5rem; font-family: monospace; font-size: 0.875rem; text-align: center; margin: 1rem 0; }
</style>
`

const loginHTML = `<!DOCTYPE html>
<html lang="id">
<head>
  <meta charset="UTF-8">
  <meta name="viewport" content="width=device-width, initial-scale=1.0">
  <title>{{ .Title }} - {{ .BrandName }}</title>
  ` + baseStyles + `
</head>
<body>
  <div class="auth-card">
    <div class="auth-header">
      <a href="/" class="brand-logo">{{ .BrandName }}</a>
      <h1 class="auth-title">Masuk ke Akun Anda</h1>
      <p class="auth-subtitle">Masukkan email dan password untuk melanjutkan</p>
    </div>

    {{ if .ErrorMessage }}
      <div class="alert alert-danger">{{ .ErrorMessage }}</div>
    {{ end }}
    {{ if .SuccessMessage }}
      <div class="alert alert-success">{{ .SuccessMessage }}</div>
    {{ end }}

    <form method="POST" action="/login">
      <input type="hidden" name="return_to" value="{{ .ReturnTo }}">
      <div class="form-group">
        <label class="form-label" for="email">Alamat Email</label>
        <input class="form-input" type="email" id="email" name="email" value="{{ .Email }}" required autocomplete="email" placeholder="nama@perusahaan.com">
      </div>
      <div class="form-group">
        <div style="display: flex; justify-content: space-between; margin-bottom: 0.5rem;">
          <label class="form-label" for="password" style="margin-bottom: 0;">Password</label>
          <a href="/forgot-password" class="form-link">Lupa password?</a>
        </div>
        <input class="form-input" type="password" id="password" name="password" required autocomplete="current-password" placeholder="••••••••">
      </div>
      <button type="submit" class="btn-primary">Masuk</button>
    </form>

    <div class="divider"><span>atau lanjutkan dengan</span></div>

    <div class="sso-buttons">
      <a href="/sso/google" class="btn-sso">
        <svg width="18" height="18" viewBox="0 0 24 24"><path fill="#EA4335" d="M12 5c1.6 0 3 .6 4.1 1.7l3.1-3.1C17.3 1.8 14.8 1 12 1 7.5 1 3.7 3.6 1.9 7.3l3.7 2.9C6.5 7.4 9 5 12 5z"/><path fill="#4285F4" d="M23.5 12.3c0-.8-.1-1.7-.2-2.3H12v4.5h6.5c-.3 1.5-1.1 2.8-2.4 3.7l3.7 2.9c2.2-2 3.7-5 3.7-8.8z"/><path fill="#FBBC05" d="M5.6 14.8c-.2-.7-.4-1.5-.4-2.3s.2-1.6.4-2.3L1.9 7.3C.7 9.7 0 12 0 12s.7 2.3 1.9 4.7l3.7-2.9z"/><path fill="#34A853" d="M12 23c3.2 0 6-1.1 8-3l-3.7-2.9c-1.1.7-2.5 1.2-4.3 1.2-3 0-5.5-2.4-6.4-5.2L1.9 16C3.7 19.7 7.5 23 12 23z"/></svg>
        Google
      </a>
      <a href="/sso/github" class="btn-sso">
        <svg width="18" height="18" fill="currentColor" viewBox="0 0 24 24"><path fill-rule="evenodd" clip-rule="evenodd" d="M12 2C6.477 2 2 6.484 2 12.017c0 4.425 2.865 8.18 6.839 9.504.5.092.682-.217.682-.483 0-.237-.008-.868-.013-1.703-2.782.605-3.369-1.343-3.369-1.343-.454-1.158-1.11-1.466-1.11-1.466-.908-.62.069-.608.069-.608 1.003.07 1.53 1.032 1.53 1.032.892 1.53 2.341 1.088 2.91.832.092-.647.35-1.088.636-1.338-2.22-.253-4.555-1.113-4.555-4.951 0-1.093.39-1.988 1.029-2.688-.103-.253-.446-1.272.098-2.65 0 0 .84-.27 2.75 1.026A9.564 9.564 0 0112 6.844c.85.004 1.705.115 2.504.337 1.909-1.296 2.747-1.027 2.747-1.027.546 1.379.202 2.398.1 2.651.64.7 1.028 1.595 1.028 2.688 0 3.848-2.339 4.695-4.566 4.943.359.309.678.92.678 1.855 0 1.338-.012 2.419-.012 2.747 0 .268.18.58.688.482A10.019 10.019 0 0022 12.017C22 6.484 17.522 2 12 2z"/></svg>
        GitHub
      </a>
    </div>

    <div class="auth-footer">
      Belum punya akun? <a href="/register">Daftar sekarang</a>
    </div>
  </div>
</body>
</html>`

const registerHTML = `<!DOCTYPE html>
<html lang="id">
<head>
  <meta charset="UTF-8">
  <meta name="viewport" content="width=device-width, initial-scale=1.0">
  <title>{{ .Title }} - {{ .BrandName }}</title>
  ` + baseStyles + `
</head>
<body>
  <div class="auth-card">
    <div class="auth-header">
      <a href="/" class="brand-logo">{{ .BrandName }}</a>
      <h1 class="auth-title">Buat Akun Baru</h1>
      <p class="auth-subtitle">Mulai bangun proyek dengan platform Krewire</p>
    </div>

    {{ if .ErrorMessage }}
      <div class="alert alert-danger">{{ .ErrorMessage }}</div>
    {{ end }}

    <form method="POST" action="/register">
      <div class="form-group">
        <label class="form-label" for="name">Nama Lengkap</label>
        <input class="form-input" type="text" id="name" name="name" required autocomplete="name" placeholder="John Doe">
      </div>
      <div class="form-group">
        <label class="form-label" for="email">Alamat Email</label>
        <input class="form-input" type="email" id="email" name="email" value="{{ .Email }}" required autocomplete="email" placeholder="nama@perusahaan.com">
      </div>
      <div class="form-group">
        <label class="form-label" for="password">Password</label>
        <input class="form-input" type="password" id="password" name="password" required autocomplete="new-password" placeholder="Minimal 8 karakter">
      </div>
      <div class="form-group">
        <label class="form-label" for="password_confirm">Konfirmasi Password</label>
        <input class="form-input" type="password" id="password_confirm" name="password_confirm" required autocomplete="new-password" placeholder="Ulangi password">
      </div>
      <button type="submit" class="btn-primary">Daftar Akun</button>
    </form>

    <div class="auth-footer">
      Sudah memiliki akun? <a href="/login">Masuk</a>
    </div>
  </div>
</body>
</html>`

const forgotPasswordHTML = `<!DOCTYPE html>
<html lang="id">
<head>
  <meta charset="UTF-8">
  <meta name="viewport" content="width=device-width, initial-scale=1.0">
  <title>{{ .Title }} - {{ .BrandName }}</title>
  ` + baseStyles + `
</head>
<body>
  <div class="auth-card">
    <div class="auth-header">
      <a href="/" class="brand-logo">{{ .BrandName }}</a>
      <h1 class="auth-title">Lupa Password?</h1>
      <p class="auth-subtitle">Masukkan email Anda dan kami akan mengirimkan tautan untuk menyetel ulang password.</p>
    </div>

    {{ if .ErrorMessage }}
      <div class="alert alert-danger">{{ .ErrorMessage }}</div>
    {{ end }}
    {{ if .SuccessMessage }}
      <div class="alert alert-success">{{ .SuccessMessage }}</div>
    {{ end }}

    <form method="POST" action="/forgot-password">
      <div class="form-group">
        <label class="form-label" for="email">Alamat Email Terdaftar</label>
        <input class="form-input" type="email" id="email" name="email" value="{{ .Email }}" required autocomplete="email" placeholder="nama@perusahaan.com">
      </div>
      <button type="submit" class="btn-primary">Kirim Tautan Reset</button>
    </form>

    <div class="auth-footer">
      Ingat password Anda? <a href="/login">Kembali ke login</a>
    </div>
  </div>
</body>
</html>`

const resetPasswordHTML = `<!DOCTYPE html>
<html lang="id">
<head>
  <meta charset="UTF-8">
  <meta name="viewport" content="width=device-width, initial-scale=1.0">
  <title>{{ .Title }} - {{ .BrandName }}</title>
  ` + baseStyles + `
</head>
<body>
  <div class="auth-card">
    <div class="auth-header">
      <a href="/" class="brand-logo">{{ .BrandName }}</a>
      <h1 class="auth-title">Setel Ulang Password</h1>
      <p class="auth-subtitle">Masukkan password baru untuk akun Anda.</p>
    </div>

    {{ if .ErrorMessage }}
      <div class="alert alert-danger">{{ .ErrorMessage }}</div>
    {{ end }}

    <form method="POST" action="/reset-password">
      <input type="hidden" name="token" value="{{ .Token }}">
      <div class="form-group">
        <label class="form-label" for="password">Password Baru</label>
        <input class="form-input" type="password" id="password" name="password" required autocomplete="new-password" placeholder="Minimal 8 karakter">
      </div>
      <div class="form-group">
        <label class="form-label" for="password_confirm">Konfirmasi Password Baru</label>
        <input class="form-input" type="password" id="password_confirm" name="password_confirm" required autocomplete="new-password" placeholder="Ulangi password baru">
      </div>
      <button type="submit" class="btn-primary">Simpan Password Baru</button>
    </form>

    <div class="auth-footer">
      <a href="/login">Kembali ke login</a>
    </div>
  </div>
</body>
</html>`

const challenge2FAHTML = `<!DOCTYPE html>
<html lang="id">
<head>
  <meta charset="UTF-8">
  <meta name="viewport" content="width=device-width, initial-scale=1.0">
  <title>{{ .Title }} - {{ .BrandName }}</title>
  ` + baseStyles + `
</head>
<body>
  <div class="auth-card">
    <div class="auth-header">
      <a href="/" class="brand-logo">{{ .BrandName }}</a>
      <h1 class="auth-title">Verifikasi Dua Langkah</h1>
      <p class="auth-subtitle">Masukkan 6 digit kode dari aplikasi Google Authenticator atau kode cadangan Anda.</p>
    </div>

    {{ if .ErrorMessage }}
      <div class="alert alert-danger">{{ .ErrorMessage }}</div>
    {{ end }}

    <form method="POST" action="/2fa/challenge">
      <input type="hidden" name="token" value="{{ .Token }}">
      <input type="hidden" name="return_to" value="{{ .ReturnTo }}">
      <div class="form-group">
        <label class="form-label" for="code">Kode Otentikasi (TOTP / Backup Code)</label>
        <input class="form-input" style="font-size: 1.25rem; letter-spacing: 0.25em; text-align: center;" type="text" id="code" name="code" required autocomplete="one-time-code" placeholder="123456" autofocus maxlength="12">
      </div>
      <button type="submit" class="btn-primary">Verifikasi & Lanjutkan</button>
    </form>

    <div class="auth-footer">
      <a href="/login">Batal dan kembali ke login</a>
    </div>
  </div>
</body>
</html>`

const setup2FAHTML = `<!DOCTYPE html>
<html lang="id">
<head>
  <meta charset="UTF-8">
  <meta name="viewport" content="width=device-width, initial-scale=1.0">
  <title>{{ .Title }} - {{ .BrandName }}</title>
  ` + baseStyles + `
</head>
<body>
  <div class="auth-card">
    <div class="auth-header">
      <a href="/" class="brand-logo">{{ .BrandName }}</a>
      <h1 class="auth-title">Aktivasi Otentikasi 2FA</h1>
      <p class="auth-subtitle">Amankan akun Anda dengan Two-Factor Authentication (RFC 6238 TOTP).</p>
    </div>

    {{ if .ErrorMessage }}
      <div class="alert alert-danger">{{ .ErrorMessage }}</div>
    {{ end }}

    <p style="font-size: 0.875rem; color: var(--text-secondary); margin-bottom: 0.75rem;">1. Masukkan kode rahasia ini ke aplikasi authenticator Anda:</p>
    <div class="code-block">{{ .MFASecret }}</div>

    <p style="font-size: 0.875rem; color: var(--text-secondary); margin-bottom: 0.75rem;">2. Simpan kode cadangan darurat berikut di tempat aman:</p>
    <div class="backup-grid">
      {{ range .BackupCodes }}
        <div>{{ . }}</div>
      {{ end }}
    </div>

    <p style="font-size: 0.875rem; color: var(--text-secondary); margin-bottom: 0.75rem;">3. Verifikasi dengan memasukkan 6 digit kode pertama:</p>
    <form method="POST" action="/2fa/setup">
      <input type="hidden" name="secret" value="{{ .MFASecret }}">
      <div class="form-group">
        <input class="form-input" style="font-size: 1.25rem; letter-spacing: 0.25em; text-align: center;" type="text" name="code" required placeholder="000000" maxlength="6">
      </div>
      <button type="submit" class="btn-primary">Aktifkan 2FA Sekarang</button>
    </form>

    <div class="auth-footer">
      <a href="/dashboard">Lewati untuk saat ini</a>
    </div>
  </div>
</body>
</html>`

var (
	tmplLogin          = template.Must(template.New("login").Parse(loginHTML))
	tmplRegister       = template.Must(template.New("register").Parse(registerHTML))
	tmplForgotPassword = template.Must(template.New("forgot").Parse(forgotPasswordHTML))
	tmplResetPassword  = template.Must(template.New("reset").Parse(resetPasswordHTML))
	tmpl2FAChallenge   = template.Must(template.New("2fa_challenge").Parse(challenge2FAHTML))
	tmpl2FASetup       = template.Must(template.New("2fa_setup").Parse(setup2FAHTML))
)
