"use client";

import { Code, ConnectError } from "@connectrpc/connect";
import { useRouter } from "next/navigation";
import { useEffect, useState } from "react";

import { type GetMeResponse, Role } from "@/app/gen/nazobu/v1/user_pb";
import { userClient } from "@/app/lib/rpc";

import {
  AppHeader,
  PageShell,
  Section,
  SectionTitle,
} from "@/app/_components";
import { redirectToLogin } from "@/app/lib/auth";

type LoadState =
  | { kind: "loading" }
  | { kind: "error"; message: string }
  | { kind: "ready"; me: GetMeResponse; mcpUrl: string };

export function ConnectView() {
  const router = useRouter();
  const [state, setState] = useState<LoadState>({ kind: "loading" });

  useEffect(() => {
    let cancelled = false;
    userClient
      .getMe({})
      .then((me) => {
        if (!cancelled)
          setState({
            kind: "ready",
            me,
            mcpUrl: `${window.location.origin}/mcp`,
          });
      })
      .catch((err: unknown) => {
        if (cancelled) return;
        if (err instanceof ConnectError && err.code === Code.Unauthenticated) {
          redirectToLogin(router, "/connect");
          return;
        }
        const message =
          err instanceof Error ? err.message : "データの取得に失敗しました";
        setState({ kind: "error", message });
      });
    return () => {
      cancelled = true;
    };
  }, [router]);

  if (state.kind === "loading") {
    return (
      <>
        <AppHeader brand="謎部" user="" />
        <PageShell>
          <p className="pt-8 text-sm text-zinc-500">読み込み中…</p>
        </PageShell>
      </>
    );
  }

  if (state.kind === "error") {
    return (
      <>
        <AppHeader brand="謎部" user="" />
        <PageShell>
          <p className="pt-8 text-sm text-amber-800">
            読み込みに失敗しました: {state.message}
          </p>
        </PageShell>
      </>
    );
  }

  const { me, mcpUrl } = state;

  return (
    <>
      <AppHeader
        brand="謎部"
        user={me.displayName}
        isAdmin={me.role === Role.ADMIN}
      />
      <PageShell>
        <h1 className="pt-6 text-xl font-semibold tracking-tight">AI と連携</h1>
        <p className="mt-3 text-base text-zinc-700">
          普段使っている AI から、謎部の予定の確認やチケットの登録・編集・削除ができます。
        </p>

        <Section>
          <SectionTitle><span className="normal-case">Claude / ChatGPT</span></SectionTitle>
          <p className="mt-3 text-base text-zinc-700">
            カスタムコネクタの追加画面で、次の URL を指定してください。
          </p>
          <CopyField label="接続 URL" value={mcpUrl} />
        </Section>

        <Section>
          <SectionTitle><span className="normal-case">Muse</span></SectionTitle>
          <p className="mt-3 text-base text-zinc-700">
            次のプロンプトをチャットで送ってください。
          </p>
          <CopyField
            label="プロンプト"
            value={`${mcpUrl} に MCP で接続して。`}
          />
          <p className="mt-6 text-base text-zinc-700">
            クライアント ID の入力欄が出たら、次の値を入力してください。
          </p>
          <CopyField label="client_id" value="muse" />
        </Section>
      </PageShell>
    </>
  );
}

type CopyState = "idle" | "copied" | "failed";

const COPY_LABELS: Record<CopyState, string> = {
  idle: "コピー",
  copied: "コピーしました",
  failed: "コピーできませんでした",
};

function CopyField({ label, value }: { label: string; value: string }) {
  const [copyState, setCopyState] = useState<CopyState>("idle");

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(value);
      setCopyState("copied");
    } catch {
      setCopyState("failed");
    }
    window.setTimeout(() => setCopyState("idle"), 2000);
  };

  return (
    <div className="mt-3 rounded-xl border border-zinc-200 bg-white p-4">
      <p className="text-xs text-zinc-500">{label}</p>
      <p className="mt-1 text-base wrap-anywhere">{value}</p>
      <button
        type="button"
        onClick={copy}
        aria-label={copyState === "idle" ? `${label}をコピー` : undefined}
        className="mt-3 inline-flex h-11 w-full items-center justify-center rounded-lg border border-zinc-300 bg-white px-4 text-sm font-semibold text-zinc-700 transition-colors hover:bg-zinc-100 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-700"
      >
        <span aria-live="polite">{COPY_LABELS[copyState]}</span>
      </button>
    </div>
  );
}
