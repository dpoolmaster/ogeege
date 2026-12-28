## 1. Неизвестный номер КИМ

- [x] 1.1 В `Service.Bank` не сбрасывать `KimNumber` при `content.ErrNotFound`, сохранять значение в `page.Filter` и формировать пустую выдачу без запроса заданий; проверить `go test ./internal/publicsite -run TestBankUnknownKim`
- [x] 1.2 Заменить `TestBankDropsKimNumberFromAnotherExam` в `internal/publicsite/service_test.go` тестом на сохранение номера КИМ и пустой список заданий; проверить `go test ./internal/publicsite`
- [x] 1.3 Добавить в `internal/publicsite/handler_test.go` проверку `GET /bank?exam=oge_math&kim=999`: HTTP 200, поле `kim` содержит `999`, показано пустое состояние и нет карточек заданий; проверить `go test ./internal/publicsite`

## 2. Канонический URL фильтров

- [x] 2.1 Вынести сборку URL фильтров из `nextURL()` в общий helper `BankPage` и использовать его для канонического адреса без курсора; проверить unit-тестом в `internal/publicsite/views_test.go`
- [x] 2.2 В `Handler.Bank` для HTMX-запроса выставлять `HX-Push-Url` с каноническим URL нормализованных фильтров; проверить тестом в `handler_test.go`: при запросе с `exam=ege_math_profile&topic=<uuid чужого трека>` заголовок не содержит `topic`
- [x] 2.3 Проверить, что `go test ./internal/publicsite` проходит и `nextURL()` по-прежнему содержит `cursor` и активные фильтры

## 3. Синхронизация быстрой смены трека

- [x] 3.1 Добавить `hx-sync="this:replace"` форме фильтра в `internal/publicsite/views.templ` и выполнить `templ generate`; проверить наличие атрибута в `views_templ.go` и тестом в `views_test.go`/`handler_test.go`
- [x] 3.2 Проверить, что `go test ./internal/publicsite` и `openspec validate fix-pub03-bank-defects --strict` проходят

## 4. Повторный прогон сценария

- [x] 4.1 Пересобрать и перезапустить стенд, повторить браузерный сценарий `003 PUB-03`: `kim=999` с JS и без, смена трека с выбранной темой, быстрая смена трека на медленной сети, двойное нажатие; зафиксировать артефакты в `/tmp/auto-testing/003-PUB-03/`
- [x] 4.2 Обновить отчёт `docs/auto-testing/reports/003-PUB-03.md` и строку `003` в `docs/auto-testing/plan.md` по итогам повторного прогона
