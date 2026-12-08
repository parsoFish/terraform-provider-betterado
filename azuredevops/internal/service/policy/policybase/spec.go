// Package policybase is the one implementation behind every branch policy and
// repository policy resource and data source.
//
// A policy type is a Spec: its type name, policy type id, the settings
// attributes ([]Field) and where its scope lives (a Layout). The base owns the
// common attributes, Create/Read/Update/Delete, import, building state from the
// write's own response, and the data source read. The service hook resources
// (package servicehook, consumerActionSpec) work the same way.
package policybase

import (
	"context"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
)

// Spec describes one policy type. The zero value of every optional field is
// the behaviour most of the types share; a field set on a Spec records a
// place where one type deliberately differs from the others.
type Spec struct {
	// TypeSuffix follows the provider type name, for example
	// "_branch_policy_min_reviewers". The resource and its data source share it.
	TypeSuffix string
	// TypeID is the policy type id the service knows the type by.
	TypeID uuid.UUID
	// Subject names the policy in diagnostics: "Error creating <Subject>".
	Subject string

	// Description and MarkdownDescription describe the resource schema.
	Description         string
	MarkdownDescription string

	// Layout says where the scope and the settings live in the schema.
	Layout Layout
	// Fields are the type's settings attributes, in the order they are shown.
	Fields []Field

	// CommonOverrides replaces common resource attributes (id, project_id,
	// enabled, blocking, is_enterprise_managed, revision, created_by,
	// created_date) for a type whose own differ.
	CommonOverrides map[string]rschema.Attribute

	// DataDescription describes the data source schema; Data holds the
	// descriptions of its common attributes.
	DataDescription string
	Data            DataText
	// Noun names the policy in the data source's "Wrong policy type" error:
	// "policy configuration 7 is not a <Noun> policy".
	Noun string

	// Wire, when set, returns a pointer to the typed shape the service's
	// settings object must fit; a settings object that does not fit is refused
	// on read. Nil accepts any settings object and reads each key leniently.
	Wire func() any

	// DeleteToleratesGone makes Delete succeed when the service says the
	// configuration is already gone. Unset, a 404 on Delete is an error.
	DeleteToleratesGone bool
	// RefuseOtherType, when set, makes every read of a configuration refuse one
	// of another policy type with the diagnostic it returns. Unset, the
	// resource accepts the configuration it is pointed at and only the data
	// source checks the type.
	RefuseOtherType func(configurationID int, got *uuid.UUID) (summary, detail string)
	// SendEnterpriseManagedAlways sends is_enterprise_managed on every write,
	// as its default of false; unset, it is sent only when known.
	SendEnterpriseManagedAlways bool
	// CreatedDateLayout is the time layout of created_date; empty is
	// time.RFC3339Nano.
	CreatedDateLayout string
	// DataIDValidators and DataProjectIDValidators validate the id and the
	// project of the data source at plan time.
	DataIDValidators        []validator.String
	DataProjectIDValidators []validator.String
	// CreateNamesMissingID makes Create report a write response without an id
	// as "Error creating <Subject>" with the detail "the service returned no
	// policy configuration id"; unset, the shared flatten diagnostic is used.
	CreateNamesMissingID bool
	// DataRequiresPositiveID carries three behaviours of the data source of a
	// type: it refuses an id that is not a positive integer with its own text,
	// it words a configuration that is not found as "project X has no policy
	// configuration N", and it reads a soft-deleted configuration as it is
	// instead of treating it as not found.
	DataRequiresPositiveID bool
}

// Field is one settings attribute of a policy type.
type Field struct {
	// Attr is the Terraform attribute name; Key is the settings key the service
	// uses. A field with its own Encode may leave Key empty.
	Attr string
	Key  string
	// Schema is the resource attribute. Its type decides how the field is
	// encoded and decoded unless Encode or Decode say otherwise.
	Schema rschema.Attribute
	// DataDescription describes the attribute on the data source, which is the
	// same attribute, computed. DataSchema replaces it where that is not enough.
	DataDescription string
	DataSchema      dschema.Attribute

	// Nullable marks an attribute that is Optional only: it is left out of the
	// settings when null, and null when the service holds none.
	Nullable bool
	// Encode writes the field's settings keys into out, given every value of
	// the layout's container. Nil encodes Key from the attribute's own type.
	Encode func(ctx context.Context, in Values, out map[string]any) diag.Diagnostics
	// Decode reads the field from the service's settings. Nil decodes Key into
	// the attribute's own type.
	Decode func(ctx context.Context, pc *policy.PolicyConfiguration, raw map[string]any) (attr.Value, diag.Diagnostics)
}

// DataText holds the descriptions of the data source's common attributes.
type DataText struct {
	ID                string
	ProjectID         string
	Enabled           string
	Blocking          string
	EnterpriseManaged string
	Revision          string
	CreatedBy         string
	CreatedDate       string
}

// Layout says where a policy type keeps its scope and its settings.
type Layout interface {
	resourceParts(s Spec) (map[string]rschema.Attribute, map[string]rschema.Block)
	dataParts(s Spec) map[string]dschema.Attribute
	expandSettings(ctx context.Context, s Spec, in Values) (map[string]any, diag.Diagnostics)
	flattenSettings(ctx context.Context, s Spec, pc *policy.PolicyConfiguration, raw map[string]any, out Values) diag.Diagnostics
}
