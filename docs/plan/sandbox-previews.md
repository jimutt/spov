# Plan: previewing a web server running in a session's sandbox

Status: proposed. The decisions are DL-273 to DL-276.

## Goal

From the web app, on a desktop or a phone, open a prototype or a temporary copy of the real app that the agent is running in its sandbox. A server administrator can turn this off.

Out of scope: anything that outlives the sandbox, custom domains, revocable or login-protected links, finding listening ports, and keeping a sandbox alive while someone browses. If lasting deployments are wanted later, Cloudflare Workers was the most promising provider found.

## Order

1. **Spike (S-PV1)**, on real Modal with a real browser. It gates everything else.
2. **Server** (DL-273, DL-274): the setting, the route, the OpenAPI document and client, the tenant-isolation sweep (`byRef`).
3. **Clients** (DL-275): the sidebar row and `spov preview`.
4. **Guide** (DL-276), and the docs: `docs/sandbox.md`, `docs/configuration.md`, `docs/security.md`.

## S-PV1: what to measure

Extend the DL-030 spike (`TestIntegrationConnectToken`) and try by hand in a desktop and a mobile browser, with a Vite dev server and a small app with a backend.

| Question | If the answer is no |
|---|---|
| Is a token for one port refused on every other port, OpenCode's above all? | Stop: the design does not hold |
| Does opening the URL with `?_modal_connect_token=` set a cookie that carries later requests: subresources, links, form posts, `fetch`? | A different way of delivering the token is needed |
| Do live reload (WebSocket) and server-sent events work? | Document the limit |
| Is the host name distinct per sandbox and port, or do two previews overwrite each other's cookie? | Say one preview at a time, or find another delivery |
| Which `Host` does the server see, and what must Vite and similar allow? | Feeds DL-276 |
| Must the server listen on `0.0.0.0`? | Feeds DL-276 |
| Does a detached server survive the end of a turn, in a session and in a job? | Find another way to start it |
| Does `sandbox.inbound_cidrs` apply to these links (a known gap in DL-030)? | Document it |

## Open for review

- Previews are **on by default** (DL-274).
- A job's session can be previewed while the job runs (DL-273).
- Browsing does not keep a session alive, so a long look can end at the idle timeout (30 minutes by default, DL-214).
