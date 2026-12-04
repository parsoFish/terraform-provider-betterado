# The resource areas served by the organisation host.
data "betterado_resource_areas" "org" {}

# The list of another service host differs from the organisation host's.
data "betterado_resource_areas" "vssps" {
  host = "vssps"
}

# The base URL of the service host that serves the release area.
output "release_base_url" {
  value = one([for area in data.betterado_resource_areas.org.areas : area.location_url if area.name == "Release"])
}
