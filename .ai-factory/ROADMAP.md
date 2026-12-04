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

## v1.0.0 — полный адаптер go-telegram/bot
- [ ] M6 Inventory: зафиксировать совместимую версию SDK; все exported client operations, handlers/update/lifecycle/config capabilities и ограничения. Каждая строка имеет adapter API, tests, docs, status.
- [ ] M7 Typed/fluent API: media/files, message variants/edit/delete/forward/copy, replies/keyboards, chats/members/admin, inline, payments и всё остальное по фактической матрице SDK.
- [ ] M8 Integration parity: update routing, lifecycle, polling/webhooks, options, upstream errors/context, advanced features. Tests/docs каждой строки; совместимость 0.2.x либо migration guide; учесть опубликованные 0.1.x.
- [ ] M9 Release 1.0.0: ноль неподтверждённых/пропущенных SDK capabilities закреплённого scope, стабильный API, docs/examples, security/race/full gates, migration guide/changelog. Будущие версии SDK — отдельная работа.

Scope: самостоятельный адаптер Go SDK для Laravel Go. Обратная совместимость с PHP Telegraph (URL, импорт старых схем, старые callback payload) не требуется; compatibility между опубликованными версиями Go-пакета — отдельный контракт.
