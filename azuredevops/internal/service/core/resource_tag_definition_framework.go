package core

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/tagging"
)

// tagDefinitionUUIDPattern matches a canonical UUID.
var tagDefinitionUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*TagDefinitionResource)(nil)
	_ resource.ResourceWithConfigure   = (*TagDefinitionResource)(nil)
	_ resource.ResourceWithImportState = (*TagDefinitionResource)(nil)
)

// TagDefinitionResource is the terraform-plugin-framework implementation of
// betterado_tag_definition: a tag definition of the Tagging service, scoped to a project.
type TagDefinitionResource struct {
	client *client.AggregatedClient
	// settleCfg overrides defaultWriteSettle; the zero value means the default.
	settleCfg writeSettleConfig
}

// NewTagDefinitionResource returns a new resource.Resource.
func NewTagDefinitionResource() resource.Resource {
	return &TagDefinitionResource{}
}

// tagDefinitionModel is the Terraform state model for betterado_tag_definition.
type tagDefinitionModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	Name      types.String `tfsdk:"name"`
	Active    types.Bool   `tfsdk:"active"`
}

func (r *TagDefinitionResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_tag_definition"
}

func (r *TagDefinitionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a tag definition of the Azure DevOps Tagging service in the scope of a project: " +
			"the named labels that work items (and other taggable objects) of the project can carry.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The id of the tag definition.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The id of the project the tag definition is scoped to.",
				Validators:    []validator.String{validate.UUIDStringCanonical()},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the tag definition. Renaming updates the definition in place.",
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 400),
					stringvalidator.RegexMatches(regexp.MustCompile(`\S`), "must not be blank"),
				},
			},
			"active": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
				Description: "Whether the tag definition is active. Defaults to `true`; an inactive definition is kept but no longer offered.",
			},
		},
	}
}

func (r *TagDefinitionResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	r.client = agg
}

// tagDefinitionStateFromAPI builds the state from the tag definition the service
// answered with. The planned name and activity stand in for a field the answer omits.
func tagDefinitionStateFromAPI(projectID string, planned tagDefinitionModel, tag *adocore.WebApiTagDefinition) (tagDefinitionModel, error) {
	if tag == nil || tag.Id == nil {
		return tagDefinitionModel{}, fmt.Errorf("the service answered without a tag definition id")
	}
	state := tagDefinitionModel{
		ID:        types.StringValue(tag.Id.String()),
		ProjectID: types.StringValue(projectID),
		Name:      planned.Name,
		Active:    planned.Active,
	}
	if tag.Name != nil {
		state.Name = types.StringValue(*tag.Name)
	}
	if tag.Active != nil {
		state.Active = types.BoolValue(*tag.Active)
	}
	return state, nil
}

func (r *TagDefinitionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan tagDefinitionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	scope, err := uuid.Parse(plan.ProjectID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("parsing project_id", err.Error())
		return
	}

	created, err := r.client.TaggingClient.CreateTag(ctx, scope, plan.Name.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("creating tag definition", err.Error())
		return
	}
	if created == nil || created.Id == nil {
		resp.Diagnostics.AddError("creating tag definition", "the service answered without a tag definition id")
		return
	}

	// The service creates every definition active; a definition planned inactive is deactivated
	// straight away, and the answer to that write is what the state is built from.
	answer := created
	if !plan.Active.ValueBool() {
		inactive := false
		answer, err = r.client.TaggingClient.UpdateTag(ctx, scope, *created.Id, nil, &inactive)
		if err != nil {
			resp.Diagnostics.AddError("deactivating the new tag definition", err.Error())
			return
		}
		if answer != nil && answer.Id == nil {
			answer.Id = created.Id
		}
	}

	state, err := tagDefinitionStateFromAPI(scope.String(), plan, answer)
	if err != nil {
		resp.Diagnostics.AddError("creating tag definition", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	if err := r.settle(ctx, scope, state); err != nil {
		// The definition exists: the state stays, so that it is tainted rather than orphaned.
		resp.Diagnostics.AddError("creating tag definition", err.Error())
	}
}

func (r *TagDefinitionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state tagDefinitionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	scope, tagID, err := parseTagDefinitionIDs(state.ProjectID.ValueString(), state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("reading tag definition", err.Error())
		return
	}

	tag, err := findTagDefinition(ctx, r.client.TaggingClient, scope, tagID)
	if err != nil {
		resp.Diagnostics.AddError("reading tag definition", err.Error())
		return
	}
	if tag == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	if tag.Id == nil {
		tag.Id = &tagID
	}
	newState, err := tagDefinitionStateFromAPI(scope.String(), state, tag)
	if err != nil {
		resp.Diagnostics.AddError("reading tag definition", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
}

func (r *TagDefinitionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, prior tagDefinitionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	scope, tagID, err := parseTagDefinitionIDs(prior.ProjectID.ValueString(), prior.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("updating tag definition", err.Error())
		return
	}

	name, active := plan.Name.ValueString(), plan.Active.ValueBool()
	answer, err := r.client.TaggingClient.UpdateTag(ctx, scope, tagID, &name, &active)
	if err != nil {
		resp.Diagnostics.AddError("updating tag definition", err.Error())
		return
	}
	if answer != nil && answer.Id == nil {
		answer.Id = &tagID
	}
	state, err := tagDefinitionStateFromAPI(scope.String(), plan, answer)
	if err != nil {
		resp.Diagnostics.AddError("updating tag definition", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	if err := r.settle(ctx, scope, state); err != nil {
		resp.Diagnostics.AddError("updating tag definition", err.Error())
	}
}

func (r *TagDefinitionResource) settleConfig() writeSettleConfig {
	if r.settleCfg.timeout > 0 {
		return r.settleCfg
	}
	return defaultWriteSettle
}

// settle waits until the scope's tag list shows the definition as written.
func (r *TagDefinitionResource) settle(ctx context.Context, scope uuid.UUID, want tagDefinitionModel) error {
	tagID, err := uuid.Parse(want.ID.ValueString())
	if err != nil {
		return err
	}
	return settleAfterWrite(ctx, "the tag definition list", r.settleConfig(), func(ctx context.Context) (string, error) {
		listed, err := listedTagDefinition(ctx, r.client.TaggingClient, scope, tagID)
		if err != nil {
			return "", err
		}
		return tagDefinitionDifference(listed, want), nil
	})
}

// tagDefinitionDifference says how the listed definition differs from the written one;
// it is empty when they agree.
func tagDefinitionDifference(listed *adocore.WebApiTagDefinition, want tagDefinitionModel) string {
	switch {
	case listed == nil:
		return "the definition is not listed"
	case listed.Name == nil || *listed.Name != want.Name.ValueString():
		return fmt.Sprintf("name is %q, want %q", tagDefinitionStringOrNil(listed.Name), want.Name.ValueString())
	case listed.Active == nil || *listed.Active != want.Active.ValueBool():
		return fmt.Sprintf("active is %t, want %t", listed.Active != nil && *listed.Active, want.Active.ValueBool())
	}
	return ""
}

func (r *TagDefinitionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state tagDefinitionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	scope, tagID, err := parseTagDefinitionIDs(state.ProjectID.ValueString(), state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("deleting tag definition", err.Error())
		return
	}
	if err := r.client.TaggingClient.DeleteTag(ctx, scope, tagID); err != nil && !tagging.IsNotFound(err) {
		resp.Diagnostics.AddError("deleting tag definition", err.Error())
	}
}

// ImportState imports a tag definition by "<project_id>/<tag_definition_id>".
func (r *TagDefinitionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, tagID, ok := strings.Cut(req.ID, "/")
	if !ok || projectID == "" || tagID == "" {
		resp.Diagnostics.AddError("invalid import id", fmt.Sprintf("expected <project_id>/<tag_definition_id>, got %q", req.ID))
		return
	}
	if _, _, err := parseTagDefinitionIDs(projectID, tagID); err != nil {
		resp.Diagnostics.AddError("invalid import id", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), projectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), tagID)...)
}

// findTagDefinition reads one tag definition of the scope, or nil when it is gone.
//
// The scope's tag list is the read that can be trusted: a GET by id is served by
// replicas that keep answering with the definition as it was before a rename or
// a (de)activation for many seconds, and flap between old and new on successive
// calls. A definition the list does not show is looked up by id before it is
// called gone, in case the list itself is the lagging side.
func findTagDefinition(ctx context.Context, c tagging.Client, scope, tagID uuid.UUID) (*adocore.WebApiTagDefinition, error) {
	listed, err := listedTagDefinition(ctx, c, scope, tagID)
	if err != nil || listed != nil {
		return listed, err
	}
	tag, err := c.GetTag(ctx, scope, tagID)
	if err != nil {
		if tagging.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return tag, nil
}

// listedTagDefinition returns the definition as the scope's tag list shows it, or nil
// when the list does not show it.
func listedTagDefinition(ctx context.Context, c tagging.Client, scope, tagID uuid.UUID) (*adocore.WebApiTagDefinition, error) {
	tags, err := c.ListTags(ctx, scope, true)
	if err != nil {
		return nil, fmt.Errorf("listing tag definitions: %w", err)
	}
	for i := range tags {
		if tags[i].Id != nil && *tags[i].Id == tagID {
			return &tags[i], nil
		}
	}
	return nil, nil
}

func parseTagDefinitionIDs(projectID, tagID string) (uuid.UUID, uuid.UUID, error) {
	scope, err := uuid.Parse(projectID)
	if err != nil {
		return uuid.Nil, uuid.Nil, fmt.Errorf("parsing project_id %q: %w", projectID, err)
	}
	tag, err := uuid.Parse(tagID)
	if err != nil {
		return uuid.Nil, uuid.Nil, fmt.Errorf("parsing tag definition id %q: %w", tagID, err)
	}
	return scope, tag, nil
}

func tagDefinitionStringOrNil(s *string) string {
	if s == nil {
		return "<unset>"
	}
	return *s
}
