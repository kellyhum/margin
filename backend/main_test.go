package main

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// helpers
func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()

	db, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("could not open test db: %v", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("could not get sql db: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)

	err = db.AutoMigrate(&Link{})
	if err != nil {
		t.Fatalf("could not migrate test db: %v", err)
	}

	return db
}

func newTestLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func sendRequest(handler http.HandlerFunc, method string, path string, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	recorder := httptest.NewRecorder()

	handler(recorder, request)

	return recorder
}

func checkStatus(t *testing.T, recorder *httptest.ResponseRecorder, wantStatus int) {
	t.Helper()

	if recorder.Code != wantStatus {
		t.Errorf("status = %d, want %d", recorder.Code, wantStatus)
	}
}

func countLinks(t *testing.T, db *gorm.DB) int64 {
	t.Helper()

	var count int64

	result := db.Model(&Link{}).Count(&count)
	if result.Error != nil {
		t.Fatalf("could not count links: %v", result.Error)
	}

	return count
}

func findLinkByTitle(links []Link, title string) *Link {
	for i := range links {
		if links[i].Title == title {
			return &links[i]
		}
	}

	return nil
}

// unit tests
func TestGetLinkType(t *testing.T) {
	testCases := []struct {
		name     string
		inputURL string
		want     string
	}{
		{name: "youtube", inputURL: "https://youtube.com/watch?v=abc", want: "video"},
		{name: "youtube with www", inputURL: "https://www.youtube.com/watch?v=abc", want: "video"},
		{name: "youtube short link", inputURL: "https://youtu.be/abc", want: "video"},
		{name: "x post", inputURL: "https://x.com/someone/status/1", want: "x post"},
		{name: "x post with www", inputURL: "https://www.x.com/someone/status/1", want: "x post"},
		{name: "blog post", inputURL: "https://go.dev/blog/go1.22", want: "article"},
		{name: "unknown site", inputURL: "https://example.com/anything", want: "article"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			parsedURL, err := url.Parse(testCase.inputURL)
			if err != nil {
				t.Fatalf("bad test url %q: %v", testCase.inputURL, err)
			}

			linkType := getLinkType(parsedURL)
			if linkType != testCase.want {
				t.Errorf("getLinkType(%q) = %q, want %q", testCase.inputURL, linkType, testCase.want)
			}
		})
	}
}

func TestCalculateReadingTimeSecs(t *testing.T) {
	testCases := []struct {
		name     string
		numWords int
		wpm      int
		want     int
	}{
		{name: "no words", numWords: 0, wpm: 200, want: 0},
		{name: "zero wpm", numWords: 200, wpm: 0, want: 0},
		{name: "one minute", numWords: 200, wpm: 200, want: 60},
		{name: "several minutes", numWords: 900, wpm: 200, want: 270},
		{name: "under a second", numWords: 1, wpm: 200, want: 0},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			got := calculateReadingTimeSecs(testCase.numWords, testCase.wpm)
			if got != testCase.want {
				t.Errorf("calculateReadingTimeSecs(%d, %d) = %d, want %d",
					testCase.numWords, testCase.wpm, got, testCase.want)
			}
		})
	}
}

// integration tests
func TestHealthz(t *testing.T) {
	handler := healthz(newTestLogger())

	recorder := sendRequest(handler, http.MethodGet, "/api/healthz", "")

	checkStatus(t, recorder, http.StatusOK)

	body := strings.TrimSpace(recorder.Body.String())
	if body != "healthz ok" {
		t.Errorf("body = %q, want %q", body, "healthz ok")
	}
}

func TestReadyz(t *testing.T) {
	handler := readyz(newTestDB(t), newTestLogger())

	recorder := sendRequest(handler, http.MethodGet, "/api/readyz", "")

	checkStatus(t, recorder, http.StatusOK)
}

func TestSaveLinkRejectsBadInput(t *testing.T) {
	testCases := []struct {
		name string
		body string
	}{
		{name: "not json", body: "oops"},
		{name: "empty body", body: ""},
		{name: "empty url", body: `{"url": ""}`},
		{name: "no scheme or host", body: `{"url": "hello"}`},
		{name: "ftp link instead of http or https", body: `{"url": "ftp://example.com/file"}`},
		{name: "javascript code instead of a link", body: `{"url": "javascript:alert(1)"}`},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			db := newTestDB(t)
			handler := saveLink(db, newTestLogger())

			recorder := sendRequest(handler, http.MethodPost, "/api/links", testCase.body)

			checkStatus(t, recorder, http.StatusBadRequest)

			count := countLinks(t, db)
			if count != 0 {
				t.Errorf("saved %d links, want 0", count)
			}
		})
	}
}

func TestGetLinksEmpty(t *testing.T) {
	handler := getLinks(newTestDB(t), newTestLogger())

	recorder := sendRequest(handler, http.MethodGet, "/api/links", "")

	checkStatus(t, recorder, http.StatusOK)

	contentType := recorder.Header().Get("Content-Type")
	if contentType != "application/json" {
		t.Errorf("Content-Type = %q, want %q", contentType, "application/json")
	}

	body := strings.TrimSpace(recorder.Body.String())
	if body != "[]" {
		t.Errorf("body = %q, want %q", body, "[]")
	}
}

func TestGetLinksReturnsSavedLinks(t *testing.T) {
	db := newTestDB(t)

	article := Link{Url: "https://go.dev/blog/a", Title: "An article", Type: "article", WordCount: 400}
	video := Link{Url: "https://youtu.be/abc", Title: "A video", Type: "video", WordCount: 0}

	result := db.Create(&article)
	if result.Error != nil {
		t.Fatalf("could not save article: %v", result.Error)
	}

	result = db.Create(&video)
	if result.Error != nil {
		t.Fatalf("could not save video: %v", result.Error)
	}

	handler := getLinks(db, newTestLogger())
	recorder := sendRequest(handler, http.MethodGet, "/api/links", "")

	checkStatus(t, recorder, http.StatusOK)

	var links []Link
	err := json.NewDecoder(recorder.Body).Decode(&links)
	if err != nil {
		t.Fatalf("could not decode response: %v", err)
	}

	if len(links) != 2 {
		t.Fatalf("got %d links, want 2", len(links))
	}

	gotArticle := findLinkByTitle(links, "An article")
	if gotArticle == nil {
		t.Fatalf("article missing from response")
	}
	if gotArticle.EstimatedSecs != 120 {
		t.Errorf("article EstimatedSecs = %d, want 120", gotArticle.EstimatedSecs)
	}

	gotVideo := findLinkByTitle(links, "A video")
	if gotVideo == nil {
		t.Fatalf("video missing from response")
	}
	if gotVideo.EstimatedSecs != 0 {
		t.Errorf("video EstimatedSecs = %d, want 0", gotVideo.EstimatedSecs)
	}
}
