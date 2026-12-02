"""Guard the independent test/release workflows without a YAML dependency."""
from pathlib import Path
import re
import unittest


ROOT = Path(__file__).resolve().parent.parent
RELEASE = (ROOT / ".github/workflows/release.yml").read_text()
TESTS = (ROOT / ".github/workflows/tests.yml").read_text()
PINNED_ACTIONS = {
    "actions/cache/restore@0057852bfaa89a56745cba8c7296529d2fc39830",
    "actions/cache/save@0057852bfaa89a56745cba8c7296529d2fc39830",
    "actions/setup-java@b6effb05e454b25005698d916606bdc6ffcbf961",
    "actions/checkout@d23441a48e516b6c34aea4fa41551a30e30af803",
    "actions/setup-go@924ae3a1cded613372ab5595356fb5720e22ba16",
    "actions/upload-artifact@ea165f8d65b6e75b540449e92b4886f43607fa02",
    "actions/download-artifact@634f93cb2916e3fdff6788551b99b062d0335ce0",
}


def section(document, key, indent=0):
    """Read one mapping block using the workflows' explicit indentation."""
    lines = document.splitlines()
    start = next(index for index, line in enumerate(lines) if line == " " * indent + key + ":")
    selected = []
    for line in lines[start + 1:]:
        if line.strip() and not line.lstrip().startswith("#") and len(line) - len(line.lstrip()) <= indent:
            break
        selected.append(line)
    return "\n".join(selected)


def step(document, name):
    marker = "      - name: " + name
    lines = document.splitlines()
    start = lines.index(marker)
    selected = []
    for line in lines[start + 1:]:
        if line.strip() and not line.lstrip().startswith("#") and len(line) - len(line.lstrip()) <= 6:
            break
        selected.append(line)
    return "\n".join(selected)


class WorkflowPolicyTests(unittest.TestCase):
    def test_release_is_build_and_publish_only_with_integrity_guards(self):
        for removed in ("scripts/test.sh", "go test", "go vet", "test:e2e", "playwright install",
                        "smoke-enrichment-runtime.py", "diagnostics-", "workflow_run", "tests.yml"):
            with self.subTest(removed=removed):
                self.assertNotIn(removed, RELEASE)
        self.assertEqual(re.findall(r"^  ([a-z][a-z_-]*):$", section(RELEASE, "jobs"), re.M),
                         ["plan", "build", "publish"])
        build = section(RELEASE, "build", 2)
        publish = section(RELEASE, "publish", 2)
        self.assertIn("needs: plan", build)
        self.assertIn("needs: [plan, build]", publish)
        for guard in ("run: ./build.sh", "run: ./win-build.sh", "release.archive_manifest(path, target, version)",
                      "scripts/release.py stage", "CRYPTODESK_UPDATE_SCREENER: '0'", "VITE_EXPLICIT_TEST_BRIDGE: '0'"):
            self.assertIn(guard, build)
        self.assertIn("scripts/release.py publish", publish)
        self.assertIn("pattern: release-*", publish)
        self.assertIn("group: cryptodesk-main-release", section(RELEASE, "concurrency"))
        self.assertIn("queue: max", section(RELEASE, "concurrency"))
        self.assertIn("cancel-in-progress: false", section(RELEASE, "concurrency"))
        self.assertIn("branches: [main]", section(RELEASE, "on"))

    def test_checks_run_independently_on_main_pull_requests_and_manual_dispatch(self):
        triggers = section(TESTS, "on")
        for trigger in ("  push:", "    branches: [main]", "  pull_request:", "  workflow_dispatch:"):
            self.assertIn(trigger, triggers)
        concurrency = section(TESTS, "concurrency")
        self.assertIn("group: cryptodesk-tests-${{ github.event.pull_request.number || github.ref }}", concurrency)
        self.assertIn("cancel-in-progress: true", concurrency)
        for forbidden in ("workflow_run", "pull_request_target", "needs:", "secrets.", "GH_TOKEN", "contents: write",
                          "scripts/release.py", "run: ./build.sh", "run: ./win-build.sh", "continue-on-error:"):
            with self.subTest(forbidden=forbidden):
                self.assertNotIn(forbidden, TESTS)
        self.assertEqual(section(TESTS, "permissions").strip(), "contents: read")
        self.assertNotRegex(TESTS, r"(?m)^ +permissions:")
        self.assertIn("CRYPTODESK_UPDATE_SCREENER: '0'", TESTS)

    def test_every_previously_released_test_suite_has_an_independent_check(self):
        native = section(TESTS, "tests", 2)
        browsers = section(TESTS, "browser", 2)
        deterministic = step(native, "Verify domain, storage, frontend and packaging")
        for command in ("./scripts/test.sh", "go test -race -tags webkit2_41 ./...",
                        "go test -race -tags 'production webkit2_41' .", "go vet -tags webkit2_41 ./..."):
            self.assertIn(command, deterministic)
        self.assertIn("python3 scripts/jforex_bundle.py --test", step(native, "Verify JForex bridge and SDK bootstrap offline"))
        self.assertIn("TestGTKClipboardRoundTrip", step(native, "Verify native GTK image clipboard offline"))
        browser = step(browsers, "Verify browser interactions")
        self.assertIn("require_node", browser)
        self.assertIn('npm run test:e2e -- --shard="$PLAYWRIGHT_SHARD/3" --workers=1', browser)
        tools = step(browsers, "Install pinned browser test tools")
        for command in ("require_node", "npm ci --ignore-scripts", "npx --no-install playwright install --with-deps chromium"):
            self.assertIn(command, tools)
        runtime = step(native, "Assemble the pinned production Screener runtime")
        self.assertIn("require_node", runtime)
        self.assertIn('python3 scripts/screener_bundle.py --target linux-amd64 --destination "$RUNNER_TEMP/screener-runtime"', runtime)
        smoke = step(native, "Verify packaged indicators, downloads and provider pacing offline")
        self.assertIn('scripts/smoke-enrichment-runtime.py "$RUNNER_TEMP/screener-runtime"', smoke)
        self.assertIn('--report "$RUNNER_TEMP/test-checks/enrichment-runtime.json"', smoke)
        # Diagnostics uploads previously preceded required runtime checks; a
        # remote artifact-finalization failure then skipped those checks.
        runtime_upload = native.index("name: Preserve packaged runtime diagnostics on success or failure")
        for name in ("Assemble the pinned production Screener runtime",
                     "Verify packaged indicators, downloads and provider pacing offline",
                     "Verify the Telegram signal chart with the packaged browser offline"):
            self.assertLess(native.index("name: " + name), runtime_upload)
        self.assertNotIn("Verify browser interactions", native)
        self.assertNotIn("Preserve browser test diagnostics", native)
        for name, path in (("Preserve browser test diagnostics on success or failure", "frontend/test-results/"),
                           ("Preserve packaged runtime diagnostics on success or failure", "${{ runner.temp }}/test-checks/")):
            diagnostics = step(TESTS, name)
            self.assertIn("if: always()", diagnostics)
            self.assertIn("actions/upload-artifact@", diagnostics)
            self.assertIn("path: " + path, diagnostics)
            self.assertIn("if-no-files-found: ignore", diagnostics)
            self.assertIn("retention-days: 7", diagnostics)
            self.assertNotIn("name: release-", diagnostics)

    def test_all_browser_shards_are_independent_single_worker_checks(self):
        self.assertEqual(re.findall(r"^  ([a-z][a-z_-]*):$", section(TESTS, "jobs"), re.M), ["tests", "browser"])
        native = section(TESTS, "tests", 2)
        browser = section(TESTS, "browser", 2)
        for job in (native, browser):
            self.assertIn("runs-on: ubuntu-24.04", job)
            self.assertIn("timeout-minutes: 60", job)
            self.assertNotIn("needs:", job)
        strategy = section(browser, "strategy", 4)
        self.assertIn("fail-fast: false", strategy)
        self.assertEqual(section(strategy, "matrix", 6).strip(), "shard: [1, 2, 3]")
        verify = step(browser, "Verify browser interactions")
        self.assertIn("PLAYWRIGHT_SHARD: ${{ matrix.shard }}", verify)
        self.assertIn('--shard="$PLAYWRIGHT_SHARD/3" --workers=1', verify)
        for filter in ("--grep", "--project", "--test-list", "--max-failures", "--only-changed", "--pass-with-no-tests"):
            self.assertNotIn(filter, verify)
        for native_dependency in ("actions/setup-go@", "actions/setup-java@", "jforex-sdk", "jforex_bundle.py",
                                  "scripts/test.sh", "go test", "webkit2gtk", "screener_bundle.py"):
            self.assertNotIn(native_dependency, browser)
        sources = step(browser, "Prepare Ubuntu browser package sources")
        self.assertIn("timeout-minutes: 3", sources)
        self.assertIn("sudo --preserve-env=GITHUB_ACTIONS,RUNNER_OS python3 scripts/ci_ubuntu_apt.py", sources)
        self.assertIn("timeout-minutes: 10", step(browser, "Install pinned browser test tools"))
        self.assertLess(browser.index("Prepare Ubuntu browser package sources"), browser.index("playwright install --with-deps"))
        self.assertLess(browser.index("npm ci"), browser.index("npm run test:e2e"))
        diagnostics = step(browser, "Preserve browser test diagnostics on success or failure")
        self.assertIn("name: diagnostics-browser-linux-amd64-${{ matrix.shard }}-of-3", diagnostics)
        self.assertIn("if: always()", diagnostics)
        self.assertNotIn("continue-on-error:", diagnostics)
        self.assertIn("workers:1", (ROOT / "frontend/playwright.config.ts").read_text())

    def test_python_updater_integration_runs_after_pinned_runtime_install(self):
        driver = (ROOT / "scripts/test.sh").read_text()
        self.assertLess(driver.index("require_node"), driver.index("python3 -m unittest"))
        self.assertLess(driver.index("npm ci --ignore-scripts"), driver.index("python3 -m unittest"))
        for suite in ("npm test", "npm run catalog -- --check", "go test -race ./internal/... ./cmd/...",
                      "go test -race -tags bindings .", "go vet ./internal/... ./cmd/...", "npm run typecheck",
                      "npm run lint", "npm run build"):
            self.assertIn(suite, driver)

    def test_action_versions_and_checkout_credentials_stay_pinned(self):
        for name, workflow in (("release", RELEASE), ("tests", TESTS)):
            with self.subTest(workflow=name):
                actions = re.findall(r"(?m)^\s*(?:-\s*)?uses:\s+(\S+)", workflow)
                self.assertTrue(actions)
                self.assertTrue(set(actions).issubset(PINNED_ACTIONS), actions)
                checkouts = sum(action.startswith("actions/checkout@") for action in actions)
                self.assertEqual(workflow.count("persist-credentials: false"), checkouts)
                self.assertIn("go-version: '1.26.8'", workflow)

    def test_jforex_builds_use_jdk17_and_tests_check_real_sdk_bootstrap_separately_from_release(self):
        for workflow in (section(RELEASE, "build", 2), TESTS):
            self.assertIn("actions/setup-java@b6effb05e454b25005698d916606bdc6ffcbf961", workflow)
            self.assertIn("distribution: temurin", workflow)
            self.assertIn("java-version: '17'", workflow)
            self.assertIn("overwrite-settings: false", workflow)
        self.assertIn("python3 scripts/jforex_bundle.py --test", step(TESTS, "Verify JForex bridge and SDK bootstrap offline"))
        self.assertNotIn("jforex_bundle.py --test", RELEASE)

    def test_release_and_tests_share_manifest_pinned_sdk_cache_before_work(self):
        for workflow, command in [(RELEASE, 'run: ./build.sh'), (TESTS, './scripts/test.sh')]:
            restore = workflow.index('name: Restore the last verified JForex SDK cache')
            verify = workflow.index('python3 scripts/jforex_bundle.py --materialize-sdk .tools/jforex-sdk/cache')
            save = workflow.index('name: Save verified JForex dependencies before later build or test steps')
            self.assertLess(restore, verify)
            self.assertLess(verify, save)
            self.assertLess(save, workflow.index(command))
            self.assertEqual(workflow.count("key: jforex-sdk-v1-${{ hashFiles('jforex-bridge/SDK-ARTIFACTS.json') }}"), 2)
            self.assertNotIn('restore-keys:', workflow)


if __name__ == "__main__":
    unittest.main()
