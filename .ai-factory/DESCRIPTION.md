# Laravel Telegraph Go

Go-first fluent Telegram Bot API integration для Laravel Go поверх github.com/go-telegram/bot, inspired by DefStudio Telegraph.
Реализованы M0–M4: Go-модуль, SDK tests, Laravel Go package registration, PostgreSQL bot/chat persistence, fluent messaging, inline keyboards, callback codec, typed delivery errors, secure webhook management и synchronous explicit dispatch, deep links, native Laravel Go notification channel и независимый consumer module. Go 1.27.4 minimum, go.laravel.com v0.2.0, go-telegram/bot v1.31.1. См. docs/foundation.md, docs/persistence.md, docs/messaging.md docs/webhooks.md, docs/notifications.md и docs/mvp-contracts.md.
Источники: https://github.com/go-telegram/bot, https://github.com/defstudio/telegraph, https://github.com/pepperfm/laravel-telegraph-rust (ориентир DX).
0.1.0 — базовые библиотечные контракты для интеграции с Laravel Go: сообщения, клавиатуры, webhooks, bot/chat persistence и собственные Go API. Обратная совместимость с PHP не требуется. Детали частных потребителей хранятся только в локальном контексте.
1.0.0 — функциональный паритет DefStudio Telegraph v1.73.0, Go-first API поверх go-telegram/bot v1.31.1. Полный SDK inventory видим, дополнительные SDK-only операции развиваются по необходимости.
Не цели: дублировать SDK, переносить доменную логику потребителей или строить собственный ORM/framework.
