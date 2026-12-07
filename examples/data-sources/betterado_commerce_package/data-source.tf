data "betterado_commerce_package" "this" {}

output "offer_meter_names" {
  value = [for m in data.betterado_commerce_package.this.offer_meters : m.name]
}

output "offer_subscriptions" {
  value = {
    for s in data.betterado_commerce_package.this.offer_subscriptions :
    s.offer_meter.name => {
      committed = s.committed_quantity
      included  = s.included_quantity
      maximum   = s.maximum_quantity
    }
  }
}
