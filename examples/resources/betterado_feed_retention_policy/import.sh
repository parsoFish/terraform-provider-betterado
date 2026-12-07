# Import the retention policy of an org-scoped feed by the feed ID...
terraform import betterado_feed_retention_policy.example 00000000-0000-0000-0000-000000000000

# ...or of a project-scoped feed by "<project ID>/<feed ID>" (both UUIDs).
terraform import betterado_feed_retention_policy.example 11111111-1111-1111-1111-111111111111/00000000-0000-0000-0000-000000000000
