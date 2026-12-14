# Replace with the exact name of an existing scheduled Endpoint test.
data "thousandeyes_endpoint_scheduled_test" "existing" {
  test_name = "Production endpoint test"
}

output "scheduled_endpoint_test_id" {
  value = data.thousandeyes_endpoint_scheduled_test.existing.test_id
}
