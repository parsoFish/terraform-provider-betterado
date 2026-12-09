package profile

import (
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// profilePrior is the adoption record: the settings of the profile the resource can both read
// and write. Language and phone number are written but never returned, so they are not here.
type profilePrior struct {
	DisplayName       *string `json:"display_name,omitempty"`
	EmailAddress      *string `json:"email_address,omitempty"`
	CountryName       *string `json:"country_name,omitempty"`
	ContactWithOffers *bool   `json:"contact_with_offers,omitempty"`
	ProfileState      *string `json:"profile_state,omitempty"`
}

func profilePriorString(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	s := v.ValueString()
	return &s
}

// profilePriorOf reads the recordable settings from a profile as the service returns it.
func profilePriorOf(p *vspsProfile) profilePrior {
	m := profileApplyToResource(profileResourceModel{}, p)
	prior := profilePrior{
		DisplayName:  profilePriorString(m.DisplayName),
		EmailAddress: profilePriorString(m.EmailAddress),
		CountryName:  profilePriorString(m.CountryName),
		ProfileState: profilePriorString(m.ProfileState),
	}
	if !m.ContactWithOffers.IsNull() && !m.ContactWithOffers.IsUnknown() {
		v := m.ContactWithOffers.ValueBool()
		prior.ContactWithOffers = &v
	}
	return prior
}

func profileStringPtrEqual(want, got *string) bool {
	return want == nil || (got != nil && profileStringEqual(*want, *got))
}

// profilePriorMatches reports whether got shows every setting want records.
func profilePriorMatches(want, got profilePrior) bool {
	return profileStringPtrEqual(want.DisplayName, got.DisplayName) &&
		profileStringPtrEqual(want.EmailAddress, got.EmailAddress) &&
		profileStringPtrEqual(want.CountryName, got.CountryName) &&
		profileStringPtrEqual(want.ProfileState, got.ProfileState) &&
		(want.ContactWithOffers == nil || (got.ContactWithOffers != nil && *got.ContactWithOffers == *want.ContactWithOffers))
}

// profileRestoreWrite is the write that moves the profile from now back to want: only the
// settings that differ.
func profileRestoreWrite(want, now profilePrior) profileWrite {
	var w profileWrite
	if !profileStringPtrEqual(want.DisplayName, now.DisplayName) {
		w.DisplayName = want.DisplayName
	}
	if !profileStringPtrEqual(want.EmailAddress, now.EmailAddress) {
		w.EmailAddress = want.EmailAddress
	}
	if !profileStringPtrEqual(want.CountryName, now.CountryName) {
		w.CountryName = want.CountryName
	}
	if !profileStringPtrEqual(want.ProfileState, now.ProfileState) {
		w.ProfileState = want.ProfileState
	}
	if want.ContactWithOffers != nil && (now.ContactWithOffers == nil || *now.ContactWithOffers != *want.ContactWithOffers) {
		w.ContactWithOffers = want.ContactWithOffers
	}
	return w
}
