// The typed service endpoint base: one implementation behind every
// betterado_serviceendpoint_<kind> resource and data source.
//
// A kind is an endpointSpec: its type name, the service's endpoint type, the
// attributes it adds to the shared ones, and how those map to and from the
// endpoint's url, data and authorization (Expand and Refresh). The base owns the
// shared attributes (id, project_id, service_endpoint_name, description,
// authorization), Create/Read/Update/Delete, import, the data source lookup and
// building state from the write's own response. The envelope (envelope_*.go)
// wraps the result and adds the attributes every endpoint has.
//
// Where kinds historically differ in behaviour (the diagnostics they raise, how
// state is built after a write) the difference is a field of endpointStyle, set
// by the kind that has it; nothing is flattened.
package serviceendpoint

import (
	"context"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Names of the shared attributes.
const (
	attrEndpointID    = "id"
	attrEndpointProj  = "project_id"
	attrEndpointName  = "service_endpoint_name"
	attrEndpointDesc  = "description"
	attrEndpointURL   = "url"
	attrEndpointAuth  = "authorization"
	attrDataEndpoint  = "service_endpoint_id"
	endpointOwner     = "library"
	endpointDefaultDS = "Managed by Terraform"
)

// endpointSpec describes one typed service endpoint kind. The zero value of an
// optional field is the behaviour most kinds share.
type endpointSpec struct {
	// TypeName follows "betterado_serviceendpoint_" in the type name, for
	// example "argocd". The resource and its data source share it.
	TypeName string
	// EndpointType is the type the service stores the endpoint as.
	EndpointType string

	// Description describes the resource schema; DataDescription the data
	// source schema.
	Description     string
	DataDescription string

	// Attributes and Blocks are the kind's own resource attributes and blocks.
	// An entry named like a shared attribute replaces it.
	Attributes map[string]rschema.Attribute
	Blocks     map[string]rschema.Block
	// DataAttributes are the kind's own data source attributes, all computed.
	// An entry named like a shared one replaces it.
	DataAttributes map[string]dschema.Attribute

	// Common varies the shared resource attributes.
	Common endpointCommon
	// Style records where the kind differs in behaviour from the others.
	Style endpointStyle

	// ConfigValidators, ValidateConfig and ModifyPlan carry the kind's own
	// plan-time validation.
	ConfigValidators func() []resource.ConfigValidator
	ValidateConfig   func(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse)
	ModifyPlan       func(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse)

	// MoveState lets a `moved` block carry the state of a removed type to the kind.
	MoveState func(ctx context.Context) []resource.StateMover

	// Expand maps a plan to what the kind sends. A diagnostic it returns is
	// reported as it is; expandError wraps a plain error the usual way.
	Expand func(ctx context.Context, plan endpointValues) (endpointWire, diag.Diagnostics)
	// BeforeUpdate may refuse an update, given the plan and the prior state.
	BeforeUpdate func(plan, prior endpointValues) diag.Diagnostics
	// ExpandWithPrior is Expand for a kind whose request depends on the prior state too (prior is nil on create).
	ExpandWithPrior func(ctx context.Context, plan, prior endpointValues) (endpointWire, diag.Diagnostics)
	// WriteState builds the state after a create or update from the plan and
	// the write's own response (the service is eventually consistent, so state
	// is never read back straight after a write). Nil keeps the plan and sets
	// authorization to the scheme sent.
	// An error it returns is reported as a failure to read the written endpoint.
	WriteState func(ctx context.Context, plan, prior endpointValues, written *serviceendpoint.ServiceEndpoint, wire endpointWire) (endpointValues, error)
	// WriteStateDiags is WriteState for a kind that reports its own diagnostics.
	WriteStateDiags func(ctx context.Context, plan, prior endpointValues, written *serviceendpoint.ServiceEndpoint, wire endpointWire) (endpointValues, diag.Diagnostics)
	// Refresh updates state from a read. Nil refreshes the shared attributes
	// only.
	Refresh func(ctx context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics)
	// AfterWrite runs once state has been stored by a create or update (op says which), with the state
	// stored and the response, for work that must not lose the stored endpoint when it fails.
	AfterWrite func(ctx context.Context, c *client.AggregatedClient, op idOp, state endpointValues, sent, written *serviceendpoint.ServiceEndpoint) diag.Diagnostics
	// ImportValues are recorded by an import beyond project_id and id: the
	// attributes the service never returns, with the value they start with.
	// ImportEmptyLists name list attributes that start as an empty list.
	ImportValues     map[string]attr.Value
	ImportEmptyLists []string

	// DataFill sets the kind's own attributes of the data source from the
	// endpoint. Nil sets none.
	DataFill func(ctx context.Context, config endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics)
	// URLAttr names the attribute that holds the endpoint's url; empty is "url".
	URLAttr string
	// DataType is the type the data source looks for when it is spelled
	// differently from EndpointType.
	DataType string
	// DataOwnURL leaves setting the data source's url to DataFill.
	DataOwnURL bool
	// DataIncludeFailed makes a lookup by name also find endpoints the
	// service flags as not ready.
	DataIncludeFailed bool
}

// endpointCommon varies the shared resource attributes.
type endpointCommon struct {
	// ProjectIDCanonical accepts only xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx for
	// project_id, as a value the provider sends to the service as typed.
	ProjectIDCanonical bool
	// NameValidators and DescriptionValidators validate the name and the
	// description.
	NameValidators        []validator.String
	DescriptionValidators []validator.String
	// DescriptionText replaces the description of the description attribute.
	DescriptionText string
	// Undescribed leaves the shared attributes without a description.
	Undescribed bool
	// AuthorizationDescription describes the computed authorization map.
	AuthorizationDescription string
}

// endpointWire is what a kind sends to the service.
type endpointWire struct {
	// Type overrides the spec's endpoint type when set.
	Type string
	// URL is the endpoint's url; nil sends none.
	URL *string
	// Scheme is the authorization scheme; Params its parameters (nil sends
	// none).
	Scheme string
	Params map[string]string
	// Data is the endpoint's data map; nil sends none.
	Data map[string]string
	// NoAuthorization sends no authorization object at all.
	NoAuthorization bool
	// Customize changes the object just before it is sent.
	Customize func(ep *serviceendpoint.ServiceEndpoint, projectID uuid.UUID)
}

// endpointStyle records the behaviours in which the typed endpoints differ.
// The zero value is the classic style: identifiers are checked as attributes,
// state after a write is the plan, and deleting an endpoint that is gone is an
// error.
type endpointStyle struct {
	// Subject names the endpoint in "Error creating <Subject>"; empty is
	// "service endpoint".
	Subject string
	// ParseProject checks project_id before a write and ParseID the id
	// before a read, update or delete; nil checks the attribute and reports
	// "Invalid UUID".
	ParseProject func(d *diag.Diagnostics, op idOp, projectID string) (uuid.UUID, bool)
	ParseID      func(d *diag.Diagnostics, op idOp, id string) (uuid.UUID, bool)
	// CanonicalProject parses project_id on a read and a delete too, and sends
	// it in its canonical form.
	CanonicalProject bool
	// IsGone says whether an error from the service means the endpoint is gone;
	// nil is utils.ResponseWasNotFound.
	IsGone func(err error) bool
	// DataLegacyLookup reads a data source by id, or by name without a type check, and says so in its own
	// words when the lookup fails; the kinds that always did so also have no exactly-one-of rule.
	DataLegacyLookup bool
	// DataNoAuthorization leaves the computed authorization map out of the data source.
	DataNoAuthorization bool
	// DataNoValidators leaves a data source without the rule that exactly one of id and name is set.
	DataNoValidators bool
	// DataFillsEverything leaves setting every attribute of the data source, the shared ones included, to
	// DataFill.
	DataFillsEverything bool
	// WriteStateSummary is the summary raised when WriteState fails; empty is
	// "Error reading the created service endpoint" (or "updated").
	WriteStateSummary string
	// WrapAPIErrors names the operation and the endpoint in the detail of an
	// error the service answered with.
	WrapAPIErrors bool
	// NoIDDetail is the detail raised when a create returns no id; empty
	// uses the generic one.
	NoIDDetail string
	// UpdateNoResultDetail, when set, raises it when an update returns no
	// endpoint.
	UpdateNoResultDetail string
	// WriteFromResponse builds the state after a write from the plan and the
	// response, read the way a read reads it.
	WriteFromResponse bool
	// DeleteToleratesGone makes Delete succeed when the service says the
	// endpoint is gone.
	DeleteToleratesGone bool
	// ProviderDataSummary is the summary raised for provider data of the
	// wrong type; empty is "Unexpected Provider Data".
	ProviderDataSummary string
}

// expandError reports a plain error from building the request.
func expandError(err error) diag.Diagnostics {
	var d diag.Diagnostics
	d.AddError("Error building service endpoint", err.Error())
	return d
}

func (s endpointSpec) urlAttr() string {
	if s.URLAttr == "" {
		return attrEndpointURL
	}
	return s.URLAttr
}

func (s endpointSpec) subject() string {
	if s.Style.Subject == "" {
		return "service endpoint"
	}
	return s.Style.Subject
}
