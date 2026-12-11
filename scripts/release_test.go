package scripts_test

// Tests of scripts/release.sh. The pure parts (the version from the changelog, the comparisons, the
// release notes and their size rule) run on fixture changelogs written into a scratch directory.
// The publish rehearsal runs against a fake `curl` that stands in for the GitHub API, always with
// RELEASE_DRY_RUN=1 or on a path that returns before anything is written: no test tags, pushes or
// publishes anything. Nothing here needs the network or a token.

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	relNotesLimit = 100000
	relRepo       = "example/provider"
)

// relRun sources release.sh and runs body in bash. The environment is the test's own minus any
// GitHub credentials, plus extra.
func relRun(t *testing.T, extra []string, body string) (stdout, stderr string, code int) {
	t.Helper()
	cmd := exec.Command("bash", "-c", body)
	env := []string{}
	for _, kv := range os.Environ() {
		switch {
		case strings.HasPrefix(kv, "GH_TOKEN="), strings.HasPrefix(kv, "GITHUB_TOKEN="),
			strings.HasPrefix(kv, "GITHUB_REF="), strings.HasPrefix(kv, "GITHUB_OUTPUT="),
			strings.HasPrefix(kv, "GITHUB_REPOSITORY="), strings.HasPrefix(kv, "RELEASE_"),
			strings.HasPrefix(kv, "CHANGELOG="):
		default:
			env = append(env, kv)
		}
	}
	env = append(env, extra...)
	cmd.Env = env
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	code = 0
	if err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("running bash: %v", err)
		}
		code = ee.ExitCode()
	}
	return out.String(), errb.String(), code
}

// relChangelog writes a changelog into a scratch directory and returns its path.
func relChangelog(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "CHANGELOG.md")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func relFunc(t *testing.T, changelog, call string) (string, string, int) {
	t.Helper()
	return relRun(t, []string{"CHANGELOG=" + changelog, "RELEASE_REPO=" + relRepo}, "source ./release.sh && "+call)
}

func TestReleaseVersionFromTheTopHeading(t *testing.T) {
	cases := []struct {
		name, changelog, want string
		fail                  bool
	}{
		{"a version heading", "# Changelog\n\nintro\n\n## [3.0.0]\n\nbody\n\n## [2.0.2] - 2026-09-25\n", "3.0.0", false},
		{"unreleased on top publishes nothing", "# Changelog\n\n## [Unreleased]\n\nwork\n\n## [3.0.0]\n", "", false},
		{"trailing blanks are tolerated", "## [10.20.30]  \n", "10.20.30", false},
		{"a dated top heading is malformed", "## [3.0.0] - 2026-12-11\n", "", true},
		{"a v prefix is malformed", "## [v3.0.0]\n", "", true},
		{"a leading zero is malformed", "## [03.0.0]\n", "", true},
		{"two parts are malformed", "## [3.0]\n", "", true},
		{"a pre-release suffix is malformed", "## [3.0.0-rc1]\n", "", true},
		{"no heading at all is an error", "# Changelog\n\nnothing\n", "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			stdout, stderr, code := relFunc(t, relChangelog(t, c.changelog), "changelog_version")
			if c.fail {
				if code == 0 {
					t.Fatalf("want an error, got %q", stdout)
				}
				if !strings.Contains(stderr, "release:") {
					t.Fatalf("the error should say what is wrong, got %q", stderr)
				}
				return
			}
			if code != 0 || strings.TrimSpace(stdout) != c.want {
				t.Fatalf("got %q (exit %d, stderr %q), want %q", stdout, code, stderr, c.want)
			}
		})
	}
}

func TestReleaseSemverCompare(t *testing.T) {
	cases := []struct{ a, b, want string }{
		{"3.0.0", "2.0.2", "1"},
		{"2.0.2", "3.0.0", "-1"},
		{"3.0.0", "3.0.0", "0"},
		{"3.0.10", "3.0.9", "1"},
		{"3.10.0", "3.9.9", "1"},
		{"10.0.0", "9.99.99", "1"},
		{"1.2.3", "1.2.4", "-1"},
	}
	for _, c := range cases {
		stdout, stderr, code := relRun(t, nil, fmt.Sprintf("source ./release.sh && semver_cmp %s %s", c.a, c.b))
		if code != 0 || strings.TrimSpace(stdout) != c.want {
			t.Errorf("semver_cmp %s %s = %q (exit %d, %q), want %s", c.a, c.b, stdout, code, stderr, c.want)
		}
	}
}

func TestReleaseVersionAgainstTags(t *testing.T) {
	tags := "v1.9.0\nv2.0.1\nv2.0.2\nv1.22.0\nnot-a-version\nv3.0.0-rc1"
	cases := []struct{ version, tags, want string }{
		{"3.0.0", tags, "greater"},
		{"2.0.3", tags, "greater"},
		{"2.0.2", tags, "equal"},
		{"2.0.1", tags, "equal"},
		{"2.0.0", tags, "lower"},
		{"1.30.0", tags, "lower"},
		{"0.0.1", "", "greater"},
		{"1.0.0", "v1.0.0", "equal"},
	}
	for _, c := range cases {
		stdout, stderr, code := relRun(t, []string{"TAGS=" + c.tags}, fmt.Sprintf(`source ./release.sh && version_vs_tags %s "$TAGS"`, c.version))
		if code != 0 || strings.TrimSpace(stdout) != c.want {
			t.Errorf("version_vs_tags %s = %q (exit %d, %q), want %s", c.version, stdout, code, stderr, c.want)
		}
	}
}

// relSubsection is a '### name' subsection of about chars characters in 79-character lines.
func relSubsection(name string, chars int) string {
	line := strings.Repeat("x", 78) + "\n"
	return "### " + name + "\n\n" + strings.Repeat(line, chars/len(line)) + "\n"
}

func TestReleaseNotesAreTheWholeSectionWhenItFits(t *testing.T) {
	changelog := "# Changelog\n\npreamble\n\n## [1.2.3]\n\nintro line\n\n### Added\n\n* one\n\n### Fixed\n\n* two\n\n## [1.2.2] - 2026-01-01\n\nolder\n"
	stdout, stderr, code := relFunc(t, relChangelog(t, changelog), "notes_for 1.2.3")
	want := "intro line\n\n### Added\n\n* one\n\n### Fixed\n\n* two\n"
	if code != 0 || stdout != want {
		t.Fatalf("got %q (exit %d, %q), want %q", stdout, code, stderr, want)
	}
}

func TestReleaseNotesOfAnEmptyOrMissingSectionAreAnError(t *testing.T) {
	for name, changelog := range map[string]string{
		"empty":   "## [1.2.3]\n\n\n## [1.2.2] - 2026-01-01\n\nolder\n",
		"missing": "## [1.2.2] - 2026-01-01\n\nolder\n",
	} {
		t.Run(name, func(t *testing.T) {
			stdout, _, code := relFunc(t, relChangelog(t, changelog), "notes_for 1.2.3")
			if code == 0 {
				t.Fatalf("want an error, got %q", stdout)
			}
		})
	}
}

func TestReleaseNotesStopAtTheLastWholeSubsectionThatFits(t *testing.T) {
	section := "intro of the release\n\n" +
		relSubsection("Alpha", 40000) +
		"### Beta\n\nfenced:\n\n```\n### inside a fence is not a heading\n```\n\n" + strings.Repeat(strings.Repeat("y", 78)+"\n", 500) + "\n" +
		relSubsection("Gamma", 40000) +
		relSubsection("Delta", 1000)
	changelog := "# Changelog\n\n## [1.2.3]\n\n" + section + "\n## [1.2.2] - 2026-01-01\n\nolder text\n"
	stdout, stderr, code := relFunc(t, relChangelog(t, changelog), "notes_for 1.2.3")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	runes := len([]rune(stdout))
	if runes > relNotesLimit {
		t.Errorf("notes are %d characters, limit %d", runes, relNotesLimit)
	}
	for _, want := range []string{
		"intro of the release", "### Alpha", "### Beta", "### inside a fence is not a heading",
		"[CHANGELOG.md at v1.2.3](https://github.com/" + relRepo + "/blob/v1.2.3/CHANGELOG.md#123)",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("notes should contain %q", want)
		}
	}
	for _, unwanted := range []string{"### Gamma", "### Delta", "older text", "## [1.2.2]"} {
		if strings.Contains(stdout, unwanted) {
			t.Errorf("notes must not contain %q: the prefix stops at the first subsection that does not fit", unwanted)
		}
	}
	if !strings.HasPrefix(stdout, "intro of the release\n\n### Alpha\n") {
		t.Errorf("notes should start with the section's own text, got %.60q", stdout)
	}
}

func TestReleaseNotesCountCharactersNotBytes(t *testing.T) {
	if _, _, code := relRun(t, nil, `[ "$(printf 'é' | LC_ALL=C.UTF-8 wc -m | tr -d ' ')" = 1 ]`); code != 0 {
		t.Skip("no UTF-8 locale on this machine: lengths fall back to bytes")
	}
	// 60,000 two-byte characters: 120,000 bytes but under the limit in characters.
	body := strings.Repeat(strings.Repeat("é", 78)+"\n", 760)
	changelog := "## [1.2.3]\n\n### One\n\n" + body + "\n### Two\n\nsecond\n"
	stdout, _, code := relFunc(t, relChangelog(t, changelog), "notes_for 1.2.3")
	if code != 0 || !strings.Contains(stdout, "### Two") || strings.Contains(stdout, "CHANGELOG.md at") {
		t.Fatalf("a section under the limit in characters must be kept whole (exit %d, %d bytes)", code, len(stdout))
	}
}

func TestReleaseNotesIntroductionAloneTooLongIsAnError(t *testing.T) {
	changelog := "## [1.2.3]\n\n" + strings.Repeat(strings.Repeat("z", 78)+"\n", 1400) + "\n### Tail\n\nx\n"
	stdout, stderr, code := relFunc(t, relChangelog(t, changelog), "notes_for 1.2.3")
	if code == 0 {
		t.Fatalf("want an error, got %d bytes", len(stdout))
	}
	if !strings.Contains(stderr, "introduction") {
		t.Errorf("the error should name the introduction, got %q", stderr)
	}
}

func TestReleaseCommandsOnTheRealChangelogAgree(t *testing.T) {
	changelog, err := filepath.Abs("../CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	version, stderr, code := relRun(t, []string{"CHANGELOG=" + changelog, "RELEASE_REPO=" + relRepo}, "./release.sh version")
	if code != 0 {
		t.Fatalf("version failed: %s", stderr)
	}
	version = strings.TrimSpace(version)
	if version == "" {
		_, _, code = relRun(t, []string{"CHANGELOG=" + changelog}, "./release.sh notes")
		if code == 0 {
			t.Fatal("notes must fail when the top heading is [Unreleased]")
		}
		return
	}
	notes, stderr, code := relRun(t, []string{"CHANGELOG=" + changelog, "RELEASE_REPO=" + relRepo}, "./release.sh notes")
	if code != 0 {
		t.Fatalf("notes failed: %s", stderr)
	}
	if n := len([]rune(notes)); n == 0 || n > 125000 {
		t.Errorf("notes of %s are %d characters: GitHub accepts 1 to 125000", version, n)
	}
}

// ---- publish: always a rehearsal, or a path that returns before it writes ----

const relFakeCurl = `#!/bin/sh
out=""
while [ $# -gt 0 ]; do
  if [ "$1" = "-o" ]; then out="$2"; shift; fi
  shift
done
[ -n "$out" ] && printf '%s' "$FAKE_CURL_BODY" >"$out"
printf '%s' "$FAKE_CURL_CODE"
`

// relPublish runs `release.sh publish` with a fake curl answering the release lookup.
func relPublish(t *testing.T, changelog, ref, httpCode, body string, extra ...string) (string, string, int) {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "curl"), []byte(relFakeCurl), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "goreleaser"), []byte("#!/bin/sh\necho unexpected goreleaser call >&2\nexit 99\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	env := append([]string{
		"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"),
		"CHANGELOG=" + changelog, "RELEASE_REPO=" + relRepo,
		"FAKE_CURL_CODE=" + httpCode, "FAKE_CURL_BODY=" + body,
	}, extra...)
	if ref != "" {
		env = append(env, "GITHUB_REF="+ref)
	}
	return relRun(t, env, "./release.sh publish")
}

const relSigned = `{"assets":[{"name":"p_9.9.9_SHA256SUMS"},{"name":"p_9.9.9_SHA256SUMS.sig"}]}`

func TestReleasePublishRefusesOffMain(t *testing.T) {
	_, stderr, code := relPublish(t, relChangelog(t, "## [9.9.9]\n\nbody\n"), "refs/heads/feature", "404", "")
	if code == 0 || !strings.Contains(stderr, "main only") {
		t.Fatalf("want a refusal naming main, got exit %d: %q", code, stderr)
	}
}

func TestReleasePublishWithUnreleasedOnTopDoesNothing(t *testing.T) {
	stdout, stderr, code := relPublish(t, relChangelog(t, "## [Unreleased]\n\n## [9.9.9]\n\nbody\n"), "refs/heads/main", "404", "")
	if code != 0 || !strings.Contains(stdout, "nothing to publish") || strings.Contains(stdout, "git tag") {
		t.Fatalf("got exit %d: %q %q", code, stdout, stderr)
	}
}

func TestReleasePublishWithAnExistingReleaseDoesNothing(t *testing.T) {
	out := filepath.Join(t.TempDir(), "github-output")
	stdout, stderr, code := relPublish(t, relChangelog(t, "## [9.9.9]\n\nbody\n"), "refs/heads/main", "200", relSigned, "GITHUB_OUTPUT="+out)
	if code != 0 || !strings.Contains(stdout, "release v9.9.9 exists") || strings.Contains(stdout, "git tag") {
		t.Fatalf("got exit %d: %q %q", code, stdout, stderr)
	}
	got, err := os.ReadFile(out)
	if err != nil || !strings.Contains(string(got), "published=false") {
		t.Errorf("the job output should say nothing was published: %q (%v)", got, err)
	}
}

func TestReleasePublishRehearsalPrintsEveryWritingCommandAndRunsNone(t *testing.T) {
	cases := map[string]struct{ code, body string }{
		"no release yet":                     {"404", ""},
		"a release that lacks its signature": {"200", `{"assets":[{"name":"p_9.9.9_linux_amd64.zip"}]}`},
		"no answer from the API":             {"500", ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			stdout, stderr, code := relPublish(t, relChangelog(t, "## [9.9.9]\n\nbody\n"), "refs/heads/feature", c.code, c.body, "RELEASE_DRY_RUN=1")
			if code != 0 {
				t.Fatalf("exit %d: %s%s", code, stdout, stderr)
			}
			tag := strings.Index(stdout, "[dry run] git tag v9.9.9 ")
			push := strings.Index(stdout, "[dry run] git push origin refs/tags/v9.9.9")
			rel := strings.Index(stdout, "[dry run] goreleaser release --clean --release-notes ")
			if tag < 0 || push < tag || rel < push {
				t.Errorf("want tag, push, goreleaser in that order, got:\n%s", stdout)
			}
			if strings.Contains(stderr, "unexpected goreleaser call") {
				t.Error("a dry run must not run goreleaser")
			}
			if !strings.Contains(stdout, "dry run: nothing was written") {
				t.Errorf("the rehearsal should end by saying nothing was written:\n%s", stdout)
			}
		})
	}
}

func TestReleasePublishWithoutAnAnswerFromGitHubDoesNotGuess(t *testing.T) {
	_, stderr, code := relPublish(t, relChangelog(t, "## [9.9.9]\n\nbody\n"), "refs/heads/main", "500", "")
	if code == 0 || !strings.Contains(stderr, "not guessing") {
		t.Fatalf("want a refusal to guess, got exit %d: %q", code, stderr)
	}
}

// TestReleaseTagActionCuresAFailedRunWithANewCommit: a tag left by a run that died is moved to the
// commit that fixes it; a tag at a commit that is not an ancestor (an older run re-run) is refused.
func TestReleaseTagActionCuresAFailedRunWithANewCommit(t *testing.T) {
	repo := t.TempDir()
	env := []string{"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid"}
	setup := `set -e; cd "$REPO"; git init -q .
git commit -q --allow-empty -m a; git tag a
git commit -q --allow-empty -m b; git tag b
git commit -q --allow-empty -m c; git tag c
git tag v1.0.0 b
git checkout -q -b side a; git commit -q --allow-empty -m side; git tag side`
	if _, stderr, code := relRun(t, append(env, "REPO="+repo), setup); code != 0 {
		t.Fatalf("scratch repository: exit %d: %s", code, stderr)
	}
	call := func(tag, head string) (string, string, int) {
		return relRun(t, append(env, "REPO="+repo, "RELEASE_REPO="+relRepo),
			fmt.Sprintf(`source ./release.sh && ROOT="$REPO" && tag_action %s "$(git -C "$REPO" rev-parse %s)"`, tag, head))
	}
	cases := []struct {
		name, tag, head, want string
		fail                  bool
	}{
		{"no tag yet", "v2.0.0", "c", "create", false},
		{"the tag is at head", "v1.0.0", "b", "keep", false},
		{"the tag is at an ancestor of head", "v1.0.0", "c", "move", false},
		{"the tag is ahead of this checkout", "v1.0.0", "a", "", true},
		{"the tag is on another line of history", "v1.0.0", "side", "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			stdout, stderr, code := call(c.tag, c.head)
			if c.fail {
				if code == 0 || !strings.Contains(stderr, "not an ancestor") {
					t.Fatalf("want a refusal, got exit %d: %q %q", code, stdout, stderr)
				}
				return
			}
			if code != 0 || strings.TrimSpace(stdout) != c.want {
				t.Fatalf("want %q, got exit %d: %q %q", c.want, code, stdout, stderr)
			}
		})
	}
}
