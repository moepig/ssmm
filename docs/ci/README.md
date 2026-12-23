# ssmm の CI とリリース

PR の検査と公開前の検査は同じ CI ワークフローを使う。Linux と macOS の実行ファイルを配布する場合は Release を起動する。

## 他リポジトリからの起動

外部の定期処理は Actions の書き込み権限を使い、[release.yml](../../.github/workflows/release.yml) に workflow_dispatch を送る。対象ブランチは main で、実行時刻は呼び出し元で管理する。

| mode | 判定と公開 |
| --- | --- |
| check | 対象 SHA で週次の判定を行う。公開候補があってもテスト、ビルド、公開には進まない |
| weekly | 互換性のある依存更新が配布物に影響する場合、次の patch をテストして公開する。公開直前に main が進んでいれば見送る |

呼び出し元は実行 ID で終了状態を追跡する。成功した試行の result.json には mode、sha、previous、version、decision、reason、url が入る。初回の成果物名は release-result-1 で、再実行時は末尾を試行番号に置き換える。保存期間は 14 日間である。

## リポジトリ内で起動する処理

### PR と main の CI

[CI](../../.github/workflows/test.yml) の test ジョブは pull_request と main への push で動く。[Renovate](../../renovate.json) が作成した PR も同じ検査を受ける。

1. Go の全パッケージをテストし、ログに成功したテストが 1 件以上あることを確認する。
2. [GoReleaser](../../.goreleaser.yaml) でスナップショットをビルドする。CI だけでは配布物を公開しない。

ローカルでのテストとスナップショットの確認方法は [開発ガイド](../development/README.md) を参照する。

### 公開の判定と配布

Release は moepig/release-workflows の共通ワークフローと、このリポジトリの CI を呼び出す。

| 呼び出し先 | 条件と役割 |
| --- | --- |
| [plan.yml](https://github.com/moepig/release-workflows/blob/main/.github/workflows/plan.yml) | 起動条件の検証後に履歴を読み、前回の安定版、候補版、公開に進むかどうかを返す |
| [CI](../../.github/workflows/test.yml) | 公開候補があり mode が check 以外の場合にテストする |
| [publish.yml](https://github.com/moepig/release-workflows/blob/main/.github/workflows/publish.yml) | CI の成功後に検証したバイナリを GitHub Release に添付する |

[配布への影響の判定](https://github.com/moepig/release-workflows/blob/main/impact.py) では cmd/ssmm が Linux と macOS の amd64、arm64 で使う Go モジュールとツールチェーンを前回の安定版と比較する。配布物への影響がなければ skipped、実装変更や互換性を判定できない変更を含めば manual を返す。

ビルドジョブは読み取り権限で配布用の実行ファイル 4 件と checksums.txt を作る。公開ジョブは受け取った [配布物](https://github.com/moepig/release-workflows/blob/main/assets.py) とタグの参照先を照合し、contents の書き込み権限で公開する。完了は decision が published であることと、url が指す GitHub Release で確認する。未完了のタグや下書きがある場合は、SHA と配布物を照合して手動で復旧する。

### 手動での起動

Actions の Release で main と check を選ぶと、公開せずに判定できる。個人アカウントからは patch、minor、major も選択できる。これらのモードでは依存更新以外の変更も含めて公開する。初版や指定した版を公開する場合は、main の履歴にあるテスト済みコミットに新規のバージョンタグを付けて push する。
