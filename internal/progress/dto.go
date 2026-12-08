package progress

// OverviewResponse — JSON-контракт GET /api/progress.
//
// Повторяет Overview, чтобы контракт API можно было менять независимо от
// внутренней модели экрана.
type OverviewResponse = Overview

// ForecastResponse — JSON-контракт GET /api/progress/forecast.
type ForecastResponse = ForecastView
