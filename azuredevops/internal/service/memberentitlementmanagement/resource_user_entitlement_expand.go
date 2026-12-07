package memberentitlementmanagement

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const userEntitlementSubjectKind = "user"

func userEntitlementMsdnType(value string) (*licensing.MsdnLicenseType, error) {
	for _, candidate := range userEntitlementMsdnLicenseTypes() {
		if strings.EqualFold(candidate, value) {
			t := licensing.MsdnLicenseType(candidate)
			return &t, nil
		}
	}
	return nil, fmt.Errorf("unable to match given MsdnLicenseType: %s", value)
}

// expandUserEntitlementFramework builds the API object for a plan. Unknown and
// null optional values are left out so the service applies its own.
func expandUserEntitlementFramework(ctx context.Context, model *userEntitlementModel) (*memberentitlementmanagement.UserEntitlement, diag.Diagnostics) {
	var diags diag.Diagnostics

	accountLicenseType := string(licensing.AccountLicenseTypeValues.Express)
	if userEntitlementIsKnown(model.AccountLicenseType) && model.AccountLicenseType.ValueString() != "" {
		accountLicenseType = model.AccountLicenseType.ValueString()
	}
	licensingSource := string(licensing.LicensingSourceValues.Account)
	if userEntitlementIsKnown(model.LicensingSource) && model.LicensingSource.ValueString() != "" {
		licensingSource = model.LicensingSource.ValueString()
	}

	alt, err := converter.AccountLicenseType(accountLicenseType)
	if err != nil {
		diags.AddError("Invalid account_license_type", err.Error())
		return nil, diags
	}
	ls, err := converter.AccountLicensingSource(licensingSource)
	if err != nil {
		diags.AddError("Invalid licensing_source", err.Error())
		return nil, diags
	}
	accessLevel := &licensing.AccessLevel{AccountLicenseType: alt, LicensingSource: ls}
	if userEntitlementIsKnown(model.MsdnLicenseType) && model.MsdnLicenseType.ValueString() != "" {
		msdn, err := userEntitlementMsdnType(model.MsdnLicenseType.ValueString())
		if err != nil {
			diags.AddError("Invalid msdn_license_type", err.Error())
			return nil, diags
		}
		accessLevel.MsdnLicenseType = msdn
	}

	user := &graph.GraphUser{SubjectKind: converter.String(userEntitlementSubjectKind)}
	if userEntitlementIsKnown(model.Origin) && model.Origin.ValueString() != "" {
		user.Origin = converter.String(model.Origin.ValueString())
	}
	if userEntitlementIsKnown(model.OriginID) && model.OriginID.ValueString() != "" {
		user.OriginId = converter.String(model.OriginID.ValueString())
	}
	if userEntitlementIsKnown(model.PrincipalName) && model.PrincipalName.ValueString() != "" {
		user.PrincipalName = converter.String(model.PrincipalName.ValueString())
	}

	projects, projectDiags := expandUserEntitlementProjects(ctx, model)
	diags.Append(projectDiags...)
	if diags.HasError() {
		return nil, diags
	}

	ue := &memberentitlementmanagement.UserEntitlement{
		AccessLevel: accessLevel,
		User:        user,
	}
	if len(projects) > 0 {
		ue.ProjectEntitlements = &projects
	}
	return ue, diags
}

func expandUserEntitlementProjects(ctx context.Context, model *userEntitlementModel) ([]memberentitlementmanagement.ProjectEntitlement, diag.Diagnostics) {
	var diags diag.Diagnostics
	if !userEntitlementIsKnown(model.ProjectEntitlements) {
		return nil, diags
	}
	var elems []userEntitlementProjectModel
	diags.Append(model.ProjectEntitlements.ElementsAs(ctx, &elems, false)...)
	if diags.HasError() {
		return nil, diags
	}

	out := make([]memberentitlementmanagement.ProjectEntitlement, 0, len(elems))
	for _, e := range elems {
		projectID, err := uuid.Parse(e.ProjectID.ValueString())
		if err != nil {
			diags.AddError("Invalid project_entitlements.project_id", err.Error())
			return nil, diags
		}
		groupType := memberentitlementmanagement.GroupType(e.GroupType.ValueString())
		pe := memberentitlementmanagement.ProjectEntitlement{
			ProjectRef: &memberentitlementmanagement.ProjectRef{Id: &projectID},
			Group:      &memberentitlementmanagement.Group{GroupType: &groupType},
		}
		if userEntitlementIsKnown(e.TeamIDs) {
			refs := []memberentitlementmanagement.TeamRef{}
			for _, v := range e.TeamIDs.Elements() {
				s, ok := v.(types.String)
				if !ok {
					continue
				}
				teamID, err := uuid.Parse(s.ValueString())
				if err != nil {
					diags.AddError("Invalid project_entitlements.team_ids", err.Error())
					return nil, diags
				}
				refs = append(refs, memberentitlementmanagement.TeamRef{Id: &teamID})
			}
			pe.TeamRefs = &refs
		}
		out = append(out, pe)
	}
	return out, diags
}

// userEntitlementAccessLevelValue is the value of the replace /accessLevel
// patch operation.
type userEntitlementAccessLevelValue struct {
	AccountLicenseType string `json:"accountLicenseType"`
	LicensingSource    string `json:"licensingSource"`
	MsdnLicenseType    string `json:"msdnLicenseType,omitempty"`
}

// userEntitlementPatchOperations builds the patch document that moves the
// entitlement from state to the planned values. An empty result means nothing
// the API stores has changed.
func userEntitlementPatchOperations(ctx context.Context, state, plan *userEntitlementModel, want *memberentitlementmanagement.UserEntitlement) ([]webapi.JsonPatchOperation, diag.Diagnostics) {
	var diags diag.Diagnostics
	ops := []webapi.JsonPatchOperation{}

	if want.AccessLevel != nil && userEntitlementAccessLevelChanged(state, plan) {
		value := userEntitlementAccessLevelValue{}
		if want.AccessLevel.AccountLicenseType != nil {
			value.AccountLicenseType = string(*want.AccessLevel.AccountLicenseType)
		}
		if want.AccessLevel.LicensingSource != nil {
			value.LicensingSource = string(*want.AccessLevel.LicensingSource)
		}
		if want.AccessLevel.MsdnLicenseType != nil {
			value.MsdnLicenseType = string(*want.AccessLevel.MsdnLicenseType)
		}
		ops = append(ops, webapi.JsonPatchOperation{
			Op:    &webapi.OperationValues.Replace,
			Path:  converter.String("/accessLevel"),
			Value: value,
		})
	}

	if want.ProjectEntitlements != nil {
		var stateProjects []userEntitlementProjectModel
		if userEntitlementIsKnown(state.ProjectEntitlements) {
			diags.Append(state.ProjectEntitlements.ElementsAs(ctx, &stateProjects, false)...)
		}
		known := map[string]userEntitlementProjectModel{}
		for _, p := range stateProjects {
			known[strings.ToLower(p.ProjectID.ValueString())] = p
		}
		var planProjects []userEntitlementProjectModel
		diags.Append(plan.ProjectEntitlements.ElementsAs(ctx, &planProjects, false)...)
		if diags.HasError() {
			return nil, diags
		}
		for i, pe := range *want.ProjectEntitlements {
			prior, exists := known[strings.ToLower(planProjects[i].ProjectID.ValueString())]
			if exists && userEntitlementProjectUnchanged(prior, planProjects[i]) {
				continue
			}
			ops = append(ops, webapi.JsonPatchOperation{
				Op:    &webapi.OperationValues.Add,
				Path:  converter.String("/projectEntitlements"),
				Value: pe,
			})
		}
	}
	return ops, diags
}

func userEntitlementAccessLevelChanged(state, plan *userEntitlementModel) bool {
	if !userEntitlementLicenseTypeEquivalent(plan.AccountLicenseType.ValueString(), state.AccountLicenseType.ValueString()) {
		return true
	}
	if !strings.EqualFold(plan.LicensingSource.ValueString(), state.LicensingSource.ValueString()) {
		return true
	}
	return userEntitlementIsKnown(plan.MsdnLicenseType) &&
		!strings.EqualFold(plan.MsdnLicenseType.ValueString(), state.MsdnLicenseType.ValueString())
}

func userEntitlementProjectUnchanged(prior, planned userEntitlementProjectModel) bool {
	if prior.GroupType.ValueString() != planned.GroupType.ValueString() {
		return false
	}
	if !userEntitlementIsKnown(planned.TeamIDs) {
		return true
	}
	return prior.TeamIDs.Equal(planned.TeamIDs)
}
