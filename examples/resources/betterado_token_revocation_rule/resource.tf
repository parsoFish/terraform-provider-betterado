# Takes effect at once: every token that carries one of these scopes and was
# created before the cutoff stops working.
resource "betterado_token_revocation_rule" "example" {
  scopes = "vso.packaging vso.release"

  # Optional: the service uses the time of creation when it is left out.
  created_before = "2026-01-01T00:00:00Z"
}
