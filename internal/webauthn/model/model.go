package model

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"time"

	gowebauthn "github.com/go-webauthn/webauthn/webauthn"
)

// CredentialData wraps the library's Credential type for JSON column storage, the same
// pattern filter.FilterConditions uses for its own JSON column.
type CredentialData gowebauthn.Credential

func (c *CredentialData) Scan(value interface{}) error {
	if value == nil {
		return nil
	}
	bytes, ok := value.([]byte)
	if !ok {
		if s, ok := value.(string); ok {
			bytes = []byte(s)
		} else {
			return errors.New("failed to unmarshal CredentialData")
		}
	}
	return json.Unmarshal(bytes, c)
}

func (c CredentialData) Value() (driver.Value, error) {
	return json.Marshal(c)
}

// Passkey is one WebAuthn credential registered to a user. A user can have several (one per
// device/authenticator).
type Passkey struct {
	ID         int            `json:"id" gorm:"primary_key"`
	UserID     int            `json:"userId" gorm:"column:user_id;index;not null"`
	Name       string         `json:"name" gorm:"column:name"` // user-chosen label, e.g. "iPhone"
	Credential CredentialData `json:"-" gorm:"column:credential;type:json;not null"`
	CreatedAt  time.Time      `json:"createdAt" gorm:"column:created_at;autoCreateTime"`
	LastUsedAt *time.Time     `json:"lastUsedAt" gorm:"column:last_used_at"`
}

// Session persists an in-flight registration or login ceremony's challenge between the
// begin and finish calls - the WebAuthn flow spans two HTTP requests (separated by however
// long the user takes to interact with their authenticator), so the challenge can't just be
// held in memory on the stack like a normal request.
type Session struct {
	ID        int       `gorm:"primary_key"`
	Token     string    `gorm:"column:token;uniqueIndex;not null"`
	UserID    *int      `gorm:"column:user_id"` // nil for a discoverable (usernameless) login
	Data      []byte    `gorm:"column:data;not null"`
	CreatedAt time.Time `gorm:"column:created_at;autoCreateTime"`
	ExpiresAt time.Time `gorm:"column:expires_at;index;not null"`
}
