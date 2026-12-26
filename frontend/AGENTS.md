## デザイン方針

**コンセプト**: ニュートラル・プロダクト基調。重要情報を正しくスムーズに認識できることを最優先とし、装飾は最小限。遊びすぎない。

### スマホ優先
- 想定主要環境はスマホ。1 カラム + 縦スクロール前提
- ページコンテンツは `max-w-2xl` で中央寄せ（PC でも膨張させない）
- タップ可能要素は最低 `h-11`（44px）。本文は `text-base`（16px）を基準

### カラー
- ベース: `zinc-50` 背景 / `zinc-900` 文字 / `zinc-200` ボーダー
- アクセント: `emerald-700`（プライマリボタン、日付など主役色）
- 警告: `amber`（未精算アラート、締切表示）
- ステータス: 精算済み = `zinc-100/600`（控えめな灰色）、未精算 = `amber-50/800`
- 解決 / 失敗のような成否は **管理しない**（仕様）

### ダークモード
- ヘッダーの `ThemeToggle` で切り替える。選択は `localStorage`（キー `theme`）に保存し、`<html data-theme>` に反映する。保存した選択がなければ、読み込み時の OS の設定に合わせる
- 色は `globals.css` の `@theme` で Tailwind のパレットを `light-dark(ライト, ダーク)` に上書きしている。ダークでは明暗が反転するので、画面側は通常どおり `bg-white` / `text-zinc-900` などを書けばよく、`dark:` で色を書き分けない
- 上書きしていない段階の色を新しく使うときは、`globals.css` にダークの値も足す

### タイポグラフィ
- 本文: Noto Sans JP（`next/font/google`、`preload: false`）。Tailwind の既定フォント（`--font-sans`）に割り当て済み
- 数字・日付・金額: Geist Mono（`--font-mono`）+ `tabular-nums` で桁ズレ防止

### 共通 UI 部品
`app/_components.tsx` に共通部品を集約：

| 部品 | 用途 |
|---|---|
| `AppHeader` / `PageShell` / `Section` / `SectionTitle` | レイアウト骨格 |
| `PrimaryButton` | 深緑塗りボタン |
| `ThemeToggle`（`app/_theme_toggle.tsx`） | ライト / ダークの切り替え |
| `Badge`（`settled` / `unsettled` / `muted`） | ステータス表示 |
| `Mono` | 数字・日付用の等幅 + tabular-nums |
| `TicketCard` / `EventCover` | チケット 1 枚分のカード / 公演の OG 画像 |
| `UnsettledBanner` | 未精算・未回収があるときのダッシュボードへの導線 |

### Tailwind 運用
- スタイルの再利用は **React コンポーネント抽出を第一手段**にする（`@apply` でクラスを増やす方針は取らない）
- 色名は Tailwind のパレット（zinc / emerald / amber / red）のまま使う。ブランドカラーをトークン化したくなったら `globals.css` の `@theme` ブロックに足す

### フォント読み込みのスコープ
全ページ共通のフォント・背景色・文字色はルートの `app/layout.tsx` と `globals.css` で 1 度だけ設定する。ページグループごとの `layout.tsx` に同じ設定を複製しない。

## テスト

- Vitest + Testing Library（jsdom）。`npm test` で全件、`npm run test:watch` で監視実行。コンテナでは `docker compose run --rm --no-deps frontend sh -c "npm install && npm test"`
- テストは対象ファイルの隣に `*.test.ts(x)` で置く。共通の準備は `test/` にまとめる
- 内部の state や関数ではなく、利用者に見える表示と操作、backend に送る内容を検証する
- backend は `serveBackend`（`test/backend.ts`）で RPC の境界だけを差し替える。client や view 内の関数はモックしない
- 見た目（class）と、ブラウザの入力チェック（`required` / `min` など）で到達しない分岐はテストしない。Service Worker や画面をまたぐ流れは e2e テストの担当とする

<!-- BEGIN:nextjs-agent-rules -->
# This is NOT the Next.js you know

This version has breaking changes — APIs, conventions, and file structure may all differ from your training data. Read the relevant guide in `node_modules/next/dist/docs/` before writing any code. Heed deprecation notices.
<!-- END:nextjs-agent-rules -->
