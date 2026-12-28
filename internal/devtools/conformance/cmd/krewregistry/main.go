// Command krewregistry writes docs/tools/krew/registry.json, the recorded
// krew command registry that conformance/docscheck checks the CLI reference
// against. It reads krew sources with go/ast; it never imports krew, so the
// Core layering rule (no Core module imports the toolchain) holds.
//
//	go run ./cmd/krewregistry -krew ../../../../krew            # write
//	go run ./cmd/krewregistry -krew ../../../../krew -check     # fail on drift
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"pkg.krewire.com/go/internal/devtools/conformance/docscheck"
)

func main() {
	krew := flag.String("krew", "../../../../krew", "path to a krewire/krew checkout")
	check := flag.Bool("check", false, "compare with the recorded registry instead of writing it")
	flag.Parse()
	if err := run(*krew, *check); err != nil {
		fmt.Fprintln(os.Stderr, "krewregistry:", err)
		os.Exit(1)
	}
}

func run(krew string, check bool) error {
	root, err := docscheck.RepoRoot(".")
	if err != nil {
		return err
	}
	reg, err := docscheck.ExtractRegistry(krew)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(reg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	path := filepath.Join(root, docscheck.RegistryFile)
	if check {
		cur, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !bytes.Equal(cur, data) {
			return fmt.Errorf("%s is stale against %s; regenerate with: cd internal/devtools/conformance && go run ./cmd/krewregistry -krew %s", docscheck.RegistryFile, krew, krew)
		}
		fmt.Printf("%s matches %s (%d commands)\n", docscheck.RegistryFile, krew, len(reg.Commands))
		return nil
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return err
	}
	fmt.Printf("wrote %s (%d commands)\n", docscheck.RegistryFile, len(reg.Commands))
	return nil
}
