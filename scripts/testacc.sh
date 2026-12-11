#!/usr/bin/env bash
# The live acceptance suite: every TestAcc* function of azuredevops/internal/acceptancetests, run against
# a real Azure DevOps organisation. This is what `make testacc` calls; run it once, when the work closes.
#
#   scripts/testacc.sh [--plan] [TAG=<tag>] [RUN=<regexp>] [JOBS=<n>] [PARALLEL=<n>]
#
# Settings (an argument wins over the environment, the environment over the default):
#   ACC_ENV_FILE  dotenv file with the credentials (default <repository>/secrets.env, gitignored). It is
#                 sourced inside this script's own subshells with `set -a`; its values are never printed
#                 and never put on a command line.
#   TAG           run tag, 1-8 lowercase letters or digits (default: generated). Every project a test
#                 creates or leases carries it, so the run's leftovers can be found and returned.
#   RUN           a regular expression: only the matching TestAcc functions, all in ONE batch (never split;
#                 -parallel still bounds how many run at once).
#   JOBS          batches run at the same time.
#   PARALLEL      `-parallel` of each batch: tests run at the same time inside one batch.
#   ALLOW_DIRTY=1 accept an uncommitted tree (the run is then not evidence for the commit).
#   --plan        print the batches and totals; needs no credentials and no network, runs nothing.
#
# Anything else the tests read (the sweeper's keep-list, the project pool's size, the optional
# prerequisites of individual tests) comes from the env file or the caller's environment; this script
# defines none of it. It sets only TF_ACC=1, AZDO_TEST_RUN_TAG, and, unless already set, the project pool
# (AZDO_TEST_PROJECT_POOL=1, AZDO_TEST_OWN_PROJECT=1).
#
# With the pool on, no code path of a test run creates, restores or deletes a project: the provider the
# tests serve leases a standing project by rename and returns it by rename, and fails where it cannot (a
# test that needs a real project create, or a Tfvc or non-Agile project, skips under the pool). This
# script calls no create or delete route: after the batches it returns the pool projects leased under its
# tag (TestAccProjectPoolRelease, by rename) and lists the organisation's project names once (a GET) to
# report whatever still carries the tag; the list is filtered by that tag in memory and no other name is
# printed. The pool is off only when the caller sets AZDO_TEST_PROJECT_POOL to empty: that is for an
# organisation that is not the live one.
#
# There is no retry of any kind: a test that fails once is reported as failed.
#
# Result: counted from the top-level `--- PASS|FAIL|SKIP` lines of each batch's log, never from exit codes
# alone. A named test with no result line is MISSING and counts as a failure.
# Exit: 0 all green on a clean committed tree; 1 a FAIL, a MISSING test or an interrupted run;
#       2 bad usage or a missing precondition; 3 green, but the tree is not clean (see ALLOW_DIRTY).
set -euo pipefail
set +o xtrace   # tracing is never on around the credentials file, whatever the caller's SHELLOPTS says
export LC_ALL=C

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ORIG_PWD="$PWD"

# TESTACC_DIR: the directory whose TestAcc functions are run (the script's own unit test points it at a
# tiny fixture tree).
ACC_DIR="${TESTACC_DIR:-$ROOT/azuredevops/internal/acceptancetests}"

# ---- concurrency -------------------------------------------------------------------------------------
# The reference harness ran each batch with -parallel 3 and a 45 m go timeout (50 m hard kill), one batch
# per agent, with about ten agents on one machine: roughly 30 test processes against one organisation.
# That load made the provider miss the 2 s start the test harness gives it ("timeout waiting on reattach
# config"), which is why the reference re-ran such batches once. Here nothing is re-run, so the defaults
# stay far below that load: 3 batches x -parallel 3 = at most 9 tests (each one terraform process plus
# the in-process provider) at once on 12 cores / 16 GB, and the test binary is built once instead of
# being linked by every batch. It is also well below the project pool's default size of 24 leases.
# Wall clock grows as these shrink; raise JOBS only on a machine that has the room.
DEFAULT_JOBS=3
DEFAULT_PARALLEL=3
BATCH_MAX=15                       # most tests in one batch
GO_TIMEOUT="${BATCH_GO_TIMEOUT:-45m}"      # -test.timeout of a batch (the reference value)
KILL_SECS="${BATCH_KILL_SECS:-3000}"       # hard SIGQUIT of a batch (the reference value)
RELEASE_TIMEOUT="30m"

die() { echo "testacc: $*" >&2; exit 2; }

usage() {
  sed -n '2,/^set -euo/p' "${BASH_SOURCE[0]}" | sed '$d' | sed -E 's/^# ?//'
}

# ---- planning (pure: reads the source tree only) ------------------------------------------------------

# "<file>\t<TestName>" for every top-level TestAcc function of the acceptance directory.
list_tests() {
  [ -d "$ACC_DIR" ] || die "acceptance test directory not found: $ACC_DIR"
  { grep -HoE '^func TestAcc[A-Za-z0-9_]*\(' -- "$ACC_DIR"/*_test.go 2>/dev/null || true; } |
    sed -E 's#^.*/([^/:]+):func (TestAcc[A-Za-z0-9_]*)\($#\1\t\2#' | sort -u
}

# Same list narrowed by the RUN regular expression (matched like go test -run: anywhere in the name).
select_tests() {
  if [ -z "${RUN:-}" ]; then cat; return; fi
  RUN_RE="$RUN" awk -F'\t' '$2 ~ ENVIRON["RUN_RE"]' || die "RUN is not a valid regular expression: $RUN"
}

# "<NNN-group[.k]>\t<TestA TestB ...>" per batch, in a fixed order. A test belongs to the group named by
# the first word of its file (resource_agent_pool_test.go and data_agent_queue_test.go -> agent), which
# follows the service the test is about; a group of more than BATCH_MAX tests is split into equal parts.
# With RUN set, everything that matches is one batch and nothing is split.
plan_batches() {
  local max="$BATCH_MAX"
  [ -z "${RUN:-}" ] || max=1000000   # RUN is one batch, however many tests match
  list_tests | select_tests | awk -F'\t' -v single="${RUN:+1}" '
    {
      g = $1; sub(/_test\.go$/, "", g); sub(/^(resource|data|datasource)_/, "", g)
      split(tolower(g), part, "_"); g = part[1]; gsub(/[^a-z0-9]/, "", g); if (g == "") g = "misc"
      if (single != "") g = "run"
      print g "\t" $2
    }' | sort -t$'\t' -k1,1 -k2,2 | awk -F'\t' -v max="$max" '
    function flush(   n, k, base, rem, i, j, size, line) {
      if (cnt == 0) return
      k = int((cnt + max - 1) / max); base = int(cnt / k); rem = cnt % k; j = 0
      for (i = 1; i <= k; i++) {
        size = base + (i <= rem ? 1 : 0); line = ""
        for (n = 1; n <= size; n++) line = line (n > 1 ? " " : "") names[++j]
        printf "%03d-%s%s\t%s\n", ++idx, group, (k > 1 ? "." i : ""), line
      }
      cnt = 0
    }
    { if ($1 != group) { flush(); group = $1 }; names[++cnt] = $2 }
    END { flush() }'
}

print_plan() {
  local plan total batches largest
  plan="$(plan_batches)"
  [ -n "$plan" ] || die "no TestAcc function found${RUN:+ matching RUN=$RUN} in $ACC_DIR"
  printf '%-30s %5s\n' "batch" "tests"
  printf '%s\n' "$plan" | awk -F'\t' '{ n = split($2, t, " "); printf "%-30s %5d\n", $1, n }'
  total="$(printf '%s\n' "$plan" | awk -F'\t' '{ n += split($2, t, " ") } END { print n + 0 }')"
  batches="$(printf '%s\n' "$plan" | wc -l | tr -d ' ')"
  largest="$(printf '%s\n' "$plan" | awk -F'\t' '{ n = split($2, t, " "); if (n > m) m = n } END { print m + 0 }')"
  echo "batches: $batches (largest $largest tests)"
  echo "defaults: JOBS=$DEFAULT_JOBS batches at once, PARALLEL=$DEFAULT_PARALLEL tests per batch"
  echo "total: $total tests"
}

# ---- tally (pure: reads one go test -v log) ----------------------------------------------------------

# tally_log <names-file> <log>: one line per named test, in the order of the names file:
#   PASS|FAIL|MISSING <TAB> name        SKIP <TAB> name <TAB> reason
# then, for the failure hints: POOL <TAB> name (a failed or missing test whose output says the project
# pool could not serve it), HARNESS <TAB> n (n lines "timeout waiting on reattach config"), CAP <TAB> n
# (n lines saying the organisation is at its project limit).
# Only column-0 result lines of top-level tests count; subtests (indented) never do. The reason of a skip
# is the last log line of that test, found under its `=== RUN|NAME|CONT|PAUSE` marker (interleaved
# parallel output is attributed to the nearest marker) or, in the older layout, the log line right after
# its `--- SKIP` line.
tally_log() {
  awk '
    FNR == NR { if ($1 != "") { want[$1] = 1; order[++n] = $1 }; next }
    /^=== (RUN|NAME|CONT|PAUSE)[ \t]+/ {
      name = $0; sub(/^=== (RUN|NAME|CONT|PAUSE)[ \t]+/, "", name); sub(/[\/ \t].*$/, "", name)
      cur = name; pend = ""; next
    }
    /^--- (PASS|FAIL|SKIP): / {
      kind = substr($0, 5, 4); sub(/:.*/, "", kind)
      name = $0; sub(/^--- (PASS|FAIL|SKIP): /, "", name); sub(/[ \t(].*$/, "", name)
      if (name in want) {
        if (st[name] != "FAIL") st[name] = kind
        if (kind == "SKIP") { if (name in last) why[name] = last[name]; else pend = name }
      }
      next
    }
    /^[ \t]+[A-Za-z0-9_.\/-]+\.go:[0-9]+: / {
      msg = $0; sub(/^[ \t]+[A-Za-z0-9_.\/-]+\.go:[0-9]+: /, "", msg)
      if (pend != "" && !(pend in why)) { why[pend] = msg; pend = "" }
      else if (cur != "") last[cur] = msg
    }
    { if (pend != "" && $0 !~ /^[ \t]/) pend = "" }
    /timeout waiting on reattach config/ { harness++ }
    /already has 1000 projects/ { cap++ }
    {
      if (cur != "" && ($0 ~ /project pool: no standing project is free/ || $0 ~ /project pool: every standing project is leased/ || $0 ~ /project pool: no standing project could be used/ ||
          $0 ~ /project pool cannot serve this configuration/ || $0 ~ /project pool: leased project/ || $0 ~ /project pool: no lock/ ||
          $0 ~ /project pool: listing live projects/ || $0 ~ /project pool: waiting for a release/ ||
          $0 ~ /project pool: waiting for the standing-range lock/)) pool[cur] = 1
    }
    END {
      for (i = 1; i <= n; i++) {
        t = order[i]; s = st[t]; if (s == "") s = "MISSING"
        if (s == "SKIP") print "SKIP\t" t "\t" ((t in why) ? why[t] : "(no reason logged)")
        else print s "\t" t
        if ((s == "FAIL" || s == "MISSING") && (t in pool)) print "POOL\t" t
      }
      if (harness > 0) print "HARNESS\t" harness
      if (cap > 0) print "CAP\t" cap
    }' "$1" "$2"
}

# Reads a projects-list JSON on stdin; prints the names that carry the run tag ($1).
tagged_names() {
  { grep -oE '"name": ?"[^"]*"' || true; } | sed -E 's/^"name": ?"(.*)"$/\1/' |
    { grep -E "(^|[^a-z0-9])test-acc-$1-[a-z0-9]{10}($|[^a-z0-9])" || true; }
}

# ---- summary (pure: reads the combined results of all batches) ----------------------------------------

# summarize <results.tsv> <log-dir-for-display>; each line of results.tsv is "<batch>\t<one tally line>".
summarize() {
  awk -F'\t' -v logdir="$2" '
    function batchlog(b) { return logdir "/" b ".log" }
    $2 == "PASS" || $2 == "FAIL" || $2 == "SKIP" || $2 == "MISSING" {
      if (!($1 in seen)) { seen[$1] = 1; border[++nb] = $1 }
      c[$1, $2]++; tot[$2]++
      if ($2 == "FAIL") { fails[++nf] = $3 "\t" $1 }
      if ($2 == "MISSING") { miss[++nm] = $3 "\t" $1 }
      if ($2 == "SKIP") {
        key = $4; if (match(key, /[A-Z][A-Z0-9]+(_[A-Z0-9]+)+/)) key = substr(key, RSTART, RLENGTH)
        skipn[key]++; if (!(key in skipeg)) { skipeg[key] = $4; skipkeys[++ns] = key }
      }
    }
    $2 == "POOL" { pool[$1] = pool[$1] " " $3 }
    $2 == "HARNESS" { harness[$1] = $3 }
    $2 == "CAP" { cap[$1] = $3 }
    END {
      print "batch results"
      printf "  %-30s %6s %6s %6s %6s %8s\n", "batch", "tests", "PASS", "FAIL", "SKIP", "MISSING"
      for (i = 1; i <= nb; i++) {
        b = border[i]; t = c[b, "PASS"] + c[b, "FAIL"] + c[b, "SKIP"] + c[b, "MISSING"]
        printf "  %-30s %6d %6d %6d %6d %8d\n", b, t, c[b, "PASS"], c[b, "FAIL"], c[b, "SKIP"], c[b, "MISSING"]
      }
      all = tot["PASS"] + tot["FAIL"] + tot["SKIP"] + tot["MISSING"]
      printf "  %-30s %6d %6d %6d %6d %8d\n", "TOTAL (" nb " batches)", all, tot["PASS"], tot["FAIL"], tot["SKIP"], tot["MISSING"]
      if (nf > 0) {
        print ""; print "FAILED tests (" nf ") and the log of each:"
        for (i = 1; i <= nf; i++) { split(fails[i], p, "\t"); printf "  FAIL     %-60s %s\n", p[1], batchlog(p[2]) }
      }
      if (nm > 0) {
        print ""; print "MISSING tests (named, but no result line: the batch died or the test is excluded by a build tag) (" nm "):"
        for (i = 1; i <= nm; i++) { split(miss[i], p, "\t"); printf "  MISSING  %-60s %s\n", p[1], batchlog(p[2]) }
      }
      if (ns > 0) {
        for (i = 2; i <= ns; i++) {   # most frequent first, then by name
          k = skipkeys[i]
          for (j = i - 1; j >= 1 && (skipn[skipkeys[j]] < skipn[k] || (skipn[skipkeys[j]] == skipn[k] && skipkeys[j] > k)); j--) skipkeys[j + 1] = skipkeys[j]
          skipkeys[j + 1] = k
        }
        print ""; print "skips by prerequisite:"
        for (i = 1; i <= ns; i++) {
          k = skipkeys[i]; eg = skipeg[k]
          printf "  %5d  %s", skipn[k], k
          if (eg != k) printf "  (e.g. %s)", substr(eg, 1, 100)
          printf "\n"
        }
      }
      for (b in harness) {
        print ""
        print "HARNESS START TIMEOUT in " b " (" harness[b] " time(s)): the provider missed the start window the test harness gives it."
        print "  The machine was overloaded, not the code. Lower JOBS and PARALLEL and run the failed tests again with RUN=; nothing was retried."
      }
      for (b in pool) {
        print ""
        print "PROJECT POOL fixture trouble in " b " for:" pool[b]
        print "  The pool could not serve those tests a project (none free, or a configuration it cannot lease, or its lock or the service was slow): a fixture problem, not the code under test."
        print "  The pool never creates or restores a project: enlarge the standing range (betterado-acc-pool-NN) by hand, or skip the test under the pool."
      }
      for (b in cap) {
        print ""
        print "ORG PROJECT CAP in " b " (" cap[b] " place(s)): the organisation is at its project limit and refused a create. Nothing the pool does creates a project, so a create came from a run with the pool switched off: it must not be pointed at the live organisation."
      }
    }' "$1"
}

# ---- credentials and the live organisation ----------------------------------------------------------

# Sourced in a subshell only. Values are never echoed; tracing and errexit are off while the file is read.
load_env() {
  set +e +u +x
  set -a
  # shellcheck disable=SC1090
  . "$ENV_FILE"
  set +a
}

# Credentials plus the variables this script owns. Always called inside a subshell.
acc_env() {
  load_env
  export TF_ACC=1 AZDO_TEST_RUN_TAG="$TAG"
  # The project pool is on for every run: it leases standing projects by rename, so a run never creates or
  # deletes a project in the live organisation.
  export AZDO_TEST_PROJECT_POOL="${AZDO_TEST_PROJECT_POOL-1}"
  # Tests that need a project of their own skip unless this is set; with the pool they lease one.
  if [ -n "$AZDO_TEST_PROJECT_POOL" ]; then export AZDO_TEST_OWN_PROJECT="${AZDO_TEST_OWN_PROJECT-1}"; fi
}

# acc_exec <command...>: in the test directory, with the environment above, replacing the subshell.
acc_exec() {
  acc_env
  cd "$ACC_DIR"
  exec "$@"
}

# The projects of the organisation as JSON on stdout (a GET; the token goes through curl's config on
# stdin, never on a command line). Callers filter it by the run tag in memory and print only those names.
projects_json() {
  (
    load_env
    : "${AZDO_ORG_SERVICE_URL:?}" "${AZDO_PERSONAL_ACCESS_TOKEN:?}"
    token="${AZDO_PERSONAL_ACCESS_TOKEN//\\/\\\\}"; token="${token//\"/\\\"}"
    url="${AZDO_ORG_SERVICE_URL%/}/_apis/projects?api-version=7.1&\$top=1000"
    printf 'url = "%s"\nuser = ":%s"\n' "$url" "$token" | curl -sS --fail --max-time 90 -K -
  )
}

# ---- running ----------------------------------------------------------------------------------------

INTERRUPTED=0
# shellcheck disable=SC2317  # runs as a trap handler
on_interrupt() {
  INTERRUPTED=1
  local pid
  for pid in $(jobs -rp); do kill -TERM "$pid" 2>/dev/null || true; done
}

# run_batch <name> <tests...>: one go test binary run; writes <name>.log, .names, .rc and .result.
run_batch() {
  local name="$1"; shift
  local log="$LOG_DIR/$name.log" names="$LOG_DIR/$name.names" pattern child rc=0 started=$SECONDS
  printf '%s\n' "$@" >"$names"
  pattern="^($(printf '%s\n' "$@" | paste -sd'|'))\$"
  { echo "# testacc batch $name: tag=$TAG head=$HEAD_SHORT tests=$#"; echo "# -test.run $pattern"; } >"$log"
  ( acc_exec timeout --signal=QUIT "$KILL_SECS" "$BIN" -test.v -test.count=1 -test.parallel "$PARALLEL" \
      -test.timeout "$GO_TIMEOUT" -test.run "$pattern" ) >>"$log" 2>&1 &
  child=$!
  trap 'kill -TERM "$child" 2>/dev/null || true' TERM INT
  wait "$child" || rc=$?
  while kill -0 "$child" 2>/dev/null; do wait "$child" || rc=$?; done
  echo "$rc" >"$LOG_DIR/$name.rc"
  tally_log "$names" "$log" | awk -v b="$name" '{ print b "\t" $0 }' >"$LOG_DIR/$name.result"
  awk -F'\t' -v b="$name" -v rc="$rc" -v secs=$((SECONDS - started)) '
    $2 == "PASS" || $2 == "FAIL" || $2 == "SKIP" || $2 == "MISSING" { c[$2]++ }
    END { printf "done %-28s %3d tests: %d PASS %d FAIL %d SKIP %d MISSING (exit %s, %ds)\n", b, c["PASS"] + c["FAIL"] + c["SKIP"] + c["MISSING"], c["PASS"], c["FAIL"], c["SKIP"], c["MISSING"], rc, secs }' \
    "$LOG_DIR/$name.result"
}

tree_state() { # prints "<short head>\t<dirty path count>"
  local head dirty
  if ! head="$(git -C "$ROOT" rev-parse --short=9 HEAD 2>/dev/null)"; then printf 'unknown\t-1\n'; return; fi
  dirty="$(git -C "$ROOT" status --porcelain -- . ':!acc-logs' 2>/dev/null | wc -l | tr -d ' ')"
  printf '%s\t%s\n' "$head" "$dirty"
}

describe_tree() { # <head> <dirty>
  if [ "$2" = "-1" ]; then echo "$1 (not a git checkout: cannot say whether the tree is clean)"
  elif [ "$2" = "0" ]; then echo "$1 (clean)"
  else echo "$1 (DIRTY: $2 uncommitted paths)"; fi
}

main_run() {
  local plan nbatches ntests state dirty name tests batch_names=() batch_tests=()
  local failed missing exit_code=0

  command -v go >/dev/null 2>&1 || die "go is not on PATH"
  command -v timeout >/dev/null 2>&1 || die "timeout (coreutils) is not on PATH"
  command -v curl >/dev/null 2>&1 || die "curl is not on PATH"

  ENV_FILE="${ACC_ENV_FILE:-$ROOT/secrets.env}"
  case "$ENV_FILE" in /*) ;; *) ENV_FILE="$ORIG_PWD/$ENV_FILE" ;; esac
  if [ ! -f "$ENV_FILE" ]; then
    die "credentials file not found: $ENV_FILE
  Nothing was run. Create it (KEY=value lines with at least AZDO_ORG_SERVICE_URL and AZDO_PERSONAL_ACCESS_TOKEN)
  or point ACC_ENV_FILE at an existing one."
  fi
  # Prove the file loads, and that the two credentials are in it (or in the environment), without echoing anything.
  local missing_vars
  if ! missing_vars="$( ( load_env; for v in AZDO_ORG_SERVICE_URL AZDO_PERSONAL_ACCESS_TOKEN; do [ -n "${!v:-}" ] || echo "$v"; done ) 2>/dev/null )"; then
    die "credentials file could not be sourced (check its syntax): $ENV_FILE"
  fi
  [ -z "$missing_vars" ] || die "credentials file lacks: $(echo "$missing_vars" | paste -sd' ') ($ENV_FILE). Nothing was run."

  plan="$(plan_batches)"
  [ -n "$plan" ] || die "no TestAcc function found${RUN:+ matching RUN=$RUN} in $ACC_DIR"
  while IFS=$'\t' read -r name tests; do batch_names+=("$name"); batch_tests+=("$tests"); done <<<"$plan"
  nbatches="${#batch_names[@]}"
  ntests="$(printf '%s\n' "$plan" | awk -F'\t' '{ n += split($2, t, " ") } END { print n + 0 }')"

  state="$(tree_state)"; HEAD_SHORT="${state%%$'\t'*}"; dirty="${state##*$'\t'}"
  LOG_DIR="$ROOT/acc-logs/$TAG"
  [ ! -e "$LOG_DIR" ] || die "$LOG_DIR already exists: use another TAG, or remove it yourself"
  mkdir -p "$LOG_DIR"
  BIN="$LOG_DIR/acceptancetests.test"

  echo "testacc: tag $TAG, head $(describe_tree "$HEAD_SHORT" "$dirty")"
  if [ "$dirty" != "0" ] && [ "${ALLOW_DIRTY:-}" != "1" ]; then
    echo "testacc: WARNING the tree is not clean: this run cannot be evidence for the commit and will exit non-zero (ALLOW_DIRTY=1 accepts it)"
  fi
  echo "testacc: $ntests tests in $nbatches batches, $JOBS batches at once x -parallel $PARALLEL; logs in acc-logs/$TAG/"

  echo "testacc: building the test binary once"
  if ! ( cd "$ACC_DIR" && go test -c -tags all -o "$BIN" . ) >"$LOG_DIR/build.log" 2>&1; then
    sed 's/^/  /' "$LOG_DIR/build.log" | head -40 >&2
    die "the acceptance tests do not build (log: acc-logs/$TAG/build.log). Nothing was run."
  fi

  trap on_interrupt INT TERM
  local i
  for i in "${!batch_names[@]}"; do
    while [ "$INTERRUPTED" -eq 0 ] && [ "$(jobs -rp | wc -l | tr -d ' ')" -ge "$JOBS" ]; do wait -n || true; done
    [ "$INTERRUPTED" -eq 0 ] || break
    # shellcheck disable=SC2086  # the tests are plain identifiers, split on purpose
    run_batch "${batch_names[$i]}" ${batch_tests[$i]} &
  done
  while [ -n "$(jobs -rp)" ]; do wait -n || true; done
  trap - INT TERM

  # Return the projects leased under this tag to the standing pool (a rename; nothing is deleted).
  if ( acc_env; [ -n "${AZDO_TEST_PROJECT_POOL:-}" ] ) 2>/dev/null; then
    echo "testacc: returning the pool projects leased under tag $TAG"
    ( acc_exec env AZDO_TEST_PROJECT_POOL_RELEASE_TAG="$TAG" "$BIN" -test.v -test.count=1 -test.timeout "$RELEASE_TIMEOUT" \
        -test.run '^TestAccProjectPoolRelease$' ) >"$LOG_DIR/pool-release.log" 2>&1 || true
    grep -E 'released [0-9]+ project|^--- (PASS|FAIL|SKIP)' "$LOG_DIR/pool-release.log" | cut -c1-200 || true
    echo "  log: acc-logs/$TAG/pool-release.log"
  fi
  rm -f "$BIN"

  local left="" listed=1
  if left="$(projects_json 2>/dev/null | tagged_names "$TAG")"; then :; else listed=0; fi
  if [ "$listed" -eq 0 ]; then
    echo "testacc: WARNING could not list the organisation's projects to look for leftovers"
  elif [ -n "$left" ]; then
    echo "testacc: LEFTOVER projects still carrying tag $TAG ($(echo "$left" | grep -c .)), not returned and not deleted:"
    echo "$left" | head -30 | sed 's/^/  /'
  else
    echo "testacc: leftover projects for tag $TAG: 0"
  fi

  local results="$LOG_DIR/results.tsv"
  cat "$LOG_DIR"/*.result >"$results" 2>/dev/null || : >"$results"
  # A batch that was never started (interrupted run) leaves its named tests without any result.
  for i in "${!batch_names[@]}"; do
    [ -f "$LOG_DIR/${batch_names[$i]}.result" ] || {
      for name in ${batch_tests[$i]}; do printf '%s\tMISSING\t%s\n' "${batch_names[$i]}" "$name" >>"$results"; done
    }
  done
  echo
  summarize "$results" "acc-logs/$TAG"
  # Batches whose binary exited non-zero without any failed or missing test: say so, the verdict stays with the lines.
  for name in "${batch_names[@]}"; do
    if [ -f "$LOG_DIR/$name.rc" ] && [ "$(cat "$LOG_DIR/$name.rc")" != "0" ] &&
       ! awk -F'\t' '$2 == "FAIL" || $2 == "MISSING" { f = 1 } END { exit !f }' "$LOG_DIR/$name.result"; then
      echo "note: $name exited $(cat "$LOG_DIR/$name.rc") with every test reported (see acc-logs/$TAG/$name.log)"
    fi
  done

  failed="$(awk -F'\t' '$2 == "FAIL" { n++ } END { print n + 0 }' "$results")"
  missing="$(awk -F'\t' '$2 == "MISSING" { n++ } END { print n + 0 }' "$results")"
  state="$(tree_state)"; local head_after="${state%%$'\t'*}" dirty_after="${state##*$'\t'}"
  echo
  echo "head: $(describe_tree "$HEAD_SHORT" "$dirty")"
  if [ "$head_after" != "$HEAD_SHORT" ] || { [ "$dirty_after" != "0" ] && [ "$dirty" = "0" ]; }; then
    echo "head after the run: $(describe_tree "$head_after" "$dirty_after") (the tree changed while the suite ran)"
    dirty=-2
  fi
  if [ "$INTERRUPTED" -eq 1 ]; then echo "testacc: INTERRUPTED"; exit_code=1; fi
  if [ "$failed" -gt 0 ] || [ "$missing" -gt 0 ]; then
    echo "testacc: FAIL ($failed failed, $missing missing, of $ntests)"; exit_code=1
  elif [ "$exit_code" -eq 0 ] && [ "$dirty" != "0" ] && [ "${ALLOW_DIRTY:-}" != "1" ]; then
    echo "testacc: all $ntests tests reported without a failure, but the tree is not clean: exit 3"; exit_code=3
  elif [ "$exit_code" -eq 0 ]; then
    echo "testacc: OK ($ntests tests, 0 failed, 0 missing)"
  fi
  exit "$exit_code"
}

# ---- entry point ------------------------------------------------------------------------------------

main() {
  local arg mode=run
  TAG="${TAG:-}"; RUN="${RUN:-}"; JOBS="${JOBS:-}"; PARALLEL="${PARALLEL:-}"
  for arg in "$@"; do
    case "$arg" in
      --plan) mode=plan ;;
      -h|--help) usage; exit 0 ;;
      TAG=*) TAG="${arg#TAG=}" ;;
      RUN=*) RUN="${arg#RUN=}" ;;
      JOBS=*) JOBS="${arg#JOBS=}" ;;
      PARALLEL=*) PARALLEL="${arg#PARALLEL=}" ;;
      "") ;;
      *) die "unknown argument '$arg' (try --help)" ;;
    esac
  done
  JOBS="${JOBS:-$DEFAULT_JOBS}"; PARALLEL="${PARALLEL:-$DEFAULT_PARALLEL}"
  [[ "$JOBS" =~ ^[1-9][0-9]*$ ]] || die "JOBS must be a positive integer, got '$JOBS'"
  [[ "$PARALLEL" =~ ^[1-9][0-9]*$ ]] || die "PARALLEL must be a positive integer, got '$PARALLEL'"
  if [ -z "$TAG" ]; then TAG="$(printf '%06x' $(((RANDOM << 15 | RANDOM) & 0xffffff)))"; fi
  [[ "$TAG" =~ ^[a-z0-9]{1,8}$ ]] || die "TAG must be 1-8 lowercase letters or digits, got '$TAG'"
  export TAG RUN JOBS PARALLEL
  if [ "$mode" = plan ]; then print_plan; exit 0; fi
  main_run
}

# Internal entry points for the unit test (scripts/testacc_test.go): pure parts only.
case "${1:-}" in
  --tally) shift; tally_log "$1" "$2"; exit 0 ;;                       # <names-file> <log>
  --summary) shift; summarize "$1" "${2:-acc-logs/tag}"; exit 0 ;;     # <results.tsv> [dir]
  --tagged-names) shift; tagged_names "$1"; exit 0 ;;                  # <tag>, JSON on stdin
esac

main "$@"
