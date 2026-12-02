# ECS タスク経由で RDS の MySQL に接続する

手元に Terraform、`tnnl`、Session Manager Plugin、MySQL 8.4 の `mysql` クライアントを用意します。
以下のコマンドはリポジトリのルートから実行します。

## 作成前に確認すること

RDS インスタンスとストレージ、Fargate Spot タスク、パブリック IPv4 アドレス、CloudWatch Logs は課金対象です。RDS 管理のパスワードには Secrets Manager の利用料もかかります。
トンネルを閉じても DB とタスクは稼働を続けます。デモが終わったら最後の手順で削除してください。

Terraform は ECS タスク用のロールを作成します。手元で AWS を呼び出すユーザーまたはロールには、用途に応じて次の IAM 権限を用意してください。

- **環境の作成と削除**には、デモの VPC、ECS、RDS、CloudWatch Logs、IAM ロールを管理する権限と、ECS にロールを渡す `iam:PassRole` が必要です。
  サービスリンクロールを初めて作る場合は `iam:CreateServiceLinkedRole` も許可します。
  RDS にパスワードを管理させるには `secretsmanager:CreateSecret`、`secretsmanager:TagResource`、`kms:DescribeKey` が必要です。
- **ECS タスクの選択**には `ecs:ListClusters`、`ecs:ListTasks`、`ecs:DescribeTasks` を使います。README の `tnnl exec` でシェルを開く場合は対象タスクに `ecs:ExecuteCommand` を許可します。
- **トンネルの開始と終了**には、対象タスクと SSM ドキュメント `AWS-StartPortForwardingSessionToRemoteHost` に `ssm:StartSession`、自分のセッションに `ssmmessages:OpenDataChannel` と `ssm:TerminateSession` を許可します。[Session Manager の IAM ポリシー例](https://docs.aws.amazon.com/systems-manager/latest/userguide/getting-started-restrict-access-quickstart.html)
- **RDS 管理のパスワードの取得**には、`rds:DescribeDBInstances` と、対象のシークレットに対する `secretsmanager:DescribeSecret`、`secretsmanager:GetSecretValue` を使います。[RDS のパスワード管理](https://docs.aws.amazon.com/AmazonRDS/latest/UserGuide/rds-secrets-manager.html)

## デモ環境を作る

すでに MySQL 8.0 のデモを運用している場合は、先に[既存 DB を 8.4 に更新する手順](../terraform/rds-mysql-upgrade.md)を確認してください。

`dev` を検証用の AWS プロファイル名に置き換えます。Terraform が表示する作成計画を確認して `yes` を入力してください。

~~~bash
export AWS_PROFILE=dev
export AWS_REGION=ap-northeast-1
terraform -chdir=terraform init
terraform -chdir=terraform apply
~~~

## トンネルを開いて接続する

ローカルの TCP ポート 13306 が空いていることを確認します。
`rds_address` はホスト名、`rds_port` はポート番号です。従来の `rds_endpoint` には両方が `host:port` 形式で入ります。

~~~bash
tnnl remoteportforward \
  --host "$(terraform -chdir=terraform output -raw rds_address)" \
  --remote-port "$(terraform -chdir=terraform output -raw rds_port)" \
  --local-port 13306
~~~

`example-cluster` を選びます。タスクとコンテナの選択を求められたら、`example-service` のタスクと `example-container` を選んでください。
対象がまだ表示されない場合は、タスクと `ExecuteCommandAgent` が `RUNNING` になってから再実行します。
ポートが開いたら、その端末を開いたまま別の端末で次のコマンドを実行します。

~~~bash
mysql --protocol=TCP --host=127.0.0.1 --port=13306 --user=admin --password \
  --ssl-mode=REQUIRED --execute='SELECT VERSION()'
~~~

プロンプトに DB ユーザー `admin` の現在のパスワードを入力します。RDS 管理のパスワードは、RDS コンソールで DB `example` の「設定」から Secrets Manager のリンクを開き、シークレットの `password` を確認してください。
MySQL のバージョンが表示されたら接続は成功です。

## デモ環境を削除する

`tnnl` の端末で `Ctrl+C` を押し、トンネルを閉じます。
**次の操作で DB インスタンスと保存したデータが消えます。** 最終スナップショットは作成しません（`skip_final_snapshot = true`）。自動バックアップも無効です（`backup_retention_period = 0`）。
削除後にデータを復元するには、事前に手動スナップショットの作成またはエクスポートを完了してください。

作成時と同じ AWS アカウント、リージョン、Terraform のステートを使います。Terraform は ECS サービスを削除してタスクを終了し、ロググループとログ、VPC、IAM ロールも削除します。RDS は管理していたシークレットを DB とともに削除します。

~~~bash
terraform -chdir=terraform destroy
~~~

削除対象を確認して `yes` を入力し、`Destroy complete!` を確認します。手動で残したスナップショットは削除後もストレージ料金の対象です。
