# Целевая архитектура

Go-first библиотека с fluent DX. Границы и сигнатуры уточнить в M0 по реальным API Laravel Go и SDK.
- Transport: go-telegram/bot, context.Context, timeout, typed results/errors. Не дублировать SDK models.
- Fluent API: bot/chat, plain/HTML, inline keyboards, send/edit, независимые builders.
- Webhooks: проверка секрета и bot identity до dispatch, bounded JSON, typed updates, явная регистрация command/action. Без reflection dispatch произвольных имён и автоматического сохранения неизвестных чатов.
- Persistence: Laravel Go models/migrations для bot/chat. Недеструктивная проверка существующей схемы библиотеки. Не строить ORM.
- Integration: registration/config/routes и notification API по потребностям приложения. OIDC, приглашения, ownership, scheduling, delivery idempotency и бизнес-правила остаются в приложении.
- Testing: table-driven, fake/httptest, wire payload assertions, isolated PostgreSQL, race.
- Security: fail closed, typed callback codec, IDs без потери точности, errors HTTP/API, cancellation, никакого автоматического повторения sendMessage при неоднозначном результате.

Не вводить слои, интерфейсы и пакеты без реальной необходимости.

Пакет самостоятельный: webhook URL предоставляет Go API, без PHP URL aliases, redirect/rewrite middleware и требований к импорту старых данных.

M6 scope: DefStudio functional parity; Go SDK native models, handlers, middleware, polling and lifecycle where supported. Сохранять authenticated ingress и legacy Go contracts; не создавать параллельный dispatcher/HTTP transport. Upstream gaps фиксировать отдельно.
