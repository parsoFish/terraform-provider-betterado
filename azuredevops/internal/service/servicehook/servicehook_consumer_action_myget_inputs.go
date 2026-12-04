package servicehook

import (
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// mygetFeedMaxLength is the limit the service puts on a MyGet feed identifier.
const mygetFeedMaxLength = 63

// mygetFeedRegexp is the feed identifier rule of the MyGet actions: lower case
// letters and digits, with single hyphens or underscores between them.
var mygetFeedRegexp = regexp.MustCompile(`^[a-z0-9]([_-]?[a-z0-9]+)*$`)

// mygetFeedInput is the feed every MyGet action works on.
func mygetFeedInput(description string) consumerActionInput {
	return consumerActionInput{
		Attr:        "feed_id",
		Key:         "feedId",
		Description: description,
		Required:    true,
		Validators: []validator.String{
			stringvalidator.LengthBetween(1, mygetFeedMaxLength),
			stringvalidator.RegexMatches(mygetFeedRegexp,
				"must be lower case letters and digits, with single hyphens or underscores between them"),
		},
	}
}

// mygetSourceInput is a MyGet source identifier, which the service requires to be a GUID.
func mygetSourceInput(attr, key, description string) consumerActionInput {
	return consumerActionInput{
		Attr:        attr,
		Key:         key,
		Description: description,
		Required:    true,
		Validators: []validator.String{
			stringvalidator.RegexMatches(uuidRegexp, "must be a GUID (e.g. 00000000-0000-0000-0000-000000000000)"),
		},
	}
}
