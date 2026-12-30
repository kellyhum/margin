package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/mail"
	"os"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const minEmailKeyBytes = 32                  // same size as the sha256 output
const maxEmailLength = 254                   // longest address email servers accept
const emailWaitAfterRemoval = 24 * time.Hour // stops one device from removing the others and adding its own email right after

type addRecoveryEmailRequest struct {
	Email string `json:"email"`
}

type addRecoveryEmailResponse struct {
	NeedsApproval bool       `json:"needsApproval"` // true = nothing was stored, another device has to approve first
	WaitUntil     *time.Time `json:"waitUntil"`     // not null = nothing was stored, a device was removed recently
}

type recoveryEmailResponse struct {
	SetAt       *time.Time `json:"setAt"` // null = no recovery email
	DeviceName  string     `json:"deviceName"`
	ConfirmedAt *time.Time `json:"confirmedAt"` // null = not confirmed yet
}

var errEmailAlreadyConfirmed = errors.New("recovery email already confirmed")

// changing the key means no saved email matches anymore
func loadEmailKey() ([]byte, error) {
	keyHex := os.Getenv("EMAIL_HMAC_KEY")
	if keyHex == "" {
		return nil, errors.New("EMAIL_HMAC_KEY not set")
	}

	key, err := hex.DecodeString(keyHex)
	if err != nil {
		// err is left out bc it quotes part of the key
		return nil, errors.New("EMAIL_HMAC_KEY is not valid hex")
	}
	if len(key) < minEmailKeyBytes {
		return nil, fmt.Errorf("EMAIL_HMAC_KEY must be at least %d bytes", minEmailKeyBytes)
	}

	return key, nil
}

// lowercase + trimmed, so "Me@Example.com " and "me@example.com" get the same hmac
func normalizeEmail(email string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return "", errors.New("missing email")
	}
	if len(email) > maxEmailLength {
		return "", errors.New("email is too long")
	}

	address, err := mail.ParseAddress(email)
	if err != nil {
		return "", errors.New("invalid email")
	}
	// ParseAddress also accepts "name <me@example.com>", only allow the plain address
	if address.Address != email {
		return "", errors.New("invalid email")
	}

	return email, nil
}

// hmac instead of a plain hash, so a leaked db can't be matched against a list of guessed emails
func hashEmail(emailKey []byte, email string) string {
	mac := hmac.New(sha256.New, emailKey)
	mac.Write([]byte(email))
	return hex.EncodeToString(mac.Sum(nil))
}

// with 1 device there's nobody else to ask
func needsApproval(activeDevices []Device) bool {
	return len(activeDevices) > 1
}

// nil = no device was removed recently, so there's no wait
func findEmailWaitUntil(tx *gorm.DB, userID uint, now time.Time) (*time.Time, error) {
	var device Device
	result := tx.Where("user_id = ? AND revoked_at > ?", userID, now.Add(-emailWaitAfterRemoval)).
		Order("revoked_at DESC").
		Limit(1).
		Find(&device)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, nil
	}

	waitUntil := device.RevokedAt.Add(emailWaitAfterRemoval)
	return &waitUntil, nil
}

func addRecoveryEmail(db *gorm.DB, logger *slog.Logger, emailKey []byte) http.HandlerFunc {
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

		var req addRecoveryEmailRequest
		err := json.NewDecoder(r.Body).Decode(&req)
		if err != nil {
			logger.Warn("could not parse recovery email body",
				"error", err)
			http.Error(w, "could not parse recovery email body", http.StatusBadRequest)
			return
		}

		email, err := normalizeEmail(req.Email)
		if err != nil {
			logger.Warn("invalid recovery email",
				"error", err)
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		emailHMAC := hashEmail(emailKey, email)

		now := time.Now()
		approvalNeeded := false
		var waitUntil *time.Time

		err = db.Transaction(func(tx *gorm.DB) error {
			// lock the user (select ... for update) so the email can't get confirmed between the check and the update
			var user User
			result := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("id = ?", userID).
				First(&user)
			if result.Error != nil {
				return fmt.Errorf("could not find user: %w", result.Error)
			}

			// an unconfirmed email can be replaced (ex. fixing a typo), a confirmed one can't
			if user.RecoveryEmailConfirmedAt != nil {
				return errEmailAlreadyConfirmed
			}

			devices, err := findActiveDevices(tx, userID, now)
			if err != nil {
				return fmt.Errorf("could not find devices: %w", err)
			}

			// has to run after findActiveDevices: if a removal lands in between, this still sees it
			waitUntil, err = findEmailWaitUntil(tx, userID, now)
			if err != nil {
				return fmt.Errorf("could not find removed devices: %w", err)
			}
			if waitUntil != nil {
				return nil
			}

			if needsApproval(devices) {
				approvalNeeded = true
				return nil
			}

			result = tx.Model(&User{}).
				Where("id = ?", userID).
				Updates(map[string]any{
					"recovery_email_hmac":      emailHMAC,
					"recovery_email_set_at":    now,
					"recovery_email_device_id": deviceID,
				})
			if result.Error != nil {
				return fmt.Errorf("could not save recovery email: %w", result.Error)
			}

			return nil
		})
		if errors.Is(err, errEmailAlreadyConfirmed) {
			logger.Warn("tried to replace a confirmed recovery email",
				"user_id", userID,
				"device_id", deviceID)
			http.Error(w, "recovery email already confirmed", http.StatusConflict)
			return
		}
		if err != nil {
			logger.Error("could not add recovery email",
				"user_id", userID,
				"device_id", deviceID,
				"error", err)
			http.Error(w, "could not add recovery email", http.StatusInternalServerError)
			return
		}

		logger.Info("recovery email requested",
			"user_id", userID,
			"device_id", deviceID,
			"needs_approval", approvalNeeded,
			"has_to_wait", waitUntil != nil)

		resp := addRecoveryEmailResponse{
			NeedsApproval: approvalNeeded,
			WaitUntil:     waitUntil,
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(resp)
	}
}

func getRecoveryEmail(db *gorm.DB, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := userIDFromCtx(r)
		if !ok {
			logger.Error("missing user id in context")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		var user User
		result := db.Where("id = ?", userID).First(&user)
		if result.Error != nil {
			logger.Error("could not get recovery email",
				"user_id", userID,
				"error", result.Error)
			http.Error(w, "could not get recovery email", http.StatusInternalServerError)
			return
		}

		resp := recoveryEmailResponse{
			SetAt:       user.RecoveryEmailSetAt,
			ConfirmedAt: user.RecoveryEmailConfirmedAt,
		}

		if user.RecoveryEmailDeviceID != nil {
			// removed devices count too, it still says who set the email
			var device Device
			result = db.Where("id = ? AND user_id = ?", *user.RecoveryEmailDeviceID, userID).
				Limit(1).
				Find(&device)
			if result.Error != nil {
				logger.Error("could not get recovery email device",
					"user_id", userID,
					"error", result.Error)
				http.Error(w, "could not get recovery email", http.StatusInternalServerError)
				return
			}

			resp.DeviceName = device.Name
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(resp)
	}
}
