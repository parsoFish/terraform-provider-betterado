# The route is deprecated on some organizations (400 "Deprecated SPS API");
# betterado_commerce_package carries the same offer subscriptions.
data "betterado_commerce_offer_subscription" "build" {
  resource_name = "Build"
}

output "build_committed_quantity" {
  value = data.betterado_commerce_offer_subscription.build.committed_quantity
}
