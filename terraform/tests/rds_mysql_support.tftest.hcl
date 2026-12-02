mock_provider "aws" {
  mock_data "aws_availability_zones" {
    override_during = plan
    defaults = {
      names = ["ap-northeast-1a", "ap-northeast-1c"]
    }
  }
}

run "new_mysql_demo_uses_standard_support" {
  command = plan

  plan_options {
    target = [aws_db_instance.mysql]
  }

  assert {
    condition = (
      aws_db_instance.mysql.engine == "mysql" &&
      aws_db_instance.mysql.engine_version == "8.4" &&
      aws_db_instance.mysql.parameter_group_name == "default.mysql8.4"
    )
    error_message = "新規デモには MySQL 8.4 と default.mysql8.4 を指定してください。"
  }

  assert {
    condition     = aws_db_instance.mysql.engine_lifecycle_support == "open-source-rds-extended-support-disabled"
    error_message = "新規デモの RDS Extended Support を無効にしてください。"
  }

  assert {
    condition     = aws_db_instance.mysql.allow_major_version_upgrade != true
    error_message = "既存 DB のメジャーアップグレードは個別に計画してください。"
  }
}
