// Command cashbacksd is the cashbacks server: one binary that holds the
// database, serves the API and the dashboard, and sends the alerts.
//
//	cashbacksd serve [flags]
//	cashbacksd version
//
// Every flag has an environment variable, and a flag wins over it. The two
// secrets, the API token and the feed's access URL, are read from the
// environment or a file only, so that they never show in a process list.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/chinmay28/cashbacks/internal/clock"
	"github.com/chinmay28/cashbacks/internal/notify"
	"github.com/chinmay28/cashbacks/internal/reconcile"
	"github.com/chinmay28/cashbacks/internal/server"
	"github.com/chinmay28/cashbacks/internal/sqlite"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Getenv, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "cashbacksd:", err)
		os.Exit(1)
	}
}

const usage = `usage:
  cashbacksd serve [flags]   run the server
  cashbacksd version         print the version

Run "cashbacksd serve -h" for the flags.
`

func run(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return errors.New("a command is required")
	}
	switch args[0] {
	case "version":
		fmt.Fprintln(stdout, version)
		return nil
	case "serve":
		cfg, err := parse(args[1:], getenv, stderr)
		if err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil
			}
			return err
		}
		return serve(ctx, cfg, stderr)
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return nil
	}
	fmt.Fprint(stderr, usage)
	return fmt.Errorf("unknown command %q", args[0])
}

type config struct {
	listen, db, zone, publicURL, backupDir string
	ntfyURL, ntfyToken                     string
	token, feedURL                         string
	location                               *time.Location
}

// parse reads the flags over the environment and checks them.
func parse(args []string, getenv func(string) string, stderr io.Writer) (config, error) {
	env := func(name, fallback string) string {
		if v := getenv(name); v != "" {
			return v
		}
		return fallback
	}
	var c config
	var tokenFile string
	fs := flag.NewFlagSet("cashbacksd serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&c.listen, "listen", env("CASHBACKS_LISTEN", "127.0.0.1:8484"),
		"address to listen on; keep it on a private network (CASHBACKS_LISTEN)")
	fs.StringVar(&c.db, "db", env("CASHBACKS_DB", "cashbacks.db"), "path of the database file (CASHBACKS_DB)")
	fs.StringVar(&c.zone, "zone", env("CASHBACKS_ZONE", "Local"),
		"the owner's time zone, such as America/Los_Angeles (CASHBACKS_ZONE)")
	fs.StringVar(&c.publicURL, "public-url", env("CASHBACKS_PUBLIC_URL", ""),
		"the dashboard's address as the phone reaches it, for links in notifications (CASHBACKS_PUBLIC_URL)")
	fs.StringVar(&c.backupDir, "backup-dir", env("CASHBACKS_BACKUP_DIR", ""),
		"directory for the nightly database copy; empty for none (CASHBACKS_BACKUP_DIR)")
	fs.StringVar(&c.ntfyURL, "ntfy-url", env("CASHBACKS_NTFY_URL", ""),
		"ntfy topic address for pushes, such as https://ntfy.example/my-topic; empty logs them (CASHBACKS_NTFY_URL)")
	fs.StringVar(&tokenFile, "token-file", env("CASHBACKS_TOKEN_FILE", ""),
		"file holding the API token, instead of CASHBACKS_TOKEN (CASHBACKS_TOKEN_FILE)")
	if err := fs.Parse(args); err != nil {
		return c, err
	}
	if fs.NArg() > 0 {
		return c, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	c.token = strings.TrimSpace(getenv("CASHBACKS_TOKEN"))
	if tokenFile != "" {
		raw, err := os.ReadFile(tokenFile)
		if err != nil {
			return c, fmt.Errorf("reading the token file: %w", err)
		}
		c.token = strings.TrimSpace(string(raw))
	}
	if len(c.token) < 16 {
		return c, errors.New("set CASHBACKS_TOKEN or --token-file to an API token of at least 16 characters")
	}
	c.ntfyToken = getenv("CASHBACKS_NTFY_TOKEN")
	c.feedURL = strings.TrimSpace(getenv("CASHBACKS_SIMPLEFIN_URL"))
	var err error
	if c.location, err = time.LoadLocation(c.zone); err != nil {
		return c, fmt.Errorf("zone %q is not known", c.zone)
	}
	return c, nil
}

func serve(ctx context.Context, c config, stderr io.Writer) error {
	log := slog.New(slog.NewTextHandler(stderr, nil))
	db, err := sqlite.Open(c.db)
	if err != nil {
		return err
	}
	defer db.Close()

	opts := server.Options{Token: c.token, Version: version, PublicURL: c.publicURL, Logger: log}
	if c.ntfyURL != "" {
		n, err := notify.ParseNtfy(c.ntfyURL, c.ntfyToken)
		if err != nil {
			return err
		}
		opts.Notifier = n
	}
	if c.feedURL != "" {
		opts.Feed = reconcile.SimpleFIN{AccessURL: c.feedURL}
	}
	if c.backupDir != "" {
		if err := os.MkdirAll(c.backupDir, 0o700); err != nil {
			return err
		}
		// One file per weekday: a week of copies that never grows.
		opts.Backup = func() error {
			name := "cashbacks-" + strings.ToLower(time.Now().In(c.location).Weekday().String()) + ".db"
			path := filepath.Join(c.backupDir, name)
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			return db.BackupTo(path)
		}
	}
	app, err := server.New(db, clock.System{Zone: c.location}, opts)
	if err != nil {
		return err
	}

	srv := &http.Server{Addr: c.listen, Handler: app.Handler, ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout: time.Minute, WriteTimeout: 2 * time.Minute, IdleTimeout: 2 * time.Minute}
	go app.Run(ctx, time.Minute)
	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	log.Info("listening", "addr", c.listen, "db", c.db, "version", version, "feed", c.feedURL != "", "push", c.ntfyURL != "")
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdown)
}
