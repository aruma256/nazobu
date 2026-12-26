export type Theme = "light" | "dark";

export const THEME_STORAGE_KEY = "theme";

export const THEME_SURFACE_COLORS: Record<Theme, string> = {
  light: "#ffffff",
  dark: "#1b1e21",
};

/**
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
  meta.content = ${JSON.stringify(THEME_SURFACE_COLORS)}[theme];
  document.head.append(meta);
})();`;
