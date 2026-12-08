package taskagent

import (
	"context"
	"regexp"
	"sort"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/taskagent/validate"
	uuidvalidate "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// environmentExpandResources asks GetEnvironmentById to include the resource references.
var environmentExpandResources = taskagent.EnvironmentExpandsValues.ResourceReferences

// environmentProjectIDPattern matches a project id (a UUID).
var environmentProjectIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// environmentNonBlankPattern matches a string with at least one non-whitespace character.
var environmentNonBlankPattern = regexp.MustCompile(`\S`)

// environmentProjectIDValidator rejects a project_id that is not a UUID.
func environmentProjectIDValidator() validator.String {
	return uuidvalidate.UUIDStringCanonical()
}

// environmentNonBlankValidator rejects an empty or whitespace-only string.
func environmentNonBlankValidator() validator.String {
	return stringvalidator.RegexMatches(environmentNonBlankPattern, "must not be empty or only whitespace")
}

// environmentNameValidator applies the Azure DevOps environment-name rules (validate.EnvironmentName).
type environmentNameValidator struct{}

func (environmentNameValidator) Description(_ context.Context) string {
	return "must be 1-127 characters and not contain any of , \" / \\ [ ] : | < > + = ; ? *"
}

func (v environmentNameValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (environmentNameValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	name := req.ConfigValue.ValueString()
	if name == "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid environment name", "The environment name must not be empty.")
		return
	}
	_, errs := validate.EnvironmentName(name, req.Path.String())
	for _, err := range errs {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid environment name", err.Error())
	}
}

// environmentResourceAttrTypes is the object type of one entry of the computed `resources` list.
var environmentResourceAttrTypes = map[string]attr.Type{
	"id":   types.Int64Type,
	"name": types.StringType,
	"type": types.StringType,
	"tags": types.SetType{ElemType: types.StringType},
}

// environmentComputed carries the server-computed environment attributes shared by the
// resource and the data source.
type environmentComputed struct {
	CreatedBy      types.String
	CreatedOn      types.String
	LastModifiedBy types.String
	LastModifiedOn types.String
	Resources      types.List
}

// flattenEnvironmentComputed builds the computed attributes from an API environment.
func flattenEnvironmentComputed(env *taskagent.EnvironmentInstance) (environmentComputed, diag.Diagnostics) {
	resources, diags := flattenEnvironmentResources(env.Resources)
	return environmentComputed{
		CreatedBy:      flattenEnvironmentIdentity(env.CreatedBy),
		CreatedOn:      flattenEnvironmentTime(env.CreatedOn),
		LastModifiedBy: flattenEnvironmentIdentity(env.LastModifiedBy),
		LastModifiedOn: flattenEnvironmentTime(env.LastModifiedOn),
		Resources:      resources,
	}, diags
}

// flattenEnvironmentIdentity returns the display name of the identity, or "" when the API sent none.
func flattenEnvironmentIdentity(ref *webapi.IdentityRef) types.String {
	if ref == nil || ref.DisplayName == nil {
		return types.StringValue("")
	}
	return types.StringValue(*ref.DisplayName)
}

// flattenEnvironmentTime returns the timestamp as RFC 3339 in UTC, or "" when the API sent none.
func flattenEnvironmentTime(t *azuredevops.Time) types.String {
	if t == nil || t.Time.IsZero() {
		return types.StringValue("")
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339Nano))
}

// flattenEnvironmentResources converts the resource references registered in the environment,
// ordered by id so the list is stable between reads.
func flattenEnvironmentResources(refs *[]taskagent.EnvironmentResourceReference) (types.List, diag.Diagnostics) {
	objType := types.ObjectType{AttrTypes: environmentResourceAttrTypes}
	if refs == nil || len(*refs) == 0 {
		return types.ListValueMust(objType, []attr.Value{}), nil
	}

	sorted := make([]taskagent.EnvironmentResourceReference, len(*refs))
	copy(sorted, *refs)
	sort.SliceStable(sorted, func(i, j int) bool { return intOrZero(sorted[i].Id) < intOrZero(sorted[j].Id) })

	var diags diag.Diagnostics
	elems := make([]attr.Value, 0, len(sorted))
	for _, ref := range sorted {
		tags := []attr.Value{}
		if ref.Tags != nil {
			for _, tag := range *ref.Tags {
				tags = append(tags, types.StringValue(tag))
			}
		}
		tagSet, d := types.SetValue(types.StringType, tags)
		diags.Append(d...)

		resType := ""
		if ref.Type != nil {
			resType = string(*ref.Type)
		}
		name := ""
		if ref.Name != nil {
			name = *ref.Name
		}
		obj, d := types.ObjectValue(environmentResourceAttrTypes, map[string]attr.Value{
			"id":   types.Int64Value(int64(intOrZero(ref.Id))),
			"name": types.StringValue(name),
			"type": types.StringValue(resType),
			"tags": tagSet,
		})
		diags.Append(d...)
		elems = append(elems, obj)
	}
	if diags.HasError() {
		return types.ListNull(objType), diags
	}
	list, d := types.ListValue(objType, elems)
	diags.Append(d...)
	return list, diags
}

func intOrZero(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}
