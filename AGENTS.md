# Agent instructions

Перед работой читать .ai-factory/DESCRIPTION.md, ARCHITECTURE.md, RULES.md, rules/base.md, ROADMAP.md и при наличии .ai-factory/local/consumer-scope.md. Использовать установленные AIF skills; планы в .ai-factory/plans/ (gitignored).

## Quality gates
После появления Go-модуля на каждом implementation/fix:
- gofmt -w для изменённых Go-файлов; gofmt -l для них должен вернуть пустой вывод.
- go build ./...
- go vet ./...
- golangci-lint run ./... (v2, проектная .golangci.yml)
- go test ./... после проверки изоляции.

Full verification: повторить gates и CGO_ENABLED=1 go test -race -count=1 ./... с рабочим C compiler. Race-тесты также при изменении concurrency.
Если golangci-lint отсутствует в PATH, проверить go env GOBIN, если пустой — $(go env GOPATH)/bin.
Не ослаблять lint, исключать файлы или подавлять ошибки ради прохождения. Исключения только после явного согласования.
Перед релизом дополнительно govulncheck ./..., проверка go mod tidy без diff манифеста, docs и compile-tested examples.
Отсутствие инструмента, модуля или изоляции — BLOCKED, не PASS.
Недостающие инструменты локальной разработки агент может устанавливать самостоятельно, предварительно сообщив пользователю, что именно устанавливается и зачем. Использовать официальные источники и совместимые версии; не менять системные настройки, не применять sudo и не обновлять глобальный toolchain без отдельного согласования. Make targets сами ничего не устанавливают.

## Review
Проверять ошибки, nil, типы, resource lifetime, cancellation, concurrency, публичные контракты, безопасность, DB/callback payload и тесты. Review не меняет код без запроса fix.

## Изоляция
С M1 обязательны make integration и make verify с private disposable PostgreSQL cluster; make check остаётся без запуска БД. Проверять integration build tag также статически. Никаких пропущенных обязательных сценариев и скрытых ошибок cleanup.
Fake/httptest вместо реального Telegram. Integration tests — отдельная временная PostgreSQL database/role, не рабочая БД; Redis только при необходимости и изолированно. Не читать .env, не запускать миграции на рабочей БД. Проверить isolation до запуска тестов; при неизвестной изоляции только статические проверки.

## Релизы
0.1.0 — MVP integration parity; 1.0.0 — pinned DefStudio functional parity. SDK-only extensions are separate; no duplicate SDK transport/models/routing. Не расширять MVP заранее. Не описывать будущий API как реализованный. Локальный контекст потребителей не переносить в tracked docs, fixtures, examples, tests, patches или сообщения коммитов; использовать нейтральные синтетические данные. Commit/push/tag/publish только по запросу.


## Privacy gate (обязательно перед каждым commit/push)
- Частные требования, исследовательские заметки и производные артефакты хранить только в .ai-factory/local/ или игнорируемых планах; не архивировать их в публичные AIF artifacts.
- Перед коммитом проверить staged diff, tracked и non-ignored untracked файлы (включая имена), а также предлагаемый commit message на частные названия, пути, доменные данные и секреты. Перед push проверить весь исходящий набор коммитов и их сообщения, а не только рабочее дерево.
- Убедиться, что .ai-factory/local/ и .ai-factory/plans/ игнорируются и отсутствуют в индексе. Сверять приватные идентификаторы с локальным контекстом, если он доступен; не выводить найденные секреты в отчётах.
- При обнаружении приватного контекста или секретов не коммитить/не пушить до исправления. Не использовать реальные данные потребителя в публичных tests, fixtures, examples, docs или patches.
- Отсутствие локального контекста не препятствует обычной разработке и тестам библиотеки; не заявлять подтверждённую consumer parity без соответствующей сверки.
