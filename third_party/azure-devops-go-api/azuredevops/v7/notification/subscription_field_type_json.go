package notification

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// UnmarshalJSON accepts both representations the service uses for a
// subscription field type: the documented enum name ("dateTime") and the enum
// number the event type endpoint actually returns (0). A number is kept as its
// decimal text, so no meaning the service did not send is invented.
func (t *SubscriptionFieldType) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && trimmed[0] == '"' {
		var name string
		if err := json.Unmarshal(trimmed, &name); err != nil {
			return err
		}
		*t = SubscriptionFieldType(name)
		return nil
	}
	var number json.Number
	if err := json.Unmarshal(trimmed, &number); err != nil {
		return fmt.Errorf("subscription field type must be a string or a number: %w", err)
	}
	*t = SubscriptionFieldType(number.String())
	return nil
}
