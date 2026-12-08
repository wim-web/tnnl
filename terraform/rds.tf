# デモ ECS タスクからの MySQL 接続を許可
resource "aws_security_group" "rds_sg" {
  vpc_id = aws_vpc.example.id
  name   = "rds-sg-example"

  ingress {
    from_port       = 3306
    to_port         = 3306
    protocol        = "tcp"
    security_groups = [aws_security_group.example.id]
  }

  egress {
    from_port   = 0
    to_port     = 0
    protocol    = "-1"
    cidr_blocks = ["0.0.0.0/0"]
  }
}

# RDSインスタンスの作成 (最小サイズのdb.t4g.micro)
resource "aws_db_instance" "mysql" {
  allocated_storage    = 20 # ストレージサイズ (GiB)
  engine               = "mysql"
  engine_version       = "8.4"
  parameter_group_name = "default.mysql8.4"
  instance_class       = "db.t4g.micro"
  identifier           = "example"
  skip_final_snapshot  = true

  username                    = "admin"
  manage_master_user_password = true

  # 既存 DB の更新手順は rds-mysql-upgrade.md を参照。
  engine_lifecycle_support    = "open-source-rds-extended-support-disabled"
  allow_major_version_upgrade = false

  # ネットワーク設定
  vpc_security_group_ids = [aws_security_group.rds_sg.id]
  db_subnet_group_name   = aws_db_subnet_group.default.name

  # デモでは自動バックアップを無効にする。
  backup_retention_period = 0

  # マルチAZ配置をオフ (テスト環境や低コストにするため)
  multi_az = false

  # RDSインスタンスのパブリックアクセスを無効化
  publicly_accessible = false

  # タグの追加
  tags = {
    Name = "my-rds-instance"
  }
}

# RDS Subnet Groupの作成
resource "aws_db_subnet_group" "default" {
  subnet_ids = [aws_subnet.example.id, aws_subnet.example2.id]

  tags = {
    Name = "default"
  }
}

output "rds_endpoint" {
  value = aws_db_instance.mysql.endpoint
}

output "rds_address" {
  value = aws_db_instance.mysql.address
}

output "rds_port" {
  value = aws_db_instance.mysql.port
}
