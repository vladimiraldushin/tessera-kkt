package main

import (
	"context"
	"net/netip"
	"strings"
	"testing"
)

func TestMatch(t *testing.T) {
	for name, expected := range map[string]bool{"ШТРИХ-СМАРТПОС-Ф": true, "Shtrih SmartPOS-F": true, "": false, "ШТРИХ-01Ф": false, "PAX D270": false} {
		if smartPOS(name) != expected {
			t.Fatal(name)
		}
	}
}
func TestUnsupported(t *testing.T) {
	for _, p := range []string{"192.168.1.1/16", "10.0.0.2/32", "127.0.0.1/24", "203.0.113.1/24", "fd00::/64"} {
		if !strings.Contains(findRegisters(context.Background(), netip.MustParsePrefix(p)), "вручную") {
			t.Fatal(p)
		}
	}
}
