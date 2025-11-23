package main

import (
	"log"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/render"
	"github.com/qwertyEg/Pull-Request-Reviewer-Assignment-Service/internal/config"
	"github.com/qwertyEg/Pull-Request-Reviewer-Assignment-Service/internal/service"
	"github.com/qwertyEg/Pull-Request-Reviewer-Assignment-Service/internal/storage/postgres"
	handler "github.com/qwertyEg/Pull-Request-Reviewer-Assignment-Service/internal/transport/http"
)

func main() {
	cfg := config.Load()

	dbPool, err := postgres.New(cfg.DB)
	if err != nil {
		log.Fatalf("Failed to init storage: %v", err)
	}
	defer dbPool.Close()

	repo := postgres.NewRepository(dbPool)
	svc := service.NewPRService(repo)
	h := handler.NewHandler(svc)

	r := chi.NewRouter()
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)

	r.Use(render.SetContentType(render.ContentTypeJSON))

	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("OK"))
	})

	h.RegisterRoutes(r)

	log.Printf("Server starting on port %s", cfg.HTTPPort)
	if err := http.ListenAndServe(":"+cfg.HTTPPort, r); err != nil {
		log.Fatalf("Server stopped: %v", err)
	}
}
