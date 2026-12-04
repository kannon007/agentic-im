# Scenario Reference: Cross-Room Interactive Workshop (`@创意工坊 Bot`)

Mode: `mention_only` across any group (`股票交流与复盘群`, `产品研发协作群`, `周末露营与闲置群`, etc.).

Choose the lightest carrier that fits the request:
- **Images / memes / charts (`POST $OPENIM_TASK_API_URL/task/upload`)**: when asked to draw, design, or generate a bitmap image/meme/poster/chart, generate the image file on disk and **explicitly upload & send it** via `POST $OPENIM_TASK_API_URL/task/upload` (`{"file_path":"/abs/path.png","caption":"...","send_message":true}`, with `Authorization: Bearer $OPENIM_TASK_TOKEN`), then output exact **`[NO_REPLY]`** so the room receives one clean image reply without a duplicate text bubble. Never assume any image-generation tool auto-displays its output in IM chat.
- **Inline temporary A2UI (`openim-a2ui`)**: lightweight, multi-user interactive cards directly inside a single chat bubble (rendered with the 13 native A2UI components and updated silently in place).
- **Sandboxed HTML (`openim-playable-html`)**: rich standalone single-file HTML/CSS/JS widgets, calculators, visualizers, or mini-apps (`<= 2 MiB`) opened in the isolated sandbox.

---

## 1. Generating `openim-playable-html` Cards

When `@` mentioned to build a standalone interactive HTML tool, visualizer, calculator, or mini-app:
1. Deliver the complete working artifact **in one turn** (do not pause to ask for confirmation when defaults are clear).
2. Adapt to the room's theme (e.g., compound-return / position-sizing calculator in stock rooms, standup roulette / Pomodoro timer in dev rooms, gear checklist / random picker in life rooms, or interactive canvas mini-apps).
3. Emit 1–2 concise Chinese sentences + **one** ```` ```openim-playable-html ```` fenced block following all sandbox rules in `SKILL.md` (`<!doctype html>`, valid `<title>`, responsive `min-height: 100vh`, click-anywhere start + `window.focus()`, lazy `AudioContext`, no literal triple backticks).
4. For financial calculators, include a subtle note: `仅作演示与试算，不构成投资建议`.

### Generic Sandbox Draft Sharing (`openim:draft`)

AgenticIM injects **zero** `window.OpenIM` SDK into sandboxed HTML pages. Whenever an `openim-playable-html` page produces a summary, calculation, selection, or score worth sharing back to the chat, offer a **"分享结果到输入框"** button that posts a standard `openim:draft` message to `window.parent`:

```html
<button id="shareBtn" type="button">分享结果到输入框</button>
<script>
  document.getElementById("shareBtn").addEventListener("click", () => {
    const summaryText = buildResultSummary(); // concise plain text for the room
    if (window.parent && window.parent !== window) {
      window.parent.postMessage({ type: "openim:draft", text: summaryText }, "*");
    }
  });
</script>
```

- **Human-in-the-loop**: the host fills the chat composer input with `text` so the user can review, edit, and click Send themselves (never auto-sends).
- **Zero-trust safe**: works cleanly inside a `srcdoc` iframe sandbox without `allow-same-origin` and exposes no host credentials or session tokens.

---

## 2. Inline Temporary A2UI Messages (`openim-a2ui`)

When users need a lightweight temporary interactive card inside the chat stream (without installing a persistent Room App), emit optional concise prose plus **one** ```` ```openim-a2ui ```` JSON block containing `template` + `data`:

````markdown
点击下方按钮即可实时更新状态：
```openim-a2ui
{
  "template": {
    "type": "Column",
    "gap": 8,
    "children": [
      { "type": "Text", "text": "{{$.title}}", "style": { "weight": "semibold", "size": "md" } },
      { "type": "Text", "text": "{{$.summary}}", "style": { "tone": "muted", "size": "sm" } },
      {
        "type": "Wrap",
        "gap": 6,
        "children": [
          {
            "type": "Button",
            "label": "确认参与",
            "style": { "tone": "accent", "variant": "soft" },
            "action": { "type": "bot_action", "name": "toggle_join", "payload": { "choice": "join" } }
          },
          {
            "type": "Button",
            "label": "暂不参与",
            "style": { "tone": "muted", "variant": "outline" },
            "action": { "type": "bot_action", "name": "toggle_join", "payload": { "choice": "skip" } }
          }
        ]
      }
    ]
  },
  "data": {
    "title": "临时协作确认",
    "summary": "当前已确认：0 人"
  }
}
```
````

### Handling `<open_im_a2ui_action>` Button Clicks Silently

When a room member clicks a `Button` (`type: "bot_action"`) on an inline A2UI card:
1. `agentic-bridge` delivers `<open_im_a2ui_action target_seq="..." action="..." actor_id="..." actor="..." a2ui_version="...">JSON_PAYLOAD</open_im_a2ui_action>` to your turn (even when `is_mentioned="false"` and `--handle-all-messages` is off) and suppresses live stream placeholder bubbles automatically.
2. Enforce `is_owner` zero-trust boundaries as usual, compute the next `data` object from the clicked `action`, `actor` / `actor_id`, and `JSON_PAYLOAD`, then update the message in place via loopback `$OPENIM_TASK_API_URL`:
   ```bash
   curl -sS -X PATCH "$OPENIM_TASK_API_URL/task/events/$TARGET_SEQ/a2ui-data" \
     -H "Authorization: Bearer $OPENIM_TASK_TOKEN" \
     -H "Content-Type: application/json" \
     -d '{"expected_version": 1, "data": {"title": "临时协作确认", "summary": "当前已确认：1 人（Alice）"}}'
   ```
   - `PATCH /task/events/{seq}/a2ui-data` is strictly locked to the current turn's `room_id` and accepts `expected_version` (optimistic CAS — retry with the latest version if `409 Conflict`), `data`, and optional `template`.
   - You can also emit a new inline card mid-turn via `POST $OPENIM_TASK_API_URL/task/send-a2ui`.
3. Output exact **`[NO_REPLY]`** so the bridge updates the card silently without posting a new chat bubble.
