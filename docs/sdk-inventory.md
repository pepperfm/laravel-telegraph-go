# SDK inventory and Telegraph parity (M6)

## Frozen baseline

Adapter v0.2.0 (f2abd02), Go 1.27.4 minimum, Laravel Go v0.2.0, go-telegram/bot v1.31.1 (latest resolved by the module proxy at freeze on 2026-12-05).
PHP reference: defstudio/telegraph v1.73.0, exact revision recorded in [telegraph-parity.json](telegraph-parity.json).
Both are independently versioned. Upgrades require a reviewed inventory diff, compatibility/security review and regression tests. Laravel Go versions listed in README are tested versions, not a promise of arbitrary future compatibility.

## Scope

The long-term target is **functional parity with pinned PHP Telegraph** using a Go-first API and native SDK reuse. Release 1.0.0 explicitly accepts the eleven [deferred upstream/API contracts](release.md#deferred-sdkapi-contracts). PHP signatures, facades, PSR interfaces, Eloquent internals and wire/storage compatibility with PHP are not targets. Preserve published Go APIs and storage/callback contracts; documented migration only for necessary breaking changes.
The entire SDK public surface is inventoried so new capabilities remain visible. SDK client methods not linked by any required contract are potential extensions, not promised adapter APIs. A dependency can support multiple contracts (e.g. SendMessage supports keyboard options); it does not imply multiple wrappers or competing milestone owners.

## Source and contract inventories

- [sdk-inventory.json](sdk-inventory.json): exported SDK declarations in root and models, plus individual Update fields. Functions have source signatures; type shapes have SHA-256 fingerprints, not copied DTO definitions. Examples are not library packages. Source enumeration checks build constraints, module replacement and new package drift.
- [telegraph-parity.json](telegraph-parity.json): PHP public method declarations, protected webhook handler hooks and independently extracted endpoint constants at the pinned revision. Each declaration links to a functional contract. Each Telegram endpoint with an SDK equivalent links to that exact SDK method. Explicit upstream gaps and support dependencies have their own contracts.
- Feature groups own contracts and determine M7/M8 assignment. Each contract identifies behavior, required SDK symbols and a unique named behavioral test. SDK inventory deliberately contains no status, owner, strategy or test claim: there is one source of truth for mandatory dependencies. Native DTO semantics are verified alongside the operations that use them, not in an independent models milestone.
- Baseline evidence is informational, not verified parity. Scope values describe required behavior, Go equivalent or native model strategy. Source declaration counts are not feature coverage. A reviewed semantic-links digest detects unreviewed changes to membership/ownership/dependency links; it is not proof of semantic correctness.

## Checks

`make inventory` validates the source and contract inventories, including exact endpoint links, missing/duplicate declarations, SDK source drift, inconsistent mappings and regression fixtures. `make verify` adds normal build/lint/test/race, security and isolated consumer checks. Neither asserts complete PHP parity. The Go inventory tool is built, linted and tested with the rest of the module.

`make parity-m7` runs the root Go test suite's dedicated `TestParity/<contract-id>` subtests without DB integration. `make parity` runs the same dedicated suite with integration tags and race enabled inside the existing disposable PostgreSQL runner. `make parity-m8` verifies the 18 M8 contracts using the same isolated runner and race checks; `make parity-report-m8` reports individual PASS/MISSING/FAIL/SKIP statuses and counts without treating missing contracts as a complete gate. Failed test execution or a non-passing parent still fails the report. The strict gates demand actual run/pass events for every selected exact test name, no skip, and a passing parent. They are expected to fail until their respective milestones are implemented; do not make current M6 regressions depend on future functionality. M7 and M8 each retain strict milestone gates; full parity is still required to close M7/M8. The distinct make release-parity gate accepts only the eleven explicitly deferred contracts as MISSING; all other contracts must execute and pass, and no failures or skips are permitted. A partial M8 report alone is never release evidence. Tests must assert contract-specific wire/behavior, not merely exist or return successfully. Review assertions and actual API/doc references as part of each slice; execution evidence cannot by itself establish test adequacy.

For a reproducible PHP source audit, unpack the exact revision recorded in the matrix and run `python3 scripts/check-telegraph-parity.py --source /path/to/telegraph`. It compares declarations **and** endpoint constants against that tree; without --source, it checks the frozen source fingerprints and reviewed semantic links. Source enumeration is lexical, not a PHP type checker. Dynamic/inherited methods are represented through declared traits/models or behavioral contracts; inspect actual behavior and SDK representability during implementation. A deliberate semantic mapping or pin change requires re-auditing the source and contract links, updating the lock in the checker, negative tests and milestone plan; never change the lock to silence an unexplained mismatch.

## Implementation boundary

M7: typed operations for PHP parity; native models; fluent sugar for common message/media/keyboard/poll/invoice/rich operations. Use SDK request/result types, preserve optional/nil/zero and actual return variants, keep existing ChatClient behavior. No generic reflection dispatch, duplicate DTOs, transport or copied SDK validation. Game scores and stopping polls are SDK-only extras unless actual PHP behavior requires them. PHP invoice link creation and profile photos are mandatory.

M8: keep authenticated bounded Laravel webhook ingress, bot/chat policy and existing command/action contracts. Bridge to native SDK middleware/handlers and lifecycle when needed; explicitly choose one dispatch path per update. PHP replyWebhook answers callback queries; it is not the native SDK HTTP webhook reply API. Do not promise forced goroutine cancellation or exactly-once delivery. Polling offset and shutdown semantics must follow upstream; no hidden start, destructive pending drop or silent fallback. Preserve safe errors and secrets, explicit configuration and ownership. Framework-only parity (storage, fakes, notifications, CLI, queue) uses Laravel Go facilities where possible.

Two source-backed gaps must remain visible until resolved:
- PHP one-shot manual updates vs SDK native Start/ProcessUpdate: no exported GetUpdates in v1.31.1. Continuous polling alone is not equivalent. Prefer upstream support, evaluate a narrow extension if necessary.
- PHP withEndpoint/withData vs SDK typed methods: no exported general raw API request in v1.31.1. Prefer upstream extension; only implement a narrow safe bridge if required and justified. Do not build a parallel HTTP stack just to call every API.

M9 acceptance for 1.0.0: make verify and make release-parity, stable supported Go API, release installation verification and explicitly documented gaps. Strict make parity remains the full-parity criterion, not a claim about 1.0.0.
