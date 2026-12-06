# Console workflows

Register the optional native Laravel Go commands in the application's
Options.Commands (or Registrar.Commands):

```go
options.Commands = append(options.Commands, telegraph.ConsoleCommands(nil)...)
```

The normal Telegraph package registration and database migrations must
also be present. The commands operate on the application writer.
No additional executable or automatic background process is registered.

| Command | Required input | Optional flags |
| --- | --- | --- |
| telegraph:new-bot | bot token | --token-env=NAME, --name |
| telegraph:new-chat | --bot, --chat | --name |
| telegraph:set-webhook | --bot, --url, webhook secret | --secret-env=NAME, --max-connections=40, --drop-pending-updates |
| telegraph:unset-webhook | --bot | --drop-pending-updates |
| telegraph:debug-webhook | --bot | |

Bot is the stored positive canonical decimal Bot.ID (no leading zero,
sign, separators or base prefixes); chat is a canonical signed numeric
Telegram chat ID. No implicit selection of a sole bot is performed.
An invalid explicitly supplied bot ID fails without prompting.
Missing required input is prompted only when the framework provides
interactive input. Without it (including -n), commands return a safe error.
Secrets use Console.Secret for interactive input, or an explicitly named
environment variable for noninteractive automation. No raw token or
webhook-secret flag exists. Supply environment variables through your
deployment secret manager; do not put their actual values into shell
history or command arguments. Names of environment variables, not their
contents, are supplied on the command line.

Examples (assuming these variables are already supplied securely):

```sh
go run . telegraph:new-bot -n --token-env=TELEGRAPH_BOT_TOKEN --name=example
go run . telegraph:new-chat -n --bot=1 --chat=-100123
go run . telegraph:set-webhook -n --bot=1 --url=https://example.com/telegraph/bots/1/webhook --secret-env=TELEGRAPH_WEBHOOK_SECRET
go run . telegraph:debug-webhook -n --bot=1
go run . telegraph:unset-webhook -n --bot=1
```

New-bot/new-chat are first-or-create operations, report the local ID and
created flag, and do not change existing rows or make Telegram requests.
New-bot checks token syntax but not remote ownership; use the explicit
client Initialize API when remote verification is desired. Creating a bot
does not implicitly create a chat or configure a webhook. Set-webhook
requires the canonical bot route and separately configured webhook secret;
register the actual handler and use the same secret in application
configuration. It retains pending updates unless explicitly requested.
Unset-webhook similarly retains pending updates and does not start polling.
These are explicit operator actions, not interactive confirmation chains.

Debug prints only configured status, pending count, certificate flag and
max connections. It never prints URLs, credentials, IP addresses, or raw
Telegram response/diagnostic text. Errors preserve the package's safe
delivery and persistence contracts; the native console handles exit status.
No application .env is read by this library. A trusted custom transport,
such as FakeTransport, can be passed to ConsoleCommands for offline tests.
