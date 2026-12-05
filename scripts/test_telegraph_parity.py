"""Regression fixtures for M6 review: malformed inventories must not pass."""
import copy
import json
import runpy
import unittest
from pathlib import Path

CHECKER = runpy.run_path(str(Path(__file__).with_name("check-telegraph-parity.py")))
check = CHECKER["check"]
verify_events = CHECKER["verify_events"]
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


if __name__ == "__main__":
    unittest.main()
