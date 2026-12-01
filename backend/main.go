package main

import (
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type Link struct {
	ID uint `gorm:"primaryKey"`
	Url string
	Title string
	Type string // article, x post, video, etc
	WordCount int
	ReadAt *time.Time // time or nil
	TimeSpent int
}

func healthz(logger *slog.Logger) http.HandlerFunc {
	return func (w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)

		fmt.Fprintln(w, "healthz ok")
		logger.Info("healthz ok")
	}
}

func readyz(db *gorm.DB, logger*slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r*http.Request) {
		sqlDB, err := db.DB()
		if err != nil {
			logger.Error("failed to get db connection",
						"error", err)
			os.Exit(1)
			return
		}

		err = sqlDB.PingContext(r.Context())
		if err != nil {
			logger.Error("db health check failed",
						"error", err)
			os.Exit(1)
			return
		}

		w.WriteHeader(http.StatusOK)
		fmt.Fprintln(w, "readyz ok")
		logger.Info("readyz ok")
	}
}

func main() {
	db, err := gorm.Open(sqlite.Open("dev.db"), &gorm.Config{})
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	http.HandleFunc("GET /api/healthz", healthz(logger))
	http.HandleFunc("GET /api/readyz", readyz(db, logger))

	if err != nil {
		logger.Error("db failed to connect",
					"error", err)
		os.Exit(1)
	}

	err = db.AutoMigrate(&Link{})
	if err != nil {
		logger.Error("db migration failed",
					"error", err)
		os.Exit(1)
	}

	logger.Info("server started",
				"port", 8080)

	err = http.ListenAndServe(":8080", nil)
	if err != nil {
		logger.Error("server failed",
					"error", err)
		os.Exit(1)
	}
}