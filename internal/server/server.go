package server

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"spotgrab95/internal/media"
	"spotgrab95/internal/model"
)

type exporter func(context.Context, model.Track, string, media.Format) (string, error)
type Server struct {
	export exporter
	assets string
	slots  chan struct{}
}

// New shares the export concurrency limit across all requests.
func New(assets string, export exporter) *Server {
	return &Server{assets: assets, export: export, slots: make(chan struct{}, parallelism)}
}

func Serve(ctx context.Context, bind string) error {
	for _, name := range []string{"dist/index.html", "dist/app.js", "dist/style.css"} {
		if _, err := os.Stat(name); err != nil {
			return fmt.Errorf("run npm run build first: %w", err)
		}
	}
	srv := http.Server{Addr: bind + ":8765", Handler: New("dist", media.Engine{}.Export), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
	go func() { <-ctx.Done(); srv.Close() }()
	log.Print("SpotGrab95 http://127.0.0.1:8765/")
	err := srv.ListenAndServe()
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}
