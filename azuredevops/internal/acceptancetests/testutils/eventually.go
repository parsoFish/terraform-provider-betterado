package testutils

import "time"

// goneTimeout and goneInterval bound how long a destroy check waits for the service
// to stop serving an object it has already deleted.
const (
	goneTimeout  = 45 * time.Second
	goneInterval = 3 * time.Second
)

// EventuallyGone runs a destroy check until it returns nil or the timeout passes,
// and returns the check's last error. Azure DevOps is eventually consistent after a
// delete: a GET issued straight after a successful DELETE can still return the
// object for a few seconds, so a CheckDestroy that looks once fails at random.
// The check returns nil when the object is gone and an error while it still exists.
func EventuallyGone(check func() error) error {
	return eventuallyGone(goneTimeout, goneInterval, check)
}

func eventuallyGone(timeout, interval time.Duration, check func() error) error {
	deadline := time.Now().Add(timeout)
	for {
		err := check()
		if err == nil || !time.Now().Before(deadline) {
			return err
		}
		time.Sleep(interval)
	}
}

// Eventually runs a check until it returns nil or the timeout passes, and returns the check's last error.
// Azure DevOps is eventually consistent after a write too: a GET issued straight after a successful write
// can still return the state before it, so a test that sets something outside Terraform and then needs
// the service to report it waits with this. The check returns nil once the service reports the write and
// an error while it does not.
func Eventually(check func() error) error {
	return eventuallyGone(goneTimeout, goneInterval, check)
}
