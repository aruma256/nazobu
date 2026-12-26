import { Code, ConnectError } from "@connectrpc/connect";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { Role } from "@/app/gen/nazobu/v1/user_pb";
import { serveBackend } from "@/test/backend";
import { buildEvent, buildTicket } from "@/test/fixtures";
import { definitionOf } from "@/test/queries";

import { EventsView } from "./_view";

type Backend = Parameters<typeof serveBackend>[0];

async function renderEvents({
  events,
  role = Role.MEMBER,
  event = {},
  myPage = {},
}: {
  events: ReturnType<typeof buildEvent>[];
  role?: Role;
  event?: Backend["event"];
  myPage?: Backend["myPage"];
}) {
  serveBackend({
    user: { getMe: () => ({ id: "me", displayName: "立花", role }) },
    myPage: {
      listMyUnsettledTickets: () => ({}),
      listMyUnsettledReceivables: () => ({}),
      ...myPage,
    },
    event: { listEvents: () => ({ events }), ...event },
  });
  render(<EventsView />);
  await screen.findByRole("heading", { name: "公演一覧" });
}

describe("公演の表示", () => {
  it("公演に紐づくチケットを、自分を先頭にした参加者とともに示す", async () => {
    await renderEvents({
      events: [
        buildEvent({
          doorsOpenMinutesBefore: 0,
          entryDeadlineMinutesBefore: 5,
          tickets: [
            {
              id: "ticket-1",
              startAt: "2026-10-10T13:00:00+09:00",
              pricePerPerson: 4000,
              purchaserName: "あおい",
              participantNames: ["あおい", "立花"],
              unregisteredParticipantsCount: 1,
            },
          ],
        }),
      ],
    });

    expect(definitionOf("開場")).toHaveTextContent("開始 0 分前");
    expect(definitionOf("締切")).toHaveTextContent("開始 5 分前");
    const ticket = screen.getByRole("link", { name: /10\/10/ });
    expect(ticket).toHaveAttribute("href", "/tickets/ticket-1");
    expect(ticket).toHaveTextContent("¥4,000");
    expect(ticket).toHaveTextContent("立替 あおい");
    expect(ticket).toHaveTextContent("参加 立花・あおい・未登録 1 人");
  });

  it("ネタバレチャンネルがある公演にだけ参加ボタンを出す", async () => {
    await renderEvents({
      events: [
        buildEvent({ id: "event-1", title: "あり", hasSpoilerChannel: true }),
        buildEvent({ id: "event-2", title: "なし", hasSpoilerChannel: false }),
      ],
    });

    const [withChannel, withoutChannel] = ["あり", "なし"].map((title) =>
      screen.getByRole("heading", { name: title }).closest("li")!,
    );
    const button = { name: "ネタバレチャンネルに参加" };
    expect(within(withChannel).getByRole("button", button)).toBeInTheDocument();
    expect(within(withoutChannel).queryByRole("button", button)).not.toBeInTheDocument();
  });

  it("未精算と未回収の件数を知らせる", async () => {
    await renderEvents({
      events: [],
      myPage: {
        listMyUnsettledTickets: () => ({ tickets: [buildTicket()] }),
        listMyUnsettledReceivables: () => ({ tickets: [buildTicket(), buildTicket()] }),
      },
    });

    expect(screen.getByText("未精算 1 件・未回収 2 件があります")).toBeInTheDocument();
  });
});

describe("公演の削除", () => {
  const events = [
    buildEvent({ id: "event-1", title: "古城からの脱出" }),
    buildEvent({ id: "event-2", title: "深海からの脱出" }),
  ];

  async function clickDeleteOfFirstEvent() {
    await userEvent.click(screen.getAllByRole("button", { name: "公演を削除" })[0]);
  }

  it("確認のうえで削除し、一覧からその公演だけを消す", async () => {
    const deleteEvent = vi.fn((_request: { eventId: string }) => ({}));
    vi.spyOn(window, "confirm").mockReturnValue(true);
    await renderEvents({ events, role: Role.ADMIN, event: { deleteEvent } });

    await clickDeleteOfFirstEvent();

    await vi.waitFor(() =>
      expect(screen.queryByRole("heading", { name: "古城からの脱出" })).not.toBeInTheDocument(),
    );
    expect(screen.getByRole("heading", { name: "深海からの脱出" })).toBeInTheDocument();
    expect(deleteEvent.mock.calls.map(([request]) => request.eventId)).toEqual(["event-1"]);
  });

  it("確認で取りやめたら削除しない", async () => {
    const deleteEvent = vi.fn(() => ({}));
    vi.spyOn(window, "confirm").mockReturnValue(false);
    await renderEvents({ events, role: Role.ADMIN, event: { deleteEvent } });

    await clickDeleteOfFirstEvent();

    expect(deleteEvent).not.toHaveBeenCalled();
  });

  it("失敗したら理由を示し、公演は残す", async () => {
    vi.spyOn(window, "confirm").mockReturnValue(true);
    await renderEvents({
      events,
      role: Role.ADMIN,
      event: {
        deleteEvent: () => {
          throw new ConnectError("チケットが残っています", Code.FailedPrecondition);
        },
      },
    });

    await clickDeleteOfFirstEvent();

    expect(await screen.findByRole("alert")).toHaveTextContent("チケットが残っています");
    expect(screen.getByRole("heading", { name: "古城からの脱出" })).toBeInTheDocument();
  });

  it("チケットが残っている公演は削除できない", async () => {
    await renderEvents({
      events: [buildEvent({ tickets: [{ id: "ticket-1", startAt: "2026-10-10T13:00:00+09:00" }] })],
      role: Role.ADMIN,
    });

    expect(screen.getByRole("button", { name: "公演を削除" })).toBeDisabled();
  });

  it("管理者以外には削除ボタンを出さない", async () => {
    await renderEvents({ events, role: Role.MEMBER });

    expect(screen.queryByRole("button", { name: "公演を削除" })).not.toBeInTheDocument();
  });
});
