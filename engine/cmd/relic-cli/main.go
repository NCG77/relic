package main

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/NCG77/relic/engine/internal/compiler"
	"github.com/NCG77/relic/engine/internal/skill"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return 2
	}

	switch args[0] {
	case "-h", "--help", "help":
		printUsage(stdout)
		return 0
	case "validate":
		return runValidate(args[1:], stdout, stderr)
	case "compile":
		return runCompile(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown command %q\n\n", args[0])
		printUsage(stderr)
		return 2
	}
}

func runValidate(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Fprintln(stdout, "Usage: relic-cli validate <dir>")
		return 0
	}
	if len(args) != 1 {
		fmt.Fprintln(stderr, "Usage: relic-cli validate <dir>")
		return 2
	}

	dir := args[0]
	brain, valErrs, err := skill.ValidateBrainDir(dir)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	if len(valErrs) > 0 {
		fmt.Fprintf(stderr, "Validation failed for %s (%d error(s)):\n", dir, len(valErrs))
		for _, ve := range valErrs {
			fmt.Fprintf(stderr, "  - %s\n", ve.Error())
		}
		return 1
	}

	fmt.Fprintf(stdout, "Valid brain: %s (%d skill(s))\n", brain.Dir, len(brain.Skills))
	return 0
}

func runCompile(args []string, stdout, stderr io.Writer) int {
	dir, outDir, helpRequested, err := parseCompileArgs(args)
	if helpRequested {
		fmt.Fprintln(stdout, "Usage: relic-cli compile <dir> [--out <out-dir>]")
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\nUsage: relic-cli compile <dir> [--out <out-dir>]\n", err)
		return 2
	}

	res, err := compiler.Compile(dir, outDir)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "Compiled %s -> %s\n", res.Brain.Dir, res.OutDir)
	fmt.Fprintf(stdout, "  - %s\n", res.BrainFull)
	fmt.Fprintf(stdout, "  - %s\n", res.LLMsTxt)
	profiles := make([]string, 0, len(res.ProfileFiles))
	for profile := range res.ProfileFiles {
		profiles = append(profiles, profile)
	}
	sort.Strings(profiles)
	for _, profile := range profiles {
		fmt.Fprintf(stdout, "  - %s (%s)\n", res.ProfileFiles[profile], profile)
	}
	return 0
}

func parseCompileArgs(args []string) (dir, outDir string, help bool, err error) {
	outDir = "dist"
	var positional []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-h" || arg == "--help":
			return "", "", true, nil
		case arg == "--out" || arg == "-o":
			if i+1 >= len(args) {
				return "", "", false, fmt.Errorf("flag %s requires a value", arg)
			}
			i++
			outDir = args[i]
		case strings.HasPrefix(arg, "--out="):
			outDir = strings.TrimPrefix(arg, "--out=")
			if outDir == "" {
				return "", "", false, fmt.Errorf("flag --out= requires a non-empty value")
			}
		case strings.HasPrefix(arg, "-o="):
			outDir = strings.TrimPrefix(arg, "-o=")
			if outDir == "" {
				return "", "", false, fmt.Errorf("flag -o= requires a non-empty value")
			}
		case strings.HasPrefix(arg, "-"):
			return "", "", false, fmt.Errorf("unknown flag %q", arg)
		default:
			positional = append(positional, arg)
		}
	}

	if len(positional) == 0 {
		return "", "", false, fmt.Errorf("missing required <dir> argument")
	}
	if len(positional) > 1 {
		return "", "", false, fmt.Errorf("unexpected extra argument %q", positional[1])
	}
	if strings.TrimSpace(outDir) == "" {
		return "", "", false, fmt.Errorf("output directory cannot be empty")
	}

	return positional[0], outDir, false, nil
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "relic-cli — validate and compile Relic brain repositories")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  relic-cli validate <dir>")
	fmt.Fprintln(w, "  relic-cli compile <dir> [--out <out-dir>]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Commands:")
	fmt.Fprintln(w, "  validate   Validate AGENTS.md and skills/*/SKILL.md against the Agent Skills Spec")
	fmt.Fprintln(w, "  compile    Compile a brain directory into brain-full.md, llms.txt, and profiles/*.md")
}
