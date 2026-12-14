package render

import (
	"context"
	"strings"
)

// DefaultBrand — название продукта, если BRAND_NAME не задан.
const DefaultBrand = "Верно"

// Chrome содержит общие данные каркаса страницы.
type Chrome struct {
	Brand string
}

// SiteViewer описывает вошедшего пользователя для верхнего меню сайта.
type SiteViewer struct {
	SignedIn bool
	Label    string
}

// LinkLabel возвращает подпись ссылки на аккаунт: email пользователя или «Аккаунт».
func (v SiteViewer) LinkLabel() string {
	label := strings.TrimSpace(v.Label)
	if label == "" {
		return "Аккаунт"
	}

	return label
}

type siteViewerKey struct{}

// WithSiteViewer кладёт данные меню в контекст рендера страницы.
func WithSiteViewer(ctx context.Context, viewer SiteViewer) context.Context {
	return context.WithValue(ctx, siteViewerKey{}, viewer)
}

// SiteViewerFrom читает данные меню из контекста рендера.
func SiteViewerFrom(ctx context.Context) SiteViewer {
	viewer, ok := ctx.Value(siteViewerKey{}).(SiteViewer)
	if !ok {
		return SiteViewer{}
	}

	return viewer
}

// BrandName возвращает название продукта без пустых значений.
func (c Chrome) BrandName() string {
	brand := strings.TrimSpace(c.Brand)
	if brand == "" {
		return DefaultBrand
	}

	return brand
}

// DocumentTitle собирает заголовок вкладки из названия страницы и бренда.
func DocumentTitle(title, brand string) string {
	title = strings.TrimSpace(title)
	brand = strings.TrimSpace(brand)
	switch {
	case title == "":
		return brand
	case brand == "" || title == brand:
		return title
	default:
		return title + " — " + brand
	}
}
