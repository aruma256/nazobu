# 謎部 (nazobu)

謎解き仲間のための Web サービス。

- ドメイン: `nazobu.aruma256.dev`
- ホスティング: 自宅 Synology NAS 上の docker compose
- インターネット公開: Cloudflare Tunnel 経由
- 想定機能（初期）:
  - 公演ごとの参加者管理（誰がどの公演に参加するか）
  - 参加費の精算管理（誰の精算が済んでいるか）
  - 自分が今月参加した公演のリスト表示
  - 前日のリマインド通知

## アーキテクチャ

- 構成: monorepo
- backend: Go 1.27（cobra CLI + Connect/gRPC）
- DB: SQLite（`modernc.org/sqlite`、cgo 不要）。ファイルはリポジトリ直下の `data/db/`（gitignore 済み、`./data` を bind mount）。接続設定は `backend/internal/db`。主キーは UUIDv7（TEXT、採番は `backend/internal/id`）
- DB バックアップ: backend が `data/backup/` に日次とマイグレーション直前のコピーを作る（`backend/internal/backup`）。運用と復元は `docs/backup.md`
- 日時: DB には UTC で保存する。現在時刻は SQL 側で取らず Go から渡す。JST は表示と日付境界の計算でのみ使う
- DB マイグレーション: goose。`backend/internal/db/migrations/*.sql` に連番で追加し、適用済みのファイルは書き換えない
- DB アクセス: sqlc（設定は `backend/sqlc.yaml`）。クエリは `backend/sql/queries/*.sql`、生成物は `backend/internal/gen/queries/`。schema はマイグレーションファイルを参照する。生成物もコミットする（compose では codegen を回さない）
- 認証: DB 保存セッション（Cookie + token hash）+ OIDC
- ローカル開発: docker compose（backend は起動時に自動マイグレーション）
- RPC: proto は `proto/nazobu/v1/*.proto` が SSOT。`buf generate` で `backend/internal/gen/` と `frontend/app/gen/` を生成し、生成物もコミットする（compose の通常起動では codegen を回さない）。プラグインは外部サービスを使わずローカル実行する。生成は `docker compose run --rm --user "$(id -u):$(id -g)" codegen-go`（Go）と `codegen-es`（TypeScript）を同様に実行する
- MCP 連携: Claude connector 向けに backend が `/mcp`（Streamable HTTP、公式 go-sdk）と OAuth 2.1 認可サーバ（CIMD 方式、`backend/internal/oauth`）を提供。`/mcp` `/oauth/*` `/.well-known/*` は frontend の rewrites で backend に proxy。MCP ツールは Connect RPC ハンドラを in-process 再利用する（Bearer 認証済み user を context 注入）
- Discord の募集コマンド: `/joinus` とボタンを HTTP Interactions（`/discord/interactions`、frontend の rewrites 経由）で受ける。実装は `backend/internal/recruit`、詳細は `docs/discord-recruit.md`
- frontend のテスト: Vitest + Testing Library。方針と実行方法は `frontend/AGENTS.md`
- 統合テスト: テストごとに一時ファイルの SQLite を作り、全マイグレーションを適用して使う。ヘルパーは `backend/internal/testdb`

## ポリシー

- PR タイトル / 本文・commit メッセージ・コードコメントは原則すべて日本語
- コンテナイメージの取得元は `mirror.gcr.io`
- コードコメントは原則書かない。意図は命名・型・関数の抽出・テストで表す。書いてよいのは次の場合だけで、迷ったら書かない
  - 外部仕様（Discord / RFC / SQLite / ライブラリ / ブラウザなど）が強いる、コードから読み取れない挙動や制約の理由
  - 公開 API の契約（proto のコメント）
  - 設定ファイル（compose / CI / `.env.example` など）の運用上の注意
  - 自前コードの分かりにくさをコメントで補いたくなったら、コードの方を直す
- commit の前に `/code-review high` を実行する
