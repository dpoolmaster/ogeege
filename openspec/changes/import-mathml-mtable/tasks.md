## 1. Конвертер MathML

- [x] 1.1 В `internal/content/fipi/mathml.go` добавить ветку `case "mtable": convertTable(node)` и помощники `convertTable`, `convertTableRows`, сборку спецификации колонок из `columnalign` (`left` → `l`, `center` → `c`, `right` → `r`, по умолчанию `c`, число колонок по максимальному числу `mtd` в строке); проверить сборкой `go test ./internal/content/fipi/...`.
- [x] 1.2 В `convertChildren` распознавать пару «`m:mo` с текстом `{` и следующая за ней `m:mtable`» с пропуском текстовых узлов и конвертировать её в `\begin{cases}...\end{cases}` без отдельного вывода `{`; проверить тестом на реальной разметке системы неравенств.
- [x] 1.3 В `operatorMap` добавить экранирование одиночных операторов `{` → `\{` и `}` → `\}`; проверить, что одиночные скобки дают сбалансированную формулу.

## 2. Тесты

- [x] 2.1 В `internal/content/fipi/mathml_test.go` добавить table-driven кейсы: система неравенств из реальной разметки ФИПИ (`mo {` + `mtable columnalign='left'` с двумя `mtr`) → `\begin{cases}...\\...\end{cases}`; матрица/таблица с `columnalign='left center'` → `\begin{array}{lc}1&2\\3&4\end{array}`; таблица без `columnalign` → колонки `c`; одиночные скобки → `\{x\}`.
- [x] 2.2 Добавить проверку, что результат конвертации системы и таблицы проходит `markdown.ValidateFormulas`, и убедиться, что `go test ./internal/content/fipi/... ./internal/shared/markdown/...` зелёный.

## 3. Финальная проверка

- [x] 3.1 Выполнить `go test ./internal/content/fipi/...`, `go vet ./internal/content/fipi/...` и убедиться в отсутствии регрессий существующих тестов конвертера.
- [ ] 3.2 После выкладки вернуть в обработку кнопкой «Повторить» элементы работы, упавшие с ошибкой `<m:mtable>` (например, `AA0F48`, `D2DF4D`, `244745`), и убедиться, что они проходят разбор и получают статус дальше `parsed`.
