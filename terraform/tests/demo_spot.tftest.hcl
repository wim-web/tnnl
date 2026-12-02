mock_provider "aws" {
  mock_data "aws_availability_zones" {
    defaults = { names = ["us-east-1a", "us-east-1b"] }
  }
}

# Target each resource on its own so a missing dependency drops out of the plan.
run "spot_association_requires_cluster" {
  command = plan

  plan_options {
    target = [aws_ecs_cluster_capacity_providers.example]
  }

  assert {
    condition     = aws_ecs_cluster_capacity_providers.example.cluster_name == aws_ecs_cluster.example.name
    error_message = "Planning the Spot association must include the new demo cluster."
  }
}

run "demo_service_requires_spot" {
  command = plan

  plan_options {
    target = [aws_ecs_service.example]
  }

  assert {
    condition     = contains(aws_ecs_cluster_capacity_providers.example.capacity_providers, "FARGATE_SPOT")
    error_message = "Planning the demo service must include its cluster's FARGATE_SPOT association."
  }

  assert {
    condition = (
      aws_ecs_service.example.desired_count == 1 &&
      one(aws_ecs_service.example.capacity_provider_strategy).capacity_provider == "FARGATE_SPOT" &&
      one(aws_ecs_service.example.capacity_provider_strategy).weight > 0
    )
    error_message = "The demo service must request one task using FARGATE_SPOT."
  }
}
