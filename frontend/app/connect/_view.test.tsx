import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";

import { serveBackend } from "@/test/backend";

import { ConnectView } from "./_view";

const MCP_URL = `${window.location.origin}/mcp`;

beforeEach(() => {
  serveBackend({ user: { getMe: () => ({ id: "me", displayName: "立花" }) } });
});

it.each([
  ["接続 URL", MCP_URL],
  ["プロンプト", `${MCP_URL} に MCP で接続して。`],
  ["client_id", "muse"],
])("%s をコピーできる", async (label, expected) => {
  const user = userEvent.setup();
  render(<ConnectView />);

  await user.click(await screen.findByRole("button", { name: `${label}をコピー` }));

  expect(await screen.findByRole("button", { name: "コピーしました" })).toBeInTheDocument();
  expect(await navigator.clipboard.readText()).toBe(expected);
});

it("コピーできなければ失敗を示す", async () => {
  const user = userEvent.setup();
  vi.spyOn(navigator.clipboard, "writeText").mockRejectedValue(new Error("denied"));
  render(<ConnectView />);

  await user.click(await screen.findByRole("button", { name: "接続 URLをコピー" }));

  expect(await screen.findByRole("button", { name: "コピーできませんでした" })).toBeInTheDocument();
});
