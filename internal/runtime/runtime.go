package runtime

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"

	"github.com/simonbalfe/clankr/internal/actor"
	"github.com/simonbalfe/clankr/internal/api"
	"github.com/simonbalfe/clankr/internal/auth"
	"github.com/simonbalfe/clankr/internal/objvfs"
	"github.com/simonbalfe/clankr/internal/store"
	"github.com/simonbalfe/clankr/internal/trace"
)

type App struct {
	Store       *store.Store
	Tracer      *trace.Tracer
	Sup         *actor.Supervisor
	Auth        *auth.Manager
	StorageMode string
}

func Open(ctx context.Context) (*App, error) {
	dbPath := EnvOr("CLANKR_DB", "data/clankr.sqlite")
	traceDBPath := EnvOr("CLANKR_TRACE_DB", "data/telemetry.sqlite")
	sessionDir := EnvOr("CLANKR_SESSIONS", "data/sessions")
	piBin := EnvOr("PI_BIN", "pi")

	storageMode := "local-sqlite"
	s3Endpoint := os.Getenv("S3_ENDPOINT")
	if s3Endpoint == "" && os.Getenv("R2_ACCOUNT_ID") != "" {
		s3Endpoint = fmt.Sprintf("https://%s.r2.cloudflarestorage.com", os.Getenv("R2_ACCOUNT_ID"))
	}
	s3Bucket := EnvOr("S3_BUCKET", os.Getenv("R2_BUCKET_NAME"))
	s3Access := EnvOr("S3_ACCESS_KEY_ID", os.Getenv("R2_ACCESS_KEY_ID"))
	s3Secret := EnvOr("S3_SECRET_ACCESS_KEY", os.Getenv("R2_SECRET_ACCESS_KEY"))

	if s3Endpoint != "" && s3Bucket != "" && s3Access != "" && s3Secret != "" {
		s3Store := objvfs.NewS3Store(objvfs.S3Config{
			Endpoint:        s3Endpoint,
			Bucket:          s3Bucket,
			Region:          EnvOr("S3_REGION", "auto"),
			AccessKeyID:     s3Access,
			SecretAccessKey: s3Secret,
		})
		prefix := EnvOr("S3_PREFIX", "clankr")
		dbName := EnvOr("CLANKR_DB_NAME", "clankr.db")
		objvfs.Register("objvfs", prefix, s3Store)
		dbPath = fmt.Sprintf("file:%s?vfs=objvfs", dbName)
		traceDBPath = "file:telemetry.db?vfs=objvfs"
		storageMode = fmt.Sprintf("s3-objvfs (bucket=%s, prefix=%s)", s3Bucket, prefix)
	} else {
		if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
			return nil, err
		}
	}

	st, err := store.Open(dbPath)
	if err != nil {
		return nil, err
	}

	tr, err := trace.Open(traceDBPath)
	if err != nil {
		_ = st.Close()
		return nil, err
	}

	sup := actor.NewSupervisor(st, nil, nil, sessionDir)
	sup.Tracer = tr
	if err := sup.Start(ctx); err != nil {
		_ = tr.Close()
		_ = st.Close()
		return nil, err
	}

	return &App{
		Store:       st,
		Tracer:      tr,
		Sup:         sup,
		Auth:        auth.NewManager(piBin),
		StorageMode: storageMode,
	}, nil
}

func (a *App) Handler(staticDir string) http.Handler {
	return (&api.Server{
		Store:     a.Store,
		Tracer:    a.Tracer,
		Sup:       a.Sup,
		Auth:      a.Auth,
		StaticDir: staticDir,
	}).Handler()
}

func (a *App) WebhookHandler() http.Handler {
	return (&api.Server{
		Store:  a.Store,
		Tracer: a.Tracer,
		Sup:    a.Sup,
		Auth:   a.Auth,
	}).WebhookOnlyHandler()
}

func (a *App) Close() {
	if a.Sup != nil {
		a.Sup.Stop()
	}
	if a.Tracer != nil {
		_ = a.Tracer.Close()
	}
	if a.Store != nil {
		_ = a.Store.Close()
	}
}

func EnvOr(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}
