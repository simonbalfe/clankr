package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/simonbalfe/clankr/internal/runtime"
)

func main() {
	app, err := runtime.Open(context.Background())
	if err != nil {
		log.Fatal(err)
	}
	defer app.Close()

	port := runtime.EnvOr("PORT", "8787")
	srv := &http.Server{
		Addr:    "127.0.0.1:" + port,
		Handler: app.Handler(runtime.EnvOr("CLANKR_WEB_DIR", "web/dist")),
	}

	go func() {
		log.Printf("clankr listening on http://%s (storage=%s)", srv.Addr, app.StorageMode)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig
	_ = srv.Close()
}
