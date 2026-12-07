"""Tests for scrub-evidence.py (the evidence scrub of the standing demo).

Run from this folder:  python3 -I -m unittest discover -p '*_test.py'
(the file name does not start with "test", so plain discovery skips it).
"""

import copy
import importlib.util
import json
import pathlib
import subprocess
import sys
import unittest

sys.dont_write_bytecode = True  # keep __pycache__ out of the folder

HERE = pathlib.Path(__file__).resolve().parent
SCRIPT = HERE / "scrub-evidence.py"

_spec = importlib.util.spec_from_file_location("scrub_evidence", SCRIPT)
scrub_evidence = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(scrub_evidence)
scrub = scrub_evidence.scrub

REDACTED_IDENTITY = {"displayName": "<redacted>"}


def full_identity():
    return {
        "displayName": "Some Person",
        "uniqueName": "some.person@example.com",
        "id": "11111111-2222-3333-4444-555555555555",
        "descriptor": "aad.AAAA",
        "imageUrl": "https://dev.azure.com/acme/_apis/GraphProfile/MemberAvatars/aad.AAAA",
        "url": "https://spsprodeau1.vssps.visualstudio.com/Aaaa/_apis/Identities/1111",
        "_links": {"avatar": {"href": "https://dev.azure.com/acme/avatar"}},
    }


class IdentityRule(unittest.TestCase):
    def test_full_identity_object_is_replaced(self):
        self.assertEqual(scrub({"createdBy": full_identity()}), {"createdBy": REDACTED_IDENTITY})

    def test_each_identity_key_named_in_the_brief_marks_an_identity(self):
        for key in ("uniqueName", "imageUrl", "descriptor"):
            with self.subTest(key=key):
                self.assertEqual(
                    scrub({"owner": {key: "x", "displayName": "P", "extra": 1}}),
                    {"owner": REDACTED_IDENTITY},
                )

    def test_display_name_with_id_only_is_an_identity(self):
        self.assertEqual(
            scrub({"approver": {"displayName": "P", "id": "abc"}}),
            {"approver": REDACTED_IDENTITY},
        )

    def test_identity_under_every_named_key(self):
        keys = ("createdBy", "modifiedBy", "owner", "approver", "lastModifiedBy")
        doc = {k: full_identity() for k in keys}
        self.assertEqual(scrub(doc), {k: REDACTED_IDENTITY for k in keys})

    def test_identity_without_display_name_still_collapses(self):
        self.assertEqual(scrub({"owner": {"uniqueName": "x"}}), {"owner": REDACTED_IDENTITY})

    def test_task_step_with_display_name_is_not_an_identity(self):
        task = {"displayName": "Run deployment", "enabled": True, "inputs": {"a": "b"}}
        self.assertEqual(scrub({"tasks": [task]}), {"tasks": [task]})

    def test_already_redacted_identity_is_stable(self):
        once = scrub({"createdBy": full_identity()})
        self.assertEqual(scrub(once), once)


class LinksAndUrls(unittest.TestCase):
    def test_links_objects_are_removed_everywhere(self):
        doc = {"_links": {"self": {"href": "x"}}, "a": {"_links": {}, "b": 1}, "l": [{"_links": 1, "c": 2}]}
        self.assertEqual(scrub(doc), {"a": {"b": 1}, "l": [{"c": 2}]})

    def test_url_key_pointing_at_the_service_is_removed(self):
        for url in (
            "https://dev.azure.com/acme/proj/_apis/x",
            "https://vsrm.dev.azure.com/acme/proj/_apis/x",
            "https://acme.visualstudio.com/proj/_apis/x",
            "https://acme.vsrm.visualstudio.com/proj/_apis/x",
            "https://spsprodeau1.vssps.visualstudio.com/G1/_apis/x",
        ):
            with self.subTest(url=url):
                self.assertEqual(scrub({"id": 1, "url": url}), {"id": 1})

    def test_url_key_elsewhere_is_kept(self):
        doc = {"url": "https://cdn.vsassets.io/icon.png"}
        self.assertEqual(scrub(doc), doc)

    def test_url_key_that_is_not_a_string_is_kept(self):
        self.assertEqual(scrub({"url": None}), {"url": None})

    def test_org_segment_replaced_in_other_string_values(self):
        cases = {
            "https://dev.azure.com/acme/proj/_release?id=2": "https://dev.azure.com/example-org/proj/_release?id=2",
            "https://vsrm.dev.azure.com/acme/proj/_apis/release": "https://vsrm.dev.azure.com/example-org/proj/_apis/release",
            "https://acme.visualstudio.com/proj/x": "https://example-org.visualstudio.com/proj/x",
            "https://acme.vsrm.visualstudio.com/proj/x": "https://example-org.vsrm.visualstudio.com/proj/x",
            "https://dev.azure.com/acme": "https://dev.azure.com/example-org",
            "see https://dev.azure.com/acme/p and https://acme.visualstudio.com/q": (
                "see https://dev.azure.com/example-org/p and https://example-org.visualstudio.com/q"
            ),
        }
        for raw, want in cases.items():
            with self.subTest(raw=raw):
                self.assertEqual(scrub({"webUrl": raw}), {"webUrl": want})

    def test_identity_service_host_segment_replaced(self):
        got = scrub({"x": "https://spsprodeau1.vssps.visualstudio.com/G1/_apis/Identities/1"})
        self.assertEqual(got, {"x": "https://spsprodeau1.vssps.visualstudio.com/example-org/_apis/Identities/1"})

    def test_unrelated_url_untouched(self):
        doc = {"icon": "https://cdn.vsassets.io/v/M183/default-avatar.png"}
        self.assertEqual(scrub(doc), doc)


class EmailRule(unittest.TestCase):
    def test_email_alone_and_inside_text(self):
        self.assertEqual(scrub({"a": "p.q+r@corp.example.com"}), {"a": "<redacted>"})
        self.assertEqual(scrub({"a": "owner is p@corp.io; cc q@x.org"}), {"a": "owner is <redacted>; cc <redacted>"})

    def test_email_in_nested_lists_and_dicts(self):
        doc = {"l": [["a@b.com", {"k": ["c@d.net"]}]], "m": {"n": "e@f.dev"}}
        self.assertEqual(scrub(doc), {"l": [["<redacted>", {"k": ["<redacted>"]}]], "m": {"n": "<redacted>"}})

    def test_email_in_dict_key_is_redacted(self):
        self.assertEqual(scrub({"a@b.com": 1}), {"<redacted>": 1})

    def test_package_version_is_not_an_email(self):
        self.assertEqual(scrub({"a": "pkg@1.2.3"}), {"a": "pkg@1.2.3"})

    def test_text_without_email_untouched(self):
        self.assertEqual(scrub({"a": "echo Deploying $(AppVersion) to Staging"}), {"a": "echo Deploying $(AppVersion) to Staging"})


class StructureAndPurity(unittest.TestCase):
    def test_scalars_pass_through(self):
        for v in (1, 2.5, True, False, None, ""):
            with self.subTest(v=v):
                self.assertEqual(scrub(v), v)
                self.assertIs(type(scrub(v)), type(v))

    def test_nested_lists_are_walked(self):
        doc = [[{"createdBy": full_identity()}], [[{"_links": 1, "n": 1}]]]
        self.assertEqual(scrub(doc), [[{"createdBy": REDACTED_IDENTITY}], [[{"n": 1}]]])

    def test_deep_identity_inside_list_inside_dict(self):
        doc = {"environments": [{"preDeployApprovals": {"approvals": [{"approver": full_identity(), "rank": 1}]}}]}
        want = {"environments": [{"preDeployApprovals": {"approvals": [{"approver": REDACTED_IDENTITY, "rank": 1}]}}]}
        self.assertEqual(scrub(doc), want)

    def test_input_is_not_mutated_and_result_is_new(self):
        doc = {"createdBy": full_identity(), "l": [{"_links": {}, "e": "a@b.com"}], "url": "https://dev.azure.com/acme/x"}
        before = copy.deepcopy(doc)
        out = scrub(doc)
        self.assertEqual(doc, before)
        self.assertIsNot(out, doc)
        self.assertIsNot(out["l"], doc["l"])

    def test_key_order_is_kept(self):
        self.assertEqual(list(scrub({"b": 1, "a": 2, "c": 3})), ["b", "a", "c"])


class CommandLine(unittest.TestCase):
    def run_cli(self, stdin):
        return subprocess.run(
            [sys.executable, "-I", str(SCRIPT)], input=stdin, capture_output=True, text=True, check=False
        )

    def test_stdin_to_stdout(self):
        doc = {"createdBy": full_identity(), "name": "keep", "e": "a@b.com"}
        res = self.run_cli(json.dumps(doc))
        self.assertEqual(res.returncode, 0, res.stderr)
        self.assertEqual(json.loads(res.stdout), {"createdBy": REDACTED_IDENTITY, "name": "keep", "e": "<redacted>"})
        self.assertTrue(res.stdout.endswith("\n"))

    def test_invalid_json_exits_non_zero_without_echoing_input(self):
        res = self.run_cli('{"secret": "p@ss.example.com" oops')
        self.assertNotEqual(res.returncode, 0)
        self.assertEqual(res.stdout, "")
        self.assertNotIn("p@ss.example.com", res.stderr)
        self.assertTrue(res.stderr.strip())

    def test_empty_input_exits_non_zero(self):
        res = self.run_cli("")
        self.assertNotEqual(res.returncode, 0)
        self.assertEqual(res.stdout, "")


if __name__ == "__main__":
    unittest.main()
