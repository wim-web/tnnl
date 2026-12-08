mock_provider "aws" {
  mock_data "aws_availability_zones" {
    override_during = plan
    defaults        = { names = ["ap-northeast-1a", "ap-northeast-1c"] }
  }
}

variables {
  zone_catalog = {
    "ap-northeast-1-tpe-1a" = { state = "available", zone-type = "local-zone" }
    "ap-northeast-1a"       = { state = "available", zone-type = "availability-zone" }
    "ap-northeast-1b"       = { state = "impaired", zone-type = "availability-zone" }
    "ap-northeast-1c"       = { state = "available", zone-type = "availability-zone" }
  }
}

override_resource {
  target          = aws_subnet.example
  override_during = plan
  values          = { id = "subnet-00000000000000001" }
}

override_resource {
  target          = aws_subnet.example2
  override_during = plan
  values          = { id = "subnet-00000000000000002" }
}

run "regional_subnets" {
  command = plan

  # The mock returns names verbatim. Check that the configured EC2 query
  # would return those names from a region with an enabled Local Zone.
  assert {
    condition = data.aws_availability_zones.available.names == sort([
      for name, zone in var.zone_catalog : name
      if zone.state == data.aws_availability_zones.available.state && alltrue([
        for filter in data.aws_availability_zones.available.filter : contains(filter.values, zone[filter.name])
      ])
    ])
    error_message = "The zone lookup must select only available regional Availability Zones."
  }

  assert {
    condition = (
      toset(aws_db_subnet_group.default.subnet_ids) == toset([aws_subnet.example.id, aws_subnet.example2.id]) &&
      toset([aws_subnet.example.availability_zone, aws_subnet.example2.availability_zone]) == toset(data.aws_availability_zones.available.names)
    )
    error_message = "The RDS subnet group must cover both regional Availability Zones."
  }

  assert {
    condition = (
      length(one(aws_ecs_service.example.network_configuration).subnets) > 0 &&
      length(setsubtract(one(aws_ecs_service.example.network_configuration).subnets, aws_db_subnet_group.default.subnet_ids)) == 0
    )
    error_message = "The ECS service must use subnets in the regional Availability Zones."
  }
}
