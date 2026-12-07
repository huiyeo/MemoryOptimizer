package main

import (
	"fmt"
	"strings"
)

type cliOptions struct {
	NoElevate bool
	CLI       bool
	Once      bool
	Replace   bool
	Tier      CleanupTier
}

func parseCLIArgs(args []string) (cliOptions, error) {
	opts := cliOptions{
		Tier: TierBalanced,
	}
	var firstErr error
	setErr := func(err error) {
		if firstErr == nil {
			firstErr = err
		}
	}
	for i := 0; i < len(args); i++ {
		arg := strings.TrimSpace(args[i])
		lower := strings.ToLower(arg)
		switch {
		case lower == "--no-elevate":
			opts.NoElevate = true
		case lower == "--cli":
			opts.CLI = true
		case lower == "--once":
			opts.Once = true
		case lower == "--replace":
			opts.Replace = true
		case strings.HasPrefix(lower, "--tier="):
			val := strings.TrimPrefix(lower, "--tier=")
			tier, ok := ParseCleanupTier(val)
			if !ok {
				setErr(fmt.Errorf("unknown tier: %s", val))
				continue
			}
			opts.Tier = tier
		case lower == "--tier":
			if i+1 >= len(args) {
				setErr(fmt.Errorf("missing value for --tier"))
				continue
			}
			i++
			tier, ok := ParseCleanupTier(args[i])
			if !ok {
				setErr(fmt.Errorf("unknown tier: %s", args[i]))
				continue
			}
			opts.Tier = tier
		default:
			if arg != "" {
				setErr(fmt.Errorf("unknown flag: %s", arg))
			}
		}
	}
	return opts, firstErr
}
