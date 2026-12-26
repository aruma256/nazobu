import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import LoginPage from "./page";

async function renderLogin(params: Record<string, string | string[]>) {
  render(await LoginPage({ searchParams: Promise.resolve(params) }));
}

function nextOfLoginLink() {
  const href = screen.getByRole("link", { name: "Discord でログイン" }).getAttribute("href");
  const url = new URL(href ?? "", "https://nazobu.test");
  expect(url.pathname).toBe("/auth/discord/login");
  return url.searchParams.get("next");
}

describe("ログイン後の戻り先", () => {
  it("サイト内のパスはクエリごと引き継ぐ", async () => {
    await renderLogin({ next: "/tickets?a=1&b=2" });

    expect(nextOfLoginLink()).toBe("/tickets?a=1&b=2");
  });

  it.each([
    ["指定なし", {}],
    ["外部 URL", { next: "https://evil.example" }],
    ["プロトコル相対 URL", { next: "//evil.example" }],
    ["複数指定", { next: ["/tickets", "/events"] }],
  ])("%sならトップにする", async (_name, params) => {
    await renderLogin(params);

    expect(nextOfLoginLink()).toBe("/");
  });
});

describe("未登録ユーザーへの案内", () => {
  it("未登録で弾かれたときだけ表示する", async () => {
    await renderLogin({ error: "not_registered" });

    expect(screen.getByRole("alert")).toHaveTextContent("謎部は招待制です");
  });

  it("通常のログインでは表示しない", async () => {
    await renderLogin({});

    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });
});
