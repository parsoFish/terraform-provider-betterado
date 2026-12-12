package profile

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

const (
	// profilePollInterval and profilePollTimeout bound the wait for a write to
	// show up in a read: the Profiles service is eventually consistent.
	profilePollInterval = 2 * time.Second
	profilePollTimeout  = 90 * time.Second
	// profileCoreContainer is the container name of the core attributes.
	profileCoreContainer = "Core"
)

// Core attribute keys written by the profile resource.
const (
	profileCoreDisplayName  = "DisplayName"
	profileCoreEmailAddress = "EmailAddress"
	profileCorePhoneNumber  = "PhoneNumber"
	profileCoreLanguage     = "Language"
)

// profileWrite holds the profile settings a write sends; a nil field is not sent.
type profileWrite struct {
	DisplayName       *string
	EmailAddress      *string
	CountryName       *string
	ContactWithOffers *bool
	Language          *string
	PhoneNumber       *string
	ProfileState      *string
}

// empty reports whether nothing would be sent.
func (w profileWrite) empty() bool {
	return w.DisplayName == nil && w.EmailAddress == nil && w.CountryName == nil &&
		w.ContactWithOffers == nil && w.Language == nil && w.PhoneNumber == nil && w.ProfileState == nil
}

// profilePatchBody is the body of a profile update: a Profile carrying the
// changed core attributes (and the profile state). The shape mirrors what a
// read returns. It is the one place that shape lives: it is not confirmed
// against the live service, whose write verbs are undocumented.
func profilePatchBody(w profileWrite) ([]byte, error) {
	core := map[string]interface{}{}
	set := func(key string, value interface{}) {
		core[key] = map[string]interface{}{
			"descriptor": map[string]string{"attributeName": key, "containerName": profileCoreContainer},
			"value":      value,
		}
	}
	if w.DisplayName != nil {
		set(profileCoreDisplayName, *w.DisplayName)
	}
	if w.EmailAddress != nil {
		set(profileCoreEmailAddress, *w.EmailAddress)
	}
	if w.CountryName != nil {
		set(profileCoreCountryName, *w.CountryName)
	}
	if w.ContactWithOffers != nil {
		set(profileCoreContactWithOffers, *w.ContactWithOffers)
	}
	if w.Language != nil {
		set(profileCoreLanguage, *w.Language)
	}
	if w.PhoneNumber != nil {
		set(profileCorePhoneNumber, *w.PhoneNumber)
	}
	body := map[string]interface{}{}
	if len(core) > 0 {
		body["coreAttributes"] = core
	}
	if w.ProfileState != nil {
		body["profileState"] = *w.ProfileState
	}
	return json.Marshal(body)
}

// profileCreateBody is the body of a profile create: a CreateProfileContext.
func profileCreateBody(w profileWrite) ([]byte, error) {
	body := map[string]interface{}{}
	if w.DisplayName != nil {
		body["displayName"] = *w.DisplayName
	}
	if w.EmailAddress != nil {
		body["emailAddress"] = *w.EmailAddress
	}
	if w.CountryName != nil {
		body["countryName"] = *w.CountryName
	}
	if w.ContactWithOffers != nil {
		body["contactWithOffers"] = *w.ContactWithOffers
	}
	if w.Language != nil {
		body["language"] = *w.Language
	}
	if w.PhoneNumber != nil {
		body["phoneNumber"] = *w.PhoneNumber
	}
	if w.ProfileState != nil {
		body["profileState"] = *w.ProfileState
	}
	return json.Marshal(body)
}

// profileWriteURL is the URL a profile is updated at.
func profileWriteURL(baseURL, id string) string {
	q := url.Values{}
	q.Set("api-version", profileAPIVersion)
	return strings.TrimRight(baseURL, "/") + "/_apis/profile/profiles/" + url.PathEscape(id) + "?" + q.Encode()
}

// profileCreateURL is the URL a profile is created at.
func profileCreateURL(baseURL string) string {
	q := url.Values{}
	q.Set("api-version", profileAPIVersion)
	return strings.TrimRight(baseURL, "/") + "/_apis/profile/profiles?" + q.Encode()
}

// profileSend sends a write and returns the profile the service answers with,
// or nil when the answer has no body.
func profileSend(ctx context.Context, httpClient *http.Client, method, endpointURL, authHeader string, payload []byte) (*vspsProfile, error) {
	body, err := profileDo(ctx, httpClient, method, endpointURL, authHeader, payload)
	if err != nil {
		return nil, err
	}
	if profileRawIsNull(body) {
		return nil, nil
	}
	var p vspsProfile
	if err := json.Unmarshal(body, &p); err != nil || p.ID == "" {
		// An answer that is not a profile is not an error: the read after the
		// write is what the caller trusts.
		return nil, nil //nolint:nilerr
	}
	return &p, nil
}

// profileStringEqual compares settings case-insensitively where the service
// normalises case (e-mail addresses, country codes).
func profileStringEqual(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

// profileCoreValue returns the raw value of a core attribute.
func profileCoreValue(p *vspsProfile, key string) (json.RawMessage, bool) {
	a, ok := p.CoreAttributes[key]
	if !ok || profileRawIsNull(a.Value) {
		return nil, false
	}
	return a.Value, true
}

// profileUnreflected returns the name of the first written setting that the
// profile p does not show yet, or "" when p reflects all of w. Settings the
// service never returns (language, phone number) and a profile state it does
// not return cannot be confirmed and are not waited for.
func profileUnreflected(w profileWrite, p *vspsProfile) string {
	if w.DisplayName != nil && p.DisplayName != *w.DisplayName {
		return "display_name"
	}
	if w.EmailAddress != nil && !profileStringEqual(p.EmailAddress, *w.EmailAddress) {
		pending, ok := profileCoreValue(p, profileCoreUnconfirmedEmail)
		if !ok || !profileStringEqual(profileRawToString(pending).ValueString(), *w.EmailAddress) {
			return "email_address"
		}
	}
	if w.CountryName != nil {
		raw, ok := profileCoreValue(p, profileCoreCountryName)
		if !ok || !profileStringEqual(profileRawToString(raw).ValueString(), *w.CountryName) {
			return "country_name"
		}
	}
	if w.ContactWithOffers != nil {
		raw, ok := profileCoreValue(p, profileCoreContactWithOffers)
		got := profileRawToBool(raw)
		if !ok || got.IsNull() || got.ValueBool() != *w.ContactWithOffers {
			return "contact_with_offers"
		}
	}
	if w.ProfileState != nil && p.ProfileState != nil && *p.ProfileState != *w.ProfileState {
		return "profile_state"
	}
	return ""
}

// profileWaitReflects reads the profile until it shows everything in w, or the
// timeout passes. It returns the profile it last read.
func profileWaitReflects(ctx context.Context, read func(context.Context) (*vspsProfile, error), w profileWrite, interval, timeout time.Duration) (*vspsProfile, error) {
	var pending string
	p, err := retry.UntilValue(ctx, retry.Options{
		What:     "the profile to show the written value",
		Timeout:  timeout,
		Interval: interval,
	}, func(ctx context.Context) (*vspsProfile, bool, error) {
		p, err := read(ctx)
		if err != nil {
			return nil, false, err
		}
		pending = profileUnreflected(w, p)
		return p, pending == "", nil
	})
	if err != nil {
		if retry.IsTimeout(err) && !retry.ContextEnded(err) {
			return nil, retry.Describe(err, func(t *retry.TimeoutError) string {
				return fmt.Sprintf("timed out after %s waiting for %s to show the written value", t.Timeout, pending)
			})
		}
		return nil, err
	}
	return p, nil
}
