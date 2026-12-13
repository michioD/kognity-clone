package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"kognity-backend/internal/api"
	"kognity-backend/internal/config"
	"kognity-backend/internal/coursesync"
	"kognity-backend/internal/db"
	"kognity-backend/internal/llm"
	"kognity-backend/internal/workers"
)

func main() {
	syncOnly := flag.Bool("sync-only", false, "Initialize DB, run idempotent course_sync, and exit")
	flag.Parse()

	cfg := config.Load()
	if err := cfg.EnsureDirs(); err != nil {
		log.Fatalf("Failed to create data dirs: %v", err)
	}

	conn, err := db.InitDB(cfg.ResolvedDBPath())
	if err != nil {
		log.Fatalf("Failed to initialize SQLite DB: %v", err)
	}
	defer conn.Close()

	pdfHelper := workers.NewPDFHelper(cfg.PythonExecutable(), cfg.WorkersDir())
	sympy := workers.NewWarmSymPyWorker(cfg.PythonExecutable(), cfg.WorkersDir())

	if *syncOnly {
		stats, err := coursesync.SyncCoursesFromDir(conn, cfg, pdfHelper, "", true)
		if err != nil {
			log.Fatalf("course_sync failed: %v", err)
		}
		fmt.Printf("[course_sync] courses=%d added=%d updated=%d skipped=%d crops=%d drills=%d\n",
			stats.CoursesSynced, stats.FilesAdded, stats.FilesUpdated, stats.FilesSkipped, stats.CropsCreated, stats.DrillsSeeded)
		return
	}

	// Start warm SymPy worker non-fatally (falls back cleanly on demand if Python/SymPy missing)
	if err := sympy.Start(); err != nil {
		log.Printf("[WARN] Warm SymPy worker unavailable on startup: %v", err)
	} else {
		defer sympy.Stop()
	}

	if cfg.AutoSyncOnStartup {
		go func() {
			if stats, err := coursesync.SyncCoursesFromDir(conn, cfg, pdfHelper, "", true); err != nil {
				log.Printf("[startup] Course sync warning: %v", err)
			} else {
				log.Printf("[startup] Synced %d courses (+%d files, +%d crops, +%d drills)",
					stats.CoursesSynced, stats.FilesAdded, stats.CropsCreated, stats.DrillsSeeded)
			}
		}()
	}

	router := llm.NewRouter(cfg)
	srv := api.NewServer(conn, cfg, sympy, pdfHelper, router)
	if rConn, rErr := db.OpenReadDB(cfg.ResolvedDBPath()); rErr == nil {
		defer rConn.Close()
		srv.ReadDB = rConn
	}

	host := os.Getenv("HOST")
	if host == "" {
		host = "0.0.0.0"
	}
	addr := host + ":" + cfg.Port
	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		log.Printf("Cognity Go backend listening on http://%s (db=%s)", addr, cfg.ResolvedDBPath())
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("HTTP server error: %v", err)
		}
	}()

	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(ctx)
}
