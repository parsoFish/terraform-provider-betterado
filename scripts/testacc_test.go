package scripts_test

// Tests of scripts/testacc.sh, the runner of the live acceptance suite. They need no credentials and no
// network: the pure parts (batch planning, the tally of go test logs, the summary, the leftover filter) are
// driven on fixture logs and a tiny fixture source tree under testdata/testacc, and the whole run is
// rehearsed once against a fake `go`, a fake test binary and a fake `curl` in a scratch repository.

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

const (
	script   = "testacc.sh"
	fixtures = "testdata/testacc"
)

var fixtureTree = filepath.Join(fixtures, "tree", "azuredevops", "internal", "acceptancetests")

type result struct {
	out  string
	code int
}

// runScript runs scripts/testacc.sh with a clean environment plus extra (KEY=VALUE).
func runScript(t *testing.T, script string, dir string, extra []string, stdin string, args ...string) result {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is not available")
	}
	cmd := exec.Command(bash, append([]string{script}, args...)...)
	cmd.Dir = dir
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "LC_ALL=C"}, extra...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	code := 0
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			t.Fatalf("running %s: %v", script, err)
		}
		code = ee.ExitCode()
	}
	return result{out: buf.String(), code: code}
}

func lines(s string) []string {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join(fixtures, "logs", name))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func tally(t *testing.T, base string) []string {
	t.Helper()
	r := runScript(t, script, ".", nil, "", "--tally", fixture(t, base+".names"), fixture(t, base+".log"))
	if r.code != 0 {
		t.Fatalf("--tally %s exited %d: %s", base, r.code, r.out)
	}
	return lines(r.out)
}

func assertLines(t *testing.T, got, want []string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestTallyCountsTopLevelResultLinesOnly(t *testing.T) {
	got := tally(t, "mixed")
	want := []string{
		"PASS\tTestAccA_pass",
		"FAIL\tTestAccB_fail",
		"SKIP\tTestAccC_skip_env\tAZDO_TEST_GITHUB_REPO must be set for this test",
		"SKIP\tTestAccD_skip_old_layout\tlicences are not exercised live",
		"MISSING\tTestAccE_lost",
		"FAIL\tTestAccF_pool_fail",
		"POOL\tTestAccF_pool_fail",
		// The indented FAIL and SKIP lines of its subtests do not change a passing parent.
		"PASS\tTestAccG_subtests",
		"SKIP\tTestAccH_skip_noreason\t(no reason logged)",
		"SKIP\tTestAccI_skip_env_again\tAZDO_TEST_GITHUB_REPO must be set for this test",
	}
	assertLines(t, got, want)
	for _, l := range got {
		if strings.Contains(l, "TestAccZ_unlisted") || strings.Contains(l, "/") {
			t.Errorf("a test that was not named, or a subtest, was counted: %q", l)
		}
	}
}

func TestTallyBatchThatDiedLeavesNamedTestsMissing(t *testing.T) {
	assertLines(t, tally(t, "died"), []string{
		"PASS\tTestAccP_done",
		"MISSING\tTestAccQ_running",
		"MISSING\tTestAccR_never_started",
	})
}

func TestTallyReportsHarnessStartTimeoutAndProjectCap(t *testing.T) {
	assertLines(t, tally(t, "harness"), []string{"FAIL\tTestAccS_one", "FAIL\tTestAccT_two", "HARNESS\t2"})
	assertLines(t, tally(t, "cap"), []string{"FAIL\tTestAccU_cap", "CAP\t1"})
}

func TestTallyIgnoresAnEmptyLogAsAllMissing(t *testing.T) {
	dir := t.TempDir()
	names, log := filepath.Join(dir, "n"), filepath.Join(dir, "l")
	if err := os.WriteFile(names, []byte("TestAccOne\nTestAccTwo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(log, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	r := runScript(t, script, ".", nil, "", "--tally", names, log)
	assertLines(t, lines(r.out), []string{"MISSING\tTestAccOne", "MISSING\tTestAccTwo"})
}

// combine prefixes every tally line with its batch name, as the runner does.
func combine(t *testing.T, batches map[string]string) string {
	t.Helper()
	keys := make([]string, 0, len(batches))
	for k := range batches {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		for _, l := range tally(t, batches[k]) {
			fmt.Fprintf(&b, "%s\t%s\n", k, l)
		}
	}
	return b.String()
}

func TestSummaryTotalsFailuresAndSkipReasons(t *testing.T) {
	results := filepath.Join(t.TempDir(), "results.tsv")
	data := combine(t, map[string]string{"001-mixed": "mixed", "002-died": "died", "003-harness": "harness", "004-cap": "cap"})
	if err := os.WriteFile(results, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	r := runScript(t, script, ".", nil, "", "--summary", results, "acc-logs/zz")
	if r.code != 0 {
		t.Fatalf("exit %d: %s", r.code, r.out)
	}
	for _, want := range []string{
		"001-mixed",
		"TOTAL (4 batches)",
		"FAIL     TestAccB_fail",
		"acc-logs/zz/001-mixed.log",
		"FAIL     TestAccS_one",
		"acc-logs/zz/003-harness.log",
		"MISSING  TestAccE_lost",
		"MISSING  TestAccQ_running",
		"acc-logs/zz/002-died.log",
		"skips by prerequisite:",
		"2  AZDO_TEST_GITHUB_REPO",
		"1  (no reason logged)",
		"HARNESS START TIMEOUT in 003-harness",
		"Lower JOBS and PARALLEL",
		"PROJECT POOL fixture trouble in 001-mixed for: TestAccF_pool_fail",
		"ORG PROJECT CAP in 004-cap",
	} {
		if !strings.Contains(r.out, want) {
			t.Errorf("summary lacks %q:\n%s", want, r.out)
		}
	}
	// 9 + 3 + 2 + 1 = 15 tests: PASS A G P = 3, FAIL B F S T U = 5, SKIP C D H I = 4, MISSING E Q R = 3.
	total := regexp.MustCompile(`TOTAL \(4 batches\)\s+(\d+)\s+(\d+)\s+(\d+)\s+(\d+)\s+(\d+)`).FindStringSubmatch(r.out)
	if total == nil {
		t.Fatalf("no TOTAL line:\n%s", r.out)
	}
	if got := strings.Join(total[1:], " "); got != "15 3 5 4 3" {
		t.Errorf("TOTAL tests/PASS/FAIL/SKIP/MISSING = %q, want %q", got, "15 3 5 4 3")
	}
}

func TestTaggedNamesFindsOnlyTheRunsFixtures(t *testing.T) {
	data, err := os.ReadFile(fixture(t, "projects.json"))
	if err != nil {
		t.Fatal(err)
	}
	r := runScript(t, script, ".", nil, string(data), "--tagged-names", "abc")
	// A wrapped name counts; the standing projects, another tag (abcd) and a malformed suffix do not.
	assertLines(t, lines(r.out), []string{"test-acc-abc-0123456789", "acctest-test-acc-abc-abcdefghij-renamed"})
}

func planArgs(t *testing.T, extra ...string) (result, string) {
	t.Helper()
	dir, err := filepath.Abs(fixtureTree)
	if err != nil {
		t.Fatal(err)
	}
	// No credentials file, no network tools needed: --plan must not look for either.
	r := runScript(t, script, ".", []string{"TESTACC_DIR=" + dir, "ACC_ENV_FILE=/nonexistent/secrets.env"}, "", append([]string{"--plan"}, extra...)...)
	return r, dir
}

func TestPlanOfTheFixtureTree(t *testing.T) {
	r, _ := planArgs(t)
	if r.code != 0 {
		t.Fatalf("exit %d: %s", r.code, r.out)
	}
	assertLines(t, lines(r.out), []string{
		"batch                          tests",
		"001-agent                          3",
		"002-build.1                        8",
		"003-build.2                        8",
		"004-serviceendpoint                1",
		"batches: 4 (largest 8 tests)",
		"defaults: JOBS=3 batches at once, PARALLEL=3 tests per batch",
		"total: 20 tests",
	})
	again, _ := planArgs(t)
	if again.out != r.out {
		t.Errorf("the plan is not deterministic:\n%s\n---\n%s", r.out, again.out)
	}
	for _, not := range []string{"TestAgentPoolHelper", "TestAccMethodIsNotATest", "TestAccNotInATestFile"} {
		if strings.Contains(r.out, not) {
			t.Errorf("plan lists %s", not)
		}
	}
}

func TestPlanRunNarrowsToOneBatch(t *testing.T) {
	r, _ := planArgs(t, "RUN=AgentPool_basic$")
	if r.code != 0 {
		t.Fatalf("exit %d: %s", r.code, r.out)
	}
	assertLines(t, lines(r.out)[1:3], []string{"001-run                            2", "batches: 1 (largest 2 tests)"})
	if !strings.Contains(r.out, "total: 2 tests") {
		t.Errorf("RUN=AgentPool_basic$ should select 2 tests (resource and data source):\n%s", r.out)
	}
	none, _ := planArgs(t, "RUN=^TestAccNothingLikeThis$")
	if none.code == 0 {
		t.Errorf("a RUN that matches nothing must fail, got exit 0:\n%s", none.out)
	}
}

// A RUN that matches more tests than one batch holds (the fixture's 20 against 15) stays one batch.
func TestPlanRunNeverSplitsTheSelection(t *testing.T) {
	r, _ := planArgs(t, "RUN=^TestAcc")
	if r.code != 0 {
		t.Fatalf("exit %d: %s", r.code, r.out)
	}
	assertLines(t, lines(r.out)[1:3], []string{"001-run                           20", "batches: 1 (largest 20 tests)"})
}

func TestPlanArgumentsAreValidated(t *testing.T) {
	for _, bad := range []string{"TAG=Bad Tag", "TAG=waytoolongtag", "JOBS=0", "PARALLEL=x", "--nonsense"} {
		r, _ := planArgs(t, bad)
		if r.code != 2 {
			t.Errorf("%q: exit %d, want 2:\n%s", bad, r.code, r.out)
		}
	}
}

// The real tree: the plan covers exactly the TestAcc functions of the acceptance package, in batches of at
// most 15, and the count is the one the suite itself has.
func TestPlanOfTheRealTreeCoversEveryTestAccFunction(t *testing.T) {
	realDir := filepath.Join("..", "azuredevops", "internal", "acceptancetests")
	if _, err := os.Stat(realDir); err != nil {
		t.Skip("acceptance test directory not present")
	}
	want := 0
	entries, err := filepath.Glob(filepath.Join(realDir, "*_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`^func TestAcc[A-Za-z0-9_]*\(`)
	for _, f := range entries {
		fh, err := os.Open(f)
		if err != nil {
			t.Fatal(err)
		}
		sc := bufio.NewScanner(fh)
		sc.Buffer(make([]byte, 1024*1024), 1024*1024)
		for sc.Scan() {
			if re.MatchString(sc.Text()) {
				want++
			}
		}
		if err := sc.Err(); err != nil {
			t.Fatal(err)
		}
		_ = fh.Close()
	}
	r := runScript(t, script, ".", []string{"ACC_ENV_FILE=/nonexistent/secrets.env"}, "", "--plan")
	if r.code != 0 {
		t.Fatalf("exit %d: %s", r.code, r.out)
	}
	m := regexp.MustCompile(`(?m)^total: (\d+) tests$`).FindStringSubmatch(r.out)
	if m == nil {
		t.Fatalf("no total line:\n%s", r.out)
	}
	if got := atoi(t, m[1]); got != want {
		t.Errorf("plan total %d, source tree has %d TestAcc functions", got, want)
	}
	for _, l := range lines(r.out) {
		f := strings.Fields(l)
		if len(f) == 2 && regexp.MustCompile(`^\d{3}-`).MatchString(f[0]) {
			if n := atoi(t, f[1]); n < 1 || n > 15 {
				t.Errorf("batch %s has %d tests, want 1..15", f[0], n)
			}
		}
	}
}

func TestMissingCredentialsFileStopsBeforeAnythingRuns(t *testing.T) {
	bin := t.TempDir()
	marker := filepath.Join(t.TempDir(), "go-was-called")
	writeExec(t, filepath.Join(bin, "go"), "#!/bin/sh\ntouch "+marker+"\n")
	dir, err := filepath.Abs(fixtureTree)
	if err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(t.TempDir(), "nope.env")
	r := runScript(t, script, ".", []string{"PATH=" + bin + ":" + os.Getenv("PATH"), "TESTACC_DIR=" + dir, "ACC_ENV_FILE=" + missing}, "", "TAG=zzmiss")
	if r.code == 0 {
		t.Fatalf("exit 0 with a missing credentials file:\n%s", r.out)
	}
	if !strings.Contains(r.out, "credentials file not found: "+missing) || !strings.Contains(r.out, "Nothing was run") {
		t.Errorf("unclear message:\n%s", r.out)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("go was invoked although the credentials file is missing")
	}
	if _, err := os.Stat(filepath.Join("..", "acc-logs", "zzmiss")); err == nil {
		t.Error("a log directory was created although nothing ran")
	}
}

func atoi(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatalf("not a number: %q", s)
	}
	return n
}

func writeExec(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o700); err != nil { //nolint:gosec // a scratch executable
		t.Fatal(err)
	}
}

// ---- a whole run, rehearsed against fakes ----------------------------------------------------------

// fakeGo answers `go test -c ... -o <bin> .` by writing <bin>, a shell script that plays the test binary:
// for every name in -test.run it prints PASS, or FAIL for *_fail, SKIP for *_skip, nothing for *_lost.
const fakeGo = `#!/bin/sh
[ "$1" = test ] && [ "$2" = -c ] || { echo "fake go: unexpected: $*" >&2; exit 9; }
out=""
while [ $# -gt 0 ]; do [ "$1" = -o ] && out="$2"; shift; done
cat >"$out" <<'BIN'
#!/bin/sh
run=""
while [ $# -gt 0 ]; do case "$1" in -test.run) run="$2" ;; esac; shift; done
echo "$run" >>"$FAKE_STATE/invocations"
[ "$TF_ACC" = 1 ] || { echo "TF_ACC missing" >&2; exit 9; }
[ -n "$AZDO_TEST_RUN_TAG" ] && [ "$AZDO_TEST_PROJECT_POOL" = 1 ] && [ "$AZDO_TEST_OWN_PROJECT" = 1 ] || { echo "defaults missing" >&2; exit 9; }
[ "$AZDO_TEST_PROJECT_POOL_SIZE" = "7" ] || { echo "env file not applied" >&2; exit 9; }
if [ "$run" = '^TestAccProjectPoolRelease$' ]; then
  [ "$AZDO_TEST_PROJECT_POOL_RELEASE_TAG" = "$AZDO_TEST_RUN_TAG" ] || exit 9
  echo "released 2 projects"; echo "--- PASS: TestAccProjectPoolRelease (0.10s)"; exit 0
fi
rc=0
for n in $(echo "$run" | sed -e 's/^\^(//' -e 's/)\$$//' | tr '|' ' '); do
  echo "=== RUN   $n"
  case "$n" in
    *_fail) echo "    x_test.go:1: boom"; echo "--- FAIL: $n (0.10s)"; rc=1 ;;
    *_skip) echo "    x_test.go:2: AZDO_TEST_FAKE_PREREQ is not set"; echo "--- SKIP: $n (0.00s)" ;;
    *_lost) ;;
    *) echo "--- PASS: $n (0.10s)"; echo "    --- FAIL: $n/subtest (0.00s)" ;;
  esac
done
exit $rc
BIN
chmod +x "$out"
`

// fakeCurl records its arguments, reads curl's config from stdin (where the token travels) and answers with
// one project that still carries the run tag, taken from $FAKE_STATE/leftover when that file exists.
const fakeCurl = `#!/bin/sh
echo "$*" >"$FAKE_STATE/curl-args"
cat >"$FAKE_STATE/curl-config"
if [ -f "$FAKE_STATE/leftover" ]; then
  printf '{"count":1,"value":[{"id":"1","name":"%s","state":"wellFormed"}]}' "$(cat "$FAKE_STATE/leftover")"
else
  printf '{"count":1,"value":[{"id":"1","name":"betterado-standing-demo","state":"wellFormed"}]}'
fi
`

const secretToken = "fake-token-0f3c9a-do-not-print"

type scratch struct {
	root, state, envFile, path string
}

// newScratch makes a git repository holding a copy of the script and of tests (name -> file), plus fakes.
func newScratch(t *testing.T, tests map[string][]string) scratch {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not available")
	}
	root := t.TempDir()
	acc := filepath.Join(root, "azuredevops", "internal", "acceptancetests")
	if err := os.MkdirAll(acc, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "scripts"), 0o750); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	writeExec(t, filepath.Join(root, "scripts", script), string(body))
	for file, names := range tests {
		var b strings.Builder
		b.WriteString("package acceptancetests\n\nimport \"testing\"\n")
		for _, n := range names {
			fmt.Fprintf(&b, "\nfunc %s(t *testing.T) {}\n", n)
		}
		if err := os.WriteFile(filepath.Join(acc, file), []byte(b.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	outside := t.TempDir()
	state := filepath.Join(outside, "state")
	bin := filepath.Join(outside, "bin")
	for _, d := range []string{state, bin} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	writeExec(t, filepath.Join(bin, "go"), fakeGo)
	writeExec(t, filepath.Join(bin, "curl"), fakeCurl)
	envFile := filepath.Join(outside, "acc.env")
	// The env file tries to switch the project pool off: the fake test binary fails unless the script
	// still hands it AZDO_TEST_PROJECT_POOL=1.
	content := "AZDO_ORG_SERVICE_URL=https://example.invalid/org\nAZDO_PERSONAL_ACCESS_TOKEN=" + secretToken + "\nAZDO_TEST_PROJECT_POOL_SIZE=7\nAZDO_TEST_PROJECT_POOL=\n"
	if err := os.WriteFile(envFile, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	s := scratch{root: root, state: state, envFile: envFile, path: bin + ":" + os.Getenv("PATH")}
	s.git(t, "init", "-q")
	s.commit(t)
	return s
}

func (s scratch) git(t *testing.T, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = s.root
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + s.state, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_AUTHOR_NAME=fixture", "GIT_AUTHOR_EMAIL=fixture", "GIT_COMMITTER_NAME=fixture", "GIT_COMMITTER_EMAIL=fixture",
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func (s scratch) commit(t *testing.T) {
	t.Helper()
	s.git(t, "add", "-A")
	s.git(t, "commit", "-q", "-m", "fixture", "--allow-empty")
}

func (s scratch) run(t *testing.T, extraEnv []string, args ...string) result {
	t.Helper()
	env := append([]string{
		"PATH=" + s.path, "FAKE_STATE=" + s.state, "ACC_ENV_FILE=" + s.envFile,
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
	}, extraEnv...)
	return runScript(t, filepath.Join(s.root, "scripts", script), s.root, env, "", args...)
}

var rehearsalTests = map[string][]string{
	"resource_agent_pool_test.go": {"TestAccAgentPool_basic", "TestAccAgentPool_fail", "TestAccAgentPool_skip", "TestAccAgentPool_lost"},
	"resource_build_test.go":      {"TestAccBuild_one", "TestAccBuild_two"},
	"data_feed_test.go":           {"TestAccFeed_one"},
}

func TestRehearsalReportsFailuresMissingAndSkipsAndRetriesNothing(t *testing.T) {
	s := newScratch(t, rehearsalTests)
	if err := os.WriteFile(filepath.Join(s.state, "leftover"), []byte("test-acc-reh1-0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := s.run(t, nil, "TAG=reh1", "JOBS=2", "PARALLEL=1")
	if r.code != 1 {
		t.Fatalf("exit %d, want 1:\n%s", r.code, r.out)
	}
	for _, want := range []string{
		"testacc: tag reh1, head ",
		"(clean)",
		"7 tests in 3 batches, 2 batches at once x -parallel 1",
		"TOTAL (3 batches)",
		"FAIL     TestAccAgentPool_fail",
		"acc-logs/reh1/001-agent.log",
		"MISSING  TestAccAgentPool_lost",
		"1  AZDO_TEST_FAKE_PREREQ",
		"returning the pool projects leased under tag reh1",
		"released 2 projects",
		"LEFTOVER projects still carrying tag reh1 (1)",
		"test-acc-reh1-0123456789",
		"head: ",
		"testacc: FAIL (1 failed, 1 missing, of 7)",
	} {
		if !strings.Contains(r.out, want) {
			t.Errorf("output lacks %q:\n%s", want, r.out)
		}
	}
	// Subtests ("    --- FAIL: x/subtest") are never counted: 7 tests, only the one named _fail failed.
	if strings.Contains(r.out, "subtest") {
		t.Errorf("a subtest leaked into the output:\n%s", r.out)
	}
	// No retry: every batch ran once, plus the one pool release.
	inv, err := os.ReadFile(filepath.Join(s.state, "invocations"))
	if err != nil {
		t.Fatal(err)
	}
	if n := len(lines(string(inv))); n != 4 {
		t.Errorf("test binary invoked %d times, want 4 (3 batches + the release):\n%s", n, inv)
	}
	// The credentials never reach the output, the logs or a command line.
	assertNoSecret(t, r.out, s)
}

func assertNoSecret(t *testing.T, out string, s scratch) {
	t.Helper()
	if strings.Contains(out, secretToken) || strings.Contains(out, "example.invalid") {
		t.Errorf("a credential value reached the output:\n%s", out)
	}
	args, err := os.ReadFile(filepath.Join(s.state, "curl-args"))
	if err != nil {
		t.Fatalf("curl was not called: %v", err)
	}
	if strings.Contains(string(args), secretToken) || strings.Contains(string(args), "example.invalid") {
		t.Errorf("a credential value was put on curl's command line: %s", args)
	}
	cfg, err := os.ReadFile(filepath.Join(s.state, "curl-config"))
	if err != nil || !strings.Contains(string(cfg), secretToken) {
		t.Errorf("the token should reach curl through its config on stdin (err %v)", err)
	}
	walkErr := filepath.WalkDir(filepath.Join(s.root, "acc-logs"), func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if b, rerr := os.ReadFile(p); rerr == nil && bytes.Contains(b, []byte(secretToken)) {
			t.Errorf("the token is in %s", p)
		}
		return nil
	})
	if walkErr != nil {
		t.Errorf("scanning the logs: %v", walkErr)
	}
}

func greenTests() map[string][]string {
	return map[string][]string{
		"resource_agent_pool_test.go": {"TestAccAgentPool_basic", "TestAccAgentPool_skip"},
		"data_feed_test.go":           {"TestAccFeed_one"},
	}
}

func TestRehearsalGreenRunOnACleanTreeExitsZero(t *testing.T) {
	s := newScratch(t, greenTests())
	r := s.run(t, nil, "TAG=reh2")
	if r.code != 0 {
		t.Fatalf("exit %d, want 0:\n%s", r.code, r.out)
	}
	if !strings.Contains(r.out, "testacc: OK (3 tests, 0 failed, 0 missing)") || !strings.Contains(r.out, "leftover projects for tag reh2: 0") {
		t.Errorf("unexpected output:\n%s", r.out)
	}
	if _, err := os.Stat(filepath.Join(s.root, "acc-logs", "reh2", "acceptancetests.test")); err == nil {
		t.Error("the compiled test binary was left behind")
	}
	again := s.run(t, nil, "TAG=reh2")
	if again.code != 2 || !strings.Contains(again.out, "already exists") {
		t.Errorf("re-using a tag must be refused (exit %d):\n%s", again.code, again.out)
	}
}

func TestRehearsalDirtyTreeExitsNonZeroUnlessAllowed(t *testing.T) {
	s := newScratch(t, greenTests())
	if err := os.WriteFile(filepath.Join(s.root, "scratch.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := s.run(t, nil, "TAG=reh3")
	if r.code != 3 {
		t.Fatalf("exit %d, want 3 (green but dirty):\n%s", r.code, r.out)
	}
	if !strings.Contains(r.out, "DIRTY: 1 uncommitted paths") || !strings.Contains(r.out, "the tree is not clean") {
		t.Errorf("the dirty tree is not reported:\n%s", r.out)
	}
	ok := s.run(t, []string{"ALLOW_DIRTY=1"}, "TAG=reh4")
	if ok.code != 0 {
		t.Errorf("ALLOW_DIRTY=1: exit %d, want 0:\n%s", ok.code, ok.out)
	}
}

func TestRehearsalRunScopesToMatchingTestsInOneBatch(t *testing.T) {
	s := newScratch(t, greenTests())
	r := s.run(t, nil, "TAG=reh5", "RUN=^TestAccFeed_one$")
	if r.code != 0 || !strings.Contains(r.out, "1 tests in 1 batches") {
		t.Errorf("exit %d:\n%s", r.code, r.out)
	}
	inv, err := os.ReadFile(filepath.Join(s.state, "invocations"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(inv), "^(TestAccFeed_one)$") || strings.Contains(string(inv), "TestAccAgentPool") {
		t.Errorf("RUN did not scope the run:\n%s", inv)
	}
}
