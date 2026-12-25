package objvfs

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	_ "github.com/ncruces/go-sqlite3/driver"
)

func TestSleepAndColdWakeOverObjectStorage(t *testing.T) {
	mem := NewMemStore()
	Register("objvfs_test_wake", "actors", mem)

	db1, err := sql.Open("sqlite3", "file:bot-42.db?vfs=objvfs_test_wake")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db1.Exec(`PRAGMA journal_mode=MEMORY; CREATE TABLE messages (id INTEGER PRIMARY KEY, body TEXT);`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50; i++ {
		if _, err := db1.Exec(`INSERT INTO messages (body) VALUES (?)`, fmt.Sprintf("msg-%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := db1.Close(); err != nil {
		t.Fatal(err)
	}
	if mem.ObjectCount() == 0 {
		t.Fatal("expected dirty 4KB pages flushed to object store")
	}

	db2, err := sql.Open("sqlite3", "file:bot-42.db?vfs=objvfs_test_wake")
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()

	var count int
	if err := db2.QueryRow(`SELECT COUNT(*) FROM messages`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 50 {
		t.Fatalf("expected 50 rows after cold wake, got %d", count)
	}
}

func TestHundredIsolatedPerAgentSQLiteDBs(t *testing.T) {
	mem := NewMemStore()
	Register("objvfs_test_100", "fleet", mem)

	const numAgents = 100
	var wg sync.WaitGroup
	errs := make(chan error, numAgents)

	for i := 0; i < numAgents; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			dsn := fmt.Sprintf("file:agent-%d.db?vfs=objvfs_test_100", id)
			db, err := sql.Open("sqlite3", dsn)
			if err != nil {
				errs <- err
				return
			}
			if _, err := db.Exec(`PRAGMA journal_mode=MEMORY; CREATE TABLE kv (k TEXT PRIMARY KEY, v TEXT);`); err != nil {
				errs <- err
				return
			}
			if _, err := db.Exec(`INSERT INTO kv VALUES ('owner', ?)`, fmt.Sprintf("agent-%d", id)); err != nil {
				errs <- err
				return
			}
			if err := db.Close(); err != nil {
				errs <- err
				return
			}

			dbWake, err := sql.Open("sqlite3", dsn)
			if err != nil {
				errs <- err
				return
			}
			defer dbWake.Close()
			var owner string
			if err := dbWake.QueryRow(`SELECT v FROM kv WHERE k = 'owner'`).Scan(&owner); err != nil {
				errs <- err
				return
			}
			if owner != fmt.Sprintf("agent-%d", id) {
				errs <- fmt.Errorf("agent %d got wrong owner %q", id, owner)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	t.Logf("100 isolated agents slept & woke cleanly (%d objects in S3/R2 store)", mem.ObjectCount())
}

func TestS3StoreSigV4RoundTrip(t *testing.T) {
	store := make(map[string][]byte)
	var mu sync.Mutex
	var gotAuth string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodPut:
			b, _ := io.ReadAll(r.Body)
			store[r.URL.Path] = b
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			b, ok := store[r.URL.Path]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(b)
		case http.MethodDelete:
			delete(store, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer srv.Close()

	s3 := NewS3Store(S3Config{
		Endpoint:        srv.URL,
		Bucket:          "clankr-actors",
		Region:          "auto",
		AccessKeyID:     "AKIA_TEST",
		SecretAccessKey: "SECRET_TEST",
	})
	ctx := context.Background()
	if err := s3.Put(ctx, "actors/bot-1/pages/0", []byte("page0-bytes")); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(gotAuth, "AWS4-HMAC-SHA256 Credential=AKIA_TEST/") {
		t.Fatalf("expected SigV4 header, got %q", gotAuth)
	}
	got, err := s3.Get(ctx, "actors/bot-1/pages/0")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "page0-bytes" {
		t.Fatalf("unexpected body %q", string(got))
	}
	if err := s3.Delete(ctx, "actors/bot-1/pages/0"); err != nil {
		t.Fatal(err)
	}
	if _, err := s3.Get(ctx, "actors/bot-1/pages/0"); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}
