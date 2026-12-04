package servicehook

import (
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
)

const (
	bambooConsumerID = "bamboo"
	bambooActionID   = "queueBuild"
	bambooPublisher  = "tfs"
)

// bambooEventTypes are the event types the Bamboo queueBuild action supports.
var bambooEventTypes = []string{"git.push", "build.complete", "tfvc.checkin"}

var bambooServerURLPattern = regexp.MustCompile(`^https?://\S+$`)

// bambooQueueBuildModel is the state of betterado_servicehook_bamboo_queue_build.
type bambooQueueBuildModel struct {
	typedSubscriptionFields
	ServerBaseURL types.String `tfsdk:"server_base_url"`
	Username      types.String `tfsdk:"username"`
	Password      types.String `tfsdk:"password"`
	PlanName      types.String `tfsdk:"plan_name"`
}

func (m *bambooQueueBuildModel) fields() *typedSubscriptionFields { return &m.typedSubscriptionFields }

func (m *bambooQueueBuildModel) consumerInputs() map[string]string {
	return map[string]string{
		"serverBaseUrl": m.ServerBaseURL.ValueString(),
		"username":      m.Username.ValueString(),
		"password":      m.Password.ValueString(),
		"planName":      m.PlanName.ValueString(),
	}
}

func (m *bambooQueueBuildModel) resourceVersion() string { return "" }

// applyService takes what the service returned. The password comes back
// masked, so it stays what the configuration says.
func (m *bambooQueueBuildModel) applyService(returned map[string]string, _ *servicehooks.Subscription) {
	if returned == nil {
		return
	}
	if v, ok := returned["serverBaseUrl"]; ok {
		m.ServerBaseURL = types.StringValue(v)
	}
	if v, ok := returned["username"]; ok {
		m.Username = types.StringValue(v)
	}
	if v, ok := returned["planName"]; ok {
		m.PlanName = types.StringValue(v)
	}
}

// NewServicehookBambooQueueBuildResource returns the framework resource for
// betterado_servicehook_bamboo_queue_build.
func NewServicehookBambooQueueBuildResource() resource.Resource {
	return &typedSubscriptionResource{def: typedSubscriptionDef{
		typeSuffix: "servicehook_bamboo_queue_build",
		consumerID: bambooConsumerID,
		actionID:   bambooActionID,
		description: "Manages a service hooks subscription that queues a build of a Bamboo plan when an Azure DevOps event happens " +
			"(consumer `bamboo`, action `queueBuild`). The Bamboo server's password is sensitive and is never returned by the " +
			"service: it is kept from the configuration, drift in it is not detected, and it is null after an import.",
		fixedPublisher: bambooPublisher,
		eventTypes:     bambooEventTypes,
		attributes:     bambooQueueBuildAttributes,
		newModel:       func() typedSubscriptionModel { return &bambooQueueBuildModel{} },
	}}
}

func bambooQueueBuildAttributes() map[string]schema.Attribute {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	return map[string]schema.Attribute{
		"server_base_url": schema.StringAttribute{
			Required:    true,
			Description: "The base URL of the Bamboo server, for example `https://bamboo.example.com`. An HTTPS endpoint is recommended: the event payload can carry private data.",
			Validators: []validator.String{
				stringvalidator.RegexMatches(bambooServerURLPattern, "server_base_url must be an http:// or https:// URL"),
			},
		},
		"username": schema.StringAttribute{
			Required:    true,
			Description: "The user name to sign in to Bamboo with.",
			Validators:  nonEmpty,
		},
		"password": schema.StringAttribute{
			Required:    true,
			Sensitive:   true,
			Description: "The password of `username`.",
			Validators:  nonEmpty,
		},
		"plan_name": schema.StringAttribute{
			Required:    true,
			Description: "The name of the plan to queue.",
			Validators:  nonEmpty,
		},
	}
}
