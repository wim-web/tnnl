# RDS for MySQL 8.0 から 8.4 への更新

新規デモの `terraform plan` では、`aws_db_instance.mysql` の `engine_version` は `8.4`、
`parameter_group_name` は `default.mysql8.4` になる。RDS の標準サポート終了日は
MySQL 8.0 が 2026 年 7 月 31 日、8.4 が 2029 年 7 月 31 日。
8.4 用のパラメータグループのファミリーは `mysql8.4`。
[RDS のサポート期間](https://docs.aws.amazon.com/AmazonRDS/latest/UserGuide/MySQL.Concepts.VersionMgmt.html#MySQL.Concepts.VersionMgmt.ReleaseCalendar)・[MySQL のパラメータ](https://docs.aws.amazon.com/AmazonRDS/latest/UserGuide/Appendix.MySQL.Parameters.html)

同じ plan の `engine_lifecycle_support` は `open-source-rds-extended-support-disabled` になる。
この設定は、有償の RDS Extended Support への自動加入を防ぐ。
選択した系列の標準サポートが終了すると、RDS はこの設定での新規作成を拒否する。
[CreateDBInstance の EngineLifecycleSupport](https://docs.aws.amazon.com/AmazonRDS/latest/APIReference/API_CreateDBInstance.html#API_CreateDBInstance_RequestParameters)

AWS プロバイダーをインストール済みなら、リポジトリのルートで次のコマンドを実行すると、
モックを使って新規作成の plan を確認できる。

```sh
terraform -chdir=terraform test -filter=tests/rds_mysql_support.tftest.hcl -verbose
```

## 既存 DB をメンテナンス時間帯に更新する

1. 対象 DB のリージョンと現在の 8.0 のマイナーバージョンを確認する。
   RDS がそのバージョンの更新先として表示する `8.4.x` を選ぶ。
   独自のパラメータがあれば、8.4 でも必要な設定を `mysql8.4` ファミリーのグループに移す。
   [RDS のアップグレード対象バージョン](https://docs.aws.amazon.com/AmazonRDS/latest/UserGuide/USER_UpgradeDBInstance.MySQL.html)
2. 手動スナップショットを別の識別子の検証用 DB に復元し、選んだバージョンへの更新を試す。
   RDS の事前チェック、アプリからの接続と読み書きを確認する。
   標準サポート終了後の 8.0 を復元する場合、延長サポートを選ぶと料金が発生する。
   無効にすると RDS はサポート中の版への更新を試みるが、事前チェックで失敗すると延長サポートの料金が発生する。
   [MySQL の事前チェック](https://docs.aws.amazon.com/AmazonRDS/latest/UserGuide/USER_UpgradeDBInstance.MySQL.Major.html)・[延長サポートと復元](https://docs.aws.amazon.com/AmazonRDS/latest/UserGuide/extended-support-restoring-db-instance.html)
3. 対象 DB 専用の Terraform 変更で、`engine_version` と `parameter_group_name` に検証済みの値を指定する。
   この更新に限り `allow_major_version_upgrade = true` とし、`apply_immediately = false` を指定する。
   延長サポートの設定はこの段階では現在の値を維持する。
   `terraform plan` で対象 DB の変更が `update in-place` であることを確認する。置換や削除があれば適用を止める。
4. 更新中の停止時間を確保する。作業直前に手動スナップショットを取得し、状態が `available` になってから更新を予約する。
   メンテナンス後に実際のエンジンバージョン、パラメータグループ、アプリからの接続を確認する。
5. 8.4 の稼働を確認したら、まだ延長サポートに加入している DB は `ModifyDBInstance` の
   `EngineLifecycleSupport` を `open-source-rds-extended-support-disabled` に変更する。
   `DescribeDBInstances` で実際の値を確認し、Terraform の設定も同じ値に揃える。
   `allow_major_version_upgrade` を `false` に戻し、plan にこのフラグを戻す変更だけが残ることを確認して適用する。
   [ModifyDBInstance](https://docs.aws.amazon.com/AmazonRDS/latest/APIReference/API_ModifyDBInstance.html)・[延長サポートの加入状況の確認](https://docs.aws.amazon.com/AmazonRDS/latest/UserGuide/extended-support-viewing.html)

復旧が必要な場合は、作業直前のスナップショットから別の DB に復元する。
スナップショット取得後の書き込みを照合し、復元先でデータと動作を確認してから接続先を切り替える。
[アップグレード後の復元](https://docs.aws.amazon.com/AmazonRDS/latest/UserGuide/USER_UpgradeDBInstance.MySQL.html)
