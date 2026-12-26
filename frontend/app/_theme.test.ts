import { beforeEach, describe, expect, it, vi } from "vitest";

import { THEME_INIT_SCRIPT, THEME_STORAGE_KEY, THEME_SURFACE_COLORS } from "./_theme";

function runInitScript({ osPrefersDark }: { osPrefersDark: boolean }) {
  vi.stubGlobal("matchMedia", () => ({ matches: osPrefersDark }));
  new Function(THEME_INIT_SCRIPT)();
}

function appliedTheme() {
  return {
    theme: document.documentElement.dataset.theme,
    themeColor: document.querySelector<HTMLMetaElement>('meta[name="theme-color"]')?.content,
  };
}

const LIGHT = { theme: "light", themeColor: THEME_SURFACE_COLORS.light };
const DARK = { theme: "dark", themeColor: THEME_SURFACE_COLORS.dark };

beforeEach(() => {
  localStorage.clear();
  document.head.replaceChildren();
  delete document.documentElement.dataset.theme;
});

describe("THEME_INIT_SCRIPT", () => {
  it.each([
    { saved: "light", osPrefersDark: true, expected: LIGHT },
    { saved: "dark", osPrefersDark: false, expected: DARK },
  ])("保存済みの $saved を OS の設定より優先する", ({ saved, osPrefersDark, expected }) => {
    localStorage.setItem(THEME_STORAGE_KEY, saved);

    runInitScript({ osPrefersDark });

    expect(appliedTheme()).toEqual(expected);
  });

  it.each([
    { osPrefersDark: true, expected: DARK },
    { osPrefersDark: false, expected: LIGHT },
  ])("保存がなければ OS の設定に合わせる (dark: $osPrefersDark)", ({ osPrefersDark, expected }) => {
    runInitScript({ osPrefersDark });

    expect(appliedTheme()).toEqual(expected);
  });

  it("localStorage が使えなくても OS の設定で初期化する", () => {
    vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
      throw new DOMException("denied", "SecurityError");
    });

    runInitScript({ osPrefersDark: true });

    expect(appliedTheme()).toEqual(DARK);
  });
});
