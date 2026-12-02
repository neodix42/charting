#!/usr/bin/env python3
"""Remove only redundant desktop-release Actions handoff artifacts.

Dry-run is the default. Published release downloads and test diagnostics are
never deletion targets. Before eligibility, verify the successful main workflow,
actual tag commit, published asset integrity, and the small release manifests.
"""
import argparse
import hashlib
import json
import os
import sys
import urllib.error
import urllib.parse
import urllib.request

from release import COMMIT_PATTERN, GitHub, archive_names, marker, tag_version, validate_published

WORKFLOW = ".github/workflows/release.yml"
HANDOFFS = {"release-linux-amd64", "release-windows-amd64"}
METADATA_LIMIT = 64 * 1024


class AssetRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, request, response, code, message, headers, new_url):
        parsed = urllib.parse.urlsplit(new_url)
        if (parsed.scheme != "https" or parsed.hostname != "release-assets.githubusercontent.com"
                or parsed.port not in (None, 443) or parsed.username or parsed.password):
            raise ValueError("Unexpected published-asset redirect")
        # GitHub's signed asset URL needs no token; never forward API credentials.
        return urllib.request.Request(new_url, headers={"User-Agent": "CryptoDesk-artifact-cleanup"})


class CleanupGitHub(GitHub):
    def asset_bytes(self, asset):
        if not isinstance(asset.get("id"), int) or not 0 < asset.get("size", 0) <= METADATA_LIMIT:
            raise ValueError("Published release metadata is missing or exceeds its size limit")
        request = urllib.request.Request(
            f"https://api.github.com/repos/{self.repository}/releases/assets/{asset['id']}",
            headers={"Authorization": f"Bearer {self.token}", "Accept": "application/octet-stream",
                     "X-GitHub-Api-Version": "2026-03-10", "User-Agent": "CryptoDesk-artifact-cleanup"})
        with urllib.request.build_opener(AssetRedirect()).open(request, timeout=60) as response:
            content = response.read(METADATA_LIMIT + 1)
        if len(content) != asset["size"] or "sha256:" + hashlib.sha256(content).hexdigest() != asset["digest"]:
            raise ValueError("Downloaded release metadata differs from its published size/checksum")
        return content


def artifacts(api, path):
    result = []
    for page in range(1, 10001):
        batch = api.request("GET", f"{path}?per_page=100&page={page}")["artifacts"]
        result.extend(batch)
        if len(batch) < 100:
            return result
    raise ValueError("Artifact pagination exceeded its safety limit")


def verify_run(api, run, current, environment):
    commit = run.get("head_sha", "")
    if (run.get("path") != WORKFLOW or run.get("event") != "push" or run.get("head_branch") != "main"
            or not COMMIT_PATTERN.fullmatch(commit)
            or any(run.get(key, {}).get("full_name", "").lower() != api.repository.lower()
                   for key in ("repository", "head_repository"))):
        raise ValueError("Not this repository's main/push desktop-release workflow")
    if current:
        expected = {"GITHUB_ACTIONS": "true", "GITHUB_REPOSITORY": api.repository,
                    "GITHUB_RUN_ID": str(run["id"]), "GITHUB_SHA": commit,
                    "GITHUB_EVENT_NAME": "push", "GITHUB_REF": "refs/heads/main",
                    "GITHUB_WORKFLOW_REF": f"{api.repository}/{WORKFLOW}@refs/heads/main"}
        if any(environment.get(key) != value for key, value in expected.items()):
            raise ValueError("Current-run cleanup requires the exact trusted Actions run environment")
        if run.get("status") != "in_progress" or run.get("conclusion") is not None:
            raise ValueError("Current-run cleanup requires an in-progress release run")
    elif run.get("status") != "completed" or run.get("conclusion") != "success":
        raise ValueError("Historical cleanup requires a successfully completed release run")


def verify_release(api, run, releases):
    commit = run["head_sha"]
    matches = [item for item in releases if not item.get("draft") and item.get("published_at")
               and tag_version(item.get("tag_name", "")) is not None
               and marker(item["tag_name"], commit) in (item.get("body") or "")]
    if len(matches) != 1:
        raise ValueError("No unique published release records this run's exact commit")
    published = matches[0]
    tag = published["tag_name"]
    if published.get("target_commitish") != commit or api.tag_commit(tag) != commit:
        raise ValueError("Published release and actual tag commit must match the run head SHA")
    validate_published(published, tag, commit)
    assets = {item["name"]: item for item in published["assets"]}
    names = archive_names(tag[1:])
    if set(assets) != set(names) | {"release.json", "SHA256SUMS"}:
        raise ValueError("Expected exactly both versioned archives, release.json and SHA256SUMS")
    content = {name: api.asset_bytes(assets[name]) for name in ("release.json", "SHA256SUMS")}
    # Check bytes again here so mocked API tests exercise the same integrity gate.
    for name, data in content.items():
        if len(data) != assets[name]["size"] or "sha256:" + hashlib.sha256(data).hexdigest() != assets[name]["digest"]:
            raise ValueError("Published metadata content differs from its recorded size/checksum")
    manifest = json.loads(content["release.json"])
    expected_assets = {name: {"sha256": assets[name]["digest"][7:], "bytes": assets[name]["size"]} for name in names}
    if (manifest.get("formatVersion") != 1 or manifest.get("version") != tag[1:]
            or manifest.get("tag") != tag or manifest.get("commit") != commit
            or manifest.get("assets") != expected_assets):
        raise ValueError("Published release.json does not match the run commit and published archives")
    expected_sums = "".join(f"{assets[name]['digest'][7:]}  {name}\n" for name in sorted([*names, "release.json"]))
    if content["SHA256SUMS"] != expected_sums.encode():
        raise ValueError("Published SHA256SUMS does not match the archives and manifest")
    return published


def run_candidates(api, run_id, releases, current=False, environment=None):
    run = api.request("GET", f"actions/runs/{run_id}")
    if run.get("id") != run_id:
        raise ValueError("Workflow run ID differs from the requested run")
    verify_run(api, run, current, environment or {})
    published = verify_release(api, run, releases)
    handoffs = [item for item in artifacts(api, f"actions/runs/{run_id}/artifacts")
                if item.get("name") in HANDOFFS and not item.get("expired")]
    if len({item["name"] for item in handoffs}) != len(handoffs):
        raise ValueError("Duplicate release handoff names; refusing ambiguous cleanup")
    result = []
    for item in handoffs:
        origin = item.get("workflow_run", {})
        if (not isinstance(item.get("id"), int) or item["id"] <= 0 or item.get("size_in_bytes", 0) <= 0
                or not item.get("created_at") or origin.get("id") != run_id
                or origin.get("head_sha") != run["head_sha"] or origin.get("head_branch") != "main"
                or origin.get("repository_id") != run["repository"]["id"]
                or origin.get("head_repository_id") != run["head_repository"]["id"]):
            raise ValueError("Handoff artifact provenance does not match the verified run")
        result.append({"artifact_id": item["id"], "name": item["name"], "bytes": item["size_in_bytes"],
                       "created_at": item["created_at"], "run_id": run_id, "head_sha": run["head_sha"],
                       "ref": "refs/heads/main", "tag": published["tag_name"],
                       "published_at": published["published_at"]})
    return sorted(result, key=lambda item: item["artifact_id"])


def cleanup(api, run_id=None, current=False, apply=False, environment=None):
    releases = api.pages("releases")
    if run_id is None:
        run_ids = sorted({item.get("workflow_run", {}).get("id") for item in artifacts(api, "actions/artifacts")
                          if item.get("name") in HANDOFFS and not item.get("expired")
                          and isinstance(item.get("workflow_run", {}).get("id"), int)})
    else:
        run_ids = [run_id]
    report = {"mode": "apply" if apply else "dry-run", "repository": api.repository,
              "candidates": [], "excluded_runs": [], "total_bytes": 0, "deleted_artifact_ids": []}
    for selected in run_ids:
        try:
            candidates = run_candidates(api, selected, releases, current, environment)
        except (ValueError, KeyError, TypeError) as error:
            if run_id is not None:
                raise ValueError(f"Run {selected}: {error}") from error
            report["excluded_runs"].append({"run_id": selected, "reason": str(error)})
            continue
        report["candidates"].extend(candidates)
    report["total_bytes"] = sum(item["bytes"] for item in report["candidates"])
    if apply:
        # Re-fetch provenance and small metadata immediately before each run's
        # deletion. Never expand the planned set if another artifact appears.
        for selected in run_ids:
            planned = [item for item in report["candidates"] if item["run_id"] == selected]
            if not planned:
                continue
            latest = api.request("GET", f"releases/tags/{urllib.parse.quote(planned[0]['tag'], safe='')}")
            verified = run_candidates(api, selected, [latest], current, environment)
            by_id = {item["artifact_id"]: item for item in verified}
            if any(by_id.get(item["artifact_id"]) != item for item in planned):
                raise ValueError("Artifact or release proof changed after planning; no further deletion permitted")
            for item in planned:
                api.request("DELETE", f"actions/artifacts/{item['artifact_id']}")
                report["deleted_artifact_ids"].append(item["artifact_id"])
    return report


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repository", default=os.environ.get("GITHUB_REPOSITORY", ""))
    selection = parser.add_mutually_exclusive_group()
    selection.add_argument("--run-id", type=int, help="only this release workflow run")
    selection.add_argument("--published-runs", action="store_true", help="all verified successful release runs")
    parser.add_argument("--current-run", action="store_true", help="post-publish step in the exact current Actions run")
    parser.add_argument("--apply", action="store_true", help="delete the verified temporary Actions artifacts")
    arguments = parser.parse_args(argv)
    if arguments.run_id is not None and arguments.run_id <= 0:
        parser.error("--run-id must be positive")
    if arguments.current_run and arguments.run_id is None:
        parser.error("--current-run requires --run-id")
    if arguments.apply and arguments.run_id is None and not arguments.published_runs:
        parser.error("--apply requires an explicit --run-id or --published-runs selection")
    api = CleanupGitHub(arguments.repository, os.environ.get("GH_TOKEN") or os.environ.get("GITHUB_TOKEN"))
    print(json.dumps(cleanup(api, arguments.run_id, arguments.current_run, arguments.apply, os.environ), indent=2))


if __name__ == "__main__":
    try:
        main()
    except (ValueError, KeyError, TypeError, urllib.error.URLError) as error:
        print(f"Release artifact cleanup refused: {error}", file=sys.stderr)
        sys.exit(1)
