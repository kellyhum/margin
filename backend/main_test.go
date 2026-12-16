package main

import (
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
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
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

	err = db.AutoMigrate(&Link{}, &ReadEvent{})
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

	result := testDB.Exec("TRUNCATE links, read_events RESTART IDENTITY")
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

func newTestEvent(eventType EventType, deviceCreatedAt time.Time) ReadEvent {
	return ReadEvent{
		Type:            eventType,
		DeviceCreatedAt: deviceCreatedAt,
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

	startedEvent := ReadEvent{ID: "event-1", LinkID: 1, Type: EventStarted, DeviceCreatedAt: start}
	finishedEvent := ReadEvent{ID: "event-2", LinkID: 1, Type: EventFinished, DeviceCreatedAt: finish}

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
		{name: "missing id", body: `[{"linkId": 1, "type": "started", "deviceCreatedAt": "2026-12-07T09:00:00Z"}]`, wantStatus: http.StatusBadRequest},
		{name: "missing link id", body: `[{"id": "event-1", "type": "started", "deviceCreatedAt": "2026-12-07T09:00:00Z"}]`, wantStatus: http.StatusBadRequest},
		{name: "unknown type", body: `[{"id": "event-1", "linkId": 1, "type": "paused", "deviceCreatedAt": "2026-12-07T09:00:00Z"}]`, wantStatus: http.StatusBadRequest},
		{name: "missing time", body: `[{"id": "event-1", "linkId": 1, "type": "started"}]`, wantStatus: http.StatusBadRequest},
		{name: "time far in the future", body: `[{"id": "event-1", "linkId": 1, "type": "started", "deviceCreatedAt": "2099-01-01T00:00:00Z"}]`, wantStatus: http.StatusBadRequest},
		{name: "one bad event in the list", body: `[{"id": "event-1", "linkId": 1, "type": "started", "deviceCreatedAt": "2026-12-07T09:00:00Z"}, {"id": "event-2", "linkId": 1, "type": "paused", "deviceCreatedAt": "2026-12-07T09:10:00Z"}]`, wantStatus: http.StatusBadRequest},
		{name: "link does not exist", body: `[{"id": "event-1", "linkId": 99, "type": "started", "deviceCreatedAt": "2026-12-07T09:00:00Z"}]`, wantStatus: http.StatusNotFound},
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
		{"id": "event-1", "linkId": 1, "type": "started", "deviceCreatedAt": "2026-12-07T09:00:00Z"},
		{"id": "event-2", "linkId": 1, "type": "finished", "deviceCreatedAt": "2026-12-07T09:10:00Z"}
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
		{"id": "event-1", "linkId": 1, "type": "started", "deviceCreatedAt": "2026-12-07T09:00:00Z"},
		{"id": "event-2", "linkId": 1, "type": "finished", "deviceCreatedAt": "2026-12-07T09:10:00Z"}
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

	finishedBody := `[{"id": "event-2", "linkId": 1, "type": "finished", "deviceCreatedAt": "2026-12-07T09:10:00Z"}]`
	firstRecorder := sendRequest(handler, http.MethodPost, "/api/events", finishedBody)
	checkStatus(t, firstRecorder, http.StatusOK)

	linkAfterFinish := loadLink(t, db, 1)
	if linkAfterFinish.FinishedAt == nil {
		t.Errorf("FinishedAt = nil after the finished event, want a time")
	}
	if linkAfterFinish.TimeSpentSecs != 0 {
		t.Errorf("TimeSpentSecs = %d before the start arrives, want 0", linkAfterFinish.TimeSpentSecs)
	}

	startedBody := `[{"id": "event-1", "linkId": 1, "type": "started", "deviceCreatedAt": "2026-12-07T09:00:00Z"}]`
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
