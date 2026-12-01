package repo

import (
	"context"
	"time"

	waModel "donetick.com/core/internal/webauthn/model"
	"gorm.io/gorm"
)

type PasskeyRepository struct {
	db *gorm.DB
}

func NewPasskeyRepository(db *gorm.DB) *PasskeyRepository {
	return &PasskeyRepository{db: db}
}

func (r *PasskeyRepository) CreatePasskey(c context.Context, p *waModel.Passkey) error {
	return r.db.WithContext(c).Create(p).Error
}

func (r *PasskeyRepository) GetPasskeysByUserID(c context.Context, userID int) ([]*waModel.Passkey, error) {
	var passkeys []*waModel.Passkey
	if err := r.db.WithContext(c).Where("user_id = ?", userID).Order("created_at asc").Find(&passkeys).Error; err != nil {
		return nil, err
	}
	return passkeys, nil
}

func (r *PasskeyRepository) GetPasskeyByID(c context.Context, id int) (*waModel.Passkey, error) {
	var passkey waModel.Passkey
	if err := r.db.WithContext(c).First(&passkey, id).Error; err != nil {
		return nil, err
	}
	return &passkey, nil
}

// DeletePasskey deletes a passkey, scoped to the owning user so one user can never delete
// another's by guessing an ID.
func (r *PasskeyRepository) DeletePasskey(c context.Context, id int, userID int) error {
	return r.db.WithContext(c).Where("user_id = ?", userID).Delete(&waModel.Passkey{}, id).Error
}

func (r *PasskeyRepository) RenamePasskey(c context.Context, id int, userID int, name string) error {
	return r.db.WithContext(c).Model(&waModel.Passkey{}).
		Where("id = ? AND user_id = ?", id, userID).
		Update("name", name).Error
}

func (r *PasskeyRepository) UpdateLastUsed(c context.Context, id int) error {
	now := time.Now().UTC()
	return r.db.WithContext(c).Model(&waModel.Passkey{}).Where("id = ?", id).Update("last_used_at", now).Error
}

func (r *PasskeyRepository) CreateSession(c context.Context, s *waModel.Session) error {
	return r.db.WithContext(c).Create(s).Error
}

func (r *PasskeyRepository) GetSession(c context.Context, token string) (*waModel.Session, error) {
	var session waModel.Session
	if err := r.db.WithContext(c).Where("token = ? AND expires_at > ?", token, time.Now().UTC()).First(&session).Error; err != nil {
		return nil, err
	}
	return &session, nil
}

func (r *PasskeyRepository) DeleteSession(c context.Context, token string) error {
	return r.db.WithContext(c).Where("token = ?", token).Delete(&waModel.Session{}).Error
}

func (r *PasskeyRepository) DeleteExpiredSessions(c context.Context) error {
	return r.db.WithContext(c).Where("expires_at <= ?", time.Now().UTC()).Delete(&waModel.Session{}).Error
}
