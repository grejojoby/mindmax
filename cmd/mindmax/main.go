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
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	// The time zone database is embedded: the Alpine image and minimal hosts have none, and meetings
	// validate the browser's zone (for example Asia/Kolkata) with time.LoadLocation.
	_ "time/tzdata"

	"github.com/grejojoby/mindmax/internal/agents"
	"github.com/grejojoby/mindmax/internal/answers"
	"github.com/grejojoby/mindmax/internal/app"
	"github.com/grejojoby/mindmax/internal/attachments"
	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/decisions"
	"github.com/grejojoby/mindmax/internal/filetext"
	"github.com/grejojoby/mindmax/internal/gitsync"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/meetings"
	"github.com/grejojoby/mindmax/internal/navigation"
	"github.com/grejojoby/mindmax/internal/notes"
	"github.com/grejojoby/mindmax/internal/projects"
	"github.com/grejojoby/mindmax/internal/portability/export"
	"github.com/grejojoby/mindmax/internal/portability/importer"
	"github.com/grejojoby/mindmax/internal/search"
	"github.com/grejojoby/mindmax/internal/semantic"
	"github.com/grejojoby/mindmax/internal/sharing"
	"github.com/grejojoby/mindmax/internal/recovery"
	"github.com/grejojoby/mindmax/internal/syncfeed"
	"github.com/grejojoby/mindmax/internal/tasks"
	"github.com/grejojoby/mindmax/web"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	os.Exit(run(ctx, os.Args[1:], os.Getenv, os.Stderr))
}

func run(ctx context.Context, args []string, getenv func(string) string, output io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprintln(output, "Usage: mindmax serve [-listen host:port] | migrate | files-gc | sync-compact | healthcheck | reset-password -email ADDRESS\nHealthcheck probes readiness on fixed port 9766. Set MINDMAX_DATABASE_URL explicitly. Migrations run only with migrate.")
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
	if command != "serve" && command != "migrate" && command != "files-gc" && command != "sync-compact" && command != "reset-password" {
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
	check := false
	if command == "migrate" {
		flags.BoolVar(&check, "check", false, "report pending migrations without applying them")
	}
	email := ""
	if command == "reset-password" {
		flags.StringVar(&email, "email", "", "the account's email address")
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(output, "Usage: mindmax serve [-listen host:port] | migrate | files-gc | sync-compact | healthcheck (fixed port 9766)")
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
	if command == "migrate" && check {
		// Preflight (P6.3): read-only. Exit 0 when up to date, 3 when migrations are pending, 1 on errors.
		statusCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		applied, latest, err := store.Status(statusCtx)
		if err != nil {
			fmt.Fprintln(output, "Migration check failed: the database is unreachable or its migration ledger does not match this version of Mindmax.")
			return 1
		}
		if applied == latest {
			fmt.Fprintf(output, "Database is at version %d. No migrations are pending.\n", applied)
			return 0
		}
		fmt.Fprintf(output, "Database is at version %d. %d migrations are pending (%d to %d). Take a backup, stop the app, then run migrate.\n", applied, latest-applied, applied+1, latest)
		return 3
	}
	if command == "migrate" {
		// No deadline: an upgrade that rewrites a large table takes as long as the data needs. It runs in one
		// transaction, so stopping it (Ctrl-C, docker stop) rolls everything back.
		fmt.Fprintln(output, "Applying database migrations. A large database can take several minutes; stopping changes nothing.")
		if err := store.Migrate(ctx); err != nil {
			if database.NeedsVectorExtension(err) {
				fmt.Fprintln(output, "Database migration stopped: meaning search needs the PostgreSQL extension pgvector, which this database role cannot create. As the database admin, run once in the Mindmax database: CREATE EXTENSION IF NOT EXISTS vector WITH SCHEMA public; then run migrate again. Nothing was changed.")
				return 1
			}
			if database.LockBusy(err) {
				fmt.Fprintln(output, "Database migration stopped: another connection held the tables for more than 30 seconds. Stop the Mindmax server, then run migrate again. Nothing was changed.")
				return 1
			}
			fmt.Fprintln(output, "Database migration failed. Check connectivity, permissions, and schema compatibility.")
			return 1
		}
		fmt.Fprintln(output, "Database migrations are up to date.")
		return 0
	}
	if command == "reset-password" {
		// Recovery for someone with access to the server, for example when the only administrator lost the password.
		if strings.TrimSpace(email) == "" {
			fmt.Fprintln(output, "Give the account with -email ADDRESS.")
			return 2
		}
		resetCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		password, err := identity.ResetPassword(resetCtx, store.IdentityPool(), email)
		if errors.Is(err, identity.ErrNoAccount) {
			fmt.Fprintln(output, "No account uses that email address.")
			return 1
		}
		if err != nil {
			fmt.Fprintln(output, "The password could not be reset. Check database availability and retry.")
			return 1
		}
		fmt.Fprintf(output, "One-time password: %s\nSign in with it; Mindmax then asks for a new password. Every session of that account was signed out.\n", password)
		return 0
	}
	if command == "sync-compact" {
		compactCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
		removed, err := syncfeed.Compact(compactCtx, store.IdentityPool())
		if err != nil {
			fmt.Fprintln(output, "Change feed compaction did not finish. Check database availability; retry safely.")
			return 1
		}
		expired, err := syncfeed.ExpirePurgeMarkers(compactCtx, store.IdentityPool(), syncfeed.PurgeMarkerRetention)
		if err != nil {
			fmt.Fprintln(output, "Change feed compaction removed superseded events, but expiring old purge markers did not finish. Retry safely.")
			return 1
		}
		fmt.Fprintf(output, "Change feed compaction complete: %d superseded events removed, %d expired purge markers removed.\n", removed, expired)
		return 0
	}
	dataDir := getenv("MINDMAX_DATA_DIR")
	if dataDir == "" {
		dataDir = "./data"
	}
	files, err := attachments.Open(dataDir)
	if err != nil {
		fmt.Fprintln(output, "Attachment storage is unavailable. Check MINDMAX_DATA_DIR permissions and available space.")
		return 1
	}
	defer files.Close()
	if command == "files-gc" {
		gcCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		counts, err := attachments.CollectGarbage(gcCtx, store.IdentityPool(), files)
		if err != nil {
			fmt.Fprintln(output, "Attachment maintenance did not finish. Check database and storage availability; retry safely.")
			return 1
		}
		fmt.Fprintf(output, "Attachment maintenance complete: %d files scanned, %d unreferenced files removed.\n", counts.Scanned, counts.Removed)
		return 0
	}
	api, err := identity.New(store.IdentityPool(), getenv("MINDMAX_PUBLIC_URL"))
	if err != nil {
		fmt.Fprintln(output, "Invalid MINDMAX_PUBLIC_URL. Use an HTTPS origin, or HTTP on loopback for development.")
		return 1
	}
	apiRoutes := http.NewServeMux()
	apiRoutes.Handle("/api/v1/sync/changes", api.RequireSession(syncfeed.New(store.IdentityPool())))
	apiRoutes.Handle("/api/v1/sync/state/", api.RequireSession(http.HandlerFunc(syncfeed.New(store.IdentityPool()).State)))
	apiRoutes.Handle("/api/v1/notes", api.RequireSession(notes.New(store.IdentityPool())))
	apiRoutes.Handle("/api/v1/notes/", api.RequireSession(notes.New(store.IdentityPool())))
	taskRoutes := api.RequireSession(tasks.New(store.IdentityPool()))
	apiRoutes.Handle("/api/v1/tasks", taskRoutes)
	apiRoutes.Handle("/api/v1/tasks/", taskRoutes)
	apiRoutes.Handle("/api/v1/decisions", api.RequireSession(decisions.New(store.IdentityPool())))
	apiRoutes.Handle("/api/v1/navigation", api.RequireSession(navigation.New(store.IdentityPool())))
	apiRoutes.Handle("/api/v1/navigation/", api.RequireSession(navigation.New(store.IdentityPool())))
	fileHandler := attachments.New(store.IdentityPool(), files)
	apiRoutes.Handle("/api/v1/attachments", api.RequireSession(fileHandler))
	apiRoutes.Handle("/api/v1/attachments/", api.RequireFileSession(fileHandler))
	sealer, err := meetings.NewSealer(getenv("MINDMAX_SECRET_KEY"))
	if err != nil {
		fmt.Fprintln(output, "Invalid MINDMAX_SECRET_KEY. Use 32 random bytes encoded as base64 (openssl rand -base64 32).")
		return 1
	}
	meetingStore, err := meetings.OpenStore(dataDir)
	if err != nil {
		fmt.Fprintln(output, "Meeting storage is unavailable. Check MINDMAX_DATA_DIR permissions and available space.")
		return 1
	}
	defer meetingStore.Close()
	// Permanent deletion removes file and meeting audio bytes right after its commit (R1.1).
	recoveryHandler := api.RequireSession(recovery.New(store.IdentityPool()).WithStores(files, meetingStore))
	apiRoutes.Handle("/api/v1/recovery", recoveryHandler)
	apiRoutes.Handle("/api/v1/recovery/", recoveryHandler)
	meetingHandler := meetings.New(store.IdentityPool(), meetingStore, sealer, meetings.NewFFmpeg())
	meetingRoutes := meetingHandler.Routes(api.RequireSession, api.RequireFileSession)
	apiRoutes.Handle("/api/v1/meetings", meetingRoutes)
	apiRoutes.Handle("/api/v1/meetings/", meetingRoutes)
	exporter := &export.Exporter{Pool: store.IdentityPool(), Blob: func(key string) (io.ReadCloser, error) { return fileHandler.OpenBlob(key) }}
	exportRoutes := api.RequireFileSession(&export.Handler{Exporter: exporter})
	apiRoutes.Handle("/api/v1/exports/markdown", exportRoutes)
	apiRoutes.Handle("/api/v1/exports/native", exportRoutes)
	apiRoutes.Handle("/api/v1/ask", api.RequireSession(&answers.Handler{Pool: store.IdentityPool(), Config: meetingHandler.AskConfig, Chat: meetingHandler.Chat}))
	retriever := &semantic.Retriever{Pool: store.IdentityPool(), Config: meetingHandler.EmbeddingConfig, Embed: meetingHandler.Embed}
	searchHandler := &search.Handler{Pool: store.IdentityPool(), Meaning: retriever.Search}
	apiRoutes.Handle("/api/v1/search", api.RequireSession(searchHandler))
	agentHandler := &agents.Handler{Pool: store.IdentityPool(), Config: meetingHandler.AgentConfig, Chat: meetingHandler.AgentChat, Search: searchHandler.Search, Background: ctx}
	apiRoutes.Handle("/api/v1/agents/", agentHandler.Routes(api.RequireSession))
	projectRoutes := (&projects.Handler{Pool: store.IdentityPool()}).Routes(api.RequireSession)
	apiRoutes.Handle("/api/v1/projects", projectRoutes)
	apiRoutes.Handle("/api/v1/projects/", projectRoutes)
	// Runs left running by a stopped server are marked interrupted (best effort: the database may not be migrated yet).
	startedAt := time.Now()
	go func() { _ = agentHandler.Recover(ctx, startedAt) }()
	defer agentHandler.Wait()
	shares := &sharing.Handler{Pool: store.IdentityPool(), Blob: fileHandler.OpenBlob}
	shareRoutes := api.RequireSession(shares)
	apiRoutes.Handle("/api/v1/shares", shareRoutes)
	apiRoutes.Handle("/api/v1/shares/", shareRoutes)
	apiRoutes.Handle("/api/v1/shared", shareRoutes)
	apiRoutes.Handle("/api/v1/shared/", api.RequireFileSession(shares))
	apiRoutes.Handle("/api/v1/links/", http.HandlerFunc(shares.Links))
	// A nil *Sealer must stay a nil interface, so Git sync refuses to store tokens without a key.
	var gitSealer gitsync.Sealer
	if sealer != nil {
		gitSealer = sealer
	}
	gitSync := &gitsync.Service{Pool: store.IdentityPool(), Exporter: exporter, Sealer: gitSealer, Dir: dataDir}
	gitRoutes := api.RequireSession(gitSync)
	apiRoutes.Handle("/api/v1/gitsync", gitRoutes)
	apiRoutes.Handle("/api/v1/gitsync/", gitRoutes)
	importHandler, err := importer.NewHandler(&importer.Importer{Pool: store.IdentityPool(), Attachments: fileHandler}, dataDir)
	if err != nil {
		fmt.Fprintln(output, "Import storage is unavailable. Check MINDMAX_DATA_DIR permissions and available space.")
		return 1
	}
	importRoutes := importHandler.Routes(api.RequireSession, api.RequireFileSession)
	apiRoutes.Handle("/api/v1/imports", importRoutes)
	apiRoutes.Handle("/api/v1/imports/", importRoutes)
	workerCtx, stopWorker := context.WithCancel(ctx)
	importDone := make(chan struct{})
	go func() { defer close(importDone); importHandler.Run(workerCtx) }()
	workerDone := make(chan struct{})
	go func() { defer close(workerDone); meetingHandler.Run(workerCtx) }()
	lifecycleDone := make(chan struct{})
	go func() { defer close(lifecycleDone); meetingHandler.RunLifecycle(workerCtx) }()
	// Unreferenced attachment files (a crash between a purge's commit and its file removal) are removed daily.
	filesGCDone := make(chan struct{})
	go func() { defer close(filesGCDone); attachments.RunGarbageCollection(workerCtx, store.IdentityPool(), files, 24*time.Hour) }()
	compactDone := make(chan struct{})
	go func() { defer close(compactDone); syncfeed.RunCompaction(workerCtx, store.IdentityPool(), 6*time.Hour) }()
	indexer := &semantic.Indexer{Pool: store.IdentityPool(), Config: meetingHandler.EmbeddingConfig, Embed: meetingHandler.Embed}
	indexDone := make(chan struct{})
	go func() { defer close(indexDone); indexer.Run(workerCtx) }()
	gitDone := make(chan struct{})
	go func() { defer close(gitDone); gitSync.Run(workerCtx) }()
	// Text inside files for keyword search (L5): extracted here, never by an AI provider.
	fileBudget, _ := strconv.ParseInt(getenv("MINDMAX_FILE_TEXT_BUDGET"), 10, 64)
	fileText := &filetext.Indexer{Pool: store.IdentityPool(), Open: fileHandler.OpenBlob, Extract: filetext.FindTools(getenv("MINDMAX_OCR_LANGUAGES")), Budget: fileBudget}
	fileTextDone := make(chan struct{})
	go func() { defer close(fileTextDone); fileText.Run(workerCtx, time.Minute) }()
	defer func() { stopWorker(); <-workerDone; <-lifecycleDone; <-compactDone; <-filesGCDone; <-importDone; <-gitDone; <-indexDone; <-fileTextDone }()
	apiRoutes.Handle("/api/v1/password", api)
	apiRoutes.Handle("/api/v1/people", api)
	apiRoutes.Handle("/api/v1/people/", api)
	apiRoutes.Handle("/", api)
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
	}, apiRoutes)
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
