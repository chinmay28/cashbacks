package main

import (
	"bytes"
	"context"
	"github.com/chinmay28/cashbacks/internal/version"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestVersionAndUsage(t *testing.T) {
	var out bytes.Buffer
	if err := run(context.Background(), []string{"version"}, env(nil), &out, io.Discard); err != nil || strings.TrimSpace(out.String()) != version.String() {
		t.Fatalf("version = %q, %v", out.String(), err)
	}
	for _, args := range [][]string{nil, {"dance"}} {
		if err := run(context.Background(), args, env(nil), io.Discard, io.Discard); err == nil {
			t.Errorf("%v: no error", args)
		}
	}
}

func TestParse(t *testing.T) {
	good := map[string]string{"CASHBACKS_TOKEN": "0123456789abcdef", "CASHBACKS_DB": "/var/lib/x.db", "CASHBACKS_ZONE": "America/Los_Angeles"}
	c, err := parse([]string{"--listen", "100.64.0.1:9000"}, env(good), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if c.listen != "100.64.0.1:9000" || c.db != "/var/lib/x.db" || c.location.String() != "America/Los_Angeles" || c.token != good["CASHBACKS_TOKEN"] {
		t.Fatalf("config = %+v", c)
	}
	// The default address is loopback: nothing is exposed by accident.
	if c, _ := parse(nil, env(good), io.Discard); c.listen != "127.0.0.1:8484" {
		t.Fatalf("default listen = %q", c.listen)
	}

	file := filepath.Join(t.TempDir(), "token")
	os.WriteFile(file, []byte("  fedcba9876543210\n"), 0o600)
	if c, err := parse([]string{"--token-file", file}, env(nil), io.Discard); err != nil || c.token != "fedcba9876543210" {
		t.Fatalf("token file: %+v, %v", c, err)
	}

	bad := []struct {
		name string
		args []string
		env  map[string]string
	}{
		{"no token", nil, nil},
		{"short token", nil, map[string]string{"CASHBACKS_TOKEN": "short"}},
		{"unknown zone", []string{"--zone", "Mars/Olympus"}, good},
		{"stray argument", []string{"extra"}, good},
		{"missing token file", []string{"--token-file", file + ".nope"}, nil},
	}
	for _, tt := range bad {
		if _, err := parse(tt.args, env(tt.env), io.Discard); err == nil {
			t.Errorf("%s: no error", tt.name)
		}
	}
}
