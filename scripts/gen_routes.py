#!/usr/bin/env python3
"""Render api/openapi.json as a grouped endpoint checklist.

Usage:
    python3 scripts/gen_routes.py > ROUTES.md
"""

import json
from collections import defaultdict
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
SPEC = ROOT / "api" / "openapi.json"

METHOD_ORDER = {"get": 0, "post": 1, "put": 2, "patch": 3, "delete": 4}

PROBES_AND_INFO = [
    ("GET", "/health", "liveness probe", True),
    ("GET", "/livez", "liveness probe", True),
    ("GET", "/readyz", "readiness probe", True),
    ("GET", "/metrics", "Prometheus exposition", True),
    ("GET", "/api/v1/info", "`get_info`", True),
]

COMPLETED_ROUTES = {
    # Phase 3: chats (11), chatstate (2)
    ("GET", "/api/v1/sessions/{session_id}/chats"),
    ("DELETE", "/api/v1/sessions/{session_id}/chats/{jid}"),
    ("POST", "/api/v1/sessions/{session_id}/chats/{jid}/archive"),
    ("POST", "/api/v1/sessions/{session_id}/chats/{jid}/clear"),
    ("PUT", "/api/v1/sessions/{session_id}/chats/{jid}/disappearing"),
    ("POST", "/api/v1/sessions/{session_id}/chats/{jid}/mute"),
    ("POST", "/api/v1/sessions/{session_id}/chats/{jid}/pin"),
    ("POST", "/api/v1/sessions/{session_id}/chats/{jid}/read"),
    ("POST", "/api/v1/sessions/{session_id}/chatstate/send"),
    ("POST", "/api/v1/sessions/{session_id}/chatstate/typing"),
    ("POST", "/api/v1/sessions/{session_id}/messages/delete-for-me"),
    ("POST", "/api/v1/sessions/{session_id}/messages/star"),
    ("GET", "/api/v1/sessions/{session_id}/messages/starred"),
    # Phase 3: blocking (4), reject_call; deferred 501: bots, capping, business, other calls
    ("POST", "/api/v1/sessions/{session_id}/blocking/block"),
    ("GET", "/api/v1/sessions/{session_id}/blocking/check/{jid}"),
    ("GET", "/api/v1/sessions/{session_id}/blocking/list"),
    ("POST", "/api/v1/sessions/{session_id}/blocking/unblock"),
    ("GET", "/api/v1/sessions/{session_id}/bots"),
    ("GET", "/api/v1/sessions/{session_id}/business/catalog"),
    ("GET", "/api/v1/sessions/{session_id}/business/collections"),
    ("DELETE", "/api/v1/sessions/{session_id}/business/cover-photo/{photo_id}"),
    ("GET", "/api/v1/sessions/{session_id}/business/order"),
    ("PATCH", "/api/v1/sessions/{session_id}/business/profile"),
    ("POST", "/api/v1/sessions/{session_id}/calls/accept"),
    ("POST", "/api/v1/sessions/{session_id}/calls/play"),
    ("POST", "/api/v1/sessions/{session_id}/calls/reject"),
    ("POST", "/api/v1/sessions/{session_id}/calls/ring"),
    ("POST", "/api/v1/sessions/{session_id}/calls/terminate"),
    ("POST", "/api/v1/sessions/{session_id}/calls/tts"),
    ("POST", "/api/v1/sessions/{session_id}/calls/video-orientation"),
    ("POST", "/api/v1/sessions/{session_id}/calls/{call_id}/transcript"),
    ("GET", "/api/v1/sessions/{session_id}/capping"),
    # Phase 1: sessions (21)
    ("GET", "/api/v1/sessions"),
    ("POST", "/api/v1/sessions"),
    ("GET", "/api/v1/sessions/{session_id}"),
    ("DELETE", "/api/v1/sessions/{session_id}"),
    ("GET", "/api/v1/sessions/{session_id}/chats/{jid}/exists"),
    ("POST", "/api/v1/sessions/{session_id}/connect"),
    ("GET", "/api/v1/sessions/{session_id}/connect/wait"),
    ("GET", "/api/v1/sessions/{session_id}/device"),
    ("POST", "/api/v1/sessions/{session_id}/disconnect"),
    ("POST", "/api/v1/sessions/{session_id}/export"),
    ("POST", "/api/v1/sessions/{session_id}/import"),
    ("POST", "/api/v1/sessions/{session_id}/logout"),
    ("POST", "/api/v1/sessions/{session_id}/pair"),
    ("GET", "/api/v1/sessions/{session_id}/passkey"),
    ("POST", "/api/v1/sessions/{session_id}/passkey"),
    ("POST", "/api/v1/sessions/{session_id}/passkey/confirm"),
    ("GET", "/api/v1/sessions/{session_id}/qr"),
    ("GET", "/api/v1/sessions/{session_id}/settings/new-chat-limit"),
    ("PUT", "/api/v1/sessions/{session_id}/settings/new-chat-limit"),
    ("DELETE", "/api/v1/sessions/{session_id}/settings/new-chat-limit"),
    ("GET", "/api/v1/sessions/{session_id}/status"),
    # Phase 1: tokens (3)
    ("GET", "/api/v1/tokens"),
    ("POST", "/api/v1/tokens"),
    ("POST", "/api/v1/tokens/{id}/revoke"),
    # Phase 2: webhooks (6)
    ("GET", "/api/v1/sessions/{session_id}/webhooks"),
    ("POST", "/api/v1/sessions/{session_id}/webhooks"),
    ("DELETE", "/api/v1/sessions/{session_id}/webhooks/{webhook_id}"),
    ("POST", "/api/v1/sessions/{session_id}/webhooks/{webhook_id}/enable"),
    ("GET", "/api/v1/sessions/{session_id}/webhooks/dlq"),
    ("POST", "/api/v1/sessions/{session_id}/webhooks/dlq/{entry_id}/replay"),
    # Phase 2: core messages (10)
    ("POST", "/api/v1/sessions/{session_id}/messages/text"),
    ("POST", "/api/v1/sessions/{session_id}/messages/location"),
    ("POST", "/api/v1/sessions/{session_id}/messages/contact"),
    ("POST", "/api/v1/sessions/{session_id}/messages/poll"),
    ("POST", "/api/v1/sessions/{session_id}/messages/edit"),
    ("POST", "/api/v1/sessions/{session_id}/messages/revoke"),
    ("POST", "/api/v1/sessions/{session_id}/messages/react"),
    ("POST", "/api/v1/sessions/{session_id}/messages/read"),
    ("POST", "/api/v1/sessions/{session_id}/messages/pin"),
    ("POST", "/api/v1/sessions/{session_id}/messages/forward"),
    # Phase 3: media & media messages (7)
    ("POST", "/api/v1/sessions/{session_id}/media/upload"),
    ("POST", "/api/v1/sessions/{session_id}/media/download"),
    ("POST", "/api/v1/sessions/{session_id}/messages/image"),
    ("POST", "/api/v1/sessions/{session_id}/messages/video"),
    ("POST", "/api/v1/sessions/{session_id}/messages/audio"),
    ("POST", "/api/v1/sessions/{session_id}/messages/document"),
    ("POST", "/api/v1/sessions/{session_id}/messages/sticker"),
    # Phase 3/4: interactive, payment, scheduled-call & search/list messages (25)
    ("POST", "/api/v1/sessions/{session_id}/messages/buttons"),
    ("POST", "/api/v1/sessions/{session_id}/messages/buttons-response"),
    ("POST", "/api/v1/sessions/{session_id}/messages/list"),
    ("POST", "/api/v1/sessions/{session_id}/messages/list-response"),
    ("POST", "/api/v1/sessions/{session_id}/messages/interactive"),
    ("POST", "/api/v1/sessions/{session_id}/messages/interactive-response"),
    ("POST", "/api/v1/sessions/{session_id}/messages/cta-url"),
    ("POST", "/api/v1/sessions/{session_id}/messages/quick-reply"),
    ("POST", "/api/v1/sessions/{session_id}/messages/template-button-reply"),
    ("POST", "/api/v1/sessions/{session_id}/messages/comment"),
    ("POST", "/api/v1/sessions/{session_id}/messages/poll-update"),
    ("POST", "/api/v1/sessions/{session_id}/messages/highly-structured"),
    ("POST", "/api/v1/sessions/{session_id}/messages/order"),
    ("POST", "/api/v1/sessions/{session_id}/messages/invoice"),
    ("POST", "/api/v1/sessions/{session_id}/messages/payment-invite"),
    ("POST", "/api/v1/sessions/{session_id}/messages/request-payment"),
    ("POST", "/api/v1/sessions/{session_id}/messages/send-payment"),
    ("POST", "/api/v1/sessions/{session_id}/messages/cancel-payment"),
    ("POST", "/api/v1/sessions/{session_id}/messages/decline-payment"),
    ("POST", "/api/v1/sessions/{session_id}/messages/scheduled-call"),
    ("POST", "/api/v1/sessions/{session_id}/messages/scheduled-call-edit"),
    ("GET", "/api/v1/messages/search"),
    ("GET", "/api/v1/sessions/{session_id}/messages/search"),
    ("GET", "/api/v1/sessions/{session_id}/messages"),
    ("GET", "/api/v1/sessions/{session_id}/messages/chat/{chat_jid}"),
    # Phase 4: blast (5)
    ("POST", "/api/v1/sessions/{session_id}/blast"),
    ("GET", "/api/v1/sessions/{session_id}/blasts"),
    ("GET", "/api/v1/sessions/{session_id}/blasts/{id}"),
    ("POST", "/api/v1/sessions/{session_id}/blasts/{id}/cancel"),
    ("GET", "/api/v1/sessions/{session_id}/blasts/{id}/recipients"),
    # Cloud API: 63 cloud-tagged operations + 6 cloud message sends (69)
    ("GET", "/api/v1/sessions/{session_id}/cloud/analytics"),
    ("GET", "/api/v1/sessions/{session_id}/cloud/assigned-users"),
    ("POST", "/api/v1/sessions/{session_id}/cloud/assigned-users"),
    ("GET", "/api/v1/sessions/{session_id}/cloud/blocked-users"),
    ("POST", "/api/v1/sessions/{session_id}/cloud/blocked-users"),
    ("DELETE", "/api/v1/sessions/{session_id}/cloud/blocked-users"),
    ("GET", "/api/v1/sessions/{session_id}/cloud/business-compliance"),
    ("POST", "/api/v1/sessions/{session_id}/cloud/business-compliance"),
    ("GET", "/api/v1/sessions/{session_id}/cloud/business-portfolio"),
    ("GET", "/api/v1/sessions/{session_id}/cloud/business-profile"),
    ("POST", "/api/v1/sessions/{session_id}/cloud/business-profile"),
    ("POST", "/api/v1/sessions/{session_id}/cloud/business-profile/photo"),
    ("GET", "/api/v1/sessions/{session_id}/cloud/client-wabas"),
    ("GET", "/api/v1/sessions/{session_id}/cloud/commerce-settings"),
    ("POST", "/api/v1/sessions/{session_id}/cloud/commerce-settings"),
    ("POST", "/api/v1/sessions/{session_id}/cloud/connect"),
    ("GET", "/api/v1/sessions/{session_id}/cloud/conversation-analytics"),
    ("GET", "/api/v1/sessions/{session_id}/cloud/credit-lines"),
    ("GET", "/api/v1/sessions/{session_id}/cloud/credit-lines/{credit_line_id}/allocations"),
    ("POST", "/api/v1/sessions/{session_id}/cloud/credit-sharing"),
    ("GET", "/api/v1/sessions/{session_id}/cloud/credit-sharing/{allocation_config_id}"),
    ("DELETE", "/api/v1/sessions/{session_id}/cloud/credit-sharing/{allocation_config_id}"),
    ("GET", "/api/v1/sessions/{session_id}/cloud/debug-token"),
    ("POST", "/api/v1/sessions/{session_id}/cloud/deregister"),
    ("POST", "/api/v1/sessions/{session_id}/cloud/embedded-signup/exchange"),
    ("POST", "/api/v1/sessions/{session_id}/cloud/flow-endpoint"),
    ("GET", "/api/v1/sessions/{session_id}/cloud/flow-endpoint/public-key"),
    ("GET", "/api/v1/sessions/{session_id}/cloud/flows"),
    ("POST", "/api/v1/sessions/{session_id}/cloud/flows"),
    ("POST", "/api/v1/sessions/{session_id}/cloud/flows-migrate"),
    ("GET", "/api/v1/sessions/{session_id}/cloud/flows/{flow_id}"),
    ("POST", "/api/v1/sessions/{session_id}/cloud/flows/{flow_id}"),
    ("DELETE", "/api/v1/sessions/{session_id}/cloud/flows/{flow_id}"),
    ("GET", "/api/v1/sessions/{session_id}/cloud/flows/{flow_id}/assets"),
    ("POST", "/api/v1/sessions/{session_id}/cloud/flows/{flow_id}/deprecate"),
    ("PUT", "/api/v1/sessions/{session_id}/cloud/flows/{flow_id}/json"),
    ("GET", "/api/v1/sessions/{session_id}/cloud/flows/{flow_id}/metrics"),
    ("POST", "/api/v1/sessions/{session_id}/cloud/flows/{flow_id}/publish"),
    ("POST", "/api/v1/sessions/{session_id}/cloud/flows/{flow_id}/send"),
    ("GET", "/api/v1/sessions/{session_id}/cloud/owned-wabas"),
    ("GET", "/api/v1/sessions/{session_id}/cloud/phone-number"),
    ("GET", "/api/v1/sessions/{session_id}/cloud/phone-numbers"),
    ("GET", "/api/v1/sessions/{session_id}/cloud/qr-codes"),
    ("POST", "/api/v1/sessions/{session_id}/cloud/qr-codes"),
    ("GET", "/api/v1/sessions/{session_id}/cloud/qr-codes/{code}"),
    ("POST", "/api/v1/sessions/{session_id}/cloud/qr-codes/{code}"),
    ("DELETE", "/api/v1/sessions/{session_id}/cloud/qr-codes/{code}"),
    ("POST", "/api/v1/sessions/{session_id}/cloud/register"),
    ("POST", "/api/v1/sessions/{session_id}/cloud/request-code"),
    ("GET", "/api/v1/sessions/{session_id}/cloud/subscribed-apps"),
    ("POST", "/api/v1/sessions/{session_id}/cloud/subscribed-apps"),
    ("DELETE", "/api/v1/sessions/{session_id}/cloud/subscribed-apps"),
    ("GET", "/api/v1/sessions/{session_id}/cloud/system-users"),
    ("GET", "/api/v1/sessions/{session_id}/cloud/templates"),
    ("POST", "/api/v1/sessions/{session_id}/cloud/templates"),
    ("DELETE", "/api/v1/sessions/{session_id}/cloud/templates"),
    ("GET", "/api/v1/sessions/{session_id}/cloud/templates/namespace"),
    ("GET", "/api/v1/sessions/{session_id}/cloud/templates/{template_id}"),
    ("POST", "/api/v1/sessions/{session_id}/cloud/templates/{template_id}"),
    ("POST", "/api/v1/sessions/{session_id}/cloud/two-step-pin"),
    ("POST", "/api/v1/sessions/{session_id}/cloud/typing"),
    ("POST", "/api/v1/sessions/{session_id}/cloud/verify-code"),
    ("GET", "/api/v1/sessions/{session_id}/cloud/waba"),
    ("POST", "/api/v1/sessions/{session_id}/messages/catalog"),
    ("POST", "/api/v1/sessions/{session_id}/messages/order-details"),
    ("POST", "/api/v1/sessions/{session_id}/messages/order-status"),
    ("POST", "/api/v1/sessions/{session_id}/messages/product"),
    ("POST", "/api/v1/sessions/{session_id}/messages/product-list"),
    ("POST", "/api/v1/sessions/{session_id}/messages/template"),
}


def main() -> None:
    doc = json.loads(SPEC.read_text())
    groups = defaultdict(list)

    done_openapi = 0
    for path, item in doc["paths"].items():
        for method, op in item.items():
            raw_tags = op.get("tags") or ["untagged"]
            tag = raw_tags[0]
            if tag.startswith("crate::"):
                tag = "labels"
            op_id = op.get("operationId", "")
            done = (method.upper(), path) in COMPLETED_ROUTES
            if done:
                done_openapi += 1
            groups[tag].append(
                (
                    method.upper(),
                    path,
                    op_id,
                    (op.get("summary") or "").split("\n")[0].strip(),
                    done,
                )
            )

    total_openapi = sum(len(v) for v in groups.values())
    done_probes = sum(1 for _, _, _, d in PROBES_AND_INFO if d)
    total_probes = len(PROBES_AND_INFO)
    total_all = total_openapi + total_probes
    done_all = done_openapi + done_probes

    print("# Route inventory")
    print()
    print("Generated from [`api/openapi.json`](api/openapi.json). Do not edit")
    print("by hand; run `python3 scripts/gen_routes.py > ROUTES.md` after the")
    print("contract changes.")
    print()
    print(f"{total_openapi} operations across {len(doc['paths'])} paths and "
          f"{len(groups)} tags (the two Rust tag-bug handlers are mapped "
          f"to `labels`), plus {total_probes} non-OpenAPI probes/metadata routes.")
    print()
    print(f"Progress: **{done_all} / {total_all}** total routes "
          f"(**{done_openapi} / {total_openapi}** OpenAPI operations, "
          f"**{done_probes} / {total_probes}** probes & info).")
    print()
    print(f"## probes & info ({total_probes})")
    print()
    for method, path, desc, done in PROBES_AND_INFO:
        mark = "x" if done else " "
        print(f"- [{mark}] `{method}` `{path}` — {desc}")
    print()

    for tag in sorted(groups, key=str.lower):
        rows = sorted(groups[tag], key=lambda r: (r[1], METHOD_ORDER.get(r[0].lower(), 9)))
        print(f"## {tag} ({len(rows)})")
        print()
        for method, path, op_id, summary, done in rows:
            mark = "x" if done else " "
            suffix = f" — {summary}" if summary else ""
            print(f"- [{mark}] `{method}` `{path}` — `{op_id}`{suffix}")
        print()


if __name__ == "__main__":
    main()
