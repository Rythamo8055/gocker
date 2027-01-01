package main

import (
	"slices"
	"testing"
)

func TestParseDNSAddrs(t *testing.T) {
	got, err := parseDNSAddrs("1.1.1.1, 8.8.8.8:5353, 2606:4700:4700::1111, [2001:4860:4860::8888]:53, ")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{"1.1.1.1:53", "8.8.8.8:5353", "[2606:4700:4700::1111]:53", "[2001:4860:4860::8888]:53"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if _, err := parseDNSAddrs("not-an-ip"); err == nil {
		t.Fatal("expected error for invalid DNS entry")
	}
}
