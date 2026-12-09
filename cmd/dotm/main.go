/*
 Copyright (C) 2026 fkzys <fkzys@proton.me>
                    https://github.com/fkzys/dotm

 SPDX-License-Identifier: AGPL-3.0-or-later

 You should have received a copy of the GNU Affero General Public License
 along with this program.  If not, see <https://www.gnu.org/licenses/>.
*/

package main

import (
	"fmt"
	"os"
	"path/filepath"

	"dotm/internal/config"
	"dotm/internal/engine"
	"dotm/internal/prompt"
)

const configName = "dotm.toml"

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "dotm: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	args := os.Args[1:]

	if len(args) == 0 {
		return usageError()
	}

	for _, a := range args {
		switch a {
		case "-v", "-V", "--version":
			cmdVersion()
			return nil
		}
	}

	cmd := args[0]
	flags := args[1:]

	switch cmd {
	case "init":
		return cmdInit()
	case "apply":
		return cmdApply(flags)
	case "diff":
		return cmdDiff(flags)
	case "status":
		return cmdStatus(flags)
	case "reset":
		return cmdReset(flags)
	case "help", "--help", "-h":
		if len(flags) > 0 && flags[0] == "reset" {
			fmt.Println(`Usage: dotm reset <name> [name...]
       dotm reset --all

Reset cached prompt value(s). Run dotm init to re-answer prompts.

Arguments:
  NAME     One or more prompt names to reset
  --all    Reset all cached values`)
			return nil
		}
		printUsage()
		return nil
	case "version", "--version", "-V":
		cmdVersion()
		return nil
	default:
		return fmt.Errorf("unknown command %q\nrun 'dotm help' for usage", cmd)
	}
}

func cmdInit() error {
	sourceDir, err := findSourceDir()
	if err != nil {
		return err
	}

	cfg, err := config.Load(filepath.Join(sourceDir, configName))
	if err != nil {
		return err
	}

	state, err := prompt.LoadState(sourceDir)
	if err != nil {
		return err
	}

	changed, err := prompt.Resolve(cfg, state, os.Stdin, os.Stdout)
	if err != nil {
		return err
	}

	if changed {
		if err := state.Save(sourceDir); err != nil {
			return fmt.Errorf("save state: %w", err)
		}
	}

	fmt.Printf("\ndotm initialized\n")
	fmt.Printf("  source: %s\n", sourceDir)
	if cfg.Dest != "" {
		fmt.Printf("  dest:   %s\n", cfg.Dest)
	}
	if len(cfg.Managers) > 0 {
		fmt.Printf("  managers: %d\n", len(cfg.Managers))
	}
	fmt.Printf("  state:  %s\n", prompt.FormatStateFile(sourceDir))

	if len(state.Data) > 0 {
		fmt.Printf("\n  data:\n")
		for k, v := range state.Data {
			fmt.Printf("    %s = %s\n", k, prompt.FormatPromptValue(v))
		}
	}

	return nil
}

func cmdApply(flags []string) error {
	flags, scope, err := engine.ParseScope(flags)
	if err != nil {
		return err
	}

	dryRun := false
	verbose := false
	for _, f := range flags {
		switch f {
		case "-n", "--dry-run":
			dryRun = true
		case "--verbose":
			verbose = true
		default:
			return fmt.Errorf("unknown flag %q for apply", f)
		}
	}

	sourceDir, cfg, state, changed, err := setupEngine()
	if err != nil {
		return err
	}

	eng, err := engine.New(cfg, state, sourceDir, dryRun)
	if err != nil {
		return err
	}
	eng.SetVerbose(verbose)

	if err := eng.Apply(scope); err != nil {
		return err
	}

	if changed || !dryRun {
		if err := state.Save(sourceDir); err != nil {
			return fmt.Errorf("save state: %w", err)
		}
	}

	return nil
}

func cmdDiff(flags []string) error {
	flags, scope, err := engine.ParseScope(flags)
	if err != nil {
		return err
	}
	if len(flags) > 0 {
		return fmt.Errorf("unknown flag %q for diff", flags[0])
	}

	sourceDir, cfg, state, _, err := setupEngine()
	if err != nil {
		return err
	}

	eng, err := engine.New(cfg, state, sourceDir, false)
	if err != nil {
		return err
	}

	return eng.Diff(scope)
}

func cmdStatus(flags []string) error {
	flags, scope, err := engine.ParseScope(flags)
	if err != nil {
		return err
	}

	verbose := false
	quiet := false
	for _, f := range flags {
		switch f {
		case "--verbose":
			verbose = true
		case "-q", "--quiet":
			quiet = true
		default:
			return fmt.Errorf("unknown flag %q for status", f)
		}
	}

	sourceDir, cfg, state, _, err := setupEngine()
	if err != nil {
		return err
	}

	eng, err := engine.New(cfg, state, sourceDir, false)
	if err != nil {
		return err
	}

	report, err := eng.Status(scope, verbose)
	if err != nil {
		return err
	}

	if quiet {
		if report.HasProblems() {
			os.Exit(1)
		}
		return nil //nolint:unreachable // quiet mode with problems: exit above
	}

	engine.PrintReport(report, verbose, scope)

	if !verbose && !report.HasProblems() {
		fmt.Println("  all clean")
	}

	return nil
}

// setupEngine locates the source dir, loads config and state, resolves prompts,
// and returns everything needed to create an engine.
func setupEngine() (string, *config.Config, *prompt.State, bool, error) {
	sourceDir, err := findSourceDir()
	if err != nil {
		return "", nil, nil, false, err
	}

	cfg, err := config.Load(filepath.Join(sourceDir, configName))
	if err != nil {
		return "", nil, nil, false, err
	}

	state, err := prompt.LoadState(sourceDir)
	if err != nil {
		return "", nil, nil, false, err
	}

	changed, err := prompt.Resolve(cfg, state, os.Stdin, os.Stdout)
	if err != nil {
		return "", nil, nil, false, err
	}

	return sourceDir, cfg, state, changed, nil
}

// findSourceDir walks up from the current directory looking for dotm.toml.
func findSourceDir() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}

	for {
		candidate := filepath.Join(dir, configName)
		if _, err := os.Stat(candidate); err == nil {
			return dir, nil
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}

	return "", fmt.Errorf("%s not found in current directory or any parent", configName)
}

func usageError() error {
	return fmt.Errorf("no command specified\nrun 'dotm help' for usage")
}

func cmdReset(flags []string) error {
	if len(flags) == 0 {
		return fmt.Errorf("reset requires prompt names or --all\nrun 'dotm help reset' for usage")
	}

	all := false
	var names []string
	for _, f := range flags {
		switch f {
		case "--all":
			all = true
		default:
			names = append(names, f)
		}
	}

	if all && len(names) > 0 {
		return fmt.Errorf("cannot mix --all with prompt names")
	}

	sourceDir, err := findSourceDir()
	if err != nil {
		return err
	}

	state, err := prompt.LoadState(sourceDir)
	if err != nil {
		return err
	}

	if all {
		state.Data = make(map[string]any)
	} else {
		for _, name := range names {
			if _, ok := state.Data[name]; !ok {
				return fmt.Errorf("prompt %q not found in state", name)
			}
			delete(state.Data, name)
		}
	}

	if err := state.Save(sourceDir); err != nil {
		return fmt.Errorf("save state: %w", err)
	}

	if all {
		fmt.Println("All prompts reset.")
	} else {
		for _, name := range names {
			fmt.Printf("Prompt %q reset.\n", name)
		}
	}

	return nil
}

func printUsage() {
	fmt.Print(`dotm — dotfiles, packages, and services manager

Usage:
  dotm <command> [flags]

Commands:
  init             Run prompts interactively and create state cache
  apply            Apply files, symlinks, perms, and scripts
  apply -n         Dry run — show what would be done without writing
  apply --verbose  Print each action while applying
  apply pkgs       Apply only packages
  apply services   Apply only services
  apply files      Apply only files (same as default)
  apply --all      Apply everything (files + pkgs + services)
  diff             Show unified diff between source and dest
  diff pkgs        Show packages that would be installed/removed
  diff services    Show services that would be enabled/disabled
  diff --all       Show all diffs (files + pkgs + services)
  status           Show sync state of managed files
  status pkgs      Show only package status
  status services  Show only service status
  status files     Show only file sync state (same as default)
  status --verbose Show all files including clean ones
  status -q        Exit 1 if any problems, no output
  status --all     Show all statuses (files + pkgs + services)
  reset NAME       Reset cached prompt value(s)
  reset --all      Reset all cached values
  version          Print version and exit
  help             Show this help

-v, -V, and --version print the version from anywhere in the command line.

Scope words (files, pkgs, services) can be combined:
  status files pkgs    Show files and packages
  apply files pkgs     Apply files and packages
  status --all         Show everything

dotm looks for dotm.toml in the current directory or any parent.
`)
}
