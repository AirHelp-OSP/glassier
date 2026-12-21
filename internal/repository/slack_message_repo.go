package repository

import (
	"context"
	"time"

	"github.com/uptrace/bun"
	"glassier/internal/domain"
)

type slackMessageRepository struct {
	db *bun.DB
}

func NewSlackMessageRepository(db *bun.DB) SlackMessageRepository {
	return &slackMessageRepository{db: db}
}

type SlackMessageModel struct {
	bun.BaseModel `bun:"table:slack_messages"`

	SubjectID string    `bun:"subject_id,notnull"`
	ChannelID string    `bun:"channel_id,pk"`
	MessageTS string    `bun:"message_ts,pk"`
	CreatedAt time.Time `bun:"created_at,notnull"`
}

func (r *slackMessageRepository) Add(ctx context.Context, msg domain.SlackMessage) error {
	_, err := r.db.NewInsert().Model(&SlackMessageModel{
		SubjectID: msg.SubjectID,
		ChannelID: msg.ChannelID,
		MessageTS: msg.MessageTS,
		CreatedAt: time.Now(),
	}).Exec(ctx)
	return err
}

func (r *slackMessageRepository) ListBySubject(ctx context.Context, subjectID string) ([]domain.SlackMessage, error) {
	var models []SlackMessageModel
	if err := r.db.NewSelect().Model(&models).Where("subject_id = ?", subjectID).OrderExpr("created_at ASC").Scan(ctx); err != nil {
		return nil, err
	}
	msgs := make([]domain.SlackMessage, len(models))
	for i, m := range models {
		msgs[i] = domain.SlackMessage{SubjectID: m.SubjectID, ChannelID: m.ChannelID, MessageTS: m.MessageTS}
	}
	return msgs, nil
}
