"""Offline proof and deletion-scope tests; no GitHub token or network required."""
import copy
import hashlib
import io
import json
import unittest
from unittest.mock import patch

import cleanup_release_artifacts as cleanup
import release

COMMIT = "a" * 40
OTHER = "b" * 40
RUN = 81
TAG = "v0.1.0"
REPOSITORY = "example/charting"


class FakeGitHub:
    repository = REPOSITORY

    def __init__(self):
        self.writes = []
        self.downloads = []
        self.recheck = None
        self.tags = {TAG: COMMIT}
        self.run = {"id": RUN, "path": cleanup.WORKFLOW, "event": "push", "head_branch": "main",
                    "head_sha": COMMIT, "status": "completed", "conclusion": "success",
                    "repository": {"id": 12, "full_name": REPOSITORY},
                    "head_repository": {"id": 12, "full_name": REPOSITORY}}
        self.handoffs = [{"id": index, "name": name, "size_in_bytes": 1000 + index,
                          "created_at": "2026-12-01T00:00:00Z", "expired": False,
                          "workflow_run": {"id": RUN, "head_sha": COMMIT, "head_branch": "main",
                                           "repository_id": 12, "head_repository_id": 12}}
                         for index, name in enumerate(sorted(cleanup.HANDOFFS), 100)]
        self.handoffs += [dict(copy.deepcopy(self.handoffs[0]), id=200, name="diagnostics-runtime-linux-amd64")]
        archives = {name: {"sha256": str(index) * 64, "bytes": 100 + index}
                    for index, name in enumerate(release.archive_names(TAG[1:]), 1)}
        self.manifest = {"formatVersion": 1, "version": TAG[1:], "tag": TAG, "commit": COMMIT, "assets": archives}
        self.releases = [{"id": 7, "tag_name": TAG, "target_commitish": COMMIT,
                          "draft": False, "prerelease": False, "published_at": "2026-12-01T00:01:00Z",
                          "assets": [{"id": index, "name": name, "state": "uploaded", "size": item["bytes"],
                                      "digest": "sha256:" + item["sha256"]}
                                     for index, (name, item) in enumerate(archives.items(), 10)]}]
        self.sums_override = None
        self.seal()

    def seal(self):
        published = self.releases[0]
        published["assets"] = [item for item in published["assets"] if item["name"] not in {"release.json", "SHA256SUMS"}]
        metadata = json.dumps(self.manifest).encode()
        hashes = {item["name"]: item["digest"][7:] for item in published["assets"]}
        hashes["release.json"] = hashlib.sha256(metadata).hexdigest()
        sums = "".join(f"{digest}  {name}\n" for name, digest in sorted(hashes.items())).encode()
        self.blobs = {"release.json": metadata, "SHA256SUMS": self.sums_override if self.sums_override is not None else sums}
        published["assets"] += [{"id": index, "name": name, "state": "uploaded", "size": len(content),
                                 "digest": "sha256:" + hashlib.sha256(content).hexdigest()}
                                for index, (name, content) in enumerate(self.blobs.items(), 20)]
        integrity = {item["name"]: {"bytes": item["size"], "sha256": item["digest"][7:]} for item in published["assets"]}
        published["body"] = release.marker(TAG, COMMIT) + "\n" + release.integrity_marker(integrity)

    def pages(self, path):
        assert path == "releases", path
        return copy.deepcopy(self.releases)

    def tag_commit(self, tag):
        return self.tags.get(tag)

    def asset_bytes(self, asset):
        self.downloads.append(asset["name"])
        return self.blobs[asset["name"]]

    def request(self, method, path):
        if method == "DELETE":
            self.writes.append((method, path))
            return None
        assert method == "GET", (method, path)
        if path == f"actions/runs/{RUN}":
            return copy.deepcopy(self.run)
        if path.startswith("actions/artifacts?") or path.startswith(f"actions/runs/{RUN}/artifacts?"):
            return {"artifacts": copy.deepcopy(self.handoffs)}
        if path == f"releases/tags/{TAG}":
            if self.recheck:
                self.recheck()
            return copy.deepcopy(self.releases[0])
        raise AssertionError(path)


class CleanupTests(unittest.TestCase):
    def setUp(self):
        self.api = FakeGitHub()

    def refuse(self, message):
        with self.assertRaisesRegex(ValueError, message):
            cleanup.cleanup(self.api, run_id=RUN, apply=True)
        self.assertEqual(self.api.writes, [])

    def test_default_is_read_only_and_reports_exact_proven_scope(self):
        report = cleanup.cleanup(self.api)
        self.assertEqual(report["mode"], "dry-run")
        self.assertEqual(report["total_bytes"], 2201)
        self.assertEqual(report["deleted_artifact_ids"], [])
        self.assertEqual(self.api.writes, [])
        self.assertEqual([item["artifact_id"] for item in report["candidates"]], [100, 101])
        self.assertTrue(all(item["tag"] == TAG and item["head_sha"] == COMMIT and item["ref"] == "refs/heads/main"
                            and item["created_at"] == "2026-12-01T00:00:00Z" for item in report["candidates"]))
        self.assertEqual(self.api.downloads, ["release.json", "SHA256SUMS"])

    def test_apply_deletes_only_verified_actions_handoffs_after_recheck(self):
        report = cleanup.cleanup(self.api, run_id=RUN, apply=True)
        self.assertEqual(report["deleted_artifact_ids"], [100, 101])
        self.assertEqual(self.api.writes, [("DELETE", "actions/artifacts/100"), ("DELETE", "actions/artifacts/101")])
        self.assertEqual(self.api.downloads, ["release.json", "SHA256SUMS"] * 2)

    def test_failed_or_unfinished_historical_runs_are_excluded(self):
        for status, conclusion in (("completed", "failure"), ("in_progress", None), ("completed", "cancelled")):
            with self.subTest(status=status, conclusion=conclusion):
                self.api.run.update(status=status, conclusion=conclusion)
                self.assertEqual(cleanup.cleanup(self.api)["candidates"], [])
        self.assertEqual(self.api.writes, [])

    def test_unrelated_workflow_forks_and_non_main_events_are_refused(self):
        for key, value in (("path", ".github/workflows/tests.yml"), ("event", "pull_request"), ("head_branch", "other"),
                           ("head_sha", "invalid"), ("head_repository", {"id": 13, "full_name": "fork/charting"})):
            with self.subTest(key=key):
                previous = self.api.run[key]
                self.api.run[key] = value
                self.refuse("main/push")
                self.api.run[key] = previous

    def test_drafts_missing_release_or_ambiguous_release_are_refused(self):
        self.api.releases[0]["draft"] = True
        self.refuse("No unique published release")
        self.api.releases[0]["draft"] = False
        self.api.releases.append(copy.deepcopy(self.api.releases[0]))
        self.refuse("No unique published release")

    def test_tag_must_resolve_to_exact_run_commit(self):
        self.api.tags[TAG] = OTHER
        self.refuse("actual tag commit")

    def test_release_target_must_be_exact_run_commit(self):
        self.api.releases[0]["target_commitish"] = OTHER
        self.refuse("actual tag commit")

    def test_missing_or_extra_published_assets_are_refused(self):
        self.api.releases[0]["assets"].pop()
        self.refuse("incomplete or unexpected assets")

    def test_published_manifest_commit_must_match_run_even_with_valid_digest(self):
        self.api.manifest["commit"] = OTHER
        self.api.seal()
        self.refuse("release.json")

    def test_published_archive_sizes_and_digests_must_match_manifest(self):
        self.api.manifest["assets"][release.archive_names(TAG[1:])[0]]["bytes"] += 1
        self.api.seal()
        self.refuse("release.json")

    def test_published_checksums_must_cover_archives_and_manifest(self):
        self.api.sums_override = b"incorrect checksums\n"
        self.api.seal()
        self.refuse("SHA256SUMS")

    def test_metadata_download_must_match_published_digest(self):
        self.api.blobs["release.json"] += b" "
        self.refuse("metadata content")

    def test_release_recorded_integrity_must_match_published_assets(self):
        self.api.releases[0]["assets"][0]["digest"] = "sha256:" + "f" * 64
        self.refuse("checksums differ")

    def test_artifact_provenance_must_match_run(self):
        self.api.handoffs[0]["workflow_run"]["head_sha"] = OTHER
        self.refuse("artifact provenance")

    def test_expired_or_unrecognized_artifacts_are_untouched(self):
        self.api.handoffs[0]["expired"] = True
        self.api.handoffs[1]["name"] = "release-diagnostics"
        self.assertEqual(cleanup.cleanup(self.api, run_id=RUN, apply=True)["deleted_artifact_ids"], [])
        self.assertEqual(self.api.writes, [])

    def test_duplicate_handoff_name_is_refused(self):
        self.api.handoffs.append(dict(copy.deepcopy(self.api.handoffs[0]), id=201))
        self.refuse("Duplicate")

    def test_changed_release_proof_is_refused_before_delete(self):
        self.api.recheck = lambda: self.api.tags.update({TAG: OTHER})
        self.refuse("actual tag commit")

    def test_changed_artifact_is_refused_before_delete(self):
        self.api.recheck = lambda: self.api.handoffs[0].update(size_in_bytes=42)
        self.refuse("changed after planning")

    def test_current_run_requires_exact_actions_environment(self):
        self.api.run.update(status="in_progress", conclusion=None)
        environment = {"GITHUB_ACTIONS": "true", "GITHUB_REPOSITORY": REPOSITORY, "GITHUB_RUN_ID": str(RUN),
                       "GITHUB_SHA": COMMIT, "GITHUB_EVENT_NAME": "push", "GITHUB_REF": "refs/heads/main",
                       "GITHUB_WORKFLOW_REF": f"{REPOSITORY}/{cleanup.WORKFLOW}@refs/heads/main"}
        for key in environment:
            with self.subTest(key=key):
                incomplete = dict(environment)
                incomplete.pop(key)
                with self.assertRaisesRegex(ValueError, "exact trusted Actions"):
                    cleanup.cleanup(self.api, run_id=RUN, current=True, apply=True, environment=incomplete)
                self.assertEqual(self.api.writes, [])
        self.assertEqual(cleanup.cleanup(self.api, run_id=RUN, current=True, apply=True,
                                         environment=environment)["deleted_artifact_ids"], [100, 101])

    def test_cli_requires_explicit_scope_for_apply(self):
        with patch("sys.stderr", new=io.StringIO()), self.assertRaises(SystemExit):
            cleanup.main(["--apply"])

    def test_pagination_reads_every_artifact_page(self):
        api = unittest.mock.Mock()
        api.request.side_effect = [{"artifacts": [{}] * 100}, {"artifacts": [{"id": 101}]}]
        self.assertEqual(len(cleanup.artifacts(api, "actions/artifacts")), 101)
        self.assertEqual(api.request.call_args_list[-1].args, ("GET", "actions/artifacts?per_page=100&page=2"))

    def test_asset_redirect_strips_credentials_and_rejects_other_hosts(self):
        handler = cleanup.AssetRedirect()
        request = cleanup.urllib.request.Request("https://api.github.com/repos/example/charting/releases/assets/1",
                                                 headers={"Authorization": "Bearer private"})
        redirected = handler.redirect_request(request, None, 302, "Found", {},
                                               "https://release-assets.githubusercontent.com/signed")
        self.assertIsNone(redirected.get_header("Authorization"))
        for url in ("http://release-assets.githubusercontent.com/signed", "https://evil.example/file",
                    "https://release-assets.githubusercontent.com:123/file", "https://user@release-assets.githubusercontent.com/file"):
            with self.subTest(url=url), self.assertRaisesRegex(ValueError, "Unexpected"):
                handler.redirect_request(request, None, 302, "Found", {}, url)


if __name__ == "__main__":
    unittest.main()
