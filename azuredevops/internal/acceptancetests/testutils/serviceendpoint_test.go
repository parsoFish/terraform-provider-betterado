package testutils

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
)

func TestServiceEndpointStillExists(t *testing.T) {
	id := uuid.New()
	withID := func() (*serviceendpoint.ServiceEndpoint, error) {
		return &serviceendpoint.ServiceEndpoint{Id: &id}, nil
	}
	empty := func() (*serviceendpoint.ServiceEndpoint, error) { return &serviceendpoint.ServiceEndpoint{}, nil }
	nilEndpoint := func() (*serviceendpoint.ServiceEndpoint, error) { return nil, nil }
	failing := func() (*serviceendpoint.ServiceEndpoint, error) { return nil, errors.New("404") }

	cases := []struct {
		label      string
		poolOn     bool
		lookup     func() (*serviceendpoint.ServiceEndpoint, error)
		wantExists bool
	}{
		// the pool off is as strict as the base: any lookup that succeeds fails the check
		{"pool off, endpoint with an Id", false, withID, true},
		{"pool off, empty endpoint", false, empty, true},
		{"pool off, nil endpoint", false, nilEndpoint, true},
		{"pool off, lookup error", false, failing, false},
		// the pool on tolerates what a live project answers for a deleted endpoint
		{"pool on, endpoint with an Id", true, withID, true},
		{"pool on, empty endpoint", true, empty, false},
		{"pool on, nil endpoint", true, nilEndpoint, false},
		{"pool on, lookup error", true, failing, false},
	}
	for _, c := range cases {
		if err := serviceEndpointStillExists(c.poolOn, c.lookup); (err != nil) != c.wantExists {
			t.Errorf("%s: error = %v, want exists = %v", c.label, err, c.wantExists)
		}
	}
}
