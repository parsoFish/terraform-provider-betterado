package work

import "sync"

// teamIterationTeamLocks holds one mutex per team. The service applies a write to the
// iteration list of a team as a read-modify-write: two writes in flight for one team
// lose one of the iterations or fail with VS1530019 for an iteration that is there.
// Terraform creates the team iterations of one configuration side by side in the one
// provider process, so the writes for a team are made one at a time here.
var teamIterationTeamLocks sync.Map

// teamIterationLockTeam takes the write lock of a team and returns what releases it.
func teamIterationLockTeam(projectID, teamID string) func() {
	actual, _ := teamIterationTeamLocks.LoadOrStore(projectID+"/"+teamID, &sync.Mutex{})
	mu, ok := actual.(*sync.Mutex)
	if !ok {
		// Only this function stores into the map, and it stores a *sync.Mutex.
		panic("work: team iteration lock map holds a value that is not a mutex")
	}
	mu.Lock()
	return mu.Unlock
}
