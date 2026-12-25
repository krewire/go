// Package-level file for the fullstack monolith (VariantApp): the canonical
// domain-first single-app template set and equip wiring.
// - app_templates.go: go.mod, cmd/<app>/main.go, README, .env.example
// - app_internal.go: app/config, app/providers, routes
// - app_web.go: views layouts/pages/components/theme
// - app_assets.go: public/embed.go, public/assets css/js
// - governance.go: .editorconfig, .gitattributes, SECURITY.md, CHANGELOG.md, home domain slice
package scaffold

import (
	"fmt"
	"os"
	"os/exec"
)

// buildSingleAppFiles returns the canonical domain-first file set for one Go app.
func buildSingleAppFiles(name, module, version, localPath string) []file {
	slug := appSlug(name)
	files := []file{
		{goModFile, goModTemplate(module, version, localPath)},
		{krewireYamlFile, krewireYamlTemplate(slug, "app")},
		{"cmd/" + slug + "/main.go", cmdMainTemplate(module)},
		{"app/config/config.go", internalConfigTemplate()},
		{"app/config/logging.go", appLoggingConfigTemplate()},
		{"app/config/config_test.go", appConfigTestTemplate()},
		{"app/providers/app_provider.go", internalAppProviderTemplate(module)},
		{"app/providers/app.go", internalAppTemplate(module)},
		{"routes/web.go", routesWebTemplate()},
		{"routes/api.go", routesAPITemplate()},
		{"routes/mcp.go", routesMCPTemplate()},
		{"views/layouts/shell.go", webLayoutsShellTemplate()},
		{"views/pages/pages.go", webPagesTemplate()},
		{"views/components/components.go", webComponentsTemplate()},
		{"views/theme/theme.go", webThemeTemplate()},
		{"public/embed.go", assetsEmbedTemplate()},
		{"public/assets/app.css", publicCssTemplate()},
		{"public/assets/app.js", publicJsTemplate()},
		{"lang/en/common.json", langCommonJSON("en", name)},
		{"lang/id/common.json", langCommonJSON("id", name)},
		{".editorconfig", editorconfigTemplate()},
		{".gitattributes", gitattributesTemplate()},
		{gitignoreFile, gitignoreTemplate(slug)},
		{".env.example", dotenvExampleTemplate(name)},
		{".env", dotenvExampleTemplate(name)},
		{"README.md", readmeTemplate(name)},
		{"SECURITY.md", securityTemplate(name)},
		{"CHANGELOG.md", changelogTemplate(name)},
	}
	files = append(files, homeDomainFiles(module)...)
	return files
}

// equipApp shapes the bootstrap project into a canonical domain-first fullstack app.
func equipApp(opts EquipOptions) ([]string, error) {
	if opts.Module == "" {
		return nil, fmt.Errorf("equip app: module path is required (read from go.mod)")
	}
	if opts.Name == "" {
		return nil, fmt.Errorf("equip app: project name is required")
	}
	version := opts.Version
	if version == "" {
		version = "latest"
	}

	cwd, _ := os.Getwd()
	localPath := detectLocalModulePath(cwd)

	files := buildSingleAppFiles(opts.Name, opts.Module, version, localPath)
	report, err := writeVariant(opts.Dir, files)
	if err != nil {
		return nil, err
	}
	if err := removeBootstrapMain(opts.Dir); err != nil {
		return nil, err
	}
	cmd := exec.Command("go", "mod", "tidy")
	cmd.Dir = opts.Dir
	_ = cmd.Run()
	return report, nil
}
