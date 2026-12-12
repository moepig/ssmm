# コマンド

本ドキュメントは、ssmm のコマンド、検索条件、対話選択、一覧出力、終了コードを説明する。

## コマンド一覧

公開コマンドを、以下にまとめる。`[ ]` は省略可能な引数を示す。

| 形式 | 動作 |
| --- | --- |
| `ssmm [TARGET]` | Session Manager のシェル接続。`connect` と同じ |
| `ssmm connect [TARGET]` | 検索と対象選択の後にシェル接続 |
| `ssmm ecs [TASK]` | ECS Exec でコンテナに接続。タスクを省略すると接続先を検索 |
| `ssmm ecs list` | 稼働中の ECS タスクのコンテナと ECS Exec の状態を一覧表示 |
| `ssmm ecs cp SRC DEST` | ローカルと ECS コンテナの間でファイルまたはディレクトリを転送 |
| `ssmm list` | EC2 と SSM 状態の一覧出力 |
| `ssmm ssh [USER@TARGET]` | 検索と対象選択の後に OpenSSH で接続。対象省略も可能 |
| `ssmm scp [OPTIONS] SRC... DEST` | ローカルと 1 台の EC2 の間でファイル転送。experimental |
| `ssmm proxy TARGET` | OpenSSH の `ProxyCommand` 用の通信ストリーム |
| `ssmm init [SSMM_PROFILE]` | AWS プロファイル名と検索リージョンを保存。`--ssh` 指定時は SSH の既定値も設定 |
| `ssmm ssh-config create` | 選択したプロファイルの標準 SSH 用設定を作成・更新 |
| `ssmm ssh-config delete` | 選択したプロファイルの標準 SSH 用設定を削除 |
| `ssmm completion SHELL` | シェル補完スクリプトを出力 |
| `ssmm help [COMMAND]` | ヘルプを表示 |

各コマンドのフラグは `ssmm COMMAND --help` で確認できる。サブコマンドを使う場合は、その後にフラグを記述する。`-p` は AWS プロファイル、`-r` はリージョン、`-t` は EC2 タグ、`-s` は ssmm プロファイルを指定する。`init` を実行せずに検索・接続できる。

SSH、転送、proxy、`ssh-config` の操作例は [SSH とファイル転送](ssh.md)、`init` の操作と保存対象は [設定](configuration.md) を参照。

## ECS Exec による接続

AWS CLI v2 と Session Manager plugin をインストールし、接続先のタスクで ECS Exec を有効にする。接続するユーザーとタスクロールに必要な権限は [AWS の ECS Exec 利用手順](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/ecs-exec-run.html) を参照。

### ECS の一覧検索と対話選択

`ssmm ecs list` はコンテナごとに 1 行を出力する。AWS CLI と Session Manager plugin は一覧表示だけなら不要である。検索には ecs:ListTasks と ecs:DescribeTasks の権限を使う。クラスターを省略した場合は ecs:ListClusters で検索対象のクラスターを列挙する。

```sh
ssmm ecs list -r ap-northeast-1
ssmm ecs list -s prod --cluster prod --service api --output json
ssmm ecs -s prod --filter "api web"
```

| 検索条件 | 動作 |
| --- | --- |
| `--cluster NAME_OR_ARN` | クラスターを 1 件に限定する。省略時は検索範囲内のすべてのクラスターが対象 |
| `--service NAME` | サービス名の完全一致で絞り込む |
| `--container NAME` / `-c NAME` | コンテナ名の完全一致で絞り込む |
| `--filter TEXT` | リージョン、クラスター、サービス、タスク ARN、コンテナ名、ECS Exec の状態を大文字・小文字を区別せずに部分一致で検索する。空白で区切った語はすべて一致する必要がある |

検索リージョンは `-r` またはクラスター ARN で指定する。どちらも省略すると ssmm プロファイルに保存した全リージョンを検索する。保存値がない場合は AWS SDK が読み込んだリージョンを使う。

`ssmm ecs list --output json` はコンテナごとの JSON 配列を出力する。`--output id` は同じタスクに複数のコンテナがあってもタスク ID を 1 回だけ出力する。

`ssmm ecs` の選択画面では、文字入力と Backspace で絞り込み条件を編集する。上下キーで移動し、Enter で選択したコンテナに接続する。Ctrl+R で絞り込み条件を保ったまま再検索し、Esc または Ctrl+C で中止する。操作端末がない場合は、検索結果が 1 件で状態が ready の場合だけ接続する。

| EXEC 列 | 意味 |
| --- | --- |
| ready | コンテナと ExecuteCommandAgent が稼働中で、ECS Exec が有効。選択可能 |
| disabled | タスクの ECS Exec が無効 |
| agent unavailable | ExecuteCommandAgent の稼働を確認できない |
| not running | コンテナが稼働していない |

### タスクを直接指定する場合

TASK にタスク ID または ARN を指定する。`--task TASK` でも指定できる。EC2 の検索やタスクの一覧取得は行わない。

```sh
ssmm ecs 0123456789abcdef0123456789abcdef --cluster prod -c web -r ap-northeast-1
ssmm ecs arn:aws:ecs:ap-northeast-1:123456789012:task/prod/0123456789abcdef0123456789abcdef -c web --command /bin/bash -p company-prod
```

| フラグ | 動作 |
| --- | --- |
| `--cluster NAME_OR_ARN` | クラスター名または ARN を指定する。省略時はタスク ARN 内のクラスター名を使う。名前が含まれない場合は default クラスターに接続する |
| `--container NAME` / `-c NAME` | 接続先のコンテナ名を指定する。複数のコンテナがある場合は必須 |
| `--command COMMAND` | コンテナ内で対話実行するコマンドを指定する。既定値は /bin/sh |

リージョンは `-r` または ARN で指定する。両方を指定する場合は同じリージョンを使う。どちらも指定しない場合は、ssmm プロファイルに保存したリージョンを使う。複数保存している場合は接続先を明示する。保存値もない場合は AWS CLI の設定を使う。

### ECS のファイル転送

`ssmm ecs cp SRC DEST` は ECS Exec の対話セッションを使って、ファイルを Base64 形式で転送する。S3 バケットや SSH サーバーは不要である。Base64 は暗号化ではない。[ECS Exec のセッションログ](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/ecs-exec.html) にファイルの内容が記録される可能性があるため、機密情報を扱う前にログの設定と閲覧権限を確認する。

SRC と DEST のうちコンテナ側のパスだけに `:` を付ける。ローカルのファイル名が `:` で始まる場合は `./` を付ける。コンテナ内の相対パスは ECS Exec で起動したシェルの作業ディレクトリを基準とする。

```sh
ssmm ecs cp ./config.json :/tmp/config.json --cluster prod --service api -c web
ssmm ecs cp :/var/log/app.log ./app.log --task 0123456789abcdef0123456789abcdef --cluster prod -c web
ssmm ecs cp --recursive ./assets :/tmp/assets -s prod
ssmm ecs cp --recursive :/tmp/reports ./reports -s prod
```

`--task` にタスク ID または ARN を指定すると直接転送する。省略時は [ECS の一覧検索と対話選択](#ecs-の一覧検索と対話選択) と同じ条件でコンテナを選択する。ディレクトリは送受信ともに `--recursive` を付ける。`-r` はリージョンを指定する。

| 項目 | 動作・要件 |
| --- | --- |
| コンテナ内のコマンド | /bin/sh、stty、base64、sha256sum、mktemp、rm が必要。送信時には head -c と mv -T、ディレクトリの転送には tar、ディレクトリ送信には mkdir も必要 |
| 転送先 | 既存ディレクトリを指定すると、その中に転送元と同じ名前で保存する。通常ファイルは置き換える。既存ディレクトリへの統合は行わない。保存先の親ディレクトリには書き込み権限が必要 |
| 転送対象 | 通常ファイルとディレクトリ。シンボリックリンクや特殊ファイルの転送には対応しない。所有者やアクセス権の完全な復元は行わない |
| 空き容量 | 受信側に一時ファイルを作成する。ディレクトリは tar にまとめるため、両端にアーカイブ用の空き容量も必要 |
| 進捗と検証 | 標準エラーにバイト数を表示する。ファイルまたは tar の SHA-256 が一致してから保存する。2 分間通信がない場合は中断する |

## 検索フラグ

コマンドごとの検索フラグを、以下にまとめる。

| フラグ | 動作 | 対応コマンド |
| --- | --- | --- |
| `--profile NAME` / `-p NAME` | AWS プロファイルを選択 | ルート、`connect`、`ecs`、`ecs list`、`ecs cp`、`list`、`ssh`、`scp`、`proxy` |
| `--ssmm-profile NAME` / `-s NAME` | 保存済みの ssmm プロファイルを選択 | ルート、`connect`、`ecs`、`ecs list`、`ecs cp`、`list`、`ssh`、`scp`、`proxy` |
| `--region REGION` / `-r REGION` | 1 リージョンに限定 | ルート、`connect`、`ecs`、`ecs list`、`ecs cp`、`list`、`ssh`、`scp`、`proxy` |
| `--filter TEXT` | 大文字・小文字を区別しない部分一致 | ルート、`connect`、`ecs`、`ecs list`、`ecs cp`、`list`、`ssh` |
| `--tag KEY=VALUE` / `-t KEY=VALUE` | EC2 タグの完全一致。繰り返し指定可能 | ルート、`connect`、`list`、`ssh`、`scp`、`proxy` |

ssmm プロファイルを指定しない場合は設定ファイルを読み込まない。`-s` を指定した場合も、実行時の `-p` と `-r` が保存値より優先する。`init` と `ssh-config` の保存先指定は、[設定](configuration.md) を参照。

初期設定なしで AWS プロファイル、リージョン、タグを指定する例を、以下に示す。

```sh
ssmm -p company-prod -r ap-northeast-1 -t Environment=production
ssmm list -p company-prod -r ap-northeast-1 -t Service=web
```

`list` と `proxy` は常に非対話であり、選択画面を開かない。

### TARGET とタグ

TARGET は Name またはインスタンス ID である。`i-` に続く 8 桁または 17 桁の小文字 16 進数を ID と判定する。それ以外の値は Name として扱う。Name は大文字・小文字を区別する完全一致であり、`*` と `?` も文字どおりに照合する。

`--tag` はキーと値の両方を大文字・小文字を区別して完全一致で照合する。複数のタグは AND 条件であり、Name と併用できる。インスタンス ID と `--tag` は併用できない。

Name とタグを組み合わせる例を、以下に示す。

```sh
ssmm connect web-01 -p company-prod --tag Environment=production
ssmm list -p company-prod --tag Environment=production --tag Service=web
```

### 部分一致フィルタ

`--filter` と対話画面の入力は、Name、リージョン、インスタンス ID、プライベート IP、Availability Zone、タグのキーと値を対象とする。空白区切りの各語を AND 条件で照合し、各語はいずれかの項目に含まれていればよい。EC2 状態と SSM 状態は部分一致の対象外である。

部分一致を使う例を、以下に示す。

```sh
ssmm list -p company-prod --filter 'web ap-northeast-1'
ssmm connect -p company-prod --filter web
```

## 対象選択

TARGET を指定した場合、ルート、`connect`、`ssh`、`scp` は検索完了後に候補が 1 件なら接続し、0 件または複数件ならエラーになる。操作端末が使える場合も選択画面を開かない。

TARGET を省略して操作端末が使える場合、ルート、`connect`、`ssh` は検索結果を順次表示する。候補が 1 件でも Enter キーで選択する。停止中などのインスタンスも表示するが、選択できるのは `running` の行だけである。

対話画面の操作を、以下にまとめる。

| キー | 動作 |
| --- | --- |
| 文字入力 | 部分一致フィルタへ追加 |
| Backspace / Ctrl+H | フィルタの末尾の 1 文字を削除 |
| ↑ / ↓ | 選択位置を移動 |
| Enter | `running` の行を選択して接続 |
| Ctrl+R | 検索をやり直す。フィルタと選択対象を引き継ぐ |
| Esc / Ctrl+C | キャンセル |

選択対象は行番号ではなく、リージョンとインスタンス ID の組で保持する。検索結果の先頭へ別の行が追加されても、同じ対象が選択状態に残る。検索中の空のスナップショットを受信しても、保持している選択対象を消去しない。

選択対象が現在の候補にない場合は表示マーカーを消す。対象が再び候補へ現れるまで Enter は接続を確定しない。対象が消失した状態で別の対象へ移るには、↑、↓、またはフィルタの編集を行う。

検索途中でも取得済みの行を手動選択できる。TARGET を指定した場合は、検索全体の成功を確認してから対象を決める。

TARGET を指定した場合、または `/dev/tty` を開けない場合は、全検索範囲の EC2 取得成功と検索終了を待つ。候補が 1 件で `running` の場合だけ接続し、0 件、複数件、不完全な検索結果では失敗する。停止中の行も候補数に含める。

一意な対象へ選択画面を開かずに接続する例を、以下に示す。

```sh
ssmm connect web-01 -p company-prod --region ap-northeast-1
```

TARGET を指定して選択画面を省略した場合も、SSH のホスト鍵確認や鍵のパスフレーズなど、外部コマンドの入力は発生し得る。

> [!NOTE]
> 標準出力をリダイレクトしても、TARGET を省略して操作端末が使える場合は選択画面を開く。自動処理では TARGET を明示する。

## 一覧出力

`list` は TARGET 引数を受け付けない。Name を絞り込む場合は `--tag Name=VALUE` または `--filter` を使う。出力順は Name、リージョン、インスタンス ID の昇順である。`terminated` のインスタンスは含めない。

出力形式を、以下にまとめる。

| `--output` | 標準出力 |
| --- | --- |
| `table` または省略 | ssmm プロファイル（未指定時は `(none)`）、検索範囲、取得状況、および `NAME`・`REGION`・`INSTANCE ID`・`STATE`・`SSM` の表 |
| `json` | インスタンスの JSON 配列 |
| `id` | 1 行に 1 つのインスタンス ID |

形式を切り替える例を、以下に示す。

```sh
ssmm list -p company-prod --tag Name=web-01
ssmm list -p company-prod --output json
ssmm list -p company-prod --region ap-northeast-1 --output id
```

### JSON のフィールド

配列の各要素が持つフィールドを、以下にまとめる。

| フィールド | 型 | 内容 |
| --- | --- | --- |
| `instance_id` | string | インスタンス ID |
| `name` | string / null | Name。タグがない場合は `null` |
| `region` | string | リージョン |
| `ec2_state` | string | EC2 の状態 |
| `ssm_status` | string | SSM の状態 |
| `private_ip` | string / null | プライベート IP |
| `availability_zone` | string / null | Availability Zone |
| `tags` | object | タグのキーと値。タグがなければ `{}` |

該当するインスタンスがない場合、JSON は `[]`、ID 形式は空出力となり、どちらも成功する。ID 形式にはリージョンを含めないため、リージョンを保持する処理には JSON を使う。

### SSM 状態

SSM 状態の意味を、以下にまとめる。

| 状態 | 意味 |
| --- | --- |
| `Online` | SSM API が `Online` と報告した |
| `ConnectionLost` | SSM API が `ConnectionLost` または `Inactive` と報告した |
| `NotReported` | SSM 情報の全ページ取得に成功したが、該当 ID がなかった |
| `Unknown` | SSM 情報が未確定、取得失敗、または上記に分類できない状態 |

`NotReported` は SSM 未管理であることを断定する値ではない。SSM 状態は接続先の選択を制限しないため、`running` であればどの SSM 状態でも接続を試みる。

### 取得失敗時の出力

いずれかのリージョンで EC2 の取得が失敗した場合、`list` は標準出力へ一覧を出さず、標準エラー出力へ診断を出して終了コード 1 を返す。SSM の取得だけが失敗した場合は、そのリージョンの SSM 状態を `Unknown` として一覧を出力し、標準エラー出力に診断を出す。EC2 取得と出力が成功していれば終了コードは 0 である。

## 終了コード

終了コードの扱いを、以下にまとめる。

| コード | 意味 |
| --- | --- |
| `0` | 成功 |
| `1` | ssmm の一般的な失敗。検索失敗、候補なし、曖昧な対象、依存コマンド不足など |
| `2` | ssmm が入力エラーとして分類した失敗。タグ形式、ユーザー指定の矛盾、初期設定の入力検証など |
| `130` | 対話選択または初期設定のキャンセル |
| 外部コマンドの終了コード | 起動した AWS CLI、`ssh`、`scp` の非 0 終了コードを引き継ぐ |

現行実装では、Cobra による未知のフラグや引数個数のエラーなど、入力に起因しても 1 になる場合がある。エラー分類を終了コード 2 だけで判定してはいけない。Unix で外部コマンドがシグナル終了した場合は `128 + シグナル番号` を返す。
