#!/usr/bin/env bash
# The only release logic. CI and a local shell run this same file.
#
#   release.sh version   print X.Y.Z from the top '## [' heading of CHANGELOG.md, or nothing when
#                        that heading is '## [Unreleased]'; a malformed heading is an error
#   release.sh notes     print the GitHub release body for that version
#   release.sh check     publish nothing: prove what a merge to main would do; the last line is
#                        'release-check: merging publishes vX.Y.Z' or '... publishes nothing'
#   release.sh publish   (CI, on main) tag HEAD and run goreleaser; RELEASE_DRY_RUN=1 prints
#                        every command and runs none that writes
#
# Environment: CHANGELOG (default ./CHANGELOG.md), RELEASE_REPO or GITHUB_REPOSITORY (owner/name;
# default from the origin remote), GH_TOKEN or GITHUB_TOKEN (optional for lookups; publish needs
# GITHUB_TOKEN and GPG_FINGERPRINT), GITHUB_OUTPUT (publish writes published= and version= there).
# Needs bash, git, curl and awk; check and publish also need goreleaser (make tools).

set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
CHANGELOG="${CHANGELOG:-$ROOT/CHANGELOG.md}"
export PATH="$ROOT/bin:$PATH"

# GitHub rejects a release body over 125,000 characters; stay well under it.
NOTES_LIMIT=100000
GITHUB_NOTES_LIMIT=125000
SEMVER_RE='(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)'

die() { echo "release: $*" >&2; exit 1; }
say() { echo "release: $*"; }

# char_len <text>: characters, not bytes, whenever the machine has a UTF-8 locale.
char_len() { printf '%s' "$1" | LC_ALL=C.UTF-8 wc -m | tr -d '[:space:]'; }

# trim_blank: drop blank lines at the start and the end of stdin.
trim_blank() {
  awk 'NF { started = 1 } started { buf[++n] = $0 } END { while (n && buf[n] ~ /^[[:space:]]*$/) n--; for (i = 1; i <= n; i++) print buf[i] }'
}

# ---- pure parts: no network, no git ----

# changelog_version: X.Y.Z, nothing for [Unreleased], an error for anything else.
changelog_version() {
  local heading
  heading="$(grep -m1 '^## \[' "$CHANGELOG" || true)"
  [[ -n $heading ]] || die "$CHANGELOG has no '## [' heading"
  if [[ $heading =~ ^##\ \[Unreleased\][[:space:]]*$ ]]; then
    return 0
  elif [[ $heading =~ ^##\ \[($SEMVER_RE)\][[:space:]]*$ ]]; then
    printf '%s\n' "${BASH_REMATCH[1]}"
  else
    die "malformed top heading '$heading': expected '## [Unreleased]' or '## [X.Y.Z]' with no date (the date is the release's)"
  fi
}

# semver_cmp <a> <b>: prints -1, 0 or 1 for a<b, a=b, a>b (both X.Y.Z).
semver_cmp() {
  local -a a b
  local i
  IFS=. read -ra a <<<"$1"
  IFS=. read -ra b <<<"$2"
  for i in 0 1 2; do
    if ((10#${a[i]} > 10#${b[i]})); then echo 1; return 0; fi
    if ((10#${a[i]} < 10#${b[i]})); then echo -1; return 0; fi
  done
  echo 0
}

# version_vs_tags <version> <tag list, one per line>: prints 'equal' when v<version> is in the
# list, else 'greater' when the version is above every vX.Y.Z tag, else 'lower'.
version_vs_tags() {
  local version="$1" tags="$2" tag verdict=greater
  while IFS= read -r tag; do
    [[ $tag =~ ^v($SEMVER_RE)$ ]] || continue
    case "$(semver_cmp "$version" "${tag#v}")" in
      0) echo equal; return 0 ;;
      -1) verdict=lower ;;
    esac
  done <<<"$tags"
  echo "$verdict"
}

# changelog_section <version>: the lines under '## [<version>]' up to the next '## [' heading,
# trimmed. Fenced code is skipped when looking for headings.
changelog_section() {
  awk -v want="## [$1]" '
    /^```/ { fence = !fence }
    !fence && /^## \[/ { if (on) exit; if ($0 == want) { on = 1; next } }
    on { print }
  ' "$CHANGELOG" | trim_blank
}

repo_slug() {
  local url
  if [[ -n ${RELEASE_REPO:-} ]]; then printf '%s\n' "$RELEASE_REPO"; return 0; fi
  if [[ -n ${GITHUB_REPOSITORY:-} ]]; then printf '%s\n' "$GITHUB_REPOSITORY"; return 0; fi
  url="$(git -C "$ROOT" remote get-url origin 2>/dev/null)" || die "set RELEASE_REPO=owner/name: this checkout has no origin remote"
  url="${url%.git}"
  printf '%s\n' "${url#*github.com[:/]}"
}

# notes_for <version>: the release body. The whole section when it fits NOTES_LIMIT; else the
# introduction plus the longest run of whole '###' subsections that fits, then a link to the
# full section at the tag.
notes_for() {
  local version="$1" body line trailer anchor budget used=0 n i acc=""
  local -a chunks=("")
  local fence=0 idx=0
  body="$(changelog_section "$version")"
  [[ -n $body ]] || die "the section '## [$version]' of $CHANGELOG is empty or missing"
  if (($(char_len "$body") <= NOTES_LIMIT)); then
    printf '%s\n' "$body"
    return 0
  fi
  while IFS= read -r line; do
    [[ $line == '```'* ]] && fence=$((1 - fence))
    if ((!fence)) && [[ $line == '### '* ]]; then
      idx=$((idx + 1))
      chunks[idx]=""
    fi
    chunks[idx]+="$line"$'\n'
  done <<<"$body"
  anchor="${version//./}"
  trailer=$'\n\n---\n\n'"This description is cut to the length GitHub allows. The full notes of this release: [CHANGELOG.md at v${version}](https://github.com/$(repo_slug)/blob/v${version}/CHANGELOG.md#${anchor})."
  budget=$((NOTES_LIMIT - $(char_len "$trailer")))
  for i in "${!chunks[@]}"; do
    n="$(char_len "${chunks[i]}")"
    ((used + n <= budget)) || break
    used=$((used + n))
    acc+="${chunks[i]}"
  done
  acc="$(printf '%s' "$acc" | trim_blank)"
  [[ -n $acc ]] || die "the introduction of '## [$version]' alone is longer than $NOTES_LIMIT characters"
  printf '%s%s\n' "$acc" "$trailer"
}

# ---- lookups: network and git, degrade without failing ----

# release_state <tag>: 'yes' (a published release with its signature), 'incomplete' (a release
# without the signature file: a run died while uploading), 'no' or 'unknown' (no answer).
release_state() {
  local tag="$1" token code url out
  token="${GH_TOKEN:-${GITHUB_TOKEN:-}}"
  url="https://api.github.com/repos/$(repo_slug)/releases/tags/$tag"
  out="$(mktemp)"
  code="$(release_lookup "$url" "$out" "$token")"
  # a stale or unrelated token must not hide a public release: ask again without it
  if [[ -n $token && ($code == 401 || $code == 403) ]]; then code="$(release_lookup "$url" "$out" "")"; fi
  case "$code" in
    200)
      if command -v jq >/dev/null 2>&1 && ! jq -e '[.assets[].name] | any(endswith("_SHA256SUMS.sig"))' "$out" >/dev/null 2>&1; then
        echo incomplete
      else
        echo yes
      fi
      ;;
    404) echo no ;;
    *) echo unknown ;;
  esac
  rm -f "$out"
}

# release_lookup <url> <body file> <token or empty>: prints the HTTP status (000 without an answer).
release_lookup() {
  local url="$1" out="$2" token="$3"
  if [[ -n $token ]]; then
    # the token goes in through a config file descriptor, never on the command line
    curl -sS --max-time 20 -o "$out" -w '%{http_code}' -H 'Accept: application/vnd.github+json' \
      -K <(printf 'header = "Authorization: Bearer %s"\n' "$token") "$url" 2>/dev/null || true
  else
    curl -sS --max-time 20 -o "$out" -w '%{http_code}' -H 'Accept: application/vnd.github+json' "$url" 2>/dev/null || true
  fi
}

# known_tags: every vX.Y.Z tag, local and (best effort) on origin, one per line.
known_tags() {
  {
    git -C "$ROOT" tag -l 'v[0-9]*'
    GIT_TERMINAL_PROMPT=0 timeout 30 git -C "$ROOT" ls-remote --tags --refs origin 'v[0-9]*' 2>/dev/null | sed 's#.*refs/tags/##' || true
  } | sort -u
}

# ---- commands ----

cmd_version() { changelog_version; }

cmd_notes() {
  local version
  version="$(changelog_version)"
  [[ -n $version ]] || die "the top heading is [Unreleased]: there is no release to describe"
  notes_for "$version"
}

set_output() {
  [[ -n ${GITHUB_OUTPUT:-} ]] || return 0
  printf '%s=%s\n' "$1" "$2" >>"$GITHUB_OUTPUT"
}

# run <command...>: print it; run it unless this is a dry run.
run() {
  if [[ -n ${RELEASE_DRY_RUN:-} ]]; then
    echo "[dry run] $*"
  else
    echo "+ $*"
    "$@"
  fi
}

require_goreleaser() {
  command -v goreleaser >/dev/null 2>&1 || die "goreleaser is not on PATH: run 'make tools' (it installs the pinned version into ./bin)"
}

cmd_check() {
  local version tag tags position state body size archives verdict
  version="$(changelog_version)"
  if [[ -z $version ]]; then
    say "the top heading is [Unreleased]: a merge publishes nothing"
    verdict="release-check: merging publishes nothing"
  else
    tag="v$version"
    tags="$(known_tags)"
    position="$(version_vs_tags "$version" "$tags")"
    case "$position" in
      lower) die "version $version is lower than an existing tag ($(printf '%s\n' "$tags" | sort -V | tail -n1)): the top heading of $CHANGELOG must be above every tag" ;;
      greater) say "$version is above every existing tag"; verdict="release-check: merging publishes $tag" ;;
      equal)
        state="$(release_state "$tag")"
        case "$state" in
          yes) say "$tag already has a GitHub release"; verdict="release-check: merging publishes nothing" ;;
          unknown)
            say "cannot reach the GitHub release lookup (no network or no access): using the tag lookup, so $tag counts as released"
            verdict="release-check: merging publishes nothing"
            ;;
          *)
            git -C "$ROOT" merge-base --is-ancestor "$tag" HEAD ||
              die "tag $tag exists without a complete GitHub release and does not point at an ancestor of HEAD: publishing would fail"
            say "tag $tag exists at an ancestor and has no complete GitHub release: the merge completes it"
            verdict="release-check: merging publishes $tag"
            ;;
        esac
        ;;
    esac
    body="$(notes_for "$version")"
    size="$(char_len "$body")"
    ((size > 0 && size <= GITHUB_NOTES_LIMIT)) || die "release notes are $size characters: must be 1..$GITHUB_NOTES_LIMIT"
    say "release notes for $version: $size characters (limit $NOTES_LIMIT, GitHub rejects over $GITHUB_NOTES_LIMIT)"
  fi
  require_goreleaser
  (cd "$ROOT" && goreleaser check)
  (cd "$ROOT" && goreleaser release --snapshot --clean --skip=sign,publish)
  archives="$(find "$ROOT/dist" -maxdepth 1 -name '*.zip' -printf '%f\n' | sort)"
  [[ -n $archives ]] || die "goreleaser built no archives"
  say "archives built ($(printf '%s\n' "$archives" | wc -l | tr -d '[:space:]')):"
  printf '%s\n' "$archives" | sed 's/^/  /'
  echo "$verdict"
}

# tag_action <tag> <head>: what publish does about the tag. 'create' when there is none, 'keep' when
# it is at head, 'move' when it is at an ancestor of head (a failed earlier run left it there). A tag
# anywhere else is an error: this checkout is older than the tag, so re-run the newer run instead.
tag_action() {
  local tag="$1" head="$2" tagged
  if ! tagged="$(git -C "$ROOT" rev-parse -q --verify "refs/tags/$tag^{commit}")"; then
    echo create
  elif [[ $tagged == "$head" ]]; then
    echo keep
  elif git -C "$ROOT" merge-base --is-ancestor "$tagged" "$head"; then
    echo move
  else
    die "tag $tag points at $tagged, which is not an ancestor of HEAD ($head): re-run the run of the newer commit"
  fi
}

cmd_publish() {
  local ref version tag state head
  ref="${GITHUB_REF:-$(git -C "$ROOT" symbolic-ref -q HEAD || true)}"
  if [[ $ref != refs/heads/main ]]; then
    [[ -n ${RELEASE_DRY_RUN:-} ]] || die "publish runs on main only (this is '${ref:-a detached head}'); RELEASE_DRY_RUN=1 rehearses it anywhere"
    say "dry run on '${ref:-a detached head}', not on main"
  fi
  version="$(changelog_version)"
  if [[ -z $version ]]; then
    say "the top heading is [Unreleased]: nothing to publish"
    set_output published false
    return 0
  fi
  tag="v$version"
  state="$(release_state "$tag")"
  case "$state" in
    yes)
      say "GitHub release $tag exists: nothing to publish"
      set_output published false
      return 0
      ;;
    unknown)
      [[ -n ${RELEASE_DRY_RUN:-} ]] || die "cannot tell whether GitHub release $tag exists (no answer from the API): not guessing"
      say "cannot reach the GitHub release lookup: the rehearsal assumes $tag has no release"
      ;;
    incomplete) say "GitHub release $tag exists without its signature file: completing it" ;;
  esac
  require_goreleaser
  if [[ -z ${RELEASE_DRY_RUN:-} ]]; then
    [[ -n ${GITHUB_TOKEN:-} ]] || die "GITHUB_TOKEN is not set"
    [[ -n ${GPG_FINGERPRINT:-} ]] || die "GPG_FINGERPRINT is not set (import the signing key first)"
  fi
  NOTES_FILE="$(mktemp)"
  trap 'rm -f "$NOTES_FILE"' EXIT
  notes_for "$version" >"$NOTES_FILE"
  say "release notes for $version: $(char_len "$(cat "$NOTES_FILE")") characters"
  head="$(git -C "$ROOT" rev-parse HEAD)"
  case "$(tag_action "$tag" "$head")" in
    create)
      (cd "$ROOT" && run git tag "$tag" "$head")
      (cd "$ROOT" && run git push origin "refs/tags/$tag")
      ;;
    keep) say "tag $tag already points at HEAD ($head): continuing" ;;
    move)
      # no release was published (that case returned above), so nobody has consumed the tag: a failed
      # earlier run is cured by the commit that fixes it, not by deleting the tag by hand
      say "tag $tag points at an earlier commit and has no published release: moving it to HEAD ($head)"
      (cd "$ROOT" && run git tag -f "$tag" "$head")
      (cd "$ROOT" && run git push --force origin "refs/tags/$tag")
      ;;
  esac
  (cd "$ROOT" && run goreleaser release --clean --release-notes "$NOTES_FILE")
  if [[ -z ${RELEASE_DRY_RUN:-} ]]; then
    set_output published true
    set_output version "$version"
    say "published $tag"
  else
    say "dry run: nothing was written"
  fi
}

main() {
  case "${1:-}" in
    version) cmd_version ;;
    notes) cmd_notes ;;
    check) cmd_check ;;
    publish) cmd_publish ;;
    *) echo "usage: release.sh version|notes|check|publish" >&2; exit 2 ;;
  esac
}

if [[ ${BASH_SOURCE[0]} == "$0" ]]; then
  main "$@"
fi
