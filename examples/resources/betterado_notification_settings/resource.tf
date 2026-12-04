# The organisation-wide notification settings: one set per organisation.
# Destroying the resource restores the service default (eachMember).
resource "betterado_notification_settings" "example" {
  default_group_delivery_preference = "noDelivery"
}
