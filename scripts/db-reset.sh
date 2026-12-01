#!/usr/bin/env bash
set -euo pipefail

MODULE_SCHEMAS=(
	ai
	admin
	auth
	billing
	content
	learning
	maintenance
	notify
	parent
	profile
	progress
	review
)

log() { printf '%s\n' "$*"; }
err() { printf 'Ошибка: %s\n' "$*" >&2; }
fail() { err "$*"; exit 1; }

seed_args=()
for arg in "$@"; do
	case "$arg" in
	--skip-content) seed_args+=(--skip-content) ;;
	*) fail "неизвестный аргумент: $arg (доступен: --skip-content)" ;;
	esac
done

if [[ ! -f go.mod || ! -d cmd/migrate || ! -d cmd/seed ]]; then
	fail "запустите скрипт из корня репозитория (нужны go.mod, cmd/migrate и cmd/seed)"
fi

for cmd in psql go; do
	command -v "$cmd" >/dev/null 2>&1 || fail "не найдена команда $cmd"
done

if [[ -f .env ]]; then
	set -a
	# shellcheck disable=SC1091
	. ./.env
	set +a
fi

if [[ -z "${DATABASE_URL:-}" ]]; then
	fail "DATABASE_URL не задан: укажите его в .env или окружении"
fi

app_env="${APP_ENV:-local}"
if [[ "$app_env" == "production" ]]; then
	fail "APP_ENV=production: сброс базы запрещён"
fi

psql_value() {
	psql "$DATABASE_URL" -At -v ON_ERROR_STOP=1 -c "$1" 2>/dev/null
}

count_rows() {
	local value
	if value="$(psql_value "$1")"; then
		printf '%s' "${value:-0}"
	else
		printf 'н/д'
	fi
}

migration_version() {
	local value
	if value="$(psql_value "SELECT version::text || ' (dirty=' || dirty::text || ')' FROM public.schema_migrations LIMIT 1")"; then
		printf '%s' "${value:-нет}"
	else
		printf 'нет'
	fi
}

db_info="$(psql_value "SELECT current_database() || '|' || COALESCE(inet_server_addr()::text, 'local')")" \
	|| fail "не удалось подключиться к базе по DATABASE_URL"
db_name="${db_info%%|*}"
db_host="${db_info#*|}"

http_addr="${HTTP_ADDR:-}"
if [[ "$http_addr" =~ :([0-9]+)$ ]]; then
	http_port="${BASH_REMATCH[1]}"
	if (exec 3<>"/dev/tcp/127.0.0.1/${http_port}") >/dev/null 2>&1; then
		log "Предупреждение: HTTP_ADDR=$http_addr слушается — возможно, приложение запущено."
		log "Рекомендуется остановить сервис, иначе соединения будут принудительно закрыты."
		log ""
	fi
fi

log "План сброса базы данных:"
log "  APP_ENV: $app_env"
log "  Хост: $db_host"
log "  База: $db_name"
log "  Версия миграций: $(migration_version)"
log "  Пользователей: $(count_rows "SELECT count(*) FROM auth.users")"
log "  Заданий: $(count_rows "SELECT count(*) FROM content.tasks")"
log "  Сессий: $(count_rows "SELECT count(*) FROM learning.sessions")"
log ""
log "ВНИМАНИЕ: все данные в базе $db_name будут удалены без возможности восстановления."
printf 'Введите clear для продолжения: '
if ! read -r confirmation; then
	fail "подтверждение не получено: сброс отменён"
fi
if [[ "$confirmation" != "clear" ]]; then
	fail "подтверждение не получено: сброс отменён"
fi

log "Завершаю чужие соединения с базой $db_name..."
psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -c \
	"SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = current_database() AND pid <> pg_backend_pid();" \
	>/dev/null

drop_sql=""
for schema in "${MODULE_SCHEMAS[@]}"; do
	drop_sql+="DROP SCHEMA IF EXISTS ${schema} CASCADE; "
done
drop_sql+="DROP SCHEMA IF EXISTS public CASCADE; CREATE SCHEMA public;"

log "Удаляю схемы и пересоздаю public..."
psql "$DATABASE_URL" -1 -v ON_ERROR_STOP=1 -c "$drop_sql"

log "Применяю миграции..."
if ! go run ./cmd/migrate up; then
	err "не удалось применить миграции; база очищена. Повторите: go run ./cmd/migrate up"
	exit 1
fi

log "Заполняю базу стартовыми данными..."
if ! go run ./cmd/seed "${seed_args[@]}"; then
	err "не удалось выполнить сиды. Повторите: go run ./cmd/seed ${seed_args[*]}"
	exit 1
fi

log "Проверяю версию миграций..."
go run ./cmd/migrate version

backup_dir="${BACKUP_DIR:-backups/oge-ege}"
log ""
log "Готово: база $db_name очищена и заполнена заново."
log "Предупреждение: каталог BACKUP_DIR ($backup_dir) и объекты MinIO не очищены."
log "Метаданные вложений в базе удалены; файлы дампов и объекты хранилища остались на месте."
