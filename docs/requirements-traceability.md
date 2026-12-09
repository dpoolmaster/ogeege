# Трассировка требований

Документ сопоставляет требования ТЗ (FR, SEC, NFR) со specs, модулями и тестами. Полнота проверяется по разделу 16 ТЗ: все идентификаторы требований из `docs/technical-specification.md` должны присутствовать в таблице ниже.

## Как читать

- **Spec** — capability в `openspec/specs`, где требование зафиксировано.
- **Модуль** — код, реализующий требование.
- **Тесты** — каталоги и файлы, где поведение проверяется.

## Новые требования этапа 10

| Требование | Где реализовано | Тесты |
| --- | --- | --- |
| FR-NOTIF-05 (лента in-app) | internal/notify (entity, repository, service, handler, views) | internal/notify/handler_test.go, internal/notify/inapp_integration_test.go |
| FR-NOTIF-06 (напоминания) | internal/learning/reminder.go | internal/learning/reminder_test.go, internal/learning/reminder_integration_test.go |
| FR-NOTIF-07 (результат части 2) | internal/learning/review_notify.go | internal/learning/review_notify_test.go, internal/learning/review_notify_integration_test.go |
| FR-PROF-04 (настройки напоминаний) | internal/profile, миграция 000041 | internal/profile/handler_test.go, internal/profile/service_test.go |
| FR-ADM-10 (метрики админки) | internal/admin, web/admin MetricsView | internal/admin/service_test.go, internal/admin/handler_test.go |
| NFR-22 (Prometheus) | internal/shared/metrics, cmd/server/main.go | internal/shared/metrics/metrics_test.go |
| NFR-24 (алерты) | docker/prometheus/alerts.yml, docs/operations.md | internal/shared/metrics/metrics_test.go |
| NFR-41 (restore-check) | scripts/verify-restore.sh, Makefile | scripts/verify-restore.sh, docs/operations.md |

## Полная таблица требований

| Требование | Spec | Capability | Модуль | Тесты |
| --- | --- | --- | --- | --- |
| API-01 | `openspec/specs/platform-foundation/spec.md` | platform-foundation | httpserver, render, все handler-модули | internal/notify/*_test.go, internal/publicsite/*_test.go, internal/learning/*_test.go |
| API-02 | `openspec/specs/platform-foundation/spec.md` | platform-foundation | cmd/server, admin, publicsite | internal/admin/*_test.go, internal/publicsite/*_test.go |
| API-03 | `openspec/specs/platform-foundation/spec.md` | platform-foundation | httpserver | internal/shared/httpserver/*_test.go, internal/auth/*_test.go |
| API-04 | `openspec/specs/platform-foundation/spec.md` | platform-foundation | httpserver | internal/shared/httpserver/*_test.go |
| API-05 | `openspec/specs/platform-foundation/spec.md` | platform-foundation | content, notify, admin | internal/content/*_test.go, internal/notify/*_test.go, internal/admin/*_test.go |
| API-06 | `openspec/specs/platform-foundation/spec.md` | platform-foundation | billing | internal/billing/*_test.go |
| API-07 | `openspec/specs/platform-foundation/spec.md` | platform-foundation | dto всех модулей | нет отдельного автотеста: сериализация `time.Time` даёт RFC 3339; проверяется в тестах DTO модулей |
| API-08 | `openspec/specs/platform-foundation/spec.md` | platform-foundation | httpserver | internal/shared/httpserver/*_test.go |
| FR-ADM-01 | `openspec/specs/admin/spec.md` | admin | admin, content | internal/admin/*_test.go, internal/content/*_test.go |
| FR-ADM-02 | `openspec/specs/admin/spec.md` | admin | admin, content | internal/admin/*_test.go, internal/content/*_test.go |
| FR-ADM-03 | `openspec/specs/admin/spec.md` | admin | admin, content | internal/admin/*_test.go, internal/content/*_test.go |
| FR-ADM-04 | `openspec/specs/admin/spec.md` | admin | admin, content | internal/admin/*_test.go, internal/content/*_test.go |
| FR-ADM-05 | `openspec/specs/admin/spec.md` | admin | admin, content | internal/admin/*_test.go, internal/content/*_test.go |
| FR-ADM-06 | `openspec/specs/admin/spec.md` | admin | admin, content | internal/admin/*_test.go, internal/content/*_test.go |
| FR-ADM-07 | `openspec/specs/admin/spec.md` | admin | admin, content | internal/admin/*_test.go, internal/content/*_test.go |
| FR-ADM-08 | `openspec/specs/admin/spec.md` | admin | admin, content | internal/admin/*_test.go, internal/content/*_test.go |
| FR-ADM-09 | `openspec/specs/admin/spec.md` | admin | admin, content | internal/admin/*_test.go, internal/content/*_test.go |
| FR-ADM-10 | `openspec/specs/admin/spec.md` | admin | admin, content | internal/admin/*_test.go, internal/content/*_test.go |
| FR-ADM-11 | `openspec/specs/admin/spec.md` | admin | admin, content | internal/admin/*_test.go, internal/content/*_test.go |
| FR-ADM-12 | `openspec/specs/admin/spec.md` | admin | admin, content | internal/admin/*_test.go, internal/content/*_test.go |
| FR-AI-01 | `openspec/specs/ai/spec.md` | ai | ai, learning, review | internal/ai/*_test.go, internal/learning/*_test.go, internal/review/*_test.go |
| FR-AI-02 | `openspec/specs/ai/spec.md` | ai | ai, learning, review | internal/ai/*_test.go, internal/learning/*_test.go, internal/review/*_test.go |
| FR-AI-03 | `openspec/specs/ai/spec.md` | ai | ai, learning, review | internal/ai/*_test.go, internal/learning/*_test.go, internal/review/*_test.go |
| FR-AI-04 | `openspec/specs/ai/spec.md` | ai | ai, learning, review | internal/ai/*_test.go, internal/learning/*_test.go, internal/review/*_test.go |
| FR-AI-05 | `openspec/specs/ai/spec.md` | ai | ai, learning, review | internal/ai/*_test.go, internal/learning/*_test.go, internal/review/*_test.go |
| FR-AI-06 | `openspec/specs/ai/spec.md` | ai | ai, learning, review | internal/ai/*_test.go, internal/learning/*_test.go, internal/review/*_test.go |
| FR-AI-07 | `openspec/specs/ai/spec.md` | ai | ai, learning, review | internal/ai/*_test.go, internal/learning/*_test.go, internal/review/*_test.go |
| FR-AI-08 | `openspec/specs/ai/spec.md` | ai | ai, learning, review | internal/ai/*_test.go, internal/learning/*_test.go, internal/review/*_test.go |
| FR-AI-09 | `openspec/specs/ai/spec.md` | ai | ai, learning, review | internal/ai/*_test.go, internal/learning/*_test.go, internal/review/*_test.go |
| FR-AI-10 | `openspec/specs/ai/spec.md` | ai | ai, learning, review | internal/ai/*_test.go, internal/learning/*_test.go, internal/review/*_test.go |
| FR-AI-11 | `openspec/specs/ai/spec.md` | ai | ai, learning, review | internal/ai/*_test.go, internal/learning/*_test.go, internal/review/*_test.go |
| FR-AI-12 | `openspec/specs/ai/spec.md` | ai | ai, learning, review | internal/ai/*_test.go, internal/learning/*_test.go, internal/review/*_test.go |
| FR-AUTH-01 | `openspec/specs/auth/spec.md` | auth | auth | internal/auth/*_test.go |
| FR-AUTH-02 | `openspec/specs/auth/spec.md` | auth | auth | internal/auth/*_test.go |
| FR-AUTH-03 | `openspec/specs/auth/spec.md` | auth | auth | internal/auth/*_test.go |
| FR-AUTH-04 | `openspec/specs/auth/spec.md` | auth | auth | internal/auth/*_test.go |
| FR-AUTH-05 | `openspec/specs/auth/spec.md` | auth | auth | internal/auth/*_test.go |
| FR-AUTH-06 | `openspec/specs/auth/spec.md` | auth | auth | internal/auth/*_test.go |
| FR-AUTH-07 | `openspec/specs/auth/spec.md` | auth | auth | internal/auth/*_test.go |
| FR-AUTH-08 | `openspec/specs/auth/spec.md` | auth | auth | internal/auth/*_test.go |
| FR-AUTH-09 | `openspec/specs/auth/spec.md` | auth | auth | internal/auth/*_test.go |
| FR-AUTH-10 | `openspec/specs/auth/spec.md` | auth | auth | internal/auth/*_test.go |
| FR-BILL-01 | `openspec/specs/billing/spec.md` | billing | billing | internal/billing/*_test.go |
| FR-BILL-02 | `openspec/specs/billing/spec.md` | billing | billing | internal/billing/*_test.go |
| FR-BILL-03 | `openspec/specs/billing/spec.md` | billing | billing | internal/billing/*_test.go |
| FR-BILL-04 | `openspec/specs/billing/spec.md` | billing | billing | internal/billing/*_test.go |
| FR-BILL-05 | `openspec/specs/billing/spec.md` | billing | billing | internal/billing/*_test.go |
| FR-BILL-06 | `openspec/specs/billing/spec.md` | billing | billing | internal/billing/*_test.go |
| FR-BILL-07 | `openspec/specs/billing/spec.md` | billing | billing | internal/billing/*_test.go |
| FR-BILL-08 | `openspec/specs/billing/spec.md` | billing | billing | internal/billing/*_test.go |
| FR-BILL-09 | `openspec/specs/billing/spec.md` | billing | billing | internal/billing/*_test.go |
| FR-BILL-10 | `openspec/specs/billing/spec.md` | billing | billing | internal/billing/*_test.go |
| FR-BILL-11 | `openspec/specs/billing/spec.md` | billing | billing | internal/billing/*_test.go |
| FR-CONT-01 | `openspec/specs/content/spec.md` | content | content | internal/content/*_test.go |
| FR-CONT-02 | `openspec/specs/content/spec.md` | content | content | internal/content/*_test.go |
| FR-CONT-03 | `openspec/specs/content/spec.md` | content | content | internal/content/*_test.go |
| FR-CONT-04 | `openspec/specs/content/spec.md` | content | content | internal/content/*_test.go |
| FR-CONT-05 | `openspec/specs/content/spec.md` | content | content | internal/content/*_test.go |
| FR-CONT-06 | `openspec/specs/content/spec.md` | content | content | internal/content/*_test.go |
| FR-CONT-07 | `openspec/specs/content/spec.md` | content | content | internal/content/*_test.go |
| FR-CONT-08 | `openspec/specs/content/spec.md` | content | content | internal/content/*_test.go |
| FR-CONT-09 | `openspec/specs/content/spec.md` | content | content | internal/content/*_test.go |
| FR-CONT-10 | `openspec/specs/content/spec.md` | content | content | internal/content/*_test.go |
| FR-GRADE-01 | `openspec/specs/grading/spec.md` | grading | grading | internal/grading/*_test.go |
| FR-GRADE-02 | `openspec/specs/grading/spec.md` | grading | grading | internal/grading/*_test.go |
| FR-GRADE-03 | `openspec/specs/grading/spec.md` | grading | grading | internal/grading/*_test.go |
| FR-GRADE-04 | `openspec/specs/grading/spec.md` | grading | grading | internal/grading/*_test.go |
| FR-GRADE-05 | `openspec/specs/grading/spec.md` | grading | grading | internal/grading/*_test.go |
| FR-GRADE-06 | `openspec/specs/grading/spec.md` | grading | grading | internal/grading/*_test.go |
| FR-GRADE-07 | `openspec/specs/grading/spec.md` | grading | grading | internal/grading/*_test.go |
| FR-GRADE-08 | `openspec/specs/grading/spec.md` | grading | grading | internal/grading/*_test.go |
| FR-GRADE-09 | `openspec/specs/grading/spec.md` | grading | grading | internal/grading/*_test.go |
| FR-GRADE-10 | `openspec/specs/grading/spec.md` | grading | grading | internal/grading/*_test.go |
| FR-GRADE-11 | `openspec/specs/grading/spec.md` | grading | grading | internal/grading/*_test.go |
| FR-GRADE-12 | `openspec/specs/grading/spec.md` | grading | grading | internal/grading/*_test.go |
| FR-GRADE-13 | `openspec/specs/grading/spec.md` | grading | grading | internal/grading/*_test.go |
| FR-GRADE-20 | `openspec/specs/grading/spec.md` | grading | grading | internal/grading/*_test.go |
| FR-GRADE-21 | `openspec/specs/grading/spec.md` | grading | grading | internal/grading/*_test.go |
| FR-GRADE-22 | `openspec/specs/grading/spec.md` | grading | grading | internal/grading/*_test.go |
| FR-GRADE-23 | `openspec/specs/grading/spec.md` | grading | grading | internal/grading/*_test.go |
| FR-GRADE-24 | `openspec/specs/grading/spec.md` | grading | grading | internal/grading/*_test.go |
| FR-GRADE-25 | `openspec/specs/grading/spec.md` | grading | grading | internal/grading/*_test.go |
| FR-GRADE-26 | `openspec/specs/grading/spec.md` | grading | grading | internal/grading/*_test.go |
| FR-IMP-01 | `openspec/specs/content/spec.md` | content | content/fipi | internal/content/fipi/*_test.go |
| FR-IMP-02 | `openspec/specs/content/spec.md` | content | content/fipi | internal/content/fipi/*_test.go |
| FR-IMP-03 | `openspec/specs/content/spec.md` | content | content/fipi | internal/content/fipi/*_test.go |
| FR-IMP-04 | `openspec/specs/content/spec.md` | content | content/fipi | internal/content/fipi/*_test.go |
| FR-IMP-05 | `openspec/specs/content/spec.md` | content | content/fipi | internal/content/fipi/*_test.go |
| FR-IMP-06 | `openspec/specs/content/spec.md` | content | content/fipi | internal/content/fipi/*_test.go |
| FR-IMP-07 | `openspec/specs/content/spec.md` | content | content/fipi | internal/content/fipi/*_test.go |
| FR-LEARN-01 | `openspec/specs/learning/spec.md` | learning | learning | internal/learning/*_test.go |
| FR-LEARN-02 | `openspec/specs/learning/spec.md` | learning | learning | internal/learning/*_test.go |
| FR-LEARN-03 | `openspec/specs/learning/spec.md` | learning | learning | internal/learning/*_test.go |
| FR-LEARN-04 | `openspec/specs/learning/spec.md` | learning | learning | internal/learning/*_test.go |
| FR-LEARN-05 | `openspec/specs/learning/spec.md` | learning | learning | internal/learning/*_test.go |
| FR-LEARN-06 | `openspec/specs/learning/spec.md` | learning | learning | internal/learning/*_test.go |
| FR-LEARN-07 | `openspec/specs/learning/spec.md` | learning | learning | internal/learning/*_test.go |
| FR-LEARN-08 | `openspec/specs/learning/spec.md` | learning | learning | internal/learning/*_test.go |
| FR-LEARN-09 | `openspec/specs/learning/spec.md` | learning | learning | internal/learning/*_test.go |
| FR-LEARN-10 | `openspec/specs/learning/spec.md` | learning | learning | internal/learning/*_test.go |
| FR-LEARN-11 | `openspec/specs/learning/spec.md` | learning | learning | internal/learning/*_test.go |
| FR-LEARN-12 | `openspec/specs/learning/spec.md` | learning | learning | internal/learning/*_test.go |
| FR-NOTIF-01 | `openspec/specs/notify/spec.md` | notify | notify | internal/notify/*_test.go |
| FR-NOTIF-02 | `openspec/specs/notify/spec.md` | notify | notify | internal/notify/*_test.go |
| FR-NOTIF-03 | `openspec/specs/notify/spec.md` | notify | notify | internal/notify/*_test.go |
| FR-NOTIF-04 | `openspec/specs/notify/spec.md` | notify | notify | internal/notify/*_test.go |
| FR-NOTIF-05 | `openspec/specs/notify/spec.md` | notify | notify | internal/notify/*_test.go |
| FR-NOTIF-06 | `openspec/specs/notify/spec.md` | notify | notify | internal/notify/*_test.go |
| FR-NOTIF-07 | `openspec/specs/notify/spec.md` | notify | notify | internal/notify/*_test.go |
| FR-PAR-01 | `openspec/specs/parent/spec.md` | parent | parent | internal/parent/*_test.go |
| FR-PAR-02 | `openspec/specs/parent/spec.md` | parent | parent | internal/parent/*_test.go |
| FR-PAR-03 | `openspec/specs/parent/spec.md` | parent | parent | internal/parent/*_test.go |
| FR-PAR-04 | `openspec/specs/parent/spec.md` | parent | parent | internal/parent/*_test.go |
| FR-PAR-05 | `openspec/specs/parent/spec.md` | parent | parent | internal/parent/*_test.go |
| FR-PAR-06 | `openspec/specs/parent/spec.md` | parent | parent | internal/parent/*_test.go |
| FR-PAR-07 | `openspec/specs/parent/spec.md` | parent | parent | internal/parent/*_test.go |
| FR-PROF-01 | `openspec/specs/profile/spec.md` | profile | profile | internal/profile/*_test.go |
| FR-PROF-02 | `openspec/specs/profile/spec.md` | profile | profile | internal/profile/*_test.go |
| FR-PROF-03 | `openspec/specs/profile/spec.md` | profile | profile | internal/profile/*_test.go |
| FR-PROF-04 | `openspec/specs/profile/spec.md` | profile | profile | internal/profile/*_test.go |
| FR-PROF-05 | `openspec/specs/profile/spec.md` | profile | profile | internal/profile/*_test.go |
| FR-PROF-06 | `openspec/specs/profile/spec.md` | profile | profile | internal/profile/*_test.go |
| FR-PROG-01 | `openspec/specs/progress/spec.md` | progress | progress | internal/progress/*_test.go |
| FR-PROG-02 | `openspec/specs/progress/spec.md` | progress | progress | internal/progress/*_test.go |
| FR-PROG-03 | `openspec/specs/progress/spec.md` | progress | progress | internal/progress/*_test.go |
| FR-PROG-04 | `openspec/specs/progress/spec.md` | progress | progress | internal/progress/*_test.go |
| FR-PROG-05 | `openspec/specs/progress/spec.md` | progress | progress | internal/progress/*_test.go |
| FR-PROG-06 | `openspec/specs/progress/spec.md` | progress | progress | internal/progress/*_test.go |
| FR-PROG-07 | `openspec/specs/progress/spec.md` | progress | progress | internal/progress/*_test.go |
| FR-PUB-01 | `openspec/specs/public-site/spec.md` | public-site | publicsite | internal/publicsite/*_test.go |
| FR-PUB-02 | `openspec/specs/public-site/spec.md` | public-site | publicsite | internal/publicsite/*_test.go |
| FR-PUB-03 | `openspec/specs/public-site/spec.md` | public-site | publicsite | internal/publicsite/*_test.go |
| FR-PUB-04 | `openspec/specs/public-site/spec.md` | public-site | publicsite | internal/publicsite/*_test.go |
| FR-PUB-05 | `openspec/specs/public-site/spec.md` | public-site | publicsite | internal/publicsite/*_test.go |
| FR-PUB-06 | `openspec/specs/public-site/spec.md` | public-site | publicsite | internal/publicsite/*_test.go |
| FR-PUB-07 | `openspec/specs/public-site/spec.md` | public-site | publicsite | internal/publicsite/*_test.go |
| FR-PUB-08 | `openspec/specs/public-site/spec.md` | public-site | publicsite | internal/publicsite/*_test.go |
| FR-REV-01 | `openspec/specs/review/spec.md` | review | review | internal/review/*_test.go |
| FR-REV-02 | `openspec/specs/review/spec.md` | review | review | internal/review/*_test.go |
| FR-REV-03 | `openspec/specs/review/spec.md` | review | review | internal/review/*_test.go |
| FR-REV-04 | `openspec/specs/review/spec.md` | review | review | internal/review/*_test.go |
| FR-REV-05 | `openspec/specs/review/spec.md` | review | review | internal/review/*_test.go |
| FR-REV-06 | `openspec/specs/review/spec.md` | review | review | internal/review/*_test.go |
| FR-REV-07 | `openspec/specs/review/spec.md` | review | review | internal/review/*_test.go |
| FR-REV-08 | `openspec/specs/review/spec.md` | review | review | internal/review/*_test.go |
| FR-REV-09 | `openspec/specs/review/spec.md` | review | review | internal/review/*_test.go |
| NFR-01 | `openspec/specs/platform-foundation/spec.md` | platform-foundation | loadtest, publicsite | cmd/loadtest, docs/operations.md |
| NFR-02 | `openspec/specs/platform-foundation/spec.md` | platform-foundation | httpserver, loadtest | cmd/loadtest, docs/operations.md |
| NFR-03 | `openspec/specs/platform-foundation/spec.md` | platform-foundation | learning, loadtest | cmd/loadtest, docs/operations.md |
| NFR-04 | `openspec/specs/platform-foundation/spec.md` | platform-foundation | learning, loadtest | cmd/loadtest, docs/operations.md |
| NFR-05 | `openspec/specs/platform-foundation/spec.md` | platform-foundation | ai, learning | internal/ai/*_test.go, internal/learning/*_test.go |
| NFR-06 | `openspec/specs/platform-foundation/spec.md` | public-site | publicsite | internal/publicsite/*_test.go |
| NFR-07 | `openspec/specs/platform-foundation/spec.md` | learning | content, learning | internal/content/*_test.go, internal/learning/*_test.go |
| NFR-10 | `openspec/specs/platform-foundation/spec.md` | maintenance | maintenance, httpserver | internal/maintenance/*_test.go, docs/operations.md |
| NFR-11 | `openspec/specs/platform-foundation/spec.md` | maintenance | maintenance | internal/maintenance/*_test.go, docs/operations.md |
| NFR-12 | `openspec/specs/platform-foundation/spec.md` | ai | ai, learning | internal/ai/*_test.go, internal/learning/*_test.go |
| NFR-13 | `openspec/specs/platform-foundation/spec.md` | billing | billing | internal/billing/*_test.go |
| NFR-20 | `openspec/specs/platform-foundation/spec.md` | platform-foundation | logging, httpserver | internal/shared/logging/*_test.go, internal/shared/httpserver/*_test.go |
| NFR-21 | `openspec/specs/platform-foundation/spec.md` | platform-foundation | httpserver | internal/shared/httpserver/*_test.go |
| NFR-22 | `openspec/specs/platform-foundation/spec.md` | platform-foundation | metrics, httpserver | internal/shared/metrics/*_test.go |
| NFR-23 | `openspec/specs/platform-foundation/spec.md` | platform-foundation | httpserver | internal/shared/httpserver/*_test.go |
| NFR-24 | `openspec/specs/platform-foundation/spec.md` | platform-foundation | metrics, docker/prometheus | internal/shared/metrics/*_test.go, docker/prometheus/alerts.yml |
| NFR-30 | `openspec/specs/ui-design-system/spec.md` | ui-design-system | render, publicsite | internal/shared/render/*_test.go, internal/publicsite/*_test.go |
| NFR-31 | `openspec/specs/ui-design-system/spec.md` | ui-design-system | render, ui | internal/shared/render/ui/*_test.go |
| NFR-32 | `openspec/specs/ui-design-system/spec.md` | ui-design-system | render, publicsite | internal/shared/render/*_test.go, internal/publicsite/*_test.go |
| NFR-33 | `openspec/specs/ui-design-system/spec.md` | platform-foundation | render, publicsite | internal/shared/render/*_test.go, internal/publicsite/*_test.go |
| NFR-40 | `openspec/specs/maintenance/spec.md` | maintenance | maintenance | internal/maintenance/*_test.go |
| NFR-41 | `openspec/specs/maintenance/spec.md` | maintenance | scripts/verify-restore.sh | scripts/verify-restore.sh, docs/operations.md |
| NFR-42 | `openspec/specs/maintenance/spec.md` | maintenance | maintenance, storage | internal/maintenance/*_test.go, internal/shared/storage/*_test.go |
| NFR-43 | `openspec/specs/maintenance/spec.md` | maintenance | maintenance, config | internal/maintenance/*_test.go, internal/shared/config/*_test.go |
| SEC-AUD-01 | `openspec/specs/admin/spec.md` | admin | admin | internal/admin/*_test.go |
| SEC-AUD-02 | `openspec/specs/admin/spec.md` | admin | admin | internal/admin/*_test.go |
| SEC-AUD-03 | `openspec/specs/admin/spec.md` | admin | admin | internal/admin/*_test.go |
| SEC-AUD-04 | `openspec/specs/admin/spec.md` | admin | admin | internal/admin/*_test.go |
| SEC-AUTH-01 | `openspec/specs/auth/spec.md` | auth | auth | internal/auth/*_test.go |
| SEC-AUTH-02 | `openspec/specs/auth/spec.md` | auth | auth | internal/auth/*_test.go |
| SEC-AUTH-03 | `openspec/specs/auth/spec.md` | auth | auth | internal/auth/*_test.go |
| SEC-AUTH-04 | `openspec/specs/auth/spec.md` | auth | auth | internal/auth/*_test.go |
| SEC-AUTH-05 | `openspec/specs/auth/spec.md` | auth | auth | internal/auth/*_test.go |
| SEC-AUTH-06 | `openspec/specs/auth/spec.md` | auth | auth | internal/auth/*_test.go |
| SEC-PAY-01 | `openspec/specs/billing/spec.md` | billing | billing | internal/billing/*_test.go |
| SEC-PAY-02 | `openspec/specs/billing/spec.md` | billing | billing | internal/billing/*_test.go |
| SEC-PAY-03 | `openspec/specs/billing/spec.md` | billing | billing | internal/billing/*_test.go |
| SEC-PAY-04 | `openspec/specs/billing/spec.md` | billing | billing | internal/billing/*_test.go |
| SEC-PAY-05 | `openspec/specs/billing/spec.md` | billing | billing | internal/billing/*_test.go |
| SEC-PD-01 | `openspec/specs/profile/spec.md` | profile | profile, notify, auth | internal/profile/*_test.go, internal/notify/*_test.go, internal/auth/*_test.go |
| SEC-PD-02 | `openspec/specs/profile/spec.md` | profile | profile, notify, auth | internal/profile/*_test.go, internal/notify/*_test.go, internal/auth/*_test.go |
| SEC-PD-03 | `openspec/specs/profile/spec.md` | profile | profile, notify, auth | internal/profile/*_test.go, internal/notify/*_test.go, internal/auth/*_test.go |
| SEC-PD-04 | `openspec/specs/profile/spec.md` | profile | profile, notify, auth | internal/profile/*_test.go, internal/notify/*_test.go, internal/auth/*_test.go |
| SEC-PD-05 | `openspec/specs/profile/spec.md` | profile | profile, notify, auth | internal/profile/*_test.go, internal/notify/*_test.go, internal/auth/*_test.go |
| SEC-PD-06 | `openspec/specs/profile/spec.md` | profile | profile, notify, auth | internal/profile/*_test.go, internal/notify/*_test.go, internal/auth/*_test.go |
| SEC-PD-07 | `openspec/specs/profile/spec.md` | profile | profile, notify, auth | internal/profile/*_test.go, internal/notify/*_test.go, internal/auth/*_test.go |
| SEC-PD-08 | `openspec/specs/profile/spec.md` | profile | profile, notify, auth | internal/profile/*_test.go, internal/notify/*_test.go, internal/auth/*_test.go |
| SEC-RBAC-01 | `openspec/specs/auth/spec.md` | auth | auth | internal/auth/*_test.go |
| SEC-RBAC-02 | `openspec/specs/auth/spec.md` | auth | auth | internal/auth/*_test.go |
| SEC-RBAC-03 | `openspec/specs/auth/spec.md` | auth | auth | internal/auth/*_test.go |
| SEC-RBAC-04 | `openspec/specs/auth/spec.md` | auth | auth | internal/auth/*_test.go |
| SEC-RBAC-05 | `openspec/specs/auth/spec.md` | auth | auth | internal/auth/*_test.go |
| SEC-WEB-01 | `openspec/specs/platform-foundation/spec.md` | platform-foundation | httpserver, markdown, render | internal/shared/httpserver/*_test.go, internal/shared/markdown/*_test.go, internal/shared/render/*_test.go |
| SEC-WEB-02 | `openspec/specs/platform-foundation/spec.md` | platform-foundation | httpserver, markdown, render | internal/shared/httpserver/*_test.go, internal/shared/markdown/*_test.go, internal/shared/render/*_test.go |
| SEC-WEB-03 | `openspec/specs/platform-foundation/spec.md` | platform-foundation | httpserver, markdown, render | internal/shared/httpserver/*_test.go, internal/shared/markdown/*_test.go, internal/shared/render/*_test.go |
| SEC-WEB-04 | `openspec/specs/platform-foundation/spec.md` | platform-foundation | httpserver, markdown, render | internal/shared/httpserver/*_test.go, internal/shared/markdown/*_test.go, internal/shared/render/*_test.go |
| SEC-WEB-05 | `openspec/specs/platform-foundation/spec.md` | platform-foundation | httpserver, markdown, render | internal/shared/httpserver/*_test.go, internal/shared/markdown/*_test.go, internal/shared/render/*_test.go |
| SEC-WEB-06 | `openspec/specs/platform-foundation/spec.md` | platform-foundation | httpserver, markdown, render | internal/shared/httpserver/*_test.go, internal/shared/markdown/*_test.go, internal/shared/render/*_test.go |
| SEC-WEB-07 | `openspec/specs/platform-foundation/spec.md` | platform-foundation | httpserver, markdown, render | internal/shared/httpserver/*_test.go, internal/shared/markdown/*_test.go, internal/shared/render/*_test.go |
| SEC-WEB-08 | `openspec/specs/platform-foundation/spec.md` | platform-foundation | httpserver, markdown, render | internal/shared/httpserver/*_test.go, internal/shared/markdown/*_test.go, internal/shared/render/*_test.go |
| UI-01 | `openspec/specs/ui-design-system/spec.md` | ui-design-system | shared/render, shared/render/ui | internal/shared/render/*_test.go, internal/shared/render/ui/*_test.go |
| UI-02 | `openspec/specs/ui-design-system/spec.md` | ui-design-system | shared/render | internal/shared/render/*_test.go |
| UI-03 | `openspec/specs/ui-design-system/spec.md` | ui-design-system | shared/render, все views | internal/shared/render/*_test.go, internal/notify/handler_test.go |
| UI-04 | `openspec/specs/ui-design-system/spec.md` | ui-design-system | shared/config, shared/render | internal/shared/config/*_test.go, internal/shared/render/*_test.go |
| UI-05 | `openspec/specs/ui-design-system/spec.md` | ui-design-system | shared/render/ui, все views | internal/shared/render/ui/*_test.go |
| UI-06 | `openspec/specs/ui-design-system/spec.md` | ui-design-system | shared/render/ui | internal/shared/render/ui/*_test.go |
| UI-07 | `openspec/specs/ui-design-system/spec.md` | ui-design-system | notify, profile, learning, progress, parent | internal/notify/handler_test.go, internal/profile/handler_test.go, internal/progress/handler_test.go |
| UI-08 | `openspec/specs/ui-design-system/spec.md` | ui-design-system | shared/render/ui | internal/shared/render/ui/*_test.go |
| UI-09 | `openspec/specs/ui-design-system/spec.md` | ui-design-system | shared/render/ui, billing | internal/shared/render/ui/*_test.go |
| UI-10 | `openspec/specs/ui-design-system/spec.md` | ui-design-system | publicsite | internal/publicsite/*_test.go |
| UI-11 | `openspec/specs/ui-design-system/spec.md` | ui-design-system | publicsite | internal/publicsite/*_test.go |
| UI-12 | `openspec/specs/ui-design-system/spec.md` | ui-design-system | shared/render/ui, learning | internal/shared/render/ui/*_test.go, internal/learning/*_test.go |
| UI-13 | `openspec/specs/ui-design-system/spec.md` | ui-design-system | shared/render, learning | internal/shared/render/*_test.go, internal/shared/render/ui/*_test.go |
| UI-14 | `openspec/specs/ui-design-system/spec.md` | ui-design-system | shared/render/ui | internal/shared/render/ui/*_test.go |
| UI-15 | `openspec/specs/ui-design-system/spec.md` | ui-design-system | shared/render | internal/shared/render/*_test.go (CSS `:focus-visible`), ручная клавиатурная проверка |
| UI-16 | `openspec/specs/ui-design-system/spec.md` | ui-design-system | shared/render | internal/shared/render/*_test.go (контраст ≥ 4.5), тач-цели 44 px — CSS и ручная проверка |
| UI-17 | `openspec/specs/ui-design-system/spec.md` | ui-design-system | shared/render/ui, notify, parent | internal/shared/render/ui/*_test.go, internal/notify/handler_test.go |
| UI-18 | `openspec/specs/ui-design-system/spec.md` | ui-design-system | shared/render/ui | internal/shared/render/ui/*_test.go |
| UI-19 | `openspec/specs/ui-design-system/spec.md` | ui-design-system | shared/render/ui | internal/shared/render/ui/*_test.go |
| UI-20 | `openspec/specs/ui-design-system/spec.md` | ui-design-system | publicsite, notify | internal/publicsite/*_test.go, internal/notify/handler_test.go |
| UI-21 | `openspec/specs/ui-design-system/spec.md` | ui-design-system | shared/render/ui | internal/shared/render/ui/*_test.go |
| UI-22 | `openspec/specs/ui-design-system/spec.md` | ui-design-system | shared/render/ui | internal/shared/render/ui/*_test.go |

Всего требований: 228.
