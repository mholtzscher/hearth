import { apiFetch } from "../../api/client";

/** Complete collection reads; never present an incomplete page as the catalog. */
export const collection = <T>(path: string): Promise<T[]> => {
  const items: T[] = [];
  const seen = new Set<string>();
  // Paging is sequential by contract: each page's cursor comes from the last
  // response. Recursion keeps the bounded, await-per-page read without a loop.
  const readPage = async (cursor: string, page: number): Promise<T[]> => {
    const result = await apiFetch<{ items: T[]; next_cursor?: string | null }>(
      `${path}?limit=200${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ""}`
    );
    items.push(...result.items);
    if (!result.next_cursor) {
      return items;
    }
    if (seen.has(result.next_cursor)) {
      throw new Error(`Resource pagination repeated a cursor for ${path}.`);
    }
    seen.add(result.next_cursor);
    if (page + 1 >= 100) {
      throw new Error(`Resource pagination exceeded its limit for ${path}.`);
    }
    return readPage(result.next_cursor, page + 1);
  };
  return readPage("", 0);
};
