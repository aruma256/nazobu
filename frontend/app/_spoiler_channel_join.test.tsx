import { Code, ConnectError } from "@connectrpc/connect";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";

import { serveBackend } from "@/test/backend";
import { router } from "@/test/navigation";

import { SpoilerChannelJoin } from "./_spoiler_channel_join";

const CHANNEL_URL = "https://discord.com/channels/1/2";

async function clickJoin({ confirmed }: { confirmed: boolean }) {
  vi.spyOn(window, "confirm").mockReturnValue(confirmed);
  render(
    <SpoilerChannelJoin
      eventId="event-1"
      eventTitle="古城からの脱出"
      loginRedirectPath="/tickets/ticket-1"
    />,
  );
  await userEvent.click(screen.getByRole("button", { name: "ネタバレチャンネルに参加" }));
}

it("ネタバレを了承すると参加し、チャンネルへのリンクを出す", async () => {
  const joinEventSpoilerChannel = vi.fn(({ eventId }: { eventId: string }) => ({
    discordChannelUrl: eventId === "event-1" ? CHANNEL_URL : "",
  }));
  serveBackend({ event: { joinEventSpoilerChannel } });

  await clickJoin({ confirmed: true });

  expect(await screen.findByRole("link", { name: "Discord で開く" })).toHaveAttribute("href", CHANNEL_URL);
});

it("了承しなければ参加しない", async () => {
  const joinEventSpoilerChannel = vi.fn(() => ({ discordChannelUrl: CHANNEL_URL }));
  serveBackend({ event: { joinEventSpoilerChannel } });

  await clickJoin({ confirmed: false });

  expect(joinEventSpoilerChannel).not.toHaveBeenCalled();
});

it("失敗したら理由を示し、再度押せる", async () => {
  serveBackend({
    event: {
      joinEventSpoilerChannel: () => {
        throw new ConnectError("Discord に接続できません", Code.Unavailable);
      },
    },
  });

  await clickJoin({ confirmed: true });

  expect(await screen.findByRole("alert")).toHaveTextContent("Discord に接続できません");
  expect(screen.getByRole("button", { name: "ネタバレチャンネルに参加" })).toBeEnabled();
});

it("セッションが切れていたら、元の画面に戻れる形でログインへ送る", async () => {
  serveBackend({
    event: {
      joinEventSpoilerChannel: () => {
        throw new ConnectError("no session", Code.Unauthenticated);
      },
    },
  });

  await clickJoin({ confirmed: true });

  await vi.waitFor(() =>
    expect(router.replace).toHaveBeenCalledWith("/login?next=%2Ftickets%2Fticket-1"),
  );
});
