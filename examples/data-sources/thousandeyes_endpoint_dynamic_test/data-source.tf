# Replace with the exact name of an existing dynamic Agent-to-Server Endpoint test.
data "thousandeyes_endpoint_dynamic_test" "existing" {
  test_name = "Webex - Dynamic Agent-to-Server"
}

output "dynamic_endpoint_test_id" {
  value = data.thousandeyes_endpoint_dynamic_test.existing.test_id
}
