package serviceendpoint

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
)

// The service endpoint envelope: the fields every service endpoint carries
// whatever its type (readiness, ownership, creator, timestamps, the projects it
// is shared into, the raw data map). One definition serves every typed
// resource and data source; see envelope_resource.go for how it is attached.

// Attribute names of the envelope.
const (
	envAttrIsReady                = "is_ready"
	envAttrIsShared               = "is_shared"
	envAttrIsOutdated             = "is_outdated"
	envAttrIsDisabled             = "is_disabled"
	envAttrOwner                  = "owner"
	envAttrServiceMgmtReference   = "service_management_reference"
	envAttrCreatedBy              = "created_by"
	envAttrModifiedBy             = "modified_by"
	envAttrReadersGroup           = "readers_group"
	envAttrOperationStatus        = "operation_status"
	envAttrCreationDate           = "creation_date"
	envAttrModificationDate       = "modification_date"
	envAttrProjectReferences      = "service_endpoint_project_references"
	envAttrData                   = "data"
	envAttrDeleteServicePrincipal = "delete_service_principal"
	envOwnerLibrary               = "library"
	envOwnerAgentCloud            = "agentcloud"
	envTimestampLayout            = time.RFC3339Nano
	envOperationStatusDescription = "state and status message of the last create or delete operation"
)

var (
	envIdentityAttrTypes = map[string]attr.Type{
		"id":           types.StringType,
		"display_name": types.StringType,
		"unique_name":  types.StringType,
		"descriptor":   types.StringType,
	}
	envOperationStatusAttrTypes = map[string]attr.Type{
		"state":          types.StringType,
		"status_message": types.StringType,
	}
	envProjectRefAttrTypes = map[string]attr.Type{
		"project_id":   types.StringType,
		"project_name": types.StringType,
		"name":         types.StringType,
		"description":  types.StringType,
	}
)

func envelopeResourceIdentityAttribute(description string) rschema.Attribute {
	return rschema.SingleNestedAttribute{
		Computed:    true,
		Description: description,
		Attributes: map[string]rschema.Attribute{
			"id":           rschema.StringAttribute{Computed: true, Description: "The identity ID."},
			"display_name": rschema.StringAttribute{Computed: true, Description: "The display name."},
			"unique_name":  rschema.StringAttribute{Computed: true, Description: "The unique name."},
			"descriptor":   rschema.StringAttribute{Computed: true, Description: "The descriptor."},
		},
	}
}

// envelopeResourceStableIdentityAttribute is an identity an update never changes, so a plan that
// updates the endpoint keeps it from state instead of showing "known after apply".
func envelopeResourceStableIdentityAttribute(description string) rschema.Attribute {
	a := envelopeResourceIdentityAttribute(description).(rschema.SingleNestedAttribute)
	a.PlanModifiers = []planmodifier.Object{objectplanmodifier.UseStateForUnknown()}
	return a
}

// envelopeResourceAttributes returns the envelope attributes of a resource.
// withDeleteServicePrincipal adds the delete-time option of the Azure resource
// manager and container registry connections.
func envelopeResourceAttributes(withDeleteServicePrincipal bool) map[string]rschema.Attribute {
	createdBy := envelopeResourceIdentityAttribute("The identity that created the service endpoint.").(rschema.SingleNestedAttribute)
	createdBy.PlanModifiers = []planmodifier.Object{objectplanmodifier.UseStateForUnknown()}
	attrs := map[string]rschema.Attribute{
		envAttrIsReady: rschema.BoolAttribute{
			Computed:    true,
			Description: "Whether the service endpoint is ready for use. Create and update wait for it to become ready.",
		},
		envAttrIsShared: rschema.BoolAttribute{
			Computed:      true,
			Description:   "Whether the service endpoint is shared with other projects.",
			PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
		},
		envAttrIsOutdated: rschema.BoolAttribute{
			Computed:    true,
			Description: "Whether the service connection is outdated and needs to be re-authorized or migrated.",
		},
		envAttrIsDisabled: rschema.BoolAttribute{
			Optional:      true,
			Computed:      true,
			Description:   "Whether the service endpoint is disabled. A disabled endpoint cannot be used by pipelines.",
			PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
		},
		envAttrOwner: rschema.StringAttribute{
			Optional:    true,
			Computed:    true,
			Description: "The owner of the service endpoint, `library` or `agentcloud`. Defaults to `library`. Changing it forces a new resource.",
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.UseStateForUnknown(),
				stringplanmodifier.RequiresReplace(),
			},
			Validators: []validator.String{stringvalidator.OneOf(envOwnerLibrary, envOwnerAgentCloud)},
		},
		envAttrServiceMgmtReference: rschema.StringAttribute{
			Optional:    true,
			Description: "The Service Tree ID of the service the endpoint belongs to.",
		},
		envAttrCreatedBy: createdBy,
		envAttrModifiedBy: envelopeResourceIdentityAttribute(
			"The identity that last modified the service endpoint. Null until the endpoint has been modified.",
		),
		envAttrReadersGroup: envelopeResourceStableIdentityAttribute(
			"The readers group of the service endpoint, usable as a role assignment principal. May be null.",
		),
		envAttrOperationStatus: rschema.SingleNestedAttribute{
			Computed:    true,
			Description: "The " + envOperationStatusDescription + ". Null unless the service reports one.",
			Attributes: map[string]rschema.Attribute{
				"state":          rschema.StringAttribute{Computed: true, Description: "The operation state."},
				"status_message": rschema.StringAttribute{Computed: true, Description: "The operation status message."},
			},
		},
		envAttrCreationDate: rschema.StringAttribute{
			Computed:      true,
			Description:   "When the service endpoint was created (RFC 3339).",
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		envAttrModificationDate: rschema.StringAttribute{
			Computed:    true,
			Description: "When the service endpoint was last modified (RFC 3339). Null until the endpoint has been modified.",
		},
		envAttrProjectReferences: rschema.ListNestedAttribute{
			Computed:    true,
			Description: "Every project the service endpoint is shared into, with its name and description there.",
			NestedObject: rschema.NestedAttributeObject{
				Attributes: map[string]rschema.Attribute{
					"project_id":   rschema.StringAttribute{Computed: true, Description: "The project ID."},
					"project_name": rschema.StringAttribute{Computed: true, Description: "The project name."},
					"name":         rschema.StringAttribute{Computed: true, Description: "The service endpoint name in that project."},
					"description":  rschema.StringAttribute{Computed: true, Description: "The service endpoint description in that project."},
				},
			},
		},
		envAttrData: rschema.MapAttribute{
			Computed:    true,
			ElementType: types.StringType,
			Description: "The endpoint data map as the service returns it, for example `creationMode` or `subscriptionId`.",
		},
	}
	if withDeleteServicePrincipal {
		attrs[envAttrDeleteServicePrincipal] = rschema.BoolAttribute{
			Optional:    true,
			Computed:    true,
			Default:     booldefault.StaticBool(false),
			Description: "Also delete the service principal Azure DevOps created for the connection (automatic creation mode) when the service endpoint is destroyed. Defaults to `false`.",
		}
	}
	return attrs
}

func envelopeDataSourceIdentityAttribute(description string) dschema.Attribute {
	return dschema.SingleNestedAttribute{
		Computed:    true,
		Description: description,
		Attributes: map[string]dschema.Attribute{
			"id":           dschema.StringAttribute{Computed: true, Description: "The identity ID."},
			"display_name": dschema.StringAttribute{Computed: true, Description: "The display name."},
			"unique_name":  dschema.StringAttribute{Computed: true, Description: "The unique name."},
			"descriptor":   dschema.StringAttribute{Computed: true, Description: "The descriptor."},
		},
	}
}

// envelopeDataSourceAttributes returns the envelope attributes of a data
// source: all of them read-only.
func envelopeDataSourceAttributes() map[string]dschema.Attribute {
	return map[string]dschema.Attribute{
		envAttrIsReady:    dschema.BoolAttribute{Computed: true, Description: "Whether the service endpoint is ready for use."},
		envAttrIsShared:   dschema.BoolAttribute{Computed: true, Description: "Whether the service endpoint is shared with other projects."},
		envAttrIsOutdated: dschema.BoolAttribute{Computed: true, Description: "Whether the service connection is outdated and needs to be re-authorized or migrated."},
		envAttrIsDisabled: dschema.BoolAttribute{Computed: true, Description: "Whether the service endpoint is disabled."},
		envAttrOwner:      dschema.StringAttribute{Computed: true, Description: "The owner of the service endpoint, `library` or `agentcloud`."},
		envAttrServiceMgmtReference: dschema.StringAttribute{
			Computed: true, Description: "The Service Tree ID of the service the endpoint belongs to.",
		},
		envAttrCreatedBy:  envelopeDataSourceIdentityAttribute("The identity that created the service endpoint."),
		envAttrModifiedBy: envelopeDataSourceIdentityAttribute("The identity that last modified the service endpoint."),
		envAttrReadersGroup: envelopeDataSourceIdentityAttribute(
			"The readers group of the service endpoint, usable as a role assignment principal.",
		),
		envAttrOperationStatus: dschema.SingleNestedAttribute{
			Computed:    true,
			Description: "The " + envOperationStatusDescription + ".",
			Attributes: map[string]dschema.Attribute{
				"state":          dschema.StringAttribute{Computed: true, Description: "The operation state."},
				"status_message": dschema.StringAttribute{Computed: true, Description: "The operation status message."},
			},
		},
		envAttrCreationDate:     dschema.StringAttribute{Computed: true, Description: "When the service endpoint was created (RFC 3339)."},
		envAttrModificationDate: dschema.StringAttribute{Computed: true, Description: "When the service endpoint was last modified (RFC 3339)."},
		envAttrProjectReferences: dschema.ListNestedAttribute{
			Computed:    true,
			Description: "Every project the service endpoint is shared into, with its name and description there.",
			NestedObject: dschema.NestedAttributeObject{
				Attributes: map[string]dschema.Attribute{
					"project_id":   dschema.StringAttribute{Computed: true, Description: "The project ID."},
					"project_name": dschema.StringAttribute{Computed: true, Description: "The project name."},
					"name":         dschema.StringAttribute{Computed: true, Description: "The service endpoint name in that project."},
					"description":  dschema.StringAttribute{Computed: true, Description: "The service endpoint description in that project."},
				},
			},
		},
		envAttrData: dschema.MapAttribute{
			Computed:    true,
			ElementType: types.StringType,
			Description: "The endpoint data map as the service returns it.",
		},
	}
}

// ── values from the API object ───────────────────────────────────────────────

func envIdentityValue(ref *webapi.IdentityRef) (types.Object, diag.Diagnostics) {
	if ref == nil {
		return types.ObjectNull(envIdentityAttrTypes), nil
	}
	return types.ObjectValue(envIdentityAttrTypes, map[string]attr.Value{
		"id":           types.StringPointerValue(ref.Id),
		"display_name": types.StringPointerValue(ref.DisplayName),
		"unique_name":  types.StringPointerValue(ref.UniqueName),
		"descriptor":   types.StringPointerValue(ref.Descriptor),
	})
}

// envOperationStatus reads the untyped OperationStatus the service returns.
func envOperationStatusValue(raw interface{}) (types.Object, diag.Diagnostics) {
	status, err := envDecodeOperationStatus(raw)
	if err != nil {
		var diags diag.Diagnostics
		diags.AddError("Unreadable service endpoint operation status", err.Error())
		return types.ObjectNull(envOperationStatusAttrTypes), diags
	}
	if status == nil {
		return types.ObjectNull(envOperationStatusAttrTypes), nil
	}
	return types.ObjectValue(envOperationStatusAttrTypes, map[string]attr.Value{
		"state":          types.StringPointerValue(status.State),
		"status_message": types.StringPointerValue(status.StatusMessage),
	})
}

func envDecodeOperationStatus(raw interface{}) (*serviceendpoint.EndpointOperationStatus, error) {
	if raw == nil {
		return nil, nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil, fmt.Errorf("encoding the operation status: %w", err)
	}
	var status serviceendpoint.EndpointOperationStatus
	if err := json.Unmarshal(b, &status); err != nil {
		return nil, fmt.Errorf("decoding the operation status %s: %w", string(b), err)
	}
	if status.State == nil && status.StatusMessage == nil {
		return nil, nil
	}
	return &status, nil
}

func envProjectReferencesValue(refs *[]serviceendpoint.ServiceEndpointProjectReference) (types.List, diag.Diagnostics) {
	objType := types.ObjectType{AttrTypes: envProjectRefAttrTypes}
	if refs == nil {
		return types.ListNull(objType), nil
	}
	var diags diag.Diagnostics
	elems := make([]attr.Value, 0, len(*refs))
	for _, ref := range *refs {
		var projectID, projectName types.String = types.StringNull(), types.StringNull()
		if ref.ProjectReference != nil {
			if ref.ProjectReference.Id != nil {
				projectID = types.StringValue(ref.ProjectReference.Id.String())
			}
			projectName = types.StringPointerValue(ref.ProjectReference.Name)
		}
		obj, d := types.ObjectValue(envProjectRefAttrTypes, map[string]attr.Value{
			"project_id":   projectID,
			"project_name": projectName,
			"name":         types.StringPointerValue(ref.Name),
			"description":  types.StringPointerValue(ref.Description),
		})
		diags.Append(d...)
		elems = append(elems, obj)
	}
	list, d := types.ListValue(objType, elems)
	diags.Append(d...)
	return list, diags
}

// envelopeValues maps a service endpoint to the value of every envelope
// attribute except delete_service_principal (which is not an API field).
func envelopeValues(ep *serviceendpoint.ServiceEndpoint) (map[string]attr.Value, diag.Diagnostics) {
	var diags diag.Diagnostics
	values := map[string]attr.Value{
		envAttrIsReady:    types.BoolPointerValue(ep.IsReady),
		envAttrIsShared:   types.BoolPointerValue(ep.IsShared),
		envAttrIsOutdated: types.BoolPointerValue(ep.IsOutdated),
		envAttrIsDisabled: types.BoolPointerValue(ep.IsDisabled),
		envAttrOwner:      envNormalisedOwner(ep.Owner),
		// null and the empty string both mean "no reference"
		envAttrServiceMgmtReference: envNullableString(ep.ServiceManagementReference),
		envAttrCreationDate:         types.StringNull(),
		envAttrModificationDate:     types.StringNull(),
	}
	if ep.CreationDate != nil && !ep.CreationDate.Time.IsZero() {
		values[envAttrCreationDate] = types.StringValue(envFormatTimestamp(ep.CreationDate.Time))
	}
	if ep.ModificationDate != nil && !ep.ModificationDate.Time.IsZero() {
		values[envAttrModificationDate] = types.StringValue(envFormatTimestamp(ep.ModificationDate.Time))
	}

	var d diag.Diagnostics
	values[envAttrCreatedBy], d = envIdentityValue(ep.CreatedBy)
	diags.Append(d...)
	values[envAttrModifiedBy], d = envIdentityValue(ep.ModifiedBy)
	diags.Append(d...)
	values[envAttrReadersGroup], d = envIdentityValue(ep.ReadersGroup)
	diags.Append(d...)
	values[envAttrOperationStatus], d = envOperationStatusValue(ep.OperationStatus)
	diags.Append(d...)
	values[envAttrProjectReferences], d = envProjectReferencesValue(ep.ServiceEndpointProjectReferences)
	diags.Append(d...)
	if ep.Data == nil {
		values[envAttrData] = types.MapNull(types.StringType)
	} else {
		data := make(map[string]attr.Value, len(*ep.Data))
		for k, v := range *ep.Data {
			data[k] = types.StringValue(v)
		}
		values[envAttrData], d = types.MapValue(types.StringType, data)
		diags.Append(d...)
	}
	return values, diags
}

// envFormatTimestamp formats a time as RFC 3339 in UTC to the millisecond. A
// write answers with 7 fractional digits and every read with 3, so state built
// from the write would differ from the next read (and from the plan, which
// keeps the read's value) unless both are cut to the same precision.
func envFormatTimestamp(t time.Time) string {
	return t.UTC().Truncate(time.Millisecond).Format(envTimestampLayout)
}

// envNormalisedOwner lower-cases the owner: the service documents
// "library" and "agentcloud" but returns "Library".
func envNormalisedOwner(owner *string) types.String {
	if owner == nil || *owner == "" {
		return types.StringNull()
	}
	return types.StringValue(strings.ToLower(*owner))
}

func envNullableString(s *string) types.String {
	if s == nil || *s == "" {
		return types.StringNull()
	}
	return types.StringValue(*s)
}
