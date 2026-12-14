resource "thousandeyes_account_group_quota" "example" {
  organization_id  = "12345"
  account_group_id = "67890"
  value            = 100
}