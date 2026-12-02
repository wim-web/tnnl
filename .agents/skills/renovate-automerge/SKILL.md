---
name: renovate-automerge
description: このリポジトリの Renovate PR を調査し、repo固有ルールに従ってマージする時に使う。
---

# Renovate Automerge

この skill は、`wim-web/tnnl` で Renovate が作成した open PR を確認し、以下のルールに従ってマージまたは報告する。

## 対象PR

- 作成者が Renovate の open PR のみを対象にする。
- このリポジトリで観測した Renovate PR author: `app/renovate`, `renovate[bot]`
- commit author として観測した Renovate author: `renovate[bot]`
- base branch が `main` の PR のみを対象にする。
- Dependabot や人間が作成した PR は対象外。

## リポジトリ前提

- remote: `https://github.com/wim-web/tnnl.git`
- default branch: `main`
- Renovate 設定: `renovate.json` は `local>wim-web/renovate-config` を extend している。
- package manager / manifest / lockfile:
  - Go: `go.mod`, `go.sum`
  - aqua: `aqua.yaml`
  - Terraform provider lock: `terraform/.terraform.lock.hcl`
- CI:
  - PR では `.github/workflows/test.yml` が Go、GitHub Actions / release 設定、release script を検証する複数 job を実行する。
  - branch protection は観測時点で未設定。この skill では check 名を固定せず、後述の `CI green` を必須条件として扱う。
- Release:
  - `.github/workflows/release.yml` の起動条件は `main` への push と `workflow_dispatch`。手動起動でジョブが動くのは `main` を選んだときだけ。
  - Release Please が `release-please-config.json` と `.release-please-manifest.json` に従ってリリース PR、タグ、GitHub Release を管理する。
- Infra:
  - `terraform/` に AWS RDS/ECS/network 関連の Terraform ファイルがある。
  - Dockerfile / docker-compose は観測していない。

## 必ず確認すること

- PR title/body
- changed files
- update type
- Renovate がPR本文に載せた release notes / changelog / compatibility notes
- upstream changelog / release notes / migration guide
- 破壊的変更、deprecated API、設定変更、peer dependency変更、runtime要件変更の有無
- 影響範囲: runtime dependency / dev dependency / build tool / CI / Docker / infra / deploy / database
- check status
- merge conflict の有無
- requested changes / 未解決の人間 review comment の有無

## マージしてよいもの

以下を全て満たす PR だけマージしてよい。

- PR author が `app/renovate` または `renovate[bot]`
- open PR
- draft ではない
- base branch が `main`
- merge state が `CLEAN`
- human review が未承認でもよいが、`CHANGES_REQUESTED`、requested changes、未解決の人間 review comment、未解決の人間 comment がない
- 過去の `Renovate automerge review` コメントは、現在の repo-local skill と最新調査で未マージ理由が解消済みなら、未解決の人間 comment として扱わない
- 過去の automation 調査結果を記録した人間 comment も、現在の repo-local skill と最新調査で blocker が解消し、requested changes や具体的な未解決対応要求を含まない場合は、未解決の人間 comment として扱わない。現行の `CHANGES_REQUESTED`、具体的な修正要求、未解決の対応依頼は blocker とする。
- `CI green` の条件を満たす
- Renovate PR body と upstream changelog / release notes / migration guide を確認し、repo の source/build/runtime/deploy support に影響する breaking changes、deprecated API・設定、peer dependency変更、runtime・OS要件変更がない。upstream notes に一般的な toolchain/runtime/OS 変更がある場合は、許可パターン固有の条件で repo への影響を評価する。
- changed files、依存の用途、release notes、CI結果から、この repo への影響範囲が小さいと具体的に説明できる
- changed files が、以下の許可パターンのいずれかだけに収まる

許可パターン:

- `go.mod` と `go.sum` だけを変更する Go module の patch/minor update
  - direct / indirect dependency のどちらも、PR body と upstream notes を確認して低影響と判断できるなら許可する。
  - AWS SDK、Charmbracelet 系、Cobra など runtime dependency でも、API breaking、設定変更、runtime要件変更、deprecated API の利用がなく、`CI green` なら許可する。
  - `module` path、`go` directive、toolchain 指定を変える PR はこのパターンでは許可しない。
- `aqua.yaml` だけを変更する patch/minor update
  - package 名の固定リストでは判断しない。PR body、upstream notes、repo 内の使用箇所を確認し、この repo の build / runtime / release / local tool 実行への影響が低いと具体的に説明できるなら許可する。
  - `golang/go` の patch update は許可する。race detector や cross compile 関連ファイルに差分があっても、release notes に既存コード、module resolution、GoReleaser build、対応 platform への明示的な breaking change、migration、known regression がない場合はマージしてよい。
  - `golang/go` の minor update は、以下を全て満たす場合だけ許可する。
    - 変更が `aqua.yaml` の Go version pin/config など対象と役割が明確なものだけで、`go.mod` の `go` directive / `toolchain`、source/test、migration、`.goreleaser.yml`、workflow、runtime config、OS/arch target、infra/deploy/database 設定を変更しない。
    - upstream 公式 release notes / migration guide を読み、breaking change、deprecated API/設定、削除された runtime setting、runtime/OS 要件を特定し、repo 内の利用箇所、対応 platform、GoReleaser build への影響を確認する。公式 notes に一般的な toolchain/runtime/OS 変更があるだけでは直ちに禁止しないが、repo が明示する support contract を壊さず、source/migration/runtime config の変更が不要で、影響を具体的に説明できる場合だけ許可する。
    - repo 内に deprecated API / removed setting / 影響を受ける runtime config や behavior-sensitive API usage（error text / wire format など）の利用がないか、公式 notes が互換性維持を明記し、repo の利用方法と checks で問題がないことを確認する。GoReleaser の対象 OS/arch と配布条件が PR によって危険に変わらないことも確認する。判断不能、既存 support contract 違反、migration または運用変更が必要な場合は禁止する。
    - `CI green`、`CLEAN`、requested changes なし、未解決の人間 review/comment blocker なしを確認する。
  - `hashicorp/terraform` は CLI pin の patch/minor update だけ許可する。Terraform code、provider lock、state、provider behavior に影響する変更を伴う場合はマージしない。
- `.github/workflows/test.yml` または `.github/workflows/release.yml` だけを変更する GitHub Actions / CI / release tool の patch/minor update
  - action は commit SHA pin のままで、Renovate が付ける version comment も新しい version と対応していること。
  - workflow の trigger、permissions、secrets、release args、artifact publish 先を変える PR はマージしない。
  - GoReleaser action の patch/minor update は、action release notes に breaking changes や required input / permission changes がなければ許可する。
- `terraform/.terraform.lock.hcl` だけを変更する Terraform provider の patch/minor update
  - provider release notes を確認し、既存 `terraform/*.tf` の resource / data source に破壊的変更、deprecated attribute、state migration、権限追加がないと判断できる場合だけ許可する。
  - `.tf` ファイルを変更する PR はこのパターンでは許可しない。
- security update
  - patch/minor update で、上記いずれかの許可パターンに収まり、breaking changes や運用変更がないと確認できる場合は許可する。

## マージしてはいけないもの

以下のいずれかに該当する PR はマージせず、理由を報告する。

- PR author が `app/renovate` または `renovate[bot]` ではない
- draft PR
- base branch が `main` ではない
- merge conflict がある、または merge state が `CLEAN` ではない
- `CI green` の条件を満たさない
- requested changes、未解決の人間 review comment、未解決の人間 comment がある
- major update
- `go.mod` の `module` path、`go` directive、toolchain 指定を変更する PR
- source code、test code、migration、Terraform code を変更する PR
- runtime dependency / framework / AWS SDK / CLI 挙動への影響が大きい、または低影響と説明できない PR
- Terraform code、AWS infra、state、provider behavior、RDS/ECS/network への影響が大きい、または低影響と説明できない PR
- `.goreleaser.yml`、release args、workflow trigger、permissions、secrets、artifact publish に関係する PR
- Docker image / Dockerfile / docker-compose に関係する PR
- database / migration / RDS に関係する PR
- changelog / release notes / migration guide を確認できず、影響範囲を判断できない PR
- repo の source/build/runtime/deploy support に影響する breaking changes / deprecated API・設定 / peer dependency変更 / runtime・OS要件変更 / 設定変更がある、またはその影響を確認できない PR
- この skill の「マージしてよいもの」に明記されていない PR

マージしない Renovate PR がある場合:

- 最終報告だけで済ませてはいけない。対象 PR に GitHub comment で未マージ理由を残す。
- コメントには、確認した upstream release notes / changelog / migration guide のどの内容がこの skill の禁止条件に該当したかを具体的に書く。
- `CI green` でもマージしない場合は、check 成功だけでは許可条件を満たさない理由を書く。
- comment 投稿に失敗した場合は、マージせず、投稿に失敗したことと理由を最終報告に含める。

## CI green

check、workflow、job の表示名は固定しない。workflow や job の分割・名称変更だけで、この skill の更新を必要としないようにする。

1. `gh pr checks <PR番号> --json name,bucket,state,workflow,link` と PR の `statusCheckRollup` を取得する。
2. branch protection の required checks を取得できる場合は、その全てが存在して `SUCCESS` であることを確認する。
3. PR に紐づく check が 1 件以上存在し、required 以外も含む全 check run / status context が `SUCCESS` の場合だけ `CI green` と判定する。
4. check が 0 件、required check が欠落、または `PENDING`、`QUEUED`、`IN_PROGRESS`、`FAILURE`、`ERROR`、`CANCELLED`、`TIMED_OUT`、`ACTION_REQUIRED`、`SKIPPED`、`NEUTRAL`、`STALE`、`STARTUP_FAILURE` のいずれかが 1 件でもあればマージしない。
5. check 名、workflow 名、job 名が前回実行時と異なることだけを blocker にしてはいけない。

現在の `.github/workflows/test.yml` は複数 job を実行するが、それらの名前は判定条件ではない。

## マージ方法

- `gh pr merge <PR番号> --squash --delete-branch` を使う。
- merge commit や rebase merge は使わない。
- squash commit message は Renovate の PR title を基本にし、不要な手編集をしない。
- open な Renovate PR を全て確認してから、マージ可能と判断した PR を順にマージする。
- 1 件マージするたびに、open な Renovate PR を再取得し、merge state / check status / review・comment 状態を再評価する。
- merge state が `UNKNOWN` の PR は少し待って再取得する。最終判断時点でも `UNKNOWN` なら、確認できなかったことを未マージ理由に記録する。
- マージ試行が失敗した場合も、最後に open な Renovate PR を再取得する。`DIRTY` / `BLOCKED` / `UNKNOWN` から `CLEAN` に変わり、許可条件を満たした PR があればマージ手順に戻る。

## マージ後のリリース確認

1. マージした Renovate PR ごとに、PR 番号を `pr` に設定して squash SHA と push の run を特定する。

   ```sh
   renovate_sha=$(gh pr view "$pr" --json mergeCommit --jq .mergeCommit.oid)
   gh run list --workflow release.yml --branch main --event push --commit "$renovate_sha" --json databaseId,headSha,url
   ```

2. `release-please` ジョブのログで、対象コミットから作成・更新したリリース PR を確認する。run が開始前にキャンセルされた場合は、対象コミットを含む次の `main` の run を確認する。新しい配布対象のタグがなければ配布ジョブは起動しない。リリース PR が open なら URL と「マージ待ち」を、対象コミットがなければ「配布なし」を報告する。
3. 担当者がリリース PR を `main` にマージすると、そのマージ SHA への push で `Release` が起動する。リリース PR 番号を `release_pr` に設定し、対応する run を特定する。

   ```sh
   release_sha=$(gh pr view "$release_pr" --json mergeCommit --jq .mergeCommit.oid)
   gh run list --workflow release.yml --branch main --event push --commit "$release_sha" --json databaseId,headSha,url
   ```

   後続の push や手動起動がこの PR を処理した場合は、`Release` の履歴からこの PR のタグを作成した run を開く。`headSha` は push 後または手動起動時の `main` の SHA を示す。
4. Release Please がドラフトとタグを作成したら、タグのコミット SHA に対するテスト結果と配布ジョブの checkout SHA を確認する。タグ名を `tag` に設定し、リリース PR のマージ SHA と照合する。

   ```sh
   tag_sha=$(gh api "repos/wim-web/tnnl/commits/tags/$tag" --jq .sha)
   test "$tag_sha" = "$release_sha" && gh api "repos/wim-web/tnnl/compare/$renovate_sha...$tag_sha" --jq .status
   ```

   比較結果が `ahead` または `identical` の場合だけ、その Renovate PR を含む配布として扱う。
5. 配布ジョブは同じ SHA からビルドし、4 環境のアーカイブ・実行形式・チェックサムと Linux amd64 の実行結果を検証する。すべてのファイルをドラフトにアップロードしてから公開する。`gh release view "$tag" --json tagName,isDraft,assets,url` で公開済みであること、および `checksums.txt` と Darwin/Linux × amd64/arm64 の全 4 アーカイブがそろうことを確認する。
6. 配布バイナリの依存や Go のビルドバージョンを更新した場合は、`gh release view --json tagName --jq .tagName` で確認済みのタグが最新であることを確かめてから `tnnl update` を実行する。`tnnl version` の出力をタグの先頭の `v` を除いた値と照合する。CI や Terraform のツール更新だけの場合や配布待ちの場合は、ローカル更新を見送った理由を報告する。

### 失敗したジョブの再実行

元の run の URL と失敗したステップを報告する。復旧する担当者は、元の run の ID を `run_id` に設定し、次のコマンドで再実行対象の `databaseId` を調べる。

```sh
gh run view "$run_id" --json jobs --jq '.jobs[] | {name, databaseId, conclusion}'
```

- リリース PR やドラフトの作成中に失敗した場合は、元の run の `release-please` のログで作成済みのタグ・ドラフトを確認する。
- タグ作成後にテスト、ビルド、検証、アップロードが失敗した場合は、元の run の失敗ジョブを再実行できる。最初から復旧する場合は、対象がドラフトであることと手順 4 の SHA を確認し、次を実行する。

```sh
gh workflow run release.yml --ref main -f tag="$tag"
```

タグ指定の手動起動は既存ドラフトを使い、同じコミットのテストと配布をやり直す。公開済みリリースの資産は上書きしない。元のジョブだけを再実行する場合は、その `databaseId` を指定して `gh run rerun --job "$job_id"` を実行する。復旧後は手順 4、5 で SHA と成果物を再確認する。

## 報告

作業後に以下を日本語で報告する。

- マージした PR: PR 番号、title、merge method
- マージしなかったが対応が必要な PR: PR 番号、title、理由、未マージ理由コメントの URL
- 既に同等内容の未マージ理由コメントがある PR: comment skipped として扱い、既存コメント URL を報告
- マージしなかったが人間確認が必要な Renovate PR には、コメント投稿の有無に関係なく `renovate-needs-manual-review` を付ける。既に同等内容の comment がある場合も、重複コメントは投稿せず label は付ける。
- merge state の一時的な `UNKNOWN`、tooling の一時的な失敗など、次回 automation run で再評価すればよいだけの PR には `renovate-needs-manual-review` を付けない。既に付いている場合は外す。
- リリース PR と run の URL、イベントと `headSha`、配布したタグとコミット SHA、成果物の確認結果。失敗時は再実行対象のジョブを記す。
- `tnnl update` の結果と更新後の `tnnl version`、または更新を見送った理由。
- 対象となる Renovate PR がなかった場合: 対象なしと報告
- check や review 状態が判断できなかった場合: マージせず、確認できなかった項目を報告

## PR コメント

- マージしなかった Renovate PR には、調査結果を PR 上に残す価値がある場合だけコメントする。
- コメントする場合は、確認した release notes / changelog、影響範囲、マージしなかった具体理由、人間に確認してほしい点を簡潔に含める。
- 既に同等内容の comment がある場合は、重複コメントを投稿せず comment skipped として扱い、既存コメント URL を報告する。
- マージしなかったが人間確認が必要な Renovate PR には、コメント投稿の有無に関係なく `renovate-needs-manual-review` を付ける。既に同等内容の comment がある場合も、重複コメントは投稿せず label は付ける。
- merge state の一時的な `UNKNOWN`、tooling の一時的な失敗など、次回 automation run で再評価すればよいだけの PR には `renovate-needs-manual-review` を付けない。既に付いている場合は外す。

## 禁止操作

- Renovate branch に commit や push をしない。
- PR を close しない。
- Renovate の rebase checkbox を操作しない。
- この skill に明記されていない条件の PR はマージしない。
- リリース PR のマージは担当者に、リリースタグの作成は Release Please に任せる。タグを手動で push したり付け替えたりしない。
