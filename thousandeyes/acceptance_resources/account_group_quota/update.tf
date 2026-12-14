resource "thousandeyes_account_group_quota" "primary" {
  organization_id  = "TE_ORG_ID"
  account_group_id = "TE_AID"
  value            = 150
}
