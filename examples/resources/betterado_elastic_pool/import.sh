# An elastic pool is imported by the id of its agent pool.
terraform import betterado_elastic_pool.example 42

# Add the project to also record the project of the pool's queue (project_id and agent_queue_id).
terraform import betterado_elastic_pool.example 00000000-0000-0000-0000-000000000000/42
