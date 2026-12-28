## 1. Сенсорные цели меток тем

- [x] 1.1 В `internal/shared/render/assets/app.css` добавить `.v-tag-link` в сенсорные правила (`@media (pointer: coarse)`) с `min-height: 44px` и вертикальным центрированием; учесть порядок позднего правила `.v-tag-link { min-width: 0; max-width: 100% }`, чтобы итоговые размеры не перекрывались — проверить computed `min-height`/`min-width` и `getBoundingClientRect()` на `/tracks/oge_math` при 390 и 768 px с touch-эмуляцией (`pointer: coarse`).
- [x] 1.2 Проверить на 390/768/1024/1440 px отсутствие горизонтальной прокрутки и переноса длинных названий тем в метках — `document.documentElement.scrollWidth == clientWidth`, все `.v-tag-link` имеют ширину и высоту не менее 44 px на сенсорных ширинах.

## 2. Порядок заголовков лендинга

- [x] 2.1 В `LandingView` (`internal/publicsite/views.templ`) передать карточке «Факты экзамена» `TitleLevel: 2`; проверить, что после `H1` идёт `H2` и на странице нет `H3` до первого `H2`.
- [x] 2.2 Добавить unit-тест в `internal/publicsite/views_test.go` (по аналогии с `TestHomePageViewHasNoH3BeforeFirstH2`), что лендинг не содержит `h3` до первого `h2` и карточка «Факты экзамена» рендерит `h2`; `go test ./internal/publicsite/...` должен проходить.

## 3. Серверная валидация пустого ответа

- [x] 3.1 Перенести проверку пустого/пробельного ответа в `Service.CheckTask` (`internal/publicsite/service.go`) с отдельной sentinel-ошибкой (например `ErrEmptyAnswer`), чтобы она выполнялась до вычисления результата и раскрытия правильного ответа; проверить, что `ErrUnsupported` и `ErrNotFound` обрабатываются по-прежнему.
- [x] 3.2 В `TaskPage` добавить поле для ошибки поля ответа и передать его в `ui.Field.Error` в `TaskView`; в `Handler.CheckTask` (`internal/publicsite/handler.go`) при пустом ответе возвращать HTTP 422 и `TaskView` с ошибкой «Введите ответ» у поля, без `ResultPanel` и без правильного ответа.
- [x] 3.3 В `Handler.CheckTaskFragment` использовать ту же sentinel-ошибку сервиса и сохранить HTTP 422 с `TaskCheckErrorView("Введите ответ")`; убедиться, что существующий тест пустого ответа фрагмента остаётся зелёным.
- [x] 3.4 Добавить в `internal/publicsite/handler_test.go` проверки POST `/bank/<id>/check` с `answer=""` и `answer=" "`: HTTP 422, `aria-invalid="true"`, текст «Введите ответ» рядом с полем, отсутствие «Неверно» и «Правильный ответ»; `go test ./internal/publicsite/...` должен проходить.

## 4. Генерация и повторный прогон PUB-02

- [x] 4.1 Выполнить `templ generate` и убедиться, что `internal/publicsite/views_templ.go` обновлён без ручных правок; запустить `go test ./internal/publicsite/... ./internal/shared/render/...`.
- [x] 4.2 Пересобрать и перезапустить стенд, повторить проверки `002 PUB-02`: axe-core на 1440 и 390 px без `heading-order`, тач-цели с touch-эмуляцией, пустой ответ через curl/DevTools, верный и неверный ответы с HTMX, клавиатурой и без JS.
- [x] 4.3 Обновить отчёт `docs/auto-testing/reports/002-PUB-02.md`, статус строки `002` в `docs/auto-testing/plan.md` и при необходимости `fixtures.local.md` по результатам повторного прогона.
