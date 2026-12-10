import type { Link } from "./types";

export async function fetchLinks(): Promise<Link[]> {
    const res = await fetch("/api/links");
    if (!res.ok) {
        throw new Error(`GET /api/links failed with ${res.status}`);
    }

    return res.json();
}

export async function fetchPick(
    minutes: number,
    excludeIds: number[],
): Promise<Link | null> {
    const query = new URLSearchParams();

    query.set("minutes", String(minutes));
    if (excludeIds.length > 0) {
        query.set("exclude", excludeIds.join(","));
    }

    // null = nothing fits (404)
    const res = await fetch(`/api/pick?${query.toString()}`);
    if (res.status === 404) {
        return null;
    }

    if (!res.ok) {
        throw new Error(`GET /api/pick failed with ${res.status}`);
    }

    return res.json();
}
