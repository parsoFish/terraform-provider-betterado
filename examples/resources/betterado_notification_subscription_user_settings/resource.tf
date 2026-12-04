# Opt one user out of a shared (team or default) notification subscription.
# `user_id` is the identity id of the user; read-back is served only for the
# identity the provider authenticates as.
resource "betterado_notification_subscription_user_settings" "example" {
  subscription_id = "ms.vss-build.build-requested-personal-subscription"
  user_id         = "00000000-0000-0000-0000-000000000001"
  opted_out       = true
}
