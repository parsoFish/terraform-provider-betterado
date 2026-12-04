package servicehook

import "github.com/hashicorp/terraform-plugin-framework/resource"

// NewServicehookAzuquaPostEventToFloResource returns betterado_servicehook_azuqua_post_event_to_flo:
// a subscription whose consumer is Azuqua and whose action posts the event to a FLO.
func NewServicehookAzuquaPostEventToFloResource() resource.Resource {
	return newConsumerActionResource(consumerActionSpec{
		TypeSuffix:  "azuqua_post_event_to_flo",
		ConsumerID:  "azuqua",
		ActionID:    "postEventToFlo",
		Description: "Manages a service hooks subscription that posts an event to an Azuqua FLO.",
		Inputs: []consumerActionInput{
			{
				Attr:        "webhook_id",
				Key:         "webhookId",
				Description: "The Webhook identifier that triggers the Azuqua FLO.",
				Required:    true,
				Validators:  consumerActionNonEmptyString(),
			},
			{
				Attr:        "client_token",
				Key:         "clientToken",
				Description: "The token that identifies the client.",
				Required:    true,
				Sensitive:   true,
				Validators:  consumerActionNonEmptyString(),
			},
			consumerActionBusinessJustificationInput(),
		},
	})
}
