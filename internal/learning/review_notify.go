package learning

import (
	"context"
	"fmt"

	"oge-ege/internal/notify"
	"oge-ege/internal/shared/db"
)

// shouldNotifyReviewResult сообщает, завершилась ли проверка развёрнутых ответов.
func shouldNotifyReviewResult(previous, next ResultStatus) bool {
	return previous == ResultPendingReview && next == ResultFinal
}

// notifyReviewResult ставит in-app и, при разрешении, email-уведомление
// о готовности результата проверки.
func (s *Service) notifyReviewResult(ctx context.Context, q db.Querier, session *Session) error {
	if s.notifier == nil || s.profiles == nil || s.accounts == nil {
		return nil
	}

	settings, err := s.profiles.GetSettings(ctx, session.UserID)
	if err != nil {
		return fmt.Errorf("прочитать настройки для уведомления: %w", err)
	}
	account, err := s.accounts.GetUser(ctx, session.UserID)
	if err != nil {
		return fmt.Errorf("прочитать учётную запись для уведомления: %w", err)
	}

	link := reviewResultLink(session)
	payload := map[string]any{"link": link}
	dedupKey := "review_result:" + session.ID.String()

	if err := s.notifier.EnqueueInApp(ctx, q, notify.InAppMessage{
		UserID:   session.UserID,
		Template: notify.TemplateCodeReviewResult,
		Payload:  payload,
		Link:     link,
		DedupKey: dedupKey,
	}); err != nil {
		return err
	}

	if !settings.EmailNotifications {
		return nil
	}

	return s.notifier.Enqueue(ctx, q, notify.Message{
		UserID:    session.UserID,
		Channel:   notify.ChannelEmail,
		Recipient: account.Email,
		Template:  notify.TemplateCodeReviewResult,
		Payload:   payload,
		DedupKey:  dedupKey,
	})
}

// reviewResultLink строит локальный путь к результату сессии.
func reviewResultLink(session *Session) string {
	switch session.Kind {
	case SessionKindMock:
		return "/app/trial/" + session.ID.String() + "/result"
	case SessionKindPractice:
		return "/app/practice/" + session.ID.String() + "/result"
	case SessionKindReview:
		return "/app/review/" + session.ID.String() + "/result"
	default:
		return "/app/diagnostics/" + session.ID.String() + "/result"
	}
}
