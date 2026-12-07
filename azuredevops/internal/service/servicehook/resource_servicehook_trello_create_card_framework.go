package servicehook

import (
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// Limits the service hooks service puts on the inputs of the Trello createCard action.
const (
	trelloBoardIDMinLength         = 8
	trelloListIDMinLength          = 9
	trelloIDMaxLength              = 64
	trelloLabelsMinLength          = 3
	trelloLabelsMaxLength          = 35
	trelloCardNameMaxLength        = 400
	trelloCardDescriptionMaxLength = 16384
)

// trelloLabelsRegexp is the pattern the service validates the labels input
// with: label colours separated by commas.
var trelloLabelsRegexp = regexp.MustCompile(`^((red|orange|yellow|green|blue|purple),)*?(red|orange|yellow|green|blue|purple)+$`)

// NewServicehookTrelloCreateCardResource returns
// betterado_servicehook_trello_create_card: a subscription whose consumer is
// Trello and whose action creates a card on a list of a board.
func NewServicehookTrelloCreateCardResource() resource.Resource {
	return newConsumerActionResource(consumerActionSpec{
		TypeSuffix:  "trello_create_card",
		ConsumerID:  "trello",
		ActionID:    "createCard",
		Description: "Manages a service hooks subscription that creates a Trello card.",
		Inputs: []consumerActionInput{
			{
				Attr:        "user_token",
				Key:         "userToken",
				Description: "Your user token provided by Trello.",
				Required:    true,
				Sensitive:   true,
				Validators:  consumerActionNonEmptyString(),
			},
			{
				Attr:        "board_id",
				Key:         "boardId",
				Description: "The id of the board on which the Trello card is created.",
				Required:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(trelloBoardIDMinLength, trelloIDMaxLength)},
			},
			{
				Attr:        "list_id",
				Key:         "listId",
				Description: "The id of the list on which the Trello card is created.",
				Required:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(trelloListIDMinLength, trelloIDMaxLength)},
			},
			{
				Attr:        "labels",
				Key:         "labels",
				Description: "A comma-separated list of label colours to apply to the created card: red, orange, yellow, green, blue and purple.",
				Validators: []validator.String{
					stringvalidator.LengthBetween(trelloLabelsMinLength, trelloLabelsMaxLength),
					stringvalidator.RegexMatches(trelloLabelsRegexp, "must be a comma-separated list of red, orange, yellow, green, blue or purple"),
				},
			},
			{
				Attr:        "add_to_top",
				Key:         "addToTop",
				Description: "Whether the card is created at the top of the Trello list instead of the bottom.",
				Bool:        true,
			},
			{
				Attr:        "card_name",
				Key:         "cardName",
				Description: "The name of the new card. Supports templates; defaults to the text description of the event.",
				Validators:  []validator.String{stringvalidator.LengthAtMost(trelloCardNameMaxLength)},
			},
			{
				Attr:        "card_description",
				Key:         "cardDescription",
				Description: "The description of the new card. Supports templates; defaults to the detailed markdown description of the event.",
				Validators:  []validator.String{stringvalidator.LengthAtMost(trelloCardDescriptionMaxLength)},
			},
			consumerActionBusinessJustificationInput(),
		},
	})
}
