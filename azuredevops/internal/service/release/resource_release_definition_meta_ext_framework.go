package release

// resource_release_definition_meta_ext_framework.go — schema, expand and flatten helpers for the
// top-level attributes of betterado_release_definition added on top of the base resource: the
// per-save comment, the disabled flag, the definition-level property bag, the delete options and
// the attributes the service computes (who and when created and last modified the definition, its
// source, its soft-delete flag, its last release, and the badge url of each stage).

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// releaseDefinitionIdentityAttrTypes is the attribute set of created_by and modified_by.
var releaseDefinitionIdentityAttrTypes = map[string]attr.Type{
	"id":           types.StringType,
	"display_name": types.StringType,
	"unique_name":  types.StringType,
}

// releaseDefinitionIdentityAttribute is a computed identity reference (created_by, modified_by).
func releaseDefinitionIdentityAttribute(description string, stable bool) schema.Attribute {
	a := schema.SingleNestedAttribute{
		Computed:            true,
		MarkdownDescription: description,
		Attributes: map[string]schema.Attribute{
			"id":           schema.StringAttribute{Computed: true, MarkdownDescription: "Id of the identity."},
			"display_name": schema.StringAttribute{Computed: true, MarkdownDescription: "Display name of the identity."},
			"unique_name":  schema.StringAttribute{Computed: true, MarkdownDescription: "Unique name (sign-in name) of the identity."},
		},
	}
	if stable {
		a.PlanModifiers = []planmodifier.Object{objectplanmodifier.UseStateForUnknown()}
	}
	return a
}

// releaseDefinitionMetaAttributes returns the top-level attributes added on top of the base schema.
func releaseDefinitionMetaAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"comment": schema.StringAttribute{
			Optional:   true,
			Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			MarkdownDescription: "Comment recorded with the revision each save of the definition creates. Unset when the last save carried none. " +
				"A save that changes something while this is unset records no comment.",
		},
		"is_disabled": schema.BoolAttribute{
			Optional:            true,
			Computed:            true,
			Default:             staticBool(false),
			MarkdownDescription: "Whether the definition is disabled: a disabled definition cannot create releases. Defaults to `false`.",
		},
		"force_delete": schema.BoolAttribute{
			Optional: true,
			MarkdownDescription: "Whether destroying the definition cancels its in-progress release deployments and proceeds. " +
				"Without it a definition with a deployment in progress cannot be destroyed. Never read back from the service. " +
				"When `comment` is set it is recorded as the comment of the deletion.",
		},
		"properties": schema.MapAttribute{
			Optional:    true,
			Computed:    true,
			ElementType: types.StringType,
			PlanModifiers: []planmodifier.Map{
				useStateForUnknownMapModifier(),
			},
			MarkdownDescription: "Definition-level properties as key/value string pairs (the service stores every value as a string). " +
				"Properties are additive: a save never removes a property, so removing a key from the configuration stops managing it " +
				"and leaves it on the definition. When set, only the configured keys are read back.",
		},
		"created_by": releaseDefinitionIdentityAttribute("The identity that created the definition.", true),
		"created_on": schema.StringAttribute{
			Computed:            true,
			PlanModifiers:       []planmodifier.String{useStateForUnknown()},
			MarkdownDescription: "When the definition was created (RFC 3339).",
		},
		"modified_by": releaseDefinitionIdentityAttribute("The identity that last modified the definition.", false),
		"modified_on": schema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "When the definition was last modified (RFC 3339).",
		},
		"is_deleted": schema.BoolAttribute{
			Computed:            true,
			PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			MarkdownDescription: "Whether the definition is soft-deleted.",
		},
		"last_release_id": schema.Int64Attribute{
			Computed:            true,
			MarkdownDescription: "Id of the most recent release created from the definition. Null while it has none.",
		},
		"source": schema.StringAttribute{
			Computed:            true,
			PlanModifiers:       []planmodifier.String{useStateForUnknown()},
			MarkdownDescription: "How the definition was created: `restApi`, `userInterface`, `ibiza` or `portalExtensionApi`.",
		},
	}
}

// releaseDefinitionStageBadgeURLAttribute is stages[].badge_url.
func releaseDefinitionStageBadgeURLAttribute() schema.Attribute {
	return schema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "Url of the stage's status badge, shown in the portal when `environment_options.badge_enabled` is set.",
	}
}

// releaseDefinitionProjectSettingsStatusValidators rejects the one value of
// environment_options.publish_deployment_status_to_devops_project_settings that cannot work: the
// service has no such option, so `true` is neither sent nor read back.
func releaseDefinitionProjectSettingsStatusValidators() []validator.Bool {
	return []validator.Bool{releaseDefinitionRejectTrueValidator{}}
}

// releaseDefinitionRejectTrueValidator rejects `true` for an attribute whose option the service does not have.
type releaseDefinitionRejectTrueValidator struct{}

func (releaseDefinitionRejectTrueValidator) Description(_ context.Context) string {
	return "must not be true: the service has no such option"
}

func (v releaseDefinitionRejectTrueValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (releaseDefinitionRejectTrueValidator) ValidateBool(_ context.Context, req validator.BoolRequest, resp *validator.BoolResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() || !req.ConfigValue.ValueBool() {
		return
	}
	resp.Diagnostics.AddAttributeError(req.Path, "Unsupported option",
		"The service has no option to publish deployment status to the project settings page: Azure DevOps stores nothing for it, "+
			"so `true` would never take effect and would plan a change on every run. Use `publish_deployment_status` to publish the status to the build.")
}

// releaseDefinitionApplyMeta writes the top-level attributes this file owns onto the definition to save.
func releaseDefinitionApplyMeta(ctx context.Context, model *releaseDefinitionModel, def *releaseapi.ReleaseDefinition) error {
	if !model.Comment.IsNull() && !model.Comment.IsUnknown() && model.Comment.ValueString() != "" {
		def.Comment = converter.String(model.Comment.ValueString())
	}
	if !model.IsDisabled.IsNull() && !model.IsDisabled.IsUnknown() {
		def.IsDisabled = converter.Bool(model.IsDisabled.ValueBool())
	}
	if !model.Properties.IsNull() && !model.Properties.IsUnknown() {
		var props map[string]string
		if d := model.Properties.ElementsAs(ctx, &props, false); d.HasError() {
			return fmt.Errorf("decoding properties: %s", d)
		}
		if len(props) > 0 {
			wrapped := make(map[string]interface{}, len(props))
			for k, v := range props {
				wrapped[k] = map[string]interface{}{"$type": "System.String", "$value": v}
			}
			def.Properties = wrapped
		}
	}
	return nil
}

// releaseDefinitionFlattenMeta writes the top-level attributes this file owns from a definition read from the service.
func releaseDefinitionFlattenMeta(ctx context.Context, def *releaseapi.ReleaseDefinition, model *releaseDefinitionModel) diag.Diagnostics {
	var diags diag.Diagnostics

	model.Comment = types.StringNull()
	if def.Comment != nil && *def.Comment != "" {
		model.Comment = types.StringValue(*def.Comment)
	}
	model.IsDisabled = types.BoolValue(converter.ToBool(def.IsDisabled, false))
	model.IsDeleted = types.BoolValue(converter.ToBool(def.IsDeleted, false))
	model.Source = types.StringNull()
	if def.Source != nil {
		model.Source = types.StringValue(string(*def.Source))
	}
	model.CreatedOn = releaseDefinitionTimeValue(def.CreatedOn)
	model.ModifiedOn = releaseDefinitionTimeValue(def.ModifiedOn)

	var d diag.Diagnostics
	model.CreatedBy, d = releaseDefinitionIdentityValue(def.CreatedBy)
	diags.Append(d...)
	model.ModifiedBy, d = releaseDefinitionIdentityValue(def.ModifiedBy)
	diags.Append(d...)

	model.LastReleaseID = types.Int64Null()
	if def.LastRelease != nil && def.LastRelease.Id != nil {
		model.LastReleaseID = types.Int64Value(int64(*def.LastRelease.Id))
	}

	model.Properties, d = releaseDefinitionFlattenProperties(ctx, def.Properties, model.Properties)
	diags.Append(d...)
	return diags
}

// releaseDefinitionTimeValue maps a service timestamp; null when absent.
func releaseDefinitionTimeValue(t *azuredevops.Time) types.String {
	if t == nil {
		return types.StringNull()
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339Nano))
}

// releaseDefinitionIdentityValue maps an identity reference; null when absent.
func releaseDefinitionIdentityValue(id *webapi.IdentityRef) (types.Object, diag.Diagnostics) {
	if id == nil {
		return types.ObjectNull(releaseDefinitionIdentityAttrTypes), nil
	}
	str := func(v *string) types.String {
		if v == nil {
			return types.StringNull()
		}
		return types.StringValue(*v)
	}
	return types.ObjectValue(releaseDefinitionIdentityAttrTypes, map[string]attr.Value{
		"id":           str(id.Id),
		"display_name": str(id.DisplayName),
		"unique_name":  str(id.UniqueName),
	})
}

// releaseDefinitionFlattenProperties maps the property bag of a definition. The service wraps each value as
// {"$type": ..., "$value": ...} and never removes a property on save, so when the configuration (the prior
// value) manages a set of keys only those are read back; otherwise every property is.
func releaseDefinitionFlattenProperties(_ context.Context, raw interface{}, prior types.Map) (types.Map, diag.Diagnostics) {
	managed := map[string]bool{}
	restrict := !prior.IsNull() && !prior.IsUnknown()
	if restrict {
		for k := range prior.Elements() {
			managed[k] = true
		}
	}
	elems := map[string]attr.Value{}
	if props, ok := raw.(map[string]interface{}); ok {
		for k, v := range props {
			if restrict && !managed[k] {
				continue
			}
			switch cv := v.(type) {
			case string:
				elems[k] = types.StringValue(cv)
			case map[string]interface{}:
				if val, ok := cv["$value"]; ok {
					elems[k] = types.StringValue(fmt.Sprintf("%v", val))
				} else {
					elems[k] = types.StringValue(fmt.Sprintf("%v", v))
				}
			default:
				elems[k] = types.StringValue(fmt.Sprintf("%v", v))
			}
		}
	}
	return types.MapValue(types.StringType, elems)
}

// releaseDefinitionDeleteArgs builds the arguments of the delete call: a force delete cancels in-progress
// deployments, and the comment of the definition is recorded with the deletion.
func releaseDefinitionDeleteArgs(model *releaseDefinitionModel, projectID string, defID int) releaseapi.DeleteReleaseDefinitionArgs {
	args := releaseapi.DeleteReleaseDefinitionArgs{Project: &projectID, DefinitionId: &defID}
	if !model.ForceDelete.IsNull() && !model.ForceDelete.IsUnknown() && model.ForceDelete.ValueBool() {
		args.ForceDelete = converter.Bool(true)
	}
	if !model.Comment.IsNull() && !model.Comment.IsUnknown() && model.Comment.ValueString() != "" {
		args.Comment = converter.String(model.Comment.ValueString())
	}
	return args
}

// releaseDefinitionTagSet maps a list of tag names to a set value.
func releaseDefinitionTagSet(tags []string) (types.Set, diag.Diagnostics) {
	elems := make([]attr.Value, 0, len(tags))
	for _, tag := range tags {
		elems = append(elems, types.StringValue(tag))
	}
	return types.SetValue(types.StringType, elems)
}

// releaseDefinitionReadTags reads the tags of a definition. The service does not put them on the definition itself:
// they live on their own route, and neither the create nor the save of a definition stores the tags it is sent.
func releaseDefinitionReadTags(ctx context.Context, rc releaseapi.Client, projectID string, defID int) ([]string, error) {
	tags, err := rc.GetDefinitionTags(ctx, releaseapi.GetDefinitionTagsArgs{Project: &projectID, DefinitionId: &defID})
	if err != nil {
		return nil, fmt.Errorf("reading tags of release definition (ID: %d): %w", defID, err)
	}
	if tags == nil {
		return []string{}, nil
	}
	return *tags, nil
}

// releaseDefinitionApplyTags makes the tags of the definition the configured ones and returns the tags the
// service holds afterwards. When the configuration manages no tags (null or unknown) nothing is written and the
// current tags are returned. Adding a tag the definition has and removing one it lacks are no-ops on the service,
// so a stale read of the current tags only costs a redundant call. The service answers every write with the
// definition's tag list, which is what the result is built from rather than a later read.
func releaseDefinitionApplyTags(ctx context.Context, rc releaseapi.Client, projectID string, defID int, configured types.Set) ([]string, error) {
	current, err := releaseDefinitionReadTags(ctx, rc, projectID, defID)
	if err != nil {
		return nil, err
	}
	if configured.IsNull() || configured.IsUnknown() {
		return current, nil
	}
	var desired []string
	if d := configured.ElementsAs(ctx, &desired, false); d.HasError() {
		return nil, fmt.Errorf("decoding tags: %s", d)
	}

	has := make(map[string]bool, len(current))
	for _, tag := range current {
		has[tag] = true
	}
	want := make(map[string]bool, len(desired))
	toAdd := make([]string, 0, len(desired))
	for _, tag := range desired {
		want[tag] = true
		if !has[tag] {
			toAdd = append(toAdd, tag)
		}
	}

	result := current
	if len(toAdd) > 0 {
		added, err := rc.AddDefinitionTags(ctx, releaseapi.AddDefinitionTagsArgs{Project: &projectID, DefinitionId: &defID, Tags: &toAdd})
		if err != nil {
			return nil, fmt.Errorf("adding tags to release definition (ID: %d): %w", defID, err)
		}
		if added != nil {
			result = *added
		}
	}
	for _, tag := range current {
		if want[tag] {
			continue
		}
		tag := tag
		remaining, err := rc.DeleteDefinitionTag(ctx, releaseapi.DeleteDefinitionTagArgs{Project: &projectID, DefinitionId: &defID, Tag: &tag})
		if err != nil {
			return nil, fmt.Errorf("removing tag %q from release definition (ID: %d): %w", tag, defID, err)
		}
		if remaining != nil {
			result = *remaining
		}
	}
	return result, nil
}

// syncTags writes the configured tags (none when configured is null or unknown) and sets model.Tags to the tags the
// service holds. On a read the configured value is null, so the model simply takes what the service holds.
func (r *releaseDefinitionFrameworkResource) syncTags(ctx context.Context, projectID string, defID int, model *releaseDefinitionModel, configured types.Set) diag.Diagnostics {
	var diags diag.Diagnostics
	tags, err := releaseDefinitionApplyTags(ctx, r.client.ReleaseClient, projectID, defID, configured)
	if err != nil {
		diags.AddError("Tags error", err.Error())
		return diags
	}
	set, d := releaseDefinitionTagSet(tags)
	diags.Append(d...)
	if !diags.HasError() {
		model.Tags = set
	}
	return diags
}

// releaseDefinitionEnsureDisabled saves a just-created definition once more when it is to be disabled: the service
// ignores isDisabled on create and honours it on a save. It returns the definition as the service answered last.
func releaseDefinitionEnsureDisabled(ctx context.Context, rc releaseapi.Client, def *releaseapi.ReleaseDefinition, projectID string, created *releaseapi.ReleaseDefinition) (*releaseapi.ReleaseDefinition, error) {
	if def.IsDisabled == nil || !*def.IsDisabled || converter.ToBool(created.IsDisabled, false) {
		return created, nil
	}
	if created.Id == nil {
		return nil, fmt.Errorf("the service returned no id for the created definition")
	}
	def.Id = created.Id
	def.Revision = created.Revision
	return retryOnStaleRevision(ctx, rc, def, projectID, *created.Id)
}
