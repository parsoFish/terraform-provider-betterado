package servicehook

import (
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// Limits the service hooks service puts on the inputs the typed consumer
// action resources share.
const (
	consumerActionBusinessJustificationMaxLength = 1024
	consumerActionServiceBusNameMaxLength        = 50
	consumerActionServiceBusConnectionMaxLength  = 500
	consumerActionServiceBusTagsMaxLength        = 1024
	consumerActionBasicAuthMaxLength             = 256
)

var (
	// consumerActionServiceBusNameRegexp is the name rule of a Service Bus queue, topic or
	// notification hub: letters, numbers, periods, hyphens, slashes and
	// underscores, starting and ending with a letter or number.
	consumerActionServiceBusNameRegexp = regexp.MustCompile(`^[A-Za-z0-9]$|^[A-Za-z0-9][\w.\/-]*[A-Za-z0-9]$`)
	// consumerActionServiceBusTagsRegexp is the tag expression the notification hub action accepts.
	consumerActionServiceBusTagsRegexp = regexp.MustCompile(`^[\s(!]*[a-zA-Z0-9_@#:.-]{1,120}[\s)]*(?:\s+(?:&&|\|\|)\s+[\s(!]*[a-zA-Z0-9_@#:.-]{1,120}[\s)]*)*$`)
	// consumerActionNoWhitespaceRegexp is the pattern of the basic authentication inputs.
	consumerActionNoWhitespaceRegexp = regexp.MustCompile(`^\S+$`)
	// consumerActionHTTPURLRegexp accepts an absolute http or https URL.
	consumerActionHTTPURLRegexp = regexp.MustCompile(`^https?://\S+$`)
)

// consumerActionBusinessJustificationInput is the free-text note every consumer action has.
func consumerActionBusinessJustificationInput() consumerActionInput {
	return consumerActionInput{
		Attr:        "business_justification",
		Key:         "businessJustification",
		Description: "Information that is relevant for the management of the subscription.",
		Validators:  []validator.String{stringvalidator.LengthAtMost(consumerActionBusinessJustificationMaxLength)},
	}
}

// consumerActionServiceBusConnectionStringInput is the consumer-level input of every Azure Service Bus action.
func consumerActionServiceBusConnectionStringInput() consumerActionInput {
	return consumerActionInput{
		Attr:        "connection_string",
		Key:         "connectionString",
		Description: "The SAS (shared access signature) connection string to connect with Azure Service Bus, from the Azure portal.",
		Required:    true,
		Sensitive:   true,
		Validators:  []validator.String{stringvalidator.LengthBetween(1, consumerActionServiceBusConnectionMaxLength)},
	}
}

// consumerActionServiceBusNameValidators checks the name of a queue, topic or notification hub.
func consumerActionServiceBusNameValidators() []validator.String {
	return []validator.String{
		stringvalidator.LengthBetween(1, consumerActionServiceBusNameMaxLength),
		stringvalidator.RegexMatches(consumerActionServiceBusNameRegexp,
			"must contain only letters, numbers, periods, hyphens, forward slashes and underscores, and start and end with a letter or number"),
	}
}

// consumerActionNonEmptyString rejects an empty string.
func consumerActionNonEmptyString() []validator.String {
	return []validator.String{stringvalidator.LengthAtLeast(1)}
}
