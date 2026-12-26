import { Code, ConnectError } from "@connectrpc/connect";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import type { UpdateTicketWithEventRequest } from "@/app/gen/nazobu/v1/ticket_pb";
import { serveBackend } from "@/test/backend";
import { buildEvent, buildTicket } from "@/test/fixtures";
import { fillIn } from "@/test/form";
import { router } from "@/test/navigation";

import { TicketEditView } from "./_view";

const TICKET = buildTicket({
  startAt: "2026-10-10T00:30:00+09:00",
  meetingAt: "2026-10-10T00:10:00+09:00",
  meetingPlace: "新宿駅",
  memo: "座席は A 列",
  pricePerPerson: 4000,
  maxParticipants: 4,
  unregisteredParticipantsCount: 1,
});

const EVENT = buildEvent({
  catchphrase: "謎を解け",
  doorsOpenMinutesBefore: 0,
  entryDeadlineMinutesBefore: 5,
  expectedDurationMinutes: 90,
  tickets: [{ id: "ticket-1" }],
});

function serveTicket({
  canEdit = true,
  event = EVENT,
  updateTicketWithEvent = vi.fn((_request: UpdateTicketWithEventRequest) => ({})),
} = {}) {
  serveBackend({
    event: { getEvent: ({ eventId }) => (eventId === event.id ? { event } : {}) },
    ticket: {
      getTicket: ({ ticketId }) => ({
        ticket: ticketId === TICKET.id ? TICKET : undefined,
        participants: [
          { userId: "aoi", name: "あおい" },
          { userId: "me", name: "立花", isPurchaser: true },
        ],
        canEdit,
      }),
      updateTicketWithEvent,
    },
  });
  return updateTicketWithEvent;
}

async function renderForm() {
  render(<TicketEditView ticketId="ticket-1" />);
  await screen.findByRole("heading", { name: "公演と参加チケットを編集" });
  return userEvent.setup();
}

const submitButton = () => screen.getByRole("button", { name: "更新する" });

it("編集権限がなければフォームを出さず、詳細への導線を示す", async () => {
  serveTicket({ canEdit: false });

  render(<TicketEditView ticketId="ticket-1" />);

  expect(await screen.findByText("このチケットを編集する権限がありません。")).toBeInTheDocument();
  expect(screen.getByRole("link", { name: "詳細に戻る" })).toHaveAttribute("href", "/tickets/ticket-1");
  expect(screen.queryByRole("button", { name: "更新する" })).not.toBeInTheDocument();
});

describe("更新", () => {
  it("何も変えずに送信すると、元の内容がそのまま送られる", async () => {
    const updateTicketWithEvent = serveTicket();
    const user = await renderForm();

    await user.click(submitButton());

    await vi.waitFor(() => expect(router.push).toHaveBeenCalledWith("/tickets/ticket-1"));
    expect(updateTicketWithEvent).toHaveBeenCalledOnce();
    expect(updateTicketWithEvent.mock.calls[0][0]).toMatchObject({
      ticketId: "ticket-1",
      eventTitle: "古城からの脱出",
      eventUrl: "https://example.com/castle",
      eventCatchphrase: "謎を解け",
      eventDoorsOpenMinutesBefore: 0,
      eventEntryDeadlineMinutesBefore: 5,
      eventExpectedDurationMinutes: 90,
      startAt: "2026-10-10T00:30:00+09:00",
      meetingAt: "2026-10-10T00:10:00+09:00",
      meetingPlace: "新宿駅",
      memo: "座席は A 列",
      pricePerPerson: 4000,
      maxParticipants: 4,
      purchasedByUserId: "me",
      unregisteredParticipantsCount: 1,
    });
  });

  it("変更した項目と、空にして未設定へ戻した項目を反映する", async () => {
    const updateTicketWithEvent = serveTicket();
    const user = await renderForm();
    await fillIn(user, {
      タイトル: "深海からの脱出",
      "開場（任意・開始の何分前か）": "",
      参加日: "2026-11-03",
      "集合時刻（任意）": "",
      "未登録の同行者（任意・人数）": "",
    });
    await user.selectOptions(screen.getByLabelText("立替者"), "あおい");

    await user.click(submitButton());

    await vi.waitFor(() => expect(updateTicketWithEvent).toHaveBeenCalledOnce());
    const [request] = updateTicketWithEvent.mock.calls[0];
    expect(request.eventDoorsOpenMinutesBefore).toBeUndefined();
    expect(request).toMatchObject({
      eventTitle: "深海からの脱出",
      startAt: "2026-11-03T00:30:00+09:00",
      meetingAt: "",
      unregisteredParticipantsCount: 0,
      purchasedByUserId: "aoi",
    });
  });

  it("定員が参加者と未登録の同行者の合計に満たなければ、更新せずに理由を示す", async () => {
    const updateTicketWithEvent = serveTicket();
    const user = await renderForm();
    await fillIn(user, { "定員（このチケットで参加できる最大人数）": "2" });

    await user.click(submitButton());

    expect(
      await screen.findByText("定員は参加者と未登録の同行者の合計人数（3 人）以上で入力してください"),
    ).toBeInTheDocument();
    expect(updateTicketWithEvent).not.toHaveBeenCalled();
  });

  it("失敗したら理由を示し、再送できる", async () => {
    serveTicket({
      updateTicketWithEvent: vi.fn(() => {
        throw new ConnectError("更新できません", Code.Internal);
      }),
    });
    const user = await renderForm();

    await user.click(submitButton());

    expect(await screen.findByText(/更新できません/)).toBeInTheDocument();
    expect(submitButton()).toBeEnabled();
    expect(router.push).not.toHaveBeenCalled();
  });
});

describe("公演の変更が波及することの警告", () => {
  it("同じ公演に他のチケットがあれば、その件数を示す", async () => {
    serveTicket({ event: buildEvent({ tickets: [{ id: "ticket-1" }, { id: "ticket-2" }, { id: "ticket-3" }] }) });

    await renderForm();

    expect(screen.getByText(/この公演には他に 2 件のチケットがあります/)).toBeInTheDocument();
  });

  it("このチケットだけなら出さない", async () => {
    serveTicket();

    await renderForm();

    expect(screen.queryByText(/この公演には他に/)).not.toBeInTheDocument();
  });
});
