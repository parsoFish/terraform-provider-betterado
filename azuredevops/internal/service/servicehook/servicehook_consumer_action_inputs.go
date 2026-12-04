package servicehook

import (
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// Limits the service hooks service puts on the inputs the typed consumer
// action resources share.
const (
	businessJustificationMaxLength = 1024
	serviceBusNameMaxLength        = 50
	serviceBusConnectionMaxLength  = 500
	serviceBusTagsMaxLength        = 1024
	basicAuthMaxLength             = 256
)

var (
	// serviceBusNameRegexp is the name rule of a Service Bus queue, topic or
	// notification hub: letters, numbers, periods, hyphens, slashes and
	// underscores, starting and ending with a letter or number.
	serviceBusNameRegexp = regexp.MustCompile(`^[A-Za-z0-9]$|^[A-Za-z0-9][\w.\/-]*[A-Za-z0-9]$`)
	// serviceBusTagsRegexp is the tag expression the notification hub action accepts.
	serviceBusTagsRegexp = regexp.MustCompile(`^[\s(!]*[a-zA-Z0-9_@#:.-]{1,120}[\s)]*(?:\s+(?:&&|\|\|)\s+[\s(!]*[a-zA-Z0-9_@#:.-]{1,120}[\s)]*)*$`)
	// noWhitespaceRegexp is the pattern of the basic authentication inputs.
	noWhitespaceRegexp = regexp.MustCompile(`^\S+$`)
	// httpURLRegexp accepts an absolute http or https URL.
	httpURLRegexp = regexp.MustCompile(`^https?://\S+$`)
)

// businessJustificationInput is the free-text note every consumer action has.
func businessJustificationInput() consumerActionInput {
	return consumerActionInput{
		Attr:        "business_justification",
		Key:         "businessJustification",
		Description: "Information that is relevant for the management of the subscription.",
		Validators:  []validator.String{stringvalidator.LengthAtMost(businessJustificationMaxLength)},
	}
}

// serviceBusConnectionStringInput is the consumer-level input of every Azure Service Bus action.
func serviceBusConnectionStringInput() consumerActionInput {
	return consumerActionInput{
		Attr:        "connection_string",
		Key:         "connectionString",
		Description: "The SAS (shared access signature) connection string to connect with Azure Service Bus, from the Azure portal.",
		Required:    true,
		Sensitive:   true,
		Validators:  []validator.String{stringvalidator.LengthBetween(1, serviceBusConnectionMaxLength)},
	}
}

// serviceBusNameValidators checks the name of a queue, topic or notification hub.
func serviceBusNameValidators() []validator.String {
	return []validator.String{
		stringvalidator.LengthBetween(1, serviceBusNameMaxLength),
		stringvalidator.RegexMatches(serviceBusNameRegexp,
			"must contain only letters, numbers, periods, hyphens, forward slashes and underscores, and start and end with a letter or number"),
	}
}

// nonEmptyString rejects an empty string.
func nonEmptyString() []validator.String {
	return []validator.String{stringvalidator.LengthAtLeast(1)}
}
