# Laravel registration

Install the native package exactly once per application:
```go
options.Packages = append(options.Packages, telegraph.New())
```

New and Register are side-effect-free with respect to the database and
Telegram. They register the service and forward-only migrations.
Use Laravel's own configuration and application scope; no global facade
or extra ORM is installed. NewWithQueue is an alternative to New, not
a second package to install.

Opt into the additional integrations using native registration hooks:
```go
options.Packages = append(options.Packages,
    telegraph.NewWithQueue(telegraph.QueueOptions{}),
)
options.Register = func(r *laravel.Registrar) error {
    r.Bare(webhook.Routes)
    r.NotificationChannels(telegraph.NewNotificationChannel(nil))
    r.Commands(telegraph.ConsoleCommands(nil)...)
    return nil
}
```

Compose this callback with your existing application registration if
needed; do not overwrite unrelated application options. Construct the
webhook explicitly with a stored bot ID and a separately configured
secret. Bare routes deliberately bypass web middleware so the
adapter authenticates before reading the body. Mount only intended
bots; no automatic route or remote webhook configuration is performed.
The native queue owns the backend, worker, lifecycle and retry settings.
The package does not start workers. New does not register console
commands, notifications or standalone jobs; NewWithQueue registers only
the additional standalone job. Use the same opt-ins on dispatchers and
workers.

Use laravel.Migrations(options) to collect the package migrations and
Preflight(ctx) before applying them to a verified database. See
[Persistence](persistence.md) for schema adoption and migration rules.
Application initialization itself never creates the schema. Repeated
collection on a fresh registrar is supported; installing the package
twice is rejected by Laravel because both instances register the same
service type. Invalid nil registration and typed-nil queue transports
are rejected with ErrInvalidInput.

```go
store, err := telegraph.From(ctx).Store(ctx)
```

From follows Laravel's ServicesOf contract: it requires an application
scope and installed package, otherwise Laravel panics. Store requires a
configured DB scope, rejects nil service/context and pre-canceled context,
and validates the schema on the current writer. It preserves the
caller's active transaction. Separate application instances resolve their
own package services. Do not retain context or a process-global DB in
package registration.

The combined native integration fixture executes migration collection,
fresh migration, repeat migration, service lookup, CLI create, authenticated
Bare route, notification delivery, sync job and transactional rollback
against isolated PostgreSQL. The independent consumer module also
compiles and invokes the public API through a distinct Go module.
