resource "betterado_proxy" "example" {
  url           = "https://proxy.example.com/"
  friendly_name = "example-proxy"
  description   = "Build traffic proxy for the Redmond site."
  site          = "NA-WA-RED"
}
