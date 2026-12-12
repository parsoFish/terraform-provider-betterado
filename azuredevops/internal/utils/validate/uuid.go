package validate

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// projectIDAttribute is the name of the attribute that holds a project's ID.
const projectIDAttribute = "project_id"

// projectIDHint is appended to the message about a project_id that is not a
// UUID: a person who writes a project name here needs to know where the ID is.
const projectIDHint = "project_id takes the project's ID (a UUID), not its name; read it from the " +
	"project with data.betterado_project (data \"betterado_project\" \"p\" { name = \"<project name>\" } " +
	"and use data.betterado_project.p.id)"

// uuidProblem words why value, configured for the attribute at attr, is not
// usable. It names the attribute and says what is expected.
func uuidProblem(attr path.Path, value string, err error) string {
	msg := fmt.Sprintf("%q given for %q is not a UUID (expected a value like 6c1f1c3e-6b2a-4a43-9f0e-2f5d3f8f2d11): %s",
		value, attributeLabel(attr), err)
	if isProjectIDPath(attr) {
		msg += ". " + projectIDHint
	}
	return msg
}

// attributeLabel renders attr the way a person reads the attribute: names joined by dots, list indexes and map
// keys kept, and the element step of a set left out (a set element has no index; the message quotes the value).
func attributeLabel(attr path.Path) string {
	var b strings.Builder
	for _, step := range attr.Steps() {
		switch s := step.(type) {
		case path.PathStepAttributeName:
			if b.Len() > 0 {
				b.WriteString(".")
			}
			b.WriteString(string(s))
		case path.PathStepElementKeyInt:
			fmt.Fprintf(&b, "[%d]", int64(s))
		case path.PathStepElementKeyString:
			fmt.Fprintf(&b, "[%q]", string(s))
		}
	}
	return b.String()
}

// isProjectIDPath reports whether the last step of attr is project_id.
func isProjectIDPath(attr path.Path) bool {
	steps := attr.Steps()
	if len(steps) == 0 {
		return false
	}
	last, ok := steps[len(steps)-1].(path.PathStepAttributeName)
	return ok && string(last) == projectIDAttribute
}

// uuidStringValidator rejects a configured string that is not a UUID.
type uuidStringValidator struct {
	// emptyOK lets "" through, for an optional attribute the resource treats as unset when it is empty.
	emptyOK bool
	// canonical limits the accepted forms to xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx (either case), for a value that
	// is sent to the service as typed; uuid.Parse alone also takes braces, a urn: prefix and 32 digits.
	canonical bool
}

// canonicalUUID is the 8-4-4-4-12 form, in either case.
var canonicalUUID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// UUIDString returns a validator.String that rejects, at plan time, a value
// that is not a UUID. A null or unknown value is left to a later phase. The
// message carries the project_id hint when the attribute is named project_id.
func UUIDString() validator.String { return uuidStringValidator{} }

// UUIDStringCanonical is UUIDString for a value the provider sends to the service as typed (a path segment or a
// query value) rather than parsing: only xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx is accepted, in either case.
func UUIDStringCanonical() validator.String { return uuidStringValidator{canonical: true} }

// UUIDStringCanonicalOrEmpty is UUIDStringCanonical for an optional attribute that is "" when it is unset.
func UUIDStringCanonicalOrEmpty() validator.String {
	return uuidStringValidator{canonical: true, emptyOK: true}
}

// UUIDStringOrEmpty is UUIDString for an optional lookup attribute that the data source or resource treats as
// unset when it is "" (a service_endpoint_id given alongside a name, say), so an existing configuration
// that sets it to "" keeps working.
func UUIDStringOrEmpty() validator.String { return uuidStringValidator{emptyOK: true} }

func (v uuidStringValidator) Description(_ context.Context) string {
	if v.emptyOK {
		return "value must be a UUID (or empty)"
	}
	return "value must be a UUID"
}

func (v uuidStringValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v uuidStringValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	value := req.ConfigValue.ValueString()
	if v.emptyOK && value == "" {
		return
	}
	if v.canonical && !canonicalUUID.MatchString(value) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid UUID",
			uuidProblem(req.Path, value, fmt.Errorf("expected the form xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx")))
		return
	}
	if _, err := uuid.Parse(value); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid UUID", uuidProblem(req.Path, value, err))
	}
}

// ParseUUIDAttribute parses an ID read from the plan, the state or an import
// ID. When value is not a UUID it adds an error attached to attr to diags and
// returns false; the caller returns. It replaces uuid.MustParse, which panics
// the provider process on a value a person typed.
func ParseUUIDAttribute(diags *diag.Diagnostics, attr path.Path, value string) (uuid.UUID, bool) {
	parsed, err := uuid.Parse(value)
	if err != nil {
		diags.AddAttributeError(attr, "Invalid UUID", uuidProblem(attr, value, err))
		return uuid.Nil, false
	}
	return parsed, true
}

// ParseUUIDAttributePtr is ParseUUIDAttribute for the SDK argument structs, which take a *uuid.UUID. It
// returns nil when it has added the error.
func ParseUUIDAttributePtr(diags *diag.Diagnostics, attr path.Path, value string) (*uuid.UUID, bool) {
	parsed, ok := ParseUUIDAttribute(diags, attr, value)
	if !ok {
		return nil, false
	}
	return &parsed, true
}

// ParseUUIDPtr parses an id that a helper without a diagnostics value received as a string, and returns an
// error naming the attribute (name) when it is not a UUID.
func ParseUUIDPtr(name, value string) (*uuid.UUID, error) {
	parsed, err := uuid.Parse(value)
	if err != nil {
		return nil, fmt.Errorf("%s", uuidProblem(path.Root(name), value, err))
	}
	return &parsed, nil
}
