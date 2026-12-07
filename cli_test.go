package main

import "testing"

func TestParseCLIArgs(t *testing.T) {
	opts, err := parseCLIArgs(nil)
	if err != nil {
		t.Fatalf("empty args err = %v", err)
	}
	if opts.Tier != TierBalanced || opts.CLI || opts.Once || opts.NoElevate {
		t.Fatalf("default opts = %+v", opts)
	}

	opts, err = parseCLIArgs([]string{"--once", "--no-elevate", "--tier=aggressive"})
	if err != nil {
		t.Fatalf("valid args err = %v", err)
	}
	if !opts.Once || !opts.NoElevate || opts.CLI || opts.Tier != TierAggressive {
		t.Fatalf("parsed opts = %+v", opts)
	}

	opts, err = parseCLIArgs([]string{"--cli", "--tier", "LIGHT", "--replace"})
	if err != nil {
		t.Fatalf("cli space tier err = %v", err)
	}
	if !opts.CLI || opts.Tier != TierLight || !opts.Replace {
		t.Fatalf("parsed opts = %+v", opts)
	}

	if _, err := parseCLIArgs([]string{"--tier=invalid"}); err == nil {
		t.Fatalf("expected error for unknown tier")
	}
	if _, err := parseCLIArgs([]string{"--tier"}); err == nil {
		t.Fatalf("expected error for missing tier value")
	}
}

func TestParseCLIArgsPreservesCLIFlagOnEarlierError(t *testing.T) {
	opts, err := parseCLIArgs([]string{"--tier=bad", "--cli"})
	if err == nil {
		t.Fatalf("expected error for invalid tier")
	}
	if !opts.CLI {
		t.Fatalf("opts.CLI = false, want true so CLI error can attach parent console")
	}
}

func TestParseCLIArgsRejectsUnknownFlag(t *testing.T) {
	opts, err := parseCLIArgs([]string{"--typo", "--cli"})
	if err == nil {
		t.Fatalf("expected error for unknown flag --typo")
	}
	if !opts.CLI {
		t.Fatalf("opts.CLI = false, want true when --cli follows unknown flag")
	}
}
