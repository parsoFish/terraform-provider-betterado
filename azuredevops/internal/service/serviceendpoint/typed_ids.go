package serviceendpoint

import (
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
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

func (s endpointSpec) parseProject(d *diag.Diagnostics, v string) (uuid.UUID, bool) {
	if s.Style.ParseProject != nil {
		return s.Style.ParseProject(d, v)
	}
	return parseAsAttribute(attrEndpointProj)(d, v)
}

func (s endpointSpec) parseID(d *diag.Diagnostics, v string) (uuid.UUID, bool) {
	if s.Style.ParseID != nil {
		return s.Style.ParseID(d, v)
	}
	return parseAsAttribute(attrEndpointID)(d, v)
}
