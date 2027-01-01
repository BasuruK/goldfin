// Local dev entrypoint (api / migrate / healthcheck).
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/BasuruK/goldfin/db/migrations"
	"github.com/BasuruK/goldfin/internal/blobstore"
	"github.com/BasuruK/goldfin/internal/handler"
	"github.com/BasuruK/goldfin/internal/probe"
	"github.com/BasuruK/goldfin/internal/secretbox"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func main() {
	if err := run(os.Args); err != nil {
		slog.Error("fatal", "error", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	sub, err := subcommand(args)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	addr := envOr("API_ADDR", "127.0.0.1:8080")
	switch sub {
	case "api":
		return runAPI(ctx, addr)
	case "migrate":
		return runMigrate(ctx)
	case "healthcheck":
		return healthcheck(ctx, addr)
	}
	return nil
}

func subcommand(args []string) (string, error) {
	const usage = "usage: goldfin <api|migrate|healthcheck>"
	if len(args) != 2 {
		return "", errors.New(usage)
	}
	switch args[1] {
	case "api", "migrate", "healthcheck":
		return args[1], nil
	default:
		return "", fmt.Errorf("unknown subcommand: %s", args[1])
	}
}

const (
	pingTimeout = 5 * time.Second
	// migrateTimeout bounds the migrations, so a stalled database fails the command instead of
	// hanging it. Each migration runs in its own transaction, so a cancel rolls back.
	migrateTimeout     = 2 * time.Minute
	healthcheckTimeout = 3 * time.Second

	readHeaderTimeout = 10 * time.Second
	readTimeout       = 30 * time.Second
	writeTimeout      = 30 * time.Second
	idleTimeout       = 2 * time.Minute
	shutdownTimeout   = 10 * time.Second
)

func buildAPIMux(runs *probe.Runs, pool *pgxpool.Pool, box *secretbox.Box, store blobstore.Store) http.Handler {
	mux := http.NewServeMux()
	registerAPIRoutes(mux)
	mux.Handle("/api/", handler.NewWithRuns(runs, pool, box, store, nil))
	return mux
}

func configureAPIServer(ctx context.Context, apiHandler http.Handler) *http.Server {
	return &http.Server{
		Handler:           apiHandler,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
}

func ping(ctx context.Context, db *sql.DB) error {
	ctx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	return db.PingContext(ctx)
}

func runMigrate(ctx context.Context) error {
	dsn, err := requireEnv("DATABASE_URL")
	if err != nil {
		return err
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	if err := ping(ctx, db); err != nil {
		return err
	}
	provider, err := migrations.NewProvider(db)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, migrateTimeout)
	defer cancel()
	_, err = provider.Up(ctx)
	return err
}

// runAPI serves until ctx is cancelled.
func runAPI(ctx context.Context, addr string) error {
	pool, box, store, err := openStores(ctx)
	if err != nil {
		return unlessStopped(ctx, err)
	}
	ln, runs, err := openRuns(ctx, addr, pool)
	if err != nil {
		pool.Close()
		return unlessStopped(ctx, err)
	}
	srv := configureAPIServer(ctx, buildAPIMux(runs, pool, box, store))
	slog.Info("api listening", "addr", ln.Addr().String())
	return serveAPI(ctx, srv, ln, runs, pool)
}

// unlessStopped drops a startup error once ctx is cancelled: stopping api while it starts is not a failure.
func unlessStopped(ctx context.Context, err error) error {
	if ctx.Err() == nil {
		return err
	}
	return nil
}

// openRuns takes addr before it closes the Runs left in progress, so a second api started on it by mistake
// fails without interrupting the first one's. Requests wait until serveAPI.
func openRuns(ctx context.Context, addr string, pool *pgxpool.Pool) (net.Listener, *probe.Runs, error) {
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		return nil, nil, err
	}
	runs, err := probe.NewRuns(ctx, pool)
	if err != nil {
		_ = ln.Close()
		return nil, nil, err
	}
	return ln, runs, nil
}

// serveAPI serves until ctx is cancelled, then stops requests and Runs and closes the pool, all within shutdownTimeout.
// The listener exists before Serve starts, so a cancel that lands early is harmless: Shutdown makes Serve close it
// and return ErrServerClosed.
func serveAPI(ctx context.Context, srv *http.Server, ln net.Listener, runs *probe.Runs, pool *pgxpool.Pool) error {
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()

	select {
	case err := <-errCh:
		errCh <- err // stopServer reads it.
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	// Together, so a request that will not end cannot use up the time the Runs need.
	runsErr := make(chan error, 1)
	go func() { runsErr <- runs.Shutdown(shutdownCtx) }()
	err := errors.Join(stopServer(shutdownCtx, srv, errCh), <-runsErr)

	// Close waits for every connection in use, and a stuck database could hold the process open.
	closed := make(chan struct{})
	go func() {
		pool.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-shutdownCtx.Done():
	}
	return err
}

func stopServer(ctx context.Context, srv *http.Server, errCh <-chan error) error {
	err := srv.Shutdown(ctx)
	if err != nil {
		_ = srv.Close()
	}
	if serveErr := <-errCh; !errors.Is(serveErr, http.ErrServerClosed) {
		return errors.Join(err, serveErr)
	}
	return err
}

// openStores opens what api needs before it listens. The caller closes the pool.
func openStores(ctx context.Context) (*pgxpool.Pool, *secretbox.Box, blobstore.Store, error) {
	pool, key, err := openDatabase(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	var store blobstore.Store
	box, err := secretbox.New(key)
	if err == nil {
		store, err = openBlobStore(ctx)
	}
	if err != nil {
		pool.Close()
		return nil, nil, nil, err
	}
	return pool, box, store, nil
}

// openBlobStore checks the blob store settings and makes sure its bucket is there (ADR 0017).
func openBlobStore(ctx context.Context) (blobstore.Store, error) {
	endpoint, noEndpoint := requireEnv("RUSTFS_ENDPOINT")
	bucket, noBucket := requireEnv("RUSTFS_BUCKET")
	accessKey, noAccessKey := requireEnv("RUSTFS_ACCESS_KEY")
	secretKey, noSecretKey := requireEnv("RUSTFS_SECRET_KEY")
	if err := errors.Join(noEndpoint, noBucket, noAccessKey, noSecretKey); err != nil {
		return nil, err
	}
	store, err := blobstore.New(blobstore.Config{Endpoint: endpoint, Bucket: bucket, AccessKey: accessKey, SecretKey: secretKey})
	if err != nil {
		// With every setting present, New can only refuse the endpoint.
		return nil, fmt.Errorf("RUSTFS_ENDPOINT: %w", err)
	}
	startupCtx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	// ponytail: one try, as Compose waits for a healthy RustFS; retry when api is deployed without that.
	if err := store.EnsureBucket(startupCtx); err != nil {
		return nil, fmt.Errorf("could not create the bucket, check RUSTFS_ENDPOINT, RUSTFS_BUCKET and the keys: %w", err)
	}
	return store, nil
}

// healthcheck probes the local API. addr is the bind address, so only its port is used: a wildcard
// host (0.0.0.0) is not dialable.
func healthcheck(ctx context.Context, addr string) error {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, healthcheckTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort("127.0.0.1", port)+healthPath, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthcheck: status %d", resp.StatusCode)
	}
	return nil
}

func requireEnv(name string) (string, error) {
	value := os.Getenv(name)
	if value == "" {
		return "", fmt.Errorf("%s is not set", name)
	}
	return value, nil
}

func envOr(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}
