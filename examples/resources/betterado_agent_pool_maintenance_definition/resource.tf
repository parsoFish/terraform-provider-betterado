resource "betterado_agent_pool" "example" {
  name = "example-pool"
}

# Clean stale working directories off the pool's agents every Monday and
# Friday at 03:30 UTC, on at most a quarter of the agents at a time.
resource "betterado_agent_pool_maintenance_definition" "example" {
  pool_id = betterado_agent_pool.example.id

  enabled                              = true
  job_timeout_in_minutes               = 60
  max_concurrent_agents_percentage     = 25
  working_directory_expiration_in_days = 7
  number_of_history_records_to_keep    = 10

  days_to_build = ["monday", "friday"]
  start_hours   = 3
  start_minutes = 30
  time_zone_id  = "UTC"
}
