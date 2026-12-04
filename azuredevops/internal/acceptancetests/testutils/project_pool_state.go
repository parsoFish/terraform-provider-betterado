package testutils

// The project pool's memory across test processes (see the top of project_pool.go).
//
// With AZDO_TEST_PROJECT_POOL_STATE set to a directory, the pool keeps two
// append-only text files in it, one project id per line: "rejected" (restored
// fixtures that turned out unusable) and "served" (fixtures a plan was served from).
// Concurrent test processes share them: every line is one short O_APPEND write.
// The files can only narrow or order the candidates; what may be restored is still
// decided by poolFixtureNameRE alone.

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// ProjectPoolStateEnvVar names the directory of the pool's state files. Unset or
// empty: the pool reads and writes no file.
const ProjectPoolStateEnvVar = "AZDO_TEST_PROJECT_POOL_STATE"

const (
	poolStateRejectedFile = "rejected"
	poolStateServedFile   = "served"
	poolStateDirMode      = 0o700
	poolStateFileMode     = 0o600
	// poolStateIDLength is the length of a canonical UUID: only those lines count.
	poolStateIDLength = 36
	// poolStateRejectedTTL is how long a rejected line keeps its id out of the picks:
	// a failed restore looks like a lag in the service, not a property of the fixture,
	// so the entry only keeps a just-failed project out of the next few picks.
	poolStateRejectedTTL = 30 * time.Minute
	// poolStateClockSkew is how far ahead of this machine's clock a line's time may be.
	poolStateClockSkew = 5 * time.Minute
)

// poolState reads and appends the state files of one directory. A nil *poolState is
// the pool without persistence: every method is then a no-op. A line of the rejected
// file is "<uuid> <unix seconds>"; one of the served file is the bare "<uuid>".
type poolState struct {
	dir string
	now func() time.Time // the clock; tests replace it

	mu      sync.Mutex
	failure error               // the first I/O error; persistence stops after it
	written map[string]struct{} // "file/id" lines this process appended already
}

// poolStates holds one poolState per directory for the process, so "once per id" and
// "log once" hold across the parallel tests of a process.
var poolStates = struct {
	sync.Mutex
	byDir map[string]*poolState
}{byDir: map[string]*poolState{}}

// newPoolState returns the state over dir; an empty dir gives none.
func newPoolState(dir string) *poolState {
	if dir == "" {
		return nil
	}
	return &poolState{dir: dir, now: time.Now, written: map[string]struct{}{}}
}

// poolStateFromEnv returns the process's state for AZDO_TEST_PROJECT_POOL_STATE, or
// nil when it is unset or empty.
func poolStateFromEnv() *poolState {
	dir := os.Getenv(ProjectPoolStateEnvVar)
	if dir == "" {
		return nil
	}
	poolStates.Lock()
	defer poolStates.Unlock()
	if state, ok := poolStates.byDir[dir]; ok {
		return state
	}
	state := newPoolState(dir)
	poolStates.byDir[dir] = state
	return state
}

// rejectedIDs returns the ids of the rejected lines that are not older than
// poolStateRejectedTTL (a new map). A line without a time is ignored.
func (s *poolState) rejectedIDs() map[uuid.UUID]struct{} {
	return s.read(poolStateRejectedFile, func(line string) (uuid.UUID, bool) {
		return poolStateParseRejected(line, s.now())
	})
}

// servedIDs returns the ids in the served file (a new map).
func (s *poolState) servedIDs() map[uuid.UUID]struct{} {
	return s.read(poolStateServedFile, poolStateParseID)
}

// recordRejected appends id to the rejected file.
func (s *poolState) recordRejected(id uuid.UUID) {
	if s == nil {
		return
	}
	s.append(poolStateRejectedFile, id, fmt.Sprintf("%s %d\n", id, s.now().Unix()))
}

// recordServed appends id to the served file, once per id per process.
func (s *poolState) recordServed(id uuid.UUID) { s.append(poolStateServedFile, id, id.String()+"\n") }

// failedOnce reports whether persistence was given up after an I/O error.
func (s *poolState) failedOnce() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.failure != nil
}

func (s *poolState) read(file string, parse func(string) (uuid.UUID, bool)) map[uuid.UUID]struct{} {
	out := map[uuid.UUID]struct{}{}
	if s == nil || s.failedOnce() {
		return out
	}
	data, err := os.ReadFile(filepath.Join(s.dir, file))
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			s.fail(fmt.Errorf("reading %s: %w", file, err))
		}
		return out
	}
	for _, line := range strings.Split(string(data), "\n") {
		if id, ok := parse(line); ok {
			out[id] = struct{}{}
		}
	}
	return out
}

func (s *poolState) append(file string, id uuid.UUID, line string) {
	if s == nil || s.failedOnce() {
		return
	}
	key := file + "/" + id.String()
	s.mu.Lock()
	_, done := s.written[key]
	s.mu.Unlock()
	if done {
		return
	}
	if err := os.MkdirAll(s.dir, poolStateDirMode); err != nil {
		s.fail(fmt.Errorf("creating the state directory: %w", err))
		return
	}
	f, err := os.OpenFile(filepath.Join(s.dir, file), os.O_APPEND|os.O_CREATE|os.O_WRONLY, poolStateFileMode)
	if err != nil {
		s.fail(fmt.Errorf("opening %s: %w", file, err))
		return
	}
	// One short write per line: O_APPEND keeps concurrent processes' lines whole.
	_, writeErr := f.WriteString(line)
	if closeErr := f.Close(); writeErr == nil {
		writeErr = closeErr
	}
	if writeErr != nil {
		s.fail(fmt.Errorf("appending to %s: %w", file, writeErr))
		return
	}
	s.mu.Lock()
	s.written[key] = struct{}{}
	s.mu.Unlock()
}

// fail records the first I/O error and logs it once: the pool carries on without
// persistence, which only costs the saving the files give.
func (s *poolState) fail(err error) {
	s.mu.Lock()
	first := s.failure == nil
	if first {
		s.failure = err
	}
	s.mu.Unlock()
	if first {
		log.Printf("[pool] state directory %q is not usable, continuing without persistence: %v", s.dir, err)
	}
}

// poolStateParseID reads one line of a state file: a canonical UUID, or nothing.
func poolStateParseID(line string) (uuid.UUID, bool) {
	line = strings.TrimSpace(line)
	if len(line) != poolStateIDLength {
		return uuid.Nil, false
	}
	id, err := uuid.Parse(line)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, false
	}
	return id, true
}

// poolStateParseRejected reads one line of the rejected file, "<uuid> <unix seconds>",
// and returns the id when the line is not older than the ttl at now.
func poolStateParseRejected(line string, now time.Time) (uuid.UUID, bool) {
	fields := strings.Fields(line)
	if len(fields) != 2 {
		return uuid.Nil, false
	}
	id, ok := poolStateParseID(fields[0])
	if !ok {
		return uuid.Nil, false
	}
	seconds, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil {
		return uuid.Nil, false
	}
	age := now.Sub(time.Unix(seconds, 0))
	if age > poolStateRejectedTTL || age < -poolStateClockSkew {
		return uuid.Nil, false
	}
	return id, true
}

// poolMergeIDs returns a new set holding every id of the given sets.
func poolMergeIDs(sets ...map[uuid.UUID]struct{}) map[uuid.UUID]struct{} {
	out := map[uuid.UUID]struct{}{}
	for _, set := range sets {
		for id := range set {
			out[id] = struct{}{}
		}
	}
	return out
}
