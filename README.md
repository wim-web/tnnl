# tnnl

`tnnl`は、Amazon ECSの実行中タスクとコンテナを対話的に選び、ECS Execや
ポートフォワードを開始するCLIです。

ECS 環境の準備から試す場合は、[Terraform デモの作成、RDS への接続、後片付けの手順](docs/terraform-demo.md)を参照してください。

## Quickstart

次のものを用意してください。

- Go 1.25以降
- AWSの認証情報とRegion
- [Session Manager Plugin](https://docs.aws.amazon.com/systems-manager/latest/userguide/session-manager-working-with-install-plugin.html)
- ECS Execが有効なECSタスク

~~~bash
go install github.com/wim-web/tnnl@latest

export AWS_PROFILE=dev
export AWS_REGION=ap-northeast-1

tnnl exec
~~~

cluster、実行可能なtask、containerを順に選び、`Enter`で確定します。
`/` で絞り込んだ場合は、最初の `Enter` でフィルターを適用し、次の `Enter` で選択を確定します。
`Ctrl+C`でいつでも選択を中止できます。一覧の閲覧中は`q`でも中止できます。
`Esc`を押すと、編集中または適用中のフィルターを解除し、フィルターがない一覧では選択を中止します。

利用できるコマンドとオプションはhelpを参照してください。

~~~bash
tnnl --help
tnnl exec --help
~~~

ビルド済みバイナリは[GitHub Releases](https://github.com/wim-web/tnnl/releases)からも
ダウンロードできます。対応対象はDarwin/Linuxのamd64/arm64です。

### Terraform サンプルの MySQL に接続する

`terraform/` の RDS インスタンスは、デモ ECS タスクのセキュリティグループからのみ
TCP 3306 への接続を受け付けます。サンプルの作成後、リポジトリのルートで次を実行し、
`example-cluster` のタスクと `example-container` を選びます。

~~~bash
rds_endpoint=$(terraform -chdir=terraform output -raw rds_endpoint)
tnnl remoteportforward --host "${rds_endpoint%:*}" --remote-port 3306 --local-port 13306
~~~

RDS が `admin` のパスワードを生成し、Secrets Manager に保存します。RDS コンソールで
DB インスタンス `example` の設定を開き、マスター認証情報の ARN から現在のパスワードを
確認します。別のターミナルで次を実行し、プロンプトにパスワードを入力します。

~~~bash
mysql --host=127.0.0.1 --port=13306 --user=admin --password
~~~

## SSMエンドポイント

ECS Execとポートフォワードでは、SSMクライアントが選んだカスタムURLをプラグインに渡します。
URLは `AWS_ENDPOINT_URL_SSM`、`AWS_ENDPOINT_URL`、またはAWSプロファイルの
`endpoint_url`（SSM用の `services` 設定を含む）で指定できます。

`AWS_IGNORE_CONFIGURED_ENDPOINT_URLS=true` でカスタムURLを無効にした場合や、
URLの指定がない場合、Session Manager Plugin 1.2.889.0はリージョンと
FIPS・デュアルスタックの設定から接続先を決めます。
SSMのSDKは、カスタムURLとFIPSまたはデュアルスタックを併用するとエラーを返します。
[プラグインが再接続時に使うSSM設定](https://github.com/aws/session-manager-plugin/blob/1.2.889.0/src/sessionmanagerplugin/session/sessionhandler.go#L136-L149)

## Update

最新releaseへ更新するには、次を実行します。

~~~bash
tnnl update
~~~

実行ファイルの読み取り権限、配置先ディレクトリへの書き込み権限、
GitHub Releasesへのネットワークアクセスが必要です。

`tnnl update` はインストール済みの版より古いリリースへの更新を拒否します。
Goの擬似バージョンもセマンティックバージョンとして比較します。`dev` ビルドからはリリース版に更新できます。
置換の直前に更新対象のファイルと版を確認し、どちらかが変わっていれば更新を中止します。
その場合は `tnnl version` で現在の版を確認し、必要に応じて更新を再実行してください。

以前の版に戻すには、使用したいタグを明示してインストールしてください。
たとえば、Goでインストールした場合は `go install github.com/wim-web/tnnl@v0.6.39` のようにタグを指定します。
配布バイナリを使っている場合は、そのタグのアーカイブを選び、同じリリースの `checksums.txt` で検証してから置き換えてください。
