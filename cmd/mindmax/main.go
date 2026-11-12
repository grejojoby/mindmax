package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/grejojoby/mindmax/internal/app"
	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/web"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	os.Exit(runWithKeyOutput(ctx, os.Args[1:], os.Getenv, os.Stderr, os.Stdout))
}

func run(ctx context.Context, args []string, getenv func(string) string, output io.Writer) int {
	return runWithKeyOutput(ctx, args, getenv, output, output)
}

func runWithKeyOutput(ctx context.Context, args []string, getenv func(string) string, output, keyOutput io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprintln(output, "Usage: mindmax serve [-listen host:port] | migrate | setup-key | healthcheck\nHealthcheck probes readiness on fixed port 9766. Set MINDMAX_DATABASE_URL explicitly. Migrations run only with migrate.")
		return 0
	}
	command := args[0]
	if command == "healthcheck" {
		if len(args) != 1 {
			fmt.Fprintln(output, "Invalid command options. Use mindmax --help.")
			return 2
		}
		if !healthcheck(ctx, newHealthcheckClient()) {
			fmt.Fprintln(output, "Health check failed.")
			return 1
		}
		return 0
	}
	if command != "serve" && command != "migrate" && command != "setup-key" {
		fmt.Fprintln(output, "Unknown command. Use mindmax --help.")
		return 2
	}
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	// Flag parsing errors can contain arguments. Print only our fixed messages.
	flags.SetOutput(io.Discard)
	listen := getenv("MINDMAX_LISTEN_ADDR")
	if listen == "" {
		listen = "127.0.0.1:9766"
	}
	if command == "serve" {
		flags.StringVar(&listen, "listen", listen, "HTTP listen address")
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(output, "Usage: mindmax serve [-listen host:port] | migrate | setup-key | healthcheck (fixed port 9766)")
			return 0
		}
		fmt.Fprintln(output, "Invalid command options. Use mindmax --help.")
		return 2
	}
	if flags.NArg() != 0 || command == "serve" && !validListenAddress(listen) {
		fmt.Fprintln(output, "Invalid command options. Use mindmax --help.")
		return 2
	}
	store, err := database.Open(ctx, getenv("MINDMAX_DATABASE_URL"))
	if err != nil {
		fmt.Fprintln(output, "Database configuration is invalid. Check MINDMAX_DATABASE_URL.")
		return 1
	}
	defer store.Close()
	if command == "migrate" {
		migrationCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		if err := store.Migrate(migrationCtx); err != nil {
			fmt.Fprintln(output, "Database migration failed. Check connectivity, permissions, and schema compatibility.")
			return 1
		}
		fmt.Fprintln(output, "Database migrations are up to date.")
		return 0
	}
	if command == "setup-key" {
		keyCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if err := store.Ready(keyCtx); err != nil {
			fmt.Fprintln(output, "Setup key unavailable. Run migrations and check database connectivity.")
			return 1
		}
		key, err := identity.RotateSetupKey(keyCtx, store.IdentityPool())
		if errors.Is(err, identity.ErrConfigured) {
			fmt.Fprintln(output, "Mindmax is already configured. Sign in with the existing owner account.")
			return 1
		}
		if err != nil {
			fmt.Fprintln(output, "Could not create setup key. Check database connectivity and migrations.")
			return 1
		}
		fmt.Fprintln(keyOutput, key)
		return 0
	}
	api, err := identity.New(store.IdentityPool(), getenv("MINDMAX_PUBLIC_URL"))
	if err != nil {
		fmt.Fprintln(output, "Invalid MINDMAX_PUBLIC_URL. Use an HTTPS origin, or HTTP on loopback for development.")
		return 1
	}
	assets, err := web.Assets()
	if err != nil {
		fmt.Fprintln(output, "Web assets are missing. Build the application with scripts/build.sh.")
		return 1
	}
	var stopping atomic.Bool
	handler, err := app.NewHandler(assets, func(ctx context.Context) error {
		if stopping.Load() {
			return errors.New("shutting down")
		}
		return store.Ready(ctx)
	}, api)
	if err != nil {
		fmt.Fprintln(output, "Web assets are invalid. Rebuild the application.")
		return 1
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", listen)
	if err != nil {
		fmt.Fprintln(output, "Could not listen for HTTP requests. Check the configured address and port.")
		return 1
	}
	server := &http.Server{
		Handler: handler, ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 15 * time.Second, WriteTimeout: 15 * time.Second,
		IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10,
		ErrorLog: log.New(output, "http: ", 0),
	}
	finished := make(chan error, 1)
	go func() { finished <- server.Serve(listener) }()
	fmt.Fprintln(output, "Mindmax is running. Readiness remains unavailable until the database is migrated.")
	select {
	case err := <-finished:
		if !errors.Is(err, http.ErrServerClosed) {
			fmt.Fprintln(output, "HTTP server stopped unexpectedly.")
			return 1
		}
	case <-ctx.Done():
		stopping.Store(true)
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			_ = server.Close()
			fmt.Fprintln(output, "HTTP shutdown reached its time limit.")
			return 1
		}
		<-finished
	}
	return 0
}

func validListenAddress(address string) bool {
	host, port, err := net.SplitHostPort(address)
	if err != nil || net.ParseIP(host) == nil {
		return false
	}
	number, err := strconv.Atoi(port)
	return err == nil && number > 0 && number <= 65535
}
