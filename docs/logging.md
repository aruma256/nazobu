# バックエンドのログ

アプリケーションのログは `log/slog` に統一し、CLI 起動時に JSON 形式で標準エラーへ出力する。通常の閾値は INFO。

- INFO: アクセスログ（後述）、公演・チケットの作成／更新／削除、参加者の追加／削除、精算状態の変更、Discord 連携完了、ユーザーの事前登録、Discord の募集の作成・削除と参加・取り消し、リマインド送信、ログイン完了、起動・停止、管理コマンドの完了。
- ERROR: RPC の内部障害・外部サービス利用不可・タイムアウト、認証処理やリマインドの失敗、Discord チャンネルの補償削除失敗、管理コマンドの失敗。
- 通常の参照成功、入力エラー、権限不足は、アクセスログ以外には記録しない。

状態変更の成功は DB 更新・commit 直後に記録する。レスポンス用の再取得が後から失敗した場合は、成功ログと障害ログの両方が残る。参加者追加の再実行では、実際に追加した参加者だけを記録する。参加者削除やチャンネル紐づけの `completed` は冪等な処理の完了を示し、変更件数を意味しない。

アクセスログ以外の属性は内部 UUID（`event_id`、`ticket_id`、`actor_user_id`、`participant_user_id`、`user_id`、`recruitment_id`）、固定の操作名・失敗段階・エラーコード、必要な状態値と件数に限定する。UUID は `internal/logging.ID` で正規化し、不正な入力は `invalid` に置き換える。名前・メール・自由入力・URL・Discord のユーザー識別子・Cookie・トークン・リクエスト全体は出力しない。エラー本文や外部コマンドの出力も、入力値や接続情報が混ざる可能性があるため転送しない。

RPC の障害はサービス境界で記録するため、Web と MCP の両方が対象になる。リマインドの `sent` は外部送信の成功を意味する。送信済みマークの保存に失敗した場合は `stage=mark`、`sent=true` の ERROR が残り、次回に重複送信される可能性がある。

## アクセスログ

backend に届いた `/healthz` 以外の全リクエストを、`msg` が `http request` の INFO として記録する。frontend だけで完結するページ表示や静的ファイルは対象外。

- `method`、`route`、`status`、`duration_ms`
- `path`: 未定義の経路と 404 では、任意の文字列が残らないよう省く。クエリは常に記録しない。
- `user_id`: セッション・Bearer トークン・ログイン処理で特定できたユーザーの内部 UUID。特定できなければ省く。ログアウトと Discord の募集コマンドではユーザーを引かないため付かない。
- `client_ip`: Cloudflare が付ける `CF-Connecting-IP` の値。ヘッダーが無いローカル開発では省く。`/discord/interactions` は Discord、`/mcp` は主に Claude のサーバの IP になり、利用者の IP ではない。

## ファイルへの保存

本番では `LOG_FILE` を設定し、サーバ（`start`）のログを標準エラーに加えて named volume `backend_logs` 上の `/var/log/nazobu/backend.log` にも書く。コンテナを作り直しても残る。未設定（ローカル開発の既定）なら標準エラーのみ。管理コマンドや `migrate` のログは、複数プロセスから同じファイルに書かないよう常に標準エラーのみ。

- 毎日 0 時（UTC、日本時間 9 時）と 50MB 超過時に切り替え、古いファイルは gzip で圧縮する。
- 切り替えから 90 日を過ぎたファイルは、次の切り替え時に削除する。大量アクセスでディスクを使い切らないよう、90 日以内でも 200 個を超えた分は古い順に消す。
- ファイルを開けない場合は `log file disabled` の ERROR を残し、標準エラーだけで動作を続ける。

NAS 上での参照例:

```
sudo docker compose -f compose.yaml -f compose.prod.yaml exec backend \
  sh -c 'cd /var/log/nazobu && zcat -f backend* | grep "http request"'
```
