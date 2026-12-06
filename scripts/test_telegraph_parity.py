"""Regression fixtures for M6 review: malformed inventories must not pass."""
import copy
import contextlib
import io
import os
import subprocess
import sys
import json
import runpy
import unittest
from unittest import mock
from pathlib import Path

CHECKER = runpy.run_path(str(Path(__file__).with_name("check-telegraph-parity.py")))
check = CHECKER["check"]
verify_events = CHECKER["verify_events"]
contract_events = CHECKER["contract_events"]
verify = CHECKER["verify"]
PACKAGE = CHECKER["PACKAGE"]


class InventoryRegression(unittest.TestCase):
    def setUp(self):
        self.sdk = json.loads(Path("docs/sdk-inventory.json").read_text())
        self.parity = json.loads(Path("docs/telegraph-parity.json").read_text())

    def photo(self):
        return next(r for r in self.sdk["rows"] if r["id"] == "bot.Bot.SendPhoto")

    def contract(self, name):
        return next(r for r in self.parity["contracts"] if r["id"] == name)

    def test_baseline(self):
        check(self.parity, self.sdk)

    def test_false_verified_sdk_method(self):
        self.photo().update(status="verified", target="ChatClient.Send",
                            test="TestMessagingWire", doc="docs/messaging.md")
        with self.assertRaises(ValueError):
            check(self.parity, self.sdk)

    def test_required_operation_cannot_be_deferred(self):
        self.photo().update(status="deferred", owner="extension", strategy="deferred")
        with self.assertRaises(ValueError):
            check(self.parity, self.sdk)
        self.photo().pop("status")
        self.photo().pop("owner")
        self.photo().pop("strategy")
        self.contract("api-send-photo")["sdk"] = []
        with self.assertRaises(ValueError):
            check(self.parity, self.sdk)

    def test_false_verified_feature(self):
        feature = next(r for r in self.parity["features"] if r["id"] == "media")
        feature.update(status="verified", existing_evidence=["TestMessagingWire"],
                       test_plan="TestMessagingWire")
        with self.assertRaises(ValueError):
            check(self.parity, self.sdk)
        for key in ("status", "existing_evidence", "test_plan"):
            feature.pop(key)
        self.contract("api-send-photo")["test"] = "TestMessagingWire"
        with self.assertRaises(ValueError):
            check(self.parity, self.sdk)

    def test_conflicting_milestone(self):
        self.photo()["owner"] = "M8"
        with self.assertRaises(ValueError):
            check(self.parity, self.sdk)
        self.photo().pop("owner")
        self.contract("api-send-photo")["feature"] = "webhooks"
        with self.assertRaises(ValueError):
            check(self.parity, self.sdk)

    def test_photo_cannot_be_mapped_to_payments(self):
        row = next(r for r in self.parity["symbols"]
                   if r["id"] == "src/Models/TelegraphChat.php::photo")
        row["contract"] = "api-send-invoice"
        with self.assertRaises(ValueError):
            check(self.parity, self.sdk)

    def test_missing_and_duplicate_source_declarations(self):
        original = self.parity["symbols"]
        for rows in (original[1:], original + [original[0]]):
            self.parity["symbols"] = rows
            with self.assertRaises(ValueError):
                check(self.parity, self.sdk)

    def test_endpoint_removal_and_wrong_sdk_link(self):
        original = copy.deepcopy(self.parity)
        self.parity["endpoints"].pop()
        with self.assertRaises(ValueError):
            check(self.parity, self.sdk)
        self.parity = original
        self.contract("api-send-photo")["sdk"] = ["bot.Bot.SendMessage"]
        with self.assertRaises(ValueError):
            check(self.parity, self.sdk)

    def test_php_operations_previously_deferred(self):
        self.assertEqual(self.contract("api-get-user-profile-photos")["sdk"],
                         ["bot.Bot.GetUserProfilePhotos"])
        self.assertEqual(self.contract("api-create-invoice-link")["sdk"],
                         ["bot.Bot.CreateInvoiceLink"])


class BehaviorRegression(unittest.TestCase):
    def event(self, name, action, package=PACKAGE):
        return {"Package": package, "Test": name, "Action": action}

    def test_exact_executed_subtest_only(self):
        name = "TestParity/api-send-photo"
        parent = self.event("TestParity", "pass")
        run = self.event(name, "run")
        passed = self.event(name, "pass")
        self.assertEqual(verify_events([run, passed, parent], {name}), 1)
        for events in (
            [self.event("TestMessagingWire", "run"), self.event("TestMessagingWire", "pass"), parent],
            [passed, parent],
            [run, self.event(name, "skip"), parent],
            [run, passed, self.event(name, "fail"), parent],
            [run, passed],
            [self.event(name, "run", "unrelated"), self.event(name, "pass", "unrelated"), parent],
        ):
            with self.assertRaises(ValueError):
                verify_events(events, {name})

    def test_nested_contract_failures(self):
        name = "TestParity/api-send-photo"
        required = {name}
        for action in ("skip", "fail"):
            for child in ("wire", "wire/attachment"):
                with self.subTest(action=action, child=child):
                    events = [
                        self.event(name, "run"),
                        self.event(name + "/" + child, "run"),
                        self.event(name + "/" + child, action),
                        self.event(name, "pass"),
                        self.event("TestParity", "pass"),
                    ]
                    with self.assertRaises(ValueError):
                        verify_events(events, required)

    def test_nested_success_and_unselected_contracts(self):
        name = "TestParity/api-send-photo"
        events = [
            self.event(name, "run"),
            self.event(name + "/wire", "run"),
            self.event(name + "/wire", "pass"),
            self.event(name + "-other/wire", "skip"),
            self.event("TestParity/api-send-invoice/wire", "skip"),
            self.event(name + "/wire", "skip", "unrelated"),
            self.event(name, "pass"),
            self.event("TestParity", "pass"),
        ]
        self.assertEqual(verify_events(events, {name}), 1)

    def test_partial_report_classification(self):
        names = {f"TestParity/{n}" for n in ("passed", "failed", "skipped", "missing", "foreign")}
        events = [
            self.event("TestParity", "pass"),
            self.event("TestParity/passed", "run"),
            self.event("TestParity/passed", "pass"),
            self.event("TestParity/failed", "run"),
            self.event("TestParity/failed/child", "fail"),
            self.event("TestParity/skipped", "run"),
            self.event("TestParity/skipped/child", "skip"),
            self.event("TestParity/skipped", "pass"),
            self.event("TestParity/foreign", "run", "unrelated"),
            self.event("TestParity/foreign", "pass", "unrelated"),
            self.event("TestParity/missing", "pass"),
        ]
        statuses, parent = contract_events(events, names)
        self.assertTrue(parent)
        self.assertEqual(statuses, {
            "TestParity/passed": "PASS",
            "TestParity/failed": "FAIL",
            "TestParity/skipped": "SKIP",
            "TestParity/missing": "MISSING",
            "TestParity/foreign": "MISSING",
        })
        with self.assertRaises(ValueError):
            verify_events(events, names)

    def test_m8_cli_requires_isolated_runner(self):
        env = dict(os.environ, TELEGRAPH_TEST_CLUSTER="/nonexistent")
        checker = str(Path(__file__).with_name("check-telegraph-parity.py"))
        for args in (["--verify", "M8"], ["--report", "M8"],
                     ["--verify", "M8", "--integration"], ["--report", "M8", "--integration"]):
            result = subprocess.run([sys.executable, checker, *args], env=env,
                                    capture_output=True, text=True, check=False)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("isolated PostgreSQL runner", result.stderr)

    def test_m8_report_does_not_weaken_strict_gate(self):
        features = {"a": {"owner": "M8"}, "b": {"owner": "M7"}}
        contracts = {n: {"test": f"TestParity/{n}", "feature": feature}
                     for n, feature in (("ready", "a"), ("gap", "a"), ("m7-gap", "b"))}
        events = [self.event("TestParity/ready", "run"),
                  self.event("TestParity/ready", "pass"),
                  self.event("TestParity", "pass")]
        stdout = "\n".join(map(json.dumps, events))
        output = io.StringIO()
        with mock.patch.object(subprocess, "run",
                               return_value=subprocess.CompletedProcess([], 0, stdout=stdout)) as run:
            with contextlib.redirect_stdout(output):
                verify(contracts, features, "M8", integration=True, report=True)
            self.assertIn("-race", run.call_args.args[0])
            self.assertIn("-tags=integration", run.call_args.args[0])
            with self.assertRaises(ValueError):
                verify(contracts, features, "M8", integration=True)
            with self.assertRaises(ValueError):
                verify(contracts, features, "all", integration=True)
        self.assertIn("1/2 executed PASS (report only)", output.getvalue())
        self.assertNotIn("m7-gap", output.getvalue())
        with mock.patch.object(subprocess, "run",
                               return_value=subprocess.CompletedProcess([], 1, stdout=stdout)):
            with contextlib.redirect_stdout(io.StringIO()), self.assertRaises(ValueError):
                verify(contracts, features, "M8", integration=True, report=True)


class ReleaseGateTests(unittest.TestCase):
    def test_only_approved_missing_contracts_allowed(self):
        checker = verify.__globals__
        required = checker["RELEASE_GAPS"] | {"TestParity/ready"}
        def event(name, action):
            return {"Package": checker["PACKAGE"], "Test": name, "Action": action}
        events = [event("TestParity", "pass"), event("TestParity/ready", "run"),
                  event("TestParity/ready", "pass")]
        with contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(checker["verify_release_events"](events, required), 1)
            for bad in (events[:1], events[1:],
                        events + [event(next(iter(checker["RELEASE_GAPS"])), "skip")],
                        events + [event(next(iter(checker["RELEASE_GAPS"])) + "/wire", "fail")]):
                with self.assertRaises(ValueError):
                    checker["verify_release_events"](bad, required)
            with self.assertRaises(ValueError):
                checker["verify_release_events"](events, required | {"TestParity/new-gap"})


if __name__ == "__main__":
    unittest.main()
