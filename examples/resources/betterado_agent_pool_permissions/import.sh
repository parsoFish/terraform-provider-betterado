# <token>/<principal>: the token is AgentPools/<pool id>, or
# AgentQueues/<project id>[/<queue id>], and the principal is the group's or
# user's subject descriptor.
terraform import betterado_agent_pool_permissions.pool AgentPools/12/vssgp.Uy0xLTktMTU1MTM3NDI0NQ
terraform import betterado_agent_pool_permissions.queue AgentQueues/00000000-0000-0000-0000-000000000000/345/vssgp.Uy0xLTktMTU1MTM3NDI0NQ
