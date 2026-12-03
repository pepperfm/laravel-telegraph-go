# Laravel Telegraph Go

Go-first fluent Telegram Bot API integration для Laravel Go поверх github.com/go-telegram/bot, inspired by DefStudio Telegraph.
Реализованы M0–M2: Go-модуль, SDK tests, Laravel Go package registration, PostgreSQL bot/chat persistence с недеструктивным schema adoption, fluent messaging и inline keyboards, legacy callback codec, typed delivery errors. Go 1.27.4 minimum, go.laravel.com v0.1.0, go-telegram/bot v1.31.1. См. docs/foundation.md, docs/persistence.md и docs/messaging.md. Webhooks и notifications ещё не реализованы.
Источники: https://github.com/go-telegram/bot, https://github.com/defstudio/telegraph, https://github.com/pepperfm/laravel-telegraph-rust (ориентир DX).
0.1.0 — базовые библиотечные контракты для интеграции с Laravel Go: сообщения, клавиатуры, webhooks, bot/chat persistence и совместимость с legacy Telegraph. Детали частных потребителей хранятся только в локальном контексте.
1.0.0 — полный адаптер публичной функциональности закреплённой версии go-telegram/bot с матрицей покрытия и стабильным API.
Не цели: дублировать SDK, переносить доменную логику потребителей или строить собственный ORM/framework.
