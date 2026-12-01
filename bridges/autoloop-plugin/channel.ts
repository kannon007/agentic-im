// Drop-in zero-dependency plugin for KKKKhazix/agent-autoloop.
// Install into ~/.agent-autoloop/plugins/agentic-im/channel.ts
// Bridges autoloop `ask` / `notice` cards to AgenticIM A2UI surfaces via canonical Bearer BotKey endpoints.

type AutoloopCard = {
  id: number;
  version: number;
  ref: string | null;
  title: string;
  text: string;
  options: string[];
  recommend?: number;
  rule?: string;
  expiresAtMs?: number;
  allowedResponders?: string[];
};

type ChannelContext = {
  hub: {
    nextCard(waitSeconds: number): Promise<{ card: AutoloopCard | null }>;
    delivered(cardId: number, version: number, ref: string | null): Promise<unknown>;
    failed(cardId: number, version: number, error: string): Promise<unknown>;
    answer(cardId: number, payload: { choice?: number; text?: string; by?: string; ref?: string }): Promise<unknown>;
  };
  options: Record<string, unknown>;
  log: (line: string) => void;
  signal: AbortSignal;
};

function readEnv(name: string): string {
  const g = globalThis as { process?: { env?: Record<string, string | undefined> } };
  return g.process?.env?.[name] ?? "";
}

export default async function openImChannel({ hub, options, log, signal }: ChannelContext) {
  const serverUrl = String(options.serverUrl ?? (readEnv("OPENIM_SERVER_URL") || "http://127.0.0.1:8090")).replace(/\/$/, "");
  const workspaceId = String(options.workspaceId ?? (readEnv("OPENIM_WORKSPACE_ID") || "ws_default"));
  const roomId = String(options.roomId ?? "room_my_agents");
  const botId = String(options.botId ?? options.agentId ?? (readEnv("OPENIM_BOT_ID") || "autoloop-local"));
  const botKey = String(options.botKey ?? readEnv("OPENIM_BOT_KEY")).trim();

  if (!botKey) {
    throw new Error("AgenticIM plugin requires options.botKey or OPENIM_BOT_KEY for Bearer authentication");
  }

  const endpoint = `${serverUrl}/v1/bots/${encodeURIComponent(botId)}/cards`;

  while (!signal.aborted) {
    const { card } = await hub.nextCard(45);
    if (!card) continue;
    try {
      const resp = await fetch(endpoint, {
        method: "POST",
        headers: {
          "content-type": "application/json",
          "authorization": `Bearer ${botKey}`,
        },
        body: JSON.stringify({
          workspace_id: workspaceId,
          room_id: roomId,
          external_ref: `autoloop-${card.id}`,
          title: card.title,
          text: card.text,
          options: card.options,
          recommend: card.recommend ?? 0,
          expires_at_ms: card.expiresAtMs ?? 0,
          allowed_responders: card.allowedResponders ?? [],
          cost_summary: card.rule ? `规则: ${card.rule}` : "等待人工拍板 · 零进程消耗",
        }),
        signal,
      });
      if (!resp.ok) {
        throw new Error(`HTTP ${resp.status}`);
      }
      const data = (await resp.json()) as { event?: { seq?: number } };
      await hub.delivered(card.id, card.version, `openim-seq-${data.event?.seq ?? card.id}`);
    } catch (err) {
      log(`AgenticIM card bridge failed for #${card.id}: ${String(err)}`);
      await hub.failed(card.id, card.version, String(err));
    }
  }
}
