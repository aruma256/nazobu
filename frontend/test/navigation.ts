import { vi } from "vitest";

export const router = { push: vi.fn(), replace: vi.fn() };

export const useRouter = () => router;

export const usePathname = vi.fn(() => "/");
