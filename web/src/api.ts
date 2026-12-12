// The service's REST API and its event stream. The token is asked once and kept in this browser.

const TOKEN_KEY = "mergefs-token";

export const token = {
  get: () => localStorage.getItem(TOKEN_KEY) ?? "",
  set: (t: string) => localStorage.setItem(TOKEN_KEY, t.trim()),
  clear: () => localStorage.removeItem(TOKEN_KEY),
};

export class Unauthorized extends Error {}

export type Location = "fast" | "slow";
export type State = "new" | "ready" | "changed" | "unverified" | "stored" | "missing";

export interface Drive {
  name: Location;
  path: string;
  total: number;
  used: number;
  free: number;
}

export interface JobBrief {
  id: number;
  kind: "protect" | "verify" | "to_fast" | "to_slow";
  state: "queued" | "running" | "done" | "failed" | "cancelled";
  bytes_done: number;
  bytes_total: number;
}

export interface Job extends JobBrief {
  path: string;
  error?: string;
}

export interface Counts {
  files: number;
  on_fast: number;
  on_slow: number;
  bytes: number;
  fast_bytes: number;
  pinned: number;
}

export interface Entry {
  name: string;
  path: string;
  kind: "file" | "folder" | "symlink" | "other";
  size: number;
  on_fast: boolean;
  on_slow: boolean;
  state?: State;
  pinned?: boolean;
  fast_only?: boolean;
  changed_recently?: boolean;
  counts?: Counts;
  jobs?: number;
  job?: JobBrief;
}

export interface Tree {
  path: string;
  fast_only: boolean;
  entries: Entry[];
}

export interface MoveResult {
  jobs: number[];
  skipped: { path: string; reason: string }[];
}

export interface Health {
  ok: boolean;
  db: boolean;
  media: "mounted" | "not mounted" | "not checked";
  version: string;
}

export class ApiError extends Error {
  constructor(
    message: string,
    readonly status: number,
  ) {
    super(message);
  }
}

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(path, {
    method,
    headers: {
      Authorization: `Bearer ${token.get()}`,
      ...(body ? { "Content-Type": "application/json" } : {}),
    },
    body: body ? JSON.stringify(body) : undefined,
  });
  if (res.status === 401) throw new Unauthorized("wrong token");
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new ApiError(data.error ?? res.statusText, res.status);
  return data as T;
}

export const api = {
  health: async (): Promise<Health> => (await fetch("/healthz")).json(),
  drives: async () => (await call<{ drives: Drive[] }>("GET", "/api/v1/drives")).drives,
  tree: (path: string) => call<Tree>("GET", `/api/v1/tree?path=${encodeURIComponent(path)}`),
  jobs: async (states: string) => (await call<{ jobs: Job[] }>("GET", `/api/v1/jobs?state=${states}`)).jobs,
  move: (paths: string[], to: Location, force = false) =>
    call<MoveResult>("POST", "/api/v1/moves", { paths, to, ...(force ? { force } : {}) }),
};

export type ServerEvent =
  | { type: "job"; job: Job }
  | { type: "file"; path: string }
  | { type: "drives" }
  | { type: "scan" };

/**
 * Follows GET /api/v1/events (fetch, not EventSource, so the token goes in a header, never in a URL). Reconnects
 * after a drop; onOpen runs on every (re)connect so the caller can refresh what it may have missed.
 */
export function follow(onEvent: (e: ServerEvent) => void, onOpen: () => void, onUnauthorized: () => void) {
  let stopped = false;
  let ctrl: AbortController | undefined;
  let wait = 1000;
  const run = async () => {
    while (!stopped) {
      ctrl = new AbortController();
      try {
        const res = await fetch("/api/v1/events", {
          headers: { Authorization: `Bearer ${token.get()}` },
          signal: ctrl.signal,
        });
        if (res.status === 401) {
          onUnauthorized();
          return;
        }
        if (!res.ok || !res.body) throw new Error(String(res.status));
        wait = 1000;
        onOpen();
        const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
        let buf = "";
        for (;;) {
          const { value, done } = await reader.read();
          if (done) break;
          buf += value;
          let end;
          while ((end = buf.indexOf("\n\n")) >= 0) {
            const block = buf.slice(0, end);
            buf = buf.slice(end + 2);
            let type = "";
            let data = "";
            for (const line of block.split("\n")) {
              if (line.startsWith("event: ")) type = line.slice(7);
              else if (line.startsWith("data: ")) data += line.slice(6);
            }
            if (type) onEvent({ type, ...(data ? JSON.parse(data) : {}) } as ServerEvent);
          }
        }
      } catch {
        if (stopped) return;
      }
      await new Promise((r) => setTimeout(r, wait));
      wait = Math.min(wait * 2, 15000);
    }
  };
  run();
  return () => {
    stopped = true;
    ctrl?.abort();
  };
}
