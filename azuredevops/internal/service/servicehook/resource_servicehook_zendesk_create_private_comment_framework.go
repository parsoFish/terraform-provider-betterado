package servicehook

import (
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// Limits the service hooks service puts on the inputs of the Zendesk
// createPrivateComment action.
const (
	zendeskAccountNameMaxLength = 63
	zendeskUsernameMaxLength    = 254
	zendeskAPITokenMaxLength    = 100
)

var (
	// zendeskAccountNameRegexp is a Zendesk subdomain: letters, numbers and
	// hyphens, not starting or ending with a hyphen.
	zendeskAccountNameRegexp = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9\-]{0,61}[A-Za-z0-9]|[A-Za-z0-9]{1,63})$`)
	// zendeskUsernameRegexp is the shape of the e-mail address the service accepts.
	zendeskUsernameRegexp = regexp.MustCompile(`^.+@.+\..+$`)
)

// NewServicehookZendeskCreatePrivateCommentResource returns
// betterado_servicehook_zendesk_create_private_comment: a subscription whose
// consumer is Zendesk and whose action adds a private comment to a ticket when
// a work item is commented on.
func NewServicehookZendeskCreatePrivateCommentResource() resource.Resource {
	return newConsumerActionResource(consumerActionSpec{
		TypeSuffix:  "zendesk_create_private_comment",
		ConsumerID:  "zendesk",
		ActionID:    "createPrivateComment",
		Description: "Manages a service hooks subscription that adds a private comment to a Zendesk ticket.",
		EventTypes:  []string{"workitem.commented"},
		Inputs: []consumerActionInput{
			{
				Attr:        "account_name",
				Key:         "accountName",
				Description: "The Zendesk account name: the subdomain of `<account>.zendesk.com`.",
				Required:    true,
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, zendeskAccountNameMaxLength),
					stringvalidator.RegexMatches(zendeskAccountNameRegexp, "must contain only letters, numbers and hyphens, and start and end with a letter or number"),
				},
			},
			{
				Attr:        "username",
				Key:         "username",
				Description: "The e-mail address of the Zendesk user that the comment is created as.",
				Required:    true,
				Validators: []validator.String{
					stringvalidator.LengthAtMost(zendeskUsernameMaxLength),
					stringvalidator.RegexMatches(zendeskUsernameRegexp, "must be an e-mail address"),
				},
			},
			{
				Attr:        "api_token",
				Key:         "apiToken",
				Description: "The Zendesk API token of the user.",
				Required:    true,
				Sensitive:   true,
				Validators:  []validator.String{stringvalidator.LengthBetween(1, zendeskAPITokenMaxLength)},
			},
			consumerActionBusinessJustificationInput(),
		},
	})
}
