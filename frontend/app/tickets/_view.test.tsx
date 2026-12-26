import { render, screen } from "@testing-library/react";
import { expect, it } from "vitest";

import { serveBackend } from "@/test/backend";
import { buildTicket } from "@/test/fixtures";

import { TicketsView } from "./_view";

function serveTickets(tickets: ReturnType<typeof buildTicket>[]) {
  serveBackend({
    user: { getMe: () => ({ id: "me", displayName: "立花" }) },
    ticket: { listTickets: () => ({ tickets }) },
    myPage: {
      listMyUnsettledTickets: () => ({ tickets: [buildTicket()] }),
      listMyUnsettledReceivables: () => ({ tickets: [buildTicket(), buildTicket()] }),
    },
  });
}

it("全員のチケットと、自分の未精算・未回収の件数を示す", async () => {
  serveTickets([
    buildTicket({ id: "ticket-1", eventTitle: "古城からの脱出" }),
    buildTicket({ id: "ticket-2", eventTitle: "深海からの脱出" }),
  ]);

  render(<TicketsView />);

  expect(await screen.findByRole("link", { name: /古城からの脱出/ })).toHaveAttribute("href", "/tickets/ticket-1");
  expect(screen.getByRole("link", { name: /深海からの脱出/ })).toHaveAttribute("href", "/tickets/ticket-2");
  expect(screen.getByText("未精算 1 件・未回収 2 件があります")).toBeInTheDocument();
});

it("チケットがなければその旨を示す", async () => {
  serveTickets([]);

  render(<TicketsView />);

  expect(await screen.findByText("まだチケットが登録されていません。")).toBeInTheDocument();
});
