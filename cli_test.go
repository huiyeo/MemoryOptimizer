package main

import "testing"

func TestParseCLIArgs(t *testing.T) {
	opts, err := parseCLIArgs(nil)
	if err != nil {
		t.Fatalf("empty args err = %v", err)
	}
	if opts.Tier != TierBalanced || opts.Once || opts.NoElevate || opts.Replace {
		t.Fatalf("default opts = %+v", opts)
	}

	opts, err = parseCLIArgs([]string{"--once", "--no-elevate", "--tier=aggressive"})
	if err != nil {
		t.Fatalf("valid args err = %v", err)
	}
	if !opts.Once || !opts.NoElevate || opts.Tier != TierAggressive {
		t.Fatalf("parsed opts = %+v", opts)
	}

	opts, err = parseCLIArgs([]string{"--tier", "LIGHT", "--replace"})
	if err != nil {
		t.Fatalf("space tier err = %v", err)
	}
	if opts.Tier != TierLight || !opts.Replace {
		t.Fatalf("parsed opts = %+v", opts)
	}

	if _, err := parseCLIArgs([]string{"--tier=invalid"}); err == nil {
		t.Fatalf("expected error for unknown tier")
	}
	if _, err := parseCLIArgs([]string{"--tier"}); err == nil {
		t.Fatalf("expected error for missing tier value")
	}
}

func TestParseCLIArgsRejectsRemovedCLIFlagAndUnknownFlags(t *testing.T) {
	if _, err := parseCLIArgs([]string{"--cli"}); err == nil {
		t.Fatalf("expected --cli to be rejected after removal (ADR-0004)")
	}
	if _, err := parseCLIArgs([]string{"--typo"}); err == nil {
		t.Fatalf("expected unknown flag --typo to be rejected")
	}
}
