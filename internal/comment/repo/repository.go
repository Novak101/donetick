package repo

import (
	"context"

	cModel "donetick.com/core/internal/comment/model"
	"gorm.io/gorm"
)

type CommentsRepository struct {
	db *gorm.DB
}

func NewCommentsRepository(db *gorm.DB) *CommentsRepository {
	return &CommentsRepository{db: db}
}

func (r *CommentsRepository) CreateComment(c context.Context, comment *cModel.ChoreComment) (*cModel.ChoreComment, error) {
	if err := r.db.WithContext(c).Create(comment).Error; err != nil {
		return nil, err
	}
	return comment, nil
}

func (r *CommentsRepository) GetCommentsByChoreID(c context.Context, choreID int) ([]*cModel.ChoreComment, error) {
	var comments []*cModel.ChoreComment
	if err := r.db.WithContext(c).Where("chore_id = ?", choreID).Order("created_at asc").Find(&comments).Error; err != nil {
		return nil, err
	}
	return comments, nil
}

func (r *CommentsRepository) GetCommentByID(c context.Context, id int) (*cModel.ChoreComment, error) {
	var comment cModel.ChoreComment
	if err := r.db.WithContext(c).First(&comment, id).Error; err != nil {
		return nil, err
	}
	return &comment, nil
}

func (r *CommentsRepository) UpdateCommentText(c context.Context, id int, text string) error {
	return r.db.WithContext(c).Model(&cModel.ChoreComment{}).Where("id = ?", id).Update("text", text).Error
}

func (r *CommentsRepository) DeleteComment(c context.Context, id int) error {
	return r.db.WithContext(c).Delete(&cModel.ChoreComment{}, id).Error
}
