terraform {
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.55.0"
    }
  }
}

# 現在のリージョンを取得
data "aws_region" "current" {}

# 現在のリージョンで利用可能な通常のアベイラビリティゾーンを取得
data "aws_availability_zones" "available" {
  state = "available"

  filter {
    name   = "zone-type"
    values = ["availability-zone"]
  }
}
