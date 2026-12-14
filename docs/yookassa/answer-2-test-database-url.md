`TEST_DATABASE_URL` не читается приложением и не кладётся в `.env` — его читают только интеграционные тесты напрямую через `os.LookupEnv`. `config.Load()` с `.env` в тестах не участвует, поэтому прописывать его в `.env` бесполезно: надо задать в окружении процесса `go test`.

Варианты для локалки (значение берётся из вашего `.env` — `localhost:54327`):

**1. Разово, перед командой:**
```bash
TEST_DATABASE_URL='postgres://oge_ege:oge_ege@localhost:54327/oge_ege?sslmode=disable' \
  go test ./internal/billing/... -v
```

**2. Экспортом в текущей сессии shell:**
```bash
export TEST_DATABASE_URL='postgres://oge_ege:oge_ege@localhost:54327/oge_ege?sslmode=disable'
go test ./internal/billing/...
```

**3. В окружении IDE / конфигурации запуска тестов** — то же значение.

**4. В CI** уже задано в `.github/workflows/ci.yml` (`postgres://oge_ege:oge_ege@localhost:5432/oge_ege?sslmode=disable`), там сервис Postgres слушает 5432, а не 54327.

Условия:

- База должна быть промигрирована (`go run ./cmd/migrate up` или `make migrate-up`), иначе тесты упадут на `billing.plans ... does not exist`.
- Если переменная не задана, интеграционные тесты не падают, а тихо пропускаются с сообщением `TEST_DATABASE_URL не задан` — по умолчанию `go test ./...` зелёный и без неё. Чтобы увидеть пропуск/прогон, запускайте с `-v`.
- Тесты создают и удаляют свои данные (уникальные UUID экзаменов/пользователей), но прогон на dev-базе всё же трогает таблицы `billing.*`; лучше не запускать их на базе, где лежат нужные вам ручные данные.

Проверка сквозного офлайн-сценария:
```bash
TEST_DATABASE_URL='postgres://oge_ege:oge_ege@localhost:54327/oge_ege?sslmode=disable' \
  go test ./internal/billing/ -run TestOfflinePaymentEndToEnd -v
```
