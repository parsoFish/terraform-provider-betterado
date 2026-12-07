data "betterado_project" "example" {
  name = "MyProject"
}

data "betterado_build_logs" "example" {
  project_id = data.betterado_project.example.id
  build_id   = 129
}

output "longest_log_lines" {
  value = max([for l in data.betterado_build_logs.example.logs : l.line_count]...)
}
