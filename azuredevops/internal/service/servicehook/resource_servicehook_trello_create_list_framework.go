package servicehook

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// Limits the service hooks service puts on the inputs of the Trello createList action.
const (
	trelloCreateListBoardIDMinLength     = 8
	trelloCreateListBoardIDMaxLength     = 64
	trelloCreateListNameMaxLength        = 16384
	trelloCreateListDescription          = "Manages a service hooks subscription that creates a Trello list on a board."
	trelloCreateListUserTokenDescription = "Your user token provided by Trello."
)

// NewServicehookTrelloCreateListResource returns
// betterado_servicehook_trello_create_list: a subscription whose consumer is
// Trello and whose action creates a list on a board. The action supports every
// event type of every publisher.
func NewServicehookTrelloCreateListResource() resource.Resource {
	return newConsumerActionResource(consumerActionSpec{
		TypeSuffix:  "trello_create_list",
		ConsumerID:  "trello",
		ActionID:    "createList",
		Description: trelloCreateListDescription,
		Inputs: []consumerActionInput{
			{
				Attr:        "user_token",
				Key:         "userToken",
				Description: trelloCreateListUserTokenDescription,
				Required:    true,
				Sensitive:   true,
				Validators:  consumerActionNonEmptyString(),
			},
			{
				Attr:        "board_id",
				Key:         "boardId",
				Description: "The id of the board on which the Trello list is created.",
				Required:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(trelloCreateListBoardIDMinLength, trelloCreateListBoardIDMaxLength)},
			},
			{
				Attr:        "add_to_bottom",
				Key:         "addToBottom",
				Description: "Whether the list is created at the bottom of the board instead of the top. The service defaults to the top.",
				Bool:        true,
			},
			{
				Attr:        "list_name",
				Key:         "listName",
				Description: "The name of the new list. Supports templates; defaults to the text description of the event.",
				Validators:  []validator.String{stringvalidator.LengthAtMost(trelloCreateListNameMaxLength)},
			},
			consumerActionBusinessJustificationInput(),
		},
	})
}
