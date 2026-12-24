## 1. Модуль content

- [x] 1.1 Добавить в `internal/content/entity.go` значение `TheoryStatePublishedWithDraft = "published_with_draft"`; проверить сборку `go test ./internal/content`.
- [x] 1.2 В `listKimTopicCodesQuery` (`internal/content/repository_catalog.go`) и `listKimFopNodeTopicLinksQuery` (`internal/content/repository_kim_fop.go`) добавить ветвь `published_with_draft`: при непустой активной опубликованной версии и наличии черновика с `version > active.version`; при пустой активной версии `empty` имеет приоритет; проверить `go test ./internal/content`.
- [x] 1.3 Расширить unit-тесты разбора и группировки состояний (`kim_topic_codes_test.go`, `repository_kim_fop_test.go`) значением `published_with_draft`; проверить `go test ./internal/content`.
- [x] 1.4 Дополнить интеграционные тесты `kim_topic_theory_integration_test.go` и `kim_fop_leaf_topic_links_integration_test.go` сценариями: `published_with_draft`, черновик старше действующей опубликованной, пустая опубликованная версия с более поздним черновиком остаётся `empty`; проверить `TEST_DATABASE_URL=... go test ./internal/content -run 'KimTopicTheory|KimFopLeafTopicLinks'`.

## 2. Модуль admin

- [x] 2.1 Обновить unit- и handler-тесты DTO списка номеров КИМ (`internal/admin/dto_test.go`, `kim_numbers_handler_test.go`, `kim_numbers_integration_test.go`), добавив строку `published_with_draft` в `theory_state`; проверить `go test ./internal/admin`.

## 3. Админка

- [x] 3.1 В `web/admin/src/views/KimNumbersView.vue` добавить `published_with_draft` в `theoryStateTitles` («Теория опубликована, есть более новый черновик») и ветку класса `kim-topic-link--published-draft` в `topicLinkClass`; проверить сборку `npm run build` в `web/admin`.
- [x] 3.2 В `web/admin/src/style.css` добавить синие токены `--admin-theory-draft-bg/border/color` и класс `.kim-topic-link--published-draft` с контрастом текста не ниже 4.5:1; проверить отображение состояний, наведения, фокуса и подсказки в браузере.

## 4. Справка и согласование спек

- [x] 4.1 Обновить `internal/help/docs/admin-kim-numbers.md`: синий фон и подсказка «Теория опубликована, есть более новый черновик» для `published_with_draft` в колонке «Темы» и у листовых элементов ФОП, приоритет красного `empty` и правило «более поздний черновик»; проверить `go test ./internal/help`.
- [x] 4.2 После архивации изменения `kim-fop-leaf-topic-links` синхронизировать требование о связанных темах листовых узлов ФОП: заменить «более новая черновая версия MUST NOT менять состояние» на правило `published_with_draft` и синюю подсветку, чтобы основные спеки не противоречили друг другу.

## 5. Проверка

- [x] 5.1 Прогнать `openspec validate kim-topic-newer-draft-indicator --strict`, `go test ./internal/content ./internal/admin ./internal/help` и убедиться, что миграции не требуются, а число SQL-запросов списка номеров КИМ не изменилось.
