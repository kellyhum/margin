package main

import (
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/joho/godotenv"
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

	err = db.AutoMigrate(&Link{}, &ReadEvent{}, &User{}, &Device{})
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

	result := testDB.Exec("TRUNCATE links, read_events, users, devices RESTART IDENTITY")
	if result.Error != nil {
		t.Fatalf("could not empty test db: %v", result.Error)
	}

	return testDB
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

func saveTestLink(t *testing.T, db *gorm.DB, link Link) {
	t.Helper()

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

	startedEvent := ReadEvent{ID: "event-1", LinkID: 1, Type: EventStarted, OccurredAt: start}
	finishedEvent := ReadEvent{ID: "event-2", LinkID: 1, Type: EventFinished, OccurredAt: finish}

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
