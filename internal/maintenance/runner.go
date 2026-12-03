package maintenance

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
)

const (
	// FormatCustom — сжатый custom-формат pg_dump, восстанавливается pg_restore.
	FormatCustom = "custom"
	// FormatPlain — текстовый SQL, восстанавливается через psql.
	FormatPlain = "plain"

	backupFilePrefix = "oge-ege"
	runPrefixLength  = 8
	maxStderrBytes   = 4096
	maxReasonLength  = 500
	minFreeBytes     = 64 << 20
)

// Runner выполняет дамп базы данных.
type Runner interface {
	Available(ctx context.Context) (bool, string)
	Run(ctx context.Context, runID uuid.UUID, format string) (DumpResult, error)
}

// DumpResult описывает опубликованную резервную копию.
type DumpResult struct {
	FileName    string
	SizeBytes   int64
	ObjectCount int64
}

// DumpOptions содержит настройки запуска pg_dump.
type DumpOptions struct {
	Dir         string
	PgDumpPath  string
	DatabaseURL string
	Timeout     time.Duration
	Logger      *slog.Logger
}

// DumpRunner запускает pg_dump на хосте.
type DumpRunner struct {
	dir         string
	pgDumpPath  string
	databaseURL string
	timeout     time.Duration
	logger      *slog.Logger
	dirErr      error
}

// NewDumpRunner создаёт runner и best-effort подготавливает каталог.
func NewDumpRunner(opts DumpOptions) *DumpRunner {
	dir := strings.TrimSpace(opts.Dir)
	pgDumpPath := strings.TrimSpace(opts.PgDumpPath)
	if pgDumpPath == "" {
		pgDumpPath = "pg_dump"
	}

	runner := &DumpRunner{
		dir:         dir,
		pgDumpPath:  pgDumpPath,
		databaseURL: opts.DatabaseURL,
		timeout:     opts.Timeout,
		logger:      opts.Logger,
	}
	runner.dirErr = runner.prepareDir()

	return runner
}

func (r *DumpRunner) prepareDir() error {
	return ensureBackupDir(r.dir)
}

func ensureBackupDir(dir string) error {
	if dir == "" {
		return errors.New("не задан каталог резервных копий")
	}

	info, err := os.Stat(dir)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("создать каталог резервных копий: %w", err)
		}
	case err != nil:
		return fmt.Errorf("проверить каталог резервных копий: %w", err)
	case !info.IsDir():
		return errors.New("путь резервных копий не является каталогом")
	}

	return nil
}

// Available сообщает, доступно ли резервное копирование, и причину недоступности.
func (r *DumpRunner) Available(_ context.Context) (bool, string) {
	if r.dirErr != nil {
		return false, r.dirErr.Error()
	}
	if _, err := exec.LookPath(r.pgDumpPath); err != nil {
		return false, "pg_dump не найден: проверьте BACKUP_PG_DUMP_PATH и установку postgresql-client-16"
	}
	if free, err := availableSpace(r.dir); err == nil && free < minFreeBytes {
		return false, "недостаточно свободного места в каталоге резервных копий"
	}

	return true, ""
}

// Run создаёт дамп во временный файл и публикует его после успеха.
func (r *DumpRunner) Run(ctx context.Context, runID uuid.UUID, format string) (DumpResult, error) {
	if ok, reason := r.Available(ctx); !ok {
		return DumpResult{}, errors.New(reason)
	}

	if format != FormatPlain {
		format = FormatCustom
	}

	conn, err := databaseConnFromURL(r.databaseURL)
	if err != nil {
		return DumpResult{}, err
	}

	timeout := r.timeout
	if timeout <= 0 {
		timeout = time.Hour
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	tempPath := filepath.Join(r.dir, ".tmp-"+runID.String())
	file, err := os.OpenFile(tempPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return DumpResult{}, fmt.Errorf("создать временный файл дампа: %w", err)
	}

	stderr := &limitedBuffer{limit: maxStderrBytes}
	cmd := exec.CommandContext(runCtx, r.pgDumpPath, pgDumpArgs(conn, format)...)
	cmd.Stdout = file
	cmd.Stderr = stderr
	cmd.WaitDelay = time.Second
	cmd.Env = append(os.Environ(), "PGPASSWORD="+conn.password)
	if conn.sslmode != "" {
		cmd.Env = append(cmd.Env, "PGSSLMODE="+conn.sslmode)
	}

	runErr := cmd.Run()
	closeErr := file.Close()
	if runErr == nil {
		runErr = closeErr
	}
	if runErr != nil {
		_ = os.Remove(tempPath)
		return DumpResult{}, errors.New(runFailureReason(runCtx, runErr, stderr.String()))
	}

	info, err := os.Stat(tempPath)
	if err != nil {
		_ = os.Remove(tempPath)
		return DumpResult{}, fmt.Errorf("проверить размер дампа: %w", err)
	}

	fileName := backupFileName(runID, time.Now().UTC(), format)
	finalPath := filepath.Join(r.dir, fileName)
	if err := os.Rename(tempPath, finalPath); err != nil {
		_ = os.Remove(tempPath)
		return DumpResult{}, fmt.Errorf("опубликовать файл дампа: %w", err)
	}

	return DumpResult{FileName: fileName, SizeBytes: info.Size()}, nil
}

func runFailureReason(ctx context.Context, err error, stderr string) string {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "превышено время выполнения pg_dump"
	}

	reason := strings.TrimSpace(stderr)
	if reason == "" {
		reason = err.Error()
	}

	return trimReason(reason)
}

func trimReason(reason string) string {
	reason = strings.TrimSpace(reason)
	if len(reason) <= maxReasonLength {
		return reason
	}

	return reason[:maxReasonLength]
}

func backupFileName(runID uuid.UUID, now time.Time, format string) string {
	id := runID.String()
	if len(id) > runPrefixLength {
		id = id[:runPrefixLength]
	}

	extension := ".dump"
	if format == FormatPlain {
		extension = ".sql"
	}

	return fmt.Sprintf("%s-%s-%s%s", backupFilePrefix, now.Format("20060102T150405Z"), id, extension)
}

type databaseConn struct {
	host     string
	port     string
	user     string
	password string
	database string
	sslmode  string
}

func databaseConnFromURL(raw string) (databaseConn, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return databaseConn{}, fmt.Errorf("разобрать DATABASE_URL: %w", err)
	}
	if parsed.Scheme != "postgres" && parsed.Scheme != "postgresql" {
		return databaseConn{}, errors.New("DATABASE_URL должен использовать схему postgres или postgresql")
	}

	host := parsed.Hostname()
	if host == "" {
		return databaseConn{}, errors.New("в DATABASE_URL не задан хост")
	}

	port := parsed.Port()
	if port == "" {
		port = "5432"
	}

	database := strings.TrimPrefix(parsed.Path, "/")
	if database == "" {
		return databaseConn{}, errors.New("в DATABASE_URL не задано имя базы данных")
	}

	conn := databaseConn{
		host:     host,
		port:     port,
		database: database,
		sslmode:  parsed.Query().Get("sslmode"),
	}
	if parsed.User != nil {
		conn.user = parsed.User.Username()
		conn.password, _ = parsed.User.Password()
	}

	return conn, nil
}

// pgDumpArgs собирает аргументы без пароля: он передаётся через PGPASSWORD.
func pgDumpArgs(conn databaseConn, format string) []string {
	formatArg := "-Fc"
	if format == FormatPlain {
		formatArg = "-Fp"
	}

	args := []string{
		formatArg,
		"--no-password",
		"-h", conn.host,
		"-p", conn.port,
	}
	if conn.user != "" {
		args = append(args, "-U", conn.user)
	}
	args = append(args, "-d", conn.database)

	return args
}

func availableSpace(dir string) (uint64, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(dir, &stat); err != nil {
		return 0, err
	}

	return stat.Bavail * uint64(stat.Bsize), nil
}

type limitedBuffer struct {
	limit int
	data  strings.Builder
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if b.data.Len() >= b.limit {
		return n, nil
	}

	remaining := b.limit - b.data.Len()
	if len(p) > remaining {
		p = p[:remaining]
	}
	b.data.Write(p)

	return n, nil
}

func (b *limitedBuffer) String() string {
	return b.data.String()
}
