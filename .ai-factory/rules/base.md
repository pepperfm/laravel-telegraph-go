# Go engineering

- Context для I/O, явные ошибки с %w, errors.Is/As, проверяемые type assertions. Без panic в обычном пути.
- Без утечек body/goroutine, races, скрытого global mutable state. Проверять cancellation и resource lifetime.
- Минимальный публичный API, короткие функции, читаемые имена, GoDoc для exported API.
- Не дублировать SDK models; не использовать map[string]any вместо известных типов.
- Без токенов в логах/ошибках/fixtures. Constant-time webhook auth, action allowlist, ограничения размера, callback data в байтах.
- Table-driven tests, негативные случаи, wire payload, race. Не ходить в настоящий Telegram.
- Quality gates из AGENTS.md обязательны.
