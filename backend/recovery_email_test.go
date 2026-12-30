package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
)

var testEmailKey = []byte(strings.Repeat("k", minEmailKeyBytes))

// a user with 1 active device
func addTestUserWithDevice(t *testing.T, db *gorm.DB, deviceName string) Device {
	t.Helper()

	user := User{}
	result := db.Create(&user)
	if result.Error != nil {
		t.Fatalf("could not add test user: %v", result.Error)
	}

	return addTestDevice(t, db, user.ID, deviceName, time.Now().Add(24*time.Hour), nil)
}

func loadUser(t *testing.T, db *gorm.DB, userID uint) User {
	t.Helper()

	var user User
	result := db.First(&user, userID)
	if result.Error != nil {
		t.Fatalf("could not load user: %v", result.Error)
	}

	return user
}

func confirmTestEmail(t *testing.T, db *gorm.DB, userID uint) {
	t.Helper()

	result := db.Model(&User{}).Where("id = ?", userID).
		Update("recovery_email_confirmed_at", time.Now())
	if result.Error != nil {
		t.Fatalf("could not confirm test email: %v", result.Error)
	}
}

func sendAddRecoveryEmail(db *gorm.DB, device Device, body string) *httptest.ResponseRecorder {
	handler := addRecoveryEmail(db, newTestLogger(), testEmailKey)
	return sendRequestAs(handler, device.UserID, device.ID, http.MethodPost, "/api/recovery-email", body)
}

func sendGetRecoveryEmail(t *testing.T, db *gorm.DB, device Device) recoveryEmailResponse {
	t.Helper()

	handler := getRecoveryEmail(db, newTestLogger())
	recorder := sendRequestAs(handler, device.UserID, device.ID, http.MethodGet, "/api/recovery-email", "")
	checkStatus(t, recorder, http.StatusOK)

	var response recoveryEmailResponse
	err := json.NewDecoder(recorder.Body).Decode(&response)
	if err != nil {
		t.Fatalf("could not decode recovery email response: %v", err)
	}

	return response
}

func decodeAddRecoveryEmailResponse(t *testing.T, recorder *httptest.ResponseRecorder) addRecoveryEmailResponse {
	t.Helper()

	checkStatus(t, recorder, http.StatusOK)

	var response addRecoveryEmailResponse
	err := json.NewDecoder(recorder.Body).Decode(&response)
	if err != nil {
		t.Fatalf("could not decode add recovery email response: %v", err)
	}

	return response
}

// for requests that don't have to wait
func checkNeedsApproval(t *testing.T, recorder *httptest.ResponseRecorder, want bool) {
	t.Helper()

	response := decodeAddRecoveryEmailResponse(t, recorder)
	if response.WaitUntil != nil {
		t.Errorf("waitUntil = %v, want nil", *response.WaitUntil)
	}
	if response.NeedsApproval != want {
		t.Errorf("needsApproval = %v, want %v", response.NeedsApproval, want)
	}
}

func checkHasToWait(t *testing.T, recorder *httptest.ResponseRecorder, removedAt time.Time) {
	t.Helper()

	response := decodeAddRecoveryEmailResponse(t, recorder)
	if response.WaitUntil == nil {
		t.Fatalf("waitUntil = nil, want a day after %v", removedAt)
	}

	// postgres rounds to microseconds
	difference := response.WaitUntil.Sub(removedAt.Add(emailWaitAfterRemoval)).Abs()
	if difference > time.Millisecond {
		t.Errorf("waitUntil = %v, want a day after %v", *response.WaitUntil, removedAt)
	}
}

func checkSavedEmail(t *testing.T, user User, wantEmail string) {
	t.Helper()

	if user.RecoveryEmailHMAC == nil {
		t.Fatalf("no recovery email saved, want the hmac of %q", wantEmail)
	}
	if *user.RecoveryEmailHMAC != hashEmail(testEmailKey, wantEmail) {
		t.Errorf("saved hmac = %q, want the hmac of %q", *user.RecoveryEmailHMAC, wantEmail)
	}
}

func checkNoSavedEmail(t *testing.T, user User) {
	t.Helper()

	if user.RecoveryEmailHMAC != nil {
		t.Errorf("RecoveryEmailHMAC = %q, want nil", *user.RecoveryEmailHMAC)
	}
	if user.RecoveryEmailSetAt != nil {
		t.Errorf("RecoveryEmailSetAt = %v, want nil", *user.RecoveryEmailSetAt)
	}
	if user.RecoveryEmailDeviceID != nil {
		t.Errorf("RecoveryEmailDeviceID = %q, want nil", *user.RecoveryEmailDeviceID)
	}
}

func TestLoadEmailKey(t *testing.T) {
	testCases := []struct {
		name    string
		value   string
		wantErr bool
	}{
		{name: "32 bytes", value: strings.Repeat("ab", 32), wantErr: false},
		{name: "missing", value: "", wantErr: true},
		{name: "not hex", value: strings.Repeat("zz", 32), wantErr: true},
		{name: "too short", value: strings.Repeat("ab", 31), wantErr: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Setenv("EMAIL_HMAC_KEY", testCase.value)

			key, err := loadEmailKey()
			if testCase.wantErr {
				if err == nil {
					t.Errorf("err = nil, want an error")
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v, want nil", err)
			}
			if len(key) != 32 {
				t.Errorf("key is %d bytes, want 32", len(key))
			}
		})
	}
}

func TestNormalizeEmail(t *testing.T) {
	testCases := []struct {
		name    string
		email   string
		want    string
		wantErr bool
	}{
		{name: "already normal", email: "me@example.com", want: "me@example.com"},
		{name: "upper case and spaces", email: "  Me@Example.COM ", want: "me@example.com"},
		{name: "plus tag stays", email: "me+margin@example.com", want: "me+margin@example.com"},
		{name: "empty", email: "", wantErr: true},
		{name: "only spaces", email: "   ", wantErr: true},
		{name: "no @", email: "example.com", wantErr: true},
		{name: "no domain", email: "me@", wantErr: true},
		{name: "with a display name", email: "me <me@example.com>", wantErr: true},
		{name: "two addresses", email: "a@example.com, b@example.com", wantErr: true},
		{name: "line break", email: "me@example.com\r\nBcc: b@example.com", wantErr: true},
		{name: "too long", email: strings.Repeat("a", maxEmailLength) + "@example.com", wantErr: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			got, err := normalizeEmail(testCase.email)
			if testCase.wantErr {
				if err == nil {
					t.Errorf("normalizeEmail(%q) = %q, want an error", testCase.email, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("normalizeEmail(%q) error = %v, want nil", testCase.email, err)
			}
			if got != testCase.want {
				t.Errorf("normalizeEmail(%q) = %q, want %q", testCase.email, got, testCase.want)
			}
		})
	}
}

func TestHashEmail(t *testing.T) {
	// known hmac-sha256 test vector (rfc 4231, test case 2)
	got := hashEmail([]byte("Jefe"), "what do ya want for nothing?")
	want := "5bdcc146bf60754e6a042426089575c75a003f089d2739839dec58b964ec3843"
	if got != want {
		t.Errorf("hashEmail() = %q, want %q", got, want)
	}

	otherKey := []byte(strings.Repeat("x", minEmailKeyBytes))
	if hashEmail(testEmailKey, "me@example.com") == hashEmail(otherKey, "me@example.com") {
		t.Errorf("same hmac with different keys, want different ones")
	}
}

func TestAddRecoveryEmailWithOneDevice(t *testing.T) {
	db := newTestDB(t)
	laptop := addTestUserWithDevice(t, db, "laptop")

	recorder := sendAddRecoveryEmail(db, laptop, `{"email": " Me@Example.com "}`)
	checkNeedsApproval(t, recorder, false)

	user := loadUser(t, db, laptop.UserID)
	checkSavedEmail(t, user, "me@example.com")

	if user.RecoveryEmailSetAt == nil {
		t.Errorf("RecoveryEmailSetAt = nil, want a time")
	}
	if user.RecoveryEmailDeviceID == nil || *user.RecoveryEmailDeviceID != laptop.ID {
		t.Errorf("RecoveryEmailDeviceID = %v, want %q", user.RecoveryEmailDeviceID, laptop.ID)
	}
	if user.RecoveryEmailConfirmedAt != nil {
		t.Errorf("RecoveryEmailConfirmedAt = %v, want nil", *user.RecoveryEmailConfirmedAt)
	}
}

func TestAddRecoveryEmailWithTwoDevicesStoresNothing(t *testing.T) {
	db := newTestDB(t)
	laptop := addTestUserWithDevice(t, db, "laptop")
	addTestDevice(t, db, laptop.UserID, "phone", time.Now().Add(24*time.Hour), nil)

	recorder := sendAddRecoveryEmail(db, laptop, `{"email": "me@example.com"}`)
	checkNeedsApproval(t, recorder, true)

	checkNoSavedEmail(t, loadUser(t, db, laptop.UserID))
}

// removed and expired devices can't approve anything, and other users' devices don't count
func TestAddRecoveryEmailOnlyCountsOwnActiveDevices(t *testing.T) {
	db := newTestDB(t)
	laptop := addTestUserWithDevice(t, db, "laptop")

	removedAt := time.Now().Add(-emailWaitAfterRemoval - time.Hour)
	addTestDevice(t, db, laptop.UserID, "removed", time.Now().Add(24*time.Hour), &removedAt)
	addTestDevice(t, db, laptop.UserID, "expired", time.Now().Add(-time.Hour), nil)
	other := addTestUserWithDevice(t, db, "someone else's")

	recorder := sendAddRecoveryEmail(db, laptop, `{"email": "me@example.com"}`)
	checkNeedsApproval(t, recorder, false)

	checkSavedEmail(t, loadUser(t, db, laptop.UserID), "me@example.com")
	checkNoSavedEmail(t, loadUser(t, db, other.UserID))
}

func TestAddRecoveryEmailWaitsAfterRemovingDevice(t *testing.T) {
	db := newTestDB(t)
	phone := addTestUserWithDevice(t, db, "phone")
	laptop := addTestDevice(t, db, phone.UserID, "laptop", time.Now().Add(24*time.Hour), nil)

	recorder := sendRemoveDeviceRequest(removeDevice(db, newTestLogger()), phone, laptop.ID)
	checkStatus(t, recorder, http.StatusNoContent)
	laptop = loadDevice(t, db, laptop.ID)

	recorder = sendAddRecoveryEmail(db, phone, `{"email": "me@example.com"}`)
	checkHasToWait(t, recorder, *laptop.RevokedAt)

	checkNoSavedEmail(t, loadUser(t, db, phone.UserID))
}

func TestAddRecoveryEmailWait(t *testing.T) {
	testCases := []struct {
		name       string
		removedAgo time.Duration
		wantWait   bool
	}{
		{name: "just removed", removedAgo: 0, wantWait: true},
		{name: "almost a day ago", removedAgo: emailWaitAfterRemoval - time.Minute, wantWait: true},
		{name: "over a day ago", removedAgo: emailWaitAfterRemoval + time.Minute, wantWait: false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			db := newTestDB(t)
			phone := addTestUserWithDevice(t, db, "phone")

			removedAt := time.Now().Add(-testCase.removedAgo)
			addTestDevice(t, db, phone.UserID, "laptop", time.Now().Add(24*time.Hour), &removedAt)

			recorder := sendAddRecoveryEmail(db, phone, `{"email": "me@example.com"}`)
			if testCase.wantWait {
				checkHasToWait(t, recorder, removedAt)
				checkNoSavedEmail(t, loadUser(t, db, phone.UserID))
				return
			}

			checkNeedsApproval(t, recorder, false)
			checkSavedEmail(t, loadUser(t, db, phone.UserID), "me@example.com")
		})
	}
}

// waiting comes before approval, so 2 devices can't remove a third and approve each other
func TestAddRecoveryEmailWaitsWithTwoDevicesLeft(t *testing.T) {
	db := newTestDB(t)
	phone := addTestUserWithDevice(t, db, "phone")
	addTestDevice(t, db, phone.UserID, "tablet", time.Now().Add(24*time.Hour), nil)

	removedAt := time.Now().Add(-time.Hour)
	addTestDevice(t, db, phone.UserID, "laptop", time.Now().Add(24*time.Hour), &removedAt)

	recorder := sendAddRecoveryEmail(db, phone, `{"email": "me@example.com"}`)
	checkHasToWait(t, recorder, removedAt)
}

func TestAddRecoveryEmailIgnoresOtherUsersRemovals(t *testing.T) {
	db := newTestDB(t)
	phone := addTestUserWithDevice(t, db, "phone")
	other := addTestUserWithDevice(t, db, "someone else's")

	removedAt := time.Now().Add(-time.Hour)
	addTestDevice(t, db, other.UserID, "someone else's laptop", time.Now().Add(24*time.Hour), &removedAt)

	recorder := sendAddRecoveryEmail(db, phone, `{"email": "me@example.com"}`)
	checkNeedsApproval(t, recorder, false)
}

func TestAddRecoveryEmailReplacesUnconfirmedEmail(t *testing.T) {
	db := newTestDB(t)
	laptop := addTestUserWithDevice(t, db, "laptop")

	checkNeedsApproval(t, sendAddRecoveryEmail(db, laptop, `{"email": "typo@example.com"}`), false)
	checkNeedsApproval(t, sendAddRecoveryEmail(db, laptop, `{"email": "me@example.com"}`), false)

	checkSavedEmail(t, loadUser(t, db, laptop.UserID), "me@example.com")
}

func TestAddRecoveryEmailRefusesToReplaceConfirmedEmail(t *testing.T) {
	db := newTestDB(t)
	laptop := addTestUserWithDevice(t, db, "laptop")

	checkNeedsApproval(t, sendAddRecoveryEmail(db, laptop, `{"email": "me@example.com"}`), false)
	confirmTestEmail(t, db, laptop.UserID)

	recorder := sendAddRecoveryEmail(db, laptop, `{"email": "other@example.com"}`)
	checkStatus(t, recorder, http.StatusConflict)

	checkSavedEmail(t, loadUser(t, db, laptop.UserID), "me@example.com")
}

func TestAddRecoveryEmailRejectsBadInput(t *testing.T) {
	testCases := []struct {
		name string
		body string
	}{
		{name: "not json", body: "oops"},
		{name: "empty body", body: ""},
		{name: "missing email", body: `{}`},
		{name: "empty email", body: `{"email": ""}`},
		{name: "not an email", body: `{"email": "oops"}`},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			db := newTestDB(t)
			laptop := addTestUserWithDevice(t, db, "laptop")

			recorder := sendAddRecoveryEmail(db, laptop, testCase.body)
			checkStatus(t, recorder, http.StatusBadRequest)

			checkNoSavedEmail(t, loadUser(t, db, laptop.UserID))
		})
	}
}

func TestGetRecoveryEmail(t *testing.T) {
	db := newTestDB(t)
	laptop := addTestUserWithDevice(t, db, "laptop")

	response := sendGetRecoveryEmail(t, db, laptop)
	if response.SetAt != nil {
		t.Errorf("before adding: setAt = %v, want nil", *response.SetAt)
	}

	checkNeedsApproval(t, sendAddRecoveryEmail(db, laptop, `{"email": "me@example.com"}`), false)

	response = sendGetRecoveryEmail(t, db, laptop)
	if response.SetAt == nil {
		t.Errorf("after adding: setAt = nil, want a time")
	}
	if response.DeviceName != "laptop" {
		t.Errorf("deviceName = %q, want %q", response.DeviceName, "laptop")
	}
	if response.ConfirmedAt != nil {
		t.Errorf("confirmedAt = %v, want nil", *response.ConfirmedAt)
	}
}

func TestGetRecoveryEmailIgnoresOtherUsers(t *testing.T) {
	db := newTestDB(t)
	laptop := addTestUserWithDevice(t, db, "laptop")
	other := addTestUserWithDevice(t, db, "someone else's")

	checkNeedsApproval(t, sendAddRecoveryEmail(db, other, `{"email": "other@example.com"}`), false)

	response := sendGetRecoveryEmail(t, db, laptop)
	if response.SetAt != nil {
		t.Errorf("setAt = %v, want nil", *response.SetAt)
	}
}
