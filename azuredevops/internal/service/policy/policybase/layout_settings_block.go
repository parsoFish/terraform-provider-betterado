package policybase

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
)

const (
	attrSettings = "settings"
	attrScope    = "scope"
)

// MatchTypes are the scope match kinds the service accepts.
var MatchTypes = []string{"Exact", "Prefix", "DefaultBranch"}

// ScopeText describes the data source's scope list and its attributes. All
// empty leaves them undescribed.
type ScopeText struct {
	Scope         string
	RepositoryID  string
	RepositoryRef string
	MatchType     string
}

// SettingsBlock is the layout of a branch policy: one `settings` block that
// holds the type's fields and a `scope` block of repository and branch
// matches.
type SettingsBlock struct {
	// SettingsValidators are the validators of the settings block; nil is
	// required, exactly one.
	SettingsValidators []validator.List
	// ScopeValidators are the validators of the scope block; nil is none.
	ScopeValidators []validator.List
	// NoMatchTypeDefault leaves match_type without its default of Exact.
	NoMatchTypeDefault bool
	// CountError builds the diagnostic for a settings block count other than
	// one; nil is an error on the settings attribute.
	CountError func(count int) diag.Diagnostic
	// DataSettings describes the data source's settings attribute; DataScope
	// its scope.
	DataSettings string
	DataScope    ScopeText
}

// ScopeModel is one scope entry of a branch policy.
type ScopeModel struct {
	RepositoryID  types.String `tfsdk:"repository_id"`
	RepositoryRef types.String `tfsdk:"repository_ref"`
	MatchType     types.String `tfsdk:"match_type"`
}

// ScopeAttrTypes are the attribute types of a ScopeModel.
func ScopeAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"repository_id":  types.StringType,
		"repository_ref": types.StringType,
		"match_type":     types.StringType,
	}
}

func (b SettingsBlock) settingsValidators() []validator.List {
	if b.SettingsValidators != nil {
		return b.SettingsValidators
	}
	return []validator.List{listvalidator.IsRequired(), listvalidator.SizeBetween(1, 1)}
}

func (b SettingsBlock) scopeBlock() rschema.ListNestedBlock {
	matchType := rschema.StringAttribute{
		Optional:   true,
		Computed:   true,
		Validators: []validator.String{stringvalidator.OneOf(MatchTypes...)},
	}
	if !b.NoMatchTypeDefault {
		matchType.Default = StaticString("Exact")
	}
	return rschema.ListNestedBlock{
		Validators: b.ScopeValidators,
		NestedObject: rschema.NestedBlockObject{
			Attributes: map[string]rschema.Attribute{
				"repository_id":  rschema.StringAttribute{Optional: true, Computed: true},
				"repository_ref": rschema.StringAttribute{Optional: true, Computed: true},
				"match_type":     matchType,
			},
		},
	}
}

func (b SettingsBlock) resourceParts(s Spec) (map[string]rschema.Attribute, map[string]rschema.Block) {
	return nil, map[string]rschema.Block{
		attrSettings: rschema.ListNestedBlock{
			Validators: b.settingsValidators(),
			NestedObject: rschema.NestedBlockObject{
				Attributes: s.fieldAttributes(),
				Blocks:     map[string]rschema.Block{attrScope: b.scopeBlock()},
			},
		},
	}
}

func (b SettingsBlock) dataParts(s Spec) map[string]dschema.Attribute {
	t := b.DataScope
	nested := s.fieldDataAttributes()
	nested[attrScope] = dschema.ListNestedAttribute{
		Computed:    true,
		Description: t.Scope,
		NestedObject: dschema.NestedAttributeObject{
			Attributes: map[string]dschema.Attribute{
				"repository_id":  dschema.StringAttribute{Computed: true, Description: t.RepositoryID},
				"repository_ref": dschema.StringAttribute{Computed: true, Description: t.RepositoryRef},
				"match_type":     dschema.StringAttribute{Computed: true, Description: t.MatchType},
			},
		},
	}
	return map[string]dschema.Attribute{
		attrSettings: dschema.ListNestedAttribute{
			Computed:     true,
			Description:  b.DataSettings,
			NestedObject: dschema.NestedAttributeObject{Attributes: nested},
		},
	}
}

func (b SettingsBlock) settingsObjectType(s Spec) types.ObjectType {
	attrTypes := s.fieldTypes()
	attrTypes[attrScope] = types.ListType{ElemType: types.ObjectType{AttrTypes: ScopeAttrTypes()}}
	return types.ObjectType{AttrTypes: attrTypes}
}

func (b SettingsBlock) expandSettings(ctx context.Context, s Spec, in Values) (map[string]any, diag.Diagnostics) {
	var diags diag.Diagnostics
	var blocks []types.Object
	diags.Append(in.List(attrSettings).ElementsAs(ctx, &blocks, false)...)
	if diags.HasError() {
		return nil, diags
	}
	if len(blocks) != 1 {
		if b.CountError != nil {
			diags.Append(b.CountError(len(blocks)))
		} else {
			diags.AddAttributeError(path.Root(attrSettings), "Invalid settings",
				fmt.Sprintf("exactly one settings block is required, got %d", len(blocks)))
		}
		return nil, diags
	}
	container := Values(blocks[0].Attributes())

	scopes, d := ExpandScopes(ctx, container.List(attrScope))
	diags.Append(d...)
	if diags.HasError() {
		return nil, diags
	}
	settings := map[string]any{}
	diags.Append(s.expandFields(ctx, container, settings)...)
	if diags.HasError() {
		return nil, diags
	}
	settings[attrScope] = scopes
	return settings, diags
}

func (b SettingsBlock) flattenSettings(ctx context.Context, s Spec, pc *policy.PolicyConfiguration, raw map[string]any, out Values) diag.Diagnostics {
	var diags diag.Diagnostics
	scopeList, d := FlattenScopes(ctx, raw)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	fields, d := s.flattenFields(ctx, pc, raw)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	fields[attrScope] = scopeList

	objType := b.settingsObjectType(s)
	obj, d := types.ObjectValue(objType.AttrTypes, fields)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}
	list, d := types.ListValue(objType, []attr.Value{obj})
	diags.Append(d...)
	out[attrSettings] = list
	return diags
}

// ExpandScopes converts a list of ScopeModel into the API representation of
// the policy settings' scope.
func ExpandScopes(ctx context.Context, scopeList types.List) ([]map[string]interface{}, diag.Diagnostics) {
	var diags diag.Diagnostics
	var scopes []ScopeModel
	diags.Append(scopeList.ElementsAs(ctx, &scopes, false)...)
	if diags.HasError() {
		return nil, diags
	}

	result := make([]map[string]interface{}, len(scopes))
	for i, sc := range scopes {
		entry := map[string]interface{}{}
		repoID := sc.RepositoryID.ValueString()
		repoRef := sc.RepositoryRef.ValueString()
		matchType := sc.MatchType.ValueString()

		entry["repositoryId"] = nilIfEmpty(repoID)
		entry["refName"] = nilIfEmpty(repoRef)
		entry["matchKind"] = nilIfEmpty(matchType)

		if strings.EqualFold(matchType, "DefaultBranch") && (repoID != "" || repoRef != "") {
			diags.AddError("Invalid scope configuration",
				"neither 'repository_id' nor 'repository_ref' can be set when 'match_type=DefaultBranch'")
			return nil, diags
		}
		result[i] = entry
	}
	return result, diags
}

func nilIfEmpty(s string) interface{} {
	if s == "" {
		return nil
	}
	return s
}

// FlattenScopes converts the raw policy settings into a list of ScopeModel.
func FlattenScopes(ctx context.Context, raw map[string]interface{}) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	elemType := types.ObjectType{AttrTypes: ScopeAttrTypes()}

	scopesSlice, ok := raw[attrScope].([]interface{})
	if !ok {
		emptyList, d := types.ListValueFrom(ctx, elemType, []ScopeModel{})
		diags.Append(d...)
		return emptyList, diags
	}

	models := make([]ScopeModel, len(scopesSlice))
	for i, s := range scopesSlice {
		sm, ok := s.(map[string]interface{})
		if !ok {
			diags.AddError("Unexpected policy scope entry",
				fmt.Sprintf("the service returned scope entry %d as %T, expected a JSON object", i, s))
			return types.ListNull(elemType), diags
		}
		models[i] = ScopeModel{
			RepositoryID:  types.StringValue(scopeString(sm["repositoryId"])),
			RepositoryRef: types.StringValue(scopeString(sm["refName"])),
			MatchType:     types.StringValue(scopeString(sm["matchKind"])),
		}
	}

	listVal, d := types.ListValueFrom(ctx, elemType, models)
	diags.Append(d...)
	return listVal, diags
}

func scopeString(v interface{}) string {
	if v == nil {
		return ""
	}
	return fmt.Sprintf("%v", v)
}
