package model

import "time"

// ChoreComment is a free-form comment left on a chore, independent of its
// status -- unlike ChoreHistory.Note, which is only ever attached to a
// specific completion/skip event, a comment can be added at any time.
type ChoreComment struct {
	ID        int       `json:"id" gorm:"primary_key"`
	ChoreID   int       `json:"choreId" gorm:"column:chore_id;index"`
	UserID    int       `json:"userId" gorm:"column:user_id"`
	Text      string    `json:"text" gorm:"column:text;type:text"`
	CreatedAt time.Time `json:"createdAt" gorm:"column:created_at;autoCreateTime"`
	UpdatedAt time.Time `json:"updatedAt" gorm:"column:updated_at;autoUpdateTime"`
}
