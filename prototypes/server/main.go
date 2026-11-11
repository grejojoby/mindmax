// A loopback-only scratch server for the offline editor experiment.
// This command is not the self-hosted product or a production deployment.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	statePath := flag.String("state", "data/prototype/state.json", "private scratch state; use synthetic notes")
	webDir := flag.String("web-dir", "prototypes/editor/dist", "built editor assets")
	designDir := flag.String("design-dir", "docs/design", "design review artifacts")
	port := flag.Int("port", 8787, "loopback port")
	flag.Parse()
	if *port < 1024 || *port > 65535 {
		log.Fatal("port must be between 1024 and 65535")
	}
	s, err := openStore(*statePath)
	if err != nil {
		log.Fatal("Cannot open prototype state: ", err)
	}
	server := &http.Server{Addr: fmt.Sprintf("127.0.0.1:%d", *port), Handler: newHandler(s, *webDir, *designDir), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	log.Printf("Editor prototype: http://%s — local test data only, no production authentication", server.Addr)
	if err = server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
