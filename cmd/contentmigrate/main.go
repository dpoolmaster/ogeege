// Команда contentmigrate переносит изображения заданий в локальное
// хранилище, заполняет описания изображений и эталонные решения коротких
// ответов для уже сохранённого контента. Операция идемпотентна.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"oge-ege/internal/content"
	"oge-ege/internal/shared/config"
	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/storage"
)

var markdownImagePattern = regexp.MustCompile(`!\[([^\]]*)\]\(([^)\r\n]+)\)`)

func main() {
	if err := run(context.Background()); err != nil {
		fmt.Fprintf(os.Stderr, "contentmigrate: %v\n", err)
		os.Exit(1)
	}
}

type taskRow struct {
	ID            uuid.UUID
	StatementMD   string
	ReferenceMD   string
	AnswerSpec    json.RawMessage
	AnswerDisplay string
	TopicTitle    string
	Status        string
	IsPublic      bool
}

type attachmentRow struct {
	ID         uuid.UUID
	StorageKey string
	URL        string
	Alt        string
	Statement  string
	TopicTitle string
}

func run(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("загрузить конфигурацию: %w", err)
	}
	pool, err := db.Open(ctx, cfg.DB.URL, cfg.DB.MinConns, cfg.DB.MaxConns)
	if err != nil {
		return fmt.Errorf("подключиться к базе данных: %w", err)
	}
	defer pool.Close()

	store, err := storage.NewMinIO(storage.Options{
		Endpoint: cfg.S3.Endpoint, Bucket: cfg.S3.Bucket,
		AccessKey: cfg.S3.AccessKey, SecretKey: cfg.S3.SecretKey, Region: cfg.S3.Region,
	})
	if err != nil {
		return fmt.Errorf("настроить объектное хранилище: %w", err)
	}
	client := &http.Client{Timeout: 30 * time.Second}

	tasks, err := loadTasks(ctx, pool)
	if err != nil {
		return err
	}
	taskUpdated, referenceFilled := 0, 0
	for _, task := range tasks {
		newStatement, err := migrateMarkdown(ctx, store, client, task.StatementMD, imageAltFallback(task.StatementMD, task.TopicTitle))
		if err != nil {
			return fmt.Errorf("перенести изображения условия задания %s: %w", task.ID, err)
		}
		newReference := task.ReferenceMD
		if strings.TrimSpace(newReference) != "" {
			newReference, err = migrateMarkdown(ctx, store, client, newReference, "Изображение к эталонному решению")
			if err != nil {
				return fmt.Errorf("перенести изображения эталона задания %s: %w", task.ID, err)
			}
		} else if task.Status == string(content.StatusPublished) && task.IsPublic &&
			shortAnswerKind(task.AnswerSpec) {
			newReference = referenceSolutionForTask(task.AnswerSpec, task.AnswerDisplay, task.TopicTitle)
			if strings.TrimSpace(newReference) != "" {
				referenceFilled++
			}
		}
		if newStatement == task.StatementMD && newReference == task.ReferenceMD {
			continue
		}
		if _, err := pool.Exec(ctx,
			`UPDATE content.tasks SET statement_md = $2, reference_solution_md = $3 WHERE id = $1`,
			task.ID, newStatement, newReference,
		); err != nil {
			return fmt.Errorf("обновить задание %s: %w", task.ID, err)
		}
		taskUpdated++
	}

	optionsUpdated, err := migrateTaskOptions(ctx, pool, store, client)
	if err != nil {
		return err
	}
	versionsUpdated, err := migrateTaskVersions(ctx, pool, store, client)
	if err != nil {
		return err
	}
	attachmentsUpdated, err := migrateAttachments(ctx, pool, store, client)
	if err != nil {
		return err
	}

	if err := verify(ctx, pool); err != nil {
		return err
	}
	fmt.Fprintf(os.Stdout, "contentmigrate: задания обновлено %d, эталонов заполнено %d, вариантов обновлено %d, версий обновлено %d, вложений обновлено %d\n",
		taskUpdated, referenceFilled, optionsUpdated, versionsUpdated, attachmentsUpdated)

	return nil
}

func loadTasks(ctx context.Context, pool *pgxpool.Pool) ([]taskRow, error) {
	rows, err := pool.Query(ctx, `
SELECT t.id, t.statement_md, COALESCE(t.reference_solution_md, ''), t.answer_spec,
       COALESCE(t.answer_display, ''), COALESCE(tp.title, ''), t.status, t.is_public
FROM content.tasks t
LEFT JOIN content.topics tp ON tp.id = t.topic_id
ORDER BY t.id`)
	if err != nil {
		return nil, fmt.Errorf("прочитать задания: %w", err)
	}
	defer rows.Close()
	var result []taskRow
	for rows.Next() {
		var item taskRow
		if err := rows.Scan(&item.ID, &item.StatementMD, &item.ReferenceMD, &item.AnswerSpec,
			&item.AnswerDisplay, &item.TopicTitle, &item.Status, &item.IsPublic); err != nil {
			return nil, fmt.Errorf("прочитать задание: %w", err)
		}
		result = append(result, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("прочитать задания: %w", err)
	}

	return result, nil
}

func migrateTaskOptions(ctx context.Context, pool *pgxpool.Pool, store storage.Store, client *http.Client) (int, error) {
	rows, err := pool.Query(ctx, `
SELECT o.id, o.content_md, COALESCE(tp.title, '')
FROM content.task_options o
JOIN content.tasks t ON t.id = o.task_id
LEFT JOIN content.topics tp ON tp.id = t.topic_id
ORDER BY o.id`)
	if err != nil {
		return 0, fmt.Errorf("прочитать варианты ответа: %w", err)
	}
	type optionRow struct {
		id         uuid.UUID
		contentMD  string
		topicTitle string
	}
	var options []optionRow
	for rows.Next() {
		var item optionRow
		if err := rows.Scan(&item.id, &item.contentMD, &item.topicTitle); err != nil {
			rows.Close()
			return 0, fmt.Errorf("прочитать вариант ответа: %w", err)
		}
		options = append(options, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, fmt.Errorf("прочитать варианты ответа: %w", err)
	}
	rows.Close()

	updated := 0
	for _, item := range options {
		contentMD, err := migrateMarkdown(ctx, store, client, item.contentMD, imageAltFallback(item.contentMD, item.topicTitle))
		if err != nil {
			return updated, fmt.Errorf("перенести изображения варианта ответа %s: %w", item.id, err)
		}
		if contentMD == item.contentMD {
			continue
		}
		if _, err := pool.Exec(ctx, `UPDATE content.task_options SET content_md = $2 WHERE id = $1`, item.id, contentMD); err != nil {
			return updated, fmt.Errorf("обновить вариант ответа %s: %w", item.id, err)
		}
		updated++
	}

	return updated, nil
}

func migrateTaskVersions(ctx context.Context, pool *pgxpool.Pool, store storage.Store, client *http.Client) (int, error) {
	rows, err := pool.Query(ctx, `
SELECT v.id, v.statement_md, COALESCE(v.reference_solution_md, ''), COALESCE(tp.title, '')
FROM content.task_versions v
JOIN content.tasks t ON t.id = v.task_id
LEFT JOIN content.topics tp ON tp.id = t.topic_id
ORDER BY v.id`)
	if err != nil {
		return 0, fmt.Errorf("прочитать версии заданий: %w", err)
	}
	type versionRow struct {
		id          uuid.UUID
		statementMD string
		referenceMD string
		topicTitle  string
	}
	var versions []versionRow
	for rows.Next() {
		var item versionRow
		if err := rows.Scan(&item.id, &item.statementMD, &item.referenceMD, &item.topicTitle); err != nil {
			rows.Close()
			return 0, fmt.Errorf("прочитать версию задания: %w", err)
		}
		versions = append(versions, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, fmt.Errorf("прочитать версии заданий: %w", err)
	}
	rows.Close()

	updated := 0
	for _, item := range versions {
		statementMD, err := migrateMarkdown(ctx, store, client, item.statementMD, imageAltFallback(item.statementMD, item.topicTitle))
		if err != nil {
			return updated, fmt.Errorf("перенести изображения версии %s: %w", item.id, err)
		}
		referenceMD := item.referenceMD
		if strings.TrimSpace(referenceMD) != "" {
			referenceMD, err = migrateMarkdown(ctx, store, client, referenceMD, "Изображение к эталонному решению")
			if err != nil {
				return updated, fmt.Errorf("перенести изображения эталона версии %s: %w", item.id, err)
			}
		}
		if statementMD == item.statementMD && referenceMD == item.referenceMD {
			continue
		}
		if _, err := pool.Exec(ctx,
			`UPDATE content.task_versions SET statement_md = $2, reference_solution_md = $3 WHERE id = $1`,
			item.id, statementMD, referenceMD,
		); err != nil {
			return updated, fmt.Errorf("обновить версию %s: %w", item.id, err)
		}
		updated++
	}

	return updated, nil
}

func migrateAttachments(ctx context.Context, pool *pgxpool.Pool, store storage.Store, client *http.Client) (int, error) {
	rows, err := pool.Query(ctx, `
SELECT a.id, a.storage_key, COALESCE(a.url, ''), COALESCE(a.alt, ''),
       t.statement_md, COALESCE(tp.title, '')
FROM content.task_attachments a
JOIN content.tasks t ON t.id = a.task_id
LEFT JOIN content.topics tp ON tp.id = t.topic_id
ORDER BY a.id`)
	if err != nil {
		return 0, fmt.Errorf("прочитать вложения заданий: %w", err)
	}
	var attachments []attachmentRow
	for rows.Next() {
		var item attachmentRow
		if err := rows.Scan(&item.ID, &item.StorageKey, &item.URL, &item.Alt, &item.Statement, &item.TopicTitle); err != nil {
			rows.Close()
			return 0, fmt.Errorf("прочитать вложение задания: %w", err)
		}
		attachments = append(attachments, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, fmt.Errorf("прочитать вложения заданий: %w", err)
	}
	rows.Close()

	updated := 0
	for _, item := range attachments {
		key := strings.TrimSpace(item.StorageKey)
		localURL := strings.TrimSpace(item.URL)
		if localURL == "" && storage.ValidImageKey(key) {
			localURL = "/media/" + key
		}
		if !content.IsLocalImageURL(localURL) {
			mirrored, err := content.MirrorImage(ctx, store, client, localURL)
			if err != nil {
				return updated, fmt.Errorf("перенести вложение %s: %w", item.ID, err)
			}
			localURL = mirrored
		}
		if newKey, ok := strings.CutPrefix(localURL, "/media/"); ok {
			key = newKey
		}
		alt := strings.TrimSpace(item.Alt)
		if alt == "" {
			alt = imageAltFallback(item.Statement, item.TopicTitle)
		}
		if key == item.StorageKey && localURL == item.URL && alt == item.Alt {
			continue
		}
		if _, err := pool.Exec(ctx,
			`UPDATE content.task_attachments SET storage_key = $2, url = $3, alt = $4 WHERE id = $1`,
			item.ID, key, localURL, alt,
		); err != nil {
			return updated, fmt.Errorf("обновить вложение %s: %w", item.ID, err)
		}
		updated++
	}

	return updated, nil
}

func migrateMarkdown(ctx context.Context, store storage.Store, client *http.Client, markdown, fallbackAlt string) (string, error) {
	filled := fillEmptyImageAlt(markdown, fallbackAlt)
	return content.RewriteMarkdownImages(ctx, store, client, filled, "statement_md")
}

func fillEmptyImageAlt(markdown, fallbackAlt string) string {
	fallbackAlt = strings.TrimSpace(fallbackAlt)
	if fallbackAlt == "" {
		fallbackAlt = "Изображение к заданию"
	}
	return markdownImagePattern.ReplaceAllStringFunc(markdown, func(match string) string {
		parts := markdownImagePattern.FindStringSubmatch(match)
		if len(parts) != 3 || strings.TrimSpace(parts[1]) != "" {
			return match
		}
		return "![" + fallbackAlt + "](" + parts[2] + ")"
	})
}

func imageAltFallback(statement, topicTitle string) string {
	lower := strings.ToLower(statement)
	switch {
	case strings.Contains(lower, "график"):
		return "Графики к заданию"
	case strings.Contains(lower, "треугольник"), strings.Contains(lower, "окружност"),
		strings.Contains(lower, "параллелограмм"), strings.Contains(lower, "трапец"):
		return "Геометрический рисунок к заданию"
	case strings.Contains(lower, "рисун"):
		return "Рисунок к условию задания"
	}
	if title := strings.TrimSpace(topicTitle); title != "" {
		return "Рисунок к заданию по теме «" + title + "»"
	}

	return "Изображение к условию задания"
}

func shortAnswerKind(spec json.RawMessage) bool {
	var payload struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(spec, &payload); err != nil {
		return false
	}

	return payload.Kind != "" && payload.Kind != "extended"
}

func referenceSolutionForTask(spec json.RawMessage, answerDisplay, topicTitle string) string {
	if !shortAnswerKind(spec) {
		return ""
	}
	answer := strings.TrimSpace(answerDisplay)
	if answer == "" {
		var payload struct {
			Accepted []string `json:"accepted"`
		}
		if err := json.Unmarshal(spec, &payload); err == nil && len(payload.Accepted) > 0 {
			answer = strings.TrimSpace(payload.Accepted[0])
		}
	}
	if answer == "" {
		return ""
	}
	var out strings.Builder
	out.WriteString("## Эталонное решение\n\n")
	out.WriteString("Правильный ответ: **" + answer + "**.\n")
	if title := strings.TrimSpace(topicTitle); title != "" {
		out.WriteString("\nТема: " + title + ".\n")
	}
	out.WriteString("\nПроверьте вычисления по условию задания и сравните полученный ответ с эталоном.\n")

	return out.String()
}

func verify(ctx context.Context, pool *pgxpool.Pool) error {
	checks := []struct {
		name  string
		query string
	}{
		{
			name:  "вложения с внешним URL или пустым alt",
			query: `SELECT count(*) FROM content.task_attachments WHERE COALESCE(url, '') NOT LIKE '/media/%' OR COALESCE(btrim(alt), '') = ''`,
		},
		{
			name: "опубликованные задания с коротким ответом без эталона",
			query: `SELECT count(*) FROM content.tasks WHERE status = 'published' AND is_public
  AND COALESCE(answer_spec->>'kind', '') <> 'extended'
  AND COALESCE(btrim(reference_solution_md), '') = ''`,
		},
		{
			name: "внешние Markdown-изображения в заданиях",
			query: `SELECT count(*) FROM content.tasks
WHERE statement_md ~* '!\[[^]]*\]\([[:space:]]*https?://'
   OR COALESCE(reference_solution_md, '') ~* '!\[[^]]*\]\([[:space:]]*https?://'`,
		},
		{
			name: "пустой alt у Markdown-изображений в заданиях",
			query: `SELECT count(*) FROM content.tasks
WHERE statement_md ~ '!\[[[:space:]]*\]\('
   OR COALESCE(reference_solution_md, '') ~ '!\[[[:space:]]*\]\('`,
		},
		{
			name: "внешние или без alt изображения в вариантах и версиях",
			query: `SELECT
  (SELECT count(*) FROM content.task_options WHERE content_md ~* '!\[[^]]*\]\([[:space:]]*https?://' OR content_md ~ '!\[[[:space:]]*\]\(')
+ (SELECT count(*) FROM content.task_versions WHERE statement_md ~* '!\[[^]]*\]\([[:space:]]*https?://' OR COALESCE(reference_solution_md, '') ~* '!\[[^]]*\]\([[:space:]]*https?://' OR statement_md ~ '!\[[[:space:]]*\]\(')`,
		},
	}
	for _, check := range checks {
		var count int
		if err := pool.QueryRow(ctx, check.query).Scan(&count); err != nil {
			return fmt.Errorf("проверить %s: %w", check.name, err)
		}
		if count > 0 {
			return errors.New("после миграции остались проблемы: " + check.name + fmt.Sprintf(" (%d)", count))
		}
	}

	return nil
}
