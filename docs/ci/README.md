# ssmm の CI とリリース

PR の検査と公開前の検査は同じ CI ワークフローを使う。Linux と macOS の実行ファイルを配布する場合は Release を起動する。

## 他リポジトリからの起動

外部の定期処理は Actions の書き込み権限を使い、[release.yml](../../.github/workflows/release.yml) に workflow_dispatch を送る。対象ブランチは main で、実行時刻は呼び出し元で管理する。

| mode | 判定と公開 |
| --- | --- |
| check | 対象 SHA で週次の判定を行う。公開候補があってもテスト、ビルド、公開には進まない |
| weekly | 互換性のある依存更新だけなら、次の patch をテストして公開する。公開直前に main が進んでいれば見送る |

呼び出し元は実行 ID で終了状態を追跡する。成功した試行の result.json には mode、sha、previous、version、decision、reason、url が入る。初回の成果物名は release-result-1 で、再実行時は末尾を試行番号に置き換える。保存期間は 14 日間である。

## リポジトリ内で起動する処理

### PR と main の CI

[CI](../../.github/workflows/test.yml) の test ジョブは pull_request と main への push で動く。[Renovate](../../renovate.json) が作成した PR も同じ検査を受ける。

1. .github/release/ 配下でリリース判定の Python テストを実行する。
2. Go の全パッケージをテストし、ログに成功したテストが 1 件以上あることを確認する。
3. [GoReleaser](../../.goreleaser.yaml) でスナップショットをビルドする。CI だけでは配布物を公開しない。

ローカルでのテストとスナップショットの確認方法は [開発ガイド](../development/README.md) を参照する。

### 公開の判定と配布

Release は plan ジョブで公開の要否を判定し、公開時に workflow_call で配布処理を呼び出す。

| ワークフロー | 条件と役割 |
| --- | --- |
| [release.yml](../../.github/workflows/release.yml) | 起動条件の検証後に履歴を読み、前回の安定版、候補版、判定、理由を返す |
| [release-publish.yml](../../.github/workflows/release-publish.yml) | 判定が candidate かつ mode が check 以外の場合に CI を呼び出し、検証したバイナリを GitHub Release に添付する |

[依存更新の判定](../../.github/release/impact.py) では go.mod のモジュールとツールチェーンを前回の安定版と比較する。テスト専用の依存や間接依存の互換更新も候補になる。go.sum だけの変更は skipped、実装やビルド設定の変更、互換性を確認できない更新は manual になる。

ビルドジョブは読み取り権限で GoReleaser を実行し、実行ファイル 4 件と checksums.txt を作る。[公開ジョブ](../../.github/release/publish.py) は受け取った配布物とタグの参照先を照合し、contents の書き込み権限で公開する。完了は decision が published であることと、url が指す GitHub Release で確認する。タグ作成後に失敗した場合は、対象 SHA、下書き、添付ファイルのチェックサムを照合し、不足分だけを手動で復旧する。

### 手動での起動

Actions の Release で main と check を選ぶと、公開せずに判定できる。個人アカウントからは patch、minor、major も選択できる。これらのモードでは依存更新以外の変更も含めて公開する。初版や指定した版を公開する場合は、main の履歴にあるテスト済みコミットに新規のバージョンタグを付けて push する。
