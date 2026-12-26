import { defineConfig } from "vitest/config";

export default defineConfig({
  resolve: { tsconfigPaths: true },
  test: {
    environment: "jsdom",
    setupFiles: ["./test/setup.ts"],
    // 日時の表示が実行環境のタイムゾーンに依存していないことを確かめるため、あえて JST 以外にする
    env: { TZ: "America/New_York" },
    mockReset: true,
    unstubGlobals: true,
  },
});
