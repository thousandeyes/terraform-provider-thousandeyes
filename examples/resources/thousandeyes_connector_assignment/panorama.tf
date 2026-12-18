resource "thousandeyes_connector_assignment" "panorama" {
  connector_type = "panorama"
  connector_id   = thousandeyes_panorama_connector.example.id
  operation_ids  = ["<existing_compatible_agent_operation_id>"]
}
