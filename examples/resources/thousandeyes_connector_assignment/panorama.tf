resource "thousandeyes_connector_assignment" "panorama" {
  connector_type = "panorama"
  connector_id   = thousandeyes_panorama_connector.example.id
  operation_ids  = ["<webhook_operation_id>"]
}
