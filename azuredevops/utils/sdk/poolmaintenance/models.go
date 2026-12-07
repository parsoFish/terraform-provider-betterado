package poolmaintenance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
)

// Days is the schedule's days-of-the-week flags enum. The service reports and
// accepts it as the sum of the day bits (monday 1 to sunday 64); the SDK model
// types it as a string, which does not decode.
type Days int

// The day bits, in calendar order.
const (
	Monday Days = 1 << iota
	Tuesday
	Wednesday
	Thursday
	Friday
	Saturday
	Sunday
)

// AllDays is every day of the week.
const AllDays = Monday | Tuesday | Wednesday | Thursday | Friday | Saturday | Sunday

// DayNames are the lower case names of the day bits, in calendar order.
var DayNames = []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"}

// DaysFromNames builds the flags of the named days. An unknown name is an error.
func DaysFromNames(names []string) (Days, error) {
	var days Days
	for _, name := range names {
		found := false
		for i, dayName := range DayNames {
			if strings.EqualFold(strings.TrimSpace(name), dayName) {
				days |= 1 << i
				found = true
			}
		}
		if !found {
			return 0, fmt.Errorf("unknown day %q", name)
		}
	}
	return days, nil
}

// Names lists the days the flags select, lower case, in calendar order.
func (d Days) Names() []string {
	names := []string{}
	for i, name := range DayNames {
		if d&(1<<i) != 0 {
			names = append(names, name)
		}
	}
	return names
}

// MarshalJSON writes the flags as a number.
func (d Days) MarshalJSON() ([]byte, error) { return json.Marshal(int(d)) }

// UnmarshalJSON reads the flags as a number or as the enum's string form
// ("monday, friday", "all", "none").
func (d *Days) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) > 0 && data[0] == '"' {
		var text string
		if err := json.Unmarshal(data, &text); err != nil {
			return err
		}
		switch strings.ToLower(strings.TrimSpace(text)) {
		case "", "none":
			*d = 0
		case "all":
			*d = AllDays
		default:
			days, err := DaysFromNames(strings.Split(text, ","))
			if err != nil {
				return err
			}
			*d = days
		}
		return nil
	}
	var number int
	if err := json.Unmarshal(data, &number); err != nil {
		return fmt.Errorf("daysToBuild %s is neither a number nor a string: %w", data, err)
	}
	if number < 0 || number > int(AllDays) {
		return fmt.Errorf("daysToBuild %d is outside the day flags 0 to %d", number, int(AllDays))
	}
	*d = Days(number)
	return nil
}

// Definition is the service's maintenance definition of an agent pool.
type Definition struct {
	Enabled                       *bool                             `json:"enabled,omitempty"`
	Id                            *int                              `json:"id,omitempty"`
	JobTimeoutInMinutes           *int                              `json:"jobTimeoutInMinutes,omitempty"`
	MaxConcurrentAgentsPercentage *int                              `json:"maxConcurrentAgentsPercentage,omitempty"`
	Options                       *Options                          `json:"options,omitempty"`
	Pool                          *taskagent.TaskAgentPoolReference `json:"pool,omitempty"`
	RetentionPolicy               *RetentionPolicy                  `json:"retentionPolicy,omitempty"`
	ScheduleSetting               *Schedule                         `json:"scheduleSetting,omitempty"`
}

// Options are the cleanup options of a definition.
type Options struct {
	// WorkingDirectoryExpirationInDays is the age at which a working directory is stale.
	WorkingDirectoryExpirationInDays *int `json:"workingDirectoryExpirationInDays,omitempty"`
}

// RetentionPolicy is the history retention of a definition.
type RetentionPolicy struct {
	NumberOfHistoryRecordsToKeep *int `json:"numberOfHistoryRecordsToKeep,omitempty"`
}

// Schedule is when a definition's maintenance job runs.
type Schedule struct {
	DaysToBuild   *Days      `json:"daysToBuild,omitempty"`
	ScheduleJobId *uuid.UUID `json:"scheduleJobId,omitempty"`
	StartHours    *int       `json:"startHours,omitempty"`
	StartMinutes  *int       `json:"startMinutes,omitempty"`
	TimeZoneId    *string    `json:"timeZoneId,omitempty"`
}
