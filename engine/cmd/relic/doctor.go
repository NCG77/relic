package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/NCG77/relic/engine/internal/doctor"
)

func runDoctor(args []string, stdout, stderr io.Writer) int {
	var dir string
	var jsonOutput bool

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case isHelpFlag(arg):
			fmt.Fprintln(stdout, "Usage: relic doctor [--dir <path>] [--json]")
			return 0
		case arg == "--dir" || strings.HasPrefix(arg, "--dir="):
			val, nextIdx, err := readFlagValue(args, i, "--dir")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			dir = val
		case arg == "--json":
			jsonOutput = true
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "error: unknown flag %q\n", arg)
			return 2
		default:
			fmt.Fprintf(stderr, "error: unexpected argument %q\nUsage: relic doctor [--dir <path>] [--json]\n", arg)
			return 2
		}
	}

	report := doctor.Run(doctor.Options{Dir: dir})
	if jsonOutput {
		data, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			fmt.Fprintf(stderr, "error: encode doctor report: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, string(data))
	} else {
		doctor.FormatText(stdout, report)
	}

	if report.HasFailures() {
		return 1
	}
	return 0
}
