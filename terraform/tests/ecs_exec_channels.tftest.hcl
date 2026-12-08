mock_provider "aws" {}

run "demo_task_has_only_session_channels" {
  command = plan

  plan_options {
    target = [aws_iam_role_policy.ecs_task_role_policy, aws_ecs_task_definition.example]
  }

  override_resource {
    target          = aws_iam_role.ecs_task_role
    override_during = plan
    values          = { arn = "arn:aws:iam::123456789012:role/demo-task" }
  }

  override_resource {
    target          = aws_iam_role.ecs_task_execution_role
    override_during = plan
    values          = { arn = "arn:aws:iam::123456789012:role/demo-execution" }
  }

  assert {
    condition = (
      aws_ecs_task_definition.example.task_role_arn == aws_iam_role.ecs_task_role.arn &&
      aws_ecs_task_definition.example.execution_role_arn == aws_iam_role.ecs_task_execution_role.arn &&
      aws_iam_role_policy.ecs_task_role_policy.role == aws_iam_role.ecs_task_role.name
    )
    error_message = "The session policy belongs to the task role. The execution role handles logging."
  }

  assert {
    condition = (
      jsondecode(aws_iam_role_policy.ecs_task_role_policy.policy).Version == "2012-10-17" &&
      one(jsondecode(aws_iam_role_policy.ecs_task_role_policy.policy).Statement).Effect == "Allow" &&
      one(jsondecode(aws_iam_role_policy.ecs_task_role_policy.policy).Statement).Resource == "*" &&
      toset(one(jsondecode(aws_iam_role_policy.ecs_task_role_policy.policy).Statement).Action) == toset([
        "ssmmessages:CreateControlChannel", "ssmmessages:CreateDataChannel",
        "ssmmessages:OpenControlChannel", "ssmmessages:OpenDataChannel",
      ])
    )
    error_message = "Grant the task exactly the four Session Manager channel actions."
  }
}
