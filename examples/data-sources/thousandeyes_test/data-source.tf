data "thousandeyes_test" "api" {
  test_name = "Production API availability"
}

output "test_id" {
  value = data.thousandeyes_test.api.test_id
}
