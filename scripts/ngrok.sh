#!/usr/bin/env bash
# Запуск туннеля ngrok к локальному серверу приложения.
# Порт берётся из HTTP_ADDR в .env, но его можно указать первым аргументом.
# Токен берётся из NGROK_AUTHTOKEN и передаётся флагом, не меняя глобальный конфиг ngrok.
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

if [[ -f "$ROOT_DIR/.env" ]]; then
  set -a
  # shellcheck disable=SC1091
  source "$ROOT_DIR/.env"
  set +a
fi

if ! command -v ngrok >/dev/null 2>&1; then
  echo "ngrok: команда не найдена; установите ngrok (см. docs/ngrok-set.md)" >&2
  exit 1
fi

port=""
if [[ $# -gt 0 && "$1" =~ ^[0-9]+$ ]]; then
  port="$1"
  shift
fi
if [[ -z "$port" ]]; then
  addr="${HTTP_ADDR:-:8092}"
  port="${addr##*:}"
fi
if [[ ! "$port" =~ ^[0-9]+$ ]]; then
  echo "ngrok: некорректный порт: $port" >&2
  exit 1
fi

args=()
if [[ -n "${NGROK_AUTHTOKEN:-}" ]]; then
  args+=(--authtoken "$NGROK_AUTHTOKEN")
fi
args+=("$@")

echo "ngrok: туннель на http://localhost:$port"
echo "ngrok: публичный адрес появится в выводе Forwarding; вебхук ЮKassa: https://<адрес>/webhooks/yookassa (также доступен на http://127.0.0.1:4040)"
exec ngrok http "${args[@]}" "$port"
