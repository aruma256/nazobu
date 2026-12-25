# Discord の募集コマンド（/joinus）

Discord で `/joinus 公演名` を実行すると、「参加」ボタン付きの募集カードが投稿される。ボタンを押すと参加、もう一度押すと取り消しになり、カードの参加者一覧がその場で書き換わる。

- 募集した本人も自動では参加に入らない。行く場合は自分でボタンを押す
- 謎部に未登録のサーバーメンバーも募集・参加できる
- カード内のメンションは名前の表示だけで、通知は飛ばさない

## 仕組み

Discord の [HTTP Interactions](https://docs.discord.com/developers/interactions/overview) を使う。コマンドの実行とボタン押下が `POST /discord/interactions` に届き、HTTP レスポンスでカードの投稿・書き換えを返すため、常駐の bot プロセスは不要。

- 経路: Discord → Cloudflare Tunnel → frontend の rewrites（`next.config.ts`）→ backend（`internal/recruit`）。`proxy.ts` の認証ガードからは除外している
- 認証: `DISCORD_PUBLIC_KEY` で Ed25519 署名を検証し、失敗したら 401。未設定なら受け口自体を開かない
- 保存先: `recruitments` / `recruitment_participants`。ユーザーは Discord ユーザー ID で持つ
- 同時押し: 募集の行ロックで直列化し、一覧から人が欠けないようにする。応答が Discord に届く順番までは保証できないため、ほぼ同時に押されるとカードが 1 つ前の状態で止まることがある。DB は正しく、次に誰かが押すと直る

## セットアップ

Discord は URL の保存時に疎通を確認するため、デプロイを先に行う。

1. [Developer Portal](https://discord.com/developers/applications) の General Information にある Public Key を、`.env` の `DISCORD_PUBLIC_KEY` に設定する
2. デプロイする（テーブルは起動時のマイグレーションで追加される）
3. 同じ画面の Interactions Endpoint URL に `https://nazobu.aruma256.dev/discord/interactions` を設定して保存する
4. コマンドを登録する。定義を変えない限り 1 回だけでよい

```sh
sudo docker compose -f compose.yaml -f compose.prod.yaml exec backend /tmp/nazobu register-discord-commands
```

登録先は `DISCORD_GUILD_ID` のサーバー。`DISCORD_CLIENT_ID` と `DISCORD_BOT_TOKEN` も使う。
