package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"oge-ege/internal/admin"
	"oge-ege/internal/ai"
	"oge-ege/internal/auth"
	"oge-ege/internal/billing"
	"oge-ege/internal/billing/offline"
	"oge-ege/internal/billing/yookassa"
	"oge-ege/internal/content"
	"oge-ege/internal/content/fipi"
	"oge-ege/internal/help"
	"oge-ege/internal/learning"
	"oge-ege/internal/maintenance"
	"oge-ege/internal/notify"
	"oge-ege/internal/parent"
	"oge-ege/internal/profile"
	"oge-ege/internal/progress"
	"oge-ege/internal/publicsite"
	"oge-ege/internal/review"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/config"
	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/httpserver"
	"oge-ege/internal/shared/logging"
	"oge-ege/internal/shared/mailer"
	"oge-ege/internal/shared/metrics"
	"oge-ege/internal/shared/render"
	"oge-ege/internal/shared/storage"
	"oge-ege/internal/tools"
	"oge-ege/migrations"
	webadmin "oge-ege/web/admin"
)

const (
	notifyInterval       = 10 * time.Second
	sessionDeadlineCheck = time.Minute
	reviewEscalation     = time.Minute
	reportInterval       = 6 * time.Hour
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "server: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("загрузить конфигурацию: %w", err)
	}

	logger := logging.New(cfg.Log.Level)
	setGinMode(cfg.App.Env)

	pool, err := db.Open(context.Background(), cfg.DB.URL, cfg.DB.MinConns, cfg.DB.MaxConns)
	if err != nil {
		return fmt.Errorf("подключиться к базе данных: %w", err)
	}
	defer pool.Close()

	latestMigration, err := migrations.LatestVersion()
	if err != nil {
		return fmt.Errorf("определить версию миграций: %w", err)
	}

	clk := clock.New()
	txManager := db.NewTxManager(pool)

	mailerSender := mailer.NewSMTP(mailer.Options{
		Host:     cfg.SMTP.Host,
		Port:     cfg.SMTP.Port,
		User:     cfg.SMTP.User,
		Password: cfg.SMTP.Password,
		From:     cfg.SMTP.From,
		TLS:      cfg.SMTP.TLS,
	})

	notifyRepo := notify.NewPgRepository()
	notifyService := notify.NewService(notifyRepo, txManager, mailerSender, clk, logger)
	notifyWorker := notify.NewWorker(notifyService, notifyInterval, logger)

	authRepo := auth.NewPgRepository()
	authService := auth.NewService(authRepo, pool, txManager, notifyService, clk, cfg.App.BaseURL, logger)

	contentRepo := content.NewPgRepository()
	contentService := content.NewService(contentRepo, pool, txManager, clk, nil, logger)

	aiClient := ai.NewClient(ai.ClientOptions{
		Timeout:    cfg.AI.Timeout,
		MaxRetries: cfg.AI.MaxRetries,
	})
	aiService := ai.NewService(ai.NewPgRepository(), pool, txManager, clk, aiClient, cfg.AI, logger)
	contentService.SetAIBudget(aiService)
	contentService.SetKesLoader(fipi.NewKesLoader(
		contentService, cfg.Import.FipiBaseURL, cfg.Import.OgeBaseURL, cfg.Import.UserAgent, logger,
	))
	reviewService := review.NewService(review.NewPgRepository(), pool, txManager, clk, cfg.Review.SLAHours, logger)
	reviewWorker := review.NewWorker(reviewService, reviewEscalation, logger)

	profileRepo := profile.NewPgRepository()
	profileService := profile.NewService(profileRepo, pool, txManager, clk, authService, logger, contentService)
	profileService.SetPIIErasers(notifyService, authService)

	var (
		billingProvider yookassa.Provider
		offlineProvider *offline.Provider
	)
	if cfg.Billing.Enabled {
		switch cfg.Billing.Provider {
		case config.BillingProviderOffline:
			offlineProvider = offline.NewProvider(offline.Options{
				ConfirmationURL: cfg.App.BaseURL + "/app/billing/offline",
			})
			billingProvider = offlineProvider
		default:
			billingProvider = yookassa.NewClient(yookassa.Options{
				ShopID:    cfg.Billing.ShopID,
				SecretKey: cfg.Billing.SecretKey,
				Timeout:   cfg.Billing.Timeout,
			})
		}
	}
	billingService := billing.NewService(billing.Options{
		Repository:   billing.NewPgRepository(),
		DB:           pool,
		Tx:           txManager,
		Clock:        clk,
		Provider:     billingProvider,
		ProviderName: cfg.Billing.Provider,
		Content:      contentService,
		Account:      authService,
		Profile:      profileService,
		Notifier:     notifyService,
		Config:       cfg.Billing,
		Logger:       logger,
	})
	if offlineProvider != nil {
		billingService.SetOfflineController(offlineProvider)
	}

	storageStore, err := storage.NewMinIO(storage.Options{
		Endpoint:  cfg.S3.Endpoint,
		Bucket:    cfg.S3.Bucket,
		AccessKey: cfg.S3.AccessKey,
		SecretKey: cfg.S3.SecretKey,
		Region:    cfg.S3.Region,
	})
	if err != nil {
		return fmt.Errorf("настроить объектное хранилище: %w", err)
	}

	contentService.SetImageStore(storageStore)

	adminRepo := admin.NewPgRepository()
	adminService := admin.NewService(contentService, authService, adminRepo, pool, txManager, clk, logger)
	adminService.SetAccountDeleter(profileService)
	adminService.SetImageStore(storageStore)
	adminHandler := admin.NewHandler(contentService, adminService, storageStore, logger)
	billingService.SetAudit(billingAudit{service: adminService})

	backupRunner := maintenance.NewDumpRunner(maintenance.DumpOptions{
		Dir:         cfg.Backup.Dir,
		PgDumpPath:  cfg.Backup.PgDumpPath,
		DatabaseURL: cfg.DB.URL,
		Timeout:     cfg.Backup.Timeout,
		Logger:      logger,
	})
	filesRunner := maintenance.NewFilesRunner(maintenance.FilesOptions{
		Dir:     cfg.Backup.Dir,
		Source:  storageObjectSource{store: storageStore},
		Timeout: cfg.Backup.Timeout,
		Logger:  logger,
	})
	maintenanceService := maintenance.NewService(maintenance.Options{
		Repository:  maintenance.NewPgRepository(),
		Tx:          txManager,
		DB:          pool,
		Clock:       clk,
		Runner:      backupRunner,
		FilesRunner: filesRunner,
		Audit:       maintenanceAudit{service: adminService},
		Recipients:  authService,
		Notifier:    notifyService,
		Dir:         cfg.Backup.Dir,
		Logger:      logger,
	})
	maintenanceHandler := maintenance.NewHandler(maintenanceService, logger)
	maintenanceWorker := maintenance.NewWorker(maintenanceService, cfg.Backup.WorkerInterval, logger)

	helpService := help.NewService()
	helpHandler := help.NewHandler(helpService)

	csrf := httpserver.NewCSRF(cfg.App.SessionSecret, cfg.App.Env == "production", auth.SessionTokenFromRequest).
		ExemptPaths("/webhooks/yookassa")
	authHandler := auth.NewHandler(authService, csrf, profileService, logger, cfg.App.BrandName)
	profileHandler := profile.NewHandler(profileService, csrf, logger, cfg.App.BrandName)
	notifyHandler := notify.NewHandler(notifyService, csrf, func(c *gin.Context) (uuid.UUID, bool) {
		user, ok := auth.CurrentUser(c)
		if !ok {
			return uuid.Nil, false
		}

		return user.ID, true
	}, logger, cfg.App.BrandName)
	learningService := learning.NewServiceWithProviders(
		learning.NewPgRepository(), pool, txManager, clk, profileService, contentService,
		aiService, reviewService, nil, logger,
	)
	learningService.ConfigureAI(cfg.AI.ConfidenceAutoApprove, cfg.AI.ConfidenceHuman, cfg.AI.AuditShare)
	learningService.EnableNotifications(profileService, authService, notifyService, cfg.Notify.ReminderHour)
	learningService.SetEntitlements(billingService)
	learningService.SetTheoryProvider(theoryProviderAdapter{content: contentService})
	contentService.SetUsageChecker(learningService, profileService)
	contentService.SetBillingUsageChecker(billingService)
	contentService.SetImageUsageChecker(learningService)
	contentService.SetDrawingUsageChecker(learningService)
	toolsService := tools.NewService(tools.Options{
		Repository:   tools.NewPgDrawingRepository(),
		DB:           pool,
		Store:        storageStore,
		AI:           aiService,
		Renderer:     tools.NewMPost(tools.MPostOptions{Path: cfg.MPost.Path, Timeout: cfg.MPost.Timeout}),
		Clock:        clk,
		References:   drawingReferencesAdapter{content: contentService},
		Usages:       drawingUsageAdapter{content: contentService},
		SessionUsage: learningService,
		Logger:       logger,
	})
	adminService.SetIllustrationGenerator(theoryIllustrationAdapter{tools: toolsService})
	adminService.SetDrawingLibrary(theoryIllustrationAdapter{tools: toolsService})
	adminService.SetSVGRasterizer(tools.NewChromium(tools.ChromiumOptions{
		Path: cfg.Chrome.Path, Timeout: cfg.Chrome.Timeout,
	}))
	toolsHandler := tools.NewHandler(toolsService, logger)
	adminService.ConfigureIntegrations(aiService, reviewService, learningService)
	var adminAIUsage admin.AIUsageCounter
	if cfg.AI.Enabled {
		adminAIUsage = aiService
	}
	adminService.SetMetricsProviders(authService, learningService, reviewService, adminAIUsage)
	adminService.SetSessionInspector(learningService)
	adminService.SetTextGenerator(aiService)
	adminService.SetTaskTopicDeterminer(aiService)
	adminService.SetTaskSolutionGenerator(aiService)
	adminService.SetAICatalog(aiService)
	learningHandler := learning.NewHandler(learningService, csrf, logger, cfg.App.BrandName)
	sessionWorker := learning.NewWorker(learningService, sessionDeadlineCheck, logger)
	reminderWorker := learning.NewReminderWorker(learningService, cfg.Notify.ReminderInterval, logger)
	billingService.SetUnlocker(learningService)
	billingHandler := billing.NewHandler(billingService, csrf, logger, cfg.App.BrandName, cfg.Billing.Enabled, cfg.Billing.TestMode)
	if cfg.Billing.Enabled && cfg.Billing.Provider == config.BillingProviderOffline {
		billingHandler.EnableOffline()
	}

	progressService := progress.NewService(
		progress.NewPgRepository(), pool, txManager, clk,
		learningService, contentService, profileService, aiService, authService,
		notifyService, cfg.App.BaseURL, logger,
	)
	contentService.SetForecastUsageChecker(progressService)
	progressService.SetEntitlements(billingService)
	progressHandler := progress.NewHandler(progressService, logger, cfg.App.BrandName)
	progressWorker := progress.NewWorker(progressService, reportInterval, logger)

	parentService := parent.NewService(
		parent.NewPgRepository(), pool, txManager, clk,
		progressService, authService, profileService, notifyService, cfg.App.BaseURL, logger,
	)
	profileService.SetPIIErasers(notifyService, authService, parentService, billingService, toolsService)
	parentService.SetInAppFeed(notifyService)
	parentHandler := parent.NewHandler(parentService, csrf, logger, cfg.App.BrandName)
	parentWorker := parent.NewWorker(parentService, reportInterval, logger)

	importWorker := fipi.NewWorker(contentService, func(job *content.ImportJob) *fipi.Pipeline {
		bankBaseURL := fipi.BankBaseURL(job.Settings.SourceBank, cfg.Import.FipiBaseURL, cfg.Import.OgeBaseURL)
		client := fipi.NewClient(fipi.Options{
			BaseURL:     bankBaseURL,
			UserAgent:   cfg.Import.UserAgent,
			MinInterval: time.Duration(job.Settings.DelayMS) * time.Millisecond,
			MaxAttempts: job.Settings.MaxAttempts,
			Concurrency: job.Settings.Concurrency,
			Timeout:     30 * time.Second,
			Logger:      logger,
		})
		source := fipi.NewSolveClient(client)
		externalClient := fipi.NewClient(fipi.Options{
			BaseURL:     cfg.Import.SdamgiaBaseURL,
			UserAgent:   cfg.Import.UserAgent,
			MinInterval: time.Duration(job.Settings.DelayMS) * time.Millisecond,
			MaxAttempts: job.Settings.MaxAttempts,
			Concurrency: job.Settings.Concurrency,
			Timeout:     30 * time.Second,
			Logger:      logger,
		})

		var positions fipi.PositionResolver
		if job.Settings.SdamgiaURL != "" {
			positionsClient := fipi.NewClient(fipi.Options{
				BaseURL:     job.Settings.SdamgiaURL,
				UserAgent:   cfg.Import.UserAgent,
				MinInterval: time.Duration(job.Settings.DelayMS) * time.Millisecond,
				MaxAttempts: job.Settings.MaxAttempts,
				Concurrency: job.Settings.Concurrency,
				Timeout:     30 * time.Second,
				Logger:      logger,
			})
			positions = fipi.NewSdamgiaResolver(positionsClient, job.Settings.SdamgiaURL)
		}

		return fipi.NewPipeline(fipi.PipelineOptions{
			Store:           contentService,
			Lister:          fipi.NewHTTPLister(client, bankBaseURL),
			Fetcher:         fipi.NewHTTPFetcher(client, bankBaseURL),
			Matcher:         fipi.NewMatcher(contentService),
			Strategy:        fipi.NewStrategy(source, aiService, job.Settings.MaxAttempts),
			Source:          source,
			External:        fipi.NewSdamgiaSource(externalClient, cfg.Import.SdamgiaBaseURL, 3),
			ExternalMatcher: fipi.NewExternalMatcher(0.6),
			Positions:       positions,
			Images:          fipi.NewStorageImagePersister(client, storageStore),
			Clock:           clk,
			Logger:          logger,
		})
	}, cfg.Import.WorkerInterval, logger)

	publicRepo := publicsite.NewPgRepository()
	publicService := publicsite.NewService(
		publicRepo, pool, txManager, clk, contentService, authService, notifyService, logger,
	)
	publicHandler := publicsite.NewHandler(
		publicService,
		csrf,
		publicsite.NewDemoSigner(cfg.App.SessionSecret, publicsite.DemoTTL, clk),
		publicsite.NewCache(60*time.Second, 1000),
		logger,
		cfg.App.Env == "production",
		cfg.App.BaseURL,
		cfg.App.BrandName,
	)

	loginLimiter := httpserver.NewRateLimiter(cfg.RateLimit.LoginPerMin, time.Minute)
	apiLimiter := httpserver.NewRateLimiter(cfg.RateLimit.APIPerMin, time.Minute)
	sensitiveLimiter := httpserver.NewRateLimiter(cfg.RateLimit.SensitivePerMin, time.Minute)
	appMetrics := metrics.New(metrics.Options{
		Logger: logger,
		OutboxPending: func(ctx context.Context) (float64, error) {
			count, err := notifyService.CountPendingOutbox(ctx)
			return float64(count), err
		},
		ReviewPending: func(ctx context.Context) (float64, error) {
			count, err := reviewService.CountPending(ctx)
			return float64(count), err
		},
		AIDailyCost: func(ctx context.Context) (float64, error) {
			if !cfg.AI.Enabled {
				return 0, nil
			}
			usage, err := aiService.Usage(ctx)
			if err != nil {
				return 0, err
			}
			return usage.Cost, nil
		},
		AIDailyBudget: func() float64 { return cfg.AI.DailyBudget },
	})

	router := httpserver.NewRouter(httpserver.Options{
		Env:          cfg.App.Env,
		Logger:       logger,
		MaxBodyBytes: cfg.HTTP.MaxBodyBytes,
		RouteBodyLimits: map[string]int64{
			"/api/admin/tasks/images":          storage.MaxUploadRequestBytes,
			"/api/admin/tasks/:id/attachments": storage.MaxUploadRequestBytes,
			"/api/admin/tools/drawings/manual": storage.MaxUploadRequestBytes,
			"/api/admin/fop/import/preview":    admin.MaxFopImportBytes + (1 << 20),
			"/api/admin/fop/import/apply":      admin.MaxFopImportBytes + (1 << 20),
			"/api/admin/kim-fop-links/preview": admin.MaxKimFopImportBytes + (1 << 20),
			"/api/admin/kim-fop-links/apply":   admin.MaxKimFopImportBytes + (1 << 20),
		},
		RouteWriteLimits: routeWriteLimits(cfg),
		Pinger:           pool,
		MigrationChecker: db.NewMigrationChecker(db.NewPgMigrationStateReader(pool), latestMigration),
		CSRF:             csrf.Middleware(),
		Metrics:          appMetrics.Middleware(),
		Routes: func(router *gin.Engine) {
			registerRoutes(router, cfg, appMetrics, cfg.App.BrandName, authService, authHandler, profileHandler, notifyHandler, learningHandler, progressHandler, parentHandler, billingHandler, adminHandler, maintenanceHandler, helpHandler, toolsHandler, publicHandler, storageStore, loginLimiter, apiLimiter, sensitiveLimiter)
		},
	})

	server := &http.Server{
		Addr:         cfg.HTTP.Addr,
		Handler:      router,
		ReadTimeout:  cfg.HTTP.ReadTimeout,
		WriteTimeout: cfg.HTTP.WriteTimeout,
	}

	workerCtx, stopWorker := context.WithCancel(context.Background())
	defer stopWorker()
	go notifyWorker.Run(workerCtx)
	go sessionWorker.Run(workerCtx)
	go reminderWorker.Run(workerCtx)
	go reviewWorker.Run(workerCtx)
	go importWorker.Run(workerCtx)
	go maintenanceWorker.Run(workerCtx)
	go progressWorker.Run(workerCtx)
	go parentWorker.Run(workerCtx)

	serverErr := make(chan error, 1)
	go func() {
		logger.Info("HTTP-сервер запущен", "addr", cfg.HTTP.Addr, "env", cfg.App.Env)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-serverErr:
		return fmt.Errorf("запустить HTTP-сервер: %w", err)
	case sig := <-stop:
		logger.Info("получен сигнал остановки", "signal", sig.String())
	}

	stopWorker()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.HTTP.ShutdownTimeout)
	defer cancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("остановить HTTP-сервер: %w", err)
	}

	logger.Info("HTTP-сервер остановлен")

	return nil
}

func registerRoutes(
	router *gin.Engine,
	cfg *config.Config,
	appMetrics *metrics.Metrics,
	brand string,
	authService *auth.Service,
	authHandler *auth.Handler,
	profileHandler *profile.Handler,
	notifyHandler *notify.Handler,
	learningHandler *learning.Handler,
	progressHandler *progress.Handler,
	parentHandler *parent.Handler,
	billingHandler *billing.Handler,
	adminHandler *admin.Handler,
	maintenanceHandler *maintenance.Handler,
	helpHandler *help.Handler,
	toolsHandler *tools.Handler,
	publicHandler *publicsite.Handler,
	storageStore storage.Store,
	loginLimiter *httpserver.RateLimiter,
	apiLimiter *httpserver.RateLimiter,
	sensitiveLimiter *httpserver.RateLimiter,
) {
	loginLimit := loginLimiter.Middleware(httpserver.ClientIPKey)
	sensitiveLimit := sensitiveLimiter.Middleware(httpserver.ClientIPKey)

	api := router.Group("/api", apiLimiter.Middleware(httpserver.ClientIPKey))

	router.GET(render.StylesPath(), render.StylesHandler())
	router.GET(render.TrialTimerPath(), render.TrialTimerHandler())
	router.GET(render.FaviconPath(), render.FaviconHandler())
	router.GET("/static/fonts/:file", render.FontsHandler())
	router.GET("/static/pico/:file", render.PicoHandler())
	router.GET("/static/katex/*file", render.KaTeXHandler())
	if cfg.Metrics.Enabled {
		router.GET("/metrics", gin.WrapH(appMetrics.Handler(cfg.Metrics.Token)))
	}

	router.GET("/account", auth.AuthPage(authService), authHandler.ShowAccount)
	router.GET("/logout", auth.AuthPage(authService), authHandler.ShowLogout)
	router.POST("/logout", auth.AuthPage(authService), authHandler.SubmitLogout)

	router.GET("/login", authHandler.ShowLogin)
	router.POST("/login", loginLimit, authHandler.SubmitLogin)
	router.GET("/register", authHandler.ShowRegister)
	router.POST("/register", loginLimit, authHandler.SubmitRegister)
	router.GET("/verify-email", sensitiveLimit, authHandler.ShowVerifyEmail)
	router.POST("/verify-email", sensitiveLimit, authHandler.SubmitVerifyEmail)
	router.POST("/resend-verification", sensitiveLimit, authHandler.SubmitResendVerification)
	router.GET("/password/reset", sensitiveLimit, authHandler.ShowPasswordReset)
	router.POST("/password/reset", sensitiveLimit, authHandler.SubmitPasswordReset)
	router.POST("/password/reset-request", sensitiveLimit, authHandler.SubmitPasswordResetRequest)

	authRoutes := api.Group("/auth")
	authRoutes.POST("/register", loginLimit, authHandler.Register)
	authRoutes.POST("/login", loginLimit, authHandler.Login)
	authRoutes.POST("/verify-email", sensitiveLimit, authHandler.VerifyEmail)
	authRoutes.POST("/resend-verification", sensitiveLimit, authHandler.ResendVerification)
	authRoutes.POST("/password/reset-request", sensitiveLimit, authHandler.RequestPasswordReset)
	authRoutes.POST("/password/reset", sensitiveLimit, authHandler.ResetPassword)

	authRoutes.POST("/logout", auth.Auth(authService), authHandler.Logout)
	authRoutes.POST("/password/change", auth.Auth(authService), sensitiveLimit, authHandler.ChangePassword)

	appPages := router.Group("", auth.AuthPage(authService), auth.RequireRolePage(brand, auth.RoleStudent))
	learningHandler.RegisterHTML(appPages)
	notifyHandler.RegisterHTML(appPages)
	profileHandler.RegisterHTML(appPages)
	progressHandler.RegisterHTML(appPages)
	billingHandler.RegisterHTML(appPages)
	billingHandler.RegisterOfflineHTML(appPages)
	parentHandler.RegisterStudentHTML(appPages, sensitiveLimit)

	parentPages := router.Group("", auth.AuthPage(authService), auth.RequireRolePage(brand, auth.RoleParent))
	parentHandler.RegisterHTML(parentPages, sensitiveLimit)

	router.GET("/parent/invites/:token", auth.OptionalAuth(authService), sensitiveLimit, parentHandler.ShowInvite)

	learningAPI := api.Group("", auth.Auth(authService), auth.RequireRole(auth.RoleStudent))
	learningHandler.RegisterJSON(learningAPI)
	progressHandler.RegisterJSON(learningAPI)
	billingHandler.RegisterJSON(learningAPI)

	parentHandler.RegisterJSON(api.Group("", auth.Auth(authService)), sensitiveLimit)

	me := api.Group("/me", auth.Auth(authService))
	me.GET("", profileHandler.Me)
	me.GET("/profile", profileHandler.GetProfile)
	me.PATCH("/profile", profileHandler.UpdateProfile)
	me.GET("/goals", profileHandler.GetGoals)
	me.PUT("/goals", profileHandler.SaveGoals)
	me.GET("/settings", profileHandler.GetSettings)
	me.PATCH("/settings", profileHandler.UpdateSettings)
	me.POST("/delete-request", profileHandler.DeleteRequest)

	adminGroup := api.Group("/admin", auth.Auth(authService), auth.RequireRole(auth.RoleMethodist, auth.RoleAdmin))
	adminHandler.Register(adminGroup)
	toolsHandler.Register(adminGroup)
	adminOnly := adminGroup.Group("", auth.RequireRole(auth.RoleAdmin))
	adminHandler.RegisterAdminOnly(adminOnly, sensitiveLimit)
	billingHandler.RegisterAdmin(adminOnly)
	maintenanceHandler.Register(adminOnly)

	helpGroup := api.Group("", auth.Auth(authService), auth.RequireRole(auth.RoleMethodist, auth.RoleAdmin))
	helpHandler.Register(helpGroup)

	router.GET("/media/*key", apiLimiter.Middleware(httpserver.ClientIPKey), storage.MediaHandler(storageStore))
	toolsHandler.RegisterPublic(router)
	billingHandler.RegisterWebhook(router)
	adminPages := router.Group("/admin", auth.AuthPage(authService), auth.RequireRolePage(brand, auth.RoleMethodist, auth.RoleAdmin))
	adminPages.GET("", webadmin.Handler())
	adminPages.GET("/*path", webadmin.Handler())

	publicGroup := router.Group("", auth.OptionalAuth(authService))
	publicHandler.Register(publicGroup, apiLimiter)
}

func setGinMode(env string) {
	switch env {
	case "local", "development":
		gin.SetMode(gin.DebugMode)
	case "test":
		gin.SetMode(gin.TestMode)
	default:
		gin.SetMode(gin.ReleaseMode)
	}
}

type maintenanceAudit struct {
	service *admin.Service
}

func (a maintenanceAudit) RecordAudit(ctx context.Context, actor maintenance.Actor, action, entity string, entityID *uuid.UUID, before, after any) error {
	return a.service.RecordAudit(
		ctx,
		admin.Actor{ID: actor.ID, Role: auth.Role(actor.Role), IP: actor.IP},
		action,
		entity,
		entityID,
		before,
		after,
	)
}

type storageObjectSource struct {
	store *storage.MinIO
}

type billingAudit struct {
	service *admin.Service
}

// theoryProviderAdapter связывает опубликованную теорию content с learning,
// не позволяя учебному модулю обращаться к таблицам content.
type theoryProviderAdapter struct {
	content *content.Service
}

// GetPublishedTheory возвращает действующую опубликованную теорию темы.
func (a theoryProviderAdapter) GetPublishedTheory(ctx context.Context, topicID uuid.UUID) (*learning.TheoryMaterial, error) {
	published, err := a.content.GetPublishedTheory(ctx, topicID)
	if err != nil {
		if errors.Is(err, content.ErrNotFound) {
			return nil, learning.ErrNotFound
		}
		return nil, err
	}
	ancestors := make([]learning.TheoryAncestor, 0, len(published.Ancestors))
	for _, ancestor := range published.Ancestors {
		ancestors = append(ancestors, learning.TheoryAncestor{
			ID: ancestor.ID, Title: ancestor.Title, NodeType: string(ancestor.NodeType),
		})
	}

	return &learning.TheoryMaterial{
		TopicID:     published.Topic.ID,
		TopicTitle:  published.Topic.Title,
		TopicExamID: published.Topic.ExamID,
		ContentMD:   published.Theory.ContentMD,
		Version:     published.Theory.Version,
		Ancestors:   ancestors,
	}, nil
}

// ListPublishedTheory возвращает каталог опубликованной теории трека.
func (a theoryProviderAdapter) ListPublishedTheory(ctx context.Context, examID, examYearID uuid.UUID) ([]learning.TheoryGroup, error) {
	groups, err := a.content.ListPublishedTheory(ctx, examID, examYearID)
	if err != nil {
		return nil, err
	}
	result := make([]learning.TheoryGroup, 0, len(groups))
	for _, group := range groups {
		entries := make([]learning.TheoryCatalogEntry, 0, len(group.Entries))
		for _, entry := range group.Entries {
			ancestors := make([]learning.TheoryAncestor, 0, len(entry.Ancestors))
			for _, ancestor := range entry.Ancestors {
				ancestors = append(ancestors, learning.TheoryAncestor{
					ID: ancestor.ID, Title: ancestor.Title, NodeType: string(ancestor.NodeType),
				})
			}
			mapped := learning.TheoryCatalogEntry{
				TopicID: entry.TopicID, TopicTitle: entry.TopicTitle, TopicCode: entry.TopicCode,
				NodeType: string(entry.NodeType), Ancestors: ancestors, KimNumber: entry.KimNumber,
			}
			if entry.KimNumberID != nil {
				kimID := *entry.KimNumberID
				mapped.KimNumberID = &kimID
			}
			entries = append(entries, mapped)
		}
		mappedGroup := learning.TheoryGroup{KimNumber: group.KimNumber, Entries: entries}
		if group.KimNumberID != nil {
			kimID := *group.KimNumberID
			mappedGroup.KimNumberID = &kimID
		}
		result = append(result, mappedGroup)
	}

	return result, nil
}

// TopicsWithPublishedTheory возвращает учебные единицы трека с опубликованной теорией.
func (a theoryProviderAdapter) TopicsWithPublishedTheory(ctx context.Context, examID uuid.UUID) (map[uuid.UUID]bool, error) {
	return a.content.TopicsWithPublishedTheory(ctx, examID)
}

// drawingReferencesAdapter переводит ссылки content в тип tools, не позволяя
// модулю tools импортировать content.
type drawingReferencesAdapter struct {
	content *content.Service
}

// drawingUsageAdapter переводит детальное использование рисунков content в
// типы tools, не позволяя модулю tools импортировать content.
type drawingUsageAdapter struct {
	content *content.Service
}

// DrawingUsages возвращает использование рисунков, сгруппированное по адресам.
func (a drawingUsageAdapter) DrawingUsages(ctx context.Context, urls []string) (map[string][]tools.DrawingUsage, error) {
	usages, err := a.content.DrawingUsages(ctx, urls)
	if err != nil {
		return nil, err
	}

	result := make(map[string][]tools.DrawingUsage, len(usages))
	for url, items := range usages {
		mapped := make([]tools.DrawingUsage, 0, len(items))
		for _, item := range items {
			fields := make([]string, len(item.Fields))
			copy(fields, item.Fields)
			mapped = append(mapped, tools.DrawingUsage{
				Kind:    item.Kind,
				ID:      item.ID,
				Title:   item.Title,
				Version: item.Version,
				Status:  string(item.Status),
				Fields:  fields,
			})
		}
		result[url] = mapped
	}

	return result, nil
}

// theoryIllustrationAdapter связывает генерацию иллюстраций admin с
// инструментом рисунков через интерфейс, объявленный в admin.
type theoryIllustrationAdapter struct {
	tools *tools.Service
}

// GenerateIllustration создаёт рисунок для теории и переводит ошибки
// инструмента в ошибки, понятные административному API.
func (a theoryIllustrationAdapter) GenerateIllustration(ctx context.Context, in admin.IllustrationInput, userID uuid.UUID) (*admin.IllustrationResult, error) {
	result, err := a.tools.GenerateDrawing(ctx, tools.GenerateInput{
		Kind: in.Kind, Brief: in.Brief, Caption: in.Caption, Source: in.Source,
	}, userID)
	if err != nil {
		switch {
		case errors.Is(err, tools.ErrAIUnavailable):
			return nil, fmt.Errorf("%w: %v", ai.ErrDisabled, err)
		case errors.Is(err, tools.ErrAITimeout):
			return nil, fmt.Errorf("%w: %v", ai.ErrTimeout, err)
		case errors.Is(err, tools.ErrAIBudget):
			return nil, fmt.Errorf("%w: %v", ai.ErrBudgetExhausted, err)
		case errors.Is(err, tools.ErrInvalid), errors.Is(err, tools.ErrRender), errors.Is(err, tools.ErrStorage):
			return nil, fmt.Errorf("%w: %v", admin.ErrIllustrationFailed, err)
		default:
			return nil, err
		}
	}

	return &admin.IllustrationResult{
		DrawingID: result.ID, URL: result.URL, Kind: result.Kind,
		Caption: result.Caption, Brief: result.Brief, Source: result.Source,
	}, nil
}

// GetDrawing возвращает сохранённый рисунок по идентификатору.
func (a theoryIllustrationAdapter) GetDrawing(ctx context.Context, id uuid.UUID) (*admin.IllustrationResult, error) {
	result, err := a.tools.GetDrawing(ctx, id)
	if err != nil {
		if errors.Is(err, tools.ErrNotFound) {
			return nil, admin.ErrDrawingNotFound
		}

		return nil, fmt.Errorf("получить рисунок: %w", err)
	}

	return &admin.IllustrationResult{
		DrawingID: result.ID, URL: result.URL, Kind: result.Kind,
		Caption: result.Caption, Brief: result.Brief, Source: result.Source,
	}, nil
}

// OpenDrawing открывает содержимое SVG рисунка для растеризации.
func (a theoryIllustrationAdapter) OpenDrawing(ctx context.Context, id uuid.UUID) (io.ReadCloser, error) {
	if id == uuid.Nil {
		return nil, admin.ErrDrawingNotFound
	}
	reader, err := a.tools.OpenDrawing(ctx, id.String()+".svg")
	if err != nil {
		if errors.Is(err, tools.ErrNotFound) || errors.Is(err, tools.ErrInvalid) {
			return nil, admin.ErrDrawingNotFound
		}

		return nil, fmt.Errorf("открыть рисунок: %w", err)
	}

	return reader, nil
}

// DeleteDrawing удаляет рисунок с проверкой ссылок инструмента.
func (a theoryIllustrationAdapter) DeleteDrawing(ctx context.Context, id uuid.UUID) error {
	if err := a.tools.Delete(ctx, id.String()); err != nil {
		return fmt.Errorf("удалить рисунок: %w", err)
	}

	return nil
}

// DrawingReferences возвращает связанные места для рисунка.
func (a drawingReferencesAdapter) DrawingReferences(ctx context.Context, url string) ([]tools.Reference, error) {
	references, err := a.content.DrawingReferences(ctx, url)
	if err != nil {
		return nil, err
	}

	result := make([]tools.Reference, 0, len(references))
	for _, reference := range references {
		result = append(result, tools.Reference{
			Kind: reference.Kind, Field: reference.Field, Count: reference.Count,
		})
	}

	return result, nil
}

// RecordAudit пишет аудит billing через admin и не передаёт секреты провайдера.
func (a billingAudit) RecordAudit(ctx context.Context, actor billing.AuditActor, action, entity string, entityID *uuid.UUID, before, after any) error {
	return a.service.RecordAudit(
		ctx,
		admin.Actor{ID: actor.ID, Role: auth.Role(actor.Role), IP: actor.IP},
		action,
		entity,
		entityID,
		before,
		after,
	)
}

// routeWriteLimits задаёт продление срока записи для маршрутов, которые
// синхронно ждут модель AI и MetaPost дольше обычного WriteTimeout.
func routeWriteLimits(cfg *config.Config) map[string]time.Duration {
	return map[string]time.Duration{
		// Генерация подтем ждёт модель, а серверный WriteTimeout рассчитан
		// на обычные запросы. Лимит покрывает все попытки клиента AI.
		"/api/admin/topics/:id/subtopics/generate": aiWriteLimit(cfg.AI),
		// Генерация теории тоже ждёт модель: без продления дедлайна
		// браузер получал бы обрыв соединения вместо ответа.
		"/api/admin/topics/:id/theory/generate": aiWriteLimit(cfg.AI),
		// Генерация рисунка синхронно ждёт модель и MetaPost: без
		// продления ответ обрывался бы после успешной работы.
		"/api/admin/tools/drawings": drawingWriteLimit(cfg.AI, cfg.MPost),
		// Превью иллюстрации теории тоже синхронно ждёт модель и MetaPost.
		"/api/admin/theory/:id/illustrations": drawingWriteLimit(cfg.AI, cfg.MPost),
		// Генерация эталонного решения ждёт растеризацию SVG, модель и автоповтор.
		"/api/admin/tasks/solution": taskSolutionWriteLimit(cfg),
		// Иллюстрация решения задания синхронно ждёт модель и MetaPost.
		"/api/admin/tasks/solution/illustrations": drawingWriteLimit(cfg.AI, cfg.MPost),
	}
}

// aiWriteLimit возвращает срок записи ответа для маршрута генерации подтем.
//
// Таймаут AI ограничивает всё обращение к провайдеру целиком, поэтому срок
// записи равен ему плюс запас на журналирование и запись ответа.
func aiWriteLimit(cfg config.AIConfig) time.Duration {
	return cfg.Timeout + 10*time.Second
}

// drawingWriteLimit возвращает срок записи ответа для генерации рисунка.
//
// Сценарий последовательно ждёт модель и MetaPost, поэтому лимит покрывает
// сумму их таймаутов плюс запас на санитизацию SVG и запись в хранилище.
func drawingWriteLimit(aiCfg config.AIConfig, mpostCfg config.MPostConfig) time.Duration {
	return aiCfg.Timeout + mpostCfg.Timeout + 10*time.Second
}

// taskSolutionWriteLimit возвращает срок записи ответа генерации решения.
//
// До вызова модели сервер может растеризовать до MaxTaskSolutionImages
// SVG-рисунков, каждый со своим таймаутом; после этого идут два вызова AI.
func taskSolutionWriteLimit(cfg *config.Config) time.Duration {
	return aiWriteLimit(cfg.AI)*2 +
		cfg.Chrome.Timeout*time.Duration(content.MaxTaskSolutionImages) +
		10*time.Second
}

func (s storageObjectSource) ListObjects(ctx context.Context) ([]maintenance.ObjectInfo, error) {
	objects, err := s.store.ListObjects(ctx)
	if err != nil {
		return nil, err
	}

	result := make([]maintenance.ObjectInfo, 0, len(objects))
	for _, object := range objects {
		result = append(result, maintenance.ObjectInfo{
			Key:         object.Key,
			Size:        object.Size,
			ContentType: object.ContentType,
			ETag:        object.ETag,
		})
	}

	return result, nil
}

func (s storageObjectSource) Get(ctx context.Context, key string) (io.ReadCloser, string, error) {
	return s.store.Get(ctx, key)
}

func (s storageObjectSource) Bucket() string {
	return s.store.Bucket()
}
