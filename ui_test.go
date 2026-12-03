package main

import "testing"

func TestFormatFreedClampsToZero(t *testing.T) {
	if got := formatFreed(-4096); got != "0 MB" {
		t.Fatalf("negative freed = %q, want %q", got, "0 MB")
	}
	if got := formatFreed(0); got != "0 MB" {
		t.Fatalf("zero freed = %q, want %q", got, "0 MB")
	}
	if got := formatFreed(1536 * 1024 * 1024); got != "1.50 GB" {
		t.Fatalf("1.5 GiB freed = %q, want %q", got, "1.50 GB")
	}
}
