resource "thousandeyes_account_group_quota" "unrelated" {
  organization_id  = "TE_ORG_ID"
  account_group_id = "TE_OTHER_AID"
  value            = 200
}