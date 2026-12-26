package config

import (
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func TestLoadFromEnv(t *testing.T) {
	tests := []struct {
		name        string
		override    map[string]string
		wantErr     bool
		errContains []string
		check       func(t *testing.T, cfg *Config)
	}{
		{
			name:     "полная конфигурация",
			override: nil,
			check: func(t *testing.T, cfg *Config) {
				t.Helper()
				if cfg.App.Env != "local" {
					t.Fatalf("APP_ENV = %q", cfg.App.Env)
				}
				if cfg.DB.MaxConns != 20 || cfg.DB.MinConns != 2 {
					t.Fatalf("размеры пула = %d/%d", cfg.DB.MaxConns, cfg.DB.MinConns)
				}
				if cfg.HTTP.ReadTimeout.String() != "10s" {
					t.Fatalf("HTTP_READ_TIMEOUT = %s", cfg.HTTP.ReadTimeout)
				}
				if cfg.SMTP.TLS {
					t.Fatal("SMTP_TLS должен быть false")
				}
				if cfg.RateLimit.LoginPerMin != 10 || cfg.RateLimit.APIPerMin != 120 || cfg.RateLimit.SensitivePerMin != 30 {
					t.Fatalf("лимиты = %d/%d/%d", cfg.RateLimit.LoginPerMin, cfg.RateLimit.APIPerMin, cfg.RateLimit.SensitivePerMin)
				}
				if cfg.Metrics.Enabled || cfg.Metrics.Token != "" {
					t.Fatalf("метрики по умолчанию выключены, получено %+v", cfg.Metrics)
				}
				if cfg.Notify.ReminderHour != 18 || cfg.Notify.ReminderInterval.String() != "10m0s" {
					t.Fatalf("напоминания по умолчанию = %d/%s", cfg.Notify.ReminderHour, cfg.Notify.ReminderInterval)
				}
				if cfg.App.BrandName != "Верно" {
					t.Fatalf("BRAND_NAME = %q", cfg.App.BrandName)
				}
				if cfg.Backup.Dir != "/var/backups/oge-ege" {
					t.Fatalf("BACKUP_DIR = %q", cfg.Backup.Dir)
				}
				if cfg.Backup.PgDumpPath != "pg_dump" {
					t.Fatalf("BACKUP_PG_DUMP_PATH = %q", cfg.Backup.PgDumpPath)
				}
				if cfg.Backup.Timeout.String() != "1h0m0s" {
					t.Fatalf("BACKUP_TIMEOUT = %s", cfg.Backup.Timeout)
				}
				if cfg.Backup.WorkerInterval.String() != "30s" {
					t.Fatalf("BACKUP_WORKER_INTERVAL = %s", cfg.Backup.WorkerInterval)
				}
				if cfg.MPost.Path != "mpost" || cfg.MPost.Timeout.String() != "30s" {
					t.Fatalf("MPOST = %q/%s", cfg.MPost.Path, cfg.MPost.Timeout)
				}
				if cfg.Chrome.Path != "chromium" || cfg.Chrome.Timeout.String() != "15s" {
					t.Fatalf("CHROME = %q/%s", cfg.Chrome.Path, cfg.Chrome.Timeout)
				}
			},
		},
		{
			name:     "свои настройки резервного копирования",
			override: map[string]string{"BACKUP_DIR": "/tmp/backups", "BACKUP_PG_DUMP_PATH": "/usr/bin/pg_dump", "BACKUP_TIMEOUT_SECONDS": "120", "BACKUP_WORKER_INTERVAL_SECONDS": "5"},
			check: func(t *testing.T, cfg *Config) {
				t.Helper()
				if cfg.Backup.Dir != "/tmp/backups" || cfg.Backup.PgDumpPath != "/usr/bin/pg_dump" {
					t.Fatalf("настройки пути = %q/%q", cfg.Backup.Dir, cfg.Backup.PgDumpPath)
				}
				if cfg.Backup.Timeout.String() != "2m0s" || cfg.Backup.WorkerInterval.String() != "5s" {
					t.Fatalf("таймауты = %s/%s", cfg.Backup.Timeout, cfg.Backup.WorkerInterval)
				}
			},
		},
		{
			name:     "своё название продукта",
			override: map[string]string{"BRAND_NAME": "Экзамен"},
			check: func(t *testing.T, cfg *Config) {
				t.Helper()
				if cfg.App.BrandName != "Экзамен" {
					t.Fatalf("BRAND_NAME = %q", cfg.App.BrandName)
				}
			},
		},
		{
			name:        "отсутствует RATE_LIMIT_LOGIN_PER_MIN",
			override:    map[string]string{"RATE_LIMIT_LOGIN_PER_MIN": ""},
			wantErr:     true,
			errContains: []string{"RATE_LIMIT_LOGIN_PER_MIN", "обязательна"},
		},
		{
			name:        "нечисловой RATE_LIMIT_API_PER_MIN",
			override:    map[string]string{"RATE_LIMIT_API_PER_MIN": "many"},
			wantErr:     true,
			errContains: []string{"RATE_LIMIT_API_PER_MIN", "целым числом"},
		},
		{
			name:        "нулевой RATE_LIMIT_SENSITIVE_PER_MIN",
			override:    map[string]string{"RATE_LIMIT_SENSITIVE_PER_MIN": "0"},
			wantErr:     true,
			errContains: []string{"RATE_LIMIT_SENSITIVE_PER_MIN", "диапазоне"},
		},
		{
			name:     "свои настройки метрик и напоминаний",
			override: map[string]string{"METRICS_ENABLED": "true", "METRICS_TOKEN": "secret", "NOTIFY_REMINDER_HOUR": "9", "NOTIFY_REMINDER_INTERVAL_SECONDS": "120", "RATE_LIMIT_SENSITIVE_PER_MIN": "5"},
			check: func(t *testing.T, cfg *Config) {
				t.Helper()
				if !cfg.Metrics.Enabled || cfg.Metrics.Token != "secret" {
					t.Fatalf("метрики = %+v", cfg.Metrics)
				}
				if cfg.Notify.ReminderHour != 9 || cfg.Notify.ReminderInterval.String() != "2m0s" {
					t.Fatalf("напоминания = %d/%s", cfg.Notify.ReminderHour, cfg.Notify.ReminderInterval)
				}
				if cfg.RateLimit.SensitivePerMin != 5 {
					t.Fatalf("чувствительный лимит = %d", cfg.RateLimit.SensitivePerMin)
				}
			},
		},
		{
			name:        "некорректный METRICS_ENABLED",
			override:    map[string]string{"METRICS_ENABLED": "on"},
			wantErr:     true,
			errContains: []string{"METRICS_ENABLED", "true или false"},
		},
		{
			name:        "час напоминания вне диапазона",
			override:    map[string]string{"NOTIFY_REMINDER_HOUR": "24"},
			wantErr:     true,
			errContains: []string{"NOTIFY_REMINDER_HOUR", "диапазоне"},
		},
		{
			name:        "нулевой интервал напоминаний",
			override:    map[string]string{"NOTIFY_REMINDER_INTERVAL_SECONDS": "0"},
			wantErr:     true,
			errContains: []string{"NOTIFY_REMINDER_INTERVAL_SECONDS", "диапазоне"},
		},
		{
			name:        "production метрики без токена",
			override:    map[string]string{"APP_ENV": "production", "METRICS_ENABLED": "true", "METRICS_TOKEN": ""},
			wantErr:     true,
			errContains: []string{"METRICS_TOKEN", "production"},
		},
		{
			name:     "production метрики с токеном",
			override: map[string]string{"APP_ENV": "production", "METRICS_ENABLED": "true", "METRICS_TOKEN": "secret"},
			check: func(t *testing.T, cfg *Config) {
				t.Helper()
				if !cfg.Metrics.Enabled || cfg.Metrics.Token != "secret" {
					t.Fatalf("метрики = %+v", cfg.Metrics)
				}
			},
		},
		{
			name:        "нулевой RATE_LIMIT_LOGIN_PER_MIN",
			override:    map[string]string{"RATE_LIMIT_LOGIN_PER_MIN": "0"},
			wantErr:     true,
			errContains: []string{"RATE_LIMIT_LOGIN_PER_MIN", "диапазоне"},
		},
		{
			name:        "отсутствует DATABASE_URL",
			override:    map[string]string{"DATABASE_URL": ""},
			wantErr:     true,
			errContains: []string{"DATABASE_URL", "обязательна"},
		},
		{
			name:        "отсутствует DB_MAX_CONNS",
			override:    map[string]string{"DB_MAX_CONNS": ""},
			wantErr:     true,
			errContains: []string{"DB_MAX_CONNS", "обязательна"},
		},
		{
			name:        "отсутствует SMTP_PORT",
			override:    map[string]string{"SMTP_PORT": ""},
			wantErr:     true,
			errContains: []string{"SMTP_PORT", "обязательна"},
		},
		{
			name:        "нечисловой DB_MAX_CONNS",
			override:    map[string]string{"DB_MAX_CONNS": "many"},
			wantErr:     true,
			errContains: []string{"DB_MAX_CONNS", "целым числом"},
		},
		{
			name:        "DB_MIN_CONNS больше DB_MAX_CONNS",
			override:    map[string]string{"DB_MIN_CONNS": "30"},
			wantErr:     true,
			errContains: []string{"DB_MIN_CONNS", "DB_MAX_CONNS"},
		},
		{
			name:        "некорректный APP_BASE_URL",
			override:    map[string]string{"APP_BASE_URL": "localhost:8080"},
			wantErr:     true,
			errContains: []string{"APP_BASE_URL", "URL"},
		},
		{
			name:        "некорректный LOG_LEVEL",
			override:    map[string]string{"LOG_LEVEL": "verbose"},
			wantErr:     true,
			errContains: []string{"LOG_LEVEL", "debug"},
		},
		{
			name:        "некорректный SMTP_TLS",
			override:    map[string]string{"SMTP_TLS": "yes"},
			wantErr:     true,
			errContains: []string{"SMTP_TLS", "true или false"},
		},
		{
			name:        "нечисловой BACKUP_TIMEOUT_SECONDS",
			override:    map[string]string{"BACKUP_TIMEOUT_SECONDS": "long"},
			wantErr:     true,
			errContains: []string{"BACKUP_TIMEOUT_SECONDS", "целым числом"},
		},
		{
			name:        "нулевой BACKUP_WORKER_INTERVAL_SECONDS",
			override:    map[string]string{"BACKUP_WORKER_INTERVAL_SECONDS": "0"},
			wantErr:     true,
			errContains: []string{"BACKUP_WORKER_INTERVAL_SECONDS", "диапазоне"},
		},
		{
			name:     "платежи выключены без ключей",
			override: map[string]string{"BILLING_ENABLED": "false"},
			check: func(t *testing.T, cfg *Config) {
				t.Helper()
				if cfg.Billing.Enabled {
					t.Fatal("BILLING_ENABLED должен быть false")
				}
				if !cfg.Billing.TestMode {
					t.Fatal("YOOKASSA_TEST_MODE по умолчанию должен быть true")
				}
				if cfg.Billing.Provider != BillingProviderYooKassa {
					t.Fatalf("BILLING_PROVIDER по умолчанию = %q", cfg.Billing.Provider)
				}
			},
		},
		{
			name:        "неизвестный провайдер",
			override:    map[string]string{"BILLING_PROVIDER": "stripe"},
			wantErr:     true,
			errContains: []string{"BILLING_PROVIDER", BillingProviderYooKassa, BillingProviderOffline},
		},
		{
			name: "офлайн без ключей ЮKassa",
			override: map[string]string{
				"BILLING_ENABLED":  "true",
				"BILLING_PROVIDER": "offline",
			},
			check: func(t *testing.T, cfg *Config) {
				t.Helper()
				if cfg.Billing.Provider != BillingProviderOffline {
					t.Fatalf("BILLING_PROVIDER = %q", cfg.Billing.Provider)
				}
				if cfg.Billing.ShopID != "" || cfg.Billing.SecretKey != "" || cfg.Billing.ReturnURL != "" {
					t.Fatalf("ключи ЮKassa должны оставаться пустыми: %+v", cfg.Billing)
				}
			},
		},
		{
			name:        "офлайн при выключенных платежах",
			override:    map[string]string{"BILLING_ENABLED": "false", "BILLING_PROVIDER": "offline"},
			wantErr:     true,
			errContains: []string{"BILLING_PROVIDER", "offline", "BILLING_ENABLED"},
		},
		{
			name:        "платежи включены без ключей",
			override:    map[string]string{"BILLING_ENABLED": "true"},
			wantErr:     true,
			errContains: []string{"YOOKASSA_SHOP_ID", "YOOKASSA_SECRET_KEY", "YOOKASSA_RETURN_URL"},
		},
		{
			name: "платежи включены с ключами",
			override: map[string]string{
				"BILLING_ENABLED":     "true",
				"YOOKASSA_SHOP_ID":    "123456",
				"YOOKASSA_SECRET_KEY": "test_secret",
				"YOOKASSA_RETURN_URL": "https://example.ru/app/billing/history",
			},
			check: func(t *testing.T, cfg *Config) {
				t.Helper()
				if !cfg.Billing.Enabled || cfg.Billing.ShopID != "123456" {
					t.Fatalf("настройки платежей = %+v", cfg.Billing)
				}
				if cfg.Billing.Timeout.String() != "30s" {
					t.Fatalf("таймаут = %s", cfg.Billing.Timeout)
				}
			},
		},
		{
			name: "тестовый ключ и тестовый режим",
			override: map[string]string{
				"BILLING_ENABLED":     "true",
				"YOOKASSA_SHOP_ID":    "123456",
				"YOOKASSA_SECRET_KEY": "test_secret",
				"YOOKASSA_RETURN_URL": "https://example.ru/app/billing/history",
				"YOOKASSA_TEST_MODE":  "true",
			},
			check: func(t *testing.T, cfg *Config) {
				t.Helper()
				if !cfg.Billing.TestMode {
					t.Fatal("тестовый режим должен остаться включённым")
				}
			},
		},
		{
			name: "тестовый ключ при выключенном тестовом режиме",
			override: map[string]string{
				"BILLING_ENABLED":     "true",
				"YOOKASSA_SHOP_ID":    "123456",
				"YOOKASSA_SECRET_KEY": "test_secret",
				"YOOKASSA_RETURN_URL": "https://example.ru/app/billing/history",
				"YOOKASSA_TEST_MODE":  "false",
			},
			wantErr:     true,
			errContains: []string{"тестовый секретный ключ", "YOOKASSA_TEST_MODE=false"},
		},
		{
			name: "боевой ключ при включённом тестовом режиме",
			override: map[string]string{
				"BILLING_ENABLED":     "true",
				"YOOKASSA_SHOP_ID":    "123456",
				"YOOKASSA_SECRET_KEY": "live_secret",
				"YOOKASSA_RETURN_URL": "https://example.ru/app/billing/history",
				"YOOKASSA_TEST_MODE":  "true",
			},
			wantErr:     true,
			errContains: []string{"боевой секретный ключ", "YOOKASSA_TEST_MODE=true"},
		},
		{
			name: "тестовый магазин в production",
			override: map[string]string{
				"APP_ENV":             "production",
				"BILLING_ENABLED":     "true",
				"YOOKASSA_SHOP_ID":    "123456",
				"YOOKASSA_SECRET_KEY": "test_secret",
				"YOOKASSA_RETURN_URL": "https://example.ru/app/billing/history",
				"YOOKASSA_TEST_MODE":  "true",
			},
			wantErr:     true,
			errContains: []string{"тестовый YOOKASSA_SECRET_KEY", "production"},
		},
		{
			name:        "офлайн-провайдер в production",
			override:    map[string]string{"APP_ENV": "production", "BILLING_ENABLED": "true", "BILLING_PROVIDER": "offline"},
			wantErr:     true,
			errContains: []string{"BILLING_PROVIDER", "offline", "production"},
		},
		{
			name: "некорректный YOOKASSA_RETURN_URL",
			override: map[string]string{
				"BILLING_ENABLED":     "true",
				"YOOKASSA_SHOP_ID":    "123456",
				"YOOKASSA_SECRET_KEY": "test_secret",
				"YOOKASSA_RETURN_URL": "not-a-url",
			},
			wantErr:     true,
			errContains: []string{"YOOKASSA_RETURN_URL", "URL"},
		},
		{
			name: "удалённые переменные провайдера AI игнорируются",
			override: map[string]string{
				"AI_ENABLED":            "true",
				"AI_BASE_URL":           "not-a-url",
				"AI_API_KEY":            "",
				"AI_MODEL":              "",
				"AI_TEMPERATURE":        "99",
				"AI_MAX_TOKENS":         "0",
				"AI_COST_PER_1K_TOKENS": "-1",
			},
			check: func(t *testing.T, cfg *Config) {
				t.Helper()
				if !cfg.AI.Enabled {
					t.Fatal("AI_ENABLED должен читаться")
				}
				if cfg.AI.Timeout.String() != "30s" || cfg.AI.MaxRetries != 2 {
					t.Fatalf("глобальные настройки AI = %s/%d", cfg.AI.Timeout, cfg.AI.MaxRetries)
				}
			},
		},
		{
			name:     "свои настройки MetaPost",
			override: map[string]string{"MPOST_PATH": "/usr/local/bin/mpost", "MPOST_TIMEOUT_SECONDS": "45"},
			check: func(t *testing.T, cfg *Config) {
				t.Helper()
				if cfg.MPost.Path != "/usr/local/bin/mpost" || cfg.MPost.Timeout.String() != "45s" {
					t.Fatalf("MPOST = %q/%s", cfg.MPost.Path, cfg.MPost.Timeout)
				}
			},
		},
		{
			name:        "нечисловой MPOST_TIMEOUT_SECONDS",
			override:    map[string]string{"MPOST_TIMEOUT_SECONDS": "long"},
			wantErr:     true,
			errContains: []string{"MPOST_TIMEOUT_SECONDS", "целым числом"},
		},
		{
			name:        "нулевой MPOST_TIMEOUT_SECONDS",
			override:    map[string]string{"MPOST_TIMEOUT_SECONDS": "0"},
			wantErr:     true,
			errContains: []string{"MPOST_TIMEOUT_SECONDS", "диапазоне"},
		},
		{
			name:     "свои настройки Chrome",
			override: map[string]string{"CHROME_PATH": "/usr/bin/chromium-browser", "CHROME_TIMEOUT_SECONDS": "20"},
			check: func(t *testing.T, cfg *Config) {
				t.Helper()
				if cfg.Chrome.Path != "/usr/bin/chromium-browser" || cfg.Chrome.Timeout.String() != "20s" {
					t.Fatalf("CHROME = %q/%s", cfg.Chrome.Path, cfg.Chrome.Timeout)
				}
			},
		},
		{
			name:        "нечисловой CHROME_TIMEOUT_SECONDS",
			override:    map[string]string{"CHROME_TIMEOUT_SECONDS": "long"},
			wantErr:     true,
			errContains: []string{"CHROME_TIMEOUT_SECONDS", "целым числом"},
		},
		{
			name:        "нулевой CHROME_TIMEOUT_SECONDS",
			override:    map[string]string{"CHROME_TIMEOUT_SECONDS": "0"},
			wantErr:     true,
			errContains: []string{"CHROME_TIMEOUT_SECONDS", "диапазоне"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setFullEnv(t, tt.override)

			cfg, err := loadFromEnv()
			if tt.wantErr {
				if err == nil {
					t.Fatal("ожидалась ошибка")
				}
				for _, want := range tt.errContains {
					if !strings.Contains(err.Error(), want) {
						t.Fatalf("ошибка %q не содержит %q", err.Error(), want)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("неожиданная ошибка: %v", err)
			}
			if tt.check != nil {
				tt.check(t, cfg)
			}
		})
	}
}

func TestEnvExampleContainsAllSettings(t *testing.T) {
	data, err := os.ReadFile("../../../.env.example")
	if err != nil {
		t.Fatalf("прочитать .env.example: %v", err)
	}

	for _, name := range envNames() {
		pattern := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(name) + `=`)
		if !pattern.Match(data) {
			t.Errorf("в .env.example отсутствует %s", name)
		}
	}
}

func TestLoadDatabaseURL(t *testing.T) {
	t.Run("значение задано", func(t *testing.T) {
		t.Setenv("DATABASE_URL", "postgres://user:pass@localhost:5432/db")
		got, err := loadDatabaseURLFromEnv()
		if err != nil {
			t.Fatalf("неожиданная ошибка: %v", err)
		}
		if got != "postgres://user:pass@localhost:5432/db" {
			t.Fatalf("получено %q", got)
		}
	})

	t.Run("значение отсутствует", func(t *testing.T) {
		t.Setenv("DATABASE_URL", "")
		_, err := loadDatabaseURLFromEnv()
		if err == nil {
			t.Fatal("ожидалась ошибка")
		}
		if !strings.Contains(err.Error(), "DATABASE_URL") {
			t.Fatalf("ошибка %q не содержит DATABASE_URL", err.Error())
		}
	})
}

func envNames() []string {
	typ := reflect.TypeOf(rawConfig{})
	names := make([]string, 0, typ.NumField())
	for i := 0; i < typ.NumField(); i++ {
		if name := typ.Field(i).Tag.Get("env"); name != "" {
			names = append(names, name)
		}
	}

	return names
}

func setFullEnv(t *testing.T, override map[string]string) {
	t.Helper()

	values := map[string]string{
		"APP_ENV":                          "local",
		"APP_BASE_URL":                     "http://localhost:8080",
		"SESSION_SECRET":                   "test-session-secret",
		"MIGRATIONS_DIR":                   "migrations",
		"HTTP_ADDR":                        ":8080",
		"HTTP_READ_TIMEOUT_SECONDS":        "10",
		"HTTP_WRITE_TIMEOUT_SECONDS":       "15",
		"HTTP_SHUTDOWN_TIMEOUT_SECONDS":    "10",
		"HTTP_MAX_BODY_BYTES":              "1048576",
		"DATABASE_URL":                     "postgres://user:pass@localhost:5432/db",
		"DB_MAX_CONNS":                     "20",
		"DB_MIN_CONNS":                     "2",
		"LOG_LEVEL":                        "info",
		"SMTP_HOST":                        "localhost",
		"SMTP_PORT":                        "1025",
		"SMTP_USER":                        "",
		"SMTP_PASSWORD":                    "",
		"SMTP_FROM":                        "no-reply@example.ru",
		"SMTP_TLS":                         "false",
		"S3_ENDPOINT":                      "http://localhost:9000",
		"S3_BUCKET":                        "oge-ege",
		"S3_ACCESS_KEY":                    "minio",
		"S3_SECRET_KEY":                    "minio123",
		"S3_REGION":                        "us-east-1",
		"RATE_LIMIT_LOGIN_PER_MIN":         "10",
		"RATE_LIMIT_API_PER_MIN":           "120",
		"RATE_LIMIT_SENSITIVE_PER_MIN":     "30",
		"METRICS_ENABLED":                  "false",
		"METRICS_TOKEN":                    "",
		"NOTIFY_REMINDER_HOUR":             "18",
		"NOTIFY_REMINDER_INTERVAL_SECONDS": "600",
		"BRAND_NAME":                       "Верно",
		"BILLING_ENABLED":                  "false",
		"BILLING_PROVIDER":                 BillingProviderYooKassa,
	}

	for name, value := range values {
		t.Setenv(name, value)
	}
	for name, value := range override {
		t.Setenv(name, value)
	}
}
