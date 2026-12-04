# Organisation-scoped feed: <feed_id>/<identity_descriptor>
terraform import betterado_feed_permission.example 00000000-0000-0000-0000-000000000000/vssgp.Uy0xLTktMTIzNDU2Nzg5

# Project-scoped feed: <project_id>/<feed_id>/<identity_descriptor>
terraform import betterado_feed_permission.example 11111111-1111-1111-1111-111111111111/00000000-0000-0000-0000-000000000000/vssgp.Uy0xLTktMTIzNDU2Nzg5
