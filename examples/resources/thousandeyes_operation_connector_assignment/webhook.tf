resource "thousandeyes_operation_connector_assignment" "webhook" {
  operation_type = "webhooks"
  operation_id   = "<webhook_operation_id>"
  connector_ids  = ["<connector_id>"]
}
