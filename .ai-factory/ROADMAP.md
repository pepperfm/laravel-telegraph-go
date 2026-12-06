# Roadmap

Все этапы запланированы. Детальные планы — отдельно через aif-plan.

## v0.1.0 — Laravel Go integration MVP
- [x] M0 Foundation: проверить и закрепить SDK/Laravel Go API/versions, go.mod/go.sum, MIT license и upstream notices, package layout, test seam и gates; сверить локальный scope MVP.
- [x] M1 Bot/chat persistence: модели, связи, lookup/create, регистрация сервиса и конфигурации, миграции и недеструктивная проверка схемы; isolated PostgreSQL roundtrip.
- [x] M2 Messaging/keyboards: plain/HTML, disable preview, inline rows/flatten, URL/action/param, callback codec, sendMessage, editMessageText, editMessageReplyMarkup, answerCallbackQuery, typed errors/results/message ID, payload tests.
- [x] M3 Webhooks: register/delete/info по реальному контракту, secret authentication, bot resolution, /start с параметром, callback dispatch по allowlist, update/message/from/chat context, unknown chat policy, malformed/unauthorized input.
- [x] M4 Integration parity: deep links, notifications, callback flows, fake/error behavior, callback payload и persistence. Проверка через нейтральный изолированный consumer fixture/локальную зависимость, без общей БД. Бизнес-логика остаётся у потребителя. Непроверенные app-level сценарии отмечать отдельно в локальном контексте.
- [x] M5 Release 0.1.0: все MVP contracts покрыты, full gates/race/vulnerability scan, README/examples, limitations, compatibility matrix, changelog, license, review/verify. Tag/publish по запросу.

## v0.2.0 — Laravel Go compatibility update
- [x] M6.0 Compatibility release: Laravel Go v0.2.0, адаптация writer context, регрессии MVP, документация и проверка независимой установки. Без расширения SDK scope.

## v1.0.0 — стабильный Go API, согласованный scope

Решение 2026-12-06: релиз 1.0.0 допускает 11 документированных upstream/API gaps. M7/M8 остаются открыты до полного паритета; без параллельного транспорта и ослабления строгого make parity.
- [x] M6 Inventory: freeze SDK v1.31.1 и DefStudio v1.73.0; полные source inventories, функциональные группы, явные behavioral contracts и endpoint mapping, независимые inventory/coverage gates. SDK-only extras не обязательны для 1.0.
- [ ] M7 Typed/fluent API: сообщения, клавиатуры, медиа, чаты, участники, топики, команды, polls/quiz, inline, payments, games, rich и business; native SDK types. См. docs/telegraph-parity.json.
- [ ] M8 Integration parity: native SDK routing/lifecycle/options, webhooks/polling, storage, notifications, queue, fakes, CLI, framework integration; resolve upstream gaps manual polling/custom endpoint, сохранить Go API 0.2.x.
- [x] M9 Release readiness 1.0.0: согласованный scope 92/103, отдельный release-parity gate, make verify, документация ограничений и migration guide. Публикация через Git tag v1.0.0 по запросу.

## v1.0.1 — source organization

- [x] Consolidate files by responsibility while preserving public API, implementation and test declarations; group examples and regressions, relocate the independent consumer fixture. Release scope unchanged.

## После 1.0.0 — upstream parity follow-up
- [ ] Повторно проверить 9 M7 и 2 M8 SDK/API gaps после обновления SDK; добавлять совместимо в минорных версиях, несовместимые изменения требуют следующего major. Строгий make parity остаётся критерием закрытия M7/M8.

Scope: самостоятельный адаптер Go SDK для Laravel Go. Обратная совместимость с PHP Telegraph (URL, импорт старых схем, старые callback payload) не требуется; compatibility между опубликованными версиями Go-пакета — отдельный контракт.
