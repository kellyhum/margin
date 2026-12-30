package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/google/uuid"
	"github.com/joho/godotenv"
	"golang.org/x/time/rate"

	"bytes"
	"errors"

	readability "codeberg.org/readeck/go-readability/v2"
)

const UserWPM = 200
const maxUploadSize = 1 << 20             // 1mb
const maxPageLoadTime = 5 * time.Second   // 5s
const maxReadingTime = 2 * time.Hour      // prevents long times from forgetting to click done
const maxClockOffset = 5 * time.Minute    // diff devices can have slightly (marginally) diff times
const tokenExpiry = 30 * (24 * time.Hour) // 30 days
const authCodeExpiry = time.Minute
const pairRateLimit = time.Second           // 1 pair attempt per sec, across everyone
const pairBurst = 5                         // lets a few through at once (ex. retyping a typo)
const newDeviceRateLimit = 10 * time.Second // 1 new user + device per 10 sec, across everyone
const newDeviceBurst = 5                    // a few at once is fine (ex. setting up a laptop + the extension)
const maxDeviceNameLength = 30

type youtubeOEmbed struct {
	Title string `json:"title"`
}

type inputSaveLinkRequest struct {
	URL string `json:"url"`
}

type newDeviceRequest struct {
	Name string `json:"name"`
}

type newDeviceResponse struct {
	Token string `json:"token"`
}

type pairDeviceRequest struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

type Link struct {
	ID            uint       `gorm:"primaryKey" json:"id"`
	UserID        uint       `gorm:"uniqueIndex:idx_user_url" json:"-"`
	Url           string     `gorm:"uniqueIndex:idx_user_url" json:"url"`
	Title         string     `json:"title"`
	Type          string     `json:"type"`
	Category      *string    `json:"category"` // e.g. "learn", "fun", "tech", etc
	WordCount     int        `json:"wordCount"`
	TimeSpentSecs int        `json:"timeSpentSecs"`
	EstimatedSecs int        `gorm:"-" json:"estimatedSecs"`
	FinishedAt    *time.Time `json:"finishedAt"` // time or nil
	CreatedAt     time.Time  `json:"createdAt"`
}

type EventType string

const (
	EventStarted  EventType = "started"
	EventFinished EventType = "finished"
	EventSkipped  EventType = "skipped"
)

type ReadEvent struct {
	ID         string `gorm:"primaryKey"` // unique per event on the device
	LinkID     uint
	DeviceID   string `gorm:"type:uuid;primaryKey"`
	Type       EventType
	OccurredAt time.Time
	CreatedAt  time.Time
}

type User struct {
	ID                       uint       `gorm:"primaryKey" json:"id"`
	RecoveryEmailHMAC        *string    `json:"-"` // not unique: 2 users can type the same address, only its owner can confirm it
	RecoveryEmailSetAt       *time.Time `json:"-"`
	RecoveryEmailDeviceID    *string    `gorm:"type:uuid" json:"-"` // the device that set it
	RecoveryEmailConfirmedAt *time.Time `json:"-"`                  // nil = not confirmed, so it can't be used to recover
	CreatedAt                time.Time  `json:"createdAt"`
}

type Device struct {
	ID        string     `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"` // random (made by postgres), so ids don't give away how many devices exist
	UserID    uint       `gorm:"index" json:"-"`
	Name      string     `json:"name"`
	TokenHash string     `gorm:"uniqueIndex" json:"-"`
	CreatedAt time.Time  `json:"createdAt"`
	ExpiresAt time.Time  `json:"expiresAt"`
	RevokedAt *time.Time `json:"revokedAt"`
}

type AuthCode struct {
	Code      string     `gorm:"uniqueIndex"`
	UserID    uint       `gorm:"index" json:"-"`
	CreatedAt time.Time  `json:"createdAt"`
	ExpiresAt time.Time  `json:"expiresAt"`
	UsedAt    *time.Time `json:"usedAt"`
}

type authCodeResponse struct {
	AuthCode  string    `json:"authCode"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// one device on the settings page (no token hash, expiry or revokedAt)
type deviceResponse struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
}

type devicesResponse struct {
	CurrentDeviceID string           `json:"currentDeviceId"` // the device making the request, so the frontend can highlight it
	Devices         []deviceResponse `json:"devices"`
}

type eventRequest struct {
	ID         string    `json:"id"`
	LinkID     uint      `json:"linkId"`
	Type       EventType `json:"type"`
	OccurredAt time.Time `json:"occurredAt"`
}

type lookupResponse struct {
	Exists bool  `json:"exists"`
	Link   *Link `json:"link"`
}

func healthz(logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)

		fmt.Fprintln(w, "healthz ok")
		logger.Info("healthz ok")
	}
}

func readyz(db *gorm.DB, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sqlDB, err := db.DB()
		if err != nil {
			logger.Error("failed to get db connection",
				"error", err)
			http.Error(w, "failed to get db connection", http.StatusServiceUnavailable)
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
	case "youtube.com":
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

func getYoutubeTitle(parsedURL *url.URL) (string, error) {
	query := url.Values{}
	query.Set("format", "json")
	query.Set("url", parsedURL.String())
	ytOEmbedLink := "https://www.youtube.com/oembed?" + query.Encode()

	client := http.Client{
		Timeout: maxPageLoadTime,
	}
	resp, err := client.Get(ytOEmbedLink)
	if err != nil {
		return "", fmt.Errorf("could not get youtube oembed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("youtube video status code error: %d", resp.StatusCode)
	}

	var ytEmbed youtubeOEmbed
	err = json.NewDecoder(resp.Body).Decode(&ytEmbed)
	if err != nil {
		return "", fmt.Errorf("could not decode youtube oembed: %w", err)
	}

	return ytEmbed.Title, nil
}

var trackingParams = map[string]bool{
	"fbclid": true,
	"gclid":  true,
	"ref":    true,
	"si":     true, // youtube share tracking
}

func normalizeYoutubeLink(parsedURL *url.URL) {
	// output format: www.youtube.com/watch?v=ID

	switch parsedURL.Host {
	case "youtube.com", "www.youtube.com", "m.youtube.com", "youtu.be":
	default:
		return
	}

	query := parsedURL.Query()

	if parsedURL.Host == "youtu.be" {
		id := strings.TrimPrefix(parsedURL.Path, "/")
		if id == "" {
			return
		}

		query.Set("v", id)
		parsedURL.Path = "/watch"
	}

	query.Del("t")

	parsedURL.RawQuery = query.Encode()
	parsedURL.Host = "www.youtube.com"
}

func normalizeLink(urlStr string) (*url.URL, error) {
	s := strings.TrimSpace(urlStr)
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}

	parsedURL, err := url.Parse(s)
	if err != nil {
		return nil, fmt.Errorf("invalid url: %w", err)
	}
	if parsedURL.Host == "" {
		return nil, errors.New("no host for url")
	}
	if !strings.Contains(parsedURL.Hostname(), ".") {
		return nil, errors.New("host has no dot") // blocks https://hello
	}
	if parsedURL.Scheme != "https" {
		return nil, errors.New("url must use https")
	}

	parsedURL.Path = strings.TrimSuffix(parsedURL.Path, "/")
	parsedURL.Host = strings.ToLower(parsedURL.Host)

	normalizeYoutubeLink(parsedURL)

	parsedURL.Fragment = ""
	parsedURL.RawFragment = ""

	query := parsedURL.Query()
	for key := range query {
		if strings.HasPrefix(key, "utm_") || trackingParams[key] {
			query.Del(key)
		}
	}
	parsedURL.RawQuery = query.Encode() // autosort by key

	return parsedURL, nil
}

func saveLink(db *gorm.DB, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := userIDFromCtx(r)
		if !ok {
			logger.Error("missing user id in context")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		var req inputSaveLinkRequest

		r.Body = http.MaxBytesReader(w, r.Body, maxUploadSize)

		err := json.NewDecoder(r.Body).Decode(&req)
		if err != nil {
			logger.Error("could not parse url body",
				"error", err)
			http.Error(w, "could not parse url body", http.StatusBadRequest)
			return
		}

		parsedURL, err := normalizeLink(req.URL)
		if err != nil {
			logger.Error("error normalizing link",
				"error", err)
			http.Error(w, "error normalizing link", http.StatusBadRequest)
			return
		}

		var link Link
		linkType := getLinkType(parsedURL)

		link = Link{
			UserID: userID,
			Url:    parsedURL.String(),
			Type:   linkType,
		}

		if linkType == "video" {
			title, err := getYoutubeTitle(parsedURL)
			if err != nil {
				logger.Error("could not get youtube title",
					"err", err)
				http.Error(w, "could not get youtube title", http.StatusBadGateway)
				return
			}

			link.Title = title

		} else {
			var articleText_buf bytes.Buffer
			article, err := readability.FromURL(parsedURL.String(), maxPageLoadTime)
			if err != nil {
				logger.Error("could not parse url",
					"url", parsedURL.String(),
					"error", err)
				http.Error(w, "could not parse url", http.StatusBadGateway)
				return
			}

			err = article.RenderText(&articleText_buf)
			if err != nil {
				logger.Error("could not render article text",
					"url", parsedURL.String(),
					"error", err)
				http.Error(w, "could not render article text", http.StatusBadGateway)
				return
			}

			link.Title = article.Title()

			articleText := articleText_buf.String()
			link.WordCount = len(strings.Fields(articleText))
		}

		result := db.Create(&link)
		if errors.Is(result.Error, gorm.ErrDuplicatedKey) {
			logger.Info("link already saved",
				"url", link.Url)
			http.Error(w, "link already saved", http.StatusConflict)
			return
		}
		if result.Error != nil {
			logger.Error("could not save url",
				"error", result.Error)
			http.Error(w, "could not save url", http.StatusInternalServerError)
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

func getLinks(db *gorm.DB, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := userIDFromCtx(r)
		if !ok {
			logger.Error("missing user id in context")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		links := []Link{}

		result := db.Where("user_id = ?", userID).Find(&links)
		if result.Error != nil {
			logger.Error("could not get links from db",
				"error", result.Error)
			http.Error(w, "could not get links from db", http.StatusInternalServerError)
			return
		}

		for i := range links {
			links[i].EstimatedSecs = calculateReadingTimeSecs(links[i].WordCount, UserWPM) // populate reading time here bc wpm can change
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK) // need to write statuscode before writing to avoid superfluous call
		json.NewEncoder(w).Encode(links)
	}
}

func parseExcludeIDs(excludeParam string) ([]int, error) {
	var excludeIds []int

	if excludeParam != "" {
		numArrStr := strings.Split(excludeParam, ",")
		for _, val := range numArrStr {
			num, err := strconv.Atoi(val)
			if err != nil {
				return nil, fmt.Errorf("invalid exclude id %q: %w", val, err)
			}

			excludeIds = append(excludeIds, num)
		}
	}

	return excludeIds, nil
}

func pickLink(db *gorm.DB, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := userIDFromCtx(r)
		if !ok {
			logger.Error("missing user id in context")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		excludeIDs, err := parseExcludeIDs(r.URL.Query().Get("exclude"))
		if err != nil {
			logger.Error("error converting exclude id to number",
				"error", err)
			http.Error(w, "error converting exclude id to number", http.StatusBadRequest)
			return
		}

		minutesParam := r.URL.Query().Get("minutes")
		if minutesParam == "" {
			logger.Error("missing minutes",
				"minutes", minutesParam)
			http.Error(w, "missing minutes", http.StatusBadRequest)
			return
		}

		minutes, err := strconv.Atoi(minutesParam)
		if err != nil {
			logger.Error("minute value was not a number",
				"error", err)
			http.Error(w,
				"minutes value was not a number", http.StatusBadRequest)
			return
		}

		if minutes <= 0 {
			logger.Error("minutes must be a positive integer",
				"minutes", minutes)
			http.Error(w, "minutes must be a positive integer", http.StatusBadRequest)
			return
		}

		maxWords := minutes * UserWPM
		recommendation := Link{}

		query := db.Where("user_id = ?", userID).
			Where("finished_at IS NULL").
			Where("0 < word_count AND word_count <= ?", maxWords).
			Where("type = ?", "article")

		if len(excludeIDs) > 0 {
			query = query.Where("id NOT IN ?", excludeIDs)
		}

		result := query.Order("created_at ASC").
			Limit(1).
			Find(&recommendation)

		if result.Error != nil {
			logger.Error("error getting recommendation from database",
				"error", result.Error)
			http.Error(w, "error getting recommendation from database", http.StatusInternalServerError)
			return
		}

		if result.RowsAffected == 0 {
			logger.Info("nothing in the library fits the given timeframe",
				"minutes", minutes)
			http.Error(w, "nothing in the library fits the given timeframe", http.StatusNotFound)
			return
		}

		recommendation.EstimatedSecs = calculateReadingTimeSecs(recommendation.WordCount, UserWPM)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(recommendation)
	}
}

func calculateTimeSpent(events []ReadEvent) (*time.Time, int) {
	var latestFinished time.Time
	for _, event := range events {
		if event.Type == EventFinished && event.OccurredAt.After(latestFinished) {
			latestFinished = event.OccurredAt
		}
	}
	if latestFinished.IsZero() {
		return nil, 0
	}

	var latestStarted time.Time
	for _, event := range events {
		// latestStarted < curr event created at < latestfinished
		if event.Type == EventStarted && event.OccurredAt.After(latestStarted) && event.OccurredAt.Before(latestFinished) {
			latestStarted = event.OccurredAt
		}
	}
	if latestStarted.IsZero() {
		return &latestFinished, 0
	}

	timeTook := latestFinished.Sub(latestStarted)
	if timeTook <= 0 {
		return &latestFinished, 0
	}
	if timeTook > maxReadingTime {
		return &latestFinished, 0
	}

	timeTookSeconds := int(timeTook.Seconds())

	return &latestFinished, timeTookSeconds
}

func updateLinkObj(tx *gorm.DB, linkID uint) error {
	readEvents := []ReadEvent{}
	result := tx.Where("link_id = ?", linkID).Find(&readEvents)
	if result.Error != nil {
		return fmt.Errorf("could not get read events from db: %w", result.Error)
	}

	finishedAt, timeTookSecs := calculateTimeSpent(readEvents)

	result = tx.Model(&Link{}).Where("id = ?", linkID).
		Updates(map[string]any{"finished_at": finishedAt, "time_spent_secs": timeTookSecs})
	if result.Error != nil {
		return fmt.Errorf("could not update link: %w", result.Error)
	}

	return nil
}

func validateEvent(event eventRequest) error {
	if event.ID == "" {
		return errors.New("missing event id")
	}

	if event.LinkID == 0 {
		return errors.New("missing link id")
	}

	if event.Type != EventStarted && event.Type != EventFinished && event.Type != EventSkipped {
		return fmt.Errorf("unknown event type: %q", event.Type)
	}

	if event.OccurredAt.IsZero() {
		return errors.New("missing occurredAt")
	}

	if event.OccurredAt.After(time.Now().Add(maxClockOffset)) {
		return errors.New("occurredAt is in the future")
	}

	return nil
}

func lookupLink(db *gorm.DB, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := userIDFromCtx(r)
		if !ok {
			logger.Error("missing user id in context")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		urlParam := r.URL.Query().Get("url")
		if urlParam == "" {
			logger.Error("missing url")
			http.Error(w, "missing url", http.StatusBadRequest)
			return
		}

		parsedURL, err := normalizeLink(urlParam)
		if err != nil {
			logger.Error("error normalizing link",
				"error", err)
			http.Error(w, "error normalizing link", http.StatusBadRequest)
			return
		}

		var link Link
		result := db.Where("user_id = ? AND url = ?", userID, parsedURL.String()).
			Limit(1).
			Find(&link)
		if result.Error != nil {
			logger.Error("could not look up link",
				"error", result.Error)
			http.Error(w, "could not look up link", http.StatusInternalServerError)
			return
		}

		response := lookupResponse{
			Exists: false,
			Link:   nil,
		}

		if result.RowsAffected > 0 {
			link.EstimatedSecs = calculateReadingTimeSecs(link.WordCount, UserWPM)
			response.Exists = true
			response.Link = &link
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(response)
	}
}

func saveEvents(db *gorm.DB, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := userIDFromCtx(r)
		if !ok {
			logger.Error("missing user id in context")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		deviceID, ok := deviceIDFromCtx(r)
		if !ok {
			logger.Error("missing device id in context")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, maxUploadSize)

		var eventRequests []eventRequest
		err := json.NewDecoder(r.Body).Decode(&eventRequests)
		if err != nil {
			logger.Error("could not parse events body",
				"error", err)
			http.Error(w, "could not parse events body", http.StatusBadRequest)
			return
		}

		if len(eventRequests) == 0 {
			logger.Error("no events sent")
			http.Error(w, "no events sent", http.StatusBadRequest)
			return
		}

		readEvents := []ReadEvent{}
		linkIDs := map[uint]bool{}

		for _, eventRequest := range eventRequests {
			err := validateEvent(eventRequest)
			if err != nil {
				logger.Error("invalid event",
					"id", eventRequest.ID,
					"error", err)
				http.Error(w, "invalid event: "+err.Error(), http.StatusBadRequest)
				return
			}

			readEvent := ReadEvent{
				ID:         eventRequest.ID,
				LinkID:     eventRequest.LinkID,
				Type:       eventRequest.Type,
				OccurredAt: eventRequest.OccurredAt,
				DeviceID:   deviceID,
			}
			readEvents = append(readEvents, readEvent)
			linkIDs[eventRequest.LinkID] = true
		}

		for linkID := range linkIDs {
			// 404 (not 403) for other users' links to idor leaking info
			result := db.Where("id = ? AND user_id = ?", linkID, userID).First(&Link{})
			if errors.Is(result.Error, gorm.ErrRecordNotFound) {
				logger.Error("link does not exist",
					"link_id", linkID)
				http.Error(w, "link does not exist", http.StatusNotFound)
				return
			} else if result.Error != nil {
				logger.Error("could not check link",
					"link_id", linkID,
					"error", result.Error)
				http.Error(w, "could not check link", http.StatusInternalServerError)
				return
			}
		}

		err = db.Transaction(func(tx *gorm.DB) error {
			result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&readEvents)
			if result.Error != nil {
				return fmt.Errorf("could not save read events: %w", result.Error)
			}

			for linkID := range linkIDs {
				err := updateLinkObj(tx, linkID)
				if err != nil {
					return err
				}
			}

			return nil
		})
		if err != nil {
			logger.Error("could not save events",
				"error", err)
			http.Error(w, "could not save events", http.StatusInternalServerError)
			return
		}

		logger.Info("events saved",
			"count", len(readEvents))

		w.WriteHeader(http.StatusOK)
	}
}

func hashToken(token string) string {
	hashedToken := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hashedToken[:])
}

// raw token (sent to the device once) + hash (stored in the db)
func generateToken() (string, string) {
	tokenBytes := make([]byte, 32)
	rand.Read(tokenBytes)
	token := hex.EncodeToString(tokenBytes)
	return token, hashToken(token)
}

func validateDeviceName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxDeviceNameLength {
		return "", fmt.Errorf("device name must be 1-%d characters", maxDeviceNameLength)
	}
	return name, nil
}

func createNewUserAndDevice(db *gorm.DB, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxUploadSize)

		var req newDeviceRequest
		err := json.NewDecoder(r.Body).Decode(&req)
		if err != nil {
			logger.Error("could not parse device body",
				"error", err)
			http.Error(w, "could not parse device body", http.StatusBadRequest)
			return
		}

		name, err := validateDeviceName(req.Name)
		if err != nil {
			logger.Error("invalid device name",
				"error", err)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		token, hashedToken := generateToken()

		// one transaction so u dont get 1 user + 0 devices (half finished transaction)
		var device Device
		err = db.Transaction(func(tx *gorm.DB) error {
			user := User{}
			result := tx.Create(&user)
			if result.Error != nil {
				return fmt.Errorf("could not create user: %w", result.Error)
			}

			device = Device{
				UserID:    user.ID,
				Name:      name,
				TokenHash: hashedToken,
				ExpiresAt: time.Now().Add(tokenExpiry),
			}
			result = tx.Create(&device)
			if result.Error != nil {
				return fmt.Errorf("could not create device: %w", result.Error)
			}

			return nil
		})
		if err != nil {
			logger.Error("could not create user and device",
				"error", err)
			http.Error(w, "could not create user and device", http.StatusInternalServerError)
			return
		}

		logger.Info("device created",
			"device_id", device.ID,
			"user_id", device.UserID)

		resp := newDeviceResponse{Token: token}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(resp)
	}
}

func generateAuthCode(db *gorm.DB, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := userIDFromCtx(r)
		if !ok {
			logger.Error("missing user id in context")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		n, err := rand.Int(rand.Reader, big.NewInt(1000000))
		if err != nil {
			logger.Error("could not generate auth code",
				"error", err)
			http.Error(w, "could not generate auth code", http.StatusInternalServerError)
			return
		}
		// %06d = pad the left side with 0s up to 6 digits in decimal format
		code := fmt.Sprintf("%06d", n.Int64())

		now := time.Now()
		// same time saved in the db and sent back, so the frontend countdown matches the server
		expiresAt := now.Add(authCodeExpiry)

		err = db.Transaction(func(tx *gorm.DB) error {
			// clear curr user's old codes + anyone's expired codes (frees up unique slots)
			result := tx.Where("user_id = ? OR expires_at < ?", userID, now).Delete(&AuthCode{})
			if result.Error != nil {
				return fmt.Errorf("could not delete old auth codes: %w", result.Error)
			}

			authCode := AuthCode{
				Code:      code,
				UserID:    userID,
				ExpiresAt: expiresAt,
			}
			result = tx.Create(&authCode)
			if result.Error != nil {
				return fmt.Errorf("could not save auth code: %w", result.Error)
			}

			return nil
		})
		if err != nil {
			logger.Error("could not create auth code",
				"user_id", userID,
				"error", err)
			http.Error(w, "could not create auth code, try again", http.StatusInternalServerError)
			return
		}

		logger.Info("auth code created",
			"user_id", userID)

		resp := authCodeResponse{
			AuthCode:  code,
			ExpiresAt: expiresAt,
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(resp)
	}
}

func createDeviceFromAuthCode(db *gorm.DB, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxUploadSize)

		var req pairDeviceRequest
		err := json.NewDecoder(r.Body).Decode(&req)
		if err != nil {
			logger.Error("could not parse pair device body",
				"error", err)
			http.Error(w, "could not parse pair device body", http.StatusBadRequest)
			return
		}

		name, err := validateDeviceName(req.Name)
		if err != nil {
			logger.Error("invalid device name",
				"error", err)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		code := strings.TrimSpace(req.Code)

		token, hashedToken := generateToken()

		now := time.Now()

		var device Device
		err = db.Transaction(func(tx *gorm.DB) error {
			// lock the row (select ... for update) so 2 devices sending the same code at once cant both use it
			var authCode AuthCode
			result := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("code = ? AND used_at IS NULL AND expires_at > ?", code, now).
				First(&authCode)
			if result.Error != nil {
				return fmt.Errorf("could not find auth code: %w", result.Error)
			}

			result = tx.Model(&AuthCode{}).Where("code = ?", code).
				Update("used_at", now)
			if result.Error != nil {
				return fmt.Errorf("could not mark auth code used: %w", result.Error)
			}

			device = Device{
				UserID:    authCode.UserID,
				Name:      name,
				TokenHash: hashedToken,
				ExpiresAt: now.Add(tokenExpiry),
			}
			result = tx.Create(&device)
			if result.Error != nil {
				return fmt.Errorf("could not create device: %w", result.Error)
			}

			return nil
		})

		// 401 across all wrong/expired/etc codes to prevent leaking info
		if errors.Is(err, gorm.ErrRecordNotFound) {
			logger.Warn("invalid, expired, or used auth code")
			http.Error(w, "invalid or expired code", http.StatusUnauthorized)
			return
		} else if err != nil {
			logger.Error("could not pair device",
				"error", err)
			http.Error(w, "could not pair device", http.StatusInternalServerError)
			return
		}

		logger.Info("device paired",
			"device_id", device.ID,
			"user_id", device.UserID)

		resp := newDeviceResponse{Token: token}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(resp)
	}
}

// devices that can still log in: not removed, token not expired.
func findActiveDevices(tx *gorm.DB, userID uint, now time.Time) ([]Device, error) {
	devices := []Device{}

	result := tx.Where("user_id = ? AND revoked_at IS NULL AND expires_at > ?", userID, now).
		Order("created_at, id").
		Find(&devices)
	if result.Error != nil {
		return nil, result.Error
	}

	return devices, nil
}

func toDeviceResponses(devices []Device) []deviceResponse {
	responses := []deviceResponse{}

	for _, device := range devices {
		responses = append(responses, deviceResponse{
			ID:        device.ID,
			Name:      device.Name,
			CreatedAt: device.CreatedAt,
		})
	}

	return responses
}

func containsDevice(devices []Device, deviceID string) bool {
	for _, device := range devices {
		if device.ID == deviceID {
			return true
		}
	}

	return false
}

func getDevices(db *gorm.DB, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := userIDFromCtx(r)
		if !ok {
			logger.Error("missing user id in context")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		currentDeviceID, ok := deviceIDFromCtx(r)
		if !ok {
			logger.Error("missing device id in context")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		devices, err := findActiveDevices(db, userID, time.Now())
		if err != nil {
			logger.Error("could not get devices from db",
				"user_id", userID,
				"error", err)
			http.Error(w, "could not get devices from db", http.StatusInternalServerError)
			return
		}

		resp := devicesResponse{
			CurrentDeviceID: currentDeviceID,
			Devices:         toDeviceResponses(devices),
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(resp)
	}
}

var errDeviceNotFound = errors.New("device not found")
var errLastDevice = errors.New("can't remove your only device")

func removeDevice(db *gorm.DB, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := userIDFromCtx(r)
		if !ok {
			logger.Error("missing user id in context")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		currentDeviceID, ok := deviceIDFromCtx(r)
		if !ok {
			logger.Error("missing device id in context")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		// check it's a uuid first, postgres errors (500) on anything else
		parsedID, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			logger.Warn("invalid device id",
				"error", err)
			http.Error(w, "invalid device id", http.StatusBadRequest)
			return
		}
		deviceID := parsedID.String() // lowercase with dashes, the same way postgres sends it back

		now := time.Now()

		err = db.Transaction(func(tx *gorm.DB) error {
			// lock all of this user's devices (select ... for update), not just the one being removed.
			lockedTx := tx.Clauses(clause.Locking{Strength: "UPDATE"})
			devices, err := findActiveDevices(lockedTx, userID, now)
			if err != nil {
				return fmt.Errorf("could not find devices: %w", err)
			}

			if !containsDevice(devices, deviceID) {
				return errDeviceNotFound
			}
			if len(devices) == 1 {
				return errLastDevice
			}

			result := tx.Model(&Device{}).
				Where("id = ? AND user_id = ?", deviceID, userID).
				Update("revoked_at", now)
			if result.Error != nil {
				return fmt.Errorf("could not revoke device: %w", result.Error)
			}

			return nil
		})
		// 404 for other users' devices too, so ids can't be leaked
		if errors.Is(err, errDeviceNotFound) {
			logger.Warn("device not found",
				"user_id", userID,
				"device_id", deviceID)
			http.Error(w, "device not found", http.StatusNotFound)
			return
		}
		if errors.Is(err, errLastDevice) {
			logger.Warn("tried to remove only device",
				"user_id", userID,
				"device_id", deviceID)
			http.Error(w, "can't remove your only device", http.StatusConflict)
			return
		}
		if err != nil {
			logger.Error("could not remove device",
				"user_id", userID,
				"device_id", deviceID,
				"error", err)
			http.Error(w, "could not remove device", http.StatusInternalServerError)
			return
		}

		logger.Info("device removed",
			"device_id", deviceID,
			"removed_by_device_id", currentDeviceID,
			"user_id", userID)

		w.WriteHeader(http.StatusNoContent)
	}
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	err := godotenv.Load()
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			logger.Info("failed to load .env, using env vars",
				"error", err)
		} else {
			logger.Error(".env could not be read",
				"error", err)
			os.Exit(1)
		}
	}

	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		logger.Error("DATABASE_URL not set")
		os.Exit(1)
	}

	emailKey, err := loadEmailKey()
	if err != nil {
		logger.Error("could not load email key",
			"error", err)
		os.Exit(1)
	}

	db, err := gorm.Open(postgres.New(postgres.Config{
		DSN: dsn,
	}), &gorm.Config{
		TranslateError: true, // postgers err -> gormerr
	})
	if err != nil {
		logger.Error("db failed to connect",
			"error", err)
		os.Exit(1)
	}

	http.HandleFunc("GET /api/healthz", healthz(logger))
	http.HandleFunc("GET /api/readyz", readyz(db, logger))
	http.HandleFunc("POST /api/links", requireAuth(db, logger, saveLink(db, logger)))
	http.HandleFunc("GET /api/links", requireAuth(db, logger, getLinks(db, logger)))
	http.HandleFunc("GET /api/links/lookup", requireAuth(db, logger, lookupLink(db, logger)))
	http.HandleFunc("GET /api/pick", requireAuth(db, logger, pickLink(db, logger))) // takes the ?minutes=X param
	http.HandleFunc("POST /api/events", requireAuth(db, logger, saveEvents(db, logger)))
	http.HandleFunc("POST /api/auth-codes", requireAuth(db, logger, generateAuthCode(db, logger)))
	http.HandleFunc("GET /api/devices", requireAuth(db, logger, getDevices(db, logger)))
	http.HandleFunc("DELETE /api/devices/{id}", requireAuth(db, logger, removeDevice(db, logger)))
	http.HandleFunc("GET /api/recovery-email", requireAuth(db, logger, getRecoveryEmail(db, logger)))
	http.HandleFunc("POST /api/recovery-email", requireAuth(db, logger, addRecoveryEmail(db, logger, emailKey))) // body: {"email": "..."}

	newDeviceLimiter := rate.NewLimiter(rate.Every(newDeviceRateLimit), newDeviceBurst)
	http.HandleFunc("POST /api/devices", rateLimit(newDeviceLimiter, createNewUserAndDevice(db, logger))) // body: {"name": "..."}

	pairLimiter := rate.NewLimiter(rate.Every(pairRateLimit), pairBurst)
	http.HandleFunc("POST /api/devices/pair", rateLimit(pairLimiter, createDeviceFromAuthCode(db, logger))) // body: {"code": "...", "name": "..."}

	err = db.AutoMigrate(&Link{}, &ReadEvent{}, &User{}, &Device{}, &AuthCode{})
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
