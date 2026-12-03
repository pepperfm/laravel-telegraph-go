# Laravel Telegraph Go

Go-first fluent Telegram Bot API integration для Laravel Go поверх github.com/go-telegram/bot, inspired by DefStudio Telegraph.
Создан Go-модуль и изолированные SDK smoke tests; публичный API и релизы отсутствуют. Go 1.27.4 (минимальная версия модуля; исправления безопасности stdlib), go.laravel.com v0.1.0 — начальная целевая версия. SDK v1.31.1 закреплён в go.mod/go.sum; Laravel Go v0.1.0 изучен, интеграция отложена до M1. См. docs/foundation.md. PostgreSQL — обязательная совместимость для MVP.
Источники: https://github.com/go-telegram/bot, https://github.com/defstudio/telegraph, https://github.com/pepperfm/laravel-telegraph-rust (ориентир DX).
0.1.0 — базовые библиотечные контракты для интеграции с Laravel Go: сообщения, клавиатуры, webhooks, bot/chat persistence и совместимость с legacy Telegraph. Детали частных потребителей хранятся только в локальном контексте.
1.0.0 — полный адаптер публичной функциональности закреплённой версии go-telegram/bot с матрицей покрытия и стабильным API.
Не цели: дублировать SDK, переносить доменную логику потребителей или строить собственный ORM/framework.
