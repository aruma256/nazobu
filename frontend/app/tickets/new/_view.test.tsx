import { Code, ConnectError } from "@connectrpc/connect";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import type { CreateTicketWithEventRequest } from "@/app/gen/nazobu/v1/ticket_pb";
import { serveBackend } from "@/test/backend";
import { fillIn } from "@/test/form";
import { router } from "@/test/navigation";

import { NewTicketView } from "./_view";

const REQUIRED = {
  タイトル: "古城からの脱出",
  URL: "https://example.com/castle",
  参加日: "2026-10-10",
  開演時刻: "13:00",
  "一人あたり金額（円）": "4000",
  "定員（このチケットで参加できる最大人数）": "3",
};

async function renderForm(
  createTicketWithEvent = vi.fn((_request: CreateTicketWithEventRequest) => ({
    ticket: { id: "ticket-new" },
  })),
) {
  serveBackend({
    user: {
      listUsers: () => ({
        users: [
          { id: "me", displayName: "立花" },
          { id: "aoi", displayName: "あおい" },
        ],
      }),
    },
    ticket: { createTicketWithEvent },
  });
  render(<NewTicketView />);
  await screen.findByRole("heading", { name: "公演と参加チケットを登録" });
  return { user: userEvent.setup(), createTicketWithEvent };
}

const submitButton = () => screen.getByRole("button", { name: "登録する" });

describe("登録", () => {
  it("入力した内容で公演とチケットを登録し、作成したチケットへ移る", async () => {
    const { user, createTicketWithEvent } = await renderForm();
    await fillIn(user, {
      ...REQUIRED,
      タイトル: " 古城からの脱出 ",
      "キャッチコピー（任意）": "謎を解け",
      "開場（任意・開始の何分前か）": "15",
      "入場締切（任意・開始の何分前か）": "0",
      想定所要時間: "90",
      "集合時刻（任意）": "12:30",
      "集合場所（任意）": "新宿駅",
      "未登録の同行者（任意・人数）": "1",
      "メモ（任意）": "座席は A 列",
    });
    await user.click(screen.getByRole("checkbox", { name: "立花" }));
    await user.click(screen.getByRole("checkbox", { name: "あおい" }));

    await user.click(submitButton());

    await vi.waitFor(() => expect(router.push).toHaveBeenCalledWith("/tickets/ticket-new"));
    expect(createTicketWithEvent).toHaveBeenCalledOnce();
    expect(createTicketWithEvent.mock.calls[0][0]).toMatchObject({
      eventTitle: "古城からの脱出",
      eventUrl: "https://example.com/castle",
      eventCatchphrase: "謎を解け",
      eventDoorsOpenMinutesBefore: 15,
      eventEntryDeadlineMinutesBefore: 0,
      eventExpectedDurationMinutes: 90,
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

  it("任意項目を空のままにすると、0 ではなく未設定として登録する", async () => {
    const { user, createTicketWithEvent } = await renderForm();
    await fillIn(user, REQUIRED);
    await user.click(screen.getByRole("checkbox", { name: "立花" }));

    await user.click(submitButton());

    await vi.waitFor(() => expect(createTicketWithEvent).toHaveBeenCalledOnce());
    const [request] = createTicketWithEvent.mock.calls[0];
    expect(request.eventDoorsOpenMinutesBefore).toBeUndefined();
    expect(request.eventEntryDeadlineMinutesBefore).toBeUndefined();
    expect(request).toMatchObject({
      eventExpectedDurationMinutes: 120,
      meetingAt: "",
      unregisteredParticipantsCount: 0,
    });
  });

  it("失敗したら理由を示し、入力を残したまま再送できる", async () => {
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
    expect(screen.getByLabelText("タイトル")).toHaveValue("古城からの脱出");
    expect(router.push).not.toHaveBeenCalled();
  });
});

describe("ブラウザの入力チェックでは防げない誤り", () => {
  it.each<{
    name: string;
    values: Record<string, string>;
    participants: string[];
    message: string;
  }>([
    {
      name: "タイトルが空白だけ",
      values: { タイトル: "   " },
      participants: ["立花"],
      message: "公演のタイトルと URL を入力してください",
    },
    {
      name: "参加者を選んでいない",
      values: {},
      participants: [],
      message: "参加者を 1 人以上選択してください",
    },
    {
      name: "未登録の同行者を足すと定員を超える",
      values: { "未登録の同行者（任意・人数）": "2" },
      participants: ["立花", "あおい"],
      message: "参加者と未登録の同行者の合計人数が定員を超えています",
    },
  ])("$name なら登録せずに理由を示す", async ({ values, participants, message }) => {
    const { user, createTicketWithEvent } = await renderForm();
    await fillIn(user, { ...REQUIRED, ...values });
    for (const name of participants) {
      await user.click(screen.getByRole("checkbox", { name }));
    }

    await user.click(submitButton());

    expect(await screen.findByText(message)).toBeInTheDocument();
    expect(createTicketWithEvent).not.toHaveBeenCalled();
  });
});
