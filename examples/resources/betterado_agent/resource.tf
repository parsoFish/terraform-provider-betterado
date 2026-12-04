resource "betterado_agent_pool" "example" {
  name = "example-pool"
}

# Registers the record of an agent. The public key is the RSA public key of
# the agent host (exponent and modulus, base64 encoded).
resource "betterado_agent" "example" {
  pool_id = betterado_agent_pool.example.id
  name    = "example-agent"

  authorization_public_key = {
    exponent = "AQAB"
    modulus  = "sqWVb5T4oY4PYr1Q8q0V4n2kZ0b0p2m6L1x8Yw7mC3sK9rVfT5dH6uJ1aQeNzXg7oBvR0cLkS2yUiMhGtEw4pA=="
  }

  enabled         = true
  max_parallelism = 2
  version         = "3.225.0"
  os_description  = "Linux 6.1.0"

  user_capabilities = {
    team = "platform"
  }

  system_capabilities = {
    "Agent.OS" = "Linux"
  }
}
