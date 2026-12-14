package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"

	"oge-ege/internal/ai"
	"oge-ege/internal/billing"
	"oge-ege/internal/content"
	contentseed "oge-ege/internal/content/seed"
	"oge-ege/internal/publicsite"
	publicseed "oge-ege/internal/publicsite/seed"
	"oge-ege/internal/shared/clock"
	"oge-ege/internal/shared/config"
	"oge-ege/internal/shared/db"
	"oge-ege/internal/shared/logging"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "seed: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("seed", flag.ContinueOnError)
	skipContent := fs.Bool("skip-content", false, "не создавать темы, теорию и задания")
	publishDemoPlans := fs.Bool("publish-demo-plans", false, "опубликовать демонстрационные тарифы с ненулевой ценой")
	demoPrice := fs.Int64("demo-price-kopecks", 0, "цена демонстрационных тарифов в копейках (0 — значение по умолчанию)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}

		return err
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("загрузить конфигурацию: %w", err)
	}

	logger := logging.New(cfg.Log.Level)
	ctx := context.Background()

	pool, err := db.Open(ctx, cfg.DB.URL, cfg.DB.MinConns, cfg.DB.MaxConns)
	if err != nil {
		return fmt.Errorf("подключиться к базе данных: %w", err)
	}
	defer pool.Close()

	txManager := db.NewTxManager(pool)
	clk := clock.New()
	service := content.NewService(content.NewPgRepository(), pool, txManager, clk, nil, logger)

	if err := contentseed.Run(ctx, service, logger, contentseed.Options{SkipContent: *skipContent}); err != nil {
		return err
	}

	publicService := publicsite.NewService(
		publicsite.NewPgRepository(), pool, txManager, clk, service, nil, nil, logger,
	)
	if err := publicseed.Run(ctx, publicService, logger); err != nil {
		return err
	}

	aiService := ai.NewService(ai.NewPgRepository(), pool, txManager, clk, nil, cfg.AI, logger)
	if err := ai.Seed(ctx, aiService, logger); err != nil {
		return err
	}

	if err := billing.SeedWithOptions(ctx, pool, logger, billing.SeedOptions{
		PublishDemoPlans: *publishDemoPlans,
		DemoPriceKopecks: *demoPrice,
	}); err != nil {
		return err
	}

	logger.Info("стартовый контент создан")

	return nil
}
