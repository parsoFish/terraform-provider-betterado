package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
)

// The service lists two policy types named "Secrets scanning restriction", with
// the same description (ec003f37-... and 90f9629b-...). Nothing documents which
// is current, and no difference between them can be observed: both create, both
// coexist on one scope, both take the same settings and answer the same shape.
// Only the first is modelled (rule 1 of AGENTS.md: one type per object); a
// configuration of the other is refused by flattenSecretsScanning.
var SecretsScanning = uuid.MustParse("ec003f37-8db0-4e10-992a-a2895045752c")

// secretsScanningUnmanagedTwinID is the second policy type of that name; it is named in the description only.
const secretsScanningUnmanagedTwinID = "90f9629b-664b-4804-a560-dd79b0c628f8"

// secretsScanningModel is the state model shared by the secrets scanning
// resources and data sources.
type secretsScanningModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	Enabled             types.Bool   `tfsdk:"enabled"`
	Blocking            types.Bool   `tfsdk:"blocking"`
	RepositoryIDs       types.List   `tfsdk:"repository_ids"`
	IsEnterpriseManaged types.Bool   `tfsdk:"is_enterprise_managed"`
	Revision            types.Int64  `tfsdk:"revision"`
	CreatedBy           types.String `tfsdk:"created_by"`
	CreatedDate         types.String `tfsdk:"created_date"`
}

// secretsScanningFlavour names the secrets scanning policy type the resource and data source manage.
type secretsScanningFlavour struct {
	typeName string // the Terraform type name, shared by resource and data source
	typeID   uuid.UUID
	label    string // used in diagnostics
}

var secretsScanningPrimary = secretsScanningFlavour{
	typeName: "betterado_repository_policy_secrets_scanning",
	typeID:   SecretsScanning,
	label:    "repository policy secrets scanning",
}

// expandSecretsScanning builds the API object for a write. The policy's only
// setting is its scope.
func expandSecretsScanning(ctx context.Context, flavour secretsScanningFlavour, model *secretsScanningModel) (*policy.PolicyConfiguration, string, diag.Diagnostics) {
	var diags diag.Diagnostics
	projectID := model.ProjectID.ValueString()

	scopes, d := expandRepositoryIDs(ctx, model.RepositoryIDs)
	diags.Append(d...)
	if diags.HasError() {
		return nil, "", diags
	}

	typeID := flavour.typeID
	pc := &policy.PolicyConfiguration{
		IsEnabled:  boolPtr(model.Enabled.ValueBool()),
		IsBlocking: boolPtr(model.Blocking.ValueBool()),
		Type:       &policy.PolicyTypeRef{Id: &typeID},
		Settings:   map[string]interface{}{"scope": scopes},
	}
	if !model.IsEnterpriseManaged.IsNull() && !model.IsEnterpriseManaged.IsUnknown() {
		pc.IsEnterpriseManaged = boolPtr(model.IsEnterpriseManaged.ValueBool())
	}
	if !model.ID.IsNull() && !model.ID.IsUnknown() && model.ID.ValueString() != "" {
		id, err := strconv.Atoi(model.ID.ValueString())
		if err != nil {
			diags.AddError("Invalid policy ID",
				fmt.Sprintf("the policy configuration ID %q is not an integer", model.ID.ValueString()))
			return nil, "", diags
		}
		pc.Id = &id
	}
	return pc, projectID, diags
}

// flattenSecretsScanning copies an API object into the model. It refuses an
// object of another policy type, so importing or reading the wrong
// configuration ID is an error rather than a silently wrong state.
func flattenSecretsScanning(ctx context.Context, flavour secretsScanningFlavour, model *secretsScanningModel, pc *policy.PolicyConfiguration, projectID string) diag.Diagnostics {
	var diags diag.Diagnostics
	if pc == nil || pc.Id == nil {
		diags.AddError("Invalid policy configuration", "the service returned a policy configuration without an id")
		return diags
	}
	if pc.Type == nil || pc.Type.Id == nil || *pc.Type.Id != flavour.typeID {
		got := "none"
		if pc.Type != nil && pc.Type.Id != nil {
			got = pc.Type.Id.String()
		}
		diags.AddError("Unexpected policy type",
			fmt.Sprintf("policy configuration %d is of policy type %s, expected %s (%s)", *pc.Id, got, flavour.typeID, flavour.typeName))
		return diags
	}

	model.ID = types.StringValue(strconv.Itoa(*pc.Id))
	model.ProjectID = types.StringValue(projectID)
	model.Enabled = types.BoolValue(pc.IsEnabled != nil && *pc.IsEnabled)
	model.Blocking = types.BoolValue(pc.IsBlocking != nil && *pc.IsBlocking)
	model.IsEnterpriseManaged = types.BoolValue(pc.IsEnterpriseManaged != nil && *pc.IsEnterpriseManaged)
	model.Revision = types.Int64Null()
	if pc.Revision != nil {
		model.Revision = types.Int64Value(int64(*pc.Revision))
	}
	model.CreatedBy = types.StringValue("")
	if pc.CreatedBy != nil && pc.CreatedBy.DisplayName != nil {
		model.CreatedBy = types.StringValue(*pc.CreatedBy.DisplayName)
	}
	model.CreatedDate = types.StringValue("")
	if pc.CreatedDate != nil {
		model.CreatedDate = types.StringValue(pc.CreatedDate.Time.UTC().Format(time.RFC3339Nano))
	}

	settingsJSON, err := json.Marshal(pc.Settings)
	if err != nil {
		diags.AddError("Failed to marshal policy settings", err.Error())
		return diags
	}
	var rawMap map[string]interface{}
	if err := json.Unmarshal(settingsJSON, &rawMap); err != nil {
		diags.AddError("Failed to unmarshal policy settings map", err.Error())
		return diags
	}
	repoIDs, d := flattenRepositoryIDs(ctx, rawMap)
	diags.Append(d...)
	model.RepositoryIDs = repoIDs
	return diags
}
