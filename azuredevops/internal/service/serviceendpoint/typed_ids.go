package serviceendpoint

import (
	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// idOp is the operation a write hook runs for.
type idOp string

const (
	opCreate idOp = "creating"
	opUpdate idOp = "updating"
)

// parseAsAttribute reports a value that is not a UUID as an invalid UUID of the named attribute: the one way
// every kind reports an id or a project id the plan validator did not catch.
func parseAsAttribute(name string, d *diag.Diagnostics, v string) (uuid.UUID, bool) {
	return validate.ParseUUIDAttribute(d, path.Root(name), v)
}
