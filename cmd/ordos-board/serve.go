package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

// The timeouts below bound one request's own reading and writing. They protect
// the server from a connection that stops making progress; they are not a
// policy about how long work may take, because the board does no long work.
const (
	readHeaderTimeout = 10 * time.Second
	readTimeout       = 2 * time.Minute
	writeTimeout      = 5 * time.Minute
	idleTimeout       = 2 * time.Minute
	// shutdownWait is how long a stopping server waits for the requests it is
	// already serving. After it, they are cut off and the board still closes
	// its database and its store cleanly.
	shutdownWait = 20 * time.Second
)

// serve opens a board and answers requests until it is asked to stop.
func serveBoard(board *board, directory string) error {
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if administrators, err := board.accounts.HasAdministrator(ctx); err != nil {
		return err
	} else if !administrators {
		log.Warn("this board has no administrator; use ordos-board recover-admin USER --config FILE from its working directory")
	}

	handler, err := board.server(directory, log)
	if err != nil {
		return err
	}
	listeners, err := listenAll(board.settings.Listen)
	if err != nil {
		return err
	}
	workerCtx, stopWorker := context.WithCancel(ctx)
	workerDone := make(chan struct{})
	go func() { defer close(workerDone); handler.DeliverWebhooks(workerCtx) }()
	defer func() { stopWorker(); <-workerDone }()
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	if board.tls.Config != nil {
		server.TLSConfig = board.tls.Config
	}

	for _, listener := range listeners {
		log.Info("the board is serving", "listen", listener.Addr().String(), "address", board.settings.APIURL, "https", board.tls.Config != nil)
	}
	return serveListeners(ctx, server, listeners)
}
