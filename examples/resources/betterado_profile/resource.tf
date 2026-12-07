# Manage settings of the signed-in identity's profile. The profile belongs to a
# real person: configure only what you mean to change. Destroying the resource
# stops managing the profile and does not revert it.
resource "betterado_profile" "me" {
  display_name        = "Contoso Web"
  country_name        = "AU"
  contact_with_offers = false
}
