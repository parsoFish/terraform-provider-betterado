package graph

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	schemavalidator "github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Ensure interface compliance.
var (
	_ resource.Resource                = &ServicePrincipalResource{}
	_ resource.ResourceWithConfigure   = &ServicePrincipalResource{}
	_ resource.ResourceWithImportState = &ServicePrincipalResource{}
)

// ServicePrincipalResource is the terraform-plugin-framework resource for
// betterado_service_principal: it materialises an existing Microsoft Entra
// service principal into the Azure DevOps organization and disables it again
// on destroy. The organization must be backed by Microsoft Entra ID.
type ServicePrincipalResource struct {
	client *client.AggregatedClient
}

// NewServicePrincipalResource returns a new resource.Resource for betterado_service_principal.
func NewServicePrincipalResource() resource.Resource {
	return &ServicePrincipalResource{}
}

// servicePrincipalResourceModel maps the schema to Go types.
type servicePrincipalResourceModel struct {
	ID                 types.String `tfsdk:"id"`
	OriginID           types.String `tfsdk:"origin_id"`
	ServicePrincipalID types.String `tfsdk:"service_principal_id"`
	MemberOf           types.Set    `tfsdk:"member_of"`
	Descriptor         types.String `tfsdk:"descriptor"`
	DisplayName        types.String `tfsdk:"display_name"`
	Origin             types.String `tfsdk:"origin"`
	ApplicationID      types.String `tfsdk:"application_id"`
	SubjectKind        types.String `tfsdk:"subject_kind"`
	Domain             types.String `tfsdk:"domain"`
	PrincipalName      types.String `tfsdk:"principal_name"`
	MailAddress        types.String `tfsdk:"mail_address"`
	DirectoryAlias     types.String `tfsdk:"directory_alias"`
	IsDeletedInOrigin  types.Bool   `tfsdk:"is_deleted_in_origin"`
	MetaType           types.String `tfsdk:"meta_type"`
	LegacyDescriptor   types.String `tfsdk:"legacy_descriptor"`
}

func (r *ServicePrincipalResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_service_principal"
}

// servicePrincipalComputedString is a computed attribute that does not change
// when the resource is updated.
func servicePrincipalComputedString(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Computed:      true,
		Description:   description,
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

func (r *ServicePrincipalResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Microsoft Entra service principal in an Azure DevOps organization: creating it adds the service principal to the organization, destroying it disables it. Requires an organization backed by Microsoft Entra ID. The service principal is not given a license or an access level; use `betterado_service_principal_entitlement` for that.",
		Attributes: map[string]schema.Attribute{
			"id":         servicePrincipalComputedString("The descriptor of the service principal."),
			"descriptor": servicePrincipalComputedString("The descriptor of the service principal."),
			"origin_id": schema.StringAttribute{
				Required:      true,
				Description:   "The object id of the service principal in Microsoft Entra ID. Changing it creates a new service principal.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []schemavalidator.String{validate.UUIDString()},
			},
			"service_principal_id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The storage key (UUID) of the service principal inside the organization. Set it to choose the key when the service principal is added; otherwise the service assigns one. It is honoured only when the service principal is not yet in the organization. Changing it creates a new service principal.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplaceIfConfigured(),
				},
				Validators: []schemavalidator.String{validate.UUIDString()},
			},
			"member_of": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "The descriptors of the groups the service principal is a direct member of. Only the memberships listed here are managed: the service principal can belong to further groups without a difference being reported. Overlaps `betterado_group_membership`, which manages the other side of the same relationship.",
				Validators: []schemavalidator.Set{
					setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
				},
			},
			"display_name":    servicePrincipalComputedString("The display name of the service principal."),
			"origin":          servicePrincipalComputedString("The origin of the service principal (for example `aad`)."),
			"application_id":  servicePrincipalComputedString("The application (client) id of the service principal."),
			"subject_kind":    servicePrincipalComputedString("The kind of graph subject (for example `servicePrincipal`)."),
			"domain":          servicePrincipalComputedString("The container of origin of the service principal (the tenant id for Microsoft Entra ID)."),
			"principal_name":  servicePrincipalComputedString("The principal name of the service principal in its source provider."),
			"mail_address":    servicePrincipalComputedString("The mail address of record of the service principal."),
			"directory_alias": servicePrincipalComputedString("The short name of the service principal in its backing directory."),
			"is_deleted_in_origin": schema.BoolAttribute{
				Computed:      true,
				Description:   "Whether the service principal has been deleted in its identity provider.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"meta_type":         servicePrincipalComputedString("The meta type of the service principal in its origin."),
			"legacy_descriptor": servicePrincipalComputedString("The legacy (identity) descriptor of the service principal, the form other resources take as an identity descriptor."),
		},
	}
}

func (r *ServicePrincipalResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData),
		)
		return
	}
	r.client = c
}

func (r *ServicePrincipalResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan servicePrincipalResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	creationContext := &graph.GraphServicePrincipalOriginIdCreationContext{
		OriginId: converter.String(plan.OriginID.ValueString()),
	}
	if raw := knownString(plan.ServicePrincipalID); raw != nil {
		key, err := uuid.Parse(*raw)
		if err != nil {
			resp.Diagnostics.AddError("Invalid service_principal_id", fmt.Sprintf("Parsing service_principal_id: %+v", err))
			return
		}
		creationContext.StorageKey = &key
	}
	parents, diags := servicePrincipalParents(ctx, plan.MemberOf)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	created, err := r.client.GraphClient.CreateServicePrincipal(ctx, graph.CreateServicePrincipalArgs{
		CreationContext:  creationContext,
		GroupDescriptors: parents,
	})
	if err != nil {
		resp.Diagnostics.AddError("Failed to create service principal",
			fmt.Sprintf("Adding the service principal with origin_id %q: %v", plan.OriginID.ValueString(), err))
		return
	}
	if created == nil || created.Descriptor == nil || *created.Descriptor == "" {
		resp.Diagnostics.AddError("Failed to create service principal",
			fmt.Sprintf("The service accepted origin_id %q but returned no descriptor", plan.OriginID.ValueString()))
		return
	}

	// The state is built from the write's own response; the storage key and the
	// memberships are not part of it, so they are read until they show what was
	// written (the service serves reads from lagging replicas).
	state, diags := r.convergedState(ctx, plan, created)
	resp.Diagnostics.Append(diags...)
	if state != nil {
		resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
	}
}

func (r *ServicePrincipalResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state servicePrincipalResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	descriptor := state.ID.ValueString()
	sp, err := getServicePrincipal(ctx, r.client, &descriptor)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read service principal",
			fmt.Sprintf("Reading service principal %q: %v", descriptor, err))
		return
	}

	next, diags := r.flattenWithReads(ctx, state, sp)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, next)...)
}

// ImportState adopts an existing service principal; the import id is its descriptor.
func (r *ServicePrincipalResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// Update changes the group memberships; every other attribute forces a new
// service principal, because the API offers no way to change it.
func (r *ServicePrincipalResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state servicePrincipalResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	descriptor := state.ID.ValueString()
	if err := servicePrincipalUpdateMemberOf(ctx, r.client, descriptor, plan.MemberOf, state.MemberOf); err != nil {
		resp.Diagnostics.AddError("Failed to update service principal group memberships",
			fmt.Sprintf("Updating member_of of service principal %q: %v", descriptor, err))
		return
	}

	sp, err := getServicePrincipal(ctx, r.client, &descriptor)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read service principal",
			fmt.Sprintf("Reading service principal %q after the update: %v", descriptor, err))
		return
	}
	plan.ID = state.ID
	next, diags := r.convergedState(ctx, plan, sp)
	resp.Diagnostics.Append(diags...)
	if next != nil {
		resp.Diagnostics.Append(resp.State.Set(ctx, next)...)
	}
}

// Delete disables the service principal. One that is already gone is success.
func (r *ServicePrincipalResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state servicePrincipalResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	descriptor := state.ID.ValueString()
	err := r.client.GraphClient.DeleteServicePrincipal(ctx, graph.DeleteServicePrincipalArgs{
		ServicePrincipalDescriptor: &descriptor,
	})
	if err != nil && !utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Failed to delete service principal",
			fmt.Sprintf("Disabling service principal %q: %v", descriptor, err))
	}
}

// flattenWithReads maps sp to the model, reading the storage key and the
// parent groups that the service principal object does not carry. prior is the
// model whose member_of says which memberships are managed.
func (r *ServicePrincipalResource) flattenWithReads(ctx context.Context, prior servicePrincipalResourceModel, sp *graph.GraphServicePrincipal) (servicePrincipalResourceModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	storageKey, err := servicePrincipalStorageKey(ctx, r.client, sp.Descriptor)
	if err != nil {
		diags.AddError("Failed to read service principal storage key", err.Error())
		return servicePrincipalResourceModel{}, diags
	}

	memberOf := types.SetNull(types.StringType)
	if known(prior.MemberOf) {
		actual, err := groupReadParents(ctx, *sp.Descriptor, r.client)
		if err != nil {
			diags.AddError("Failed to read service principal group memberships", err.Error())
			return servicePrincipalResourceModel{}, diags
		}
		managed, setDiags := managedParents(prior.MemberOf, actual)
		diags.Append(setDiags...)
		if diags.HasError() {
			return servicePrincipalResourceModel{}, diags
		}
		memberOf = managed
	}
	got := flattenServicePrincipalResource(sp, storageKey, memberOf)
	return servicePrincipalKeepSpelling(prior, got), diags
}

// servicePrincipalKeepSpelling keeps the configured spelling of origin_id and
// service_principal_id when the service reports the same GUID in another case
// or form, so a value that merely differs in spelling is not a change.
func servicePrincipalKeepSpelling(prior, got servicePrincipalResourceModel) servicePrincipalResourceModel {
	if known(prior.OriginID) && known(got.OriginID) && servicePrincipalSameGUID(prior.OriginID.ValueString(), got.OriginID.ValueString()) {
		got.OriginID = prior.OriginID
	}
	if known(prior.ServicePrincipalID) && known(got.ServicePrincipalID) && servicePrincipalSameGUID(prior.ServicePrincipalID.ValueString(), got.ServicePrincipalID.ValueString()) {
		got.ServicePrincipalID = prior.ServicePrincipalID
	}
	return got
}

// servicePrincipalSameGUID reports whether a and b are the same UUID.
func servicePrincipalSameGUID(a, b string) bool {
	ua, errA := uuid.Parse(a)
	ub, errB := uuid.Parse(b)
	return errA == nil && errB == nil && ua == ub
}

// flattenServicePrincipalResource maps the service principal to the resource model.
func flattenServicePrincipalResource(sp *graph.GraphServicePrincipal, storageKey types.String, memberOf types.Set) servicePrincipalResourceModel {
	return servicePrincipalResourceModel{
		ID:                 servicePrincipalString(sp.Descriptor),
		Descriptor:         servicePrincipalString(sp.Descriptor),
		OriginID:           servicePrincipalString(sp.OriginId),
		ServicePrincipalID: storageKey,
		MemberOf:           memberOf,
		DisplayName:        servicePrincipalString(sp.DisplayName),
		Origin:             servicePrincipalString(sp.Origin),
		ApplicationID:      servicePrincipalString(sp.ApplicationId),
		SubjectKind:        servicePrincipalString(sp.SubjectKind),
		Domain:             servicePrincipalString(sp.Domain),
		PrincipalName:      servicePrincipalString(sp.PrincipalName),
		MailAddress:        servicePrincipalString(sp.MailAddress),
		DirectoryAlias:     servicePrincipalString(sp.DirectoryAlias),
		IsDeletedInOrigin:  servicePrincipalBool(sp.IsDeletedInOrigin),
		MetaType:           servicePrincipalString(sp.MetaType),
		LegacyDescriptor:   servicePrincipalString(sp.LegacyDescriptor),
	}
}

// servicePrincipalParents returns the parent group descriptors to join on creation.
func servicePrincipalParents(ctx context.Context, memberOf types.Set) (*[]string, diag.Diagnostics) {
	var diags diag.Diagnostics
	if !known(memberOf) {
		return nil, diags
	}
	var parents []string
	diags.Append(memberOf.ElementsAs(ctx, &parents, false)...)
	if diags.HasError() || len(parents) == 0 {
		return nil, diags
	}
	return &parents, diags
}

// servicePrincipalUpdateMemberOf makes the service principal a direct member of
// exactly the planned parent groups, adding and removing only the difference
// from state.
func servicePrincipalUpdateMemberOf(ctx context.Context, clients *client.AggregatedClient, descriptor string, plan, state types.Set) error {
	var planParents, stateParents []string
	if known(plan) {
		if diags := plan.ElementsAs(ctx, &planParents, false); diags.HasError() {
			return fmt.Errorf("reading planned member_of: %s", diags.Errors()[0].Detail())
		}
	}
	if known(state) {
		if diags := state.ElementsAs(ctx, &stateParents, false); diags.HasError() {
			return fmt.Errorf("reading prior member_of: %s", diags.Errors()[0].Detail())
		}
	}
	planSet := toStringSet(planParents)
	stateSet := toStringSet(stateParents)

	var toAdd, toRemove []graph.GraphMembership
	for _, parent := range planParents {
		if !stateSet[parent] {
			toAdd = append(toAdd, parentMembership(parent, descriptor))
		}
	}
	for _, parent := range stateParents {
		if !planSet[parent] {
			toRemove = append(toRemove, parentMembership(parent, descriptor))
		}
	}
	return applyMembershipUpdate(ctx, clients, &toAdd, &toRemove)
}
