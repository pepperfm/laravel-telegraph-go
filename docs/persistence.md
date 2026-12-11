# Bot and chat persistence

Requires PostgreSQL and Laravel Go v0.3.0 for the 1.1.0 release (v0.2.0 for the 1.0.1 release). Register `telegraph.New()` in
`laravel.Options.Packages` and the Laravel PostgreSQL driver in
`Options.Drivers`. The library uses the application's connection and
configuration. It adds no environment variables, network calls or workers.

```go
options := laravel.Options{
    Packages: []laravel.Package{telegraph.New()},
    Drivers:  []db.Driver{postgres.Driver},
}
```

## Migration and existing schemas

Before running the application's migrations, call `telegraph.Preflight(ctx)`
with a Laravel database context on the target PostgreSQL writer. This accepts
an empty schema without an already recorded package migration, or a compatible
pair of existing tables in the current schema. A partial or incompatible
schema fails closed. Then run the standard Laravel Go migrator; the package
registers one forward-only transactional migration. Do not use migrate:fresh
on existing data. The migration does not rewrite migration history or delete
existing rows. This schema check does not promise PHP compatibility or import. A failed Run rolls back that migration, not earlier migrations.

The schema uses bigint sequence/identity-backed primary keys, varchar(255)
token and chat ID, nullable name/timestamps, unique bot token, unique
(chat_id, telegraph_bot_id) and a validated cascading foreign key.
Chat IDs remain strings; no float conversion. Unexpected column layouts,
missing keys/defaults and incompatible unique indexes are rejected. Ordinary
non-unique indexes are allowed. Additional unique indexes are accepted only
when they repeat a supported key without expressions or predicates.
Identifier columns and unique indexes must use deterministic collations;
unsupported table constraints (including additional CHECK, exclusion,
outgoing foreign keys and deferrable constraints) are rejected. Incoming
foreign keys from other tables are allowed. The validator checks the
supported table contract; it does not analyze arbitrary custom triggers,
policies or SQL expressions. Schema changes must be performed with writers
stopped; reopen application connections after DDL.
Run adoption/preflight with application writers stopped and no concurrent
schema or sequence changes. The migration role needs SELECT on both ID
sequences. The preflight and adoption migration read sequence state without
advancing it, including is_called; the next ID must exceed the maximum
stored ID. Ascending increment-1, non-cycling, cache-1 sequences with simple
schema/sequence identifiers are supported. An incompatible or exhausted
sequence is rejected, never reset automatically. Runtime Store initialization
validates schema structure, not live sequence positions, and does not
require sequence SELECT privileges just for that validation.

Back up existing databases before deployment and explicitly resolve schema
drift; the library does not repair sequences, foreign keys or data automatically.

## Usage

Use a Laravel request or application context. The store is bound to the
connection it was opened on and joins its active transaction. Persistence
queries and preflight use Laravel Go's writer connection rather than read
replicas, so credential lookups do not accept stale replica data. Opening it
validates the schema independently of migration history.

```go
store, err := telegraph.From(ctx).Store(ctx)
if err != nil {
    return err
}
bot, _, err := store.FirstOrCreateBot(ctx, token, nil)
if err != nil {
    return err
}
chat, _, err := store.FirstOrCreateChat(ctx, bot.ID, chatID, nil)
if err != nil {
    return err
}
```

FindBot, FindBotByToken, FindChat and FindChatByID do not create rows.
FindChatByID requires the bot ID as well as the internal chat row ID; a
foreign row returns sql.ErrNoRows. ListChats returns an ordered, bot-scoped
list, including an empty slice for a scope with no chats. Both use the same
writer/transaction context. The native models expose Bot.Chats and Chat.Bot
relations. Routes use the internal bot ID and a distinct webhook secret,
not a token-bearing route key. Existing nullable names are unchanged.
See [Scoped storage](storage.md) for per-entity state. FirstOrCreate methods
return the row, created flag and error; existing names and IDs are preserved.
The framework's FirstOrCreate handles unique-key contention.
Token lookup verifies the exact returned token in Go using constant-time
comparison, and chat lookup verifies both identifiers. Mismatched results
are never returned as successful lookups (sql.ErrNoRows) or creates
(ErrSchema), even if a database collation changes after Store initialization. Explicitly
associate a chat only after the application's authorization policy permits it.
Missing rows match sql.ErrNoRows; invalid arguments, incompatible schema and
database failures have distinct sentinel errors. Cancellation is preserved.
The Bot.Token field is sensitive; direct access is intentional, JSON and
formatted Bot values omit it. Do not log raw database errors or credentials.

## Tests

`make check` performs static checks and unit tests without a database.
`make integration` starts a private temporary PostgreSQL cluster using
initdb/pg_ctl/psql (PostgreSQL with ICU support), a Unix socket, an unprivileged database owner and no TCP
listener. Python 3 and a C compiler are needed. It verifies isolation,
requires every integration scenario to run with race enabled and removes
the owned cluster on exit. No existing server, DSN or .env is used.
`make verify` includes the integration target. Missing tooling or failed
cleanup is a failed verification.
