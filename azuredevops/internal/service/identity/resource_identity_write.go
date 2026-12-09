package identity

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// identitySettingsPollTimeout and identitySettingsPollInterval bound how long a write waits
// for the service to serve the identity it has just changed: a read straight after the
// write can still return the old name or properties.
var (
	identitySettingsPollTimeout  time.Duration // zero: the retry package's default
	identitySettingsPollInterval time.Duration // zero: the retry package's default
)

// identitySettings is what the resource asks the identity to carry.
type identitySettings struct {
	// customDisplayName is nil when the name is left alone; "" clears it.
	customDisplayName *string
	// set holds the properties to write (as string values).
	set map[string]string
	// clear lists the properties to remove.
	clear []string
	// allowMetadataUpdate routes the write through the batch endpoint with that flag.
	allowMetadataUpdate *bool
}

func (s identitySettings) empty() bool {
	return s.customDisplayName == nil && len(s.set) == 0 && len(s.clear) == 0
}

// identitySettingsBody builds the identity document the PUT carries: the identity as the
// service serves it with the settings applied (the service refuses a bare id with the
// settings alone). A removed property is written with a null value.
func identitySettingsBody(base *identity.Identity, s identitySettings) identity.Identity {
	body := *base
	// Membership is not part of what is updated.
	body.MemberIds, body.MemberOf, body.Members = nil, nil, nil
	if s.customDisplayName != nil {
		body.CustomDisplayName = s.customDisplayName
	}
	if len(s.set)+len(s.clear) > 0 {
		props := map[string]interface{}{}
		if bag, ok := base.Properties.(map[string]interface{}); ok {
			for name, entry := range bag {
				props[name] = entry
			}
		}
		for name, value := range s.set {
			props[name] = identityRecordStringProperty(value)
		}
		for _, name := range s.clear {
			props[name] = identityRecordClearedProperty()
		}
		body.Properties = props
	}
	return body
}

// identityWriteSettings sends the settings: through UpdateIdentity, or through the batch
// UpdateIdentities when allowMetadataUpdate is set, in which case a reported failure to
// update the identity is an error.
func identityWriteSettings(ctx context.Context, c *client.AggregatedClient, id uuid.UUID, base *identity.Identity, s identitySettings) error {
	body := identitySettingsBody(base, s)
	if s.allowMetadataUpdate == nil {
		if err := c.IdentityClient.UpdateIdentity(ctx, identity.UpdateIdentityArgs{IdentityId: &id, Identity: &body}); err != nil {
			return fmt.Errorf("updating identity %s: %w", id, identityDescribeError(err))
		}
		return nil
	}

	count := 1
	results, err := c.IdentityClient.UpdateIdentities(ctx, identity.UpdateIdentitiesArgs{
		Identities:          &azuredevops.VssJsonCollectionWrapper{Count: &count, Value: &[]interface{}{body}},
		AllowMetaDataUpdate: s.allowMetadataUpdate,
	})
	if err != nil {
		return fmt.Errorf("updating identity %s: %w", id, identityDescribeError(err))
	}
	if results == nil {
		return fmt.Errorf("updating identity %s: the service returned no update result", id)
	}
	for _, r := range *results {
		if r.Id != nil && *r.Id != id {
			continue
		}
		if r.Updated == nil || !*r.Updated {
			return fmt.Errorf("the service did not update identity %s (updated=false)", id)
		}
		return nil
	}
	return fmt.Errorf("updating identity %s: the service returned no update result for it", id)
}

// identityReadSettings reads the identity with the named properties. A nil result with a nil
// error means the identity does not exist.
func identityReadSettings(ctx context.Context, c *client.AggregatedClient, id uuid.UUID, props []string) (*identity.Identity, error) {
	args := identity.ReadIdentityArgs{IdentityId: stringRef(id.String())}
	if len(props) > 0 {
		filter := identityRecordPropertyFilter(props)
		args.Properties = &filter
	}
	rec, err := c.IdentityClient.ReadIdentity(ctx, args)
	if err != nil {
		return nil, err
	}
	if !identityRecordPresent(rec) {
		return nil, nil
	}
	return rec, nil
}

func stringRef(s string) *string { return &s }

// identityMismatch compares the identity read back with the written settings and names
// the first difference, or returns "" when it carries them all.
func identityMismatch(rec *identity.Identity, s identitySettings) (string, error) {
	if rec == nil {
		return "the identity is not served", nil
	}
	if s.customDisplayName != nil {
		got := ""
		if rec.CustomDisplayName != nil {
			got = *rec.CustomDisplayName
		}
		if got != *s.customDisplayName {
			return fmt.Sprintf("custom display name is %q, expected %q", got, *s.customDisplayName), nil
		}
	}
	if len(s.set)+len(s.clear) == 0 {
		return "", nil
	}
	props, err := identityRecordPropertiesToMap(rec.Properties)
	if err != nil {
		return "", err
	}
	for name, want := range s.set {
		if got, ok := props[name]; !ok || got != want {
			return fmt.Sprintf("property %s is %q, expected %q", name, got, want), nil
		}
	}
	for _, name := range s.clear {
		if got, ok := props[name]; ok && got != "" {
			return fmt.Sprintf("property %s is still %q", name, got), nil
		}
	}
	return "", nil
}

// identityWaitReflected polls the identity until it carries the written settings, the
// context ends or the timeout passes. It returns the last identity read.
func identityWaitReflected(ctx context.Context, c *client.AggregatedClient, id uuid.UUID, props []string, s identitySettings) (*identity.Identity, error) {
	var mismatch string
	rec, err := retry.UntilValue(ctx, retry.Options{
		What:     fmt.Sprintf("identity %s to show the new settings", id),
		Timeout:  identitySettingsPollTimeout,
		Interval: identitySettingsPollInterval,
	}, func(ctx context.Context) (*identity.Identity, bool, error) {
		rec, err := identityReadSettings(ctx, c, id, props)
		if err != nil {
			return nil, false, fmt.Errorf("reading identity %s after the update: %w", id, err)
		}
		mismatch, err = identityMismatch(rec, s)
		if err != nil {
			return nil, false, err
		}
		return rec, mismatch == "", nil
	})
	if err != nil {
		return nil, retry.Describe(err, func(t *retry.TimeoutError) string {
			return fmt.Sprintf("identity %s did not show the new settings within %s: %s", id, t.Timeout, mismatch)
		})
	}
	return rec, nil
}

// identityDescribeError adds the status code and exception type to a service error whose
// message alone ("identity") does not say what was wrong.
func identityDescribeError(err error) error {
	var wrapped azuredevops.WrappedError
	if !errors.As(err, &wrapped) {
		return err
	}
	status, typeKey := 0, ""
	if wrapped.StatusCode != nil {
		status = *wrapped.StatusCode
	}
	if wrapped.TypeKey != nil {
		typeKey = *wrapped.TypeKey
	}
	return fmt.Errorf("%w (HTTP %d, %s)", err, status, typeKey)
}
