package main

import (
	"log"
	"net/http"
	"time"

	"subnet-lifecycle/internal/config"
	"subnet-lifecycle/internal/httpapi"
	"subnet-lifecycle/internal/service"
	"subnet-lifecycle/internal/store"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	st, err := store.Open(cfg.DBPath, cfg.BusyTimeoutMs)
	if err != nil {
		log.Fatalf("store: %v", err)
	}
	defer st.Close()

	svc := service.New(st, cfg.MinPrefix, cfg.MaxPrefix)
	handler := httpapi.NewRouter(svc)

	// Background worker reclaiming expired reservations.
	reaper := service.NewReaper(svc, time.Duration(cfg.ReapIntervalS)*time.Second)
	reaper.Start()
	defer reaper.Stop()

	log.Printf("listening on %s (db=%s)", cfg.HTTPAddr, cfg.DBPath)
	if err := http.ListenAndServe(cfg.HTTPAddr, handler); err != nil {
		log.Fatalf("server: %v", err)
	}
}
