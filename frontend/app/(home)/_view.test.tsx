import { Code, ConnectError } from "@connectrpc/connect";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { serveBackend } from "@/test/backend";
import { buildTicket } from "@/test/fixtures";
import { sectionOf } from "@/test/queries";

import { HomeView } from "./_view";

type Backend = Parameters<typeof serveBackend>[0];

async function renderHome(myPage: Backend["myPage"] = {}) {
  serveBackend({
    user: { getMe: () => ({ id: "me", displayName: "立花" }) },
    myPage: {
      listMyUnsettledTickets: () => ({}),
      listMyUnsettledReceivables: () => ({}),
      listMyUpcomingTickets: () => ({}),
      listMonthlyTickets: () => ({ year: 2026, month: 1 }),
      ...myPage,
    },
  });
  const user = userEvent.setup();
  render(<HomeView />);
  await screen.findByRole("heading", { name: "ダッシュボード" });
  return user;
}

beforeEach(() => {
  vi.useFakeTimers({ toFake: ["Date"], now: new Date("2026-02-10T12:00:00+09:00") });
});

describe("チケットの振り分け", () => {
  it("未精算・未回収・今後の予定をそれぞれの欄に出す", async () => {
    await renderHome({
      listMyUnsettledTickets: () => ({ tickets: [buildTicket({ eventTitle: "払う公演" })] }),
      listMyUnsettledReceivables: () => ({ tickets: [buildTicket({ eventTitle: "集める公演" })] }),
      listMyUpcomingTickets: () => ({ tickets: [buildTicket({ eventTitle: "これからの公演" })] }),
    });

    expect(within(sectionOf("未精算")).getByRole("link", { name: /払う公演/ })).toBeInTheDocument();
    expect(within(sectionOf("未回収")).getByRole("link", { name: /集める公演/ })).toBeInTheDocument();
    expect(
      within(sectionOf("あなたの今後の予定")).getByRole("link", { name: /これからの公演/ }),
    ).toBeInTheDocument();
  });

  it("未精算も未回収もなければ、その欄を出さない", async () => {
    await renderHome();

    expect(screen.queryByRole("heading", { name: "未精算" })).not.toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "未回収" })).not.toBeInTheDocument();
    expect(screen.getByText("参加予定の公演はありません。")).toBeInTheDocument();
  });
});

describe("月ごとの履歴", () => {
  const listMonthlyTickets = ({ year, month }: { year: number; month: number }) => {
    const shown = year === 0 ? { year: 2026, month: 1 } : { year, month };
    const title = `${shown.year}-${shown.month} の公演`;
    return { ...shown, monthly: [{ ticketId: title, eventTitle: title, startAt: "2026-01-05T13:00:00+09:00" }] };
  };

  it("年をまたいで前後の月へ移動できる", async () => {
    const user = await renderHome({ listMonthlyTickets });

    await user.click(screen.getByRole("button", { name: "前の月" }));

    expect(await screen.findByRole("heading", { name: "あなたの 2025 年 12 月の履歴" })).toBeInTheDocument();
    expect(await screen.findByText("2025-12 の公演")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "次の月" }));

    expect(await screen.findByRole("heading", { name: "あなたの 2026 年 1 月の履歴" })).toBeInTheDocument();
    expect(await screen.findByText("2026-1 の公演")).toBeInTheDocument();
  });

  it("今月より先へは進めない", async () => {
    const user = await renderHome({ listMonthlyTickets });

    await user.click(screen.getByRole("button", { name: "次の月" }));
    await screen.findByText("2026-2 の公演");

    expect(screen.getByRole("button", { name: "次の月" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "前の月" })).toBeEnabled();
  });

  it("移動に失敗したら元の月の表示に戻す", async () => {
    const user = await renderHome({
      listMonthlyTickets: (request) => {
        if (request.year !== 0) throw new ConnectError("down", Code.Unavailable);
        return listMonthlyTickets(request);
      },
    });

    await user.click(screen.getByRole("button", { name: "前の月" }));

    expect(await screen.findByRole("heading", { name: "あなたの 2026 年 1 月の履歴" })).toBeInTheDocument();
    expect(screen.getByText("2026-1 の公演")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "前の月" })).toBeEnabled();
  });
});

describe("公演名のコピー", () => {
  const listMonthlyTickets = () => ({
    year: 2026,
    month: 1,
    monthly: [
      { ticketId: "1", eventTitle: "古城からの脱出", startAt: "2026-01-05T13:00:00+09:00" },
      { ticketId: "2", eventTitle: "深海からの脱出", startAt: "2026-01-12T13:00:00+09:00" },
    ],
  });

  it("表示中の月の公演名を 1 行ずつコピーする", async () => {
    const user = await renderHome({ listMonthlyTickets });

    await user.click(screen.getByRole("button", { name: "公演名をコピー" }));

    expect(await screen.findByRole("button", { name: "コピーしました" })).toBeInTheDocument();
    expect(await navigator.clipboard.readText()).toBe("古城からの脱出\n深海からの脱出");
  });

  it("コピーできなければ失敗を示す", async () => {
    const user = await renderHome({ listMonthlyTickets });
    vi.spyOn(navigator.clipboard, "writeText").mockRejectedValue(new Error("denied"));

    await user.click(screen.getByRole("button", { name: "公演名をコピー" }));

    expect(await screen.findByRole("button", { name: "コピーに失敗しました" })).toBeInTheDocument();
  });
});
