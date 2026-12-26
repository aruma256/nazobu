import { fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";

import { buildTicket } from "@/test/fixtures";
import { usePathname } from "@/test/navigation";
import { definitionOf } from "@/test/queries";

import { AppHeader, EventCover, TicketCard, UnsettledBanner } from "./_components";

describe("ナビゲーション", () => {
  it.each([
    ["/", "ダッシュボード"],
    ["/events", "公演"],
    ["/tickets/ticket-1/edit", "チケット"],
  ])("%s では「%s」だけを現在地として示す", (pathname, label) => {
    usePathname.mockReturnValue(pathname);
    render(<AppHeader brand="謎部" user="" />);

    for (const nav of screen.getAllByRole("navigation")) {
      const current = within(nav)
        .getAllByRole("link")
        .filter((link) => link.hasAttribute("aria-current"));
      expect(current.map((link) => link.textContent)).toEqual([label]);
    }
  });
});

describe("アカウントメニュー", () => {
  async function openMenu() {
    const user = userEvent.setup();
    render(<AppHeader brand="謎部" user="立花" />);
    const summary = screen.getByLabelText("アカウント");
    await user.click(summary);
    const menu = screen.getByRole("group");
    expect(menu).toHaveAttribute("open");
    return { user, summary, menu };
  }

  it("ユーザーが未取得の間は表示しない", () => {
    render(<AppHeader brand="謎部" user="" />);

    expect(screen.queryByLabelText("アカウント")).not.toBeInTheDocument();
  });

  it("Escape で閉じ、フォーカスを開いたボタンへ戻す", async () => {
    const { user, summary, menu } = await openMenu();
    await user.tab();

    await user.keyboard("{Escape}");

    expect(menu).not.toHaveAttribute("open");
    expect(summary).toHaveFocus();
  });

  it("メニューの外を押すと閉じる", async () => {
    const { user, menu } = await openMenu();

    await user.click(document.body);

    expect(menu).not.toHaveAttribute("open");
  });

  it("フォーカスがメニューの外へ移ると閉じる", async () => {
    const { user, menu } = await openMenu();
    screen.getByRole("button", { name: "ログアウト" }).focus();
    expect(menu).toHaveAttribute("open");

    await user.tab();

    expect(menu).not.toContainElement(document.activeElement as HTMLElement);
    expect(menu).not.toHaveAttribute("open");
  });

  it("メニュー内の文字を押しても閉じない", async () => {
    const { user, menu } = await openMenu();

    await user.click(within(menu).getByText("立花"));

    expect(menu).toHaveAttribute("open");
  });
});

it("EventCover は画像を読み込めなければ枠ごと消える", () => {
  const { container } = render(<EventCover src="https://example.com/404.png" alt="古城からの脱出" />);

  fireEvent.error(screen.getByRole("img", { name: "古城からの脱出" }));

  expect(container).toBeEmptyDOMElement();
});

describe("TicketCard", () => {
  it("開演・終了・開場・集合の時刻を示す", () => {
    render(
      <TicketCard
        myName="立花"
        ticket={buildTicket({
          startAt: "2026-10-10T13:00:00+09:00",
          eventExpectedDurationMinutes: 150,
          eventDoorsOpenMinutesBefore: 15,
          meetingAt: "2026-10-10T12:30:00+09:00",
          meetingPlace: "新宿駅",
        })}
      />,
    );

    expect(definitionOf("開演")).toHaveTextContent("13:00（〜15:30）");
    expect(definitionOf("開場")).toHaveTextContent("12:45");
    expect(definitionOf("集合")).toHaveTextContent("12:30 新宿駅");
  });

  it("開場が開演と同時（0 分前）でも開場時刻を示す", () => {
    render(<TicketCard myName="立花" ticket={buildTicket({ eventDoorsOpenMinutesBefore: 0 })} />);

    expect(definitionOf("開場")).toHaveTextContent("13:00");
  });

  it("未設定の開場と集合は項目ごと出さない", () => {
    render(<TicketCard myName="立花" ticket={buildTicket()} />);

    expect(screen.queryByText("開場")).not.toBeInTheDocument();
    expect(screen.queryByText("集合")).not.toBeInTheDocument();
  });

  it("参加者は自分を先頭に並べ、未登録の同行者も人数と残り枠に数える", () => {
    render(
      <TicketCard
        myName="立花"
        ticket={buildTicket({
          participantNames: ["うみ", "あおい", "立花"],
          unregisteredParticipantsCount: 2,
          maxParticipants: 6,
        })}
      />,
    );

    expect(definitionOf("参加")).toHaveTextContent("立花・あおい・うみ・未登録 2 人");
    expect(definitionOf("定員")).toHaveTextContent("5/6（残り1）");
  });

  it("満員なら残り枠を出さない", () => {
    render(
      <TicketCard
        myName="立花"
        ticket={buildTicket({ participantNames: ["立花", "あおい"], maxParticipants: 2 })}
      />,
    );

    expect(definitionOf("定員")).toHaveTextContent(/^2\/2$/);
  });
});

describe("UnsettledBanner", () => {
  it.each([
    [2, 0, "未精算 2 件があります"],
    [0, 3, "未回収 3 件があります"],
    [2, 3, "未精算 2 件・未回収 3 件があります"],
  ])("未精算 %i 件・未回収 %i 件なら、ある分だけを知らせる", (unsettled, receivables, message) => {
    render(<UnsettledBanner unsettledCount={unsettled} receivablesCount={receivables} />);

    expect(screen.getByRole("link")).toHaveTextContent(message);
  });

  it("どちらもなければ何も出さない", () => {
    const { container } = render(<UnsettledBanner unsettledCount={0} receivablesCount={0} />);

    expect(container).toBeEmptyDOMElement();
  });
});
