package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

const UserWPM = 200
const maxUploadSize = 1<<20 // 1mb
const maxPageSize = 5<<20 // 5mb

type inputRequest struct {
	URL string `json:"url"`
}

type Link struct {
	ID uint `gorm:"primaryKey"`
	Url string
	Title string
	Type string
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
			http.Error(w, 
						"failed to get db connection", http.StatusServiceUnavailable)
			return
		}

		err = sqlDB.PingContext(r.Context())
		if err != nil {
			logger.Error("db health check failed",
						"error", err)
			http.Error(w, 
				"db health check failed", http.StatusServiceUnavailable)
			return
		}

		w.WriteHeader(http.StatusOK)
		fmt.Fprintln(w, "readyz ok")
		logger.Info("readyz ok")
	}
}

func getLinkPage(logger*slog.Logger, reqURL string)([]byte, string, error) {
	client := &http.Client{
		Timeout: 5 * time.Second,
	}

	resp, err := client.Get(reqURL)
	if err != nil {
		return nil, "", err
	}

	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		logger.Error("url status code error",
						"status", resp.StatusCode)
		return nil, "", fmt.Errorf("url status error: %d", resp.StatusCode)
	}

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxPageSize))
	if err != nil {
		logger.Error("failed to read bytes from url",
						"error", err)
		return nil, "", fmt.Errorf("failed to read bytes from url: %w", err)	
	}

	return bodyBytes, resp.Header.Get("Content-Type"), nil
}

func getLinkType(logger*slog.Logger, inputString string) string {
	inputURL, err := url.Parse(inputString)
	if err != nil {
		logger.Error("not a valid url",
					"error", err)
		os.Exit(1)
		return err.Error()
	}

	strippedHostname := strings.TrimPrefix(inputURL.Hostname(), "www.")

	switch strippedHostname {
	case "youtube.com", "youtu.be.com":
		return "video"
	
	case "x.com":
		return "x post"
	}

	resp, err := http.Get(inputURL.Host)
	if resp.StatusCode != http.StatusOK {
		logger.Error("status code invalid",
					"error", err)
		return err.Error()
	}

	return "article"
}

func calculateReadingTimeSecs(numWords int, wpm int) int {
	if numWords == 0 || wpm == 0 {
		return 0
	}

	totalSecs := (numWords * 60) / wpm

	return totalSecs
}

func saveLink(db *gorm.DB, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req inputRequest

		r.Body = http.MaxBytesReader(w, r.Body, maxUploadSize)

		err := json.NewDecoder(r.Body).Decode(&req)
		if err != nil {
			logger.Error("could not parse url body",
						"error", err)
			http.Error(w, 
						"invalid json body", http.StatusBadRequest)	
			return
		}

		parsedURL, err := url.Parse(req.URL)
		if err != nil || parsedURL.Host == "" {
			logger.Error("invalid url",
						"error", err)
			http.Error(w, 
						"invalid url", http.StatusBadRequest)	
			return
		}
		if parsedURL.Scheme != "http" && parsedURL.Scheme != "https" {
			logger.Error("not http or https",
						"scheme", parsedURL.Scheme)
			http.Error(w, 
						"not http or https", http.StatusBadRequest)	
			return
		}

		body, contentType, err := getLinkPage(logger, parsedURL.String())
		if err != nil {
			logger.Warn("could not get page", 
						"url", parsedURL.String(),
						"error", err)
		}
		fmt.Fprintln(w, 
					"type", contentType,
					"num bytes", len(body))

		// do the calls for type and min later:
		// getLinkType(url)
		// totalSecs := calculateReadingTimeSecs(..., UserWPM)
	}
}

func main() {
	dbPath := os.Getenv("DB_PATH")
	if dbPath == "" {
		dbPath = "data/dev.db"
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		logger.Error("db failed to connect",
					"error", err)
		os.Exit(1)
	}

	http.HandleFunc("GET /api/healthz", healthz(logger))
	http.HandleFunc("GET /api/readyz", readyz(db, logger))
	http.HandleFunc("POST /api/links", saveLink(db, logger))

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