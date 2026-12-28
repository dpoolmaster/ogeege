package fipi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"oge-ege/internal/content"
	"oge-ege/internal/shared/storage"
)

const maxImportImageBytes = storage.MaxImageBytes

// ImagePersister сохраняет изображения условия и возвращает их локальные адреса.
type ImagePersister interface {
	Persist(ctx context.Context, sourceURL string, images []content.ImportImage) ([]content.ImportImage, error)
}

// StorageImagePersister скачивает изображения источника и кладёт их в объектное хранилище.
type StorageImagePersister struct {
	client *Client
	store  storage.Store
}

// NewStorageImagePersister создаёт сохранитель изображений импорта.
func NewStorageImagePersister(client *Client, store storage.Store) *StorageImagePersister {
	return &StorageImagePersister{client: client, store: store}
}

// Persist скачивает изображения и заменяет их адреса на локальные.
func (p *StorageImagePersister) Persist(ctx context.Context, sourceURL string, images []content.ImportImage) ([]content.ImportImage, error) {
	result := make([]content.ImportImage, len(images))
	for index, image := range images {
		if strings.TrimSpace(image.Alt) == "" {
			return nil, fmt.Errorf("описание изображения (alt) обязательно для %s", image.URL)
		}
		if !allowedImageURL(image.URL, sourceURL) {
			return nil, fmt.Errorf("недопустимый адрес изображения %q", image.URL)
		}
		raw, err := p.client.GetImage(ctx, image.URL, sourceURL)
		if err != nil {
			return nil, fmt.Errorf("загрузить изображение %s: %w", image.URL, err)
		}
		contentType, err := storage.DetectImageType(imageHeader(raw))
		if err != nil {
			return nil, fmt.Errorf("проверить изображение %s: %w", image.URL, err)
		}
		if err := storage.ValidateImage(contentType, int64(len(raw))); err != nil {
			return nil, fmt.Errorf("проверить изображение %s: %w", image.URL, err)
		}
		// Ключ детерминирован адресом источника: повторный импорт того же
		// задания не меняет текст условия и не создаёт дубликат.
		ownerID := uuid.NewSHA1(uuid.NameSpaceURL, []byte(image.URL))
		fileID := uuid.NewSHA1(uuid.NameSpaceURL, []byte(image.URL+"\x00"+contentType))
		key, err := storage.ImageKeyFor(ownerID, fileID, contentType)
		if err != nil {
			return nil, fmt.Errorf("построить ключ изображения %s: %w", image.URL, err)
		}
		if err := p.store.Put(ctx, key, contentType, bytes.NewReader(raw), int64(len(raw))); err != nil {
			return nil, fmt.Errorf("сохранить изображение %s: %w", image.URL, err)
		}
		result[index] = content.ImportImage{URL: "/media/" + key, Alt: image.Alt}
	}

	return result, nil
}

// GetImage скачивает изображение с источником в Referer.
func (c *Client) GetImage(ctx context.Context, rawURL, referer string) ([]byte, error) {
	if err := c.acquire(ctx); err != nil {
		return nil, err
	}
	defer c.release()

	var lastErr error
	for attempt := 0; attempt < c.maxAttempts; attempt++ {
		if err := c.wait(ctx, rawURL); err != nil {
			return nil, err
		}
		request, err := c.newRequest(ctx, http.MethodGet, rawURL, nil, "")
		if err != nil {
			return nil, err
		}
		request.Header.Set("Accept", "image/*")
		if referer != "" {
			request.Header.Set("Referer", referer)
		}
		raw, status, err := c.doImageRequest(request)
		if err != nil {
			lastErr = err
		} else {
			switch {
			case status == http.StatusForbidden:
				return nil, fmt.Errorf("источник вернул код %d", status)
			case status == http.StatusTooManyRequests || status >= http.StatusInternalServerError:
				lastErr = fmt.Errorf("%w: код %d", ErrUnavailable, status)
			case status >= http.StatusBadRequest:
				return nil, fmt.Errorf("источник вернул код %d", status)
			default:
				return raw, nil
			}
		}
		if attempt+1 < c.maxAttempts {
			if err := c.sleep(ctx, backoff(attempt)); err != nil {
				return nil, err
			}
		}
	}
	if lastErr == nil {
		lastErr = ErrUnavailable
	}

	return nil, lastErr
}

func (c *Client) doImageRequest(request *http.Request) ([]byte, int, error) {
	response, err := c.http.Do(request)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, 0, err
		}
		return nil, 0, fmt.Errorf("запросить источник: %w", err)
	}
	defer func() {
		_ = response.Body.Close()
	}()

	raw, err := io.ReadAll(io.LimitReader(response.Body, maxImportImageBytes+1))
	if err != nil {
		return nil, response.StatusCode, fmt.Errorf("прочитать ответ источника: %w", err)
	}
	if int64(len(raw)) > maxImportImageBytes {
		return nil, response.StatusCode, fmt.Errorf("изображение превышает %d байт", maxImportImageBytes)
	}

	return raw, response.StatusCode, nil
}

func replaceImageURLs(markdown string, original, stored []content.ImportImage) string {
	for index := range original {
		if index >= len(stored) || stored[index].URL == "" {
			continue
		}
		markdown = strings.ReplaceAll(markdown, original[index].URL, stored[index].URL)
	}

	return markdown
}

func imageHeader(raw []byte) []byte {
	if len(raw) > 512 {
		return raw[:512]
	}

	return raw
}

func allowedImageURL(imageURL, sourceURL string) bool {
	image, err := url.Parse(strings.TrimSpace(imageURL))
	if err != nil || image.Host == "" {
		return false
	}
	if image.Scheme != "http" && image.Scheme != "https" {
		return false
	}
	source, err := url.Parse(strings.TrimSpace(sourceURL))
	if err != nil || source.Host == "" {
		return false
	}
	if strings.EqualFold(image.Host, source.Host) {
		return true
	}

	return strings.HasSuffix(strings.ToLower(image.Hostname()), ".fipi.ru")
}
