# The quantities and state of named resources
data "betterado_commerce_offer_meters" "pipelines" {
  resource_names = ["Build", "Artifacts"]
}

output "included_quantities" {
  value = {
    for m in data.betterado_commerce_offer_meters.pipelines.meters :
    m.name => m.included_quantity
  }
}
