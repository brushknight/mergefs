import { clsx, type ClassValue } from "clsx";
import { twMerge } from "tailwind-merge";

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs));
}

const UNITS = ["B", "KB", "MB", "GB", "TB", "PB"];

function unit(bytes: number): number {
  let i = 0;
  while (bytes >= 1000 ** (i + 1) && i < UNITS.length - 1) i++;
  return i;
}

function num(v: number): string {
  return v >= 100 || Number.isInteger(v) ? String(Math.round(v)) : v.toFixed(1).replace(/\.0$/, "");
}

/** Decimal units, like drive makers: 118 GB, 4.1 TB. */
export function size(bytes: number): string {
  const i = unit(bytes);
  return `${num(bytes / 1000 ** i)} ${UNITS[i]}`;
}

/** "1.2 of 2 TB": both in the bigger one's unit. */
export function sizeOf(used: number, total: number): string {
  const i = unit(total);
  return `${num(used / 1000 ** i)} of ${num(total / 1000 ** i)} ${UNITS[i]}`;
}

export function count(n: number): string {
  return n.toLocaleString("en-US");
}

export function plural(n: number, one: string, many = one + "s"): string {
  return `${count(n)} ${n === 1 ? one : many}`;
}

export function percent(done: number, total: number): number {
  return total > 0 ? Math.min(100, Math.floor((done / total) * 100)) : 0;
}

/** "3 min left", "40 s left", "2 h 10 min left". */
export function timeLeft(seconds: number): string {
  if (seconds < 60) return `${Math.max(1, Math.round(seconds))} s left`;
  const min = Math.round(seconds / 60);
  if (min < 60) return `${min} min left`;
  return `${Math.floor(min / 60)} h ${min % 60} min left`;
}

/** 11:41 today, else 13 Dec, 11:41. */
export function when(unix: number): string {
  const d = new Date(unix * 1000);
  const hm = d.toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit" });
  if (d.toDateString() === new Date().toDateString()) return hm;
  return `${d.getDate()} ${d.toLocaleString("en-GB", { month: "short" })}, ${hm}`;
}

export function base(path: string): string {
  return path.slice(path.lastIndexOf("/") + 1);
}

export function parent(path: string): string {
  const i = path.lastIndexOf("/");
  return i < 0 ? "" : path.slice(0, i);
}
