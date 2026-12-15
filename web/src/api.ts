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
  group?: number;
  error?: string;
}

export interface Counts {
  files: number;
  on_fast: number;
  on_slow: number;
  bytes: number;
  fast_bytes: number;
  slow_bytes: number;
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
  total: number;
  offset: number;
  limit: number;
  entries: Entry[];
}

export interface SearchItem {
  name: string;
  path: string;
  folder: string;
  kind: "file" | "folder";
  size: number;
  on_fast: boolean;
  on_slow: boolean;
  state?: State;
  pinned?: boolean;
  counts?: Counts;
}

export interface Search {
  query: string;
  total: number;
  files: number;
  in_folders: number;
  offset: number;
  limit: number;
  items: SearchItem[];
}

export interface Totals extends Counts {
  folders: number;
}

export interface FileInfo {
  path: string;
  size: number;
  blake3?: string;
  on_fast: boolean;
  on_slow: boolean;
  state: State;
  slow_stale: boolean;
  slow_verified_at?: number;
  pinned: boolean;
  fast_only: boolean;
  job?: JobBrief;
}

export interface MoveResult {
  group?: number;
  jobs: number[];
  skipped: { path: string; reason: string }[];
}

export interface Move {
  id: number;
  to: Location;
  name?: string;
  files: number;
  bytes: number;
  state: "queued" | "running" | "done" | "failed" | "partial" | "cancelled";
  done: number;
  failed: number;
  cancelled: number;
  waiting: number;
  bytes_done: number;
  percent: number;
  current?: string;
  speed?: number;
  seconds_left?: number;
  error?: string;
  failed_path?: string;
  created_at: number;
  finished_at?: number;
}

export interface Activity {
  moves: Move[];
  background: { queued: number; running: number };
}

export interface Settings {
  merged_folder: {
    server_path: string;
    mounted: "mounted" | "not mounted" | "not checked";
    smb_address: string;
    windows_address: string;
    windows_from_smb: boolean;
  };
  storages: { name: Location; path: string }[];
  token_source: "env" | "file";
  scan_every_seconds: number;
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

/** The service did not answer at all (down, restarting, no network). */
export class NoAnswer extends Error {}

async function call<T>(method: string, path: string, body?: unknown, tok = token.get()): Promise<T> {
  let res: Response;
  try {
    res = await fetch(path, {
      method,
      headers: {
        Authorization: `Bearer ${tok}`,
        ...(body ? { "Content-Type": "application/json" } : {}),
      },
      body: body ? JSON.stringify(body) : undefined,
    });
  } catch {
    throw new NoAnswer("no answer");
  }
  if (res.status === 401) throw new Unauthorized("wrong token");
  if (res.status === 502 || res.status === 504) throw new NoAnswer(res.statusText); // a proxy in front, service down
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new ApiError(data.error ?? res.statusText, res.status);
  return data as T;
}

const q = encodeURIComponent;

export const api = {
  health: async (): Promise<Health> => {
    try {
      return await (await fetch("/healthz")).json();
    } catch {
      throw new NoAnswer("no answer");
    }
  },
  /** Checks a token before keeping it. */
  check: (tok: string) => call<{ drives: Drive[] }>("GET", "/api/v1/drives", undefined, tok),
  drives: async () => (await call<{ drives: Drive[] }>("GET", "/api/v1/drives")).drives,
  totals: () => call<Totals>("GET", "/api/v1/totals"),
  tree: (path: string, offset = 0, limit = 200) =>
    call<Tree>("GET", `/api/v1/tree?path=${q(path)}&offset=${offset}&limit=${limit}`),
  search: (text: string, offset = 0, limit = 100) =>
    call<Search>("GET", `/api/v1/search?q=${q(text)}&offset=${offset}&limit=${limit}`),
  file: (path: string) => call<FileInfo>("GET", `/api/v1/files?path=${q(path)}`),
  /** paths, or { query }: the files a search for it matches (the service expands it). */
  move: (what: string[] | { query: string }, to: Location, force = false) =>
    call<MoveResult>("POST", "/api/v1/moves", {
      ...(Array.isArray(what) ? { paths: what } : what),
      to,
      ...(force ? { force } : {}),
    }),
  cancelJob: (id: number) => call<unknown>("DELETE", `/api/v1/jobs/${id}`),
  cancelMove: (id: number) => call<unknown>("DELETE", `/api/v1/activity/${id}`),
  activity: (limit = 5) => call<Activity>("GET", `/api/v1/activity?limit=${limit}`),
  pin: (path: string, pinned: boolean) => call<MoveResult>("POST", "/api/v1/files/pin", { path, pinned }),
  fastOnly: (path: string, fast_only: boolean) => call<unknown>("POST", "/api/v1/folders/fast-only", { path, fast_only }),
  /** files: for a folder, how many files the person was shown; the service refuses if it holds others. */
  remove: (path: string, files?: number) =>
    call<unknown>(
      "DELETE",
      `/api/v1/files?path=${q(path)}&confirm=${q(path)}${files === undefined ? "" : `&files=${files}`}`,
    ),
  settings: () => call<Settings>("GET", "/api/v1/settings"),
  saveSettings: (s: { smb_address?: string; windows_address?: string }) =>
    call<{ settings: Settings }>("PUT", "/api/v1/settings", s),
  scan: () => call<unknown>("POST", "/api/v1/scan"),
};

export type ServerEvent =
  | { type: "job"; job: Job }
  | { type: "file"; path: string }
  | { type: "drives" }
  | { type: "scan" }
  | { type: "settings" };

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
