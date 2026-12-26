import { Code, ConnectError } from "@connectrpc/connect";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import type { CreateTicketRequest } from "@/app/gen/nazobu/v1/ticket_pb";
import { serveBackend } from "@/test/backend";
import { buildEvent } from "@/test/fixtures";
import { fillIn } from "@/test/form";
import { router } from "@/test/navigation";

import { NewTicketForEventView } from "./_view";

const REQUIRED = {
  参加日: "2026-10-10",
  開演時刻: "13:00",
  "一人あたり金額（円）": "4000",
  "定員（このチケットで参加できる最大人数）": "3",
};

async function renderForm(createTicket = vi.fn((_request: CreateTicketRequest) => ({}))) {
  serveBackend({
    user: {
      listUsers: () => ({
        users: [
          { id: "me", displayName: "立花" },
          { id: "aoi", displayName: "あおい" },
        ],
      }),
    },
    event: { getEvent: ({ eventId }) => ({ event: buildEvent({ id: eventId }) }) },
    ticket: { createTicket },
  });
  render(<NewTicketForEventView eventId="event-1" />);
  await screen.findByText("古城からの脱出");
  return { user: userEvent.setup(), createTicket };
}

const submitButton = () => screen.getByRole("button", { name: "登録する" });

describe("登録", () => {
  it("入力した内容で公演にチケットを追加し、一覧へ移る", async () => {
    const { user, createTicket } = await renderForm();
    await fillIn(user, {
      ...REQUIRED,
      "集合時刻（任意）": "12:30",
      "集合場所（任意）": "新宿駅",
      "未登録の同行者（任意・人数）": "1",
      "メモ（任意）": "座席は A 列",
    });
    await user.click(screen.getByRole("checkbox", { name: "立花" }));
    await user.click(screen.getByRole("checkbox", { name: "あおい" }));

    await user.click(submitButton());

    await vi.waitFor(() => expect(router.push).toHaveBeenCalledWith("/tickets"));
    expect(createTicket).toHaveBeenCalledOnce();
    expect(createTicket.mock.calls[0][0]).toMatchObject({
      eventId: "event-1",
      startAt: "2026-10-10T13:00:00+09:00",
      meetingAt: "2026-10-10T12:30:00+09:00",
      meetingPlace: "新宿駅",
      memo: "座席は A 列",
      pricePerPerson: 4000,
      maxParticipants: 3,
      participantUserIds: ["me", "aoi"],
      unregisteredParticipantsCount: 1,
    });
  });

  it("失敗したら理由を示し、再送できる", async () => {
    const { user } = await renderForm(
      vi.fn(() => {
        throw new ConnectError("登録できません", Code.Internal);
      }),
    );
    await fillIn(user, REQUIRED);
    await user.click(screen.getByRole("checkbox", { name: "立花" }));

    await user.click(submitButton());

    expect(await screen.findByText(/登録できません/)).toBeInTheDocument();
    expect(submitButton()).toBeEnabled();
    expect(router.push).not.toHaveBeenCalled();
  });
});

describe("ブラウザの入力チェックでは防げない誤り", () => {
  it.each([
    {
      name: "参加者を選んでいない",
      unregistered: "",
      participants: [],
      message: "参加者を 1 人以上選択してください",
    },
    {
      name: "未登録の同行者を足すと定員を超える",
      unregistered: "2",
      participants: ["立花", "あおい"],
      message: "参加者と未登録の同行者の合計人数が定員を超えています",
    },
  ])("$name なら登録せずに理由を示す", async ({ unregistered, participants, message }) => {
    const { user, createTicket } = await renderForm();
    await fillIn(user, { ...REQUIRED, "未登録の同行者（任意・人数）": unregistered });
    for (const name of participants) {
      await user.click(screen.getByRole("checkbox", { name }));
    }

    await user.click(submitButton());

    expect(await screen.findByText(message)).toBeInTheDocument();
    expect(createTicket).not.toHaveBeenCalled();
  });
});
