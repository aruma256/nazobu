import "@testing-library/jest-dom/vitest";

import { cleanup } from "@testing-library/react";
import { afterEach, vi } from "vitest";

vi.mock("next/navigation", () => import("./navigation"));
vi.mock("@/app/lib/rpc", () => import("./backend"));

afterEach(() => {
  cleanup();
  vi.useRealTimers();
});
