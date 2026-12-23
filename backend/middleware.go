package main

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"golang.org/x/time/rate"
	"gorm.io/gorm"
)

type ctxKey string

const (
	userIDKey   ctxKey = "userID"
	deviceIDKey ctxKey = "deviceID"
)

func userIDFromCtx(r *http.Request) (uint, bool) {
	id, ok := r.Context().Value(userIDKey).(uint)
	return id, ok
}

func deviceIDFromCtx(r *http.Request) (string, bool) {
	id, ok := r.Context().Value(deviceIDKey).(string)
	return id, ok
}

// limited shared by all users
func rateLimit(limiter *rate.Limiter, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !limiter.Allow() {
			// no log bc brute forcing would spam logs
			http.Error(w, "too many requests, try again in a minute", http.StatusTooManyRequests)
			return
		}

		next(w, r)
	}
}

func requireAuth(db *gorm.DB, logger *slog.Logger, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		token, found := strings.CutPrefix(authHeader, "Bearer ")
		if !found || token == "" {
			logger.Warn("missing or malformed authorization header")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		hashedToken := hashToken(token)

		var device Device
		result := db.Where("token_hash = ?", hashedToken).
			Limit(1).
			Find(&device)
		if result.Error != nil {
			logger.Error("could not look up device",
				"error", result.Error)
			http.Error(w, "could not look up device", http.StatusInternalServerError)
			return
		}
		if result.RowsAffected == 0 {
			logger.Warn("no device found for token")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		now := time.Now()
		if device.RevokedAt != nil {
			logger.Warn("device token revoked",
				"device_id", device.ID)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if now.After(device.ExpiresAt) {
			logger.Warn("device token expired",
				"device_id", device.ID,
				"expired_at", device.ExpiresAt)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		newExpiry := now.Add(tokenExpiry)
		result = db.Model(&Device{}).Where("id = ?", device.ID).
			Update("expires_at", newExpiry)
		if result.Error != nil {
			logger.Warn("could not extend device expiry",
				"device_id", device.ID,
				"error", result.Error)
		}

		ctx := context.WithValue(r.Context(), userIDKey, device.UserID)
		ctx = context.WithValue(ctx, deviceIDKey, device.ID)

		next(w, r.WithContext(ctx))
	}
}
