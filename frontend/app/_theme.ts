export type Theme = "light" | "dark";

/** 切り替えボタンで選んだ配色を localStorage に保存するキー */
export const THEME_STORAGE_KEY = "theme";

/** ブラウザや PWA のステータスバーの色。ヘッダーの面の色（globals.css の --color-white）に合わせる */
export const THEME_COLORS: Record<Theme, string> = {
  light: "#ffffff",
  dark: "#1b1e21",
};

/**
 * 描画の前に配色を決めて、ちらつきを防ぐ script。保存した選択があればそれを、なければ OS の設定を使う。
 * theme-color の meta を viewport.themeColor ではなくここで作るのは、React の管理外に置いて書き換えられるようにするため。
 */
export const THEME_INIT_SCRIPT = `(() => {
  let saved = null;
  try { saved = localStorage.getItem(${JSON.stringify(THEME_STORAGE_KEY)}); } catch {}
  const theme = saved === "dark" || saved === "light"
    ? saved
    : matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
  document.documentElement.dataset.theme = theme;
  const meta = document.createElement("meta");
  meta.name = "theme-color";
  meta.content = ${JSON.stringify(THEME_COLORS)}[theme];
  document.head.append(meta);
})();`;
