# セキュリティグループの作成
resource "aws_security_group" "example" {
  vpc_id = aws_vpc.example.id

  egress {
    from_port   = 0
    to_port     = 0
    protocol    = "-1"
    cidr_blocks = ["0.0.0.0/0"]
  }
}

# ECS クラスターの作成
resource "aws_ecs_cluster" "example" {
  name = "example-cluster"
}

resource "aws_ecs_cluster_capacity_providers" "example" {
  cluster_name       = aws_ecs_cluster.example.name
  capacity_providers = ["FARGATE_SPOT"]
}

# ECS タスク定義
resource "aws_ecs_task_definition" "example" {
  family                   = "example-task"
  network_mode             = "awsvpc"
  requires_compatibilities = ["FARGATE"]
  cpu                      = "256"
  memory                   = "512"
  execution_role_arn       = aws_iam_role.ecs_task_execution_role.arn
  task_role_arn            = aws_iam_role.ecs_task_role.arn


  container_definitions = jsonencode([{
    name      = "example-container"
    image     = "alpine:latest"
    essential = true
    command   = ["sh", "-c", "tail -f /dev/null"]
    logConfiguration = {
      logDriver = "awslogs"
      options = {
        "awslogs-group"         = aws_cloudwatch_log_group.example.name
        "awslogs-region"        = data.aws_region.current.region
        "awslogs-stream-prefix" = "ecs"
      }
    }
  }])
}

# ECS サービスの作成
resource "aws_ecs_service" "example" {
  name            = "example-service"
  cluster         = aws_ecs_cluster.example.id
  task_definition = aws_ecs_task_definition.example.arn
  desired_count   = 1

  # デモはコストを抑えるため Spot 専用。容量不足や中断でタスクが稼働していない間は tnnl で接続できない。
  capacity_provider_strategy {
    capacity_provider = "FARGATE_SPOT"
    weight            = 1
    base              = 1
  }

  network_configuration {
    assign_public_ip = true
    subnets          = [aws_subnet.example.id]
    security_groups  = [aws_security_group.example.id]
  }

  enable_execute_command = true

  depends_on = [aws_ecs_cluster_capacity_providers.example]
}

# ECS はタスク実行ロール (executionRoleArn) を使い、awslogs でコンテナログを CloudWatch Logs に送信する。
resource "aws_iam_role" "ecs_task_execution_role" {
  name = "ecsTaskExecutionRole-example"

  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Action = "sts:AssumeRole"
      Effect = "Allow"
      Principal = {
        Service = "ecs-tasks.amazonaws.com"
      }
    }]
  })
}

resource "aws_iam_role_policy_attachment" "ecs_task_execution_role_policy" {
  role       = aws_iam_role.ecs_task_execution_role.name
  policy_arn = "arn:aws:iam::aws:policy/service-role/AmazonECSTaskExecutionRolePolicy"
}

# タスク内の SSM エージェントはタスクロール (taskRoleArn) を使い、ECS Exec とポート転送のチャネルを開く。
resource "aws_iam_role" "ecs_task_role" {
  name = "ecsTaskRole-example"

  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Action = "sts:AssumeRole"
      Effect = "Allow"
      Principal = {
        Service = "ecs-tasks.amazonaws.com"
      }
    }]
  })
}

resource "aws_iam_role_policy" "ecs_task_role_policy" {
  name   = "ecs-exec-channels"
  role   = aws_iam_role.ecs_task_role.name
  policy = file("${path.module}/ecs-exec-channels.json")
}

# CloudWatch Logs Groupの作成
resource "aws_cloudwatch_log_group" "example" {
  name              = "/ecs/example-task"
  retention_in_days = 7
}


