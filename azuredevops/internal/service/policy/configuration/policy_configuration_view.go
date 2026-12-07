package configuration

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
)

// policyConfigurationView is the read-only projection of one policy
// configuration (current or historical) shared by the three data sources.
type policyConfigurationView struct {
	TypeID              types.String
	TypeDisplayName     types.String
	Enabled             types.Bool
	Blocking            types.Bool
	IsEnterpriseManaged types.Bool
	IsDeleted           types.Bool
	Revision            types.Int64
	CreatedBy           types.String
	CreatedDate         types.String
	Settings            types.String
}

// policyConfigurationViewOf projects the API object. Absent flags read as
// false; an absent type, creator, date or settings document reads as null.
func policyConfigurationViewOf(pc *policy.PolicyConfiguration) (policyConfigurationView, error) {
	if pc == nil {
		return policyConfigurationView{}, fmt.Errorf("the service returned no policy configuration")
	}
	view := policyConfigurationView{
		TypeID:              types.StringNull(),
		TypeDisplayName:     types.StringNull(),
		Enabled:             types.BoolValue(pc.IsEnabled != nil && *pc.IsEnabled),
		Blocking:            types.BoolValue(pc.IsBlocking != nil && *pc.IsBlocking),
		IsEnterpriseManaged: types.BoolValue(pc.IsEnterpriseManaged != nil && *pc.IsEnterpriseManaged),
		IsDeleted:           types.BoolValue(pc.IsDeleted != nil && *pc.IsDeleted),
		Revision:            types.Int64Null(),
		CreatedBy:           types.StringNull(),
		CreatedDate:         types.StringNull(),
		Settings:            types.StringNull(),
	}
	if pc.Type != nil {
		if pc.Type.Id != nil {
			view.TypeID = types.StringValue(pc.Type.Id.String())
		}
		if pc.Type.DisplayName != nil {
			view.TypeDisplayName = types.StringValue(*pc.Type.DisplayName)
		}
	}
	if pc.Revision != nil {
		view.Revision = types.Int64Value(int64(*pc.Revision))
	}
	if pc.CreatedBy != nil && pc.CreatedBy.DisplayName != nil {
		view.CreatedBy = types.StringValue(*pc.CreatedBy.DisplayName)
	}
	if pc.CreatedDate != nil {
		view.CreatedDate = types.StringValue(pc.CreatedDate.Time.UTC().Format(time.RFC3339Nano))
	}
	if pc.Settings != nil {
		// encoding/json writes map keys in sorted order, so the document is stable across reads.
		doc, err := json.Marshal(pc.Settings)
		if err != nil {
			return policyConfigurationView{}, fmt.Errorf("marshalling the policy settings: %w", err)
		}
		view.Settings = types.StringValue(string(doc))
	}
	return view, nil
}

// policyConfigurationCommonAttributes are the computed attributes every
// policy configuration data source exposes; revision is left to each source
// because it is an input of one and a result of the others.
func policyConfigurationCommonAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"type_id": schema.StringAttribute{
			Computed:    true,
			Description: "The ID of the policy type the configuration is an instance of.",
		},
		"type_display_name": schema.StringAttribute{
			Computed:    true,
			Description: "The display name of the policy type.",
		},
		"enabled": schema.BoolAttribute{
			Computed:    true,
			Description: "Whether the policy is enabled.",
		},
		"blocking": schema.BoolAttribute{
			Computed:    true,
			Description: "Whether the policy is blocking.",
		},
		"is_enterprise_managed": schema.BoolAttribute{
			Computed:    true,
			Description: "Whether the policy requires the Manage Enterprise Policies permission to create, edit or delete.",
		},
		"is_deleted": schema.BoolAttribute{
			Computed:    true,
			Description: "Whether the policy has been (soft) deleted.",
		},
		"created_by": schema.StringAttribute{
			Computed:    true,
			Description: "The display name of the identity that created this revision of the policy.",
		},
		"created_date": schema.StringAttribute{
			Computed:    true,
			Description: "The time this revision of the policy was created (RFC 3339, UTC).",
		},
		"settings": schema.StringAttribute{
			Computed:    true,
			Description: "The policy settings as a JSON document, with object keys in sorted order. Its shape depends on the policy type; decode it with `jsondecode`.",
		},
	}
}

// policyConfigurationRevisionItemModel is one entry of the revisions list.
type policyConfigurationRevisionItemModel struct {
	Revision            types.Int64  `tfsdk:"revision"`
	TypeID              types.String `tfsdk:"type_id"`
	TypeDisplayName     types.String `tfsdk:"type_display_name"`
	Enabled             types.Bool   `tfsdk:"enabled"`
	Blocking            types.Bool   `tfsdk:"blocking"`
	IsEnterpriseManaged types.Bool   `tfsdk:"is_enterprise_managed"`
	IsDeleted           types.Bool   `tfsdk:"is_deleted"`
	CreatedBy           types.String `tfsdk:"created_by"`
	CreatedDate         types.String `tfsdk:"created_date"`
	Settings            types.String `tfsdk:"settings"`
}

func policyConfigurationRevisionItemAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"revision":              types.Int64Type,
		"type_id":               types.StringType,
		"type_display_name":     types.StringType,
		"enabled":               types.BoolType,
		"blocking":              types.BoolType,
		"is_enterprise_managed": types.BoolType,
		"is_deleted":            types.BoolType,
		"created_by":            types.StringType,
		"created_date":          types.StringType,
		"settings":              types.StringType,
	}
}

func policyConfigurationRevisionItemOf(view policyConfigurationView) policyConfigurationRevisionItemModel {
	return policyConfigurationRevisionItemModel{
		Revision:            view.Revision,
		TypeID:              view.TypeID,
		TypeDisplayName:     view.TypeDisplayName,
		Enabled:             view.Enabled,
		Blocking:            view.Blocking,
		IsEnterpriseManaged: view.IsEnterpriseManaged,
		IsDeleted:           view.IsDeleted,
		CreatedBy:           view.CreatedBy,
		CreatedDate:         view.CreatedDate,
		Settings:            view.Settings,
	}
}
