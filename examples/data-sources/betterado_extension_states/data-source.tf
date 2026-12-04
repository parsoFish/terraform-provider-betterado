data "betterado_extension_states" "all" {
  include_installation_issues = true
}

output "extensions_with_issues" {
  value = [for s in data.betterado_extension_states.all.states : "${s.publisher_name}.${s.extension_name}" if length(s.installation_issues) > 0]
}
