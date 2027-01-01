package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const secret = "0123456789abcdef0123456789abcdef0123456789abcdef"

func env(values map[string]string) func(string) string {
	return func(k string) string { return values[k] }
}

// start runs the engine and returns its address once the ready line is out,
// the pipe whose closing stops it, and the channel its result arrives on.
func start(t *testing.T, dir string) (base string, stdin *io.PipeWriter, done chan error) {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done = make(chan error, 1)
	go func() {
		done <- run(context.Background(), []string{"--data-dir", dir, "--tz", "America/Los_Angeles"},
			env(map[string]string{SecretEnv: secret}), inR, outW, io.Discard)
		outW.Close()
	}()
	line, err := bufio.NewReader(outR).ReadString('\n')
	if err != nil {
		t.Fatalf("no ready line: %v (run: %v)", err, <-done)
	}
	go io.Copy(io.Discard, outR)
	if !strings.HasPrefix(line, ReadyPrefix) {
		t.Fatalf("first line %q is not the ready line", line)
	}
	var ready struct {
		Port    int    `json:"port"`
		Version string `json:"version"`
	}
	if err := json.Unmarshal([]byte(strings.TrimPrefix(line, ReadyPrefix)), &ready); err != nil {
		t.Fatalf("ready line %q: %v", line, err)
	}
	if ready.Port <= 0 || !strings.HasPrefix(ready.Version, "v") {
		t.Fatalf("ready line %q", line)
	}
	return "http://127.0.0.1:" + strconv.Itoa(ready.Port), inW, done
}

func status(t *testing.T, url, token string) int {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

func TestServesUntilStdinCloses(t *testing.T) {
	dir := t.TempDir()
	base, stdin, done := start(t, dir)

	if got := status(t, base+"/api/v1/health", ""); got != http.StatusOK {
		t.Errorf("health: %d", got)
	}
	if got := status(t, base+"/api/v1/summary", secret); got != http.StatusOK {
		t.Errorf("summary with the secret: %d", got)
	}
	if got := status(t, base+"/api/v1/summary", "not-the-secret"); got != http.StatusUnauthorized {
		t.Errorf("summary with a wrong token: %d", got)
	}
	if got := status(t, base+"/", ""); got != http.StatusOK {
		t.Errorf("dashboard: %d", got)
	}
	if _, err := os.Stat(filepath.Join(dir, Database)); err != nil {
		t.Errorf("database: %v", err)
	}

	stdin.Close() // the launcher lets go
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("run: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the engine outlived its stdin")
	}
}

func TestKeepsItsDataAcrossLaunches(t *testing.T) {
	dir := t.TempDir()
	base, stdin, done := start(t, dir)
	req, _ := http.NewRequest(http.MethodPut, base+"/api/v1/settings", strings.NewReader(`{"digest_hour":7}`))
	req.Header.Set("Authorization", "Bearer "+secret)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode/100 != 2 {
		t.Fatalf("changing a setting: %d", res.StatusCode)
	}
	stdin.Close()
	<-done

	base, stdin, done = start(t, dir)
	defer func() { stdin.Close(); <-done }()
	req, _ = http.NewRequest(http.MethodGet, base+"/api/v1/settings", nil)
	req.Header.Set("Authorization", "Bearer "+secret)
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if !strings.Contains(string(body), `"digest_hour":7`) {
		t.Errorf("the setting did not survive a restart: %s", body)
	}
}

func TestRefusesABadLaunch(t *testing.T) {
	cases := []struct {
		name   string
		args   []string
		secret string
	}{
		{"no data dir", nil, secret},
		{"short secret", []string{"--data-dir", t.TempDir()}, "short"},
		{"no secret", []string{"--data-dir", t.TempDir()}, ""},
		{"stray argument", []string{"--data-dir", t.TempDir(), "serve"}, secret},
	}
	for _, c := range cases {
		err := run(context.Background(), c.args, env(map[string]string{SecretEnv: c.secret}),
			strings.NewReader(""), io.Discard, io.Discard)
		if err == nil {
			t.Errorf("%s: started", c.name)
		}
	}
}
