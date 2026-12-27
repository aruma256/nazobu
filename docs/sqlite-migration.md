# MySQL から SQLite への移行手順

移行時に 1 回だけ使う。完了後、compose の `mysql`・`import-mysql` コマンド・`DB_PATH` 以外の `DB_*`・この文書を削除する。

**`import-mysql` より先に `scripts/deploy.sh` を実行しないこと。** 空の DB で本番が起動し、その間に書き込みがあると取り込めなくなる。

以下、`dc` は `sudo docker compose -f compose.yaml -f compose.prod.yaml` の略。

## 事前（稼働したまま）

1. リハーサル: 本番の dump を開発機の MySQL に復元し、`import-mysql` と画面表示を確認する
2. 旧 commit のハッシュを控える（切り戻し用）

## 切替

公演とリマインド（前日 20 時、集合 2 時間前）に重ならない時間帯に行う。

1. `dc stop cloudflared frontend backend`
2. `dc exec mysql sh -c 'mysqldump --single-transaction -uroot -p"$MYSQL_ROOT_PASSWORD" "$MYSQL_DATABASE"' > nazobu.sql` を実行し、dump を NAS の外にも保管する
3. ソースを更新する（`scripts/deploy.sh` の `git pull` の部分だけを実行する）
4. `dc run --rm --no-deps backend go run . import-mysql`（初回は SQLite ドライバのコンパイルに時間がかかる）
5. 全テーブルの `table imported` が出て、WARN と ERROR がないことを確認する。失敗時は何も書き込まれないので、原因を直して再実行できる
6. `scripts/deploy.sh` を実行し、ログイン・公演の時刻・精算状況を確認する

`created_at does not match UUIDv7 time` の WARN は、`created_at` を UTC とみなす前提がその行で崩れていることを示す。起動せずに原因を調べる。

## 切り戻し

MySQL のデータは変更しないので、控えた commit に戻して `dc up -d` する。切替後に SQLite へ書き込まれた内容は失われる。
