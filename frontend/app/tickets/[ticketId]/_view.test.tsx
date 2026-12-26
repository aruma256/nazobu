import { type MessageInitShape } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import type { GetTicketResponseSchema } from "@/app/gen/nazobu/v1/ticket_pb";
import { Role } from "@/app/gen/nazobu/v1/user_pb";
import { serveBackend } from "@/test/backend";
import { buildTicket } from "@/test/fixtures";
import { router } from "@/test/navigation";
import { definitionOf, sectionOf } from "@/test/queries";

import { TicketDetailView } from "./_view";

type Backend = Parameters<typeof serveBackend>[0];

const ME = { userId: "me", name: "立花", settled: true, isPurchaser: true };
const AOI = { userId: "aoi", name: "あおい", settled: false };
const UMI = { userId: "umi", name: "うみ", settled: true };

const USERS = [
  { id: "me", displayName: "立花" },
  { id: "aoi", displayName: "あおい" },
  { id: "umi", displayName: "うみ" },
  { id: "sora", displayName: "そら" },
];

function assertTicketId({ ticketId }: { ticketId: string }) {
  if (ticketId !== "ticket-1") throw new ConnectError("unknown ticket", Code.NotFound);
}

async function renderDetail({
  detail = {},
  role = Role.MEMBER,
  ticket = {},
  event = {},
}: {
  detail?: MessageInitShape<typeof GetTicketResponseSchema>;
  role?: Role;
  ticket?: Backend["ticket"];
  event?: Backend["event"];
} = {}) {
  serveBackend({
    user: {
      getMe: () => ({ id: "me", displayName: "立花", role }),
      listUsers: () => ({ users: USERS }),
    },
    ticket: {
      getTicket: (request) => {
        assertTicketId(request);
        return { ticket: buildTicket(), participants: [ME], ...detail };
      },
      ...ticket,
    },
    event,
  });
  render(<TicketDetailView ticketId="ticket-1" />);
  await screen.findByRole("heading", { name: "チケット詳細" });
  return userEvent.setup();
}

function participantRow(name: string) {
  return within(sectionOf("参加者")).getByText(name).closest("li")!;
}

describe("チケット情報", () => {
  it("時刻と、未登録の同行者を含めた人数を示す", async () => {
    await renderDetail({
      detail: {
        ticket: buildTicket({
          startAt: "2026-10-10T13:00:00+09:00",
          eventExpectedDurationMinutes: 150,
          eventDoorsOpenMinutesBefore: 15,
          meetingAt: "2026-10-10T12:30:00+09:00",
          meetingPlace: "新宿駅",
          maxParticipants: 6,
          unregisteredParticipantsCount: 1,
        }),
        participants: [ME, AOI],
      },
    });

    expect(definitionOf("開演")).toHaveTextContent("13:00（〜15:30）");
    expect(definitionOf("開場")).toHaveTextContent("12:45");
    expect(definitionOf("集合")).toHaveTextContent("12:30 新宿駅");
    expect(definitionOf("定員")).toHaveTextContent("3 / 6 人（未登録 1 人を含む）");
  });

  it.each([
    ["集合時刻があれば集合から", "2026-10-10T12:30:00+09:00", "20261010T123000/20261010T150000"],
    ["集合時刻がなければ開演から", "", "20261010T130000/20261010T150000"],
  ])("カレンダーの予定は、%s終演までにする", async (_name, meetingAt, dates) => {
    await renderDetail({ detail: { ticket: buildTicket({ meetingAt, meetingPlace: "新宿駅" }) } });

    const href = screen.getByRole("link", { name: "Google カレンダーに追加" }).getAttribute("href");
    const params = new URL(href ?? "").searchParams;
    expect(Object.fromEntries(params)).toMatchObject({
      text: "古城からの脱出",
      dates,
      ctz: "Asia/Tokyo",
      location: "新宿駅",
    });
  });
});

describe("編集権限", () => {
  it("権限がなければ、編集・削除・参加者の操作を出さない", async () => {
    await renderDetail({ detail: { canEdit: false, participants: [ME, AOI] } });

    expect(screen.queryByRole("link", { name: "チケット情報を編集" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "チケットを削除" })).not.toBeInTheDocument();
    expect(within(sectionOf("参加者")).queryByRole("button")).not.toBeInTheDocument();
  });

  it("権限があれば、編集画面への導線を出す", async () => {
    await renderDetail({ detail: { canEdit: true } });

    expect(screen.getByRole("link", { name: "チケット情報を編集" })).toHaveAttribute(
      "href",
      "/tickets/ticket-1/edit",
    );
  });
});

describe("チケットの削除", () => {
  it("確認のうえで削除し、一覧へ移る", async () => {
    const deleteTicket = vi.fn((_request: { ticketId: string }) => ({}));
    vi.spyOn(window, "confirm").mockReturnValue(true);
    const user = await renderDetail({ detail: { canEdit: true }, ticket: { deleteTicket } });

    await user.click(screen.getByRole("button", { name: "チケットを削除" }));

    await vi.waitFor(() => expect(router.replace).toHaveBeenCalledWith("/tickets"));
    expect(deleteTicket.mock.calls.map(([request]) => request.ticketId)).toEqual(["ticket-1"]);
  });

  it("確認で取りやめたら削除しない", async () => {
    const deleteTicket = vi.fn(() => ({}));
    vi.spyOn(window, "confirm").mockReturnValue(false);
    const user = await renderDetail({ detail: { canEdit: true }, ticket: { deleteTicket } });

    await user.click(screen.getByRole("button", { name: "チケットを削除" }));

    expect(deleteTicket).not.toHaveBeenCalled();
  });

  it("失敗したら理由を示し、再度押せる", async () => {
    vi.spyOn(window, "confirm").mockReturnValue(true);
    const user = await renderDetail({
      detail: { canEdit: true },
      ticket: {
        deleteTicket: () => {
          throw new ConnectError("削除できません", Code.Internal);
        },
      },
    });

    await user.click(screen.getByRole("button", { name: "チケットを削除" }));

    expect(await screen.findByText(/エラー: .*削除できません/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "チケットを削除" })).toBeEnabled();
    expect(router.replace).not.toHaveBeenCalled();
  });
});

describe("参加者", () => {
  it("自分を先頭に並べ、それぞれの精算状態を示す", async () => {
    await renderDetail({
      detail: {
        ticket: buildTicket({ unregisteredParticipantsCount: 2 }),
        participants: [UMI, AOI, ME],
      },
    });

    const rows = within(sectionOf("参加者")).getAllByRole("listitem");
    expect(rows.map((row) => row.textContent)).toEqual([
      "立花立替",
      "あおい未精算",
      "うみ精算済",
      "未登録の同行者 2 人精算対象外",
    ]);
  });

  it("精算状態を双方向に切り替えられる", async () => {
    let settled = false;
    const user = await renderDetail({
      ticket: {
        getTicket: () => ({
          ticket: buildTicket(),
          participants: [ME, { ...AOI, settled }],
          canEdit: true,
        }),
        updateTicketParticipantSettlement: (request) => {
          assertTicketId(request);
          if (request.userId === "aoi") settled = request.settled;
          return {};
        },
      },
    });

    await user.click(within(participantRow("あおい")).getByRole("button", { name: "精算済にする" }));

    expect(await within(participantRow("あおい")).findByText("精算済")).toBeInTheDocument();

    await user.click(within(participantRow("あおい")).getByRole("button", { name: "未精算に戻す" }));

    expect(await within(participantRow("あおい")).findByText("未精算")).toBeInTheDocument();
  });

  it("参加者を外せるが、立替者は精算も削除もできない", async () => {
    let participants = [ME, AOI];
    const user = await renderDetail({
      ticket: {
        getTicket: () => ({ ticket: buildTicket(), participants, canEdit: true }),
        removeTicketParticipant: (request) => {
          assertTicketId(request);
          participants = participants.filter((p) => p.userId !== request.userId);
          return {};
        },
      },
    });
    expect(within(participantRow("立花")).queryByRole("button")).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "あおい を削除" }));

    await vi.waitFor(() =>
      expect(screen.queryByRole("button", { name: "あおい を削除" })).not.toBeInTheDocument(),
    );
    expect(screen.getByRole("checkbox", { name: "あおい" })).toBeInTheDocument();
  });

  it("未参加のユーザーだけを候補に出し、選んだ人をまとめて追加する", async () => {
    const participants = [ME, AOI];
    const user = await renderDetail({
      ticket: {
        getTicket: () => ({ ticket: buildTicket(), participants, canEdit: true }),
        addTicketParticipants: (request) => {
          assertTicketId(request);
          participants.push(...request.userIds.map((userId) => ({ ...UMI, userId, name: `追加した ${userId}` })));
          return {};
        },
      },
    });
    const candidates = screen.getAllByRole("checkbox").map((box) => box.closest("label")?.textContent);
    expect(candidates).toEqual(["うみ", "そら"]);

    await user.click(screen.getByRole("checkbox", { name: "うみ" }));
    await user.click(screen.getByRole("checkbox", { name: "そら" }));
    await user.click(screen.getByRole("button", { name: "選択した 2 人を追加" }));

    expect(await screen.findByRole("button", { name: "追加した umi を削除" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "追加した sora を削除" })).toBeInTheDocument();
  });

  it("未登録の同行者を含めた残り枠より多くは追加できない", async () => {
    const user = await renderDetail({
      detail: {
        ticket: buildTicket({ maxParticipants: 3, unregisteredParticipantsCount: 1 }),
        canEdit: true,
      },
    });

    await user.click(screen.getByRole("checkbox", { name: "あおい" }));
    expect(screen.getByRole("button", { name: "選択した 1 人を追加" })).toBeEnabled();

    await user.click(screen.getByRole("checkbox", { name: "うみ" }));
    expect(screen.getByRole("button", { name: "選択した 2 人を追加" })).toBeDisabled();
    expect(screen.getByText("選択中の人数が定員を超えています。")).toBeInTheDocument();
  });

  it("満員なら候補を出さない", async () => {
    await renderDetail({
      detail: {
        ticket: buildTicket({ maxParticipants: 2, unregisteredParticipantsCount: 1 }),
        canEdit: true,
      },
    });

    expect(screen.getByText("定員に達しているため追加できません。")).toBeInTheDocument();
    expect(screen.queryByRole("checkbox")).not.toBeInTheDocument();
  });

  it("更新に失敗したら理由を示し、再度操作できる", async () => {
    const user = await renderDetail({
      detail: { participants: [ME, AOI], canEdit: true },
      ticket: {
        updateTicketParticipantSettlement: () => {
          throw new ConnectError("更新できません", Code.Internal);
        },
      },
    });

    await user.click(screen.getByRole("button", { name: "精算済にする" }));

    expect(await screen.findByText(/エラー: .*更新できません/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "精算済にする" })).toBeEnabled();
  });

  it("操作中にセッションが切れていたらログインへ送る", async () => {
    const user = await renderDetail({
      detail: { participants: [ME, AOI], canEdit: true },
      ticket: {
        updateTicketParticipantSettlement: () => {
          throw new ConnectError("no session", Code.Unauthenticated);
        },
      },
    });

    await user.click(screen.getByRole("button", { name: "精算済にする" }));

    await vi.waitFor(() =>
      expect(router.replace).toHaveBeenCalledWith("/login?next=%2Ftickets%2Fticket-1"),
    );
  });
});

describe("ネタバレチャンネル", () => {
  const CHANNEL_URL = "https://discord.com/channels/1/2";
  const CREATE = { name: "ネタバレチャンネルを作成" };
  const GRANT = { name: "このチケットの参加者に権限を付与" };
  const LINK = { name: "既存チャンネルを紐づける" };
  const JOIN = { name: "ネタバレチャンネルに参加" };

  it("管理者が作成すると、以後は権限の付与に切り替わる", async () => {
    let discordSpoilerChannelUrl = "";
    const user = await renderDetail({
      role: Role.ADMIN,
      ticket: {
        getTicket: () => ({ ticket: buildTicket(), participants: [ME], discordSpoilerChannelUrl }),
        grantTicketSpoilerChannelAccess: (request) => {
          assertTicketId(request);
          discordSpoilerChannelUrl = CHANNEL_URL;
          return {};
        },
      },
    });

    await user.click(screen.getByRole("button", CREATE));

    expect(await screen.findByText("Discord ネタバレチャンネルを作成しました。")).toBeInTheDocument();
    expect(screen.getByRole("button", GRANT)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Discord で開く" })).toHaveAttribute("href", CHANNEL_URL);
    expect(screen.queryByRole("button", LINK)).not.toBeInTheDocument();
  });

  it("管理者は既存のチャンネルを公演に紐づけられる", async () => {
    const linkEventSpoilerChannel = vi.fn((_request: { eventId: string; discordChannel: string }) => ({}));
    const user = await renderDetail({ role: Role.ADMIN, event: { linkEventSpoilerChannel } });

    await user.type(screen.getByLabelText("既存のネタバレチャンネルを紐づける"), CHANNEL_URL);
    await user.click(screen.getByRole("button", LINK));

    expect(
      await screen.findByText("この公演に既存の Discord チャンネルを紐づけました。"),
    ).toBeInTheDocument();
    expect(linkEventSpoilerChannel.mock.calls[0][0]).toMatchObject({
      eventId: "event-1",
      discordChannel: CHANNEL_URL,
    });
  });

  it.each([
    ["2026-08-29T23:59:00+09:00", 0],
    ["2026-08-30T00:00:00+09:00", 1],
  ])("開演が %s のチケットの作成ボタンは %i 個（機能の開始は 8/30）", async (startAt, count) => {
    await renderDetail({ role: Role.ADMIN, detail: { ticket: buildTicket({ startAt }) } });

    expect(screen.queryAllByRole("button", CREATE)).toHaveLength(count);
  });

  it.each([
    ["あれば参加だけができる", CHANNEL_URL, 1],
    ["なければ何もできない", "", 0],
  ])("管理者以外は、チャンネルが%s", async (_name, discordSpoilerChannelUrl, joinCount) => {
    await renderDetail({ role: Role.MEMBER, detail: { discordSpoilerChannelUrl } });

    expect(screen.queryAllByRole("button", JOIN)).toHaveLength(joinCount);
    for (const adminOnly of [CREATE, GRANT, LINK]) {
      expect(screen.queryByRole("button", adminOnly)).not.toBeInTheDocument();
    }
  });
});

describe("グループ分け", () => {
  function groups() {
    return within(sectionOf("グループ分け"))
      .getAllByRole("list")
      .map((list) => within(list).getAllByRole("listitem").map((item) => item.textContent));
  }

  it("未登録の同行者も含めた全員を、指定した人数ずつに重複なく分ける", async () => {
    const user = await renderDetail({
      detail: {
        ticket: buildTicket({ unregisteredParticipantsCount: 2 }),
        participants: [ME, AOI, UMI],
      },
    });
    const size = screen.getByRole("spinbutton");
    await user.clear(size);
    await user.type(size, "2");

    await user.click(screen.getByRole("button", { name: "シャッフル" }));

    expect(groups().map((group) => group.length)).toEqual([2, 2, 1]);
    expect(groups().flat().sort()).toEqual(
      ["立花", "あおい", "うみ", "（未登録ユーザー）", "（未登録ユーザー）"].sort(),
    );
  });

  it("人数が全員より多くても 1 グループにまとめる", async () => {
    const user = await renderDetail({ detail: { participants: [ME, AOI] } });
    const size = screen.getByRole("spinbutton");
    await user.clear(size);
    await user.type(size, "10");

    await user.click(screen.getByRole("button", { name: "シャッフル" }));

    expect(groups().map((group) => group.length)).toEqual([2]);
  });

  it("1 人だけなら出さない", async () => {
    await renderDetail({ detail: { participants: [ME] } });

    expect(screen.queryByRole("heading", { name: "グループ分け" })).not.toBeInTheDocument();
  });
});
