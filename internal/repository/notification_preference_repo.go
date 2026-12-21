package repository

import (
	"context"
	"strings"

	"github.com/uptrace/bun"
	"glassier/internal/domain"
)

type notificationPreferenceRepository struct {
	db *bun.DB
}

func NewNotificationPreferenceRepository(db *bun.DB) NotificationPreferenceRepository {
	return &notificationPreferenceRepository{db: db}
}

// NotificationPreferenceModel is one event a user opted into.
type NotificationPreferenceModel struct {
	bun.BaseModel `bun:"table:notification_preferences"`

	UserEmail string `bun:"user_email,pk"`
	Event     string `bun:"event,pk"`
}

func (r *notificationPreferenceRepository) Get(ctx context.Context, email string) (domain.NotificationPreferences, error) {
	var models []NotificationPreferenceModel
	if err := r.db.NewSelect().Model(&models).Where("user_email = ?", strings.ToLower(email)).Scan(ctx); err != nil {
		return nil, err
	}
	prefs := make(domain.NotificationPreferences, len(models))
	for _, m := range models {
		prefs[domain.NotificationEvent(m.Event)] = true
	}
	return prefs, nil
}

func (r *notificationPreferenceRepository) Save(ctx context.Context, email string, prefs domain.NotificationPreferences) error {
	email = strings.ToLower(email)
	var models []NotificationPreferenceModel
	for event, enabled := range prefs {
		if enabled {
			models = append(models, NotificationPreferenceModel{UserEmail: email, Event: string(event)})
		}
	}
	return r.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewDelete().Model((*NotificationPreferenceModel)(nil)).Where("user_email = ?", email).Exec(ctx); err != nil {
			return err
		}
		if len(models) == 0 {
			return nil
		}
		_, err := tx.NewInsert().Model(&models).Exec(ctx)
		return err
	})
}

func (r *notificationPreferenceRepository) ListSubscribers(ctx context.Context, event domain.NotificationEvent) ([]string, error) {
	var emails []string
	err := r.db.NewSelect().Model((*NotificationPreferenceModel)(nil)).Column("user_email").Where("event = ?", string(event)).Scan(ctx, &emails)
	return emails, err
}
