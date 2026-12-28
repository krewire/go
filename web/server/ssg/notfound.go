package ssg

import (
	"os"
	"path/filepath"
)

// DefaultNotFoundHTML is the canonical fallback 404 page emitted when a site
// does not define its own /404.html or /404 route. It uses the shared Krewire
// UI stylesheet with zero inline styles or scripts.
const DefaultNotFoundHTML = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>404 — Page Not Found</title>
  <link rel="stylesheet" href="/assets/krewire.css">
</head>
<body class="bg-bg text-fg min-h-screen flex items-center justify-center p-6">
  <main class="card max-w-md w-full p-8 text-center">
    <p class="badge badge-primary mb-4">404</p>
    <h1 class="text-2xl font-bold mb-2">Page not found</h1>
    <p class="text-sm text-muted mb-6">The page you requested could not be found.</p>
    <a href="/" class="btn btn-primary">Back to home</a>
  </main>
</body>
</html>
`

func (s *Site) hasCustomNotFound() bool {
	for _, p := range s.pages {
		if p.Path == "/404.html" || p.Path == "/404" {
			return true
		}
	}
	return false
}

func (s *Site) writeDefaultNotFound(outDir string) (string, error) {
	if s.hasCustomNotFound() {
		return "", nil
	}
	const rel = "404.html"
	out := filepath.Join(outDir, rel)
	if existing, err := os.ReadFile(out); err == nil && string(existing) == DefaultNotFoundHTML {
		return "", nil
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(out, []byte(DefaultNotFoundHTML), 0o644); err != nil {
		return "", err
	}
	return rel, nil
}
