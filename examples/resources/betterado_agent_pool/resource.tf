resource "betterado_agent_pool" "example" {
  name           = "fabrikam-self-hosted"
  auto_provision = false
  auto_update    = true
}
