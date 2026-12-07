# Look up one resource area of the location service by its id
data "betterado_resource_area" "git" {
  area_id = "4e080c62-fa21-4fbc-8fef-2a10a2b38049"
}

output "git_area_name" {
  value = data.betterado_resource_area.git.name
}

output "git_area_location_url" {
  value = data.betterado_resource_area.git.location_url
}
