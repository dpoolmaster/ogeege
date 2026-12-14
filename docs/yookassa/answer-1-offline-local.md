## Переменные для локального офлайн-режима

В `.env` (тот же файл, что читает приложение; `.env.example` обновлён):

```dotenv
APP_ENV=local
APP_BASE_URL=http://localhost:8092
BILLING_ENABLED=true
BILLING_PROVIDER=offline
YOOKASSA_SHOP_ID=
YOOKASSA_SECRET_KEY=
YOOKASSA_RETURN_URL=
YOOKASSA_TEST_MODE=true
```

Что важно знать про константы:

- `BILLING_PROVIDER` принимает только `yookassa` (по умолчанию) или `offline`.
- При `offline` ключи ЮKassa не нужны; но `BILLING_ENABLED=false` вместе с `offline` — ошибка конфигурации (запуск остановится).
- `APP_ENV=production` + `offline` или тестовый ключ (`test_...`) — запуск запрещён.
- `APP_BASE_URL` должен реально совпадать с адресом, по которому вы открываете сайт: из него строится ссылка `/app/billing/offline/<order_id>`.
- Значения по умолчанию в `cmd/seed`: `-publish-demo-plans` публикует `track_month`/`track_year` с ценой `149000` копеек (`-demo-price-kopecks` переопределяет). Без флага тарифы остаются `draft` с ценой 0.

## Как проверить локально

1. **Опубликовать демонстрационные тарифы** (иначе на `/app/billing` пусто, в каталоге только опубликованные тарифы с ценой > 0):

   ```bash
   go run ./cmd/seed -publish-demo-plans
   ```

   Можно с другой ценой: `go run ./cmd/seed -publish-demo-plans -demo-price-kopecks 99000`.

2. **Запустить сервер**:

   ```bash
   make run
   ```

   В логе не должно быть ошибок конфигурации.

3. **Зарегистрироваться учеником** (или войти существующим), подтвердить email через MailHog (`http://localhost:8026`), затем открыть `http://localhost:8092/app/billing`.

4. **Сценарий оплаты**:
   - на карточке тарифа нажать «Оплатить» → должен произойти переход на `/app/billing/offline/<order_id>`;
   - нажать «Подтвердить оплату» → экран покажет «Оплата подтверждена»;
   - проверить `/app/billing/history`: заказ оплачен, подписка «Действует», письмо об оплате в MailHog;
   - проверить платные возможности (например, прогноз/пробники) — они должны стать доступны;
   - **повтор**: обновить/повторить подтверждение — дата окончания подписки не меняется, второго письма нет;
   - отдельный заказ: нажать «Отменить» → заказ и платёж отменены, подписка не активируется.

5. **Предохранители**:
   - с `APP_ENV=production` и `BILLING_PROVIDER=offline` сервер не стартует;
   - с `BILLING_PROVIDER=yookassa` маршрут `/app/billing/offline/...` возвращает 404;
   - с `BILLING_PROVIDER=offline` и `BILLING_ENABLED=false` сервер не стартует;
   - `YOOKASSA_SECRET_KEY=test_...` при `YOOKASSA_TEST_MODE=false` (и наоборот) — сервер не стартует.

Полезные автоматические проверки:

```bash
go test ./internal/billing/... ./internal/shared/config/...
# сквозной сценарий на PostgreSQL:
TEST_DATABASE_URL='postgres://oge_ege:oge_ege@localhost:54327/oge_ege?sslmode=disable' \
  go test ./internal/billing/... -run TestOfflinePaymentEndToEnd -v
```

Учтите: состояние офлайн-платежей хранится в памяти процесса и теряется при перезапуске сервера — заказ остаётся в базе, оплату можно повторить. После проверки не забудьте вернуть `BILLING_ENABLED=false` (или `BILLING_PROVIDER=yookassa`), чтобы не оставлять демо-тарифы опубликованными.
