// Command cashbacks-engine is the cashbacks server as the Android app runs it
// on the phone: a child process, packaged as libcashbacks_engine.so and
// started from the app's native library directory, the one place Android lets
// an app run a binary it ships.
//
// The launcher contract, which android/ must keep in step with:
//
//   - Flags: --data-dir (required), --tz (IANA zone such as
//     America/Los_Angeles), --host and --port (default 127.0.0.1:0, loopback
//     and any free port).
//   - Environment: CASHBACKS_ENGINE_SECRET (required, at least 32
//     characters), the API token for this launch. In the environment, never
//     on the command line.
//   - Stdout: once listening, exactly one line
//     `CASHBACKS_ENGINE_READY {"port":…,"version":"…"}`.
//   - Lifetime: the engine exits when its stdin reaches end of file (the app
//     died or let go), or on SIGTERM or SIGINT.
//
// The time zone is a flag because Go on Android cannot read the system's.
// The engine sends no pushes and reads no transaction feed: the app shows
// arrival alerts itself, and both can be had by running a server instead.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	// Newer Android keeps its zone data where Go does not look.
	_ "time/tzdata"

	"github.com/chinmay28/cashbacks/internal/clock"
	"github.com/chinmay28/cashbacks/internal/server"
	"github.com/chinmay28/cashbacks/internal/sqlite"
	"github.com/chinmay28/cashbacks/internal/version"
)

const (
	// ReadyPrefix starts the line the launcher waits for.
	ReadyPrefix = "CASHBACKS_ENGINE_READY "
	// SecretEnv names the environment variable carrying the launch's token.
	SecretEnv = "CASHBACKS_ENGINE_SECRET"
	// minSecret is the shortest secret accepted: the launcher sends 64 hex
	// characters, and anything much shorter is a broken launcher.
	minSecret = 32
	// Database is the database file's name inside the data directory.
	Database = "cashbacks.db"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Getenv, os.Stdin, os.Stdout, os.Stderr); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "cashbacks-engine:", err)
		os.Exit(1)
	}
}

type options struct {
	dataDir, tz, host, port string
}

func parse(args []string, stderr io.Writer) (options, error) {
	var o options
	fs := flag.NewFlagSet("cashbacks-engine", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&o.dataDir, "data-dir", "", "directory for the database (required)")
	fs.StringVar(&o.tz, "tz", "", "the owner's IANA time zone")
	fs.StringVar(&o.host, "host", "127.0.0.1", "bind address; keep it loopback")
	fs.StringVar(&o.port, "port", "0", "listen port; 0 picks a free one")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	if o.dataDir == "" {
		return o, errors.New("--data-dir is required")
	}
	if fs.NArg() > 0 {
		return o, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	return o, nil
}

// run is main without the process globals, so that tests can drive the whole
// launcher contract. It returns when ctx ends or stdin closes.
func run(ctx context.Context, args []string, getenv func(string) string, stdin io.Reader, stdout, stderr io.Writer) error {
	o, err := parse(args, stderr)
	if err != nil {
		return err
	}
	secret := getenv(SecretEnv)
	if len(secret) < minSecret {
		return fmt.Errorf("%s must hold at least %d characters", SecretEnv, minSecret)
	}
	log := slog.New(slog.NewTextHandler(stderr, nil))
	zone := time.UTC
	if o.tz != "" {
		if loc, err := time.LoadLocation(o.tz); err != nil {
			log.Warn("unknown time zone, using UTC", "zone", o.tz)
		} else {
			zone = loc
		}
	}
	if err := os.MkdirAll(o.dataDir, 0o700); err != nil {
		return err
	}
	db, err := sqlite.Open(filepath.Join(o.dataDir, Database))
	if err != nil {
		return err
	}
	defer db.Close()
	app, err := server.New(db, clock.System{Zone: zone}, server.Options{Token: secret, Version: version.String(), Logger: log})
	if err != nil {
		return err
	}

	ln, err := net.Listen("tcp", net.JoinHostPort(o.host, o.port))
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: app.Handler, ReadHeaderTimeout: 10 * time.Second}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go app.Run(ctx, time.Minute)
	go func() {
		io.Copy(io.Discard, stdin) // returns at end of file: the launcher is gone
		cancel()
	}()

	ready, _ := json.Marshal(map[string]any{"port": ln.Addr().(*net.TCPAddr).Port, "version": version.String()})
	fmt.Fprintf(stdout, "%s%s\n", ReadyPrefix, ready)

	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}
	shutdown, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	return srv.Shutdown(shutdown)
}
