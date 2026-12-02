mock_provider "aws" {
  mock_data "aws_availability_zones" {
    defaults = { names = ["ap-northeast-1a", "ap-northeast-1c"] }
  }
}

override_resource {
  target          = aws_security_group.example
  override_during = plan
  values          = { id = "sg-00000000000000001" }
}

override_resource {
  target          = aws_security_group.rds_sg
  override_during = plan
  values          = { id = "sg-00000000000000002" }
}

run "private_mysql_through_demo_tasks" {
  command = plan

  assert {
    condition     = aws_db_instance.mysql.manage_master_user_password == true && aws_db_instance.mysql.password == null
    error_message = "RDS must manage the master password in Secrets Manager."
  }

  assert {
    condition = (
      aws_db_instance.mysql.publicly_accessible == false &&
      toset(aws_db_instance.mysql.vpc_security_group_ids) == toset([aws_security_group.rds_sg.id])
    )
    error_message = "The private database must use only the demo RDS security group."
  }

  assert {
    condition = (
      contains(one(aws_ecs_service.example.network_configuration).security_groups, aws_security_group.example.id) &&
      length(aws_security_group.rds_sg.ingress) == 1 &&
      alltrue([for rule in aws_security_group.rds_sg.ingress :
        rule.protocol == "tcp" && rule.from_port == 3306 && rule.to_port == 3306 &&
        toset(rule.security_groups) == toset([aws_security_group.example.id]) &&
        length(coalesce(rule.cidr_blocks, [])) == 0 && length(coalesce(rule.ipv6_cidr_blocks, [])) == 0 &&
        length(coalesce(rule.prefix_list_ids, [])) == 0 && rule.self != true
      ])
    )
    error_message = "Only the demo ECS task security group may reach MySQL on TCP port 3306."
  }
}

run "port_forward_outputs" {
  command = plan

  override_resource {
    target          = aws_db_instance.mysql
    override_during = plan
    values = {
      address  = "demo.example.invalid"
      port     = 3307
      endpoint = "demo.example.invalid:3307"
    }
  }

  assert {
    condition = (
      output.rds_address == "demo.example.invalid" &&
      output.rds_port == 3307 &&
      output.rds_endpoint == "demo.example.invalid:3307"
    )
    error_message = "The forwarding command takes the RDS address and port separately. The original endpoint output includes both."
  }
}
