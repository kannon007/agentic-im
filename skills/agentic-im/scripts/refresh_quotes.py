#!/usr/bin/env python3
"""Zero-token real-time quote refresher for AgenticIM stock-picks Room App.

Reads OPENIM_SERVER_URL, OPENIM_BOT_ID, OPENIM_BOT_KEY from environment,
fetches active '交易中' entities from stock-picks, batch-queries public
Tencent quotes (qt.gtimg.cn), and silently upserts changed gains with
expected_version CAS and empty micro_capsule_text (zero chat spam, zero LLM tokens).
"""

import argparse
from datetime import date, datetime, timedelta, timezone
import json
import os
import re
import sys
import urllib.error
import urllib.parse
import urllib.request

CST = timezone(timedelta(hours=8))


def api_req(base_url: str, token: str, method: str, path: str, body=None):
    data = json.dumps(body).encode("utf-8") if body is not None else None
    headers = {
        "Authorization": f"Bearer {token}",
        "Content-Type": "application/json",
    }
    req = urllib.request.Request(base_url.rstrip("/") + path, data=data, headers=headers, method=method)
    with urllib.request.urlopen(req, timeout=15) as resp:
        raw = resp.read().decode("utf-8").strip()
        return json.loads(raw) if raw else {}


def infer_entity_cst_date(entity: dict) -> date | None:
    eid = str(entity.get("entity_id") or "").strip()
    m = re.search(r"-(\d{4})(\d{2})(\d{2})(?:[^0-9]|$)", eid)
    if m:
        try:
            return date(int(m.group(1)), int(m.group(2)), int(m.group(3)))
        except ValueError:
            pass
    updated_ms = entity.get("updated_at_ms")
    if isinstance(updated_ms, (int, float)) and updated_ms > 0:
        try:
            return datetime.fromtimestamp(updated_ms / 1000.0, tz=CST).date()
        except (OverflowError, OSError, ValueError):
            pass
    return None


def infer_qt_symbol(entity: dict) -> str:
    eid = str(entity.get("entity_id") or "").lower()
    m = re.search(r"(sh\d{6}|sz\d{6}|bj\d{6}|hk\d{5}|us[a-z]{1,6})", eid)
    if m:
        sym = m.group(1)
        return ("us" + sym[2:].upper()) if sym.startswith("us") else sym

    title = str((entity.get("fields") or {}).get("title") or "")
    # 6-digit A-share code
    m6 = re.search(r"\b(\d{6})\b", title)
    if m6:
        code = m6.group(1)
        if code.startswith(("6", "9")):
            return f"sh{code}"
        if code.startswith(("4", "8")):
            return f"bj{code}"
        return f"sz{code}"
    # 5-digit HK code
    m5 = re.search(r"\b(\d{5})\b", title)
    if m5:
        return f"hk{m5.group(1)}"
    # US ticker in parens like (NVDA)
    mus = re.search(r"\(([A-Za-z]{1,6})\)", title)
    if mus:
        return f"us{mus.group(1).upper()}"
    return ""


def fetch_qt_quotes(symbols: list[str]) -> dict[str, dict]:
    if not symbols:
        return {}
    url = "https://qt.gtimg.cn/q=" + ",".join(symbols)
    req = urllib.request.Request(url, headers={"User-Agent": "AgenticIM-QuoteRefresher/1.0"})
    with urllib.request.urlopen(req, timeout=10) as resp:
        raw = resp.read().decode("gbk", errors="replace")

    out = {}
    for line in raw.splitlines():
        line = line.strip()
        if not line.startswith("v_") or '="' not in line:
            continue
        key, rest = line.split('="', 1)
        sym = key[2:]
        payload = rest.rstrip('";')
        parts = payload.split("~")
        if len(parts) < 33:
            continue
        try:
            price = float(parts[3])
            pct = float(parts[32])
        except ValueError:
            continue
        if price <= 0:
            continue
        out[sym] = {
            "name": parts[1],
            "code": parts[2],
            "price": price,
            "change_pct": pct,
        }
    return out


def parse_float(val) -> float | None:
    if val is None:
        return None
    s = re.sub(r"[^0-9.\-+]", "", str(val))
    try:
        v = float(s)
        return v if v > 0 else None
    except ValueError:
        return None


def parse_price_from_note(note) -> float | None:
    if not note:
        return None
    m = re.search(r"\d+(?:\.\d+)?", str(note).replace(",", ""))
    if not m:
        return None
    try:
        v = float(m.group(0))
        return v if v > 0 else None
    except ValueError:
        return None


def fmt_pct(v: float) -> str:
    sign = "+" if v > 0 else ""
    return f"{sign}{v:.2f}%"


def format_pickers_summary(pickers: list | None) -> str:
    if not isinstance(pickers, list):
        return ""
    names = []
    for item in pickers:
        if isinstance(item, dict):
            name = str(item.get("name") or "").strip()
            if name:
                names.append(name)
    if not names:
        return ""
    if len(names) <= 2:
        return "、".join(names)
    return f"{names[0]}、{names[1]} +{len(names) - 2}"


def refresh_pickers(fields: dict, ent: dict, cur_price: float, top_pick_price: float, top_since_str: str) -> tuple[list | None, bool]:
    raw_pickers = fields.get("pickers")
    if isinstance(raw_pickers, list) and len(raw_pickers) > 0:
        updated_pickers = []
        pickers_changed = False
        for item in raw_pickers:
            if not isinstance(item, dict):
                updated_pickers.append(item)
                continue
            entry = dict(item)
            entry_price = parse_float(entry.get("pick_price"))
            if entry_price is None:
                entry_price = parse_price_from_note(entry.get("note"))
            if entry_price is None:
                entry_price = cur_price
            entry_since = ((cur_price - entry_price) / entry_price) * 100.0 if entry_price > 0 else 0.0
            new_metric = fmt_pct(entry_since)
            if str(entry.get("metric") or "") != new_metric:
                entry["metric"] = new_metric
                pickers_changed = True
            if parse_float(entry.get("pick_price")) is None:
                entry["pick_price"] = f"{entry_price:.2f}"
            updated_pickers.append(entry)
        return updated_pickers, pickers_changed

    # Backward compatibility: auto-populate pickers from legacy picker + pick_price
    legacy_picker = str(fields.get("picker") or "").strip()
    if legacy_picker:
        return [
            {
                "name": legacy_picker,
                "metric": top_since_str,
                "note": f"提及价 {top_pick_price:.2f}",
                "pick_price": f"{top_pick_price:.2f}",
                "source_seq": ent.get("source_seq", 0),
            }
        ], True

    return None, False


def main():
    parser = argparse.ArgumentParser(description="Zero-token quote refresher for stock-picks")
    parser.add_argument("--server", default=os.getenv("OPENIM_SERVER_URL", "http://127.0.0.1:8090"))
    parser.add_argument("--workspace", default=os.getenv("OPENIM_WORKSPACE_ID", "ws_default"))
    parser.add_argument("--room-id", default=os.getenv("OPENIM_ROOM_ID", "demo_stock"))
    parser.add_argument("--app-id", default="stock-picks")
    parser.add_argument("--settle", action="store_true", help="Transition active entries to 红榜/绿榜 at close")
    parser.add_argument("--prune-before-today", action="store_true", help="Delete stock-picks entities from previous CST days")
    args = parser.parse_args()

    bot_key = os.getenv("OPENIM_BOT_KEY", "").strip()
    if not bot_key:
        print("OPENIM_BOT_KEY is required", file=sys.stderr)
        sys.exit(1)

    res = api_req(args.server, bot_key, "GET", f"/v1/rooms/{args.room_id}/apps/{args.app_id}/entities?workspace_id={args.workspace}")
    entities = res.get("entities") or []

    pruned = 0
    if args.prune_before_today:
        today_cst = datetime.now(CST).date()
        remaining = []
        for ent in entities:
            eid = str(ent.get("entity_id") or "").strip()
            if not eid:
                remaining.append(ent)
                continue
            ent_date = infer_entity_cst_date(ent)
            if ent_date is not None and ent_date < today_cst:
                del_path = (
                    f"/v1/rooms/{urllib.parse.quote(args.room_id, safe='')}"
                    f"/apps/{urllib.parse.quote(args.app_id, safe='')}"
                    f"/entities/{urllib.parse.quote(eid, safe='')}"
                    f"?workspace_id={urllib.parse.quote(args.workspace, safe='')}"
                )
                try:
                    api_req(args.server, bot_key, "DELETE", del_path)
                    pruned += 1
                except urllib.error.HTTPError as e:
                    print(f"warn: delete {eid} failed ({e.code}): {e.read().decode('utf-8', errors='replace')}", file=sys.stderr)
                    remaining.append(ent)
            else:
                remaining.append(ent)
        entities = remaining

    active = []
    sym_map = {}
    for ent in entities:
        if ent.get("status") != "交易中":
            continue
        sym = infer_qt_symbol(ent)
        if not sym:
            continue
        active.append((ent, sym))
        sym_map[sym] = True

    if not active:
        if args.prune_before_today:
            print(f"pruned={pruned} checked=0 updated=0")
        else:
            print("no active stock-picks to refresh")
        return

    quotes = fetch_qt_quotes(list(sym_map.keys()))
    updated = 0
    for ent, sym in active:
        q = quotes.get(sym)
        if not q:
            continue
        fields = dict(ent.get("fields") or {})
        pick_price = parse_float(fields.get("pick_price"))
        cur_price = q["price"]
        if pick_price is None:
            pick_price = cur_price
            fields["pick_price"] = f"{pick_price:.2f}"
        since_val = ((cur_price - pick_price) / pick_price) * 100.0 if pick_price > 0 else 0.0

        new_change = fmt_pct(q["change_pct"])
        new_since = fmt_pct(since_val)
        new_status = ent.get("status") or "交易中"
        if args.settle:
            new_status = "红榜" if q["change_pct"] >= 0 else "绿榜"

        old_change = str(fields.get("change_pct") or "")
        old_since = str(fields.get("since_pick") or "")
        old_pick = str(fields.get("pick_price") or "")
        old_pickers_summary = str(fields.get("pickers_summary") or "")
        new_pickers, pickers_changed = refresh_pickers(fields, ent, cur_price, pick_price, new_since)
        new_pickers_summary = format_pickers_summary(new_pickers)
        changed = (
            new_change != old_change
            or new_since != old_since
            or new_status != ent.get("status")
            or old_pick in ("", "待刷新", "N/A")
            or pickers_changed
            or new_pickers_summary != old_pickers_summary
        )
        if not changed:
            continue

        fields["change_pct"] = new_change
        fields["since_pick"] = new_since
        fields["status"] = new_status
        if new_pickers is not None:
            fields["pickers"] = new_pickers
            fields["pickers_summary"] = new_pickers_summary
        elif old_pickers_summary:
            fields["pickers_summary"] = ""

        entity_payload = {
            "entity_id": ent.get("entity_id", ""),
            "creator_id": ent.get("creator_id", ""),
            "creator_name": ent.get("creator_name", ""),
            "status": new_status,
            "source_seq": ent.get("source_seq", 0),
            "fields": fields,
        }
        raw_expires = ent.get("expires_at_ms")
        if isinstance(raw_expires, (int, float)) and not isinstance(raw_expires, bool) and raw_expires > 0:
            entity_payload["expires_at_ms"] = int(raw_expires)
        payload = {
            "workspace_id": args.workspace,
            "expected_version": ent.get("version", 0),
            "micro_capsule_text": "",
            "entity": entity_payload,
        }
        try:
            api_req(args.server, bot_key, "POST", f"/v1/rooms/{args.room_id}/apps/{args.app_id}/entities", payload)
            updated += 1
        except urllib.error.HTTPError as e:
            print(f"warn: upsert {sym} failed ({e.code}): {e.read().decode('utf-8', errors='replace')}", file=sys.stderr)

    if args.prune_before_today:
        print(f"pruned={pruned} checked={len(active)} updated={updated}")
    else:
        print(f"checked={len(active)} updated={updated}")


if __name__ == "__main__":
    main()
