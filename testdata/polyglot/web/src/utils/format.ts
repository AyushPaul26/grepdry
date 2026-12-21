// Copyright header that is not a doc comment.

import { cache } from "react";

/** Formats a number as US currency, e.g. $1,234.50. Rounds to cents. */
export function formatCurrency(
  value: number, // dollars
  opts: { locale?: string } = {},
): string {
  return value.toLocaleString(opts.locale ?? "en-US");
}

// PROJ-123: Shortens text to a maximum length
// and adds an ellipsis. Extra detail.
export const truncate = (text: string, max = 80): string => text.slice(0, max);

// This comment is separated by a blank line.

export function detached(): void {}

/** @param id only tags here */
export function tagsOnly(id: string) { return id; }

/** Loads a record by id. */
export const loadRecord = cache(async <T extends object>(id: string): Promise<T> => fetch(id) as never);

/** Parses a date from text or a number. */
export function parseDate(input: string): Date;
export function parseDate(input: number): Date;
export function parseDate(input: string | number): Date { return new Date(input); }

/** Whether a value is a UUID. */
function checkUuid(value: unknown): value is string { return typeof value === "string"; }
export { checkUuid as isUuid };

// Not exported, so nothing else can import it.
function internalOnly() {}

// eslint-disable-next-line no-console
export function afterDirective() { internalOnly(); }

/** Retries failed requests with backoff. */
export class RetryClient<T> extends Map<string, T> {}

export const LIMIT = 10;
export * from "./legacy";
export type { Foo } from "./types";

/**
 * Formats a number as currency with a fixed locale.
 * @deprecated Use formatCurrency, which takes a locale.
 */
export function formatMoney(value: number): string {
  return value.toFixed(2);
}

// @deprecated Use truncate.
export function clip(text: string): string {
  return text;
}
