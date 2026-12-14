package config

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/ilyakaznacheev/cleanenv"
	"github.com/joho/godotenv"
)

// Config содержит все настройки приложения, прочитанные при старте.
type Config struct {
	App       AppConfig
	HTTP      HTTPConfig
	DB        DBConfig
	Log       LogConfig
	SMTP      SMTPConfig
	S3        S3Config
	RateLimit RateLimitConfig
	AI        AIConfig
	Review    ReviewConfig
	Import    ImportConfig
	Backup    BackupConfig
	Billing   BillingConfig
	Metrics   MetricsConfig
	Notify    NotifyConfig
	MPost     MPostConfig
}

// MPostConfig содержит настройки запуска MetaPost для инструмента рисунков.
type MPostConfig struct {
	Path    string
	Timeout time.Duration
}

// MetricsConfig содержит настройки служебного маршрута Prometheus.
type MetricsConfig struct {
	Enabled bool
	Token   string
}

// NotifyConfig содержит настройки фоновых напоминаний о сессиях.
type NotifyConfig struct {
	ReminderHour     int
	ReminderInterval time.Duration
}

// BillingConfig содержит настройки платежей через YooKassa.
type BillingConfig struct {
	Enabled   bool
	Provider  string
	ShopID    string
	SecretKey string
	ReturnURL string
	TestMode  bool
	Timeout   time.Duration
}

// Допустимые значения провайдера платежей.
const (
	BillingProviderYooKassa = "yookassa"
	BillingProviderOffline  = "offline"
)

// AIConfig содержит настройки AI-провайдера и маршрутизации черновиков.
type AIConfig struct {
	Enabled               bool
	BaseURL               string
	APIKey                string
	Model                 string
	Timeout               time.Duration
	MaxRetries            int
	Temperature           float64
	MaxTokens             int
	DailyBudget           float64
	ConfidenceAutoApprove float64
	ConfidenceHuman       float64
	AuditShare            float64
	CostPer1KTokens       float64
}

// ReviewConfig содержит настройки очереди ручной проверки.
type ReviewConfig struct {
	SLAHours int
}

// ImportConfig содержит настройки источников и фоновой обработки импорта.
type ImportConfig struct {
	FipiBaseURL    string
	OgeBaseURL     string
	SdamgiaBaseURL string
	UserAgent      string
	WorkerInterval time.Duration
}

// BackupConfig содержит настройки резервного копирования базы данных.
type BackupConfig struct {
	Dir            string
	PgDumpPath     string
	Timeout        time.Duration
	WorkerInterval time.Duration
}

// AppConfig содержит общие настройки приложения.
type AppConfig struct {
	Env           string
	BaseURL       string
	SessionSecret string
	MigrationsDir string
	BrandName     string
}

// HTTPConfig содержит настройки HTTP-сервера.
type HTTPConfig struct {
	Addr            string
	ReadTimeout     time.Duration
	WriteTimeout    time.Duration
	ShutdownTimeout time.Duration
	MaxBodyBytes    int64
}

// DBConfig содержит настройки подключения к PostgreSQL.
type DBConfig struct {
	URL      string
	MinConns int32
	MaxConns int32
}

// LogConfig содержит настройки логирования.
type LogConfig struct {
	Level string
}

// SMTPConfig содержит настройки отправки писем.
type SMTPConfig struct {
	Host     string
	Port     int
	User     string
	Password string
	From     string
	TLS      bool
}

// S3Config содержит настройки объектного хранилища.
type S3Config struct {
	Endpoint  string
	Bucket    string
	AccessKey string
	SecretKey string
	Region    string
}

// RateLimitConfig содержит лимиты запросов в минуту.
type RateLimitConfig struct {
	LoginPerMin     int
	APIPerMin       int
	SensitivePerMin int
}

// Load читает конфигурацию из окружения и локального .env и валидирует её.
func Load() (*Config, error) {
	if err := loadDotEnv(); err != nil {
		return nil, err
	}

	return loadFromEnv()
}

func loadFromEnv() (*Config, error) {
	var raw rawConfig
	if err := cleanenv.ReadEnv(&raw); err != nil {
		return nil, fmt.Errorf("прочитать переменные окружения: %w", err)
	}

	return parseConfig(&raw)
}

// LoadDatabaseURL читает только DATABASE_URL; используется утилитой миграций.
func LoadDatabaseURL() (string, error) {
	if err := loadDotEnv(); err != nil {
		return "", err
	}

	return loadDatabaseURLFromEnv()
}

func loadDatabaseURLFromEnv() (string, error) {
	var raw struct {
		DatabaseURL string `env:"DATABASE_URL"`
	}
	if err := cleanenv.ReadEnv(&raw); err != nil {
		return "", fmt.Errorf("прочитать переменные окружения: %w", err)
	}

	value := strings.TrimSpace(raw.DatabaseURL)
	if value == "" {
		return "", errors.New("переменная DATABASE_URL обязательна")
	}

	return value, nil
}

func loadDotEnv() error {
	info, err := os.Stat(".env")
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("проверить .env: %w", err)
	}
	if info.IsDir() {
		return errors.New(".env должен быть файлом")
	}
	if err := godotenv.Load(".env"); err != nil {
		return fmt.Errorf("загрузить .env: %w", err)
	}

	return nil
}

type rawConfig struct {
	AppEnv                   string `env:"APP_ENV"`
	AppBaseURL               string `env:"APP_BASE_URL"`
	AppSessionSecret         string `env:"SESSION_SECRET"`
	AppMigrationsDir         string `env:"MIGRATIONS_DIR"`
	AppBrandName             string `env:"BRAND_NAME" env-default:"Верно"`
	HTTPAddr                 string `env:"HTTP_ADDR"`
	HTTPReadTimeoutSeconds   string `env:"HTTP_READ_TIMEOUT_SECONDS" env-default:"10"`
	HTTPWriteTimeoutSeconds  string `env:"HTTP_WRITE_TIMEOUT_SECONDS" env-default:"15"`
	HTTPShutdownTimeoutSecs  string `env:"HTTP_SHUTDOWN_TIMEOUT_SECONDS" env-default:"10"`
	HTTPMaxBodyBytes         string `env:"HTTP_MAX_BODY_BYTES" env-default:"1048576"`
	DBURL                    string `env:"DATABASE_URL"`
	DBMaxConns               string `env:"DB_MAX_CONNS"`
	DBMinConns               string `env:"DB_MIN_CONNS"`
	LogLevel                 string `env:"LOG_LEVEL"`
	SMTPHost                 string `env:"SMTP_HOST"`
	SMTPPort                 string `env:"SMTP_PORT"`
	SMTPUser                 string `env:"SMTP_USER"`
	SMTPPassword             string `env:"SMTP_PASSWORD"`
	SMTPFrom                 string `env:"SMTP_FROM"`
	SMTPTLS                  string `env:"SMTP_TLS"`
	S3Endpoint               string `env:"S3_ENDPOINT"`
	S3Bucket                 string `env:"S3_BUCKET"`
	S3AccessKey              string `env:"S3_ACCESS_KEY"`
	S3SecretKey              string `env:"S3_SECRET_KEY"`
	S3Region                 string `env:"S3_REGION"`
	RateLimitLoginPerMin     string `env:"RATE_LIMIT_LOGIN_PER_MIN"`
	RateLimitAPIPerMin       string `env:"RATE_LIMIT_API_PER_MIN"`
	RateLimitSensitivePerMin string `env:"RATE_LIMIT_SENSITIVE_PER_MIN" env-default:"30"`
	MetricsEnabled           string `env:"METRICS_ENABLED" env-default:"false"`
	MetricsToken             string `env:"METRICS_TOKEN"`
	NotifyReminderHour       string `env:"NOTIFY_REMINDER_HOUR" env-default:"18"`
	NotifyReminderInterval   string `env:"NOTIFY_REMINDER_INTERVAL_SECONDS" env-default:"600"`
	AIEnabled                string `env:"AI_ENABLED" env-default:"false"`
	AIBaseURL                string `env:"AI_BASE_URL"`
	AIAPIKey                 string `env:"AI_API_KEY"`
	AIModel                  string `env:"AI_MODEL"`
	AITimeoutSeconds         string `env:"AI_TIMEOUT_SECONDS" env-default:"30"`
	AIMaxRetries             string `env:"AI_MAX_RETRIES" env-default:"2"`
	AITemperature            string `env:"AI_TEMPERATURE" env-default:"0"`
	AIMaxTokens              string `env:"AI_MAX_TOKENS" env-default:"100000"`
	AIDailyBudget            string `env:"AI_DAILY_BUDGET" env-default:"0"`
	AIConfidenceAutoApprove  string `env:"AI_CONFIDENCE_AUTO_APPROVE" env-default:"0.85"`
	AIConfidenceHuman        string `env:"AI_CONFIDENCE_HUMAN" env-default:"0.6"`
	AIAuditShare             string `env:"AI_AUDIT_SHARE" env-default:"0.1"`
	AICostPer1KTokens        string `env:"AI_COST_PER_1K_TOKENS" env-default:"0"`
	ReviewSLAHours           string `env:"REVIEW_SLA_HOURS" env-default:"48"`
	ImportFipiBaseURL        string `env:"IMPORT_FIPI_BASE_URL" env-default:"https://ege.fipi.ru"`
	ImportFipiOgeBaseURL     string `env:"IMPORT_FIPI_OGE_BASE_URL" env-default:"https://oge.fipi.ru"`
	ImportSdamgiaBaseURL     string `env:"IMPORT_SDAMGIA_BASE_URL" env-default:"https://sdamgia.ru"`
	ImportUserAgent          string `env:"IMPORT_USER_AGENT" env-default:"oge-ege-import/1.0"`
	ImportWorkerInterval     string `env:"IMPORT_WORKER_INTERVAL_SECONDS" env-default:"30"`
	BackupDir                string `env:"BACKUP_DIR" env-default:"/var/backups/oge-ege"`
	BackupPgDumpPath         string `env:"BACKUP_PG_DUMP_PATH" env-default:"pg_dump"`
	BackupTimeoutSeconds     string `env:"BACKUP_TIMEOUT_SECONDS" env-default:"3600"`
	BackupWorkerInterval     string `env:"BACKUP_WORKER_INTERVAL_SECONDS" env-default:"30"`
	BillingEnabled           string `env:"BILLING_ENABLED" env-default:"false"`
	BillingProvider          string `env:"BILLING_PROVIDER" env-default:"yookassa"`
	YooKassaShopID           string `env:"YOOKASSA_SHOP_ID"`
	YooKassaSecretKey        string `env:"YOOKASSA_SECRET_KEY"`
	YooKassaReturnURL        string `env:"YOOKASSA_RETURN_URL"`
	YooKassaTestMode         string `env:"YOOKASSA_TEST_MODE" env-default:"true"`
	YooKassaTimeoutSeconds   string `env:"YOOKASSA_TIMEOUT_SECONDS" env-default:"30"`
	MPostPath                string `env:"MPOST_PATH" env-default:"mpost"`
	MPostTimeoutSeconds      string `env:"MPOST_TIMEOUT_SECONDS" env-default:"30"`
}

type validationErrors []string

func (e *validationErrors) addf(format string, args ...any) {
	*e = append(*e, fmt.Sprintf(format, args...))
}

func (e validationErrors) err() error {
	if len(e) == 0 {
		return nil
	}

	return errors.New(strings.Join(e, "; "))
}

func parseConfig(raw *rawConfig) (*Config, error) {
	var errs validationErrors

	appEnv := normalizeEnum(requireString(&errs, "APP_ENV", raw.AppEnv))
	if appEnv != "" && !isOneOf(appEnv, "local", "test", "development", "staging", "production") {
		errs.addf("переменная APP_ENV должна быть одной из: local, test, development, staging, production")
	}

	baseURL := requireString(&errs, "APP_BASE_URL", raw.AppBaseURL)
	if baseURL != "" {
		validateURL(&errs, "APP_BASE_URL", baseURL)
	}

	sessionSecret := requireString(&errs, "SESSION_SECRET", raw.AppSessionSecret)
	migrationsDir := requireString(&errs, "MIGRATIONS_DIR", raw.AppMigrationsDir)
	brandName := optionalString(raw.AppBrandName, "Верно")

	httpAddr := requireString(&errs, "HTTP_ADDR", raw.HTTPAddr)
	readTimeout := parseInt(&errs, "HTTP_READ_TIMEOUT_SECONDS", raw.HTTPReadTimeoutSeconds, 1, 3600)
	writeTimeout := parseInt(&errs, "HTTP_WRITE_TIMEOUT_SECONDS", raw.HTTPWriteTimeoutSeconds, 1, 3600)
	shutdownTimeout := parseInt(&errs, "HTTP_SHUTDOWN_TIMEOUT_SECONDS", raw.HTTPShutdownTimeoutSecs, 1, 3600)
	maxBodyBytes := parseInt64(&errs, "HTTP_MAX_BODY_BYTES", raw.HTTPMaxBodyBytes, 1, 1<<30)

	dbURL := requireString(&errs, "DATABASE_URL", raw.DBURL)
	dbMaxConns := parseRequiredInt(&errs, "DB_MAX_CONNS", raw.DBMaxConns, 1, 10000)
	dbMinConns := parseRequiredInt(&errs, "DB_MIN_CONNS", raw.DBMinConns, 0, 10000)
	if dbMaxConns > 0 && dbMinConns > dbMaxConns {
		errs.addf("переменная DB_MIN_CONNS не может быть больше DB_MAX_CONNS")
	}

	logLevel := normalizeEnum(requireString(&errs, "LOG_LEVEL", raw.LogLevel))
	if logLevel != "" && !isOneOf(logLevel, "debug", "info", "warn", "error") {
		errs.addf("переменная LOG_LEVEL должна быть одной из: debug, info, warn, error")
	}

	smtpHost := requireString(&errs, "SMTP_HOST", raw.SMTPHost)
	smtpPort := parseRequiredInt(&errs, "SMTP_PORT", raw.SMTPPort, 1, 65535)
	smtpFrom := requireString(&errs, "SMTP_FROM", raw.SMTPFrom)
	smtpTLS := parseRequiredBool(&errs, "SMTP_TLS", raw.SMTPTLS)

	s3Endpoint := requireString(&errs, "S3_ENDPOINT", raw.S3Endpoint)
	if s3Endpoint != "" {
		validateURL(&errs, "S3_ENDPOINT", s3Endpoint)
	}
	s3Bucket := requireString(&errs, "S3_BUCKET", raw.S3Bucket)
	s3AccessKey := requireString(&errs, "S3_ACCESS_KEY", raw.S3AccessKey)
	s3SecretKey := requireString(&errs, "S3_SECRET_KEY", raw.S3SecretKey)
	s3Region := requireString(&errs, "S3_REGION", raw.S3Region)

	rateLimitLogin := parseRequiredInt(&errs, "RATE_LIMIT_LOGIN_PER_MIN", raw.RateLimitLoginPerMin, 1, 100000)
	rateLimitAPI := parseRequiredInt(&errs, "RATE_LIMIT_API_PER_MIN", raw.RateLimitAPIPerMin, 1, 100000)
	rateLimitSensitive := parseInt(&errs, "RATE_LIMIT_SENSITIVE_PER_MIN", raw.RateLimitSensitivePerMin, 1, 100000)
	metricsEnabled := parseBool(&errs, "METRICS_ENABLED", raw.MetricsEnabled)
	metricsToken := strings.TrimSpace(raw.MetricsToken)
	if metricsEnabled && appEnv == "production" && metricsToken == "" {
		errs.addf("переменная METRICS_TOKEN обязательна при METRICS_ENABLED=true в production")
	}
	notifyReminderHour := parseInt(&errs, "NOTIFY_REMINDER_HOUR", raw.NotifyReminderHour, 0, 23)
	notifyReminderInterval := parseInt(&errs, "NOTIFY_REMINDER_INTERVAL_SECONDS", raw.NotifyReminderInterval, 1, 86400)

	aiEnabled := parseBool(&errs, "AI_ENABLED", raw.AIEnabled)
	aiBaseURL := optionalString(raw.AIBaseURL, "")
	aiAPIKey := optionalString(raw.AIAPIKey, "")
	aiModel := optionalString(raw.AIModel, "")
	if aiEnabled {
		aiBaseURL = requireString(&errs, "AI_BASE_URL", raw.AIBaseURL)
		aiAPIKey = requireString(&errs, "AI_API_KEY", raw.AIAPIKey)
		aiModel = requireString(&errs, "AI_MODEL", raw.AIModel)
		if aiBaseURL != "" {
			validateURL(&errs, "AI_BASE_URL", aiBaseURL)
		}
	}
	aiTimeout := parseInt(&errs, "AI_TIMEOUT_SECONDS", raw.AITimeoutSeconds, 1, 600)
	aiMaxRetries := parseInt(&errs, "AI_MAX_RETRIES", raw.AIMaxRetries, 0, 5)
	aiTemperature := parseFloat(&errs, "AI_TEMPERATURE", raw.AITemperature, 0, 2)
	aiMaxTokens := parseInt(&errs, "AI_MAX_TOKENS", raw.AIMaxTokens, 1, 100000)
	aiDailyBudget := parseFloat(&errs, "AI_DAILY_BUDGET", raw.AIDailyBudget, 0, 1e9)
	aiConfidenceAuto := parseFloat(&errs, "AI_CONFIDENCE_AUTO_APPROVE", raw.AIConfidenceAutoApprove, 0, 1)
	aiConfidenceHuman := parseFloat(&errs, "AI_CONFIDENCE_HUMAN", raw.AIConfidenceHuman, 0, 1)
	if aiConfidenceHuman > aiConfidenceAuto {
		errs.addf("переменная AI_CONFIDENCE_HUMAN не может быть больше AI_CONFIDENCE_AUTO_APPROVE")
	}
	aiAuditShare := parseFloat(&errs, "AI_AUDIT_SHARE", raw.AIAuditShare, 0, 1)
	aiCostPer1K := parseFloat(&errs, "AI_COST_PER_1K_TOKENS", raw.AICostPer1KTokens, 0, 1e9)
	reviewSLAHours := parseInt(&errs, "REVIEW_SLA_HOURS", raw.ReviewSLAHours, 1, 8760)
	importFipiBaseURL := optionalString(raw.ImportFipiBaseURL, "https://ege.fipi.ru")
	importFipiOgeBaseURL := optionalString(raw.ImportFipiOgeBaseURL, "https://oge.fipi.ru")
	importSdamgiaBaseURL := optionalString(raw.ImportSdamgiaBaseURL, "https://sdamgia.ru")
	importUserAgent := optionalString(raw.ImportUserAgent, "oge-ege-import/1.0")
	importWorkerInterval := parseInt(&errs, "IMPORT_WORKER_INTERVAL_SECONDS", raw.ImportWorkerInterval, 1, 3600)
	if importFipiBaseURL != "" {
		validateURL(&errs, "IMPORT_FIPI_BASE_URL", importFipiBaseURL)
	}
	if importFipiOgeBaseURL != "" {
		validateURL(&errs, "IMPORT_FIPI_OGE_BASE_URL", importFipiOgeBaseURL)
	}
	if importSdamgiaBaseURL != "" {
		validateURL(&errs, "IMPORT_SDAMGIA_BASE_URL", importSdamgiaBaseURL)
	}
	backupDir := optionalString(raw.BackupDir, "/var/backups/oge-ege")
	backupPgDumpPath := optionalString(raw.BackupPgDumpPath, "pg_dump")
	backupTimeout := parseInt(&errs, "BACKUP_TIMEOUT_SECONDS", raw.BackupTimeoutSeconds, 1, 86400)
	backupWorkerInterval := parseInt(&errs, "BACKUP_WORKER_INTERVAL_SECONDS", raw.BackupWorkerInterval, 1, 3600)
	billingEnabled := parseBool(&errs, "BILLING_ENABLED", raw.BillingEnabled)
	billingProvider := normalizeEnum(optionalString(raw.BillingProvider, BillingProviderYooKassa))
	if !isOneOf(billingProvider, BillingProviderYooKassa, BillingProviderOffline) {
		errs.addf("переменная BILLING_PROVIDER должна быть одной из: %s, %s",
			BillingProviderYooKassa, BillingProviderOffline)
	}
	if billingProvider == BillingProviderOffline && !billingEnabled {
		errs.addf("провайдер BILLING_PROVIDER=%s требует BILLING_ENABLED=true", BillingProviderOffline)
	}
	yooKassaShopID := optionalString(raw.YooKassaShopID, "")
	yooKassaSecretKey := optionalString(raw.YooKassaSecretKey, "")
	yooKassaReturnURL := optionalString(raw.YooKassaReturnURL, "")
	if billingEnabled && billingProvider != BillingProviderOffline {
		yooKassaShopID = requireString(&errs, "YOOKASSA_SHOP_ID", raw.YooKassaShopID)
		yooKassaSecretKey = requireString(&errs, "YOOKASSA_SECRET_KEY", raw.YooKassaSecretKey)
		yooKassaReturnURL = requireString(&errs, "YOOKASSA_RETURN_URL", raw.YooKassaReturnURL)
	}
	if yooKassaReturnURL != "" {
		validateURL(&errs, "YOOKASSA_RETURN_URL", yooKassaReturnURL)
	}
	yooKassaTestMode := parseBool(&errs, "YOOKASSA_TEST_MODE", raw.YooKassaTestMode)
	if billingProvider == BillingProviderYooKassa {
		checkSecretKeyMode(&errs, yooKassaSecretKey, yooKassaTestMode)
	}
	if appEnv == "production" {
		if billingProvider == BillingProviderOffline {
			errs.addf("провайдер BILLING_PROVIDER=%s запрещён в production", BillingProviderOffline)
		}
		if isTestSecretKey(yooKassaSecretKey) {
			errs.addf("тестовый YOOKASSA_SECRET_KEY запрещён в production")
		}
	}
	yooKassaTimeout := parseInt(&errs, "YOOKASSA_TIMEOUT_SECONDS", raw.YooKassaTimeoutSeconds, 1, 600)
	mpostPath := optionalString(raw.MPostPath, "mpost")
	mpostTimeout := parseInt(&errs, "MPOST_TIMEOUT_SECONDS", raw.MPostTimeoutSeconds, 1, 600)

	if err := errs.err(); err != nil {
		return nil, fmt.Errorf("некорректная конфигурация: %w", err)
	}

	return &Config{
		App: AppConfig{
			Env:           appEnv,
			BaseURL:       baseURL,
			SessionSecret: sessionSecret,
			MigrationsDir: migrationsDir,
			BrandName:     brandName,
		},
		HTTP: HTTPConfig{
			Addr:            httpAddr,
			ReadTimeout:     time.Duration(readTimeout) * time.Second,
			WriteTimeout:    time.Duration(writeTimeout) * time.Second,
			ShutdownTimeout: time.Duration(shutdownTimeout) * time.Second,
			MaxBodyBytes:    maxBodyBytes,
		},
		DB: DBConfig{
			URL:      dbURL,
			MinConns: int32(dbMinConns),
			MaxConns: int32(dbMaxConns),
		},
		Log: LogConfig{
			Level: logLevel,
		},
		SMTP: SMTPConfig{
			Host:     smtpHost,
			Port:     smtpPort,
			User:     raw.SMTPUser,
			Password: raw.SMTPPassword,
			From:     smtpFrom,
			TLS:      smtpTLS,
		},
		S3: S3Config{
			Endpoint:  s3Endpoint,
			Bucket:    s3Bucket,
			AccessKey: s3AccessKey,
			SecretKey: s3SecretKey,
			Region:    s3Region,
		},
		RateLimit: RateLimitConfig{
			LoginPerMin:     rateLimitLogin,
			APIPerMin:       rateLimitAPI,
			SensitivePerMin: rateLimitSensitive,
		},
		AI: AIConfig{
			Enabled:               aiEnabled,
			BaseURL:               aiBaseURL,
			APIKey:                aiAPIKey,
			Model:                 aiModel,
			Timeout:               time.Duration(aiTimeout) * time.Second,
			MaxRetries:            aiMaxRetries,
			Temperature:           aiTemperature,
			MaxTokens:             aiMaxTokens,
			DailyBudget:           aiDailyBudget,
			ConfidenceAutoApprove: aiConfidenceAuto,
			ConfidenceHuman:       aiConfidenceHuman,
			AuditShare:            aiAuditShare,
			CostPer1KTokens:       aiCostPer1K,
		},
		Review: ReviewConfig{
			SLAHours: reviewSLAHours,
		},
		Import: ImportConfig{
			FipiBaseURL:    importFipiBaseURL,
			OgeBaseURL:     importFipiOgeBaseURL,
			SdamgiaBaseURL: importSdamgiaBaseURL,
			UserAgent:      importUserAgent,
			WorkerInterval: time.Duration(importWorkerInterval) * time.Second,
		},
		Backup: BackupConfig{
			Dir:            backupDir,
			PgDumpPath:     backupPgDumpPath,
			Timeout:        time.Duration(backupTimeout) * time.Second,
			WorkerInterval: time.Duration(backupWorkerInterval) * time.Second,
		},
		Billing: BillingConfig{
			Enabled:   billingEnabled,
			Provider:  billingProvider,
			ShopID:    yooKassaShopID,
			SecretKey: yooKassaSecretKey,
			ReturnURL: yooKassaReturnURL,
			TestMode:  yooKassaTestMode,
			Timeout:   time.Duration(yooKassaTimeout) * time.Second,
		},
		Metrics: MetricsConfig{
			Enabled: metricsEnabled,
			Token:   metricsToken,
		},
		Notify: NotifyConfig{
			ReminderHour:     notifyReminderHour,
			ReminderInterval: time.Duration(notifyReminderInterval) * time.Second,
		},
		MPost: MPostConfig{
			Path:    mpostPath,
			Timeout: time.Duration(mpostTimeout) * time.Second,
		},
	}, nil
}

func requireString(errs *validationErrors, name, value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		errs.addf("переменная %s обязательна", name)
	}

	return value
}

func optionalString(value, fallback string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}

	return value
}

func parseRequiredInt(errs *validationErrors, name, value string, min, max int) int {
	if strings.TrimSpace(value) == "" {
		errs.addf("переменная %s обязательна", name)
		return 0
	}

	return parseInt(errs, name, value, min, max)
}

func parseInt(errs *validationErrors, name, value string, min, max int) int {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}

	parsed, err := strconv.Atoi(value)
	if err != nil {
		errs.addf("переменная %s должна быть целым числом, получено %q", name, value)
		return 0
	}
	if parsed < min || parsed > max {
		errs.addf("переменная %s должна быть в диапазоне от %d до %d, получено %d", name, min, max, parsed)
		return 0
	}

	return parsed
}

func parseFloat(errs *validationErrors, name, value string, min, max float64) float64 {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}

	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil {
		errs.addf("переменная %s должна быть числом, получено %q", name, value)
		return 0
	}
	if parsed < min || parsed > max {
		errs.addf("переменная %s должна быть в диапазоне от %g до %g, получено %g", name, min, max, parsed)
		return 0
	}

	return parsed
}

func parseInt64(errs *validationErrors, name, value string, min, max int64) int64 {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}

	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		errs.addf("переменная %s должна быть целым числом, получено %q", name, value)
		return 0
	}
	if parsed < min || parsed > max {
		errs.addf("переменная %s должна быть в диапазоне от %d до %d, получено %d", name, min, max, parsed)
		return 0
	}

	return parsed
}

func parseRequiredBool(errs *validationErrors, name, value string) bool {
	if strings.TrimSpace(value) == "" {
		errs.addf("переменная %s обязательна", name)
		return false
	}

	return parseBool(errs, name, value)
}

func parseBool(errs *validationErrors, name, value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}

	parsed, err := strconv.ParseBool(value)
	if err != nil {
		errs.addf("переменная %s должна быть true или false, получено %q", name, value)
		return false
	}

	return parsed
}

func validateURL(errs *validationErrors, name, value string) {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		errs.addf("переменная %s должна быть абсолютным URL с http или https", name)
	}
}

func normalizeEnum(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

// yookassaTestKeyPrefix — префикс секретного ключа тестового магазина YooKassa.
const yookassaTestKeyPrefix = "test_"

// isTestSecretKey сообщает, принадлежит ли ключ тестовому магазину YooKassa.
// Проверка терпима к смене формата: сравнивается только начало строки, а пустой
// ключ тестовым не считается.
func isTestSecretKey(key string) bool {
	return strings.HasPrefix(strings.TrimSpace(key), yookassaTestKeyPrefix)
}

// checkSecretKeyMode сверяет режим с префиксом секретного ключа.
// Префикс — единственный признак магазина: точка API у тестового и боевого
// магазина общая.
func checkSecretKeyMode(errs *validationErrors, secretKey string, testMode bool) {
	secretKey = strings.TrimSpace(secretKey)
	if secretKey == "" {
		return
	}
	if isTestSecretKey(secretKey) == testMode {
		return
	}
	if testMode {
		errs.addf("боевой секретный ключ указан при YOOKASSA_TEST_MODE=true")
		return
	}
	errs.addf("тестовый секретный ключ указан при YOOKASSA_TEST_MODE=false")
}

func isOneOf(value string, allowed ...string) bool {
	for _, item := range allowed {
		if value == item {
			return true
		}
	}

	return false
}
