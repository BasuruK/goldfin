package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/BasuruK/goldfin/internal/blobstore"
	"github.com/BasuruK/goldfin/internal/probe"
	"github.com/BasuruK/goldfin/internal/secretbox"
	"github.com/BasuruK/goldfin/internal/testdb"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestSubcommand(t *testing.T) {
	sub, err := subcommand([]string{"goldfin", "api"})
	if err != nil || sub != "api" {
		t.Fatalf("api: got %q, %v", sub, err)
	}

	_, err = subcommand([]string{"goldfin"})
	if err == nil {
		t.Fatal("expected usage error")
	}

	_, err = subcommand([]string{"goldfin", "migrate", "--dry-run"})
	if err == nil {
		t.Fatal("expected error for trailing arguments")
	}

	_, err = subcommand([]string{"goldfin", "worker"})
	if err == nil {
		t.Fatal("expected the removed worker subcommand to be unknown")
	}

	_, err = subcommand([]string{"goldfin", "nope"})
	if err == nil {
		t.Fatal("expected unknown subcommand error")
	}
}

func TestHealthz(t *testing.T) {
	mux := http.NewServeMux()
	registerAPIRoutes(mux)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, healthPath, nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d", rec.Code)
	}
	if rec.Body.String() != "ok" {
		t.Fatalf("body: got %q", rec.Body.String())
	}
}

func TestHealthcheck(t *testing.T) {
	mux := http.NewServeMux()
	registerAPIRoutes(mux)
	ok := httptest.NewServer(mux)
	defer ok.Close()
	if err := healthcheck(t.Context(), ok.Listener.Addr().String()); err != nil {
		t.Fatalf("healthy api: %v", err)
	}

	bad := httptest.NewServer(http.NotFoundHandler())
	defer bad.Close()
	if err := healthcheck(t.Context(), bad.Listener.Addr().String()); err == nil {
		t.Fatal("expected error for non-200 status")
	}

	down := httptest.NewServer(mux)
	addr := down.Listener.Addr().String()
	down.Close()
	if err := healthcheck(t.Context(), addr); err == nil {
		t.Fatal("expected error when nothing is listening")
	}
}

func TestRunAPIReturnsNilAfterCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := runAPI(ctx, "127.0.0.1:0"); err != nil {
		t.Fatalf("runAPI after cancel: %v", err)
	}
}

const blobStoreKey = "sentinel-blob-key"

// startupSettings gives runAPI a real database and a blob store served by rustfs.
func startupSettings(t *testing.T, rustfs http.HandlerFunc) *pgxpool.Pool {
	t.Helper()
	pool, db := testdb.New(t)
	testdb.MigrateUp(t, t.Context(), db)
	dsn, err := url.Parse(pool.Config().ConnConfig.ConnString())
	if err != nil {
		t.Fatal(err)
	}
	query := dsn.Query()
	query.Set("search_path", pool.Config().ConnConfig.RuntimeParams["search_path"]) // ConnString leaves the schema out.
	dsn.RawQuery = query.Encode()
	server := httptest.NewServer(rustfs)
	t.Cleanup(server.Close)
	t.Setenv("DATABASE_URL", dsn.String())
	t.Setenv("APP_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32)))
	t.Setenv("RUSTFS_ENDPOINT", server.URL)
	t.Setenv("RUSTFS_BUCKET", "goldfin-documents")
	t.Setenv("RUSTFS_ACCESS_KEY", blobStoreKey)
	t.Setenv("RUSTFS_SECRET_KEY", blobStoreKey)
	return pool
}

// busyAddr is taken, so a runAPI that wrongly gets through startup fails at once instead of serving.
func busyAddr(t *testing.T) string {
	t.Helper()
	busy, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = busy.Close() })
	return busy.Addr().String()
}

func TestOpenStoresReturnsTheCredentialBoxAndTheBlobStore(t *testing.T) {
	var requests []string
	startupSettings(t, func(_ http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.Path)
	})
	pool, box, store, err := openStores(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if box == nil {
		t.Fatal("no box to encrypt Credentials with")
	}
	if err := store.Put(t.Context(), "doc", []byte("bytes")); err != nil {
		t.Fatal(err)
	}
	if want := []string{"PUT /goldfin-documents", "PUT /goldfin-documents/doc"}; !slices.Equal(requests, want) {
		t.Fatalf("the store got %v, want %v", requests, want)
	}
}

func TestRunAPIRefusesABadBlobStoreSetting(t *testing.T) {
	for _, tc := range []struct{ name, setting, value string }{
		{name: "no endpoint", setting: "RUSTFS_ENDPOINT"},
		{name: "endpoint without a scheme", setting: "RUSTFS_ENDPOINT", value: "rustfs:9000"},
		{name: "no bucket", setting: "RUSTFS_BUCKET"},
		{name: "no access key", setting: "RUSTFS_ACCESS_KEY"},
		{name: "no secret key", setting: "RUSTFS_SECRET_KEY"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			startupSettings(t, func(http.ResponseWriter, *http.Request) { t.Error("the store was called") })
			t.Setenv(tc.setting, tc.value)

			err := runAPI(t.Context(), busyAddr(t))
			if err == nil || !strings.Contains(err.Error(), tc.setting) || strings.Contains(err.Error(), blobStoreKey) {
				t.Fatalf("got %v, want a refusal naming %s and no key", err, tc.setting)
			}
		})
	}
}

func TestRunAPIStopsWhenTheBucketCannotBeCreated(t *testing.T) {
	// The status and code RustFS 1.1.0 was recorded to give a wrong key, with the key echoed back.
	startupSettings(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, "<Error><Code>InvalidAccessKeyId</Code><Message>"+blobStoreKey+"</Message></Error>")
	})

	err := runAPI(t.Context(), busyAddr(t))
	if !errors.Is(err, blobstore.ErrUnavailable) || !strings.Contains(err.Error(), "bucket") || strings.Contains(err.Error(), blobStoreKey) {
		t.Fatalf("got %v, want a bucket failure with no key", err)
	}
}

func TestRunAPIReturnsNilWhenCancelledWhileCreatingTheBucket(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	startupSettings(t, func(_ http.ResponseWriter, r *http.Request) {
		cancel()
		<-r.Context().Done()
	})

	if err := runAPI(ctx, busyAddr(t)); err != nil {
		t.Fatalf("runAPI cancelled during startup: %v", err)
	}
}

func TestRunAPIDoesNotLogListeningWhenBindFails(t *testing.T) {
	var created []string
	startupSettings(t, func(_ http.ResponseWriter, r *http.Request) {
		created = append(created, r.Method+" "+r.URL.Path)
	})
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	var bindError *net.OpError
	if err := runAPI(t.Context(), busyAddr(t)); !errors.As(err, &bindError) || bindError.Op != "listen" {
		t.Fatalf("expected a bind error, got %v", err)
	}
	if bytes.Contains(logs.Bytes(), []byte("api listening")) {
		t.Fatalf("logged listening although the bind failed: %s", logs.String())
	}
	if want := []string{"PUT /goldfin-documents"}; !slices.Equal(created, want) {
		t.Fatalf("before listening the store got %v, want %v", created, want)
	}
}

func TestPingHonoursExpiredContext(t *testing.T) {
	db, err := sql.Open("pgx", "postgres://u:p@127.0.0.1:1/db?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := ping(ctx, db); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestProductionAPIServerExposesOCRProbeAndConnectors(t *testing.T) {
	pool, db := testdb.New(t)
	testdb.MigrateUp(t, t.Context(), db)
	box, err := secretbox.New(bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	runs, err := probe.NewRuns(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	srv := configureAPIServer(t.Context(), buildAPIMux(runs, pool, box, &blobstore.Fake{}))
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = srv.Close()
		_ = ln.Close()
	})
	go func() { _ = srv.Serve(ln) }()

	base := "http://" + ln.Addr().String()
	listReq, err := http.NewRequestWithContext(t.Context(), http.MethodGet, base+"/api/v1/connectors", nil)
	if err != nil {
		t.Fatal(err)
	}
	list, err := http.DefaultClient.Do(listReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = list.Body.Close() }()
	if list.StatusCode != http.StatusOK {
		t.Fatalf("connectors list: %d", list.StatusCode)
	}

	runReq, err := http.NewRequestWithContext(t.Context(), http.MethodPost, base+"/api/v1/saved-workflows/none/runs", nil)
	if err != nil {
		t.Fatal(err)
	}
	run, err := http.DefaultClient.Do(runReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = run.Body.Close() }()
	if refused, err := io.ReadAll(run.Body); err != nil || run.StatusCode != http.StatusNotFound || !strings.Contains(string(refused), "Workflow not found.") {
		t.Fatalf("starting a Run must be mounted: %d %s %v", run.StatusCode, refused, err)
	}

	ocrReq, err := http.NewRequestWithContext(t.Context(), http.MethodPost, base+"/api/v1/probes/ocr", strings.NewReader("not multipart"))
	if err != nil {
		t.Fatal(err)
	}
	ocrReq.Header.Set("Content-Type", "text/plain")
	ocr, err := http.DefaultClient.Do(ocrReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ocr.Body.Close() }()
	if ocr.StatusCode != http.StatusBadRequest {
		t.Fatalf("OCR probe must be mounted, not 404: %d", ocr.StatusCode)
	}
	body, err := io.ReadAll(ocr.Body)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "Invalid OCR request") {
		t.Fatalf("unexpected OCR error body: %s", body)
	}

	llmReq, err := http.NewRequestWithContext(t.Context(), http.MethodPost, base+"/api/v1/probes/llm", strings.NewReader("not json"))
	if err != nil {
		t.Fatal(err)
	}
	llm, err := http.DefaultClient.Do(llmReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = llm.Body.Close() }()
	if llm.StatusCode != http.StatusBadRequest {
		t.Fatalf("LLM probe must be mounted, not 404: %d", llm.StatusCode)
	}
	llmBody, err := io.ReadAll(llm.Body)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(llmBody), "Invalid LLM request") {
		t.Fatalf("unexpected LLM error body: %s", llmBody)
	}
}

func TestAPIServerTimeoutsKeepDefaultRoutesShort(t *testing.T) {
	const short = 30 * time.Second
	if readTimeout != short || writeTimeout != short {
		t.Fatalf("health and Connector routes should use short server timeouts: read=%s write=%s", readTimeout, writeTimeout)
	}
	if readTimeout != writeTimeout {
		t.Fatalf("read and write timeouts should match: %s vs %s", readTimeout, writeTimeout)
	}
}

func TestRequireEnv(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	if _, err := requireEnv("DATABASE_URL"); err == nil {
		t.Fatal("expected error for unset DATABASE_URL")
	}

	t.Setenv("DATABASE_URL", "postgres://127.0.0.1:5432/goldfin")
	got, err := requireEnv("DATABASE_URL")
	if err != nil || got != "postgres://127.0.0.1:5432/goldfin" {
		t.Fatalf("got %q, %v", got, err)
	}
}

// addRun saves a Run in progress with one Document executing and one not yet reached.
func addRun(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), `WITH g AS (INSERT INTO workflows (id, name, nodes_json) VALUES ('g', 'G', '[]')),
		w AS (INSERT INTO saved_workflows (id, name, graph_id) VALUES ('w', 'Daily', 'g')),
		r AS (INSERT INTO runs (id, workflow_id, workflow_name, dataset_name, definitions, state) VALUES ('r', 'w', 'Daily', 'Invoices', '{}', 'running'))
		INSERT INTO run_documents (run_id, position, document_id, document_name, document_size, state)
		VALUES ('r', 0, 'a', 'a', 1, 'running'), ('r', 1, 'b', 'b', 1, 'pending')`); err != nil {
		t.Fatal(err)
	}
}

// wantRun checks the Run's state, then its Documents' in order.
func wantRun(t *testing.T, pool *pgxpool.Pool, want string) {
	t.Helper()
	var got string
	if err := pool.QueryRow(t.Context(), `SELECT state || ' ' || (SELECT string_agg(state, '/' ORDER BY position) FROM run_documents) FROM runs`).Scan(&got); err != nil || got != want {
		t.Fatalf("the Run is %q, want %q: %v", got, want, err)
	}
}

// reopen gives a second pool on the same schema, for after serveAPI has closed the first.
func reopen(t *testing.T, pool *pgxpool.Pool) *pgxpool.Pool {
	t.Helper()
	second, err := pgxpool.NewWithConfig(t.Context(), pool.Config())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(second.Close)
	return second
}

type logLines chan string

func (l logLines) Write(line []byte) (int, error) {
	l <- string(line)
	return len(line), nil
}

func TestRunAPIClosesLeftRunsBeforeItServes(t *testing.T) {
	pool := startupSettings(t, func(http.ResponseWriter, *http.Request) {})
	addRun(t, pool)
	logs := make(logLines, 10)
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	stopped := make(chan error, 1)
	go func() { stopped <- runAPI(ctx, "127.0.0.1:0") }()

	select {
	case line := <-logs:
		if !strings.Contains(line, "api listening") {
			t.Fatal(line)
		}
	case err := <-stopped:
		t.Fatalf("api did not start: %v", err)
	}
	wantRun(t, pool, "interrupted failed/pending")
	if _, err := pool.Exec(t.Context(), `DROP TABLE runs CASCADE`); err != nil {
		t.Fatal(err)
	}
	stop()
	if err := <-stopped; err == nil || !strings.Contains(err.Error(), "42P01") {
		t.Fatalf("got %v, want the failure to close Runs at shutdown", err)
	}
}

func TestRunAPIOnATakenAddressLeavesRunsAlone(t *testing.T) {
	pool := startupSettings(t, func(http.ResponseWriter, *http.Request) {})
	addRun(t, pool)
	if err := runAPI(t.Context(), busyAddr(t)); err == nil {
		t.Fatal("started on a taken address")
	}
	wantRun(t, pool, "running running/pending")
}

func TestRunAPIStopsWhenItCannotCloseLeftRuns(t *testing.T) {
	pool := startupSettings(t, func(http.ResponseWriter, *http.Request) {})
	if _, err := pool.Exec(t.Context(), `DROP TABLE runs CASCADE`); err != nil {
		t.Fatal(err)
	}
	if err := runAPI(t.Context(), "127.0.0.1:0"); err == nil || !strings.Contains(err.Error(), "42P01") {
		t.Fatalf("got %v, want the SQLSTATE", err)
	}
}

// serving is a serveAPI with one Run executing. The Run is a stand-in, so a test decides when it ends.
type serving struct {
	pool    *pgxpool.Pool
	runs    *probe.Runs
	ln      net.Listener
	runCtx  context.Context
	runDone func()
}

func newServing(t *testing.T) *serving {
	t.Helper()
	pool, db := testdb.New(t)
	testdb.MigrateUp(t, t.Context(), db)
	ln, runs, err := openRuns(t.Context(), "127.0.0.1:0", pool)
	if err != nil {
		t.Fatal(err)
	}
	addRun(t, pool)
	runCtx, done, ok := runs.Begin()
	if !ok {
		t.Fatal("a Run was refused before shutdown")
	}
	return &serving{pool: pool, runs: runs, ln: ln, runCtx: runCtx, runDone: done}
}

func TestServeAPIWaitsForRunsThenClosesThemThenThePool(t *testing.T) {
	for name, serveFails := range map[string]bool{"signal": false, "the listener fails": true} {
		t.Run(name, func(t *testing.T) {
			s := newServing(t)
			check := reopen(t, s.pool)
			saved := make(chan error, 1)
			go func() {
				defer s.runDone()
				<-s.runCtx.Done()
				// A Document that ends during the shutdown still saves, so the pool is open and its row not yet closed.
				_, err := s.pool.Exec(context.WithoutCancel(s.runCtx), `UPDATE run_documents SET state='completed', finished_at=now() WHERE state='running'`)
				saved <- err
			}()
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			if serveFails {
				_ = s.ln.Close()
			} else {
				stop()
			}
			if err := serveAPI(ctx, configureAPIServer(ctx, http.NotFoundHandler()), s.ln, s.runs, s.pool); (err != nil) != serveFails {
				t.Fatal(err)
			}
			if err := <-saved; err != nil {
				t.Fatal(err)
			}
			wantRun(t, check, "interrupted completed/pending")
			if _, _, ok := s.runs.Begin(); ok {
				t.Fatal("a Run started after shutdown")
			}
			if s.pool.Ping(t.Context()) == nil {
				t.Fatal("the pool is still open")
			}
		})
	}
}

func TestServeAPIExitsInTimeWhenARunIsStuck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newServing(t)
		defer s.runDone()
		held, err := s.pool.Acquire(t.Context()) // As a save on a stuck database does. It also blocks pool.Close.
		if err != nil {
			t.Fatal(err)
		}
		defer held.Release()
		ctx, stop := context.WithCancel(t.Context())
		stop()
		started := time.Now()
		err = serveAPI(ctx, configureAPIServer(ctx, http.NotFoundHandler()), s.ln, s.runs, s.pool)
		if took := time.Since(started); err == nil || took != shutdownTimeout {
			t.Fatalf("returned %v after %s", err, took)
		}
		next := reopen(t, s.pool)
		wantRun(t, next, "running running/pending")
		if _, err := probe.NewRuns(t.Context(), next); err != nil { // The next start finishes the job.
			t.Fatal(err)
		}
		wantRun(t, next, "interrupted failed/pending")
	})
}

func TestServeAPIARequestThatWillNotEndDoesNotDelayRuns(t *testing.T) {
	s := newServing(t)
	s.runDone()
	check := reopen(t, s.pool)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	srv := configureAPIServer(ctx, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		stop()
		for state := ""; state != "interrupted"; { // Holds the server's shutdown until the Runs are closed.
			if err := check.QueryRow(context.WithoutCancel(r.Context()), `SELECT state FROM runs`).Scan(&state); err != nil {
				t.Error(err)
				return
			}
		}
	}))
	go func() {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+s.ln.Addr().String(), nil)
		if err != nil {
			t.Error(err)
			return
		}
		if resp, err := http.DefaultClient.Do(req); err == nil {
			_ = resp.Body.Close()
		}
	}()
	if err := serveAPI(ctx, srv, s.ln, s.runs, s.pool); err != nil {
		t.Fatalf("the request held up the Runs: %v", err)
	}
}

func TestStopServerCutsOffARequestWhenTimeRunsOut(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	arrived := make(chan struct{})
	srv := configureAPIServer(t.Context(), http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(arrived)
		<-r.Context().Done() // Ends only when its connection closes.
	}))
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+ln.Addr().String(), nil)
	if err != nil {
		t.Fatal(err)
	}
	cut := make(chan error, 1)
	go func() {
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			_ = resp.Body.Close()
		}
		cut <- err
	}()
	<-arrived
	outOfTime, cancel := context.WithCancel(t.Context())
	cancel()
	if err := stopServer(outOfTime, srv, errCh); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want the missed limit", err)
	}
	if <-cut == nil {
		t.Fatal("the request was answered")
	}
}
