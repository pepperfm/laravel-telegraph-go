#!/usr/bin/env python3
"""Check source inventory and functional contracts; verify behavior separately."""
import argparse
import hashlib
import json
import os
import re
import subprocess
from pathlib import Path

PHP_REVISION = "805168482dd754126d89eefb2ee4c397aaa3a63b"
PHP_DECLARATIONS_SHA256 = "2fc3295f601c3be340c1a47f4804aa1de792f4887c01a92a7c7a09c0f8dad79c"
PHP_ENDPOINTS_SHA256 = "ebe7c8548ce85c7082b141961665ebba5436b2e3566a96e801d71be013cd8397"
# Reviewed semantic links are locked separately from the source declarations.
# Change this only with a reviewed source/contract audit, not a coverage claim.
CONTRACT_LINKS_SHA256 = "58692533b326e4454839da4fe695dfae6c9e67ee00ea8a2ca0a5755c3c2f99a1"
PATTERN = re.compile(r"\b(public|protected)\s+(?:static\s+)?function\s+(\w+)\s*\(")
ENDPOINT = re.compile(r"""const\s+(ENDPOINT_\w+)\s*=\s*['"](\w+)['"]""")
PACKAGE = "github.com/pepperfm/laravel-telegraph-go"


def digest(value):
    return hashlib.sha256(json.dumps(value, separators=(",", ":"), sort_keys=True).encode()).hexdigest()


def extract(root):
    symbols, endpoints = [], []
    for path in sorted((root / "src").rglob("*.php")):
        relative = path.relative_to(root).as_posix()
        content = path.read_text()
        for visibility, method in PATTERN.findall(content):
            if visibility == "public" or relative == "src/Handlers/WebhookHandler.php":
                symbols.append((f"{relative}::{method}", visibility))
        endpoints.extend(ENDPOINT.findall(content))
    return symbols, endpoints


def fields(row, expected):
    if set(row) != set(expected.split()):
        raise ValueError(f"unexpected/missing fields: {row.get('id', row.get('constant', 'matrix'))}")


def unique(rows, key):
    result = {row[key]: row for row in rows}
    if len(result) != len(rows):
        raise ValueError(f"duplicate {key}")
    return result


def semantic_links(data):
    return {
        "symbols": sorted((r["id"], r["contract"], r["scope"]) for r in data["symbols"]),
        "contracts": sorted((r["id"], r["feature"], r["kind"], sorted(r["sdk"])) for r in data["contracts"]),
        "features": sorted((r["id"], r["owner"]) for r in data["features"]),
        "endpoints": sorted((r["constant"], r["method"], r["contract"]) for r in data["endpoints"]),
    }


def check(data, sdk, source=None):
    fields(data, "php_version php_revision features contracts endpoints symbols baseline_evidence")
    if data["php_version"] != "v1.73.0" or data["php_revision"] != PHP_REVISION:
        raise ValueError("PHP baseline drift")
    fields(sdk, "sdk_version rows")
    symbols = unique(sdk["rows"], "id")
    for row in symbols.values():
        fields(row, "id kind signature")
    features = unique(data["features"], "id")
    contracts = unique(data["contracts"], "id")
    for row in features.values():
        fields(row, "id owner target")
        if row["owner"] not in {"M7", "M8"} or not row["target"]:
            raise ValueError("missing feature owner/target")
    used_features = set()
    required_sdk = set()
    for row in contracts.values():
        fields(row, "id feature behavior sdk test kind")
        if not re.fullmatch(r"[a-z0-9]+(?:-[a-z0-9]+)*", row["id"]):
            raise ValueError("invalid contract ID")
        if row["feature"] not in features or not row["behavior"]:
            raise ValueError("missing contract behavior/owner")
        if row["test"] != "TestParity/" + row["id"]:
            raise ValueError("contract must have its own behavioral test")
        if row["kind"] not in {"operation", "behavior", "upstream-gap"}:
            raise ValueError("invalid contract kind")
        if len(set(row["sdk"])) != len(row["sdk"]) or not set(row["sdk"]) <= symbols.keys():
            raise ValueError("unknown or duplicate SDK dependency")
        if row["kind"] == "operation" and (len(row["sdk"]) != 1 or not row["sdk"][0].startswith("bot.Bot.")):
            raise ValueError("operation must identify exact SDK method")
        if row["kind"] == "upstream-gap" and row["sdk"]:
            raise ValueError("upstream gap cannot claim native operation")
        used_features.add(row["feature"])
        required_sdk.update(row["sdk"])
    if used_features != set(features):
        raise ValueError("unreferenced feature")
    seen = set()
    referenced = set()
    for row in data["symbols"]:
        fields(row, "id visibility contract scope")
        identity = row["id"], row["visibility"]
        if identity in seen or row["contract"] not in contracts:
            raise ValueError("duplicate declaration or missing contract")
        if row["scope"] not in {"required", "go-equivalent", "native-model"}:
            raise ValueError("invalid declaration scope")
        seen.add(identity)
        referenced.add(row["contract"])
    if digest(sorted(seen)) != PHP_DECLARATIONS_SHA256:
        raise ValueError("PHP declaration inventory drift")
    endpoint_ids = unique(data["endpoints"], "constant")
    endpoint_pairs = []
    for row in endpoint_ids.values():
        fields(row, "constant method contract")
        endpoint_pairs.append((row["constant"], row["method"]))
        contract = contracts.get(row["contract"])
        if contract is None:
            raise ValueError("endpoint has no contract")
        method = row["method"]
        sdk_id = "bot.Bot." + method[0].upper() + method[1:]
        if sdk_id in symbols:
            if contract["kind"] != "operation" or contract["sdk"] != [sdk_id]:
                raise ValueError(f"endpoint {method} missing its exact SDK operation")
        elif contract["kind"] != "upstream-gap":
            raise ValueError(f"endpoint {method} requires explicit upstream gap")
        referenced.add(row["contract"])
    if digest(sorted(endpoint_pairs)) != PHP_ENDPOINTS_SHA256:
        raise ValueError("PHP endpoint inventory drift")
    for row in contracts.values():
        if row["id"] not in referenced and not row["sdk"]:
            raise ValueError("orphan contract without source or SDK dependency")
    for row in data["baseline_evidence"]:
        fields(row, "sdk api test doc")
        if row["sdk"] not in required_sdk or not row["api"] or not row["test"] or not Path(row["doc"]).is_file():
            raise ValueError("invalid informational baseline reference")
    if digest(semantic_links(data)) != CONTRACT_LINKS_SHA256:
        raise ValueError("reviewed contract links changed; audit before updating lock")
    if source is not None:
        actual, actual_endpoints = extract(source)
        if len(set(actual)) != len(actual) or set(actual) != seen:
            raise ValueError("PHP source declaration mismatch")
        if sorted(actual_endpoints) != sorted(endpoint_pairs):
            raise ValueError("PHP source endpoint mismatch")
    return contracts, features, required_sdk


def contract_events(events, required):
    """Classify exact contract execution and descendant failures/skips."""
    started, passed, failed, skipped = set(), set(), set(), set()
    parent_passed = False
    for event in events:
        if event.get("Package") != PACKAGE:
            continue
        name, action = event.get("Test"), event.get("Action")
        if name == "TestParity" and action == "pass":
            parent_passed = True
        if action in {"skip", "fail"} and name:
            rejected = failed if action == "fail" else skipped
            rejected.update(
                contract for contract in required
                if name == contract or name.startswith(contract + "/")
            )
        if name not in required:
            continue
        if action == "run":
            started.add(name)
        elif action == "pass":
            passed.add(name)
    statuses = {}
    for name in sorted(required):
        if name in failed:
            statuses[name] = "FAIL"
        elif name in skipped:
            statuses[name] = "SKIP"
        elif name in started and name in passed:
            statuses[name] = "PASS"
        else:
            statuses[name] = "MISSING"
    return statuses, parent_passed


def verify_events(events, required):
    """Only exact, executed, passing contract subtests count; skip is failure."""
    statuses, parent_passed = contract_events(events, required)
    missing = sum(status != "PASS" for status in statuses.values())
    if missing or not parent_passed:
        raise ValueError(f"behavioral coverage incomplete: {missing}/{len(required)} missing/failed/skipped")
    return len(required)


# Explicitly accepted upstream gaps for the 1.0.0 release only.
RELEASE_GAPS = {
    "TestParity/api-edit-message-media",
    "TestParity/api-promote-chat-member",
    "TestParity/member-permissions",
    "TestParity/api-edit-forum-topic",
    "TestParity/topic-data",
    "TestParity/api-edit-chat-invite-link",
    "TestParity/chat-options",
    "TestParity/api-get-chat-menu-button",
    "TestParity/rich-content",
    "TestParity/polling-one-shot",
    "TestParity/custom-api-request",
}


def verify_release_events(events, required):
    statuses, parent_passed = contract_events(events, required)
    missing = {name for name, status in statuses.items() if status == "MISSING"}
    if (not parent_passed or not RELEASE_GAPS <= required or
            not missing <= RELEASE_GAPS or
            any(status in {"FAIL", "SKIP"} for status in statuses.values())):
        raise ValueError("release behavioral coverage incomplete outside approved SDK gaps")
    for name in sorted(missing):
        print(f"{name}: DEFERRED (approved upstream gap)")
    return sum(status == "PASS" for status in statuses.values())


def verify(contracts, features, milestone, integration=False, report=False, release=False):
    required = {r["test"] for r in contracts.values() if milestone == "all" or features[r["feature"]]["owner"] == milestone}
    args = ["go", "test", "-mod=readonly", "-count=1", "-json", "-run", "^TestParity$"]
    if integration:
        args += ["-tags=integration", "-race"]
    args.append(".")
    result = subprocess.run(args, capture_output=True, text=True, check=False)
    events = [json.loads(line) for line in result.stdout.splitlines()]
    if report:
        statuses, parent_passed = contract_events(events, required)
        for name, status in statuses.items():
            print(f"{name}: {status}")
        count = sum(status == "PASS" for status in statuses.values())
        print(f"Behavioral coverage {milestone}: {count}/{len(required)} executed PASS (report only)")
        if result.returncode or not parent_passed:
            raise ValueError("behavioral test suite failed; inspect the local Go test run")
        return
    if result.returncode:
        # Do not echo arbitrary test payloads or credentials.
        raise ValueError("behavioral test suite failed; inspect the local Go test run")
    count = verify_release_events(events, required) if release else verify_events(events, required)
    print(f"Behavioral coverage {milestone}: {count}/{len(required)} executed PASS" +
          (" (1.0.0 release gate)" if release else ""))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--source", type=Path)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--verify", choices=["M7", "M8", "all"])
    mode.add_argument("--report", choices=["M8"])
    mode.add_argument("--release", action="store_true")
    parser.add_argument("--integration", action="store_true")
    args = parser.parse_args()
    milestone = "all" if args.release else args.verify or args.report
    if args.integration and milestone not in {"M8", "all"}:
        parser.error("--integration is reserved for the isolated integration runner")
    if milestone in {"M8", "all"} and not args.integration:
        parser.error("use the isolated PostgreSQL runner for M8 or full verification")
    if args.integration:
        cluster = Path(os.environ.get("TELEGRAPH_TEST_CLUSTER", "/nonexistent"))
        if not cluster.name.startswith("telegraph-pg.") or not (cluster / "data" / "postmaster.pid").is_file() or not (cluster / "socket").is_dir():
            parser.error("isolated PostgreSQL runner required")
    data = json.loads(Path("docs/telegraph-parity.json").read_text())
    sdk = json.loads(Path("docs/sdk-inventory.json").read_text())
    contracts, features, required_sdk = check(data, sdk, args.source)
    print(f"Telegraph inventory: {len(data['symbols'])} declarations, {len(data['endpoints'])} endpoints, {len(contracts)} contracts, {len(features)} features")
    print(f"Required SDK client methods: {sum(s.startswith('bot.Bot.') for s in required_sdk)}; inventory only, not behavioral coverage")
    if milestone:
        verify(contracts, features, milestone, args.integration, report=bool(args.report), release=args.release)


if __name__ == "__main__":
    try:
        main()
    except ValueError as exc:
        raise SystemExit(str(exc)) from exc
