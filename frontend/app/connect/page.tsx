import type { Metadata } from "next";

import { ConnectView } from "./_view";

export const metadata: Metadata = {
  title: "AI と連携 | 謎部",
};

export default function ConnectPage() {
  return <ConnectView />;
}
