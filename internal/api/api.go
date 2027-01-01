// Package api is the HTTP face of the server: JSON under /api/v1 for the
// browser extension, the dashboard and the phone widget.
//
// Every request but GET /api/v1/health carries "Authorization: Bearer
// <token>". An error is {"error": {"code": "...", "message": "..."}}. A
// list is always a JSON array, never null.
package api

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/chinmay28/cashbacks/internal/advise"
	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/catalog"
	"github.com/chinmay28/cashbacks/internal/clock"
	"github.com/chinmay28/cashbacks/internal/credit"
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/dated"
	"github.com/chinmay28/cashbacks/internal/merchant"
	"github.com/chinmay28/cashbacks/internal/notify"
	"github.com/chinmay28/cashbacks/internal/offer"
	"github.com/chinmay28/cashbacks/internal/queue"
	"github.com/chinmay28/cashbacks/internal/reconcile"
	"github.com/chinmay28/cashbacks/internal/settings"
	"github.com/chinmay28/cashbacks/internal/sqlite"
	"github.com/chinmay28/cashbacks/internal/stack"
)

// Prefix is where every route lives.
const Prefix = "/api/v1"

// Deps is everything the API calls. The composition root fills it.
type Deps struct {
	DB    sqlite.Storage
	Clock clock.Clock
	// Token is the bearer token every request must carry. It must not be
	// empty.
	Token   string
	Version string
	Logger  *slog.Logger

	Offers    *offer.Store
	Cards     *card.Store
	Merchants *merchant.Store
	Credits   *credit.Store
	Dated     *dated.Store
	Deals     *stack.Store
	Advice    *advise.Store
	Engine    *advise.Engine
	Reconcile *reconcile.Store

	// Queue is every queue source together.
	Queue queue.Source
	// Feed is the read-only transaction feed, or nil when none is set up.
	Feed reconcile.Feed
	// Notifier and Sent deliver the arrival notification of POST /location.
	Notifier notify.Notifier
	Sent     notify.Sent
	// Link is the dashboard's address, put in notifications. It may be
	// empty.
	Link string
}

type api struct {
	Deps
	mux  *http.ServeMux
	want [sha256.Size]byte
}

// New returns the handler for everything under Prefix.
func New(d Deps) http.Handler {
	if d.Logger == nil {
		d.Logger = slog.Default()
	}
	a := &api{Deps: d, mux: http.NewServeMux(), want: sha256.Sum256([]byte(d.Token))}
	a.mux.HandleFunc("GET "+Prefix+"/health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": d.Version})
	})
	a.offerRoutes()
	a.ownerRoutes()
	a.adviceRoutes()
	a.proofRoutes()
	a.mux.HandleFunc(Prefix+"/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "no such route")
	})
	return a
}

func (a *api) ServeHTTP(w http.ResponseWriter, r *http.Request) { a.mux.ServeHTTP(w, r) }

// authorized compares digests, so the time taken says nothing about the
// token, not even its length.
func (a *api) authorized(r *http.Request) bool {
	got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || a.Token == "" {
		return false
	}
	sum := sha256.Sum256([]byte(strings.TrimSpace(got)))
	return subtle.ConstantTimeCompare(sum[:], a.want[:]) == 1
}

// apiError is an error with its own status and code.
type apiError struct {
	status  int
	code    string
	message string
}

func (e *apiError) Error() string { return e.message }

func badRequest(format string, args ...any) error {
	return &apiError{http.StatusBadRequest, "invalid", fmt.Sprintf(format, args...)}
}

var (
	notFound = []error{offer.ErrNotFound, card.ErrNotFound, merchant.ErrNotFound, credit.ErrNotFound, dated.ErrNotFound,
		stack.ErrNotFound, advise.ErrNotFound, reconcile.ErrNotFound}
	invalid = []error{offer.ErrInvalid, offer.ErrInvalidCapture, card.ErrInvalid, merchant.ErrInvalid, credit.ErrInvalid,
		dated.ErrInvalid, stack.ErrInvalid, advise.ErrInvalid, reconcile.ErrInvalid, settings.ErrInvalid, catalog.ErrInvalid}
	conflict = []error{offer.ErrConflict, offer.ErrNotHeld, offer.ErrInvalidTransition, card.ErrConflict}
)

func isAny(err error, targets []error) bool {
	for _, t := range targets {
		if errors.Is(err, t) {
			return true
		}
	}
	return false
}

// handle registers a route. fn returns what to send: nil for 204 No Content.
func (a *api) handle(pattern string, fn func(r *http.Request) (any, error)) {
	method, path, _ := strings.Cut(pattern, " ")
	a.mux.HandleFunc(method+" "+Prefix+path, func(w http.ResponseWriter, r *http.Request) {
		if !a.authorized(r) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeError(w, http.StatusUnauthorized, "unauthorized", "a bearer token is required")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 16<<20)
		out, err := fn(r)
		var ae *apiError
		var tooBig *http.MaxBytesError
		switch {
		case err == nil && out == nil:
			w.WriteHeader(http.StatusNoContent)
		case err == nil:
			writeJSON(w, http.StatusOK, out)
		case errors.As(err, &ae):
			writeError(w, ae.status, ae.code, ae.message)
		case errors.As(err, &tooBig):
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "the request body is too large")
		case isAny(err, notFound):
			writeError(w, http.StatusNotFound, "not_found", err.Error())
		case isAny(err, invalid):
			writeError(w, http.StatusBadRequest, "invalid", err.Error())
		case isAny(err, conflict):
			writeError(w, http.StatusConflict, "conflict", err.Error())
		default:
			a.Logger.Error("request failed", "route", pattern, "error", err)
			writeError(w, http.StatusInternalServerError, "internal", "the server could not do that; see its log")
		}
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

// decode reads a JSON body into a T. Unknown fields are ignored, so that a
// newer client can talk to an older server.
func decode[T any](r *http.Request) (T, error) {
	var v T
	err := decodeInto(r, &v)
	return v, err
}

func decodeInto(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return err
		}
		if err == io.EOF {
			return badRequest("the request needs a JSON body")
		}
		return badRequest("the body is not the JSON expected: %v", err)
	}
	return nil
}

// list makes a nil slice an empty one, so that it is sent as [].
func list[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func listOf[T any](s []T, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return list(s), nil
}

func (a *api) today() date.Date { return clock.Today(a.Clock) }

func queryDate(r *http.Request, name string) (date.Date, error) {
	s := r.URL.Query().Get(name)
	if s == "" {
		return date.Date{}, nil
	}
	d, err := date.Parse(s)
	if err != nil {
		return d, badRequest("%s must be a date like 2027-01-31", name)
	}
	return d, nil
}

func queryInt(r *http.Request, name string, fallback int) (int, error) {
	s := r.URL.Query().Get(name)
	if s == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0, badRequest("%s must be a whole number", name)
	}
	return n, nil
}
