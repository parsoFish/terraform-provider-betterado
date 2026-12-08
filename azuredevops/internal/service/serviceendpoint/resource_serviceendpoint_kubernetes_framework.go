package serviceendpoint

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ resource.Resource                     = (*ServiceEndpointKubernetesResource)(nil)
	_ resource.ResourceWithConfigure        = (*ServiceEndpointKubernetesResource)(nil)
	_ resource.ResourceWithImportState      = (*ServiceEndpointKubernetesResource)(nil)
	_ resource.ResourceWithConfigValidators = (*ServiceEndpointKubernetesResource)(nil)
)

type seKubernetesRequiresReplaceModifier struct{}

func seKubernetesRequiresReplace() planmodifier.String {
	return seKubernetesRequiresReplaceModifier{}
}

func (m seKubernetesRequiresReplaceModifier) Description(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m seKubernetesRequiresReplaceModifier) MarkdownDescription(_ context.Context) string {
	return "forces replacement when value changes"
}

func (m seKubernetesRequiresReplaceModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	resp.RequiresReplace = true
}

type seKubernetesUseStateForUnknownModifier struct{}

func seKubernetesUseStateForUnknown() planmodifier.String {
	return seKubernetesUseStateForUnknownModifier{}
}

func (m seKubernetesUseStateForUnknownModifier) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m seKubernetesUseStateForUnknownModifier) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m seKubernetesUseStateForUnknownModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.PlanValue.IsUnknown() {
		return
	}
	if req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}

type seKubernetesStringDefault struct{ value string }

func seKubernetesDefaultString(v string) defaults.String { return seKubernetesStringDefault{v} }
func (d seKubernetesStringDefault) Description(_ context.Context) string {
	return fmt.Sprintf("defaults to %q", d.value)
}

func (d seKubernetesStringDefault) MarkdownDescription(_ context.Context) string {
	return fmt.Sprintf("defaults to %q", d.value)
}

func (d seKubernetesStringDefault) DefaultString(_ context.Context, _ defaults.StringRequest, resp *defaults.StringResponse) {
	resp.PlanValue = types.StringValue(d.value)
}

// ── Resource struct ───────────────────────────────────────────────────────────

// ServiceEndpointKubernetesResource is the terraform-plugin-framework implementation
// of betterado_serviceendpoint_kubernetes.
type ServiceEndpointKubernetesResource struct {
	client *client.AggregatedClient
}

// NewServiceEndpointKubernetesResource returns a new resource.Resource.
func NewServiceEndpointKubernetesResource() resource.Resource {
	return &ServiceEndpointKubernetesResource{}
}

func (r *ServiceEndpointKubernetesResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_kubernetes"
}

func (r *ServiceEndpointKubernetesResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Kubernetes Service Connection within Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the service endpoint.",
				PlanModifiers: []planmodifier.String{
					seKubernetesUseStateForUnknown(),
				},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Validators:  []validator.String{validate.UUIDString()},
				Description: "The ID of the project.",
				PlanModifiers: []planmodifier.String{
					seKubernetesRequiresReplace(),
				},
			},
			"service_endpoint_name": schema.StringAttribute{
				Required:    true,
				Description: "The Service Endpoint name.",
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     seKubernetesDefaultString("Managed by Terraform"),
				Description: "The Service Endpoint description.",
			},
			"apiserver_url": schema.StringAttribute{
				Required:    true,
				Description: "URL to Kubernetes API-Server.",
			},
			"authorization_type": schema.StringAttribute{
				Required:    true,
				Description: "Type of credentials to use (AzureSubscription, Kubeconfig, ServiceAccount). The block of the same kind (azure_subscription, kubeconfig, service_account) must be configured.",
				Validators: []validator.String{
					stringvalidator.OneOf(
						seKubernetesAuthAzureSubscription,
						seKubernetesAuthKubeconfig,
						seKubernetesAuthServiceAccount,
					),
				},
			},
			"authorization": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Specifies the authorization scheme and parameters.",
			},
			"service_account_name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the service account the server created in the cluster; set only when the server provisioned one.",
			},
			"secret_name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the secret the server created in the cluster; set only when the server provisioned one.",
			},
			"role_binding_name": schema.StringAttribute{
				Computed:    true,
				Description: "The name of the role binding the server created in the cluster; set only when the server provisioned one.",
			},
		},
		Blocks: map[string]schema.Block{
			"azure_subscription": schema.ListNestedBlock{
				Description: "AzureSubscription-type of configuration. The service cannot update any of these values on an existing endpoint, so changing one replaces the service connection.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"azure_environment": schema.StringAttribute{
							PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
							Optional:      true,
							Computed:      true,
							Default:       stringdefault.StaticString("AzureCloud"),
							Description:   "Type of azure cloud.",
						},
						"cluster_name": schema.StringAttribute{
							PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
							Required:      true,
							Description:   "Name of AKS resource.",
						},
						"subscription_id": schema.StringAttribute{
							PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
							Required:      true,
							Description:   "ID of azure subscription.",
						},
						"subscription_name": schema.StringAttribute{
							PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
							Required:      true,
							Description:   "Name of azure subscription.",
						},
						"tenant_id": schema.StringAttribute{
							PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
							Required:      true,
							Description:   "ID of AAD tenant.",
						},
						"resourcegroup_id": schema.StringAttribute{
							PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
							Required:      true,
							Description:   "ID of resource group.",
						},
						"namespace": schema.StringAttribute{
							PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
							Optional:      true,
							Computed:      true,
							Default:       stringdefault.StaticString("default"),
							Description:   "Accessed namespace.",
						},
						"cluster_admin": schema.BoolAttribute{
							PlanModifiers: []planmodifier.Bool{boolplanmodifier.RequiresReplace()},
							Optional:      true,
							Computed:      true,
							Default:       booldefault.StaticBool(false),
							Description:   "Enable Cluster Admin.",
						},
						"spn_id": schema.StringAttribute{
							PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
							Optional:      true,
							Description:   "Client ID of the service principal the endpoint uses to reach the cluster.",
						},
						"spn_key": schema.StringAttribute{
							Optional:    true,
							Sensitive:   true,
							Description: "Secret of the service principal. Never returned by the API.",
						},
						"spn_creation_method": schema.StringAttribute{
							PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
							Optional:      true,
							Description:   "How the service principal was created (the catalogue's spnCreationMethod, for example Manual).",
						},
						"azure_access_token": schema.StringAttribute{
							Optional:    true,
							Sensitive:   true,
							Description: "Azure access token used by the on-behalf-of flow. Never returned by the API.",
						},
						"azure_access_token_fetching_method": schema.StringAttribute{
							PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
							Optional:      true,
							Description:   "How the Azure access token is fetched (the catalogue's accessTokenFetchingMethod).",
						},
						"create_namespace": schema.BoolAttribute{
							PlanModifiers: []planmodifier.Bool{boolplanmodifier.RequiresReplace()},
							Optional:      true,
							Description:   "Ask the server to create the namespace on save (the catalogue's operation.createNamespace).",
						},
						"create_or_reuse_namespace": schema.BoolAttribute{
							PlanModifiers: []planmodifier.Bool{boolplanmodifier.RequiresReplace()},
							Optional:      true,
							Description:   "Ask the server to create the namespace on save when it does not exist (the catalogue's operation.createOrReuseNamespace).",
						},
						"operation_type": schema.StringAttribute{
							PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
							Optional:      true,
							Description:   "The operation the server performs in the endpoint job (the catalogue's operation.type).",
						},
					},
				},
			},
			"kubeconfig": schema.ListNestedBlock{
				Description: "Kubeconfig-type of configuration.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"kube_config": schema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Description: "Content of the kubeconfig file.",
						},
						"cluster_context": schema.StringAttribute{
							Optional:    true,
							Computed:    true,
							Description: "Context of the cluster.",
						},
						"accept_untrusted_certs": schema.BoolAttribute{
							Optional:    true,
							Computed:    true,
							Default:     booldefault.StaticBool(true),
							Description: "Enable this if your authentication uses untrusted certificates.",
						},
					},
				},
			},
			"service_account": schema.ListNestedBlock{
				Description: "ServiceAccount-type of configuration.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"ca_cert": schema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Description: "Secret cert.",
						},
						"token": schema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Description: "Secret token.",
						},
						"accept_untrusted_certs": schema.BoolAttribute{
							Optional:    true,
							Computed:    true,
							Default:     booldefault.StaticBool(false),
							Description: "Enable this if authentication uses untrusted certificates.",
						},
						"is_created_from_secret_yaml": schema.BoolAttribute{
							Optional:    true,
							Computed:    true,
							Default:     booldefault.StaticBool(false),
							Description: "Whether the token and certificate were taken from a secret YAML.",
						},
					},
				},
			},
		},
	}
}

func (r *ServiceEndpointKubernetesResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ImportState adopts an existing endpoint by "<project_id>/<service_endpoint_id>" (the project may be
// given by name). Secrets are never returned by the API: kube_config, ca_cert, token, spn_key and
// azure_access_token stay null in the imported state.
func (r *ServiceEndpointKubernetesResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importServiceEndpointState(ctx, r.client, req, resp, nil)
}

type serviceEndpointKubernetesModel struct {
	ID                  types.String                      `tfsdk:"id"`
	ProjectID           types.String                      `tfsdk:"project_id"`
	ServiceEndpointName types.String                      `tfsdk:"service_endpoint_name"`
	Description         types.String                      `tfsdk:"description"`
	ApiserverURL        types.String                      `tfsdk:"apiserver_url"`
	AuthorizationType   types.String                      `tfsdk:"authorization_type"`
	Authorization       types.Map                         `tfsdk:"authorization"`
	ServiceAccountName  types.String                      `tfsdk:"service_account_name"`
	SecretName          types.String                      `tfsdk:"secret_name"`
	RoleBindingName     types.String                      `tfsdk:"role_binding_name"`
	AzureSubscription   []seKubernetesAzureSubModel       `tfsdk:"azure_subscription"`
	Kubeconfig          []seKubernetesKubeconfigModel     `tfsdk:"kubeconfig"`
	ServiceAccount      []seKubernetesServiceAccountModel `tfsdk:"service_account"`
}

type seKubernetesAzureSubModel struct {
	AzureEnvironment types.String `tfsdk:"azure_environment"`
	ClusterName      types.String `tfsdk:"cluster_name"`
	SubscriptionID   types.String `tfsdk:"subscription_id"`
	SubscriptionName types.String `tfsdk:"subscription_name"`
	TenantID         types.String `tfsdk:"tenant_id"`
	ResourceGroupID  types.String `tfsdk:"resourcegroup_id"`
	Namespace        types.String `tfsdk:"namespace"`
	ClusterAdmin     types.Bool   `tfsdk:"cluster_admin"`

	SPNID                          types.String `tfsdk:"spn_id"`
	SPNKey                         types.String `tfsdk:"spn_key"`
	SPNCreationMethod              types.String `tfsdk:"spn_creation_method"`
	AzureAccessToken               types.String `tfsdk:"azure_access_token"`
	AzureAccessTokenFetchingMethod types.String `tfsdk:"azure_access_token_fetching_method"`
	CreateNamespace                types.Bool   `tfsdk:"create_namespace"`
	CreateOrReuseNamespace         types.Bool   `tfsdk:"create_or_reuse_namespace"`
	OperationType                  types.String `tfsdk:"operation_type"`
}

type seKubernetesKubeconfigModel struct {
	KubeConfig           types.String `tfsdk:"kube_config"`
	ClusterContext       types.String `tfsdk:"cluster_context"`
	AcceptUntrustedCerts types.Bool   `tfsdk:"accept_untrusted_certs"`
}

type seKubernetesServiceAccountModel struct {
	CACert               types.String `tfsdk:"ca_cert"`
	Token                types.String `tfsdk:"token"`
	AcceptUntrustedCerts types.Bool   `tfsdk:"accept_untrusted_certs"`

	IsCreatedFromSecretYaml types.Bool `tfsdk:"is_created_from_secret_yaml"`
}

func (r *ServiceEndpointKubernetesResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan serviceEndpointKubernetesModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, projectIDParsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("project_id"), plan.ProjectID.ValueString())
	if !projectIDParsed {
		return
	}

	endpoint, err := seKubernetesBuildEndpoint(plan)
	if err != nil {
		resp.Diagnostics.AddError("Error building service endpoint", err.Error())
		return
	}

	name := plan.ServiceEndpointName.ValueString()
	description := plan.Description.ValueString()

	endpoint.ServiceEndpointProjectReferences = &[]serviceendpoint.ServiceEndpointProjectReference{
		{
			ProjectReference: &serviceendpoint.ProjectReference{Id: &projectID},
			Name:             converter.String(name),
			Description:      converter.String(description),
		},
	}

	created, err := r.client.ServiceEndpointClient.CreateServiceEndpoint(ctx, serviceendpoint.CreateServiceEndpointArgs{
		Endpoint: endpoint,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating service endpoint", err.Error())
		return
	}

	if created == nil || created.Id == nil {
		resp.Diagnostics.AddError("Error creating service endpoint", "the API returned no service endpoint ID")
		return
	}

	// State comes from the plan and the write's own response, never from a read
	// issued straight after the write: the service is eventually consistent.
	plan.ID = types.StringValue(created.Id.String())
	seKubernetesApplyResult(ctx, &plan, endpoint, created, serviceEndpointKubernetesModel{})

	// The endpoint exists from here on, so none of what follows fails the
	// apply: it is reported as a warning.
	opState, opMessage, opErr := seKubernetesAwaitOperation(ctx, r.client.ServiceEndpointClient, *created.Id, plan.ProjectID.ValueString(), created.OperationStatus)
	switch {
	case opErr != nil:
		resp.Diagnostics.AddWarning("Service endpoint verification not confirmed", opErr.Error())
	case opState == seKubernetesOperationFailed:
		resp.Diagnostics.AddWarning("Service endpoint verification failed", opMessage)
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ServiceEndpointKubernetesResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointKubernetesModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpointID, endpointIDParsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("id"), state.ID.ValueString())
	if !endpointIDParsed {
		return
	}
	projectID := state.ProjectID.ValueString()

	ep, err := r.client.ServiceEndpointClient.GetServiceEndpointDetails(ctx, serviceendpoint.GetServiceEndpointDetailsArgs{
		EndpointId: &endpointID,
		Project:    &projectID,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading service endpoint", err.Error())
		return
	}
	if ep == nil || ep.Id == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	if ep.Name != nil {
		state.ServiceEndpointName = types.StringValue(*ep.Name)
	}
	if ep.Description != nil {
		state.Description = types.StringValue(*ep.Description)
	}
	if ep.Url != nil {
		state.ApiserverURL = types.StringValue(*ep.Url)
	}
	if ep.Data != nil {
		if v, ok := (*ep.Data)[seKubKeyAuthorizationType]; ok {
			state.AuthorizationType = types.StringValue(v)
		}
	}

	scheme := ""
	if ep.Authorization != nil && ep.Authorization.Scheme != nil {
		scheme = *ep.Authorization.Scheme
	}
	state.Authorization = seKubernetesBuildAuthMap(ctx, scheme)
	state.ServiceAccountName, state.SecretName, state.RoleBindingName = seKubernetesServerNames(ep, state)
	seKubernetesFlattenBlocks(ep, &state)

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ServiceEndpointKubernetesResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan serviceEndpointKubernetesModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, projectIDParsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("project_id"), plan.ProjectID.ValueString())
	if !projectIDParsed {
		return
	}
	var state serviceEndpointKubernetesModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpointID, endpointIDParsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("id"), state.ID.ValueString())
	if !endpointIDParsed {
		return
	}
	name := plan.ServiceEndpointName.ValueString()
	description := plan.Description.ValueString()

	endpoint, err := seKubernetesBuildEndpointFrom(plan, &state)
	if err != nil {
		resp.Diagnostics.AddError("Error building service endpoint", err.Error())
		return
	}

	endpoint.Id = &endpointID
	endpoint.ServiceEndpointProjectReferences = &[]serviceendpoint.ServiceEndpointProjectReference{
		{
			ProjectReference: &serviceendpoint.ProjectReference{Id: &projectID},
			Name:             converter.String(name),
			Description:      converter.String(description),
		},
	}

	updated, err := r.client.ServiceEndpointClient.UpdateServiceEndpoint(ctx, serviceendpoint.UpdateServiceEndpointArgs{
		Endpoint:   endpoint,
		EndpointId: &endpointID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error updating service endpoint", err.Error())
		return
	}

	plan.ID = state.ID
	seKubernetesApplyResult(ctx, &plan, endpoint, updated, state)

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ServiceEndpointKubernetesResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state serviceEndpointKubernetesModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpointID, endpointIDParsed := validate.ParseUUIDAttribute(&resp.Diagnostics, path.Root("id"), state.ID.ValueString())
	if !endpointIDParsed {
		return
	}
	projectID := state.ProjectID.ValueString()
	projectIDs := []string{projectID}

	if err := r.client.ServiceEndpointClient.DeleteServiceEndpoint(ctx, serviceendpoint.DeleteServiceEndpointArgs{
		EndpointId: &endpointID,
		ProjectIds: &projectIDs,
	}); err != nil {
		resp.Diagnostics.AddError("Error deleting service endpoint", err.Error())
	}
}
