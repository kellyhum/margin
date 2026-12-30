package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/joho/godotenv"
	"golang.org/x/time/rate"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// helpers
var testDB *gorm.DB

func openTestDB(t *testing.T) *gorm.DB {
	t.Helper()

	config := &gorm.Config{
		Logger:         gormlogger.Default.LogMode(gormlogger.Silent),
		TranslateError: true,
	}

	godotenv.Load()

	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatalf("TEST_DATABASE_URL not set")
	}

	db, err := gorm.Open(postgres.Open(dsn), config)
	if err != nil {
		t.Fatalf("could not open test db: %v", err)
	}

	err = db.AutoMigrate(&Link{}, &ReadEvent{}, &User{}, &Device{}, &AuthCode{})
	if err != nil {
		t.Fatalf("could not migrate test db: %v", err)
	}

	return db
}

func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()

	if testDB == nil {
		testDB = openTestDB(t)
	}

	result := testDB.Exec("TRUNCATE links, read_events, users, devices, auth_codes RESTART IDENTITY")
	if result.Error != nil {
		t.Fatalf("could not empty test db: %v", result.Error)
	}

	return testDB
}

func newTestLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// handler tests skip requireAuth and put these ids in the context themselves.
// links have no foreign key to users, so these users don't need rows in the db
const (
	testUserID    uint   = 1
	testDeviceID  string = "00000000-0000-0000-0000-000000000001"
	otherUserID   uint   = 2
	otherDeviceID string = "00000000-0000-0000-0000-000000000002"
)

// sends the request as the test user, the same way requireAuth would after checking a token
func sendRequest(handler http.HandlerFunc, method string, path string, body string) *httptest.ResponseRecorder {
	return sendRequestAs(handler, testUserID, testDeviceID, method, path, body)
}

func sendRequestAs(handler http.HandlerFunc, userID uint, deviceID string, method string, path string, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))

	ctx := context.WithValue(request.Context(), userIDKey, userID)
	ctx = context.WithValue(ctx, deviceIDKey, deviceID)

	recorder := httptest.NewRecorder()
	handler(recorder, request.WithContext(ctx))

	return recorder
}

// sends the request with no user in the context, like a route someone forgot to wrap in requireAuth
func sendRequestWithoutUser(handler http.HandlerFunc, method string, path string, body string) *httptest.ResponseRecorder {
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

// saves the link for the test user unless it already has a UserID
func saveTestLink(t *testing.T, db *gorm.DB, link Link) {
	t.Helper()

	if link.UserID == 0 {
		link.UserID = testUserID
	}

	result := db.Create(&link)
	if result.Error != nil {
		t.Fatalf("could not save test link %q: %v", link.Title, result.Error)
	}
}

func countReadEvents(t *testing.T, db *gorm.DB) int64 {
	t.Helper()

	var count int64

	result := db.Model(&ReadEvent{}).Count(&count)
	if result.Error != nil {
		t.Fatalf("could not count read events: %v", result.Error)
	}

	return count
}

func loadLink(t *testing.T, db *gorm.DB, linkID uint) Link {
	t.Helper()

	var link Link

	result := db.First(&link, linkID)
	if result.Error != nil {
		t.Fatalf("could not load link %d: %v", linkID, result.Error)
	}

	return link
}

func newTestEvent(eventType EventType, occurredAt time.Time) ReadEvent {
	return ReadEvent{
		Type:       eventType,
		OccurredAt: occurredAt,
	}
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

func TestNormalizeLink(t *testing.T) {
	testCases := []struct {
		name     string
		inputURL string
		want     string
		wantErr  bool
	}{
		// validation
		{name: "empty", inputURL: "", wantErr: true},
		{name: "http is rejected", inputURL: "http://example.com/a", wantErr: true},
		{name: "ftp is rejected", inputURL: "ftp://example.com/file", wantErr: true},
		{name: "word with no dot is rejected", inputURL: "hello", wantErr: true},
		{name: "host with no dot is rejected", inputURL: "https://localhost/a", wantErr: true},

		// cleanup
		{name: "already clean", inputURL: "https://example.com/a", want: "https://example.com/a"},
		{name: "trims spaces", inputURL: "  https://example.com/a  ", want: "https://example.com/a"},
		{name: "adds https when missing", inputURL: "example.com/a", want: "https://example.com/a"},
		{name: "lowercases host but not path", inputURL: "https://EXAMPLE.com/Some-Page", want: "https://example.com/Some-Page"},
		{name: "keeps www", inputURL: "https://www.example.com/a", want: "https://www.example.com/a"},
		{name: "trims trailing slash", inputURL: "https://example.com/a/", want: "https://example.com/a"},
		{name: "trims root slash", inputURL: "https://example.com/", want: "https://example.com"},
		{name: "drops fragment", inputURL: "https://example.com/a#section-2", want: "https://example.com/a"},

		// query params
		{name: "drops utm params", inputURL: "https://example.com/a?utm_source=x&utm_medium=y", want: "https://example.com/a"},
		{name: "drops tracking params", inputURL: "https://example.com/a?fbclid=1&gclid=2&ref=3&si=4", want: "https://example.com/a"},
		{name: "keeps real params", inputURL: "https://example.com/a?id=5&utm_source=x", want: "https://example.com/a?id=5"},
		{name: "sorts params", inputURL: "https://example.com/a?b=2&a=1", want: "https://example.com/a?a=1&b=2"},
		{name: "keeps t on other sites", inputURL: "https://example.com/a?t=5", want: "https://example.com/a?t=5"},

		// youtube
		{name: "youtube without www", inputURL: "https://youtube.com/watch?v=abc", want: "https://www.youtube.com/watch?v=abc"},
		{name: "youtube already clean", inputURL: "https://www.youtube.com/watch?v=abc", want: "https://www.youtube.com/watch?v=abc"},
		{name: "mobile youtube", inputURL: "https://m.youtube.com/watch?v=abc", want: "https://www.youtube.com/watch?v=abc"},
		{name: "youtube short link", inputURL: "https://youtu.be/abc", want: "https://www.youtube.com/watch?v=abc"},
		{name: "youtube short link with share params", inputURL: "https://youtu.be/abc?si=xyz&t=30", want: "https://www.youtube.com/watch?v=abc"},
		{name: "youtube drops timestamp", inputURL: "https://www.youtube.com/watch?v=abc&t=45s", want: "https://www.youtube.com/watch?v=abc"},
		{name: "youtube short link with no id", inputURL: "https://youtu.be/", want: "https://youtu.be"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			normalizedURL, err := normalizeLink(testCase.inputURL)

			if testCase.wantErr {
				if err == nil {
					t.Errorf("normalizeLink(%q) = %q, want an error", testCase.inputURL, normalizedURL)
				}
				return
			}

			if err != nil {
				t.Fatalf("normalizeLink(%q) error = %v, want nil", testCase.inputURL, err)
			}

			if normalizedURL.String() != testCase.want {
				t.Errorf("normalizeLink(%q) = %q, want %q", testCase.inputURL, normalizedURL.String(), testCase.want)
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

func TestCalculateTimeSpent(t *testing.T) {
	start := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	nextDay := start.Add(24 * time.Hour)

	testCases := []struct {
		name           string
		events         []ReadEvent
		wantFinished   bool
		wantFinishedAt time.Time
		wantSecs       int
	}{
		{
			name:         "no events",
			events:       []ReadEvent{},
			wantFinished: false,
			wantSecs:     0,
		},
		{
			name: "started but not finished",
			events: []ReadEvent{
				newTestEvent(EventStarted, start),
			},
			wantFinished: false,
			wantSecs:     0,
		},
		{
			name: "started then finished",
			events: []ReadEvent{
				newTestEvent(EventStarted, start),
				newTestEvent(EventFinished, start.Add(10*time.Minute)),
			},
			wantFinished:   true,
			wantFinishedAt: start.Add(10 * time.Minute),
			wantSecs:       600,
		},
		{
			name: "finished with no start",
			events: []ReadEvent{
				newTestEvent(EventFinished, start),
			},
			wantFinished:   true,
			wantFinishedAt: start,
			wantSecs:       0,
		},
		{
			name: "only start is after the finish",
			events: []ReadEvent{
				newTestEvent(EventFinished, start),
				newTestEvent(EventStarted, start.Add(5*time.Minute)),
			},
			wantFinished:   true,
			wantFinishedAt: start,
			wantSecs:       0,
		},
		{
			name: "start and finish at the same moment",
			events: []ReadEvent{
				newTestEvent(EventStarted, start),
				newTestEvent(EventFinished, start),
			},
			wantFinished:   true,
			wantFinishedAt: start,
			wantSecs:       0,
		},
		{
			name: "over the cap",
			events: []ReadEvent{
				newTestEvent(EventStarted, start),
				newTestEvent(EventFinished, start.Add(7*time.Hour)),
			},
			wantFinished:   true,
			wantFinishedAt: start.Add(7 * time.Hour),
			wantSecs:       0,
		},
		{
			name: "events out of order",
			events: []ReadEvent{
				newTestEvent(EventFinished, start.Add(10*time.Minute)),
				newTestEvent(EventStarted, start),
			},
			wantFinished:   true,
			wantFinishedAt: start.Add(10 * time.Minute),
			wantSecs:       600,
		},
		{
			name: "double tap on read",
			events: []ReadEvent{
				newTestEvent(EventStarted, start),
				newTestEvent(EventStarted, start.Add(2*time.Second)),
				newTestEvent(EventFinished, start.Add(10*time.Minute)),
			},
			wantFinished:   true,
			wantFinishedAt: start.Add(10 * time.Minute),
			wantSecs:       598,
		},
		{
			name: "skipped is ignored",
			events: []ReadEvent{
				newTestEvent(EventStarted, start),
				newTestEvent(EventSkipped, start.Add(1*time.Minute)),
				newTestEvent(EventFinished, start.Add(10*time.Minute)),
			},
			wantFinished:   true,
			wantFinishedAt: start.Add(10 * time.Minute),
			wantSecs:       600,
		},
		{
			name: "re-read keeps the newest read",
			events: []ReadEvent{
				newTestEvent(EventStarted, start),
				newTestEvent(EventFinished, start.Add(10*time.Minute)),
				newTestEvent(EventStarted, nextDay),
				newTestEvent(EventFinished, nextDay.Add(5*time.Minute)),
			},
			wantFinished:   true,
			wantFinishedAt: nextDay.Add(5 * time.Minute),
			wantSecs:       300,
		},
		{
			name: "re-read still in progress keeps the old read",
			events: []ReadEvent{
				newTestEvent(EventStarted, start),
				newTestEvent(EventFinished, start.Add(10*time.Minute)),
				newTestEvent(EventStarted, nextDay),
			},
			wantFinished:   true,
			wantFinishedAt: start.Add(10 * time.Minute),
			wantSecs:       600,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			finishedAt, secs := calculateTimeSpent(testCase.events)

			if !testCase.wantFinished {
				if finishedAt != nil {
					t.Errorf("finishedAt = %v, want nil", *finishedAt)
				}
			} else {
				if finishedAt == nil {
					t.Fatalf("finishedAt = nil, want %v", testCase.wantFinishedAt)
				}
				if !finishedAt.Equal(testCase.wantFinishedAt) {
					t.Errorf("finishedAt = %v, want %v", *finishedAt, testCase.wantFinishedAt)
				}
			}

			if secs != testCase.wantSecs {
				t.Errorf("secs = %d, want %d", secs, testCase.wantSecs)
			}
		})
	}
}

func TestParseExcludeIds(t *testing.T) {
	testCases := []struct {
		name         string
		excludeParam string
		want         []int
		wantErr      bool
	}{
		{name: "empty", excludeParam: "", want: []int{}, wantErr: false},
		{name: "one id", excludeParam: "12", want: []int{12}, wantErr: false},
		{name: "several ids", excludeParam: "12,15,3", want: []int{12, 15, 3}, wantErr: false},
		{name: "not a number", excludeParam: "abc", wantErr: true},
		{name: "one bad id in the list", excludeParam: "12,abc", wantErr: true},
		{name: "trailing comma", excludeParam: "12,", wantErr: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			excludeIds, err := parseExcludeIDs(testCase.excludeParam)

			if testCase.wantErr {
				if err == nil {
					t.Errorf("parseExcludeIds(%q) error = nil, want an error", testCase.excludeParam)
				}
				return
			}

			if err != nil {
				t.Fatalf("parseExcludeIds(%q) error = %v, want nil", testCase.excludeParam, err)
			}

			if len(excludeIds) == 0 && len(testCase.want) == 0 {
				return
			}

			if !slices.Equal(excludeIds, testCase.want) {
				t.Errorf("parseExcludeIds(%q) = %v, want %v", testCase.excludeParam, excludeIds, testCase.want)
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

// serves a fake article over https, so saveLink can fetch it without the real internet
func newTestArticleServer(t *testing.T) *httptest.Server {
	t.Helper()

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<html><head><title>A test article</title></head><body><article>
			<h1>A test article</h1>
			<p>This is a test article with enough words in it for readability to treat it as the main content of the page.</p>
			<p>It has a second paragraph too, so it looks more like a real article than a single line of text would.</p>
		</article></body></html>`))
	}))

	// readability uses the default transport, so point it at the test server's (it trusts the test cert)
	originalTransport := http.DefaultTransport
	http.DefaultTransport = server.Client().Transport

	t.Cleanup(func() {
		http.DefaultTransport = originalTransport
		server.Close()
	})

	return server
}

func TestSaveLinkRejectsDuplicates(t *testing.T) {
	db := newTestDB(t)
	server := newTestArticleServer(t)
	handler := saveLink(db, newTestLogger())

	articleURL := server.URL + "/article"

	firstRecorder := sendRequest(handler, http.MethodPost, "/api/links", `{"url": "`+articleURL+`"}`)
	checkStatus(t, firstRecorder, http.StatusCreated)

	testCases := []struct {
		name     string
		inputURL string
	}{
		{name: "exact same link", inputURL: articleURL},
		{name: "same link with tracking params", inputURL: articleURL + "?utm_source=newsletter&fbclid=abc"},
		{name: "same link with trailing slash and fragment", inputURL: articleURL + "/#comments"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := sendRequest(handler, http.MethodPost, "/api/links", `{"url": "`+testCase.inputURL+`"}`)

			checkStatus(t, recorder, http.StatusConflict)
		})
	}

	count := countLinks(t, db)
	if count != 1 {
		t.Errorf("saved %d links, want 1", count)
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

	article := Link{UserID: testUserID, Url: "https://go.dev/blog/a", Title: "An article", Type: "article", WordCount: 400}
	video := Link{UserID: testUserID, Url: "https://youtu.be/abc", Title: "A video", Type: "video", WordCount: 0}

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

func TestPickLinkRejectsBadInput(t *testing.T) {
	testCases := []struct {
		name string
		path string
	}{
		{name: "no minutes", path: "/api/pick"},
		{name: "empty minutes", path: "/api/pick?minutes="},
		{name: "not a number", path: "/api/pick?minutes=abc"},
		{name: "zero", path: "/api/pick?minutes=0"},
		{name: "negative", path: "/api/pick?minutes=-5"},
		{name: "exclude not a number", path: "/api/pick?minutes=10&exclude=abc"},
		{name: "exclude with one bad id", path: "/api/pick?minutes=10&exclude=1,abc"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			handler := pickLink(newTestDB(t), newTestLogger())

			recorder := sendRequest(handler, http.MethodGet, testCase.path, "")

			checkStatus(t, recorder, http.StatusBadRequest)
		})
	}
}

func TestPickLinkNothingFits(t *testing.T) {
	db := newTestDB(t)

	saveTestLink(t, db, Link{Url: "https://example.com/long", Title: "A long article", Type: "article", WordCount: 5000})

	handler := pickLink(db, newTestLogger())
	recorder := sendRequest(handler, http.MethodGet, "/api/pick?minutes=1", "")

	checkStatus(t, recorder, http.StatusNotFound)
}

func TestPickLinkPicksOldestThatFits(t *testing.T) {
	db := newTestDB(t)

	threeDaysAgo := time.Now().Add(-72 * time.Hour)
	twoDaysAgo := time.Now().Add(-48 * time.Hour)
	finishedAt := time.Now()

	saveTestLink(t, db, Link{Url: "https://example.com/long", Title: "Too long", Type: "article", WordCount: 5000, CreatedAt: threeDaysAgo})
	saveTestLink(t, db, Link{Url: "https://example.com/read", Title: "Already read", Type: "article", WordCount: 1000, FinishedAt: &finishedAt, CreatedAt: threeDaysAgo})
	saveTestLink(t, db, Link{Url: "https://youtu.be/abc", Title: "A video", Type: "video", WordCount: 0, CreatedAt: threeDaysAgo})
	saveTestLink(t, db, Link{Url: "https://x.com/someone/status/1", Title: "An x post", Type: "x post", WordCount: 42, CreatedAt: threeDaysAgo})
	saveTestLink(t, db, Link{Url: "https://example.com/old", Title: "Old and fits", Type: "article", WordCount: 1000, CreatedAt: twoDaysAgo})
	saveTestLink(t, db, Link{Url: "https://example.com/new", Title: "New and fits", Type: "article", WordCount: 1000, CreatedAt: time.Now()})

	handler := pickLink(db, newTestLogger())
	recorder := sendRequest(handler, http.MethodGet, "/api/pick?minutes=10", "")

	checkStatus(t, recorder, http.StatusOK)

	var pickedLink Link
	err := json.NewDecoder(recorder.Body).Decode(&pickedLink)
	if err != nil {
		t.Fatalf("could not decode response: %v", err)
	}

	if pickedLink.Title != "Old and fits" {
		t.Errorf("picked %q, want %q", pickedLink.Title, "Old and fits")
	}

	if pickedLink.EstimatedSecs != 300 {
		t.Errorf("EstimatedSecs = %d, want 300", pickedLink.EstimatedSecs)
	}
}

func TestUpdateLinkObj(t *testing.T) {
	db := newTestDB(t)

	start := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	finish := start.Add(10 * time.Minute)

	saveTestLink(t, db, Link{Url: "https://example.com/a", Title: "An article", Type: "article", WordCount: 1000})

	startedEvent := ReadEvent{ID: "event-1", LinkID: 1, DeviceID: testDeviceID, Type: EventStarted, OccurredAt: start}
	finishedEvent := ReadEvent{ID: "event-2", LinkID: 1, DeviceID: testDeviceID, Type: EventFinished, OccurredAt: finish}

	result := db.Create(&startedEvent)
	if result.Error != nil {
		t.Fatalf("could not save started event: %v", result.Error)
	}

	result = db.Create(&finishedEvent)
	if result.Error != nil {
		t.Fatalf("could not save finished event: %v", result.Error)
	}

	err := updateLinkObj(db, 1)
	if err != nil {
		t.Fatalf("updateLinkObj returned an error: %v", err)
	}

	link := loadLink(t, db, 1)

	if link.FinishedAt == nil {
		t.Fatalf("FinishedAt = nil, want %v", finish)
	}
	if !link.FinishedAt.Equal(finish) {
		t.Errorf("FinishedAt = %v, want %v", *link.FinishedAt, finish)
	}

	if link.TimeSpentSecs != 600 {
		t.Errorf("TimeSpentSecs = %d, want 600", link.TimeSpentSecs)
	}
}

func TestSaveEventsRejectsBadInput(t *testing.T) {
	testCases := []struct {
		name       string
		body       string
		wantStatus int
	}{
		{name: "not json", body: "oops", wantStatus: http.StatusBadRequest},
		{name: "empty body", body: "", wantStatus: http.StatusBadRequest},
		{name: "empty list", body: `[]`, wantStatus: http.StatusBadRequest},
		{name: "missing id", body: `[{"linkId": 1, "type": "started", "occurredAt": "2026-12-07T09:00:00Z"}]`, wantStatus: http.StatusBadRequest},
		{name: "missing link id", body: `[{"id": "event-1", "type": "started", "occurredAt": "2026-12-07T09:00:00Z"}]`, wantStatus: http.StatusBadRequest},
		{name: "unknown type", body: `[{"id": "event-1", "linkId": 1, "type": "paused", "occurredAt": "2026-12-07T09:00:00Z"}]`, wantStatus: http.StatusBadRequest},
		{name: "missing time", body: `[{"id": "event-1", "linkId": 1, "type": "started"}]`, wantStatus: http.StatusBadRequest},
		{name: "time far in the future", body: `[{"id": "event-1", "linkId": 1, "type": "started", "occurredAt": "2099-01-01T00:00:00Z"}]`, wantStatus: http.StatusBadRequest},
		{name: "one bad event in the list", body: `[{"id": "event-1", "linkId": 1, "type": "started", "occurredAt": "2026-12-07T09:00:00Z"}, {"id": "event-2", "linkId": 1, "type": "paused", "occurredAt": "2026-12-07T09:10:00Z"}]`, wantStatus: http.StatusBadRequest},
		{name: "link does not exist", body: `[{"id": "event-1", "linkId": 99, "type": "started", "occurredAt": "2026-12-07T09:00:00Z"}]`, wantStatus: http.StatusNotFound},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			db := newTestDB(t)
			saveTestLink(t, db, Link{Url: "https://example.com/a", Title: "An article", Type: "article", WordCount: 1000})

			handler := saveEvents(db, newTestLogger())
			recorder := sendRequest(handler, http.MethodPost, "/api/events", testCase.body)

			checkStatus(t, recorder, testCase.wantStatus)

			count := countReadEvents(t, db)
			if count != 0 {
				t.Errorf("saved %d read events, want 0", count)
			}
		})
	}
}

func TestSaveEventsUpdatesLink(t *testing.T) {
	db := newTestDB(t)
	saveTestLink(t, db, Link{Url: "https://example.com/a", Title: "An article", Type: "article", WordCount: 1000})

	handler := saveEvents(db, newTestLogger())
	body := `[
		{"id": "event-1", "linkId": 1, "type": "started", "occurredAt": "2026-12-07T09:00:00Z"},
		{"id": "event-2", "linkId": 1, "type": "finished", "occurredAt": "2026-12-07T09:10:00Z"}
	]`
	recorder := sendRequest(handler, http.MethodPost, "/api/events", body)

	checkStatus(t, recorder, http.StatusOK)

	count := countReadEvents(t, db)
	if count != 2 {
		t.Errorf("saved %d read events, want 2", count)
	}

	link := loadLink(t, db, 1)
	wantFinishedAt := time.Date(2026, 12, 7, 9, 10, 0, 0, time.UTC)

	if link.FinishedAt == nil {
		t.Fatalf("FinishedAt = nil, want %v", wantFinishedAt)
	}
	if !link.FinishedAt.Equal(wantFinishedAt) {
		t.Errorf("FinishedAt = %v, want %v", *link.FinishedAt, wantFinishedAt)
	}

	if link.TimeSpentSecs != 600 {
		t.Errorf("TimeSpentSecs = %d, want 600", link.TimeSpentSecs)
	}
}

func TestSaveEventsIgnoresDuplicates(t *testing.T) {
	db := newTestDB(t)
	saveTestLink(t, db, Link{Url: "https://example.com/a", Title: "An article", Type: "article", WordCount: 1000})

	handler := saveEvents(db, newTestLogger())
	body := `[
		{"id": "event-1", "linkId": 1, "type": "started", "occurredAt": "2026-12-07T09:00:00Z"},
		{"id": "event-2", "linkId": 1, "type": "finished", "occurredAt": "2026-12-07T09:10:00Z"}
	]`

	firstRecorder := sendRequest(handler, http.MethodPost, "/api/events", body)
	checkStatus(t, firstRecorder, http.StatusOK)

	secondRecorder := sendRequest(handler, http.MethodPost, "/api/events", body)
	checkStatus(t, secondRecorder, http.StatusOK)

	count := countReadEvents(t, db)
	if count != 2 {
		t.Errorf("saved %d read events, want 2", count)
	}

	link := loadLink(t, db, 1)
	if link.TimeSpentSecs != 600 {
		t.Errorf("TimeSpentSecs = %d, want 600", link.TimeSpentSecs)
	}
}

func TestSaveEventsOutOfOrder(t *testing.T) {
	db := newTestDB(t)
	saveTestLink(t, db, Link{Url: "https://example.com/a", Title: "An article", Type: "article", WordCount: 1000})

	handler := saveEvents(db, newTestLogger())

	finishedBody := `[{"id": "event-2", "linkId": 1, "type": "finished", "occurredAt": "2026-12-07T09:10:00Z"}]`
	firstRecorder := sendRequest(handler, http.MethodPost, "/api/events", finishedBody)
	checkStatus(t, firstRecorder, http.StatusOK)

	linkAfterFinish := loadLink(t, db, 1)
	if linkAfterFinish.FinishedAt == nil {
		t.Errorf("FinishedAt = nil after the finished event, want a time")
	}
	if linkAfterFinish.TimeSpentSecs != 0 {
		t.Errorf("TimeSpentSecs = %d before the start arrives, want 0", linkAfterFinish.TimeSpentSecs)
	}

	startedBody := `[{"id": "event-1", "linkId": 1, "type": "started", "occurredAt": "2026-12-07T09:00:00Z"}]`
	secondRecorder := sendRequest(handler, http.MethodPost, "/api/events", startedBody)
	checkStatus(t, secondRecorder, http.StatusOK)

	linkAfterStart := loadLink(t, db, 1)
	if linkAfterStart.TimeSpentSecs != 600 {
		t.Errorf("TimeSpentSecs = %d after the start arrives, want 600", linkAfterStart.TimeSpentSecs)
	}
}

func TestPickLinkSkipsExcludedLinks(t *testing.T) {
	db := newTestDB(t)

	twoDaysAgo := time.Now().Add(-48 * time.Hour)

	saveTestLink(t, db, Link{Url: "https://example.com/old", Title: "Old and fits", Type: "article", WordCount: 1000, CreatedAt: twoDaysAgo})
	saveTestLink(t, db, Link{Url: "https://example.com/new", Title: "New and fits", Type: "article", WordCount: 1000, CreatedAt: time.Now()})

	handler := pickLink(db, newTestLogger())
	recorder := sendRequest(handler, http.MethodGet, "/api/pick?minutes=10&exclude=1", "")

	checkStatus(t, recorder, http.StatusOK)

	var pickedLink Link
	err := json.NewDecoder(recorder.Body).Decode(&pickedLink)
	if err != nil {
		t.Fatalf("could not decode response: %v", err)
	}

	if pickedLink.Title != "New and fits" {
		t.Errorf("picked %q, want %q", pickedLink.Title, "New and fits")
	}
}

func TestPickLinkExcludingEverythingFits(t *testing.T) {
	db := newTestDB(t)

	saveTestLink(t, db, Link{Url: "https://example.com/a", Title: "First", Type: "article", WordCount: 1000})
	saveTestLink(t, db, Link{Url: "https://example.com/b", Title: "Second", Type: "article", WordCount: 1000})

	handler := pickLink(db, newTestLogger())
	recorder := sendRequest(handler, http.MethodGet, "/api/pick?minutes=10&exclude=1,2", "")

	checkStatus(t, recorder, http.StatusNotFound)
}

func sendLookupRequest(t *testing.T, db *gorm.DB, inputURL string) lookupResponse {
	t.Helper()

	handler := lookupLink(db, newTestLogger())
	recorder := sendRequest(handler, http.MethodGet, "/api/links/lookup?url="+url.QueryEscape(inputURL), "")

	checkStatus(t, recorder, http.StatusOK)

	contentType := recorder.Header().Get("Content-Type")
	if contentType != "application/json" {
		t.Errorf("Content-Type = %q, want %q", contentType, "application/json")
	}

	var response lookupResponse
	err := json.NewDecoder(recorder.Body).Decode(&response)
	if err != nil {
		t.Fatalf("could not decode response: %v", err)
	}

	return response
}

func TestLookupLinkRejectsBadInput(t *testing.T) {
	testCases := []struct {
		name string
		path string
	}{
		{name: "no url", path: "/api/links/lookup"},
		{name: "empty url", path: "/api/links/lookup?url="},
		{name: "no scheme or host", path: "/api/links/lookup?url=hello"},
		{name: "http instead of https", path: "/api/links/lookup?url=" + url.QueryEscape("http://example.com/a")},
		{name: "ftp link", path: "/api/links/lookup?url=" + url.QueryEscape("ftp://example.com/file")},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			handler := lookupLink(newTestDB(t), newTestLogger())

			recorder := sendRequest(handler, http.MethodGet, testCase.path, "")

			checkStatus(t, recorder, http.StatusBadRequest)
		})
	}
}

func TestLookupLinkNotSaved(t *testing.T) {
	db := newTestDB(t)
	saveTestLink(t, db, Link{Url: "https://example.com/a", Title: "An article", Type: "article", WordCount: 1000})

	response := sendLookupRequest(t, db, "https://example.com/b")

	if response.Exists {
		t.Errorf("Exists = true, want false")
	}
	if response.Link != nil {
		t.Errorf("Link = %+v, want nil", *response.Link)
	}
}

func TestLookupLinkEmptyDB(t *testing.T) {
	db := newTestDB(t)

	handler := lookupLink(db, newTestLogger())
	recorder := sendRequest(handler, http.MethodGet, "/api/links/lookup?url="+url.QueryEscape("https://example.com/a"), "")

	checkStatus(t, recorder, http.StatusOK)

	body := strings.TrimSpace(recorder.Body.String())
	want := `{"exists":false,"link":null}`
	if body != want {
		t.Errorf("body = %q, want %q", body, want)
	}
}

func TestLookupLinkFindsSavedLink(t *testing.T) {
	testCases := []struct {
		name      string
		savedLink Link
		inputURL  string
		wantSecs  int
	}{
		{
			name:      "exact same link",
			savedLink: Link{Url: "https://example.com/a", Title: "An article", Type: "article", WordCount: 1000},
			inputURL:  "https://example.com/a",
			wantSecs:  300,
		},
		{
			name:      "same link with tracking params",
			savedLink: Link{Url: "https://example.com/a", Title: "An article", Type: "article", WordCount: 1000},
			inputURL:  "https://example.com/a?utm_source=newsletter&fbclid=abc",
			wantSecs:  300,
		},
		{
			name:      "same link with trailing slash, fragment and uppercase host",
			savedLink: Link{Url: "https://example.com/a", Title: "An article", Type: "article", WordCount: 1000},
			inputURL:  "https://EXAMPLE.com/a/#comments",
			wantSecs:  300,
		},
		{
			name:      "same link with no scheme",
			savedLink: Link{Url: "https://example.com/a", Title: "An article", Type: "article", WordCount: 1000},
			inputURL:  "example.com/a",
			wantSecs:  300,
		},
		{
			name:      "youtube short link",
			savedLink: Link{Url: "https://www.youtube.com/watch?v=abc", Title: "A video", Type: "video", WordCount: 0},
			inputURL:  "https://youtu.be/abc?si=xyz&t=30",
			wantSecs:  0,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			db := newTestDB(t)
			saveTestLink(t, db, testCase.savedLink)

			response := sendLookupRequest(t, db, testCase.inputURL)

			if !response.Exists {
				t.Errorf("Exists = false, want true")
			}
			if response.Link == nil {
				t.Fatalf("Link = nil, want %q", testCase.savedLink.Title)
			}
			if response.Link.Title != testCase.savedLink.Title {
				t.Errorf("Link.Title = %q, want %q", response.Link.Title, testCase.savedLink.Title)
			}
			if response.Link.Url != testCase.savedLink.Url {
				t.Errorf("Link.Url = %q, want %q", response.Link.Url, testCase.savedLink.Url)
			}
			if response.Link.EstimatedSecs != testCase.wantSecs {
				t.Errorf("Link.EstimatedSecs = %d, want %d", response.Link.EstimatedSecs, testCase.wantSecs)
			}
		})
	}
}

func TestLookupLinkReturnsReadProgress(t *testing.T) {
	db := newTestDB(t)

	finishedAt := time.Date(2026, 12, 7, 9, 10, 0, 0, time.UTC)
	saveTestLink(t, db, Link{Url: "https://example.com/a", Title: "An article", Type: "article", WordCount: 1000, FinishedAt: &finishedAt, TimeSpentSecs: 600})

	response := sendLookupRequest(t, db, "https://example.com/a")

	if response.Link == nil {
		t.Fatalf("Link = nil, want a link")
	}
	if response.Link.FinishedAt == nil || !response.Link.FinishedAt.Equal(finishedAt) {
		t.Errorf("Link.FinishedAt = %v, want %v", response.Link.FinishedAt, finishedAt)
	}
	if response.Link.TimeSpentSecs != 600 {
		t.Errorf("Link.TimeSpentSecs = %d, want 600", response.Link.TimeSpentSecs)
	}
}

func countUsers(t *testing.T, db *gorm.DB) int64 {
	t.Helper()

	var count int64

	result := db.Model(&User{}).Count(&count)
	if result.Error != nil {
		t.Fatalf("could not count users: %v", result.Error)
	}

	return count
}

func countDevices(t *testing.T, db *gorm.DB) int64 {
	t.Helper()

	var count int64

	result := db.Model(&Device{}).Count(&count)
	if result.Error != nil {
		t.Fatalf("could not count devices: %v", result.Error)
	}

	return count
}

func decodeDeviceResponse(t *testing.T, recorder *httptest.ResponseRecorder) newDeviceResponse {
	t.Helper()

	var response newDeviceResponse

	err := json.NewDecoder(recorder.Body).Decode(&response)
	if err != nil {
		t.Fatalf("could not decode device response: %v", err)
	}

	return response
}

func TestHashToken(t *testing.T) {
	// known sha256 test vector
	got := hashToken("abc")
	want := "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	if got != want {
		t.Errorf("hashToken(%q) = %q, want %q", "abc", got, want)
	}

	firstHash := hashToken("token-a")
	secondHash := hashToken("token-a")
	if firstHash != secondHash {
		t.Errorf("hashToken gave different hashes for the same token: %q and %q", firstHash, secondHash)
	}

	otherHash := hashToken("token-b")
	if firstHash == otherHash {
		t.Errorf("hashToken gave the same hash for different tokens: %q", firstHash)
	}
}

func TestGenerateToken(t *testing.T) {
	token, hashedToken := generateToken()

	tokenBytes, err := hex.DecodeString(token)
	if err != nil {
		t.Fatalf("token %q is not hex: %v", token, err)
	}
	if len(tokenBytes) != 32 {
		t.Errorf("token is %d bytes, want 32", len(tokenBytes))
	}

	if hashedToken != hashToken(token) {
		t.Errorf("hashedToken = %q, want hashToken(token) = %q", hashedToken, hashToken(token))
	}

	otherToken, _ := generateToken()
	if token == otherToken {
		t.Errorf("generateToken gave the same token twice: %q", token)
	}
}

func TestValidateDeviceName(t *testing.T) {
	testCases := []struct {
		name     string
		input    string
		wantName string
		wantErr  bool
	}{
		{name: "plain name", input: "My laptop", wantName: "My laptop"},
		{name: "trims spaces", input: "  My laptop  ", wantName: "My laptop"},
		{name: "max length", input: strings.Repeat("a", maxDeviceNameLength), wantName: strings.Repeat("a", maxDeviceNameLength)},
		{name: "multi-byte characters count once each", input: strings.Repeat("é", maxDeviceNameLength), wantName: strings.Repeat("é", maxDeviceNameLength)},
		{name: "empty", input: "", wantErr: true},
		{name: "only spaces", input: "   ", wantErr: true},
		{name: "too long", input: strings.Repeat("a", maxDeviceNameLength+1), wantErr: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			got, err := validateDeviceName(testCase.input)

			if testCase.wantErr {
				if err == nil {
					t.Errorf("validateDeviceName(%q) = %q, want an error", testCase.input, got)
				}
				return
			}

			if err != nil {
				t.Fatalf("validateDeviceName(%q) gave error: %v", testCase.input, err)
			}
			if got != testCase.wantName {
				t.Errorf("validateDeviceName(%q) = %q, want %q", testCase.input, got, testCase.wantName)
			}
		})
	}
}

func TestCreateNewUserAndDeviceRejectsBadInput(t *testing.T) {
	testCases := []struct {
		name string
		body string
	}{
		{name: "not json", body: "oops"},
		{name: "empty body", body: ""},
		{name: "missing name", body: `{}`},
		{name: "empty name", body: `{"name": ""}`},
		{name: "only spaces", body: `{"name": "   "}`},
		{name: "name too long", body: `{"name": "` + strings.Repeat("a", maxDeviceNameLength+1) + `"}`},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			db := newTestDB(t)

			handler := createNewUserAndDevice(db, newTestLogger())
			recorder := sendRequest(handler, http.MethodPost, "/api/devices", testCase.body)

			checkStatus(t, recorder, http.StatusBadRequest)

			userCount := countUsers(t, db)
			if userCount != 0 {
				t.Errorf("saved %d users, want 0", userCount)
			}

			deviceCount := countDevices(t, db)
			if deviceCount != 0 {
				t.Errorf("saved %d devices, want 0", deviceCount)
			}
		})
	}
}

func TestCreateNewUserAndDevice(t *testing.T) {
	db := newTestDB(t)

	handler := createNewUserAndDevice(db, newTestLogger())
	before := time.Now()
	recorder := sendRequest(handler, http.MethodPost, "/api/devices", `{"name": "  My laptop  "}`)

	checkStatus(t, recorder, http.StatusCreated)

	contentType := recorder.Header().Get("Content-Type")
	if contentType != "application/json" {
		t.Errorf("Content-Type = %q, want %q", contentType, "application/json")
	}

	response := decodeDeviceResponse(t, recorder)

	tokenBytes, err := hex.DecodeString(response.Token)
	if err != nil {
		t.Fatalf("token %q is not hex: %v", response.Token, err)
	}
	if len(tokenBytes) != 32 {
		t.Errorf("token is %d bytes, want 32", len(tokenBytes))
	}

	userCount := countUsers(t, db)
	if userCount != 1 {
		t.Errorf("saved %d users, want 1", userCount)
	}

	deviceCount := countDevices(t, db)
	if deviceCount != 1 {
		t.Fatalf("saved %d devices, want 1", deviceCount)
	}

	var user User
	result := db.First(&user)
	if result.Error != nil {
		t.Fatalf("could not load user: %v", result.Error)
	}

	var device Device
	result = db.First(&device)
	if result.Error != nil {
		t.Fatalf("could not load device: %v", result.Error)
	}

	if device.UserID != user.ID {
		t.Errorf("device.UserID = %d, want %d", device.UserID, user.ID)
	}

	if device.Name != "My laptop" {
		t.Errorf("device.Name = %q, want %q", device.Name, "My laptop")
	}

	if device.TokenHash == response.Token {
		t.Errorf("device.TokenHash is the raw token, want its hash")
	}
	if device.TokenHash != hashToken(response.Token) {
		t.Errorf("device.TokenHash = %q, want hashToken(token) = %q", device.TokenHash, hashToken(response.Token))
	}

	wantExpiresAt := before.Add(tokenExpiry)
	if device.ExpiresAt.Before(wantExpiresAt.Add(-time.Minute)) || device.ExpiresAt.After(wantExpiresAt.Add(time.Minute)) {
		t.Errorf("device.ExpiresAt = %v, want about %v", device.ExpiresAt, wantExpiresAt)
	}

	if device.RevokedAt != nil {
		t.Errorf("device.RevokedAt = %v, want nil", *device.RevokedAt)
	}
}

func TestCreateNewUserAndDeviceAcceptsMaxLengthNames(t *testing.T) {
	testCases := []struct {
		name       string
		deviceName string
	}{
		{name: "ascii", deviceName: strings.Repeat("a", maxDeviceNameLength)},
		{name: "multi-byte characters count once each", deviceName: strings.Repeat("é", maxDeviceNameLength)},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			db := newTestDB(t)

			handler := createNewUserAndDevice(db, newTestLogger())
			recorder := sendRequest(handler, http.MethodPost, "/api/devices", `{"name": "`+testCase.deviceName+`"}`)

			checkStatus(t, recorder, http.StatusCreated)

			var device Device
			result := db.First(&device)
			if result.Error != nil {
				t.Fatalf("could not load device: %v", result.Error)
			}
			if device.Name != testCase.deviceName {
				t.Errorf("device.Name = %q, want %q", device.Name, testCase.deviceName)
			}
		})
	}
}

func TestCreateNewUserAndDeviceGivesUniqueTokens(t *testing.T) {
	db := newTestDB(t)

	handler := createNewUserAndDevice(db, newTestLogger())

	firstRecorder := sendRequest(handler, http.MethodPost, "/api/devices", `{"name": "Laptop"}`)
	checkStatus(t, firstRecorder, http.StatusCreated)
	firstResponse := decodeDeviceResponse(t, firstRecorder)

	secondRecorder := sendRequest(handler, http.MethodPost, "/api/devices", `{"name": "Laptop"}`)
	checkStatus(t, secondRecorder, http.StatusCreated)
	secondResponse := decodeDeviceResponse(t, secondRecorder)

	if firstResponse.Token == secondResponse.Token {
		t.Errorf("both devices got the same token %q", firstResponse.Token)
	}

	userCount := countUsers(t, db)
	if userCount != 2 {
		t.Errorf("saved %d users, want 2", userCount)
	}

	deviceCount := countDevices(t, db)
	if deviceCount != 2 {
		t.Errorf("saved %d devices, want 2", deviceCount)
	}
}

// user isolation (idor) tests
func TestHandlersRejectRequestsWithoutUser(t *testing.T) {
	db := newTestDB(t)
	logger := newTestLogger()

	testCases := []struct {
		name    string
		handler http.HandlerFunc
		method  string
		path    string
		body    string
	}{
		{name: "save link", handler: saveLink(db, logger), method: http.MethodPost, path: "/api/links", body: `{"url": "https://example.com/a"}`},
		{name: "get links", handler: getLinks(db, logger), method: http.MethodGet, path: "/api/links"},
		{name: "lookup link", handler: lookupLink(db, logger), method: http.MethodGet, path: "/api/links/lookup?url=" + url.QueryEscape("https://example.com/a")},
		{name: "pick link", handler: pickLink(db, logger), method: http.MethodGet, path: "/api/pick?minutes=10"},
		{name: "save events", handler: saveEvents(db, logger), method: http.MethodPost, path: "/api/events", body: `[{"id": "event-1", "linkId": 1, "type": "started", "occurredAt": "2026-12-07T09:00:00Z"}]`},
		{name: "generate auth code", handler: generateAuthCode(db, logger), method: http.MethodPost, path: "/api/auth-codes"},
		{name: "get devices", handler: getDevices(db, logger), method: http.MethodGet, path: "/api/devices"},
		{name: "remove device", handler: removeDevice(db, logger), method: http.MethodDelete, path: "/api/devices/1"},
		{name: "get recovery email", handler: getRecoveryEmail(db, logger), method: http.MethodGet, path: "/api/recovery-email"},
		{name: "add recovery email", handler: addRecoveryEmail(db, logger, testEmailKey), method: http.MethodPost, path: "/api/recovery-email", body: `{"email": "me@example.com"}`},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := sendRequestWithoutUser(testCase.handler, testCase.method, testCase.path, testCase.body)

			checkStatus(t, recorder, http.StatusUnauthorized)
		})
	}
}

func TestSaveLinkSetsUserID(t *testing.T) {
	db := newTestDB(t)
	server := newTestArticleServer(t)
	handler := saveLink(db, newTestLogger())

	recorder := sendRequest(handler, http.MethodPost, "/api/links", `{"url": "`+server.URL+`/article"}`)
	checkStatus(t, recorder, http.StatusCreated)

	link := loadLink(t, db, 1)
	if link.UserID != testUserID {
		t.Errorf("link.UserID = %d, want %d", link.UserID, testUserID)
	}
}

func TestSaveLinkSameURLForDifferentUsers(t *testing.T) {
	db := newTestDB(t)
	server := newTestArticleServer(t)
	handler := saveLink(db, newTestLogger())

	body := `{"url": "` + server.URL + `/article"}`

	firstRecorder := sendRequest(handler, http.MethodPost, "/api/links", body)
	checkStatus(t, firstRecorder, http.StatusCreated)

	secondRecorder := sendRequestAs(handler, otherUserID, otherDeviceID, http.MethodPost, "/api/links", body)
	checkStatus(t, secondRecorder, http.StatusCreated)

	var links []Link
	result := db.Order("user_id ASC").Find(&links)
	if result.Error != nil {
		t.Fatalf("could not load links: %v", result.Error)
	}

	if len(links) != 2 {
		t.Fatalf("saved %d links, want 2", len(links))
	}
	if links[0].UserID != testUserID || links[1].UserID != otherUserID {
		t.Errorf("link user ids = %d and %d, want %d and %d", links[0].UserID, links[1].UserID, testUserID, otherUserID)
	}
}

func TestGetLinksOnlyReturnsOwnLinks(t *testing.T) {
	db := newTestDB(t)

	saveTestLink(t, db, Link{Url: "https://example.com/mine", Title: "Mine", Type: "article", WordCount: 1000})
	saveTestLink(t, db, Link{UserID: otherUserID, Url: "https://example.com/theirs", Title: "Theirs", Type: "article", WordCount: 1000})

	handler := getLinks(db, newTestLogger())
	recorder := sendRequest(handler, http.MethodGet, "/api/links", "")

	checkStatus(t, recorder, http.StatusOK)

	var links []Link
	err := json.NewDecoder(recorder.Body).Decode(&links)
	if err != nil {
		t.Fatalf("could not decode response: %v", err)
	}

	if len(links) != 1 {
		t.Fatalf("got %d links, want 1", len(links))
	}
	if links[0].Title != "Mine" {
		t.Errorf("got %q, want %q", links[0].Title, "Mine")
	}
}

func TestPickLinkIgnoresOtherUsersLinks(t *testing.T) {
	db := newTestDB(t)

	twoDaysAgo := time.Now().Add(-48 * time.Hour)

	// theirs is older, so it would be picked if the user check was missing
	saveTestLink(t, db, Link{UserID: otherUserID, Url: "https://example.com/theirs", Title: "Theirs", Type: "article", WordCount: 1000, CreatedAt: twoDaysAgo})
	saveTestLink(t, db, Link{Url: "https://example.com/mine", Title: "Mine", Type: "article", WordCount: 1000, CreatedAt: time.Now()})

	handler := pickLink(db, newTestLogger())
	recorder := sendRequest(handler, http.MethodGet, "/api/pick?minutes=10", "")

	checkStatus(t, recorder, http.StatusOK)

	var pickedLink Link
	err := json.NewDecoder(recorder.Body).Decode(&pickedLink)
	if err != nil {
		t.Fatalf("could not decode response: %v", err)
	}

	if pickedLink.Title != "Mine" {
		t.Errorf("picked %q, want %q", pickedLink.Title, "Mine")
	}
}

func TestPickLinkOnlyOtherUsersLinksFit(t *testing.T) {
	db := newTestDB(t)

	saveTestLink(t, db, Link{UserID: otherUserID, Url: "https://example.com/theirs", Title: "Theirs", Type: "article", WordCount: 1000})

	handler := pickLink(db, newTestLogger())
	recorder := sendRequest(handler, http.MethodGet, "/api/pick?minutes=10", "")

	checkStatus(t, recorder, http.StatusNotFound)
}

func TestLookupLinkIgnoresOtherUsersLinks(t *testing.T) {
	db := newTestDB(t)

	saveTestLink(t, db, Link{UserID: otherUserID, Url: "https://example.com/a", Title: "Theirs", Type: "article", WordCount: 1000})

	response := sendLookupRequest(t, db, "https://example.com/a")

	if response.Exists {
		t.Errorf("Exists = true for another user's link, want false")
	}
	if response.Link != nil {
		t.Errorf("Link = %+v, want nil", *response.Link)
	}
}

func TestSaveEventsRejectsOtherUsersLinks(t *testing.T) {
	testCases := []struct {
		name string
		body string
	}{
		{
			name: "only their link",
			body: `[{"id": "event-1", "linkId": 2, "type": "finished", "occurredAt": "2026-12-07T09:10:00Z"}]`,
		},
		{
			name: "my link and their link in one batch",
			body: `[
				{"id": "event-1", "linkId": 1, "type": "finished", "occurredAt": "2026-12-07T09:10:00Z"},
				{"id": "event-2", "linkId": 2, "type": "finished", "occurredAt": "2026-12-07T09:10:00Z"}
			]`,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			db := newTestDB(t)
			saveTestLink(t, db, Link{Url: "https://example.com/mine", Title: "Mine", Type: "article", WordCount: 1000})
			saveTestLink(t, db, Link{UserID: otherUserID, Url: "https://example.com/theirs", Title: "Theirs", Type: "article", WordCount: 1000})

			handler := saveEvents(db, newTestLogger())
			recorder := sendRequest(handler, http.MethodPost, "/api/events", testCase.body)

			// 404 not 403, so you can't tell their link exists
			checkStatus(t, recorder, http.StatusNotFound)

			count := countReadEvents(t, db)
			if count != 0 {
				t.Errorf("saved %d read events, want 0", count)
			}

			for _, linkID := range []uint{1, 2} {
				link := loadLink(t, db, linkID)
				if link.FinishedAt != nil {
					t.Errorf("link %d FinishedAt = %v, want nil", linkID, *link.FinishedAt)
				}
			}
		})
	}
}

func TestSaveEventsSetsDeviceID(t *testing.T) {
	db := newTestDB(t)
	saveTestLink(t, db, Link{Url: "https://example.com/a", Title: "An article", Type: "article", WordCount: 1000})

	handler := saveEvents(db, newTestLogger())
	body := `[
		{"id": "event-1", "linkId": 1, "type": "started", "occurredAt": "2026-12-07T09:00:00Z"},
		{"id": "event-2", "linkId": 1, "type": "finished", "occurredAt": "2026-12-07T09:10:00Z"}
	]`
	recorder := sendRequest(handler, http.MethodPost, "/api/events", body)

	checkStatus(t, recorder, http.StatusOK)

	var events []ReadEvent
	result := db.Find(&events)
	if result.Error != nil {
		t.Fatalf("could not load read events: %v", result.Error)
	}

	for _, event := range events {
		if event.DeviceID != testDeviceID {
			t.Errorf("event %q DeviceID = %q, want %q", event.ID, event.DeviceID, testDeviceID)
		}
	}
}

func TestSaveEventsSameIDFromDifferentDevices(t *testing.T) {
	db := newTestDB(t)
	saveTestLink(t, db, Link{Url: "https://example.com/mine", Title: "Mine", Type: "article", WordCount: 1000})
	saveTestLink(t, db, Link{UserID: otherUserID, Url: "https://example.com/theirs", Title: "Theirs", Type: "article", WordCount: 1000})

	handler := saveEvents(db, newTestLogger())

	myBody := `[{"id": "event-1", "linkId": 1, "type": "finished", "occurredAt": "2026-12-07T09:10:00Z"}]`
	firstRecorder := sendRequest(handler, http.MethodPost, "/api/events", myBody)
	checkStatus(t, firstRecorder, http.StatusOK)

	// same event id, different device: must not be dropped as a duplicate
	theirBody := `[{"id": "event-1", "linkId": 2, "type": "finished", "occurredAt": "2026-12-07T09:10:00Z"}]`
	secondRecorder := sendRequestAs(handler, otherUserID, otherDeviceID, http.MethodPost, "/api/events", theirBody)
	checkStatus(t, secondRecorder, http.StatusOK)

	count := countReadEvents(t, db)
	if count != 2 {
		t.Errorf("saved %d read events, want 2", count)
	}

	theirLink := loadLink(t, db, 2)
	if theirLink.FinishedAt == nil {
		t.Errorf("their link FinishedAt = nil, want a time (their event was dropped)")
	}
}

// requireAuth tests

// stands in for the real handler and remembers what requireAuth passed it
type authCapture struct {
	called   bool
	userID   uint
	userOK   bool
	deviceID string
	deviceOK bool
}

func newCaptureHandler(capture *authCapture) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		capture.called = true
		capture.userID, capture.userOK = userIDFromCtx(r)
		capture.deviceID, capture.deviceOK = deviceIDFromCtx(r)
		w.WriteHeader(http.StatusOK)
	}
}

func sendAuthRequest(handler http.HandlerFunc, authHeader string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, "/api/links", nil)
	if authHeader != "" {
		request.Header.Set("Authorization", authHeader)
	}

	recorder := httptest.NewRecorder()
	handler(recorder, request)

	return recorder
}

// makes a user and a device that logs in with the given token
func createTestDevice(t *testing.T, db *gorm.DB, token string, expiresAt time.Time, revokedAt *time.Time) Device {
	t.Helper()

	user := User{}
	result := db.Create(&user)
	if result.Error != nil {
		t.Fatalf("could not create test user: %v", result.Error)
	}

	device := Device{
		UserID:    user.ID,
		Name:      "Test device",
		TokenHash: hashToken(token),
		ExpiresAt: expiresAt,
		RevokedAt: revokedAt,
	}
	result = db.Create(&device)
	if result.Error != nil {
		t.Fatalf("could not create test device: %v", result.Error)
	}

	return device
}

func loadDevice(t *testing.T, db *gorm.DB, deviceID string) Device {
	t.Helper()

	var device Device

	// string ids need "id = ?", gorm would read a bare string as sql
	result := db.First(&device, "id = ?", deviceID)
	if result.Error != nil {
		t.Fatalf("could not load device %q: %v", deviceID, result.Error)
	}

	return device
}

func TestRequireAuthAcceptsValidToken(t *testing.T) {
	db := newTestDB(t)

	// a second user first, so the ids checked below aren't all just 1
	createTestDevice(t, db, "someone-elses-token", time.Now().Add(24*time.Hour), nil)
	device := createTestDevice(t, db, "good-token", time.Now().Add(24*time.Hour), nil)

	capture := &authCapture{}
	handler := requireAuth(db, newTestLogger(), newCaptureHandler(capture))

	recorder := sendAuthRequest(handler, "Bearer good-token")

	checkStatus(t, recorder, http.StatusOK)

	if !capture.called {
		t.Fatalf("next handler was not called")
	}
	if !capture.userOK || capture.userID != device.UserID {
		t.Errorf("user id in context = %d (found %v), want %d", capture.userID, capture.userOK, device.UserID)
	}
	if !capture.deviceOK || capture.deviceID != device.ID {
		t.Errorf("device id in context = %q (found %v), want %q", capture.deviceID, capture.deviceOK, device.ID)
	}
}

func TestRequireAuthExtendsExpiry(t *testing.T) {
	db := newTestDB(t)

	device := createTestDevice(t, db, "good-token", time.Now().Add(24*time.Hour), nil)

	handler := requireAuth(db, newTestLogger(), newCaptureHandler(&authCapture{}))

	before := time.Now()
	recorder := sendAuthRequest(handler, "Bearer good-token")
	checkStatus(t, recorder, http.StatusOK)

	updatedDevice := loadDevice(t, db, device.ID)

	wantExpiresAt := before.Add(tokenExpiry)
	if updatedDevice.ExpiresAt.Before(wantExpiresAt.Add(-time.Minute)) || updatedDevice.ExpiresAt.After(wantExpiresAt.Add(time.Minute)) {
		t.Errorf("ExpiresAt = %v, want about %v", updatedDevice.ExpiresAt, wantExpiresAt)
	}
}

func TestRequireAuthRejectsBadTokens(t *testing.T) {
	testCases := []struct {
		name       string
		authHeader string
	}{
		{name: "no header", authHeader: ""},
		{name: "token with no bearer prefix", authHeader: "good-token"},
		{name: "different scheme", authHeader: "Basic good-token"},
		{name: "bearer with no space", authHeader: "Bearergood-token"},
		{name: "bearer with no token", authHeader: "Bearer "},
		{name: "wrong token", authHeader: "Bearer wrong-token"},
		{name: "stored hash instead of the token", authHeader: "Bearer " + hashToken("good-token")},
		{name: "revoked token", authHeader: "Bearer revoked-token"},
		{name: "expired token", authHeader: "Bearer expired-token"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			db := newTestDB(t)

			revokedAt := time.Now().Add(-time.Hour)
			createTestDevice(t, db, "good-token", time.Now().Add(24*time.Hour), nil)
			createTestDevice(t, db, "revoked-token", time.Now().Add(24*time.Hour), &revokedAt)
			createTestDevice(t, db, "expired-token", time.Now().Add(-time.Hour), nil)

			capture := &authCapture{}
			handler := requireAuth(db, newTestLogger(), newCaptureHandler(capture))

			recorder := sendAuthRequest(handler, testCase.authHeader)

			checkStatus(t, recorder, http.StatusUnauthorized)

			if capture.called {
				t.Errorf("next handler was called, want it skipped")
			}
		})
	}
}

func TestRequireAuthDoesNotExtendRejectedTokens(t *testing.T) {
	db := newTestDB(t)

	revokedAt := time.Now().Add(-time.Hour)
	revokedDevice := createTestDevice(t, db, "revoked-token", time.Now().Add(24*time.Hour), &revokedAt)
	expiredDevice := createTestDevice(t, db, "expired-token", time.Now().Add(-time.Hour), nil)

	// reload so the times have the db's precision before comparing
	revokedBefore := loadDevice(t, db, revokedDevice.ID)
	expiredBefore := loadDevice(t, db, expiredDevice.ID)

	handler := requireAuth(db, newTestLogger(), newCaptureHandler(&authCapture{}))

	checkStatus(t, sendAuthRequest(handler, "Bearer revoked-token"), http.StatusUnauthorized)
	checkStatus(t, sendAuthRequest(handler, "Bearer expired-token"), http.StatusUnauthorized)

	revokedAfter := loadDevice(t, db, revokedDevice.ID)
	if !revokedAfter.ExpiresAt.Equal(revokedBefore.ExpiresAt) {
		t.Errorf("revoked device ExpiresAt changed from %v to %v", revokedBefore.ExpiresAt, revokedAfter.ExpiresAt)
	}

	expiredAfter := loadDevice(t, db, expiredDevice.ID)
	if !expiredAfter.ExpiresAt.Equal(expiredBefore.ExpiresAt) {
		t.Errorf("expired device ExpiresAt changed from %v to %v", expiredBefore.ExpiresAt, expiredAfter.ExpiresAt)
	}
}

// auth code tests

func countAuthCodes(t *testing.T, db *gorm.DB) int64 {
	t.Helper()

	var count int64

	result := db.Model(&AuthCode{}).Count(&count)
	if result.Error != nil {
		t.Fatalf("could not count auth codes: %v", result.Error)
	}

	return count
}

func loadAuthCode(t *testing.T, db *gorm.DB, code string) AuthCode {
	t.Helper()

	var authCode AuthCode

	result := db.Where("code = ?", code).First(&authCode)
	if result.Error != nil {
		t.Fatalf("could not load auth code %q: %v", code, result.Error)
	}

	return authCode
}

func createTestAuthCode(t *testing.T, db *gorm.DB, code string, userID uint, expiresAt time.Time, usedAt *time.Time) {
	t.Helper()

	authCode := AuthCode{
		Code:      code,
		UserID:    userID,
		ExpiresAt: expiresAt,
		UsedAt:    usedAt,
	}
	result := db.Create(&authCode)
	if result.Error != nil {
		t.Fatalf("could not create test auth code %q: %v", code, result.Error)
	}
}

func decodeAuthCodeResponse(t *testing.T, recorder *httptest.ResponseRecorder) authCodeResponse {
	t.Helper()

	var response authCodeResponse

	err := json.NewDecoder(recorder.Body).Decode(&response)
	if err != nil {
		t.Fatalf("could not decode auth code response: %v", err)
	}

	return response
}

// finds the device that logs in with this token
func loadDeviceByToken(t *testing.T, db *gorm.DB, token string) Device {
	t.Helper()

	var device Device

	result := db.Where("token_hash = ?", hashToken(token)).First(&device)
	if result.Error != nil {
		t.Fatalf("could not load device by token: %v", result.Error)
	}

	return device
}

func TestGenerateAuthCode(t *testing.T) {
	db := newTestDB(t)

	handler := generateAuthCode(db, newTestLogger())
	before := time.Now()
	recorder := sendRequest(handler, http.MethodPost, "/api/auth-codes", "")

	checkStatus(t, recorder, http.StatusCreated)

	contentType := recorder.Header().Get("Content-Type")
	if contentType != "application/json" {
		t.Errorf("Content-Type = %q, want %q", contentType, "application/json")
	}

	response := decodeAuthCodeResponse(t, recorder)

	if !regexp.MustCompile(`^[0-9]{6}$`).MatchString(response.AuthCode) {
		t.Errorf("AuthCode = %q, want 6 digits", response.AuthCode)
	}

	wantExpiresAt := before.Add(authCodeExpiry)
	if response.ExpiresAt.Before(wantExpiresAt.Add(-5*time.Second)) || response.ExpiresAt.After(wantExpiresAt.Add(5*time.Second)) {
		t.Errorf("response ExpiresAt = %v, want about %v", response.ExpiresAt, wantExpiresAt)
	}

	count := countAuthCodes(t, db)
	if count != 1 {
		t.Fatalf("saved %d auth codes, want 1", count)
	}

	authCode := loadAuthCode(t, db, response.AuthCode)

	if authCode.UserID != testUserID {
		t.Errorf("authCode.UserID = %d, want %d", authCode.UserID, testUserID)
	}

	// the db keeps less precision than go, so allow a tiny difference
	diff := authCode.ExpiresAt.Sub(response.ExpiresAt)
	if diff < -time.Millisecond || diff > time.Millisecond {
		t.Errorf("saved ExpiresAt = %v, response ExpiresAt = %v, want the same time", authCode.ExpiresAt, response.ExpiresAt)
	}

	if authCode.UsedAt != nil {
		t.Errorf("authCode.UsedAt = %v, want nil", *authCode.UsedAt)
	}
}

func TestGenerateAuthCodeReplacesOldCode(t *testing.T) {
	db := newTestDB(t)

	handler := generateAuthCode(db, newTestLogger())

	firstRecorder := sendRequest(handler, http.MethodPost, "/api/auth-codes", "")
	checkStatus(t, firstRecorder, http.StatusCreated)

	secondRecorder := sendRequest(handler, http.MethodPost, "/api/auth-codes", "")
	checkStatus(t, secondRecorder, http.StatusCreated)
	secondResponse := decodeAuthCodeResponse(t, secondRecorder)

	// only the newest code is left, so the first one can't be used anymore
	count := countAuthCodes(t, db)
	if count != 1 {
		t.Fatalf("saved %d auth codes, want 1", count)
	}

	authCode := loadAuthCode(t, db, secondResponse.AuthCode)
	if authCode.UserID != testUserID {
		t.Errorf("authCode.UserID = %d, want %d", authCode.UserID, testUserID)
	}
}

func TestGenerateAuthCodeClearsExpiredCodes(t *testing.T) {
	db := newTestDB(t)

	// another user's codes. not 6 digits, so the random code can never collide with them
	createTestAuthCode(t, db, "expired", otherUserID, time.Now().Add(-time.Minute), nil)
	createTestAuthCode(t, db, "live", otherUserID, time.Now().Add(time.Minute), nil)

	handler := generateAuthCode(db, newTestLogger())
	recorder := sendRequest(handler, http.MethodPost, "/api/auth-codes", "")
	checkStatus(t, recorder, http.StatusCreated)

	var expiredCount int64
	result := db.Model(&AuthCode{}).Where("code = ?", "expired").Count(&expiredCount)
	if result.Error != nil {
		t.Fatalf("could not count expired codes: %v", result.Error)
	}
	if expiredCount != 0 {
		t.Errorf("the other user's expired code is still saved, want it deleted")
	}

	// fails the test if it was deleted
	loadAuthCode(t, db, "live")

	count := countAuthCodes(t, db)
	if count != 2 {
		t.Errorf("saved %d auth codes, want 2 (the other user's live code + the new one)", count)
	}
}

func TestCreateDeviceFromAuthCode(t *testing.T) {
	db := newTestDB(t)

	// a second user first, so the new device can't land on the right user by accident
	createTestDevice(t, db, "someone-elses-token", time.Now().Add(24*time.Hour), nil)
	existingDevice := createTestDevice(t, db, "existing-token", time.Now().Add(24*time.Hour), nil)
	createTestAuthCode(t, db, "123456", existingDevice.UserID, time.Now().Add(authCodeExpiry), nil)

	handler := createDeviceFromAuthCode(db, newTestLogger())
	before := time.Now()
	recorder := sendRequestWithoutUser(handler, http.MethodPost, "/api/devices/pair", `{"code": " 123456 ", "name": "  My phone  "}`)

	checkStatus(t, recorder, http.StatusCreated)

	contentType := recorder.Header().Get("Content-Type")
	if contentType != "application/json" {
		t.Errorf("Content-Type = %q, want %q", contentType, "application/json")
	}

	response := decodeDeviceResponse(t, recorder)

	tokenBytes, err := hex.DecodeString(response.Token)
	if err != nil {
		t.Fatalf("token %q is not hex: %v", response.Token, err)
	}
	if len(tokenBytes) != 32 {
		t.Errorf("token is %d bytes, want 32", len(tokenBytes))
	}

	// joins the existing user instead of making a new one
	userCount := countUsers(t, db)
	if userCount != 2 {
		t.Errorf("saved %d users, want 2 (no new user)", userCount)
	}

	deviceCount := countDevices(t, db)
	if deviceCount != 3 {
		t.Fatalf("saved %d devices, want 3", deviceCount)
	}

	// also checks the token was saved hashed
	device := loadDeviceByToken(t, db, response.Token)

	if device.UserID != existingDevice.UserID {
		t.Errorf("device.UserID = %d, want %d", device.UserID, existingDevice.UserID)
	}

	if device.Name != "My phone" {
		t.Errorf("device.Name = %q, want %q", device.Name, "My phone")
	}

	wantExpiresAt := before.Add(tokenExpiry)
	if device.ExpiresAt.Before(wantExpiresAt.Add(-time.Minute)) || device.ExpiresAt.After(wantExpiresAt.Add(time.Minute)) {
		t.Errorf("device.ExpiresAt = %v, want about %v", device.ExpiresAt, wantExpiresAt)
	}

	if device.RevokedAt != nil {
		t.Errorf("device.RevokedAt = %v, want nil", *device.RevokedAt)
	}

	authCode := loadAuthCode(t, db, "123456")
	if authCode.UsedAt == nil {
		t.Errorf("authCode.UsedAt = nil, want a time")
	}
}

func TestCreateDeviceFromAuthCodeTokenPassesAuth(t *testing.T) {
	db := newTestDB(t)

	existingDevice := createTestDevice(t, db, "existing-token", time.Now().Add(24*time.Hour), nil)
	createTestAuthCode(t, db, "123456", existingDevice.UserID, time.Now().Add(authCodeExpiry), nil)

	pairHandler := createDeviceFromAuthCode(db, newTestLogger())
	recorder := sendRequestWithoutUser(pairHandler, http.MethodPost, "/api/devices/pair", `{"code": "123456", "name": "My phone"}`)
	checkStatus(t, recorder, http.StatusCreated)
	response := decodeDeviceResponse(t, recorder)

	capture := &authCapture{}
	authHandler := requireAuth(db, newTestLogger(), newCaptureHandler(capture))
	checkStatus(t, sendAuthRequest(authHandler, "Bearer "+response.Token), http.StatusOK)

	if !capture.called {
		t.Fatalf("next handler was not called")
	}
	if !capture.userOK || capture.userID != existingDevice.UserID {
		t.Errorf("user id in context = %d (found %v), want %d", capture.userID, capture.userOK, existingDevice.UserID)
	}
	if !capture.deviceOK || capture.deviceID == existingDevice.ID {
		t.Errorf("device id in context = %q (found %v), want the new device, not %q", capture.deviceID, capture.deviceOK, existingDevice.ID)
	}
}

// the code from generateAuthCode works in createDeviceFromAuthCode, for the user who made it
func TestGeneratedAuthCodeCanPairDevice(t *testing.T) {
	db := newTestDB(t)
	logger := newTestLogger()

	createTestDevice(t, db, "someone-elses-token", time.Now().Add(24*time.Hour), nil)
	existingDevice := createTestDevice(t, db, "existing-token", time.Now().Add(24*time.Hour), nil)

	codeRecorder := sendRequestAs(generateAuthCode(db, logger), existingDevice.UserID, existingDevice.ID, http.MethodPost, "/api/auth-codes", "")
	checkStatus(t, codeRecorder, http.StatusCreated)
	codeResponse := decodeAuthCodeResponse(t, codeRecorder)

	body := `{"code": "` + codeResponse.AuthCode + `", "name": "My phone"}`
	pairRecorder := sendRequestWithoutUser(createDeviceFromAuthCode(db, logger), http.MethodPost, "/api/devices/pair", body)
	checkStatus(t, pairRecorder, http.StatusCreated)
	pairResponse := decodeDeviceResponse(t, pairRecorder)

	device := loadDeviceByToken(t, db, pairResponse.Token)
	if device.UserID != existingDevice.UserID {
		t.Errorf("device.UserID = %d, want %d", device.UserID, existingDevice.UserID)
	}
}

func TestCreateDeviceFromAuthCodeRejectsBadCodes(t *testing.T) {
	testCases := []struct {
		name string
		body string
	}{
		{name: "wrong code", body: `{"code": "999999", "name": "My phone"}`},
		{name: "expired code", body: `{"code": "222222", "name": "My phone"}`},
		{name: "already used code", body: `{"code": "333333", "name": "My phone"}`},
		{name: "empty code", body: `{"code": "", "name": "My phone"}`},
		{name: "missing code", body: `{"name": "My phone"}`},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			db := newTestDB(t)

			existingDevice := createTestDevice(t, db, "existing-token", time.Now().Add(24*time.Hour), nil)
			usedAt := time.Now().Add(-30 * time.Second)
			createTestAuthCode(t, db, "123456", existingDevice.UserID, time.Now().Add(authCodeExpiry), nil)
			createTestAuthCode(t, db, "222222", existingDevice.UserID, time.Now().Add(-time.Second), nil)
			createTestAuthCode(t, db, "333333", existingDevice.UserID, time.Now().Add(authCodeExpiry), &usedAt)

			handler := createDeviceFromAuthCode(db, newTestLogger())
			recorder := sendRequestWithoutUser(handler, http.MethodPost, "/api/devices/pair", testCase.body)

			checkStatus(t, recorder, http.StatusUnauthorized)

			deviceCount := countDevices(t, db)
			if deviceCount != 1 {
				t.Errorf("saved %d devices, want 1 (only the existing one)", deviceCount)
			}

			// a bad guess doesn't use up the real code
			liveCode := loadAuthCode(t, db, "123456")
			if liveCode.UsedAt != nil {
				t.Errorf("live code UsedAt = %v, want nil", *liveCode.UsedAt)
			}
		})
	}
}

func TestCreateDeviceFromAuthCodeRejectsBadInput(t *testing.T) {
	testCases := []struct {
		name string
		body string
	}{
		{name: "not json", body: "oops"},
		{name: "empty body", body: ""},
		{name: "missing name", body: `{"code": "123456"}`},
		{name: "empty name", body: `{"code": "123456", "name": ""}`},
		{name: "only spaces", body: `{"code": "123456", "name": "   "}`},
		{name: "name too long", body: `{"code": "123456", "name": "` + strings.Repeat("a", maxDeviceNameLength+1) + `"}`},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			db := newTestDB(t)

			existingDevice := createTestDevice(t, db, "existing-token", time.Now().Add(24*time.Hour), nil)
			createTestAuthCode(t, db, "123456", existingDevice.UserID, time.Now().Add(authCodeExpiry), nil)

			handler := createDeviceFromAuthCode(db, newTestLogger())
			recorder := sendRequestWithoutUser(handler, http.MethodPost, "/api/devices/pair", testCase.body)

			checkStatus(t, recorder, http.StatusBadRequest)

			deviceCount := countDevices(t, db)
			if deviceCount != 1 {
				t.Errorf("saved %d devices, want 1 (only the existing one)", deviceCount)
			}

			// bad input doesn't use up the code, so they can fix it and try again
			authCode := loadAuthCode(t, db, "123456")
			if authCode.UsedAt != nil {
				t.Errorf("authCode.UsedAt = %v, want nil", *authCode.UsedAt)
			}
		})
	}
}

func TestCreateDeviceFromAuthCodeOnlyWorksOnce(t *testing.T) {
	db := newTestDB(t)

	existingDevice := createTestDevice(t, db, "existing-token", time.Now().Add(24*time.Hour), nil)
	createTestAuthCode(t, db, "123456", existingDevice.UserID, time.Now().Add(authCodeExpiry), nil)

	handler := createDeviceFromAuthCode(db, newTestLogger())
	body := `{"code": "123456", "name": "My phone"}`

	checkStatus(t, sendRequestWithoutUser(handler, http.MethodPost, "/api/devices/pair", body), http.StatusCreated)
	checkStatus(t, sendRequestWithoutUser(handler, http.MethodPost, "/api/devices/pair", body), http.StatusUnauthorized)

	deviceCount := countDevices(t, db)
	if deviceCount != 2 {
		t.Errorf("saved %d devices, want 2 (the existing one + 1 new)", deviceCount)
	}
}

// the row lock means only 1 of several devices sending the same code at the same time gets in
func TestCreateDeviceFromAuthCodeSameCodeAtOnce(t *testing.T) {
	db := newTestDB(t)

	existingDevice := createTestDevice(t, db, "existing-token", time.Now().Add(24*time.Hour), nil)
	createTestAuthCode(t, db, "123456", existingDevice.UserID, time.Now().Add(authCodeExpiry), nil)

	handler := createDeviceFromAuthCode(db, newTestLogger())

	const numRequests = 10
	statuses := make([]int, numRequests)

	// every goroutine waits on start, so they all send at the same time
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < numRequests; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			recorder := sendRequestWithoutUser(handler, http.MethodPost, "/api/devices/pair", `{"code": "123456", "name": "My phone"}`)
			statuses[i] = recorder.Code
		}()
	}
	close(start)
	wg.Wait()

	created := 0
	for _, status := range statuses {
		if status == http.StatusCreated {
			created++
		} else if status != http.StatusUnauthorized {
			t.Errorf("status = %d, want %d or %d", status, http.StatusCreated, http.StatusUnauthorized)
		}
	}
	if created != 1 {
		t.Errorf("%d requests got a device, want 1", created)
	}

	deviceCount := countDevices(t, db)
	if deviceCount != 2 {
		t.Errorf("saved %d devices, want 2 (the existing one + 1 new)", deviceCount)
	}
}

// rateLimit tests

func sendRequestFromIP(handler http.HandlerFunc, ip string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, "/api/devices/pair", nil)
	request.RemoteAddr = ip + ":1234"

	recorder := httptest.NewRecorder()
	handler(recorder, request)

	return recorder
}

func TestRateLimitBlocksAfterBurst(t *testing.T) {
	// refills once an hour, so nothing refills during the test
	limiter := rate.NewLimiter(rate.Every(time.Hour), 3)

	calls := 0
	handler := rateLimit(limiter, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusCreated)
	})

	wantStatuses := []int{http.StatusCreated, http.StatusCreated, http.StatusCreated, http.StatusTooManyRequests, http.StatusTooManyRequests}
	for i, wantStatus := range wantStatuses {
		recorder := sendRequestFromIP(handler, "203.0.113.1")
		if recorder.Code != wantStatus {
			t.Errorf("request %d: status = %d, want %d", i+1, recorder.Code, wantStatus)
		}
	}

	if calls != 3 {
		t.Errorf("next handler called %d times, want 3", calls)
	}
}

// one limiter for everyone, so switching ips doesn't get more tries
func TestRateLimitSharedAcrossIPs(t *testing.T) {
	limiter := rate.NewLimiter(rate.Every(time.Hour), 2)

	handler := rateLimit(limiter, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
	})

	checkStatus(t, sendRequestFromIP(handler, "203.0.113.1"), http.StatusCreated)
	checkStatus(t, sendRequestFromIP(handler, "203.0.113.2"), http.StatusCreated)
	checkStatus(t, sendRequestFromIP(handler, "203.0.113.3"), http.StatusTooManyRequests)
}

// device list + remove tests

// adds another device to an existing user. the token is the name + "-token", so names must be unique in a test
func addTestDevice(t *testing.T, db *gorm.DB, userID uint, name string, expiresAt time.Time, revokedAt *time.Time) Device {
	t.Helper()

	device := Device{
		UserID:    userID,
		Name:      name,
		TokenHash: hashToken(name + "-token"),
		ExpiresAt: expiresAt,
		RevokedAt: revokedAt,
	}
	result := db.Create(&device)
	if result.Error != nil {
		t.Fatalf("could not add test device: %v", result.Error)
	}

	return device
}

// handler tests skip the mux, so the {id} path value is set by hand
func sendRemoveDeviceRequest(handler http.HandlerFunc, device Device, idParam string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodDelete, "/api/devices/"+idParam, nil)

	ctx := context.WithValue(request.Context(), userIDKey, device.UserID)
	ctx = context.WithValue(ctx, deviceIDKey, device.ID)
	request = request.WithContext(ctx)
	request.SetPathValue("id", idParam)

	recorder := httptest.NewRecorder()
	handler(recorder, request)

	return recorder
}

func countActiveDevices(t *testing.T, db *gorm.DB, userID uint) int {
	t.Helper()

	devices, err := findActiveDevices(db, userID, time.Now())
	if err != nil {
		t.Fatalf("could not count active devices: %v", err)
	}

	return len(devices)
}

func TestGetDevices(t *testing.T) {
	db := newTestDB(t)

	later := time.Now().Add(24 * time.Hour)
	earlier := time.Now().Add(-time.Hour)

	laptop := createTestDevice(t, db, "laptop-token", later, nil)
	phone := addTestDevice(t, db, laptop.UserID, "phone", later, nil)
	addTestDevice(t, db, laptop.UserID, "removed", later, &earlier)
	addTestDevice(t, db, laptop.UserID, "expired", earlier, nil)
	createTestDevice(t, db, "someone-elses-token", later, nil)

	recorder := sendRequestAs(getDevices(db, newTestLogger()), laptop.UserID, laptop.ID, http.MethodGet, "/api/devices", "")
	checkStatus(t, recorder, http.StatusOK)

	var resp devicesResponse
	err := json.NewDecoder(recorder.Body).Decode(&resp)
	if err != nil {
		t.Fatalf("could not decode response: %v", err)
	}

	if resp.CurrentDeviceID != laptop.ID {
		t.Errorf("currentDeviceId = %q, want %q", resp.CurrentDeviceID, laptop.ID)
	}

	if len(resp.Devices) != 2 {
		t.Fatalf("got %d devices, want 2 (laptop + phone)", len(resp.Devices))
	}
	if resp.Devices[0].ID != laptop.ID || resp.Devices[0].Name != "Test device" {
		t.Errorf("devices[0] = %+v, want the laptop", resp.Devices[0])
	}
	if resp.Devices[1].ID != phone.ID || resp.Devices[1].Name != "phone" {
		t.Errorf("devices[1] = %+v, want the phone", resp.Devices[1])
	}
}

// the token hash, expiry and revokedAt stay on the server
func TestGetDevicesOnlySendsSafeFields(t *testing.T) {
	db := newTestDB(t)

	laptop := createTestDevice(t, db, "laptop-token", time.Now().Add(24*time.Hour), nil)

	recorder := sendRequestAs(getDevices(db, newTestLogger()), laptop.UserID, laptop.ID, http.MethodGet, "/api/devices", "")
	checkStatus(t, recorder, http.StatusOK)

	var resp struct {
		Devices []map[string]any `json:"devices"`
	}
	err := json.NewDecoder(recorder.Body).Decode(&resp)
	if err != nil {
		t.Fatalf("could not decode response: %v", err)
	}
	if len(resp.Devices) != 1 {
		t.Fatalf("got %d devices, want 1", len(resp.Devices))
	}

	var keys []string
	for key := range resp.Devices[0] {
		keys = append(keys, key)
	}
	slices.Sort(keys)

	wantKeys := []string{"createdAt", "id", "name"}
	if !slices.Equal(keys, wantKeys) {
		t.Errorf("device keys = %v, want %v", keys, wantKeys)
	}
}

func TestRemoveDevice(t *testing.T) {
	db := newTestDB(t)
	logger := newTestLogger()

	later := time.Now().Add(24 * time.Hour)
	laptop := createTestDevice(t, db, "laptop-token", later, nil)
	phone := addTestDevice(t, db, laptop.UserID, "phone", later, nil)

	recorder := sendRemoveDeviceRequest(removeDevice(db, logger), laptop, phone.ID)
	checkStatus(t, recorder, http.StatusNoContent)

	if loadDevice(t, db, phone.ID).RevokedAt == nil {
		t.Errorf("phone was not revoked")
	}
	if loadDevice(t, db, laptop.ID).RevokedAt != nil {
		t.Errorf("laptop was revoked, want only the phone")
	}

	// the removed device is signed out on its next request
	capture := &authCapture{}
	authRecorder := sendAuthRequest(requireAuth(db, logger, newCaptureHandler(capture)), "Bearer phone-token")
	checkStatus(t, authRecorder, http.StatusUnauthorized)
}

func TestRemoveDeviceSignsOutCurrentDevice(t *testing.T) {
	db := newTestDB(t)

	later := time.Now().Add(24 * time.Hour)
	laptop := createTestDevice(t, db, "laptop-token", later, nil)
	addTestDevice(t, db, laptop.UserID, "phone", later, nil)

	recorder := sendRemoveDeviceRequest(removeDevice(db, newTestLogger()), laptop, laptop.ID)
	checkStatus(t, recorder, http.StatusNoContent)

	if loadDevice(t, db, laptop.ID).RevokedAt == nil {
		t.Errorf("laptop was not revoked")
	}
}

func TestRemoveDeviceRefusesLastDevice(t *testing.T) {
	db := newTestDB(t)

	laptop := createTestDevice(t, db, "laptop-token", time.Now().Add(24*time.Hour), nil)

	recorder := sendRemoveDeviceRequest(removeDevice(db, newTestLogger()), laptop, laptop.ID)
	checkStatus(t, recorder, http.StatusConflict)

	if loadDevice(t, db, laptop.ID).RevokedAt != nil {
		t.Errorf("last device was revoked")
	}
}

// removed and expired devices can't log in, so they don't count as a 2nd device
func TestRemoveDeviceIgnoresDeadDevicesWhenCounting(t *testing.T) {
	db := newTestDB(t)

	later := time.Now().Add(24 * time.Hour)
	earlier := time.Now().Add(-time.Hour)

	laptop := createTestDevice(t, db, "laptop-token", later, nil)
	addTestDevice(t, db, laptop.UserID, "removed", later, &earlier)
	addTestDevice(t, db, laptop.UserID, "expired", earlier, nil)

	recorder := sendRemoveDeviceRequest(removeDevice(db, newTestLogger()), laptop, laptop.ID)
	checkStatus(t, recorder, http.StatusConflict)

	if loadDevice(t, db, laptop.ID).RevokedAt != nil {
		t.Errorf("last working device was revoked")
	}
}

func TestRemoveDeviceNotFound(t *testing.T) {
	db := newTestDB(t)

	later := time.Now().Add(24 * time.Hour)
	earlier := time.Now().Add(-time.Hour)

	laptop := createTestDevice(t, db, "laptop-token", later, nil)
	addTestDevice(t, db, laptop.UserID, "phone", later, nil)
	removed := addTestDevice(t, db, laptop.UserID, "removed", later, &earlier)
	expired := addTestDevice(t, db, laptop.UserID, "expired", earlier, nil)
	someoneElses := createTestDevice(t, db, "someone-elses-token", later, nil)
	addTestDevice(t, db, someoneElses.UserID, "someone elses phone", later, nil)

	testCases := []struct {
		name    string
		idParam string
	}{
		{name: "another user's device", idParam: someoneElses.ID},
		{name: "already removed", idParam: removed.ID},
		{name: "expired", idParam: expired.ID},
		{name: "doesn't exist", idParam: uuid.NewString()},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := sendRemoveDeviceRequest(removeDevice(db, newTestLogger()), laptop, testCase.idParam)
			checkStatus(t, recorder, http.StatusNotFound)
		})
	}

	if loadDevice(t, db, someoneElses.ID).RevokedAt != nil {
		t.Errorf("another user's device was revoked")
	}
	if countActiveDevices(t, db, laptop.UserID) != 2 {
		t.Errorf("active devices changed, want laptop + phone still active")
	}
}

func TestRemoveDeviceRejectsBadID(t *testing.T) {
	db := newTestDB(t)

	laptop := createTestDevice(t, db, "laptop-token", time.Now().Add(24*time.Hour), nil)

	badIDs := []string{"", "abc", "1", "999", "-1", "not-a-uuid", "00000000-0000-0000-0000-00000000000"}
	for _, badID := range badIDs {
		t.Run(badID, func(t *testing.T) {
			recorder := sendRemoveDeviceRequest(removeDevice(db, newTestLogger()), laptop, badID)
			checkStatus(t, recorder, http.StatusBadRequest)
		})
	}
}

// the row lock means 2 devices removing each other at the same time can't leave the user with 0 devices
func TestRemoveDevicesEachOtherAtOnce(t *testing.T) {
	handler := removeDevice(newTestDB(t), newTestLogger())

	// the race doesn't happen every time, so try a few rounds
	const rounds = 20
	for round := 0; round < rounds; round++ {
		db := newTestDB(t)

		later := time.Now().Add(24 * time.Hour)
		laptop := createTestDevice(t, db, "laptop-token", later, nil)
		phone := addTestDevice(t, db, laptop.UserID, "phone", later, nil)

		statuses := make([]int, 2)

		// both goroutines wait on start, so they send at the same time
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			statuses[0] = sendRemoveDeviceRequest(handler, laptop, phone.ID).Code
		}()
		go func() {
			defer wg.Done()
			<-start
			statuses[1] = sendRemoveDeviceRequest(handler, phone, laptop.ID).Code
		}()
		close(start)
		wg.Wait()

		slices.Sort(statuses)
		wantStatuses := []int{http.StatusNoContent, http.StatusConflict}
		if !slices.Equal(statuses, wantStatuses) {
			t.Errorf("round %d: statuses = %v, want %v", round, statuses, wantStatuses)
		}

		activeCount := countActiveDevices(t, db, laptop.UserID)
		if activeCount != 1 {
			t.Fatalf("round %d: %d active devices left, want 1", round, activeCount)
		}
	}
}
