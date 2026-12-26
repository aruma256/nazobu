# MCP 連携（Claude connector）

謎部を Claude のカスタムコネクタ（remote MCP server）として接続し、参加予定の参照や公演・チケットの登録をできるようにする。

## 接続方法（ユーザー向け）

1. Claude.ai の Settings → Connectors → カスタムコネクタを追加
2. URL に `https://nazobu.aruma256.dev/mcp` を入力（Client Secret は空欄のまま）
3. ブラウザで謎部の Discord ログイン → 同意画面が開くので「許可する」

### Muse（Meta）から接続する場合

Muse は CIMD に対応していないため、事前登録済みの client_id を指定する。

- MCP サーバ URL: `https://nazobu.aruma256.dev/mcp`
- Client ID: `muse`
- Client Secret: 空欄（token endpoint の認証方式を選べる場合は `none`）

## 提供ツール

ツールの一覧・入力・必要な権限は `backend/internal/server/mcp.go` の定義（`Description` と `jsonschema` タグ）を参照。

`update_ticket_with_event` だけは RPC と形が異なる。`UpdateTicketWithEvent` RPC は全置換だが、ツール側で現在値を取得し、指定されたフィールドだけ上書きして全フィールドを送る。web の編集 form と同じくクライアント側の責務とし、バリデーションと権限は RPC 側に集約する。

### scope

- `read` / `write` の 2 つ。認可リクエストで scope 未指定の場合は両方を既定で付与する（付与内容は同意画面に明示される）
- write ツールはトークンの `write` scope をツール側で確認する。**write scope 追加前に接続したコネクタのトークンは `read` のみ**なので、書き込みを使うにはコネクタを一度削除して接続し直す必要がある

## アーキテクチャ

- MCP エンドポイント: `/mcp`（公式 [go-sdk](https://github.com/modelcontextprotocol/go-sdk) の Streamable HTTP、stateless + JSON 応答）
- 認可: backend 自身が OAuth 2.1 認可サーバを兼ねる（`backend/internal/oauth`）。クライアント登録は **CIMD**（Client ID Metadata Document）方式で、client_id は Claude / ChatGPT がホストする HTTPS URL。CIMD 非対応のクライアント（Muse）だけは `cimd.go` の `staticClients` に事前登録している。DCR には対応しない
- ツール実装は既存の Connect RPC ハンドラを in-process 呼び出しで再利用する。Bearer 認証済みの user を context に注入する。権限チェックも RPC ハンドラ側で行うため、web と MCP で常に同一になる

### エンドポイント一覧

| パス | 役割 |
|---|---|
| `/.well-known/oauth-authorization-server` | RFC 8414 メタデータ。`client_id_metadata_document_supported: true` と `token_endpoint_auth_methods_supported: ["none"]` の両方を広告すると Claude が CIMD 方式を選ぶ |
| `/.well-known/oauth-protected-resource` | RFC 9728 メタデータ。`resource` は Claude に入力する MCP URL と完全一致が必要 |
| `GET/POST /oauth/authorize` | CIMD の取得・検証 → 同意画面（backend 描画の素の HTML）。未ログインなら Discord ログインへ `next` 付きで往復 |
| `POST /oauth/token` | `authorization_code` / `refresh_token` grant（form-urlencoded） |
| `/mcp` | MCP 本体。トークン無しは 401 + `WWW-Authenticate: Bearer resource_metadata="..."` を返し、Claude はここから認可フローを開始する |

これらはすべて frontend の rewrites（`next.config.ts`）で backend に proxy され、外部からは frontend と同一 origin に見える。`proxy.ts` の認証ガードからも除外している。issuer / resource の base URL は `FRONTEND_URL` を流用する。

### セキュリティ上のポイント

- public client（クライアント認証なし）のため、PKCE S256 を必須とし、refresh のたびに両方のトークンをローテーションする（OAuth 2.1 の要件）
- 認可コードは単回使用。コード・トークンは SHA-256 hash のみ DB に保存する
- redirect_uri は CIMD（または `staticClients`）の登録値と完全一致。例外としてループバック（`http://localhost` / `http://127.0.0.1`）のみ RFC 8252 7.3 に従い port を無視して比較する（Claude Code がセッションごとに ephemeral port を使うため）。同意画面ではループバック宛に警告を表示する
- CIMD の取得先は `allowedCIMDClientIDPrefixes` の配下に限る。任意の URL を取得させて内部ネットワークへ接続させる攻撃（SSRF）を防ぐため。リダイレクトを追うと許可外のホストへ出られるので、追従しない
- 認可レスポンス（成功・エラーとも）に `iss` を付け、メタデータでも対応を広告する（RFC 9207、mix-up attack 対策。MCP 2026-07-28 でクライアント側の検証が MUST）

## 未対応・今後

- write 系ツールの拡充（チケット参加者管理・チケット代の精算状態の更新など）
- 期限切れ OAuth レコード（認可コード / トークン）の定期掃除
