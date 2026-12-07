package serviceendpoint

import (
	"context"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*ServiceEndpointAwsTerraformResource)(nil)
	_ resource.ResourceWithConfigure   = (*ServiceEndpointAwsTerraformResource)(nil)
	_ resource.ResourceWithImportState = (*ServiceEndpointAwsTerraformResource)(nil)
)

const (
	// serviceEndpointAwsTerraformType is the endpoint type of an AWS for Terraform connection
	// (contributed by a marketplace extension).
	serviceEndpointAwsTerraformType = "AWSServiceEndpoint"
	// serviceEndpointAwsTerraformURL is the fixed address the endpoint type targets.
	serviceEndpointAwsTerraformURL    = "https://s3.amazonaws.com/"
	serviceEndpointAwsTerraformScheme = "UsernamePassword"
)

// ServiceEndpointAwsTerraformResource is the terraform-plugin-framework
// implementation of betterado_serviceendpoint_aws_terraform.
type ServiceEndpointAwsTerraformResource struct {
	client *client.AggregatedClient
}

// NewServiceEndpointAwsTerraformResource is the constructor for the framework provider.
func NewServiceEndpointAwsTerraformResource() resource.Resource {
	return &ServiceEndpointAwsTerraformResource{}
}

type serviceEndpointAwsTerraformModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	ServiceEndpointName types.String `tfsdk:"service_endpoint_name"`
	Description         types.String `tfsdk:"description"`
	URL                 types.String `tfsdk:"url"`
	AccessKeyID         types.String `tfsdk:"access_key_id"`
	SecretAccessKey     types.String `tfsdk:"secret_access_key"`
	Region              types.String `tfsdk:"region"`
	Authorization       types.Map    `tfsdk:"authorization"`
}

func (r *ServiceEndpointAwsTerraformResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_aws_terraform"
}

func (r *ServiceEndpointAwsTerraformResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages an AWS for Terraform Service Connection within Azure DevOps. The endpoint type is contributed by a marketplace extension (AWS Terraform tasks) and exists in an organisation only once that extension is installed.",
		Attributes: map[string]schema.Attribute{
			"id":                    se27IDAttribute(),
			"project_id":            se27ProjectIDAttribute(),
			"service_endpoint_name": se27NameAttribute(),
			"description":           se27DescriptionAttribute(),
			"url": schema.StringAttribute{
				Computed:      true,
				Description:   "The URL of the endpoint, fixed by the endpoint type.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"access_key_id": schema.StringAttribute{
				Required:    true,
				Description: "The AWS access key ID for signing programmatic requests.",
				Validators:  se27NonBlankValidators(),
			},
			"secret_access_key": schema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "The AWS secret access key for signing programmatic requests. Never returned by the service, so it is not read back or set on import.",
				Validators:  se27NonBlankValidators(),
			},
			"region": schema.StringAttribute{
				Required:    true,
				Description: "The region of the AWS S3 bucket that stores the state file, for example `us-east-1`. It is used for signing the programmatic requests.",
				Validators:  se27NonBlankValidators(),
			},
			"authorization": se27AuthorizationAttribute(),
		},
	}
}

func (r *ServiceEndpointAwsTerraformResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = se27ConfigureResource(req, resp)
}

func serviceEndpointAwsTerraformOps() se27Ops[serviceEndpointAwsTerraformModel] {
	return se27Ops[serviceEndpointAwsTerraformModel]{
		Build: func(m serviceEndpointAwsTerraformModel, id *uuid.UUID) (*serviceendpoint.ServiceEndpoint, error) {
			return se27BuildEndpoint(se27EndpointSpec{
				ProjectID:   m.ProjectID.ValueString(),
				Name:        m.ServiceEndpointName.ValueString(),
				Description: m.Description.ValueString(),
				Type:        serviceEndpointAwsTerraformType,
				URL:         serviceEndpointAwsTerraformURL,
				Scheme:      serviceEndpointAwsTerraformScheme,
				AuthParams: map[string]string{
					"username": m.AccessKeyID.ValueString(),
					"password": m.SecretAccessKey.ValueString(),
					"region":   m.Region.ValueString(),
				},
			}, id)
		},
		FromWrite: func(plan serviceEndpointAwsTerraformModel, written *serviceendpoint.ServiceEndpoint) (serviceEndpointAwsTerraformModel, error) {
			state := plan
			state.URL = types.StringValue(serviceEndpointAwsTerraformURL)
			if written.Url != nil && *written.Url != "" {
				state.URL = types.StringValue(*written.Url)
			}
			state.Authorization = se27AuthMap(serviceEndpointAwsTerraformScheme)
			return state, nil
		},
		Refresh: func(state serviceEndpointAwsTerraformModel, ep *serviceendpoint.ServiceEndpoint) (serviceEndpointAwsTerraformModel, error) {
			if ep.Name != nil {
				state.ServiceEndpointName = types.StringValue(*ep.Name)
			}
			if ep.Description != nil {
				state.Description = types.StringValue(*ep.Description)
			}
			if ep.Url != nil {
				state.URL = types.StringValue(*ep.Url)
			}
			// The access key ID and region are not confidential and come back; the secret never does.
			v, ok := se27ResponseParam(ep, "username")
			state.AccessKeyID = se27ReadString(state.AccessKeyID, v, ok)
			v, ok = se27ResponseParam(ep, "region")
			state.Region = se27ReadString(state.Region, v, ok)
			state.Authorization = se27AuthMap(se27ResponseScheme(ep))
			return state, nil
		},
		Key: func(m serviceEndpointAwsTerraformModel) (string, string) {
			return m.ID.ValueString(), m.ProjectID.ValueString()
		},
		SetID: func(m serviceEndpointAwsTerraformModel, id string) serviceEndpointAwsTerraformModel {
			m.ID = types.StringValue(id)
			return m
		},
	}
}

func (r *ServiceEndpointAwsTerraformResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	serviceEndpointAwsTerraformOps().create(ctx, r.client, req, resp)
}

func (r *ServiceEndpointAwsTerraformResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	serviceEndpointAwsTerraformOps().read(ctx, r.client, req, resp)
}

func (r *ServiceEndpointAwsTerraformResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	serviceEndpointAwsTerraformOps().update(ctx, r.client, req, resp)
}

func (r *ServiceEndpointAwsTerraformResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	serviceEndpointAwsTerraformOps().remove(ctx, r.client, req, resp)
}

// ImportState adopts an existing endpoint by "<project_id>/<service_endpoint_id>" (the project may be
// given by name). The secret access key is never returned, so it stays null after import and the first
// plan shows it as an in-place change.
func (r *ServiceEndpointAwsTerraformResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importServiceEndpointState(ctx, r.client, req, resp, nil)
}
