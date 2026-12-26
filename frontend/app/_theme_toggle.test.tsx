import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it } from "vitest";

import { THEME_STORAGE_KEY, THEME_SURFACE_COLORS } from "./_theme";
import { ThemeToggle } from "./_theme_toggle";

beforeEach(() => {
  localStorage.clear();
  document.documentElement.dataset.theme = "light";
  document.head.innerHTML = '<meta name="theme-color">';
});

it("押すたびにテーマを切り替え、選択を保存する", async () => {
  const user = userEvent.setup();
  const themeColor = document.querySelector('meta[name="theme-color"]');
  render(<ThemeToggle />);
  const toggle = screen.getByRole("button", { name: "ダークモード", pressed: false });

  await user.click(toggle);

  expect(toggle).toHaveAttribute("aria-pressed", "true");
  expect(document.documentElement).toHaveAttribute("data-theme", "dark");
  expect(themeColor).toHaveAttribute("content", THEME_SURFACE_COLORS.dark);
  expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe("dark");

  await user.click(toggle);

  expect(toggle).toHaveAttribute("aria-pressed", "false");
  expect(document.documentElement).toHaveAttribute("data-theme", "light");
  expect(themeColor).toHaveAttribute("content", THEME_SURFACE_COLORS.light);
  expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe("light");
});
