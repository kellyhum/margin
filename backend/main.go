package main

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"bytes"

	readability "codeberg.org/readeck/go-readability/v2"
)

const UserWPM = 200
const maxUploadSize = 1<<20 // 1mb
const maxPageLoadTime = 5 * time.Second // 5s

type inputRequest struct {
	URL string `json:"url"`
}

type Link struct {
	ID uint `gorm:"primaryKey"`
	Url string
	Title string
	Type string
	Category *string // e.g. "learn", "fun", "tech", etc
	WordCount int
	TimeSpentSecs int
	EstimatedSecs int `gorm:"-"`
	ReadAt *time.Time // time or nil
	CreatedAt time.Time
}

func healthz(logger *slog.Logger) http.HandlerFunc {
	return func (w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)

		fmt.Fprintln(w, "healthz ok")
		logger.Info("healthz ok")
	}
}

func readyz(db *gorm.DB, logger *slog.Logger) http.HandlerFunc {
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

func getLinkType(inputURL *url.URL) string {
	strippedHostname := strings.TrimPrefix(inputURL.Hostname(), "www.")

	switch strippedHostname {
	case "youtube.com", "youtu.be":
		return "video"
	
	case "x.com":
		return "x post"
	
	default:
		return "article"
	}
}

func calculateReadingTimeSecs(numWords int, wpm int) int {
	if numWords == 0 || wpm == 0 {
		return 0
	}

	totalMins := float64(numWords) / float64(wpm)
	totalSecs := totalMins * 60

	return int(totalSecs)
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
						"could not parse url body", http.StatusBadRequest)	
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

		var articleText_buf bytes.Buffer
		article, err := readability.FromURL(parsedURL.String(), maxPageLoadTime)
		if err != nil {
			logger.Error("could not parse url",
						"url", parsedURL.String(),
						"error", err)
			http.Error(w, 
						"could not parse url", http.StatusBadGateway)	
			return
		}

		err = article.RenderText(&articleText_buf) 
		if err != nil {
			logger.Error("could not render article text",
						"url", parsedURL.String(),
						"error", err)
			http.Error(w, 
						"could not render article text", http.StatusBadGateway)	
			return
		}

		articleTitle := article.Title()
		articleText := articleText_buf.String()
		articleWordCount := len(strings.Fields(articleText))
		articleReadingTime := calculateReadingTimeSecs(articleWordCount, UserWPM)
		articleType := getLinkType(parsedURL)

		link := Link{
			Url: parsedURL.String(),
			Title: articleTitle,
			Type: articleType,
			WordCount: articleWordCount,
			EstimatedSecs: articleReadingTime,
		}

		result := db.Create(&link)
		if result.Error != nil {
			logger.Error("could not save url",
						"error", result.Error)
			http.Error(w, 
						"could not save url", http.StatusInternalServerError)	
			return
		}

		logger.Info("link created",
					"id", link.ID,
					"url", link.Url,
					"title", link.Title,
					"word_count", link.WordCount)

		w.WriteHeader(http.StatusCreated)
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