// @vitest-environment node
import { getRedirectUrl, unstable_doesMiddlewareMatch } from "next/experimental/testing/server";
import { NextRequest } from "next/server";
import { describe, expect, it } from "vitest";

import { config, proxy } from "./proxy";

describe("proxy", () => {
  it("セッション Cookie があればそのまま通す", () => {
    const request = new NextRequest("https://nazobu.test/tickets", {
      headers: { cookie: "nazobu_session=token" },
    });

    expect(getRedirectUrl(proxy(request))).toBeNull();
  });

  it("セッション Cookie がなければ、元の URL をクエリごと next に載せてログインへ送る", () => {
    const request = new NextRequest("https://nazobu.test/tickets?a=1&b=2");

    const redirectUrl = new URL(getRedirectUrl(proxy(request)) ?? "");

    expect(redirectUrl.origin + redirectUrl.pathname).toBe("https://nazobu.test/login");
    expect(redirectUrl.searchParams.get("next")).toBe("/tickets?a=1&b=2");
  });
});

describe("matcher", () => {
  it.each(["/", "/events", "/tickets/ticket-1/edit"])("画面 %s は認証対象にする", (url) => {
    expect(unstable_doesMiddlewareMatch({ config, url })).toBe(true);
  });

  it.each([
    "/login",
    "/auth/discord/callback",
    "/discord/interactions",
    "/oauth/token",
    "/mcp",
    "/.well-known/oauth-authorization-server",
    "/nazobu.v1.UserService/GetMe",
    "/_next/static/chunks/main.js",
    "/manifest.webmanifest",
    "/icon-192.png",
  ])("Cookie なしで届く %s は素通しする", (url) => {
    expect(unstable_doesMiddlewareMatch({ config, url })).toBe(false);
  });
});
