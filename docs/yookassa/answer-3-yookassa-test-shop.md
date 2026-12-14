Чтобы на локалке заработал реальный тестовый магазин ЮKassa (а не офлайн-провайдер), нужно настроить четыре вещи: ключи тестового магазина, `publish-demo-plans` тарифы, публичный HTTPS для вебхука и отдельную (тестовую) базу.

## 1. Данные тестового магазина

В личном кабинете ЮKassa откройте тестовый магазин и возьмите:
- `shop_id` (обычно число),
- секретный ключ, он начинается с `test_...`.

Приложение сверяет префикс ключа с режимом: тестовый ключ (`test_...`) допускается только при `YOOKASSA_TEST_MODE=true`, боевой — только при `false`. Несовпадение останавливает запуск.

## 2. `.env`

```dotenv
APP_ENV=local
BILLING_ENABLED=true
BILLING_PROVIDER=yookassa
YOOKASSA_SHOP_ID=<shop_id тестового магазина>
YOOKASSA_SECRET_KEY=test_<секрет>
YOOKASSA_TEST_MODE=true
YOOKASSA_RETURN_URL=http://localhost:8092/app/billing/history
```

- `YOOKASSA_RETURN_URL` — абсолютный http/https URL, куда ЮKassa вернёт ученика после оплаты.
- `APP_ENV=production` с тестовым ключом запрещён — локально оставляйте `local`.
- Для тестовых платежей по спецификации нужна отдельная база (не боевая). Если хотите совсем разделить с dev-базой — создайте, например, `oge_ege_test`, укажите её в `DATABASE_URL`, прогоните `go run ./cmd/migrate up`.

## 3. Тарифы и ученик

Без опубликованных тарифов с ценой экран `/app/billing` будет пуст:

```bash
go run ./cmd/seed -publish-demo-plans
# при необходимости своя цена: -demo-price-kopecks 99000
```

У ученика нужна учебная цель (трек), либо откройте `/app/billing?exam=oge_math` (доступные коды: `oge_math`, `ege_math_profile`, `ege_math_base`).

## 4. Вебхук — самое важное для локалки

Подписка активируется только при обработке уведомления `POST /webhooks/yookassa`, а не по возврату браузера. ЮKassa доставляет вебхуки **только по HTTPS на порт 443 или 8443**, поэтому локальный `http://localhost:8092` она не достигнет. Два варианта из `docs/operations.md`:

**A. Туннель** (например, `cloudflared tunnel --url http://localhost:8092` или ngrok):
- в кабинете тестового магазина укажите URL `https://<туннель>/webhooks/yookassa`;
- подпишитесь на события `payment.succeeded` и `payment.canceled`.

**B. Локальная отправка уведомления вручную** (без туннеля):
1. Создайте заказ и платёж в браузере — ЮKassa вернёт `confirmation_url`, оплатите тестовой картой (реквизиты берите в документации/кабинете ЮKassa).
2. Возьмите `provider_payment_id` из `billing.payments` и `order_id` из заказа.
3. Отправьте уведомление локально:

```bash
curl -sS -X POST http://localhost:8092/webhooks/yookassa \
  -H 'Content-Type: application/json' \
  -d '{"event":"payment.succeeded","object":{"id":"<provider_payment_id>","metadata":{"order_id":"<order_id>"}}}'
```

Подлинность не доверяется телу: сервис сам сходит в API ЮKassa за состоянием платежа по `provider_payment_id`, сверит сумму и статус, затем идемпотентно активирует подписку. `/webhooks/yookassa` исключён из CSRF.

## 5. Проверка сценария

1. `make run`, войти учеником, открыть `/app/billing`.
2. «Оплатить» → редирект на страницу оплаты ЮKassa → тестовая карта → возврат на `/app/billing/history`.
3. После уведомления (туннель или curl): в истории заказ «Оплачен», подписка «Действует», письмо об оплате в MailHog (`http://localhost:8026`), платные возможности трека открыты.
4. Полный возврат — кнопкой/через админку или `POST /api/admin/payments/:id/refund` (нужна роль администратора); подписка переходит в «Отменена».
5. Повторная отправка того же уведомления — без второй подписки/письма.

Если нет доступа в интернет к `api.yookassa.ru`, реальный тестовый магазин не заработает — для этого и сделан `BILLING_PROVIDER=offline` (`BILLING_ENABLED=true`, ключи пустые), который проверяется полностью локально через экран `/app/billing/offline/<order_id>`.
