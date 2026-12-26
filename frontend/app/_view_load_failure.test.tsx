import { Code, ConnectError } from "@connectrpc/connect";
import { render, screen } from "@testing-library/react";
import type { ReactElement } from "react";
import { describe, expect, it, vi } from "vitest";

import { serveBackend } from "@/test/backend";
import { router } from "@/test/navigation";

import { HomeView } from "./(home)/_view";
import { ConnectView } from "./connect/_view";
import { NewTicketForEventView } from "./events/[eventId]/tickets/new/_view";
import { EventsView } from "./events/_view";
import { TicketDetailView } from "./tickets/[ticketId]/_view";
import { TicketEditView } from "./tickets/[ticketId]/edit/_view";
import { TicketsView } from "./tickets/_view";
import { NewTicketView } from "./tickets/new/_view";

const VIEWS: [path: string, view: ReactElement][] = [
  ["/", <HomeView />],
  ["/connect", <ConnectView />],
  ["/events", <EventsView />],
  ["/events/event-1/tickets/new", <NewTicketForEventView eventId="event-1" />],
  ["/tickets", <TicketsView />],
  ["/tickets/new", <NewTicketView />],
  ["/tickets/ticket-1", <TicketDetailView ticketId="ticket-1" />],
  ["/tickets/ticket-1/edit", <TicketEditView ticketId="ticket-1" />],
];

function failEveryLoadWith(error: ConnectError) {
  const fail = () => {
    throw error;
  };
  serveBackend({
    user: { getMe: fail, listUsers: fail },
    myPage: {
      listMyUnsettledTickets: fail,
      listMyUnsettledReceivables: fail,
      listMyUpcomingTickets: fail,
      listMonthlyTickets: fail,
    },
    event: { listEvents: fail, getEvent: fail },
    ticket: { listTickets: fail, getTicket: fail },
  });
}

describe.each(VIEWS)("%s", (path, view) => {
  it("未ログインなら、同じ画面に戻れる形でログインへ送る", async () => {
    failEveryLoadWith(new ConnectError("no session", Code.Unauthenticated));

    render(view);

    await vi.waitFor(() =>
      expect(router.replace).toHaveBeenCalledWith(`/login?next=${encodeURIComponent(path)}`),
    );
  });

  it("読み込みに失敗したら理由を示す", async () => {
    failEveryLoadWith(new ConnectError("database is down", Code.Internal));

    render(view);

    expect(await screen.findByText(/読み込みに失敗しました: .*database is down/)).toBeInTheDocument();
    expect(router.replace).not.toHaveBeenCalled();
  });
});

describe.each([
  ["チケット詳細", <TicketDetailView ticketId="ticket-1" />, "指定されたチケットが見つかりませんでした。", "/tickets"],
  ["チケット編集", <TicketEditView ticketId="ticket-1" />, "指定されたチケットが見つかりませんでした。", "/tickets"],
  ["公演へのチケット追加", <NewTicketForEventView eventId="event-1" />, "指定された公演が見つかりませんでした。", "/events"],
])("%s", (_name, view, message, listPath) => {
  it("対象が存在しなければ、その旨と一覧への導線を示す", async () => {
    failEveryLoadWith(new ConnectError("not found", Code.NotFound));

    render(view);

    expect(await screen.findByText(message)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /一覧に戻る/ })).toHaveAttribute("href", listPath);
  });
});
