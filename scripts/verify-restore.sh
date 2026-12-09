#!/usr/bin/env bash
# Проверка восстановления из резервной копии.
# Создаёт временную базу, восстанавливает дамп, сверяет версию миграций и
# ключевые таблицы и удаляет временную базу даже при ошибке.
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BACKUP_DIR="${BACKUP_DIR:-$ROOT_DIR/backups/oge-ege}"

if [[ -z "${DATABASE_URL:-}" && -f "$ROOT_DIR/.env" ]]; then
  # shellcheck disable=SC1091
  set -a
  source "$ROOT_DIR/.env"
  set +a
fi
if [[ -z "${DATABASE_URL:-}" ]]; then
  echo "verify-restore: переменная DATABASE_URL не задана" >&2
  exit 1
fi

for command in psql pg_restore; do
  if ! command -v "$command" >/dev/null 2>&1; then
    echo "verify-restore: команда $command не найдена" >&2
    exit 1
  fi
done

dump="${1:-}"
if [[ -z "$dump" ]]; then
  dump="$(find "$BACKUP_DIR" -maxdepth 1 -type f \( -name '*.dump' -o -name '*.sql' \) -printf '%T@ %p\n' 2>/dev/null | sort -n | tail -1 | cut -d' ' -f2-)"
fi
if [[ -z "$dump" || ! -f "$dump" ]]; then
  echo "verify-restore: дамп не найден (аргумент или $BACKUP_DIR)" >&2
  exit 1
fi

expected_version="$(find "$ROOT_DIR/migrations" -maxdepth 1 -name '*_*.up.sql' -printf '%f\n' | sed 's/_.*//' | sort -n | tail -1 | sed 's/^0*//')"
if [[ -z "$expected_version" ]]; then
  echo "verify-restore: не удалось определить ожидаемую версию миграций" >&2
  exit 1
fi

temp_db="oge_restore_check_$(date +%s)_$$"

cleanup() {
  psql "$DATABASE_URL" -v ON_ERROR_STOP=0 -q -c "DROP DATABASE IF EXISTS \"$temp_db\" WITH (FORCE);" >/dev/null 2>&1 || true
}
trap cleanup EXIT

echo "verify-restore: дамп $dump"
echo "verify-restore: временная база $temp_db"

psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -q -c "CREATE DATABASE \"$temp_db\";"

temp_url="$(printf '%s' "$DATABASE_URL" | sed -E "s#(postgres(ql)?://[^/]+/)[^?]+#\\1${temp_db}#")"
if [[ "$temp_url" == "$DATABASE_URL" ]]; then
  echo "verify-restore: не удалось построить строку подключения к временной базе" >&2
  exit 1
fi

case "$dump" in
  *.sql)
    psql "$temp_url" -v ON_ERROR_STOP=1 -q -f "$dump" >/dev/null
    ;;
  *.dump)
    # pg_dump из более новой мажорной версии добавляет SET transaction_timeout,
    # который не понимает сервер 16. Строка безопасна для восстановления и
    # удаляется, чтобы проверка не зависела от версии клиента.
    pg_restore --no-owner --no-privileges -f - "$dump" \
      | grep -v -E '^SET transaction_timeout' \
      | psql "$temp_url" -v ON_ERROR_STOP=1 -q >/dev/null
    ;;
  *)
    echo "verify-restore: неподдерживаемый формат дампа $dump" >&2
    exit 1
    ;;
esac

version_row="$(psql "$temp_url" -tAc "SELECT version || '|' || CASE WHEN dirty THEN 't' ELSE 'f' END FROM schema_migrations;" | tr -d '[:space:]')"
version="${version_row%%|*}"
dirty="${version_row##*|}"
if [[ "$version" != "$expected_version" ]]; then
  echo "verify-restore: версия миграций $version, ожидалась $expected_version" >&2
  exit 1
fi
if [[ "$dirty" != "f" ]]; then
  echo "verify-restore: база помечена как dirty" >&2
  exit 1
fi

for table in auth.users profile.profiles content.exams learning.study_plans notify.outbox billing.subscriptions progress.weekly_reports parent.links; do
  exists="$(psql "$temp_url" -tAc "SELECT to_regclass('$table') IS NOT NULL;")"
  if [[ "$exists" != "t" ]]; then
    echo "verify-restore: после восстановления нет таблицы $table" >&2
    exit 1
  fi
done

echo "verify-restore: восстановление успешно, версия миграций $version"
