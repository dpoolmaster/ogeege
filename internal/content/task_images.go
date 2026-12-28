package content

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"oge-ege/internal/shared/storage"
)

// SetImageStore подключает объектное хранилище для локального копирования
// внешних изображений при импорте заданий.
func (s *Service) SetImageStore(store storage.Store) {
	s.imageStore = store
}

func (s *Service) imageHTTPClient() *http.Client {
	if s.imageClient != nil {
		return s.imageClient
	}

	return &http.Client{Timeout: 15 * time.Second}
}

// IsLocalImageURL сообщает, что адрес изображения локальный и разрешён CSP:
// /media/... с корректным ключом или /drawings/<uuid>.svg.
func IsLocalImageURL(rawURL string) bool {
	rawURL = strings.TrimSpace(rawURL)
	if key, ok := strings.CutPrefix(rawURL, "/media/"); ok {
		return storage.ValidImageKey(key)
	}

	return validDrawingURL(rawURL)
}

// RewriteMarkdownImages проверяет Markdown-изображения: alt обязателен,
// внешние http(s)-адреса скачиваются в хранилище и заменяются на /media/...,
// локальные адреса сохраняются. Ошибка привязывается к полю формы field.
func RewriteMarkdownImages(
	ctx context.Context, store storage.Store, client *http.Client, markdown, field string,
) (string, error) {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	type imageMatch struct {
		start, end int
		alt        string
		url        string
	}
	var matches []imageMatch
	for offset := 0; offset+1 < len(markdown); {
		rel := strings.Index(markdown[offset:], "![")
		if rel < 0 {
			break
		}
		start := offset + rel
		altEnd := start + 2
		foundAlt := false
		for altEnd < len(markdown) {
			if markdown[altEnd] == '\\' {
				altEnd += 2
				continue
			}
			if markdown[altEnd] == '\n' || markdown[altEnd] == '\r' {
				break
			}
			if markdown[altEnd] == ']' {
				foundAlt = true
				break
			}
			altEnd++
		}
		if !foundAlt || altEnd+1 >= len(markdown) || markdown[altEnd+1] != '(' {
			offset = start + 2
			continue
		}
		urlStart := altEnd + 2
		urlEnd := urlStart
		for urlEnd < len(markdown) && markdown[urlEnd] != ')' && markdown[urlEnd] != '\n' && markdown[urlEnd] != '\r' {
			urlEnd++
		}
		if urlEnd >= len(markdown) || markdown[urlEnd] != ')' {
			offset = start + 2
			continue
		}
		matches = append(matches, imageMatch{
			start: start,
			end:   urlEnd + 1,
			alt:   strings.TrimSpace(unescapeImageAlt(markdown[start+2 : altEnd])),
			url:   strings.TrimSpace(markdown[urlStart:urlEnd]),
		})
		offset = urlEnd + 1
	}
	if len(matches) == 0 {
		return markdown, nil
	}

	var out strings.Builder
	cursor := 0
	changed := false
	for _, match := range matches {
		if match.alt == "" {
			return "", invalid(field, "описание изображения (alt) обязательно")
		}
		localURL := match.url
		if !IsLocalImageURL(localURL) {
			if !isHTTPSourceURL(localURL) {
				return "", invalid(field, fmt.Sprintf("адрес изображения %q не поддерживается", shortenURL(localURL)))
			}
			var err error
			localURL, err = MirrorImage(ctx, store, client, localURL)
			if err != nil {
				return "", invalid(field, err.Error())
			}
			changed = true
		}
		if localURL != match.url {
			out.WriteString(markdown[cursor:match.start])
			fmt.Fprintf(&out, "![%s](%s)", match.alt, localURL)
			cursor = match.end
		}
	}
	if !changed {
		return markdown, nil
	}
	out.WriteString(markdown[cursor:])

	return out.String(), nil
}

func isHTTPSourceURL(rawURL string) bool {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Host == "" {
		return false
	}

	return parsed.Scheme == "http" || parsed.Scheme == "https"
}

// MirrorImage скачивает внешнее изображение в локальное хранилище и
// возвращает локальный адрес /media/<key>.
func MirrorImage(ctx context.Context, store storage.Store, client *http.Client, rawURL string) (string, error) {
	rawURL = strings.TrimSpace(rawURL)
	if !isHTTPSourceURL(rawURL) {
		return "", fmt.Errorf("адрес изображения %q не поддерживается", shortenURL(rawURL))
	}
	if store == nil {
		return "", fmt.Errorf("хранилище изображений недоступно для загрузки внешнего изображения")
	}
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", fmt.Errorf("скачать изображение %s: %w", shortenURL(rawURL), err)
	}
	if parsed, err := url.Parse(rawURL); err == nil && parsed.Host != "" {
		request.Header.Set("Referer", parsed.Scheme+"://"+parsed.Host+"/")
	}
	request.Header.Set("Accept", "image/*")
	response, err := client.Do(request)
	if err != nil {
		return "", fmt.Errorf("скачать изображение %s: %w", shortenURL(rawURL), err)
	}
	defer func() {
		_ = response.Body.Close()
	}()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return "", fmt.Errorf("скачать изображение %s: источник вернул код %d", shortenURL(rawURL), response.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, storage.MaxImageBytes+1))
	if err != nil {
		return "", fmt.Errorf("скачать изображение %s: %w", shortenURL(rawURL), err)
	}
	if int64(len(raw)) > storage.MaxImageBytes {
		return "", fmt.Errorf("изображение %s превышает %d байт", shortenURL(rawURL), storage.MaxImageBytes)
	}
	header := raw
	if len(header) > 512 {
		header = header[:512]
	}
	contentType, err := storage.DetectImageType(header)
	if err != nil {
		return "", fmt.Errorf("проверить изображение %s: %w", shortenURL(rawURL), err)
	}
	if err := storage.ValidateImage(contentType, int64(len(raw))); err != nil {
		return "", fmt.Errorf("проверить изображение %s: %w", shortenURL(rawURL), err)
	}
	ownerID := uuid.NewSHA1(uuid.NameSpaceURL, []byte(rawURL))
	fileID := uuid.NewSHA1(uuid.NameSpaceURL, []byte(rawURL+"\x00"+contentType))
	key, err := storage.ImageKeyFor(ownerID, fileID, contentType)
	if err != nil {
		return "", err
	}
	if err := store.Put(ctx, key, contentType, bytes.NewReader(raw), int64(len(raw))); err != nil {
		return "", fmt.Errorf("сохранить изображение %s: %w", shortenURL(rawURL), err)
	}

	return "/media/" + key, nil
}
