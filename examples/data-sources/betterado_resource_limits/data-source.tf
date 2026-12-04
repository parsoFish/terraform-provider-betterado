data "betterado_resource_limits" "example" {}

# The hosted, Microsoft-hosted parallel jobs of the organisation.
output "hosted_parallel_jobs" {
  value = [
    for limit in data.betterado_resource_limits.example.limits : limit.total_count
    if limit.is_hosted && limit.parallelism_tag == "Private"
  ]
}
