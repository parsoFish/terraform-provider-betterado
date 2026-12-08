package serviceendpoint

import (
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// The ways a typed endpoint reports an identifier that is not a UUID. A kind
// picks the one it has always used (endpointStyle.ParseProject and ParseID).

// parseAsAttribute reports the value as an invalid UUID of the named attribute.
func parseAsAttribute(name string) func(d *diag.Diagnostics, v string) (uuid.UUID, bool) {
	return func(d *diag.Diagnostics, v string) (uuid.UUID, bool) {
		return validate.ParseUUIDAttribute(d, path.Root(name), v)
	}
}

// parseWithError reports the value under the given summary, with the parser's own message.
func parseWithError(summary string) func(d *diag.Diagnostics, v string) (uuid.UUID, bool) {
	return func(d *diag.Diagnostics, v string) (uuid.UUID, bool) {
		parsed, err := uuid.Parse(v)
		if err != nil {
			d.AddError(summary, err.Error())
			return uuid.Nil, false
		}
		return parsed, true
	}
}

// parseWithQuotedError is parseWithError with the offending value in the detail.
func parseWithQuotedError(summary string) func(d *diag.Diagnostics, v string) (uuid.UUID, bool) {
	return func(d *diag.Diagnostics, v string) (uuid.UUID, bool) {
		parsed, err := uuid.Parse(v)
		if err != nil {
			d.AddError(summary, fmt.Sprintf("%q is not a UUID: %s", v, err))
			return uuid.Nil, false
		}
		return parsed, true
	}
}

// parseProjectAsAttributeError reports a project id that is not a UUID against project_id.
func parseProjectAsAttributeError(d *diag.Diagnostics, v string) (uuid.UUID, bool) {
	parsed, err := uuid.Parse(v)
	if err != nil {
		d.AddAttributeError(path.Root(attrEndpointProj), "Invalid project ID", err.Error())
		return uuid.Nil, false
	}
	return parsed, true
}

// parseProjectAsProjectID is parseProjectInBuild for the kinds that call the value "a project ID (a UUID)".
func parseProjectAsProjectID(summary string) func(d *diag.Diagnostics, v string) (uuid.UUID, bool) {
	return func(d *diag.Diagnostics, v string) (uuid.UUID, bool) {
		parsed, err := uuid.Parse(v)
		if err != nil {
			d.AddError(summary, fmt.Sprintf("project_id %q is not a project ID (a UUID): %s", v, err))
			return uuid.Nil, false
		}
		return parsed, true
	}
}

// parseIDWithOperation reports an identifier that is not a UUID of a read or a delete under that operation's
// summary, and of an update as an invalid ID.
func parseIDWithOperation(d *diag.Diagnostics, op idOp, v string) (uuid.UUID, bool) {
	parsed, err := uuid.Parse(v)
	if err == nil {
		return parsed, true
	}
	if op == opUpdate {
		d.AddError("Invalid service endpoint ID", err.Error())
		return uuid.Nil, false
	}
	d.AddError("Error "+string(op)+" service endpoint", fmt.Sprintf("invalid service endpoint ID %q: %s", v, err))
	return uuid.Nil, false
}

// parseProjectInBuild reports a project id that is not a UUID the way a failure to build the request is
// reported, under the given summary.
func parseProjectInBuild(summary string) func(d *diag.Diagnostics, v string) (uuid.UUID, bool) {
	return func(d *diag.Diagnostics, v string) (uuid.UUID, bool) {
		parsed, err := uuid.Parse(v)
		if err != nil {
			d.AddError(summary, fmt.Sprintf("project_id %q is not a UUID: %s", v, err))
			return uuid.Nil, false
		}
		return parsed, true
	}
}

func (s endpointSpec) parseProject(d *diag.Diagnostics, op idOp, v string) (uuid.UUID, bool) {
	if s.Style.ParseProject != nil {
		return s.Style.ParseProject(d, op, v)
	}
	return parseAsAttribute(attrEndpointProj)(d, v)
}

// isGone says whether an error from the service means the endpoint is gone.
func (s endpointSpec) isGone(err error) bool {
	if s.Style.IsGone != nil {
		return s.Style.IsGone(err)
	}
	return utils.ResponseWasNotFound(err)
}

// idOp is the operation an identifier is parsed for.
type idOp string

const (
	opCreate idOp = "creating"
	opRead   idOp = "reading"
	opUpdate idOp = "updating"
	opDelete idOp = "deleting"
)

// sameForEveryOp reports an identifier that is not a UUID the same way whichever operation parses it.
func sameForEveryOp(parse func(d *diag.Diagnostics, v string) (uuid.UUID, bool)) func(d *diag.Diagnostics, op idOp, v string) (uuid.UUID, bool) {
	return func(d *diag.Diagnostics, _ idOp, v string) (uuid.UUID, bool) { return parse(d, v) }
}

func (s endpointSpec) parseID(d *diag.Diagnostics, op idOp, v string) (uuid.UUID, bool) {
	if s.Style.ParseID != nil {
		return s.Style.ParseID(d, op, v)
	}
	return parseAsAttribute(attrEndpointID)(d, v)
}

// apiDetail is the detail of a diagnostic about an error the service answered with: the error itself, or, for
// the kinds that name the operation in it, "<operation> service endpoint <id>: <error>".
func (s endpointSpec) apiDetail(op idOp, id *uuid.UUID, err error) string {
	if !s.Style.WrapAPIErrors {
		return err.Error()
	}
	if id == nil {
		return fmt.Sprintf("%s service endpoint: %s", op, err)
	}
	return fmt.Sprintf("%s service endpoint %s: %s", op, id, err)
}

// projectForEveryOp reports a project id that is not a UUID the same way whichever operation parses it.
func projectForEveryOp(parse func(d *diag.Diagnostics, v string) (uuid.UUID, bool)) func(d *diag.Diagnostics, op idOp, v string) (uuid.UUID, bool) {
	return func(d *diag.Diagnostics, _ idOp, v string) (uuid.UUID, bool) { return parse(d, v) }
}

// parseFeedRepoProject reports a project id that is not a UUID under the operation's own summary.
func parseFeedRepoProject(d *diag.Diagnostics, op idOp, v string) (uuid.UUID, bool) {
	parsed, err := uuid.Parse(v)
	if err != nil {
		d.AddError("Error "+string(op)+" service endpoint", fmt.Sprintf("project_id %q is not a UUID: %s", v, err))
		return uuid.Nil, false
	}
	return parsed, true
}

// parseFeedRepoID reports an endpoint id that is not a UUID under the operation's own summary.
func parseFeedRepoID(d *diag.Diagnostics, op idOp, v string) (uuid.UUID, bool) {
	parsed, err := uuid.Parse(v)
	if err != nil {
		d.AddError("Error "+string(op)+" service endpoint", fmt.Sprintf("service endpoint id %q is not a UUID: %s", v, err))
		return uuid.Nil, false
	}
	return parsed, true
}
