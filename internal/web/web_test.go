package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func get(t *testing.T, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestServesTheShellForAnyPathThatIsNotAFile(t *testing.T) {
	for _, path := range []string{"/", "/some/link/into/the/app"} {
		rec := get(t, path)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `<main id="main"`) {
			t.Errorf("%s: %d, not the shell", path, rec.Code)
		}
		if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
			t.Errorf("%s: policy %q", path, csp)
		}
	}
}

func TestRefusesWrites(t *testing.T) {
	rec := httptest.NewRecorder()
	Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST: %d", rec.Code)
	}
}

// What a browser needs before it offers to install the app: a manifest with
// a name, a start address, a standalone display and raster icons at 192 and
// 512; those icons; and a service worker, served from the root so that its
// scope is the whole app.
func TestIsInstallable(t *testing.T) {
	rec := get(t, "/manifest.webmanifest")
	if ct := rec.Header().Get("Content-Type"); ct != "application/manifest+json" {
		t.Errorf("manifest type %q", ct)
	}
	var manifest struct {
		Name     string `json:"name"`
		StartURL string `json:"start_url"`
		Display  string `json:"display"`
		Icons    []struct{ Src, Sizes, Type, Purpose string }
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Name == "" || manifest.StartURL != "/" || manifest.Display != "standalone" {
		t.Errorf("manifest %+v", manifest)
	}
	sizes := map[string]bool{}
	for _, icon := range manifest.Icons {
		got := get(t, "/"+icon.Src)
		if got.Code != http.StatusOK || got.Header().Get("Content-Type") != icon.Type {
			t.Errorf("icon %s: %d %q, want %q", icon.Src, got.Code, got.Header().Get("Content-Type"), icon.Type)
		}
		if icon.Type == "image/png" {
			sizes[icon.Sizes+" "+icon.Purpose] = true
		}
	}
	for _, want := range []string{"192x192 any", "512x512 any", "512x512 maskable"} {
		if !sizes[want] {
			t.Errorf("no PNG icon for %s", want)
		}
	}

	worker := get(t, "/sw.js")
	if worker.Code != http.StatusOK || !strings.Contains(worker.Header().Get("Content-Type"), "javascript") {
		t.Errorf("service worker: %d %q", worker.Code, worker.Header().Get("Content-Type"))
	}
	// A worker the browser cached could pin an old shell.
	if worker.Header().Get("Cache-Control") != "no-cache" {
		t.Errorf("service worker cache control %q", worker.Header().Get("Cache-Control"))
	}
	if !strings.Contains(worker.Body.String(), `startsWith("/api/")`) {
		t.Error("the service worker must leave the API alone")
	}
	shell := get(t, "/").Body.String()
	for _, want := range []string{`rel="manifest"`, `rel="apple-touch-icon"`, `dev-badge.png`} {
		if !strings.Contains(shell, want) {
			t.Errorf("the shell lacks %s", want)
		}
	}
}

// Every file the worker keeps for offline must exist, or its install fails.
func TestTheWorkersShellListExists(t *testing.T) {
	worker := get(t, "/sw.js").Body.String()
	start := strings.Index(worker, "const SHELL = [")
	end := strings.Index(worker[start:], "]")
	if start < 0 || end < 0 {
		t.Fatal("no SHELL list")
	}
	var names []string
	if err := json.Unmarshal([]byte(worker[start+len("const SHELL = "):start+end+1]), &names); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if name == "./" {
			continue
		}
		if rec := get(t, "/"+name); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `<main id="main"`) {
			t.Errorf("%s is in the worker's list but is not a file", name)
		}
	}
}
