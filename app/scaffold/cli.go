// Package-level file for the command-line application (VariantCLI): kiw
// init --cli scaffolds a CLI built on pkg/tui + the foundation packages, mirroring
// the krew CLI's own layout (root main.go + internal/commands).
package scaffold

import (
	"fmt"
	"os"
)

// equipCLI shapes the bootstrap project into a command-line application. The root
// main.go becomes the tui.App harness, commands live under
// internal/commands, and go.mod is upgraded in place with pinned requires.
func equipCLI(opts EquipOptions) ([]string, error) {
	if opts.Module == "" {
		return nil, fmt.Errorf("equip cli: module path is required (read from go.mod)")
	}
	if opts.Name == "" {
		return nil, fmt.Errorf("equip cli: project name is required")
	}
	version := opts.Version
	if version == "" {
		version = "latest"
	}

	cwd, _ := os.Getwd()
	localPath := detectLocalModulePath(cwd)

	files := []file{
		{goModFile, goModTemplate(opts.Module, version, localPath)},
		{mainGo, cliMainTemplate(opts.Module, opts.Name)},
		{"internal/commands/commands.go", cliCommandsTemplate(opts.Name)},
		{"internal/config/config.go", cliConfigTemplate()},
		{"README.md", cliReadmeTemplate(opts.Name)},
		{gitignoreFile, gitignoreTemplate(opts.Name)},
	}
	return writeVariant(opts.Dir, files)
}

func cliKrewireYamlTemplate(name string) string {
	return "project:\n  name: " + name + "\n  version: 0.1.0\n"
}

func cliMainTemplate(module, name string) string {
	return fmt.Sprintf(`// Entry point: build the CLI app and run it.
package main

import (
	"fmt"
	"os"

	"pkg.krewire.com/go/tui/core"
	"%s/internal/commands"
	"%s/internal/config"
)

const version = "0.1.0"

// Signature is the ecosystem watermark embedded into the binary at compile time via -ldflags.
var Signature = "build with krewire"

func main() {
	if _, err := config.LoadMetadata(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	app := tui.NewApp("%s", version).
		Command(tui.NewCommand("hello", "print a greeting", nil, commands.Hello))
	os.Exit(int(app.Run(os.Args[1:])))
}
`, module, module, name)
}

func cliCommandsTemplate(name string) string {
	return fmt.Sprintf(`// Package commands implements the %s CLI sub-commands.
package commands

import (
	"flag"
	"fmt"

	"pkg.krewire.com/go/core/errors"
)

// Hello prints a friendly greeting.
func Hello(_ *flag.FlagSet) errs.ExitCode {
	fmt.Println("hello, %s")
	return errs.ExitCodeSuccess
}
`, name, name)
}

func cliReadmeTemplate(name string) string {
	return fmt.Sprintf(`# %s

A Krewire CLI project scaffolded by the [krew CLI](https://github.com/krewire/krew).

Built on the [Krewire Ecosystem](https://github.com/krewire/go).

## Getting Started

	go run . hello

## Building

	go build -o ./%s .

## Testing

	go test ./...
`, name, name)
}

func cliConfigTemplate() string {
	return "// Package config defines the typed CLI configuration\n" +
		"// using zero-config defaults and environment overrides.\n" +
		"package config\n\n" +
		"import (\n" +
		"\t\"fmt\"\n" +
		"\t\"os\"\n\n" +
		"\trconfig \"pkg.krewire.com/go/core/config\"\n" +
		"\tvalidation \"pkg.krewire.com/go/security/validation\"\n" +
		")\n\n" +
		"// Metadata holds zero-config CLI metadata.\n" +
		"type Metadata struct {\n" +
		"\tProject Project `yaml:\"project\"`\n" +
		"}\n\n" +
		"// Project holds the project metadata section.\n" +
		"type Project struct {\n" +
		"\tName    string `yaml:\"name\" validate:\"required\"`\n" +
		"\tVersion string `yaml:\"version\"`\n" +
		"}\n\n" +
		"// LoadMetadata returns zero-config metadata overlaid with environment variables and\n" +
		"// validated.\n" +
		"func LoadMetadata() (*Metadata, error) {\n" +
		"\tconfig := &Metadata{\n" +
		"\t\tProject: Project{Name: \"cli\", Version: \"0.1.0\"},\n" +
		"\t}\n" +
		"\tif err := rconfig.Override(config, os.LookupEnv); err != nil {\n" +
		"\t\treturn nil, err\n" +
		"\t}\n" +
		"\tif err := validation.Struct(config); err != nil {\n" +
		"\t\treturn nil, fmt.Errorf(\"config: %w\", err)\n" +
		"\t}\n" +
		"\treturn config, nil\n" +
		"}\n"
}
