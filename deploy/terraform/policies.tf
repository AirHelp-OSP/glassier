resource "aws_ssm_parameter" "policy" {
  for_each = fileset("${path.module}/policies", "*.yaml")

  name  = "/glassier/policies/${each.value}"
  type  = "String"
  value = file("${path.module}/policies/${each.value}")
}
