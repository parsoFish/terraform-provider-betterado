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

const servicePrincipalEntitlementSubjectKind = "servicePrincipal"

// servicePrincipalEntitlementMsdnLicenseTypes lists the values the API accepts
// for msdn_license_type.
func servicePrincipalEntitlementMsdnLicenseTypes() []string {
	v := licensing.MsdnLicenseTypeValues
	return []string{
		string(v.None), string(v.Eligible), string(v.Professional), string(v.Platforms),
		string(v.TestProfessional), string(v.Premium), string(v.Ultimate), string(v.Enterprise),
	}
}

// servicePrincipalEntitlementGroupTypes lists the project group types the API
// reports in a project entitlement.
func servicePrincipalEntitlementGroupTypes() []string {
	v := memberentitlementmanagement.GroupTypeValues
	return []string{
		string(v.ProjectStakeholder), string(v.ProjectReader), string(v.ProjectContributor),
		string(v.ProjectAdministrator), string(v.Custom),
	}
}

func servicePrincipalEntitlementMsdnType(value string) (*licensing.MsdnLicenseType, error) {
	for _, candidate := range servicePrincipalEntitlementMsdnLicenseTypes() {
		if strings.EqualFold(candidate, value) {
			t := licensing.MsdnLicenseType(candidate)
			return &t, nil
		}
	}
	return nil, fmt.Errorf("unable to match given MsdnLicenseType: %s", value)
}

// expandServicePrincipalEntitlementFramework builds the API object for a plan.
// Unknown and null optional values are left out so the service applies its own.
func expandServicePrincipalEntitlementFramework(ctx context.Context, model *servicePrincipalEntitlementModel) (*memberentitlementmanagement.ServicePrincipalEntitlement, diag.Diagnostics) {
	var diags diag.Diagnostics

	accountLicenseType := string(licensing.AccountLicenseTypeValues.Express)
	if servicePrincipalEntitlementIsKnown(model.AccountLicenseType) && model.AccountLicenseType.ValueString() != "" {
		accountLicenseType = model.AccountLicenseType.ValueString()
	}
	licensingSource := string(licensing.LicensingSourceValues.Account)
	if servicePrincipalEntitlementIsKnown(model.LicensingSource) && model.LicensingSource.ValueString() != "" {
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
	if servicePrincipalEntitlementIsKnown(model.MsdnLicenseType) {
		msdn, err := servicePrincipalEntitlementMsdnType(model.MsdnLicenseType.ValueString())
		if err != nil {
			diags.AddError("Invalid msdn_license_type", err.Error())
			return nil, diags
		}
		accessLevel.MsdnLicenseType = msdn
	}

	sp := &graph.GraphServicePrincipal{
		OriginId:    converter.String(model.OriginID.ValueString()),
		SubjectKind: converter.String(servicePrincipalEntitlementSubjectKind),
	}
	if servicePrincipalEntitlementIsKnown(model.Origin) && model.Origin.ValueString() != "" {
		sp.Origin = converter.String(model.Origin.ValueString())
	}

	projects, projectDiags := expandServicePrincipalEntitlementProjects(ctx, model)
	diags.Append(projectDiags...)
	if diags.HasError() {
		return nil, diags
	}

	spe := &memberentitlementmanagement.ServicePrincipalEntitlement{
		AccessLevel:      accessLevel,
		ServicePrincipal: sp,
	}
	if len(projects) > 0 {
		spe.ProjectEntitlements = &projects
	}
	return spe, diags
}

func expandServicePrincipalEntitlementProjects(ctx context.Context, model *servicePrincipalEntitlementModel) ([]memberentitlementmanagement.ProjectEntitlement, diag.Diagnostics) {
	var diags diag.Diagnostics
	if !servicePrincipalEntitlementIsKnown(model.ProjectEntitlements) {
		return nil, diags
	}
	var elems []servicePrincipalEntitlementProjectModel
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
		if servicePrincipalEntitlementIsKnown(e.TeamIDs) {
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

// servicePrincipalEntitlementAccessLevelValue is the value of the
// replace /accessLevel patch operation.
type servicePrincipalEntitlementAccessLevelValue struct {
	AccountLicenseType string `json:"accountLicenseType"`
	LicensingSource    string `json:"licensingSource"`
	MsdnLicenseType    string `json:"msdnLicenseType,omitempty"`
}

// servicePrincipalEntitlementPatchOperations builds the patch document that
// moves the entitlement from state to the planned values. An empty result
// means nothing the API stores has changed.
func servicePrincipalEntitlementPatchOperations(ctx context.Context, state, plan *servicePrincipalEntitlementModel, want *memberentitlementmanagement.ServicePrincipalEntitlement) ([]webapi.JsonPatchOperation, diag.Diagnostics) {
	var diags diag.Diagnostics
	ops := []webapi.JsonPatchOperation{}

	if want.AccessLevel != nil && servicePrincipalEntitlementAccessLevelChanged(state, plan) {
		value := servicePrincipalEntitlementAccessLevelValue{}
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
		var stateProjects []servicePrincipalEntitlementProjectModel
		if servicePrincipalEntitlementIsKnown(state.ProjectEntitlements) {
			diags.Append(state.ProjectEntitlements.ElementsAs(ctx, &stateProjects, false)...)
		}
		known := map[string]servicePrincipalEntitlementProjectModel{}
		for _, p := range stateProjects {
			known[strings.ToLower(p.ProjectID.ValueString())] = p
		}
		var planProjects []servicePrincipalEntitlementProjectModel
		diags.Append(plan.ProjectEntitlements.ElementsAs(ctx, &planProjects, false)...)
		if diags.HasError() {
			return nil, diags
		}
		for i, pe := range *want.ProjectEntitlements {
			prior, exists := known[strings.ToLower(planProjects[i].ProjectID.ValueString())]
			if exists && servicePrincipalEntitlementProjectUnchanged(prior, planProjects[i]) {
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

func servicePrincipalEntitlementAccessLevelChanged(state, plan *servicePrincipalEntitlementModel) bool {
	if !servicePrincipalEntitlementLicenseTypeEquivalent(plan.AccountLicenseType.ValueString(), state.AccountLicenseType.ValueString()) {
		return true
	}
	if !strings.EqualFold(plan.LicensingSource.ValueString(), state.LicensingSource.ValueString()) {
		return true
	}
	return servicePrincipalEntitlementIsKnown(plan.MsdnLicenseType) &&
		!strings.EqualFold(plan.MsdnLicenseType.ValueString(), state.MsdnLicenseType.ValueString())
}

func servicePrincipalEntitlementProjectUnchanged(prior, planned servicePrincipalEntitlementProjectModel) bool {
	if prior.GroupType.ValueString() != planned.GroupType.ValueString() {
		return false
	}
	if !servicePrincipalEntitlementIsKnown(planned.TeamIDs) {
		return true
	}
	return prior.TeamIDs.Equal(planned.TeamIDs)
}
