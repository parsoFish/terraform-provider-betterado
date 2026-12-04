# Import by "<project id>/<team id>"; the mode defaults to "add" and every current administrator is adopted.
terraform import betterado_team_administrators.example 00000000-0000-0000-0000-000000000000/11111111-1111-1111-1111-111111111111

# ...or with the mode: "<project id>/<team id>/<mode>".
terraform import betterado_team_administrators.example 00000000-0000-0000-0000-000000000000/11111111-1111-1111-1111-111111111111/overwrite
