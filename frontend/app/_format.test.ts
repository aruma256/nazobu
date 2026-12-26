import { describe, expect, it } from "vitest";

import {
  formatDateJa,
  formatMonoDate,
  formatTimeHM,
  formatYen,
  joinJSTDateTime,
  jstCompactDateTime,
  jstCurrentYearMonth,
  toDateInputValue,
} from "./_format";

describe("UTC ではまだ前日・前年の時刻を JST で扱う", () => {
  const newYearInJST = new Date("2025-12-31T15:05:00Z");

  it.each([
    ["formatDateJa", formatDateJa, "1/1 (木)"],
    ["formatMonoDate", formatMonoDate, "01/01"],
    ["formatTimeHM", formatTimeHM, "00:05"],
    ["toDateInputValue", toDateInputValue, "2026-01-01"],
  ])("%s", (_name, format, expected) => {
    expect(format(newYearInJST)).toBe(expected);
  });

  it("jstCurrentYearMonth", () => {
    expect(jstCurrentYearMonth(newYearInJST)).toEqual({ year: 2026, month: 1 });
  });

  it("jstCompactDateTime", () => {
    expect(jstCompactDateTime(newYearInJST.getTime())).toBe("20260101T000500");
  });
});

it("formatYen は 3 桁ごとに区切る", () => {
  expect(formatYen(1234567)).toBe("¥1,234,567");
});

describe("joinJSTDateTime", () => {
  it("日付と時刻を JST オフセット付きの RFC3339 にする", () => {
    expect(joinJSTDateTime("2026-10-10", "13:30")).toBe("2026-10-10T13:30:00+09:00");
  });

  it.each([
    ["日付", "", "13:30"],
    ["時刻", "2026-10-10", ""],
  ])("%sが未入力なら null", (_name, date, time) => {
    expect(joinJSTDateTime(date, time)).toBeNull();
  });
});
